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
	WriteControl(name string, data []byte) error
	Mkdir(name string, perm os.FileMode) error
	Lstat(name string) (os.FileInfo, error)
	OpenDirectory(name string) (*os.File, error)
	Remove(name string) error
}

type osFileSystem struct{}

func (osFileSystem) ReadFile(name string) ([]byte, error) {
	return os.ReadFile(name)
}

// WriteControl writes to an existing cgroup control file without creating or
// truncating it. cgroupfs files are kernel interfaces, not ordinary files.
func (osFileSystem) WriteControl(name string, data []byte) error {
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
