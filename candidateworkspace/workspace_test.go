package candidateworkspace

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/patchvalidator"
)

func TestStageCopiesRepositoryAndAppliesCandidateOnlyToStagedTree(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	target := filepath.Join(root, "pkg", "sample.go")
	original := []byte("package sample\r\n\r\nfunc old() {}\r\n")
	if err := os.MkdirAll(filepath.Dir(target), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, original, 0751); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env.example"), []byte("EXAMPLE=1\n"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git", "objects"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("secret metadata"), 0600); err != nil {
		t.Fatal(err)
	}

	candidate, err := patchvalidator.BuildCandidate(string(original), patchvalidator.Patch{
		Old: "func old() {}", New: "func new() {}",
	})
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := Stage(context.Background(), root, parent, "pkg/sample.go", candidate)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Close()

	stagedFile := filepath.Join(workspace.Path(), "pkg", "sample.go")
	staged, err := os.ReadFile(stagedFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "package sample\r\n\r\nfunc new() {}\r\n"
	if string(staged) != want {
		t.Fatalf("staged content changed unexpectedly: %q", staged)
	}
	info, err := os.Stat(stagedFile)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0751 {
		t.Fatalf("file permissions = %o, want 751", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(workspace.Path(), ".env.example")); err != nil {
		t.Fatalf("expected non-git repository file to be copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace.Path(), ".git")); !os.IsNotExist(err) {
		t.Fatalf(".git metadata must not be copied, got %v", err)
	}
	current, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != string(original) {
		t.Fatal("original source file was modified")
	}
}

func TestStagePreservesReadOnlyTargetPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX read-only permission semantics are not portable to Windows")
	}
	root := t.TempDir()
	parent := t.TempDir()
	original := "old source"
	target := filepath.Join(root, "readonly.go")
	if err := os.WriteFile(target, []byte(original), 0444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0444); err != nil {
		t.Fatal(err)
	}
	candidate, err := patchvalidator.BuildCandidate(original, patchvalidator.Patch{
		Old: "old", New: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := Stage(context.Background(), root, parent, "readonly.go", candidate)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Close()

	stagedPath := filepath.Join(workspace.Path(), "readonly.go")
	content, err := os.ReadFile(stagedPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "new source" {
		t.Fatalf("unexpected staged content: %q", content)
	}
	info, err := os.Stat(stagedPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0444 {
		t.Fatalf("staged permissions = %o, want 444", info.Mode().Perm())
	}
}

func TestStageAppliesCandidateBeforeRestoringReadOnlyDirectoryMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX directory permission semantics are not portable to Windows")
	}
	root := t.TempDir()
	parent := t.TempDir()
	targetDir := filepath.Join(root, "readonly")
	if err := os.Mkdir(targetDir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(targetDir, "source.go")
	if err := os.WriteFile(target, []byte("old source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(targetDir, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(targetDir, 0700)
	candidate, err := patchvalidator.BuildCandidate("old source", patchvalidator.Patch{
		Old: "old", New: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := Stage(context.Background(), root, parent, "readonly/source.go", candidate)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Close()

	stagedDir := filepath.Join(workspace.Path(), "readonly")
	stagedFile := filepath.Join(stagedDir, "source.go")
	content, err := os.ReadFile(stagedFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "new source" {
		t.Fatalf("unexpected staged content: %q", content)
	}
	dirInfo, err := os.Stat(stagedDir)
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0555 {
		t.Fatalf("staged directory permissions = %o, want 555", dirInfo.Mode().Perm())
	}
	stagedRoot := workspace.Path()
	if err := workspace.Close(); err != nil {
		t.Fatalf("cleanup of read-only staged tree failed: %v", err)
	}
	if _, err := os.Stat(stagedRoot); !os.IsNotExist(err) {
		t.Fatalf("staged tree still exists after cleanup: %v", err)
	}
}

func TestStageExcludesCredentialPathsAndSecretContent(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	original := "package sample\nfunc old() {}\n"
	if err := os.WriteFile(filepath.Join(root, "source.go"), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		".env":                         "API_TOKEN=do-not-copy",
		".ssh/id_ed25519":              "private-key",
		"keys/service.pem":             "certificate or private key",
		"config/token.txt":             "ghp_abcdefghijklmnopqrstuvwxyz1234567890",
		".env.example":                 "API_TOKEN=replace-me",
		"docs/config.example.template": "TOKEN=placeholder",
	}
	for name, value := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	candidate, err := patchvalidator.BuildCandidate(original, patchvalidator.Patch{
		Old: "func old() {}", New: "func new() {}",
	})
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := Stage(context.Background(), root, parent, "source.go", candidate)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Close()

	for _, name := range []string{".env", ".ssh/id_ed25519", "keys/service.pem", "config/token.txt"} {
		if _, err := os.Stat(filepath.Join(workspace.Path(), name)); !os.IsNotExist(err) {
			t.Fatalf("sensitive path %q was staged: %v", name, err)
		}
	}
	for _, name := range []string{".env.example", "docs/config.example.template"} {
		if _, err := os.Stat(filepath.Join(workspace.Path(), name)); err != nil {
			t.Fatalf("safe example file %q should be staged: %v", name, err)
		}
	}
	exclusions := workspace.Exclusions()
	if len(exclusions) < 4 {
		t.Fatalf("expected at least 4 exclusions, got %d: %#v", len(exclusions), exclusions)
	}
	for _, item := range exclusions {
		if strings.Contains(item.Reason, "do-not-copy") || strings.Contains(item.Reason, "ghp_") {
			t.Fatalf("exclusion metadata leaked secret content: %#v", item)
		}
	}
}

func TestStageRejectsSymlinks(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("source.txt", filepath.Join(root, "link.txt")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	candidate, err := patchvalidator.BuildCandidate("source", patchvalidator.Patch{Old: "source", New: "changed"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Stage(context.Background(), root, parent, "source.txt", candidate)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}
}

func TestStageRejectsTraversalBeforeCreatingWorkspace(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	candidate := patchvalidator.Candidate{}
	_, err := Stage(context.Background(), root, parent, "../outside.go", candidate)
	if err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
	entries, readErr := os.ReadDir(parent)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid path created a staging artifact: %v", entries)
	}
}

func TestStageRejectsTamperedCandidateAndCleansWorkspace(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	original := "old source"
	if err := os.WriteFile(filepath.Join(root, "source.go"), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	candidate, err := patchvalidator.BuildCandidate(original, patchvalidator.Patch{
		Old: "old", New: "new",
	})
	if err != nil {
		t.Fatal(err)
	}
	candidate.UpdatedSource = "tampered"
	_, err = Stage(context.Background(), root, parent, "source.go", candidate)
	if err == nil || !strings.Contains(err.Error(), "candidate content hash") {
		t.Fatalf("expected tampered candidate rejection, got %v", err)
	}
	entries, readErr := os.ReadDir(parent)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("rejected candidate left staging artifacts: %v", entries)
	}
}

func TestStageRejectsStagingParentInsideSource(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "source.txt")
	if err := os.WriteFile(target, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	candidate, err := patchvalidator.BuildCandidate("source", patchvalidator.Patch{Old: "source", New: "changed"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Stage(context.Background(), root, root, "source.txt", candidate)
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("expected staging parent rejection, got %v", err)
	}
}

func TestStageRejectsStaleCandidateAndCleansWorkspace(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	candidate, err := patchvalidator.BuildCandidate("source", patchvalidator.Patch{Old: "source", New: "updated"})
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := Stage(context.Background(), root, parent, "source.txt", candidate)
	if err == nil {
		workspace.Close()
		t.Fatal("expected stale candidate to be rejected")
	}
	entries, readErr := os.ReadDir(parent)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("failed staging workspace was not cleaned up: %v", entries)
	}
}

func TestWorkspaceCloseIsIdempotent(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	original := "source"
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	candidate, err := patchvalidator.BuildCandidate(original, patchvalidator.Patch{Old: "source", New: "updated"})
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := Stage(context.Background(), root, parent, "source.txt", candidate)
	if err != nil {
		t.Fatal(err)
	}
	path := workspace.Path()
	if err := workspace.Close(); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("workspace still exists after Close: %v", err)
	}
}

func TestStageHonorsCanceledContext(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Stage(ctx, root, parent, "source.txt", patchvalidator.Candidate{})
	if err == nil {
		t.Fatal("expected canceled context to stop staging")
	}
	entries, readErr := os.ReadDir(parent)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("canceled staging created artifacts: %v", entries)
	}
}
