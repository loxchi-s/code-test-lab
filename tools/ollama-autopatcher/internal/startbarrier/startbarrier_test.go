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

type fakeLauncher struct {
	process *fakeProcess
	err     error
	events  *[]string
}

func (l fakeLauncher) StartBlocked(context.Context) (BlockedProcess, error) {
	*l.events = append(*l.events, "start-blocked")
	return l.process, l.err
}

type fakeGroup struct {
	attachErr   error
	contains    bool
	containsErr error
	afterAttach func()
	events      *[]string
}

func (g *fakeGroup) Attach(int) error {
	*g.events = append(*g.events, "attach")
	if g.afterAttach != nil {
		g.afterAttach()
	}
	return g.attachErr
}
func (g *fakeGroup) Contains(int) (bool, error) {
	*g.events = append(*g.events, "contains")
	return g.contains, g.containsErr
}
func (*fakeGroup) Remove() error { return nil }

func setup() (*fakeProcess, *fakeGroup, *[]string) {
	events := []string{}
	process := &fakeProcess{pid: 1234, events: &events}
	group := &fakeGroup{contains: true, events: &events}
	return process, group, &events
}

func TestStartAttachesAndVerifiesBeforeRelease(t *testing.T) {
	process, group, events := setup()
	got, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if got != process || !process.released || process.aborted {
		t.Fatalf("unexpected process state: got=%v released=%v aborted=%v", got, process.released, process.aborted)
	}
	want := []string{"start-blocked", "verify-alive", "attach", "contains", "verify-alive", "release"}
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
	want := []string{"start-blocked", "verify-alive", "attach", "contains", "abort"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartAbortsWhenAttachFails(t *testing.T) {
	process, group, events := setup()
	attachErr := errors.New("attach denied")
	group.attachErr = attachErr
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, attachErr) || process.released || !process.aborted {
		t.Fatalf("error=%v released=%v aborted=%v", err, process.released, process.aborted)
	}
	want := []string{"start-blocked", "verify-alive", "attach", "abort"}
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

func TestStartAbortsWhenIdentityIsLostBeforeAttach(t *testing.T) {
	process, group, events := setup()
	identityErr := errors.New("pidfd reports process exited")
	process.aliveErr = identityErr
	process.aliveErrAt = 1
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, identityErr) || process.released || !process.aborted {
		t.Fatalf("error=%v released=%v aborted=%v", err, process.released, process.aborted)
	}
	want := []string{"start-blocked", "verify-alive", "abort"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartAbortsWhenIdentityIsLostAfterAttach(t *testing.T) {
	process, group, events := setup()
	identityErr := errors.New("pidfd reports process exited")
	process.aliveErr = identityErr
	process.aliveErrAt = 2
	_, err := Start(context.Background(), fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, identityErr) || process.released || !process.aborted {
		t.Fatalf("error=%v released=%v aborted=%v", err, process.released, process.aborted)
	}
	want := []string{"start-blocked", "verify-alive", "attach", "contains", "verify-alive", "abort"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
	}
}

func TestStartAbortsWhenContextCancelledAfterAttach(t *testing.T) {
	process, group, events := setup()
	ctx, cancel := context.WithCancel(context.Background())
	group.afterAttach = cancel
	_, err := Start(ctx, fakeLauncher{process: process, events: events}, group)
	if !errors.Is(err, context.Canceled) || process.released || !process.aborted {
		t.Fatalf("error=%v released=%v aborted=%v", err, process.released, process.aborted)
	}
	want := []string{"start-blocked", "verify-alive", "attach", "abort"}
	if !reflect.DeepEqual(*events, want) {
		t.Fatalf("events = %v, want %v", *events, want)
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
	if !errors.Is(err, launchErr) || !process.aborted || process.released {
		t.Fatalf("error=%v aborted=%v released=%v", err, process.aborted, process.released)
	}
}

func TestStartRejectsNilProcess(t *testing.T) {
	events := []string{}
	group := &fakeGroup{contains: true, events: &events}
	_, err := Start(context.Background(), fakeLauncher{events: &events}, group)
	if !errors.Is(err, ErrInvalidProcess) {
		t.Fatalf("Start() error = %v, want ErrInvalidProcess", err)
	}
}

func TestStartRejectsTypedNilProcess(t *testing.T) {
	events := []string{}
	group := &fakeGroup{contains: true, events: &events}
	var process *fakeProcess
	_, err := Start(context.Background(), fakeLauncher{process: process, events: &events}, group)
	if !errors.Is(err, ErrInvalidProcess) {
		t.Fatalf("Start() error = %v, want ErrInvalidProcess", err)
	}
}

func TestStartRejectsNilDependencies(t *testing.T) {
	events := []string{}
	process := &fakeProcess{pid: 1234, events: &events}
	launcher := fakeLauncher{process: process, events: &events}
	group := &fakeGroup{contains: true, events: &events}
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
