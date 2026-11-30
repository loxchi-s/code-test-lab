package cgroupv2

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/resourcecontrol"
)

type testFS struct {
	FileSystem
	root string
}

func (f testFS) IsCgroup2(string) (bool, error) { return true, nil }

func (f testFS) Remove(name string) error {
	if name == f.root || filepath.Dir(name) == f.root {
		entries, err := os.ReadDir(name)
		if err == nil {
			for _, entry := range entries {
				if err := os.Remove(filepath.Join(name, entry.Name())); err != nil {
					return err
				}
			}
		}
	}
	return os.Remove(name)
}

func fixture(t *testing.T) (string, *Manager) {
	t.Helper()
	root := t.TempDir()
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("cgroup.controllers", "cpu memory pids")
	write("cgroup.subtree_control", "cpu memory pids")
	m := &Manager{root: root, fs: testFS{FileSystem: osFileSystem{}, root: root}}
	return root, m
}

func validLimits() resourcecontrol.Limits {
	return resourcecontrol.Limits{MemoryBytes: 64 << 20, MemorySwapBytes: 0, CPUQuotaMicros: 50000, CPUPeriodMicros: 100000, PidsMax: 32}
}

func TestCreateWritesAndVerifiesLimits(t *testing.T) {
	root, m := fixture(t)
	for _, name := range requiredFiles {
		if err := os.WriteFile(filepath.Join(root, "placeholder-"+name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A real cgroup creates control files when the directory is created. The
	// fixture models those files as ordinary files, not kernel enforcement.
	oldMkdir := m.fs
	m.fs = materializingFS{FileSystem: oldMkdir, root: root}
	group, err := m.Create(context.Background(), "job-1", validLimits())
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	for name, want := range map[string]string{
		"memory.max": "67108864", "memory.swap.max": "0", "cpu.max": "50000 100000", "pids.max": "32",
	} {
		got, err := os.ReadFile(filepath.Join(root, "job-1", name))
		if err != nil || strings.TrimSpace(string(got)) != want {
			t.Fatalf("%s = %q, err=%v; want %q", name, got, err, want)
		}
	}
	if err := group.Remove(); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
}

type materializingFS struct {
	FileSystem
	root string
}

func (f materializingFS) Mkdir(name string, perm os.FileMode) error {
	if err := f.FileSystem.Mkdir(name, perm); err != nil {
		return err
	}
	for _, file := range requiredFiles {
		if err := f.FileSystem.WriteFile(filepath.Join(name, file), nil, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func TestCreateFailsClosedWithoutDelegatedControllers(t *testing.T) {
	root, m := fixture(t)
	if err := os.WriteFile(filepath.Join(root, "cgroup.subtree_control"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := m.Create(context.Background(), "job-1", validLimits())
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Create() error = %v, want ErrUnavailable", err)
	}
}

func TestCreateRejectsUnsafeIdentifiers(t *testing.T) {
	_, m := fixture(t)
	for _, id := range []string{"../escape", "/absolute", "has space", "", strings.Repeat("a", 65)} {
		if _, err := m.Create(context.Background(), id, validLimits()); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("Create(%q) error = %v, want ErrUnsafePath", id, err)
		}
	}
}

func TestAttachVerifiesMembershipAndRemoveRequiresEmptyGroup(t *testing.T) {
	root, m := fixture(t)
	m.fs = materializingFS{FileSystem: m.fs, root: root}
	group, err := m.Create(context.Background(), "job-2", validLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err := group.Attach(4242); err != nil {
		t.Fatalf("Attach() error = %v", err)
	}
	ok, err := group.Contains(4242)
	if err != nil || !ok {
		t.Fatalf("Contains() = %v, %v; want true, nil", ok, err)
	}
	if err := group.Remove(); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("Remove() error = %v, want ErrNotEmpty", err)
	}
	if err := os.WriteFile(filepath.Join(root, "job-2", "cgroup.procs"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := group.Remove(); err != nil {
		t.Fatalf("Remove() after emptying group: %v", err)
	}
}

func TestCreateHonorsCancelledContext(t *testing.T) {
	_, m := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Create(ctx, "job-3", validLimits()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Create() error = %v, want context.Canceled", err)
	}
}
