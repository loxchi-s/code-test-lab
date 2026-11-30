// Package resourcecontrol defines the application-facing resource-control port.
package resourcecontrol

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrInvalidLimits = errors.New("invalid resource limits")
	ErrInvalidPID    = errors.New("invalid process ID")
)

// Limits are hard cgroup v2 limits. Swap may be zero; other limits must be positive.
type Limits struct {
	MemoryBytes     int64
	MemorySwapBytes int64
	CPUQuotaMicros  int64
	CPUPeriodMicros int64
	PidsMax         int64
}

func (l Limits) Validate() error {
	if l.MemoryBytes <= 0 || l.MemorySwapBytes < 0 ||
		l.CPUQuotaMicros <= 0 || l.CPUPeriodMicros <= 0 || l.PidsMax <= 0 {
		return fmt.Errorf("%w: memory, CPU quota/period and pids must be positive; swap must not be negative", ErrInvalidLimits)
	}
	return nil
}

// LaunchTarget is an open handle to a cgroup v2 directory. Linux launchers
// pass its descriptor to clone3(CLONE_INTO_CGROUP) so the process enters the
// target cgroup atomically at creation time.
type LaunchTarget interface {
	FileDescriptor() int
	Close() error
}

// Group represents one isolated cgroup and exposes a launch handle plus
// read-only membership verification. Moving an already-running process by PID
// is intentionally not part of this port because it is vulnerable to PID reuse.
type Group interface {
	OpenLaunchTarget() (LaunchTarget, error)
	Contains(pid int) (bool, error)
	Remove() error
}

// Manager provisions resource groups without starting or releasing processes.
type Manager interface {
	Create(ctx context.Context, id string, limits Limits) (Group, error)
}
