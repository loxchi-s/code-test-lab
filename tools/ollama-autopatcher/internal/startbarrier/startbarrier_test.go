package startbarrier

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/resourcecontrol"
)

type fakeProcess struct {
	pid         int
	aliveErr    error
	aliveErrAt  int
	releaseErr  error
	abortErr    error
	released    bool
	aborted     bool
	events      *[]string
	aliveChecks int
}

func (p *fakeProcess) PID() int { return p.pid }
func (p *fakeProcess) VerifyAlive() error {
	*p.events = append(*p.events, "verify-alive")
	p.aliveChecks++
	if p.aliveErrAt == 0 || p.aliveChecks == p.aliveErrAt {
		return p.aliveErr
	}
	return nil
}
func (p *fakeProcess) Release() error {
	*p.events = append(*p.events, "release")
	p.released = true
	return p.releaseErr
}
func (p *fakeProcess) Abort() error {
	*p.events = append(*p.events, "abort")
	p.aborted = true
	return p.abortErr
}

type fakeLaunchTarget struct {
	fd       int
	closeErr error
	closed   bool
	events   *[]string
}

func (t *fakeLaunchTarget) FileDescriptor() int { return t.fd }
func (t *fakeLaunchTarget) Close() error {
	*t.events = append(*t.events, "close-launch-target")
	t.closed = true
	return t.closeErr
}

type fakeLauncher struct {
	process *fakeProcess
	err     error
	events  *[]string
}

func (l fakeLauncher) StartBlocked(_ context.Context, target resourcecontrol.LaunchTarget) (BlockedProcess, error) {
	*l.events = append(*l.events, "start-blocked")
	if target.FileDescriptor() < 0 {
		return nil, ErrInvalidTarget
	}
	return l.process, l.err
}

type fakeGroup struct {
	target         *fakeLaunchTarget
	openErr        error
	contains       bool
	containsErr    error
	afterOpen      func()
	afterContains  func()
	events         *[]string
}

func (g *fakeGroup) OpenLaunchTarget() (resourcecontrol.LaunchTarget, error) {
	*g.events = append(*g.events, "open-launch-target")
	if g.afterOpen != nil {
		g.afterOpen()
	}
	return g.target, g.openErr
}
func (g *fakeGroup) Contains(int) (bool, error) {
	*g.events = append(*g.events, "contains")
	if g.afterContains != nil {
		g.afterContains()
	}
	return g.contains, g.containsErr
}
func (*fakeGroup) Remove() error { return nil }

func setup() (*fakeProcess, *fakeGroup, *[]string) {
	events := []string{}
	process := &fakeProcess{pid: 1234, events: &events}
	target := &fakeLaunchTarget{fd: 17, events: &events}
	group := &fakeGroup{target: target, contains: true, events: &events}
	return process, group, &events
}

