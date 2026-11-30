//go:build !linux

package cgroupv2

import "fmt"

func (osFileSystem) IsCgroup2(string) (bool, error) {
	return false, fmt.Errorf("cgroup v2 is supported only on Linux")
}
