package isolationpolicy

import (
	"errors"
	"fmt"
	"os"
	"sync"
)

// PinnedMount is an already-open directory source for a future mount adapter.
// Its descriptor pins the resolved directory inode; callers must keep the
// PinnedPlan open until the sandbox launcher has completed its mount setup.
type PinnedMount struct {
	file      *os.File
	target    string
	workspace bool
}

// FileDescriptor returns the pinned source descriptor, or -1 when unavailable.
func (m PinnedMount) FileDescriptor() int {
	if m.file == nil {
		return -1
	}
	return int(m.file.Fd())
}

// Target returns the fixed in-sandbox mount target.
func (m PinnedMount) Target() string { return m.target }

// IsWorkspace reports whether this is the staged writable workspace mount.
func (m PinnedMount) IsWorkspace() bool { return m.workspace }

// PinnedPlan owns all opened source descriptors. Close is idempotent.
type PinnedPlan struct {
	mounts []PinnedMount
	once   sync.Once
	err    error
}

// Mounts returns a defensive copy of the pinned mount descriptors.
func (p *PinnedPlan) Mounts() []PinnedMount {
	if p == nil {
		return nil
	}
	return append([]PinnedMount(nil), p.mounts...)
}

// ExtraFiles returns borrowed file handles in the same order as Mounts. The
// caller must not close them; the owning PinnedPlan controls their lifetime.
// os/exec maps these files to child descriptors starting at 3.
func (p *PinnedPlan) ExtraFiles() []*os.File {
	if p == nil {
		return nil
	}
	files := make([]*os.File, 0, len(p.mounts))
	for _, mount := range p.mounts {
		files = append(files, mount.file)
	}
	return files
}

// Close releases every pinned source descriptor.
func (p *PinnedPlan) Close() error {
	if p == nil {
		return nil
	}
	p.once.Do(func() {
		var errs []error
		for i := len(p.mounts) - 1; i >= 0; i-- {
			if p.mounts[i].file != nil {
				if err := p.mounts[i].file.Close(); err != nil {
					errs = append(errs, err)
				}
			}
		}
		p.err = errors.Join(errs...)
	})
	return p.err
}

// OpenPinnedSources validates the policy and opens each source without
// following symlinks. It does not mount anything or launch a process.
func OpenPinnedSources(plan MountPlan) (*PinnedPlan, error) {
	if err := plan.Validate(); err != nil {
		return nil, err
	}
	pinned := &PinnedPlan{mounts: make([]PinnedMount, 0, len(plan.Runtime)+1)}
	fail := func(cause error) (*PinnedPlan, error) {
		return nil, errors.Join(cause, pinned.Close())
	}
	for _, mount := range plan.Runtime {
		file, err := openPinnedDirectory(mount.Source, false)
		if err != nil {
			return fail(fmt.Errorf("runtime mount source %q: %w", mount.Source, err))
		}
		pinned.mounts = append(pinned.mounts, PinnedMount{file: file, target: mount.Target})
	}
	file, err := openPinnedDirectory(plan.Workspace.Source, true)
	if err != nil {
		return fail(fmt.Errorf("workspace mount source %q: %w", plan.Workspace.Source, err))
	}
	pinned.mounts = append(pinned.mounts, PinnedMount{file: file, target: plan.Workspace.Target, workspace: true})
	return pinned, nil
}
