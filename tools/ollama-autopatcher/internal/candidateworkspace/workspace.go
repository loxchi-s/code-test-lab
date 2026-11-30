package candidateworkspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/patchvalidator"
)

const (
	maxEntries       = 20_000
	maxDepth         = 64
	maxFileBytes     = 32 << 20
	maxWorkspaceSize = 256 << 20
)

// Workspace owns a private staged tree. Close removes the tree and is idempotent.
type Workspace struct {
	path     string
	excluded []Exclusion
	once     sync.Once
	err      error
}

// Exclusion describes a file or directory deliberately omitted from the staged copy.
type Exclusion struct {
	Path   string
	Reason string
}

// Exclusions returns a defensive copy of the paths omitted by the default secret policy.
func (w *Workspace) Exclusions() []Exclusion {
	if w == nil {
		return nil
	}
	return append([]Exclusion(nil), w.excluded...)
}

// Path returns the absolute path of the staged workspace.
func (w *Workspace) Path() string {
	if w == nil {
		return ""
	}
	return w.path
}

// Close removes the staged workspace. It is safe to call more than once.
func (w *Workspace) Close() error {
	if w == nil {
		return nil
	}
	w.once.Do(func() {
		w.err = removeWorkspace(w.path)
	})
	return w.err
}

// Stage copies a repository into a private temporary directory and applies the
// validated candidate only to that copy. The original tree is never modified.
//
// Symlinks and special files are rejected; repository metadata and known
// credential material are excluded. Resource limits are fixed and deliberately
// conservative. stagingParent must be outside
// sourceRoot; an empty parent uses the operating system temporary directory.
func Stage(
	ctx context.Context,
	sourceRoot string,
	stagingParent string,
	relativePath string,
	candidate patchvalidator.Candidate,
) (*Workspace, error) {
	if ctx == nil {
		return nil, fmt.Errorf("context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsLocal(relativePath) || filepath.Clean(relativePath) != relativePath || relativePath == "." {
		return nil, fmt.Errorf("candidate path must be a normalized workspace-relative path")
	}

	rootAbs, err := filepath.Abs(sourceRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve source root: %w", err)
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return nil, fmt.Errorf("resolve source root symlinks: %w", err)
	}
	source, err := os.OpenRoot(rootReal)
	if err != nil {
		return nil, fmt.Errorf("open source root: %w", err)
	}
	defer source.Close()

	parent := stagingParent
	if parent == "" {
		parent = os.TempDir()
	}
	parentAbs, err := filepath.Abs(parent)
	if err != nil {
		return nil, fmt.Errorf("resolve staging parent: %w", err)
	}
	parentReal, err := filepath.EvalSymlinks(parentAbs)
	if err != nil {
		return nil, fmt.Errorf("resolve staging parent symlinks: %w", err)
	}
	parentInfo, err := os.Stat(parentReal)
	if err != nil {
		return nil, fmt.Errorf("stat staging parent: %w", err)
	}
	if !parentInfo.IsDir() {
		return nil, fmt.Errorf("staging parent must be a directory")
	}
	relativeParent, err := filepath.Rel(rootReal, parentReal)
	if err != nil {
		return nil, fmt.Errorf("compare source and staging roots: %w", err)
	}
	if relativeParent == "." || (relativeParent != ".." &&
		!strings.HasPrefix(relativeParent, ".."+string(filepath.Separator))) {
		return nil, fmt.Errorf("staging parent must be outside the source workspace")
	}

	stagePath, err := os.MkdirTemp(parentReal, "ollama-candidate-*")
	if err != nil {
		return nil, fmt.Errorf("create candidate workspace: %w", err)
	}
	workspace := &Workspace{path: stagePath}
	fail := func(cause error) (*Workspace, error) {
		if cleanupErr := workspace.Close(); cleanupErr != nil {
			return nil, fmt.Errorf("%w (workspace cleanup failed: %v)", cause, cleanupErr)
		}
		return nil, cause
	}

	var entries int
	var totalBytes int64
	var directories []directoryMode
	err = filepath.WalkDir(rootReal, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == rootReal {
			return nil
		}
		if entry.Name() == ".git" {
			relative, relErr := filepath.Rel(rootReal, path)
			if relErr != nil {
				return fmt.Errorf("resolve excluded repository metadata path: %w", relErr)
			}
			workspace.excluded = append(workspace.excluded, Exclusion{Path: relative, Reason: "repository metadata"})
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		entries++
		if entries > maxEntries {
			return fmt.Errorf("workspace exceeds %d entries", maxEntries)
		}
		relative, err := filepath.Rel(rootReal, path)
		if err != nil {
			return fmt.Errorf("resolve workspace entry: %w", err)
		}
		if !filepath.IsLocal(relative) || filepath.Clean(relative) != relative {
			return fmt.Errorf("workspace entry escapes source root")
		}
		if strings.Count(relative, string(filepath.Separator))+1 > maxDepth {
			return fmt.Errorf("workspace path exceeds maximum depth %d", maxDepth)
		}

		info, err := source.Lstat(relative)
		if err != nil {
			return fmt.Errorf("inspect source entry %q: %w", relative, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink is not allowed in candidate workspace: %q", relative)
		}
		if reason := sensitivePathReason(relative, info.IsDir()); reason != "" {
			workspace.excluded = append(workspace.excluded, Exclusion{Path: relative, Reason: reason})
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		destination := filepath.Join(stagePath, relative)
		switch {
		case info.IsDir():
			if err := os.MkdirAll(destination, 0700); err != nil {
				return fmt.Errorf("create staged directory %q: %w", relative, err)
			}
			directories = append(directories, directoryMode{path: destination, mode: info.Mode().Perm()})
			return nil
		case info.Mode().IsRegular():
			if info.Size() > maxFileBytes {
				return fmt.Errorf("file %q exceeds %d bytes", relative, maxFileBytes)
			}
			remainingBytes := maxWorkspaceSize - totalBytes
			if info.Size() > remainingBytes {
				return fmt.Errorf("workspace exceeds %d bytes", maxWorkspaceSize)
			}
			file, err := source.Open(relative)
			if err != nil {
				return fmt.Errorf("open source file %q: %w", relative, err)
			}
			fileInfo, statErr := file.Stat()
			if statErr != nil {
				file.Close()
				return fmt.Errorf("stat source file %q: %w", relative, statErr)
			}
			if !fileInfo.Mode().IsRegular() {
				file.Close()
				return fmt.Errorf("source entry changed type while staging: %q", relative)
			}
			copyLimit := int64(maxFileBytes) + 1
			if remainingBytes < copyLimit {
				copyLimit = remainingBytes + 1
			}
			data, readErr := io.ReadAll(contextReader{ctx: ctx, reader: io.LimitReader(file, copyLimit)})
			closeSourceErr := file.Close()
			if readErr != nil {
				return fmt.Errorf("read source file %q: %w", relative, readErr)
			}
			if closeSourceErr != nil {
				return fmt.Errorf("close source file %q: %w", relative, closeSourceErr)
			}
			written := int64(len(data))
			if written > maxFileBytes {
				return fmt.Errorf("file %q grew beyond %d bytes while staging", relative, maxFileBytes)
			}
			if written > remainingBytes {
				return fmt.Errorf("workspace grew beyond %d bytes while staging", maxWorkspaceSize)
			}
			if reason := sensitiveContentReason(data); reason != "" {
				workspace.excluded = append(workspace.excluded, Exclusion{Path: relative, Reason: reason})
				return nil
			}
			if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
				return fmt.Errorf("create parent for %q: %w", relative, err)
			}
			if err := os.WriteFile(destination, data, 0600); err != nil {
				return fmt.Errorf("write staged file %q: %w", relative, err)
			}
			if err := os.Chmod(destination, info.Mode().Perm()); err != nil {
				return fmt.Errorf("preserve staged file permissions for %q: %w", relative, err)
			}
			totalBytes += written
			if totalBytes > maxWorkspaceSize {
				return fmt.Errorf("workspace exceeds %d bytes", maxWorkspaceSize)
			}
			return nil
		default:
			return fmt.Errorf("unsupported file type in candidate workspace: %q", relative)
		}
	})
	if err != nil {
		return fail(fmt.Errorf("copy source workspace: %w", err))
	}

	targetPath := filepath.Join(stagePath, relativePath)
	targetInfo, err := os.Lstat(targetPath)
	if err != nil {
		return fail(fmt.Errorf("locate staged candidate file: %w", err))
	}
	if !targetInfo.Mode().IsRegular() {
		return fail(fmt.Errorf("candidate target must be a regular file"))
	}
	original, err := os.ReadFile(targetPath)
	if err != nil {
		return fail(fmt.Errorf("read staged candidate source: %w", err))
	}
	if err := patchvalidator.ValidateSnapshot(string(original), candidate); err != nil {
		return fail(fmt.Errorf("validate staged candidate: %w", err))
	}
	if err := os.Chmod(targetPath, targetInfo.Mode().Perm()|0200); err != nil {
		return fail(fmt.Errorf("make staged candidate writable: %w", err))
	}
	if err := os.WriteFile(targetPath, []byte(candidate.UpdatedSource), targetInfo.Mode().Perm()|0200); err != nil {
		return fail(fmt.Errorf("write staged candidate: %w", err))
	}
	if err := os.Chmod(targetPath, targetInfo.Mode().Perm()); err != nil {
		return fail(fmt.Errorf("preserve candidate file permissions: %w", err))
	}
	for i := len(directories) - 1; i >= 0; i-- {
		if err := os.Chmod(directories[i].path, directories[i].mode); err != nil {
			return fail(fmt.Errorf("preserve staged directory permissions: %w", err))
		}
	}
	return workspace, nil
}

type directoryMode struct {
	path string
	mode os.FileMode
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func removeWorkspace(path string) error {
	chmodErr := filepath.WalkDir(path, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return os.Chmod(current, 0700)
		}
		return nil
	})
	if errors.Is(chmodErr, fs.ErrNotExist) {
		chmodErr = nil
	}
	removeErr := os.RemoveAll(path)
	return errors.Join(chmodErr, removeErr)
}
