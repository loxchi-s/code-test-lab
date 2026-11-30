//go:build !linux

package cgroupv2

import "fmt"

// OpenRootHandle is unavailable outside Linux; this adapter fails closed.
func OpenRootHandle(string) (RootHandle, error) {
	return nil, fmt.Errorf("cgroup v2 descriptor handles are supported only on Linux")
}
