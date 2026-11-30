// Package bubblewrap builds fixed Bubblewrap arguments from validated,
// descriptor-pinned isolation policy. It does not start a process.
package bubblewrap

import (
	"errors"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/isolationpolicy"
)

var ErrInvalidPinnedPlan = errors.New("invalid pinned Bubblewrap mount plan")

// MountArguments contains the fixed mount and namespace argument prefix plus
// borrowed descriptors for os/exec.Cmd.ExtraFiles. The PinnedPlan must remain
// open until the child has completed Bubblewrap setup.
type MountArguments struct {
	args       []string
	extraFiles []*os.File
}

// Args returns a defensive copy of the fixed argument prefix. The caller must
// append "--" and a trusted absolute command path; never append model output.
func (m MountArguments) Args() []string {
	return append([]string(nil), m.args...)
}

// ExtraFiles returns borrowed descriptors in child-FD order (3+i). The owner
// must keep the PinnedPlan open and must not close these files independently.
func (m MountArguments) ExtraFiles() []*os.File {
	return append([]*os.File(nil), m.extraFiles...)
}

// BuildMountArguments creates the mandatory namespace and mount prefix. It
// accepts no raw flags, paths, mount options, or command strings from callers.
func BuildMountArguments(pinned *isolationpolicy.PinnedPlan, tmpfsBytes int64) (MountArguments, error) {
	if pinned == nil || tmpfsBytes <= 0 || tmpfsBytes > isolationpolicy.MaxTmpfsBytes {
		return MountArguments{}, ErrInvalidPinnedPlan
	}
	mounts := pinned.Mounts()
	files := pinned.ExtraFiles()
	if len(mounts) < 2 || len(mounts) != len(files) {
		return MountArguments{}, ErrInvalidPinnedPlan
	}

	workspaceCount := 0
	targets := []string{"/tmp", "/proc", "/dev"}
	for _, mount := range mounts {
		if mount.FileDescriptor() < 0 || mount.Target() == "" || path.Clean(mount.Target()) != mount.Target() {
			return MountArguments{}, ErrInvalidPinnedPlan
		}
		if mount.IsWorkspace() {
			workspaceCount++
			if mount.Target() != "/workspace" {
				return MountArguments{}, ErrInvalidPinnedPlan
			}
		} else if !allowedRuntimeTarget(mount.Target()) {
			return MountArguments{}, ErrInvalidPinnedPlan
		}
		targets = append(targets, mount.Target())
	}
	if workspaceCount != 1 {
		return MountArguments{}, ErrInvalidPinnedPlan
	}

	directories := parentDirectories(targets)
	args := []string{
		"--unshare-user",
		"--unshare-pid",
		"--unshare-ipc",
		"--unshare-uts",
		"--unshare-net",
		"--new-session",
		"--die-with-parent",
		"--clearenv",
	}
	for _, directory := range directories {
		args = append(args, "--dir", directory)
	}

	for i, mount := range mounts {
		childFD := strconv.Itoa(3 + i)
		if mount.IsWorkspace() {
			args = append(args, "--bind-fd", childFD, mount.Target())
		} else {
			args = append(args, "--ro-bind-fd", childFD, mount.Target())
		}
	}
	args = append(args,
		"--size", strconv.FormatInt(tmpfsBytes, 10),
		"--tmpfs", "/tmp",
		"--proc", "/proc",
		"--dev", "/dev",
		"--chdir", "/workspace",
	)
	return MountArguments{args: args, extraFiles: files}, nil
}

func parentDirectories(targets []string) []string {
	set := make(map[string]struct{})
	for _, target := range targets {
		for current := target; current != "/" && current != "."; current = path.Dir(current) {
			set[current] = struct{}{}
		}
	}
	directories := make([]string, 0, len(set))
	for directory := range set {
		directories = append(directories, directory)
	}
	sort.Slice(directories, func(i, j int) bool {
		leftDepth := strings.Count(directories[i], "/")
		rightDepth := strings.Count(directories[j], "/")
		if leftDepth == rightDepth {
			return directories[i] < directories[j]
		}
		return leftDepth < rightDepth
	})
	return directories
}

func allowedRuntimeTarget(target string) bool {
	roots := [...]string{"/usr", "/bin", "/sbin", "/lib", "/lib64", "/opt", "/etc/ssl", "/etc/alternatives"}
	for _, root := range roots {
		if target == root || strings.HasPrefix(target, root+"/") {
			return true
		}
	}
	return false
}

