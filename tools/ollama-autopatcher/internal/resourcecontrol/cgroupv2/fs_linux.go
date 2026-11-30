//go:build linux

package cgroupv2

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// OpenDirectory walks every path component with O_NOFOLLOW. Applying
// O_NOFOLLOW only to the final component would still permit symlinked parents.
func (osFileSystem) OpenDirectory(name string) (*os.File, error) {
	if !filepath.IsAbs(name) || filepath.Clean(name) != name || name == string(os.PathSeparator) {
		return nil, fmt.Errorf("%w: directory path must be clean, absolute, and below /", ErrUnsafePath)
	}

	fd, err := syscall.Open(string(os.PathSeparator), syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open filesystem root: %w", err)
	}
	components := strings.Split(strings.TrimPrefix(name, string(os.PathSeparator)), string(os.PathSeparator))
	for _, component := range components {
		if component == "" || component == "." || component == ".." {
			return nil, errors.Join(fmt.Errorf("%w: invalid directory component", ErrUnsafePath), syscall.Close(fd))
		}
		nextFD, openErr := syscall.Openat(fd, component, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		closeErr := syscall.Close(fd)
		if openErr != nil {
			return nil, errors.Join(fmt.Errorf("open directory component %q: %w", component, openErr), closeErr)
		}
		if closeErr != nil {
			return nil, errors.Join(fmt.Errorf("close parent directory descriptor: %w", closeErr), syscall.Close(nextFD))
		}
		fd = nextFD
	}

	var stat syscall.Statfs_t
	if err := syscall.Fstatfs(fd, &stat); err != nil {
		return nil, errors.Join(fmt.Errorf("identify opened cgroup filesystem: %w", err), syscall.Close(fd))
	}
	if uint64(stat.Type) != cgroup2SuperMagic {
		return nil, errors.Join(fmt.Errorf("%w: opened directory is not on cgroup v2", ErrUnavailable), syscall.Close(fd))
	}

	file := os.NewFile(uintptr(fd), name)
	if file == nil {
		closeErr := syscall.Close(fd)
		return nil, errors.Join(fmt.Errorf("wrap cgroup directory descriptor"), closeErr)
	}
	return file, nil
}
