package cgroupv2

import "github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/resourcecontrol"

// RootHandle pins the delegated cgroup root. Implementations must resolve
// descendants relative to this pinned handle, never by re-resolving root paths.
type RootHandle interface {
	ReadControl(name string) ([]byte, error)
	CreateGroup(name string) (GroupHandle, error)
	Close() error
}

// GroupHandle pins a single cgroup directory. Implementations must use
// descriptor-relative operations and fail closed after Close.
type GroupHandle interface {
	ReadControl(name string) ([]byte, error)
	WriteControl(name string, data []byte) error
	Contains(pid int) (bool, error)
	OpenLaunchTarget() (resourcecontrol.LaunchTarget, error)
	Remove() error
	Close() error
}

// Handle contract notes:
// - Each handle owns its descriptor; Close is idempotent.
// - Closing a handle must not implicitly close another handle.
// - Calls made after Close must return a deterministic closed-handle error.
// - Concurrent Close and operations must be race-safe; implementations must
//   define synchronization so descriptors are not used after release.
// - Names accepted by methods are single control-file/group components, not paths.
