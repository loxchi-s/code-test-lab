//go:build linux

package isolationpolicy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenPinnedDirectoryRejectsSymlinkComponents(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(real, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{link, filepath.Join(link, "child")} {
		if file, err := openPinnedDirectory(source, true); err == nil {
			_ = file.Close()
			t.Fatalf("symlink source accepted: %s", source)
		}
	}
}

func TestOpenPinnedDirectoryRejectsWorkspaceAccessibleToGroup(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if file, err := openPinnedDirectory(root, true); err == nil {
		_ = file.Close()
		t.Fatal("workspace accessible to group accepted")
	}
}

func TestOpenPinnedDirectoryRejectsRegularFile(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if file, err := openPinnedDirectory(filePath, true); err == nil {
		_ = file.Close()
		t.Fatal("regular file accepted as directory mount")
	}
}

func TestOpenPinnedDirectoryAcceptsPrivateWorkspace(t *testing.T) {
	root, err := os.MkdirTemp("", "pinned-workspace-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := openPinnedDirectory(root, true)
	if err != nil {
		t.Fatalf("openPinnedDirectory() error = %v", err)
	}
	defer file.Close()
	if file.Fd() == ^uintptr(0) {
		t.Fatal("invalid descriptor")
	}
	info, err := file.Stat()
	if err != nil || !info.IsDir() {
		t.Fatalf("pinned source stat = %v, error = %v", info, err)
	}
}

func TestOpenPinnedSourcesPinsRuntimeAndWorkspace(t *testing.T) {
	workspace, err := os.MkdirTemp("", "pinned-plan-workspace-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(workspace)
	if err := os.Chmod(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	plan := MountPlan{
		Runtime:   []ReadOnlyMount{{Source: "/usr", Target: "/usr"}},
		Workspace: WorkspaceMount{Source: workspace, Target: workspaceTarget},
		Tmpfs:     TmpfsMount{Target: tmpfsTarget, SizeBytes: 16 << 20},
	}
	pinned, err := OpenPinnedSources(plan)
	if err != nil {
		t.Fatalf("OpenPinnedSources() error = %v", err)
	}
	mounts := pinned.Mounts()
	if len(mounts) != 2 {
		t.Fatalf("got %d pinned mounts, want 2", len(mounts))
	}
	if mounts[0].Target() != "/usr" || mounts[0].IsWorkspace() {
		t.Fatalf("unexpected runtime mount metadata: target=%q workspace=%v", mounts[0].Target(), mounts[0].IsWorkspace())
	}
	if mounts[1].Target() != workspaceTarget || !mounts[1].IsWorkspace() {
		t.Fatalf("unexpected workspace mount metadata: target=%q workspace=%v", mounts[1].Target(), mounts[1].IsWorkspace())
	}
	if mounts[0].FileDescriptor() < 0 || mounts[1].FileDescriptor() < 0 {
		t.Fatal("pinned mount has invalid descriptor")
	}
	if err := pinned.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := pinned.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
}

func TestOpenPinnedSourcesClosesEarlierDescriptorsOnFailure(t *testing.T) {
	workspace, err := os.MkdirTemp("", "pinned-plan-private-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(workspace)
	if err := os.Chmod(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	plan := MountPlan{
		Runtime: []ReadOnlyMount{
			{Source: "/usr", Target: "/usr"},
			{Source: "/usr/__code_test_lab_missing_pinned_source__", Target: "/lib"},
		},
		Workspace: WorkspaceMount{Source: workspace, Target: workspaceTarget},
		Tmpfs:     TmpfsMount{Target: tmpfsTarget, SizeBytes: 16 << 20},
	}
	if pinned, err := OpenPinnedSources(plan); err == nil {
		_ = pinned.Close()
		t.Fatal("missing runtime source accepted")
	}
}
