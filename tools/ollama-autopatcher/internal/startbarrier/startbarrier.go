// Package startbarrier coordinates the fail-closed handoff from a blocked
// sandbox launcher to a verified resource-control group.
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
	ErrMembership        = errors.New("blocked process is not verified in resource group")
)

// BlockedProcess represents a trusted launcher that cannot execute the sandbox
// command until Release succeeds. PID must be the host PID written to cgroup.procs.
//
// VerifyAlive must check the identity-pinned process, not merely re-resolve the
// numeric PID. A Linux adapter must acquire and retain a pidfd from process start
// until Release or Abort, preventing PID reuse during cgroup attachment.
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

// Launcher must start only the trusted sandbox launcher in a blocked state.
// It must pin process identity before returning and must not execute the
// requested command before the returned gate is released.
type Launcher interface {
	StartBlocked(ctx context.Context) (BlockedProcess, error)
}

// Start creates the blocked launcher, verifies its pinned identity, attaches it
// to the resource group, independently verifies membership and process identity,
// and only then releases the gate. Any failure after launch aborts and reaps the
// launcher. It never falls back to an unblocked launch.
func Start(ctx context.Context, launcher Launcher, group resourcecontrol.Group) (BlockedProcess, error) {
	if ctx == nil || isNil(launcher) || isNil(group) {
		return nil, ErrInvalidDependency
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	process, err := launcher.StartBlocked(ctx)
	if err != nil {
		if !isNil(process) {
			return nil, errors.Join(fmt.Errorf("start blocked launcher: %w", err), process.Abort())
		}
		return nil, fmt.Errorf("start blocked launcher: %w", err)
	}
	if isNil(process) {
		return nil, fmt.Errorf("%w: launcher returned nil process", ErrInvalidProcess)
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
		return fail(fmt.Errorf("verify pinned launcher identity before attach: %w", err))
	}
	if err := group.Attach(pid); err != nil {
		return fail(fmt.Errorf("attach blocked launcher to resource group: %w", err))
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}

	contained, err := group.Contains(pid)
	if err != nil {
		return fail(fmt.Errorf("verify blocked launcher membership: %w", err))
	}
	if !contained {
		return fail(fmt.Errorf("%w: PID %d", ErrMembership, pid))
	}
	if err := process.VerifyAlive(); err != nil {
		return fail(fmt.Errorf("verify pinned launcher identity after attach: %w", err))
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
