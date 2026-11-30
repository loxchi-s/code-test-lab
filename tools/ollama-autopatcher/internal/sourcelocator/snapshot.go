package sourcelocator

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// FilesystemSourceReader reads bounded regular files without allowing paths to
// escape the explicitly supplied workspace root.
type FilesystemSourceReader struct{}

// ReadSource returns the exact bytes read from a file under workspaceRoot.
// The caller owns the returned slice. It never modifies the source file.
func (FilesystemSourceReader) ReadSource(workspaceRoot, relativePath string) ([]byte, error) {
	if !filepath.IsLocal(relativePath) || filepath.Clean(relativePath) != relativePath || relativePath == "." {
		return nil, fmt.Errorf("source path must be a normalized workspace-relative path")
	}

	rootAbs, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace: %w", err)
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace symlinks: %w", err)
	}
	root, err := os.OpenRoot(rootReal)
	if err != nil {
		return nil, fmt.Errorf("open workspace root: %w", err)
	}
	defer root.Close()

	file, err := root.Open(relativePath)
	if err != nil {
		return nil, fmt.Errorf("open source within workspace: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat source: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxSourceBytes {
		return nil, fmt.Errorf("source must be a regular file no larger than %d bytes", maxSourceBytes)
	}

	content, err := io.ReadAll(io.LimitReader(file, maxSourceBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read source: %w", err)
	}
	if len(content) > maxSourceBytes {
		return nil, fmt.Errorf("source grew beyond %d bytes while reading", maxSourceBytes)
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("source file is empty")
	}
	return content, nil
}

// RevalidateSnapshot checks that the current workspace file still matches the
// full-file hash captured by ExtractWindow. It does not modify the workspace.
func RevalidateSnapshot(rootPath string, snapshot Window) error {
	expectedHash, err := hex.DecodeString(snapshot.SourceSHA256)
	if err != nil || len(expectedHash) != sha256.Size {
		return fmt.Errorf("snapshot has an invalid source SHA-256")
	}

	content, err := (FilesystemSourceReader{}).ReadSource(rootPath, snapshot.Path)
	if err != nil {
		return err
	}
	actualHash := sha256.Sum256(content)
	if !bytes.Equal(actualHash[:], expectedHash) {
		return fmt.Errorf("source snapshot is stale")
	}
	return nil
}
