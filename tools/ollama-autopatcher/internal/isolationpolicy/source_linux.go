//go:build linux

package isolationpolicy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func openPinnedDirectory(name string, workspace bool) (*os.File, error) {
	if name == "" || !filepath.IsAbs(name) || filepath.Clean(name) != name || name == string(os.PathSeparator) {
		return nil, fmt.Errorf("%w: source must be a clean absolute path below /", ErrInvalidMountPlan)
	}

	fd, err := syscall.Open(string(os.PathSeparator), syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open filesystem root: %w", err)
	}
	components := strings.Split(strings.TrimPrefix(name, string(os.PathSeparator)), string(os.PathSeparator))
	for _, component := range components {
		if component == "" || component == "." || component == ".." {
			return nil, errors.Join(fmt.Errorf("%w: invalid source path component", ErrInvalidMountPlan), syscall.Close(fd))
		}
		nextFD, openErr := syscall.Openat(fd, component, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		closeErr := syscall.Close(fd)
		if openErr != nil {
			return nil, errors.Join(fmt.Errorf("open source component %q without symlink traversal: %w", component, openErr), closeErr)
		}
		if closeErr != nil {
			return nil, errors.Join(fmt.Errorf("close source parent descriptor: %w", closeErr), syscall.Close(nextFD))
		}
		fd = nextFD
	}

	file := os.NewFile(uintptr(fd), name)
	if file == nil {
		return nil, errors.Join(errors.New("wrap pinned source descriptor"), syscall.Close(fd))
	}
	info, err := file.Stat()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("stat pinned source: %w", err), file.Close())
	}
	if !info.IsDir() {
		return nil, errors.Join(fmt.Errorf("%w: mount source is not a directory", ErrInvalidMountPlan), file.Close())
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, errors.Join(errors.New("pinned source metadata is unavailable"), file.Close())
	}
	if workspace {
		if stat.Uid != uint32(os.Geteuid()) || info.Mode().Perm()&0o077 != 0 {
			return nil, errors.Join(fmt.Errorf("%w: workspace must be owned by the current user and inaccessible to group/other", ErrInvalidMountPlan), file.Close())
		}
	} else if stat.Uid != 0 || info.Mode().Perm()&0o022 != 0 {
		return nil, errors.Join(fmt.Errorf("%w: runtime source must be root-owned and not group/world writable", ErrInvalidMountPlan), file.Close())
	}
	return file, nil
}
