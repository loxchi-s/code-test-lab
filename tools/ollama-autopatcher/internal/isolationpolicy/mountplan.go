// Package isolationpolicy defines pure validation rules for sandbox isolation plans.
package isolationpolicy

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

const (
	MaxRuntimeMounts = 32
	MaxTmpfsBytes    = int64(1 << 30)

	workspaceTarget = "/workspace"
	tmpfsTarget     = "/tmp"
)

var ErrInvalidMountPlan = errors.New("invalid isolation mount plan")

// ReadOnlyMount describes a host runtime path exposed read-only inside the
// sandbox. Source existence, ownership, file type, and symlink resolution must
// be verified by the Linux adapter immediately before launch.
type ReadOnlyMount struct {
	Source string
	Target string
}

// WorkspaceMount describes the staged candidate workspace. The source must
// refer to the isolated staging copy, never the original repository.
type WorkspaceMount struct {
	Source string
	Target string
}

// TmpfsMount describes bounded private temporary storage.
type TmpfsMount struct {
	Target    string
	SizeBytes int64
}

// MountPlan is deliberately typed: callers cannot supply arbitrary Bubblewrap
// flags, mount options, or shell fragments through this policy boundary.
type MountPlan struct {
	Runtime   []ReadOnlyMount
	Workspace WorkspaceMount
	Tmpfs     TmpfsMount
}

// Validate checks lexical policy only. It does not prove that source paths are
// trusted, immutable, non-symlinked, or mounted with the intended kernel flags.
// The Linux adapter must establish those properties before starting Bubblewrap.
func (p MountPlan) Validate() error {
	if len(p.Runtime) == 0 || len(p.Runtime) > MaxRuntimeMounts {
		return fmt.Errorf("%w: runtime mount count must be between 1 and %d", ErrInvalidMountPlan, MaxRuntimeMounts)
	}
	if err := validateSource(p.Workspace.Source); err != nil {
		return fmt.Errorf("%w: workspace source: %v", ErrInvalidMountPlan, err)
	}
	if p.Workspace.Target != workspaceTarget {
		return fmt.Errorf("%w: workspace target must be %q", ErrInvalidMountPlan, workspaceTarget)
	}
	if p.Tmpfs.Target != tmpfsTarget {
		return fmt.Errorf("%w: tmpfs target must be %q", ErrInvalidMountPlan, tmpfsTarget)
	}
	if p.Tmpfs.SizeBytes <= 0 || p.Tmpfs.SizeBytes > MaxTmpfsBytes {
		return fmt.Errorf("%w: tmpfs size must be between 1 and %d bytes", ErrInvalidMountPlan, MaxTmpfsBytes)
	}

	targets := make([]string, 0, len(p.Runtime)+2)
	for i, mount := range p.Runtime {
		if err := validateRuntimeSource(mount.Source); err != nil {
			return fmt.Errorf("%w: runtime mount %d source: %v", ErrInvalidMountPlan, i, err)
		}
		if !allowedRuntimeTarget(mount.Target) {
			return fmt.Errorf("%w: runtime mount %d target %q is outside the runtime allowlist", ErrInvalidMountPlan, i, mount.Target)
		}
		targets = append(targets, mount.Target)
	}
	targets = append(targets, p.Workspace.Target, p.Tmpfs.Target)
	if err := validateNonOverlappingTargets(targets); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidMountPlan, err)
	}
	return nil
}

func validateSource(value string) error {
	if value == "" || !path.IsAbs(value) || path.Clean(value) != value || value == "/" {
		return errors.New("source must be a non-root, absolute, clean path")
	}
	return nil
}

func validateRuntimeSource(source string) error {
	if err := validateSource(source); err != nil {
		return err
	}
	if !withinRuntimeRoot(source) && !strings.HasPrefix(source, "/nix/store/") && source != "/nix/store" {
		return errors.New("source is outside the trusted runtime path allowlist")
	}
	return nil
}

func withinRuntimeRoot(value string) bool {
	allowedRoots := [...]string{
		"/usr",
		"/bin",
		"/sbin",
		"/lib",
		"/lib64",
		"/opt",
		"/etc/ssl",
		"/etc/alternatives",
	}
	for _, root := range allowedRoots {
		if value == root || strings.HasPrefix(value, root+"/") {
			return true
		}
	}
	return false
}

func allowedRuntimeTarget(target string) bool {
	if target == "" || !path.IsAbs(target) || path.Clean(target) != target || target == "/" {
		return false
	}
	allowedRoots := [...]string{
		"/usr",
		"/bin",
		"/sbin",
		"/lib",
		"/lib64",
		"/opt",
		"/etc/ssl",
		"/etc/alternatives",
	}
	for _, root := range allowedRoots {
		if target == root || strings.HasPrefix(target, root+"/") {
			return true
		}
	}
	return false
}

func validateNonOverlappingTargets(targets []string) error {
	for i, target := range targets {
		for _, other := range targets[i+1:] {
			if target == other || strings.HasPrefix(other, target+"/") || strings.HasPrefix(target, other+"/") {
				return fmt.Errorf("mount targets %q and %q overlap", target, other)
			}
		}
	}
	return nil
}
