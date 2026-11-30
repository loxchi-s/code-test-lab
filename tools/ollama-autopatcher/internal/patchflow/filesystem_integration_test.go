package patchflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/patchvalidator"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/sourcelocator"
)

func TestBuildCandidateWithFilesystemAdapter(t *testing.T) {
	root := t.TempDir()
	source := []byte("package sample\n\nfunc old() {}\n")
	path := filepath.Join(root, "sample.go")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}

	window, err := sourcelocator.ExtractWindow(root, "sample.go:3:1: diagnostic", 0)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := BuildCandidate(sourcelocator.FilesystemSourceReader{}, root,
		SourceSnapshot{Path: window.Path, SHA256: window.SourceSHA256},
		patchvalidator.Patch{Old: "func old() {}", New: "func new() {}"})
	if err != nil {
		t.Fatal(err)
	}
	if candidate.UpdatedSource != "package sample\n\nfunc new() {}\n" {
		t.Fatalf("unexpected candidate: %q", candidate.UpdatedSource)
	}

	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != string(source) {
		t.Fatal("orchestrator modified the original workspace")
	}
}

func TestBuildCandidateWithFilesystemAdapterRejectsStaleSource(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.py")
	if err := os.WriteFile(path, []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}
	window, err := sourcelocator.ExtractWindow(root, `File "sample.py", line 1`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("changed\n"), 0600); err != nil {
		t.Fatal(err)
	}

	_, err = BuildCandidate(sourcelocator.FilesystemSourceReader{}, root,
		SourceSnapshot{Path: window.Path, SHA256: window.SourceSHA256},
		patchvalidator.Patch{Old: "before", New: "after"})
	if err == nil {
		t.Fatal("expected stale source to be rejected")
	}
}
