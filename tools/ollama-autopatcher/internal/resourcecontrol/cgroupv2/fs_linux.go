//go:build linux

package cgroupv2

import "syscall"

const cgroup2SuperMagic = 0x63677270

func (osFileSystem) IsCgroup2(name string) (bool, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(name, &stat); err != nil {
		return false, err
	}
	return uint64(stat.Type) == cgroup2SuperMagic, nil
}
