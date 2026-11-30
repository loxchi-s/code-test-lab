package cgroupv2

import (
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
	Stat(name string) (os.FileInfo, error)
	Lstat(name string) (os.FileInfo, error)
	Remove(name string) error
}

type osFileSystem struct{}

func (osFileSystem) ReadFile(name string) ([]byte, error) {
	return os.ReadFile(name)
}
func (osFileSystem) WriteFile(name string, data []byte, perm os.FileMode) error {
	return os.WriteFile(name, data, perm)
}
func (osFileSystem) Mkdir(name string, perm os.FileMode) error {
	return os.Mkdir(name, perm)
}
func (osFileSystem) Stat(name string) (os.FileInfo, error) {
	return os.Stat(name)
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
