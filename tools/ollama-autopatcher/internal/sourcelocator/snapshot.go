package sourcelocator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// RevalidateSnapshot checks that the current workspace file still matches the
// full-file hash captured by ExtractWindow. It does not modify the workspace.
func RevalidateSnapshot(rootPath string, snapshot Window) error {
	expectedHash, err := hex.DecodeString(snapshot.SourceSHA256)
	if err != nil || len(expectedHash) != sha256.Size {
		return fmt.Errorf("snapshot has an invalid source SHA-256")
	}

	relative := filepath.Clean(snapshot.Path)
	if relative == "." || relative == ".." || filepath.IsAbs(relative) ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("snapshot path escapes workspace")
	}

	rootAbs, err := filepath.Abs(rootPath)
	if err != nil {
		return fmt.Errorf("resolve workspace: %w", err)
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return fmt.Errorf("resolve workspace symlinks: %w", err)
	}
	root, err := os.OpenRoot(rootReal)
	if err != nil {
		return fmt.Errorf("open workspace root: %w", err)
	}
	defer root.Close()

	file, err := root.Open(relative)
	if err != nil {
		return fmt.Errorf("open snapshot source within workspace: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat snapshot source: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxSourceBytes {
		return fmt.Errorf("snapshot source must be a regular file no larger than %d bytes", maxSourceBytes)
	}

	content, err := io.ReadAll(io.LimitReader(file, maxSourceBytes+1))
	if err != nil {
		return fmt.Errorf("read snapshot source: %w", err)
	}
	if len(content) > maxSourceBytes {
		return fmt.Errorf("snapshot source grew beyond %d bytes while reading", maxSourceBytes)
	}

	actualHash := sha256.Sum256(content)
	if !equalHash(actualHash[:], expectedHash) {
		return fmt.Errorf("source snapshot is stale")
	}
	return nil
}

func equalHash(actual, expected []byte) bool {
	if len(actual) != len(expected) {
		return false
	}
	for i := range actual {
		if actual[i] != expected[i] {
			return false
		}
	}
	return true
}
