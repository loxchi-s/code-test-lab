//go:build linux

package cgroupv2

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

const cgroup2SuperMagic = 0x63677270

func (osFileSystem) IsCgroup2(name string) (bool, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(name, &stat); err != nil {
		return false, err
	}
	return uint64(stat.Type) == cgroup2SuperMagic, nil
}

func (osFileSystem) OpenDirectory(name string) (*os.File, error) {
	fd, err := syscall.Open(name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	if file == nil {
		closeErr := syscall.Close(fd)
		return nil, errors.Join(fmt.Errorf("wrap cgroup directory descriptor"), closeErr)
	}
	return file, nil
}
