// Package startbarrier coordinates the fail-closed launch of a blocked
// sandbox process directly into a verified resource-control group.
package startbarrier

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/resourcecontrol"
)

var (
	ErrInvalidDependency = errors.New("invalid start barrier dependency")
	ErrInvalidProcess    = errors.New("invalid blocked process")
	ErrInvalidTarget     = errors.New("invalid cgroup launch target")
	ErrMembership        = errors.New("blocked process is not verified in resource group")
)

// BlockedProcess represents a trusted launcher that cannot execute the sandbox
// command until Release succeeds. VerifyAlive must use an identity-pinned
// process handle (pidfd on Linux), not a numeric PID lookup.
//
// Abort must synchronously terminate and reap the launcher, be safe after a
// partially successful Release, and use its own bounded cleanup deadline rather
// than relying on the possibly-cancelled request context.
type BlockedProcess interface {
	PID() int
	VerifyAlive() error
	Release() error
	Abort() error
}

// Launcher must create the trusted sandbox launcher directly inside target's
// cgroup using an atomic kernel launch primitive (clone3 with
// CLONE_INTO_CGROUP on Linux). It must acquire a pidfd as part of process
// creation, keep the sandbox command blocked, and never fall back to a
// post-start cgroup.procs write.
type Launcher interface {
	StartBlocked(ctx context.Context, target resourcecontrol.LaunchTarget) (BlockedProcess, error)
}

// Start opens a cgroup launch handle, atomically starts the blocked launcher
// inside that cgroup, verifies membership and the identity-pinned process, and
// only then releases the gate. It never moves a running process by numeric PID.
func Start(ctx context.Context, launcher Launcher, group resourcecontrol.Group) (BlockedProcess, error) {
	if ctx == nil || isNil(launcher) || isNil(group) {
		return nil, ErrInvalidDependency
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	target, err := group.OpenLaunchTarget()
	if err != nil {
		cause := fmt.Errorf("open cgroup launch target: %w", err)
		if !isNil(target) {
			return nil, errors.Join(cause, target.Close())
		}
		return nil, cause
	}
	if isNil(target) || target.FileDescriptor() < 0 {
		if !isNil(target) {
			return nil, errors.Join(ErrInvalidTarget, target.Close())
		}
		return nil, fmt.Errorf("%w: group returned nil launch target", ErrInvalidTarget)
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, target.Close())
	}

	process, launchErr := launcher.StartBlocked(ctx, target)
	closeErr := target.Close()
	if launchErr != nil {
		cause := fmt.Errorf("start blocked launcher in cgroup: %w", launchErr)
		if !isNil(process) {
			cause = errors.Join(cause, process.Abort())
		}
		return nil, errors.Join(cause, closeErr)
	}
	if isNil(process) {
		return nil, errors.Join(fmt.Errorf("%w: launcher returned nil process", ErrInvalidProcess), closeErr)
	}
	if closeErr != nil {
		return nil, errors.Join(fmt.Errorf("close cgroup launch target: %w", closeErr), process.Abort())
	}

	fail := func(cause error) (BlockedProcess, error) {
		if abortErr := process.Abort(); abortErr != nil {
			return nil, errors.Join(cause, fmt.Errorf("abort blocked launcher: %w", abortErr))
		}
		return nil, cause
	}

	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	pid := process.PID()
	if pid <= 0 {
		return fail(fmt.Errorf("%w: host PID must be positive", ErrInvalidProcess))
	}
	if err := process.VerifyAlive(); err != nil {
		return fail(fmt.Errorf("verify identity-pinned launcher before membership check: %w", err))
	}
	contained, err := group.Contains(pid)
	if err != nil {
		return fail(fmt.Errorf("verify atomically created launcher membership: %w", err))
	}
	if !contained {
		return fail(fmt.Errorf("%w: PID %d", ErrMembership, pid))
	}
	if err := process.VerifyAlive(); err != nil {
		return fail(fmt.Errorf("verify identity-pinned launcher after membership check: %w", err))
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if err := process.Release(); err != nil {
		return fail(fmt.Errorf("release blocked launcher: %w", err))
	}
	return process, nil
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
