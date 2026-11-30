package patchflow

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"reflect"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/patchvalidator"
)

const maxSourceBytes = 8 << 20

// SourceReader is the filesystem port required by the patch orchestration layer.
type SourceReader interface {
	ReadSource(workspaceRoot, relativePath string) ([]byte, error)
}

// SourceSnapshot binds a relative source path to the full-file content hash.
type SourceSnapshot struct {
	Path   string
	SHA256 string
}

// BuildCandidate re-reads the source through SourceReader, verifies its full-file
// hash, then delegates exact-match candidate construction to patchvalidator.
// It never writes files or executes commands.
func BuildCandidate(
	reader SourceReader,
	workspaceRoot string,
	snapshot SourceSnapshot,
	patch patchvalidator.Patch,
) (patchvalidator.Candidate, error) {
	if isNilSourceReader(reader) {
		return patchvalidator.Candidate{}, fmt.Errorf("source reader is required")
	}
	if workspaceRoot == "" {
		return patchvalidator.Candidate{}, fmt.Errorf("workspace root is required")
	}
	if !filepath.IsLocal(snapshot.Path) || filepath.Clean(snapshot.Path) != snapshot.Path || snapshot.Path == "." {
		return patchvalidator.Candidate{}, fmt.Errorf("snapshot path must be a normalized workspace-relative path")
	}
	expectedHash, err := hex.DecodeString(snapshot.SHA256)
	if err != nil || len(expectedHash) != sha256.Size {
		return patchvalidator.Candidate{}, fmt.Errorf("snapshot has an invalid source SHA-256")
	}

	source, err := reader.ReadSource(workspaceRoot, snapshot.Path)
	if err != nil {
		return patchvalidator.Candidate{}, fmt.Errorf("read source snapshot: %w", err)
	}
	if len(source) == 0 || len(source) > maxSourceBytes {
		return patchvalidator.Candidate{}, fmt.Errorf("source size must be between 1 and %d bytes", maxSourceBytes)
	}
	source = bytes.Clone(source)
	actualHash := sha256.Sum256(source)
	if !bytes.Equal(actualHash[:], expectedHash) {
		return patchvalidator.Candidate{}, fmt.Errorf("source snapshot is stale")
	}

	candidate, err := patchvalidator.BuildCandidate(string(source), patch)
	if err != nil {
		return patchvalidator.Candidate{}, fmt.Errorf("build candidate: %w", err)
	}
	return candidate, nil
}

func isNilSourceReader(reader SourceReader) bool {
	if reader == nil {
		return true
	}
	value := reflect.ValueOf(reader)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
