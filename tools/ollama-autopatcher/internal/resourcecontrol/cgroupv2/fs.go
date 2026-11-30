package cgroupv2

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// FileSystem is injectable so adapter contract tests do not need a mounted
// cgroup filesystem or mutate the host hierarchy.
type FileSystem interface {
	IsCgroup2(name string) (bool, error)
	ReadFile(name string) ([]byte, error)
	WriteFile(name string, data []byte, perm os.FileMode) error
	Mkdir(name string, perm os.FileMode) error
	Lstat(name string) (os.FileInfo, error)
	Remove(name string) error
}

type osFileSystem struct{}

func (osFileSystem) ReadFile(name string) ([]byte, error) {
	return os.ReadFile(name)
}

// WriteFile writes to an existing virtual control file. It deliberately avoids
// O_CREATE and O_TRUNC: cgroupfs control files are kernel interfaces, not
// ordinary files that should be created or truncated by userspace.
func (osFileSystem) WriteFile(name string, data []byte, _ os.FileMode) error {
	file, err := os.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	n, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	return errors.Join(writeErr, closeErr)
}

func (osFileSystem) Mkdir(name string, perm os.FileMode) error {
	return os.Mkdir(name, perm)
}
func (osFileSystem) Lstat(name string) (os.FileInfo, error) {
	return os.Lstat(name)
}
func (osFileSystem) Remove(name string) error {
	return os.Remove(name)
}

func join(root, name string) string {
	return filepath.Join(root, name)
}
