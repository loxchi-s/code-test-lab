//go:build linux

package cgroupv2

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
)

// OpenRootHandle pins a delegated cgroup v2 root without retaining a path-based
// lookup dependency. The descriptor is validated by OpenDirectory.
func OpenRootHandle(path string) (RootHandle, error) {
	f, err := (osFileSystem{}).OpenDirectory(path)
	if err != nil {
		return nil, err
	}
	return &linuxRootHandle{file: f}, nil
}

type linuxRootHandle struct {
	mu sync.Mutex
	file *os.File
	closed bool
	closeErr error
}

func (h *linuxRootHandle) ReadControl(name string) ([]byte, error) {
	if !validControlName(name) {
		return nil, fmt.Errorf("%w: invalid control-file name", ErrUnsafePath)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.file == nil {
		return nil, os.ErrClosed
	}
	fd, err := syscall.Openat(int(h.file.Fd()), name, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open control file %s relative to pinned root: %w", name, err)
	}
	f := os.NewFile(uintptr(fd), name)
	if f == nil {
		return nil, errors.Join(fmt.Errorf("wrap control-file descriptor"), syscall.Close(fd))
	}
	data, readErr := io.ReadAll(f)
	return data, errors.Join(readErr, f.Close())
}

func (h *linuxRootHandle) CreateGroup(name string) (GroupHandle, error) {
	if !validID(name) {
		return nil, fmt.Errorf("%w: invalid group identifier", ErrUnsafePath)
	}
	return nil, fmt.Errorf("root child creation is not implemented in Phase B")
}

func (h *linuxRootHandle) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return h.closeErr
	}
	h.closed = true
	if h.file != nil {
		h.closeErr = h.file.Close()
		h.file = nil
	}
	return h.closeErr
}

func validControlName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}
