//go:build linux

package cgroupv2

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

const testMaxControlFileBytes = 1 << 20

func newTestLinuxRootHandle(t *testing.T, root string) RootHandle {
	t.Helper()
	file, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	handle := &linuxRootHandle{file: file}
	t.Cleanup(func() { _ = handle.Close() })
	return handle
}

func openTestRoot(t *testing.T, name string, content []byte) RootHandle {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, name), content, 0o600); err != nil {
		t.Fatal(err)
	}
	return newTestLinuxRootHandle(t, root)
}

func TestLinuxRootHandleReadControlRegularFile(t *testing.T) {
	want := []byte("cpu.max\n")
	handle := openTestRoot(t, "cpu.max", want)

	got, err := handle.ReadControl("cpu.max")
	if err != nil {
		t.Fatalf("ReadControl() error = %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("ReadControl() = %q, want %q", got, want)
	}
}

func TestLinuxRootHandleReadControlRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.WriteFile(target, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "cpu.max")); err != nil {
		t.Fatal(err)
	}
	handle := newTestLinuxRootHandle(t, root)

	if _, err := handle.ReadControl("cpu.max"); err == nil {
		t.Fatal("ReadControl() followed a symlink")
	}
}

func TestLinuxRootHandleReadControlRejectsDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "cpu.max"), 0o700); err != nil {
		t.Fatal(err)
	}
	handle := newTestLinuxRootHandle(t, root)

	if _, err := handle.ReadControl("cpu.max"); err == nil {
		t.Fatal("ReadControl() accepted a directory")
	}
}

func TestLinuxRootHandleReadControlRejectsFIFOWithoutBlocking(t *testing.T) {
	root := t.TempDir()
	fifo := filepath.Join(root, "cpu.max")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	handle := newTestLinuxRootHandle(t, root)

	done := make(chan error, 1)
	go func() {
		_, err := handle.ReadControl("cpu.max")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ReadControl() accepted a FIFO")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReadControl() blocked while opening a FIFO")
	}
}

func TestLinuxRootHandleReadControlRejectsOversizedFile(t *testing.T) {
	handle := openTestRoot(t, "cpu.max", bytes.Repeat([]byte("x"), testMaxControlFileBytes+1))

	if _, err := handle.ReadControl("cpu.max"); err == nil {
		t.Fatal("ReadControl() accepted a control file larger than 1 MiB")
	}
}

func TestLinuxRootHandleReadControlConcurrentClose(t *testing.T) {
	handle := openTestRoot(t, "cpu.max", []byte("1000 10000"))
	var wg sync.WaitGroup
	errs := make(chan error, 64)

	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_, err := handle.ReadControl("cpu.max")
				if err != nil && !errors.Is(err, os.ErrClosed) {
					errs <- err
					return
				}
			}
		}()
	}
	time.Sleep(5 * time.Millisecond)
	if err := handle.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("unexpected concurrent ReadControl() error: %v", err)
	}
	if _, err := handle.ReadControl("cpu.max"); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("ReadControl() after Close() error = %v, want os.ErrClosed", err)
	}
}
