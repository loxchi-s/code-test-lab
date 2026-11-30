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
	fs := testFS{FileSystem: osFileSystem{}, root: root}
	m, err := New(root, fs)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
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
		if err := os.WriteFile(filepath.Join(name, file), nil, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (f materializingFS) OpenDirectory(name string) (*os.File, error) {
	return os.Open(name)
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

func TestOpenLaunchTargetReturnsDirectoryDescriptor(t *testing.T) {
	root, m := fixture(t)
	m.fs = materializingFS{FileSystem: m.fs, root: root}
	group, err := m.Create(context.Background(), "job-launch-target", validLimits())
	if err != nil {
		t.Fatal(err)
	}
	target, err := group.OpenLaunchTarget()
	if err != nil {
		t.Fatalf("OpenLaunchTarget() error = %v", err)
	}
	if target.FileDescriptor() < 0 {
		t.Fatalf("FileDescriptor() = %d, want non-negative descriptor", target.FileDescriptor())
	}
	if err := target.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := group.Remove(); err != nil {
		t.Fatalf("Remove() after closing launch target: %v", err)
	}
}

func TestContainsAndRemoveRequireEmptyGroup(t *testing.T) {
	root, m := fixture(t)
	m.fs = materializingFS{FileSystem: m.fs, root: root}
	group, err := m.Create(context.Background(), "job-2", validLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "job-2", "cgroup.procs"), []byte("4242\n"), 0o600); err != nil {
		t.Fatal(err)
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

type nonCgroupFS struct{ FileSystem }

func (nonCgroupFS) IsCgroup2(string) (bool, error) { return false, nil }

type faultFS struct {
	FileSystem
	writePath    string
	writeErr     error
	readPath     string
	readErr      error
	statPath     string
	statErr      error
	mismatchPath string
	removeErr    error
}

func (f faultFS) WriteControl(name string, data []byte) error {
	if f.writePath != "" && strings.HasSuffix(name, f.writePath) {
		return f.writeErr
	}
	return f.FileSystem.WriteControl(name, data)
}

func (f faultFS) ReadFile(name string) ([]byte, error) {
	if f.readPath != "" && strings.HasSuffix(name, f.readPath) {
		return nil, f.readErr
	}
	if f.mismatchPath != "" && strings.HasSuffix(name, f.mismatchPath) {
		return []byte("unexpected"), nil
	}
	return f.FileSystem.ReadFile(name)
}

func (f faultFS) Lstat(name string) (os.FileInfo, error) {
	if f.statPath != "" && strings.HasSuffix(name, f.statPath) {
		return nil, f.statErr
	}
	return f.FileSystem.Lstat(name)
}

func (f faultFS) Remove(name string) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	return f.FileSystem.Remove(name)
}

func TestCreatePreservesControllerReadError(t *testing.T) {
	root, _ := fixture(t)
	readErr := errors.New("controller read failed")
	m, err := New(root, faultFS{
		FileSystem: testFS{FileSystem: osFileSystem{}, root: root},
		readPath:   "cgroup.controllers",
		readErr:    readErr,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Create(context.Background(), "job-controller-read-fail", validLimits())
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, readErr) {
		t.Fatalf("Create() error = %v, want ErrUnavailable and underlying read error", err)
	}
}

func TestCreatePreservesControlFileStatError(t *testing.T) {
	root, _ := fixture(t)
	statErr := errors.New("control file stat failed")
	base := materializingFS{FileSystem: testFS{FileSystem: osFileSystem{}, root: root}, root: root}
	m, err := New(root, faultFS{
		FileSystem: base,
		statPath:   "memory.max",
		statErr:    statErr,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Create(context.Background(), "job-control-stat-fail", validLimits())
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, statErr) {
		t.Fatalf("Create() error = %v, want ErrUnavailable and underlying stat error", err)
	}
	if _, statErr := os.Lstat(filepath.Join(root, "job-control-stat-fail")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("failed group remains after rollback: %v", statErr)
	}
}

func TestNewRejectsNonCgroupFilesystem(t *testing.T) {
	root := t.TempDir()
	_, err := New(root, nonCgroupFS{FileSystem: osFileSystem{}})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("New() error = %v, want ErrUnavailable", err)
	}
}

func TestNewRejectsSymlinkRoot(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "cgroup-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	_, err := New(link, osFileSystem{})
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("New() error = %v, want ErrUnsafePath", err)
	}
}

func TestCreateRollsBackAfterLimitWriteFailure(t *testing.T) {
	root, _ := fixture(t)
	base := materializingFS{FileSystem: testFS{FileSystem: osFileSystem{}, root: root}, root: root}
	m, err := New(root, faultFS{FileSystem: base, writePath: "memory.max", writeErr: os.ErrPermission})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Create(context.Background(), "job-write-fail", validLimits())
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("Create() error = %v, want permission error", err)
	}
	if _, statErr := os.Lstat(filepath.Join(root, "job-write-fail")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("failed group remains after rollback: stat error = %v", statErr)
	}
}

func TestCreateRollsBackAfterReadBackMismatch(t *testing.T) {
	root, _ := fixture(t)
	base := materializingFS{FileSystem: testFS{FileSystem: osFileSystem{}, root: root}, root: root}
	m, err := New(root, faultFS{FileSystem: base, mismatchPath: "memory.max"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Create(context.Background(), "job-readback-fail", validLimits())
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Create() error = %v, want ErrUnavailable", err)
	}
	if _, statErr := os.Lstat(filepath.Join(root, "job-readback-fail")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("failed group remains after rollback: stat error = %v", statErr)
	}
}

func TestCreateReportsRollbackFailure(t *testing.T) {
	root, _ := fixture(t)
	base := materializingFS{FileSystem: testFS{FileSystem: osFileSystem{}, root: root}, root: root}
	rollbackErr := errors.New("rollback denied")
	m, err := New(root, faultFS{FileSystem: base, writePath: "memory.max", writeErr: os.ErrPermission, removeErr: rollbackErr})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Create(context.Background(), "job-rollback-fail", validLimits())
	if !errors.Is(err, os.ErrPermission) || !errors.Is(err, rollbackErr) {
		t.Fatalf("Create() error = %v, want write and rollback errors", err)
	}
}

type directoryControlFS struct{ FileSystem }

func (f directoryControlFS) Mkdir(name string, perm os.FileMode) error {
	if err := (materializingFS{FileSystem: f.FileSystem}).Mkdir(name, perm); err != nil {
		return err
	}
	control := filepath.Join(name, "memory.max")
	if err := os.Remove(control); err != nil {
		return err
	}
	return os.Mkdir(control, 0o700)
}

type cancelAfterFirstWriteFS struct {
	FileSystem
	cancel context.CancelFunc
	writes int
}

func (f *cancelAfterFirstWriteFS) WriteControl(name string, data []byte) error {
	if err := f.FileSystem.WriteControl(name, data); err != nil {
		return err
	}
	if strings.HasSuffix(name, "memory.max") {
		f.writes++
		f.cancel()
	}
	return nil
}

func TestCreateRejectsNonRegularControlFileAndRollsBack(t *testing.T) {
	root, _ := fixture(t)
	base := testFS{FileSystem: osFileSystem{}, root: root}
	m, err := New(root, directoryControlFS{FileSystem: base})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Create(context.Background(), "job-special-file", validLimits())
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("Create() error = %v, want ErrUnsafePath", err)
	}
	if _, statErr := os.Lstat(filepath.Join(root, "job-special-file")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("invalid group remains after rollback: %v", statErr)
	}
}

func TestCreateRollsBackWhenContextCancelledDuringProvisioning(t *testing.T) {
	root, _ := fixture(t)
	base := materializingFS{FileSystem: testFS{FileSystem: osFileSystem{}, root: root}, root: root}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	faults := &cancelAfterFirstWriteFS{FileSystem: base, cancel: cancel}
	m, err := New(root, faults)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Create(ctx, "job-cancelled", validLimits())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Create() error = %v, want context.Canceled", err)
	}
	if _, statErr := os.Lstat(filepath.Join(root, "job-cancelled")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cancelled group remains after rollback: %v", statErr)
	}
}

func TestRemoveFailsClosedWhenFilesystemChanges(t *testing.T) {
	root, m := fixture(t)
	m.fs = materializingFS{FileSystem: m.fs, root: root}
	g, err := m.Create(context.Background(), "job-mount-change", validLimits())
	if err != nil {
		t.Fatal(err)
	}
	changed := &mountSwitchFS{FileSystem: m.fs}
	g.(*group).fs = changed
	if err := g.Remove(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Remove() error = %v, want ErrUnavailable", err)
	}
}

type mountSwitchFS struct{ FileSystem }

func (mountSwitchFS) IsCgroup2(string) (bool, error) { return false, nil }

func TestCreateRejectsNilContext(t *testing.T) {
	_, m := fixture(t)
	if _, err := m.Create(nil, "job-nil-context", validLimits()); err == nil {
		t.Fatal("Create(nil, ...) unexpectedly succeeded")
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
