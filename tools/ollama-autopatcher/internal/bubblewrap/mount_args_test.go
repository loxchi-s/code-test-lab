package bubblewrap

import (
	"os"
	"reflect"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/isolationpolicy"
)

func TestBuildMountArgumentsUsesPinnedFDsAndFixedFlags(t *testing.T) {
	workspace, err := os.MkdirTemp("", "bwrap-workspace-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(workspace)
	if err := os.Chmod(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	plan := isolationpolicy.MountPlan{
		Runtime:   []isolationpolicy.ReadOnlyMount{{Source: "/usr", Target: "/usr"}},
		Workspace: isolationpolicy.WorkspaceMount{Source: workspace, Target: "/workspace"},
		Tmpfs:     isolationpolicy.TmpfsMount{Target: "/tmp", SizeBytes: 16 << 20},
	}
	pinned, err := isolationpolicy.OpenPinnedSources(plan)
	if err != nil {
		t.Fatalf("OpenPinnedSources() error = %v", err)
	}
	defer pinned.Close()

	got, err := BuildMountArguments(pinned, 16<<20)
	if err != nil {
		t.Fatalf("BuildMountArguments() error = %v", err)
	}
	want := []string{
		"--unshare-user", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-net",
		"--new-session", "--die-with-parent", "--clearenv",
		"--dir", "/dev", "--dir", "/proc", "--dir", "/tmp", "--dir", "/usr", "--dir", "/workspace",
		"--ro-bind-fd", "3", "/usr",
		"--bind-fd", "4", "/workspace",
		"--size", "16777216", "--tmpfs", "/tmp",
		"--proc", "/proc", "--dev", "/dev", "--chdir", "/workspace",
	}
	if !reflect.DeepEqual(got.Args(), want) {
		t.Fatalf("Args() = %#v, want %#v", got.Args(), want)
	}
	if len(got.ExtraFiles()) != 2 {
		t.Fatalf("ExtraFiles() length = %d, want 2", len(got.ExtraFiles()))
	}
}

func TestBuildMountArgumentsRejectsNilAndInvalidTmpfs(t *testing.T) {
	if _, err := BuildMountArguments(nil, 1); err == nil {
		t.Fatal("nil pinned plan accepted")
	}
	if _, err := BuildMountArguments(nil, isolationpolicy.MaxTmpfsBytes+1); err == nil {
		t.Fatal("oversized tmpfs accepted")
	}
}
