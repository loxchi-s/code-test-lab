//go:build !linux

package cgroupv2

import (
	"fmt"
	"os"
)

func (osFileSystem) IsCgroup2(string) (bool, error) {
	return false, fmt.Errorf("cgroup v2 is supported only on Linux")
}

func (osFileSystem) OpenDirectory(string) (*os.File, error) {
	return nil, fmt.Errorf("cgroup v2 launch handles are supported only on Linux")
}