func TestStartAtomicallyCreatesAndVerifiesBeforeRelease(t *testing.T) {
	process, group, events := setup()
	got, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if got != process || !process.released || process.aborted || !group.target.closed {
		t.Fatalf("unexpected process state: got=%v released=%v aborted=%v targetClosed=%v", got, process.released, process.aborted, group.target.closed)
	}
	want := []string{"open-launch-target", "start-blocked", "close-launch-target", "verify-alive", "contains", "verify-alive", "release"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartDoesNotReleaseWhenMembershipIsFalse(t *testing.T) {
	process, group, events := setup()
	group.contains = false
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, ErrMembership) {
		t.Fatalf("Start() error = %v, want ErrMembership", err)
	}
	if process.released || !process.aborted {
		t.Fatalf("released=%v aborted=%v; want false/true", process.released, process.aborted)
	}
	want := []string{"open-launch-target", "start-blocked", "close-launch-target", "verify-alive", "contains", "abort"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartAbortsWhenMembershipCannotBeRead(t *testing.T) {
	process, group, events := setup()
	readErr := errors.New("membership read failed")
	group.containsErr = readErr
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, readErr) || process.released || !process.aborted {
		t.Fatalf("error=%v released=%v aborted=%v", err, process.released, process.aborted)
	}
}

func TestStartAbortsWhenPinnedIdentityIsLostBeforeMembershipCheck(t *testing.T) {
	process, group, events := setup()
	identityErr := errors.New("pidfd reports process exited")
	process.aliveErr = identityErr
	process.aliveErrAt = 1
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, identityErr) || process.released || !process.aborted {
		t.Fatalf("error=%v released=%v aborted=%v", err, process.released, process.aborted)
	}
	want := []string{"open-launch-target", "start-blocked", "close-launch-target", "verify-alive", "abort"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartAbortsWhenPinnedIdentityIsLostAfterMembershipCheck(t *testing.T) {
	process, group, events := setup()
	identityErr := errors.New("pidfd reports process exited")
	process.aliveErr = identityErr
	process.aliveErrAt = 2
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, identityErr) || process.released || !process.aborted {
		t.Fatalf("error=%v released=%v aborted=%v", err, process.released, process.aborted)
	}
	want := []string{"open-launch-target", "start-blocked", "close-launch-target", "verify-alive", "contains", "verify-alive", "abort"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartAbortsWhenContextCancelledAfterMembershipCheck(t *testing.T) {
	process, group, events := setup()
	ctx, cancel := context.WithCancel(context.Background())
	group.afterContains = cancel
	_, err := Start(ctx, fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, context.Canceled) || process.released || !process.aborted {
		t.Fatalf("error=%v released=%v aborted=%v", err, process.released, process.aborted)
	}
}

func TestStartAbortsWhenReleaseFails(t *testing.T) {
	process, group, events := setup()
	releaseErr := errors.New("release failed")
	process.releaseErr = releaseErr
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, releaseErr) || !process.aborted {
		t.Fatalf("error=%v aborted=%v", err, process.aborted)
	}
}

func TestStartPreservesAbortFailure(t *testing.T) {
	process, group, events := setup()
	abortErr := errors.New("abort failed")
	process.abortErr = abortErr
	group.contains = false
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, ErrMembership) || !errors.Is(err, abortErr) {
		t.Fatalf("Start() error = %v, want membership and abort errors", err)
	}
}

func TestStartRejectsInvalidPIDAndAborts(t *testing.T) {
	process, group, events := setup()
	process.pid = 0
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, ErrInvalidProcess) || !process.aborted || process.released {
		t.Fatalf("error=%v aborted=%v released=%v", err, process.aborted, process.released)
	}
}

func TestStartClosesPartialLaunchTargetWhenOpenFails(t *testing.T) {
	process, group, events := setup()
	openErr := errors.New("open target failed")
	group.openErr = openErr
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, openErr) {
		t.Fatalf("Start() error = %v, want open error", err)
	}
	if !group.target.closed || process.aborted || process.released {
		t.Fatalf("targetClosed=%v aborted=%v released=%v", group.target.closed, process.aborted, process.released)
	}
	want := []string{"open-launch-target", "close-launch-target"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartClosesLaunchTargetWhenContextCancelledAfterOpen(t *testing.T) {
	process, group, events := setup()
	ctx, cancel := context.WithCancel(context.Background())
	group.afterOpen = cancel
	_, err := Start(ctx, fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Start() error = %v, want context.Canceled", err)
	}
	if !group.target.closed || process.aborted || process.released {
		t.Fatalf("targetClosed=%v aborted=%v released=%v", group.target.closed, process.aborted, process.released)
	}
	want := []string{"open-launch-target", "close-launch-target"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartRejectsCancelledContextBeforeLaunch(t *testing.T) {
	process, group, events := setup()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Start(ctx, fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Start() error = %v, want context.Canceled", err)
	}
	if len(*events) != 0 {
		t.Fatalf("unexpected events: %v", *events)
	}
}

func TestStartAbortsUnexpectedProcessReturnedWithLaunchError(t *testing.T) {
	process, group, events := setup()
	launchErr := errors.New("launcher failed after spawn")
	_, err := Start(context.Background(), fakeLauncher{process: process, err: launchErr, events: events}, group)
	if !errors.Is(err, launchErr) || !process.aborted || process.released || !group.target.closed {
		t.Fatalf("error=%v aborted=%v released=%v targetClosed=%v", err, process.aborted, process.released, group.target.closed)
	}
}

func TestStartRejectsNilProcess(t *testing.T) {
	events := []string{}
	target := &fakeLaunchTarget{fd: 17, events: &events}
	group := &fakeGroup{target: target, contains: true, events: &events}
	_, err := Start(context.Background(), fakeLauncher{events: &events}, group)
	if !errors.Is(err, ErrInvalidProcess) {
		t.Fatalf("Start() error = %v, want ErrInvalidProcess", err)
	}
}

func TestStartRejectsTypedNilProcess(t *testing.T) {
	events := []string{}
	target := &fakeLaunchTarget{fd: 17, events: &events}
	group := &fakeGroup{target: target, contains: true, events: &events}
	var process *fakeProcess
	_, err := Start(context.Background(), fakeLauncher{process: process, events: &events}, group)
	if !errors.Is(err, ErrInvalidProcess) {
		t.Fatalf("Start() error = %v, want ErrInvalidProcess", err)
	}
}

func TestStartRejectsNilOrInvalidLaunchTarget(t *testing.T) {
	process, group, events := setup()
	group.target = nil
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, ErrInvalidTarget) {
		t.Fatalf("nil target error = %v", err)
	}
	if process.aborted {
		t.Fatal("launcher ran despite nil target")
	}

	process, group, events = setup()
	group.target.fd = -1
	_, err = Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, ErrInvalidTarget) || process.aborted {
		t.Fatalf("invalid target error=%v aborted=%v", err, process.aborted)
	}
}

func TestStartAbortsWhenLaunchTargetCloseFails(t *testing.T) {
	process, group, events := setup()
	closeErr := errors.New("close launch target failed")
	group.target.closeErr = closeErr
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, closeErr) || !process.aborted || process.released {
		t.Fatalf("error=%v aborted=%v released=%v", err, process.aborted, process.released)
	}
}

func TestStartRejectsNilDependencies(t *testing.T) {
	events := []string{}
	process := &fakeProcess{pid: 1234, events: &events}
	target := &fakeLaunchTarget{fd: 17, events: &events}
	launcher := fakeLauncher{process: process, events: &events}
	group := &fakeGroup{target: target, contains: true, events: &events}
	if _, err := Start(context.Background(), launcher, nil); !errors.Is(err, ErrInvalidDependency) {
		t.Fatalf("nil group error = %v", err)
	}
	if _, err := Start(context.Background(), nil, group); !errors.Is(err, ErrInvalidDependency) {
		t.Fatalf("nil launcher error = %v", err)
	}
	if _, err := Start(nil, launcher, group); !errors.Is(err, ErrInvalidDependency) {
		t.Fatalf("nil context error = %v", err)
	}
}

var _ resourcecontrol.Group = (*fakeGroup)(nil)
