//go:build linux

package sourcelocator

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestExtractWindowRejectsFIFOWithoutBlocking(t *testing.T) {
	root := t.TempDir()
	fifo := filepath.Join(root, "blocked.py")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := ExtractWindow(root, `File "blocked.py", line 1`, 0)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("expected FIFO rejection, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("source locator blocked while opening a FIFO")
	}
}
