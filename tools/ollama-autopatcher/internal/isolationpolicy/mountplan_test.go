package isolationpolicy

import (
	"errors"
	"testing"
)

func validMountPlan() MountPlan {
	return MountPlan{
		Runtime: []ReadOnlyMount{
			{Source: "/usr", Target: "/usr"},
			{Source: "/lib", Target: "/lib"},
		},
		Workspace: WorkspaceMount{Source: "/var/tmp/candidate-123", Target: workspaceTarget},
		Tmpfs:     TmpfsMount{Target: tmpfsTarget, SizeBytes: 64 << 20},
	}
}

func TestMountPlanValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*MountPlan)
		want   bool
	}{
		{name: "valid typed plan"},
		{name: "no runtime mounts", mutate: func(p *MountPlan) { p.Runtime = nil }, want: true},
		{name: "too many runtime mounts", mutate: func(p *MountPlan) {
			p.Runtime = make([]ReadOnlyMount, MaxRuntimeMounts+1)
			for i := range p.Runtime {
				p.Runtime[i] = ReadOnlyMount{Source: "/runtime", Target: "/usr"}
			}
		}, want: true},
		{name: "relative runtime source", mutate: func(p *MountPlan) { p.Runtime[0].Source = "usr" }, want: true},
		{name: "runtime source outside allowlist", mutate: func(p *MountPlan) { p.Runtime[0].Source = "/etc/shadow" }, want: true},
		{name: "runtime source in temporary directory", mutate: func(p *MountPlan) { p.Runtime[0].Source = "/tmp/untrusted-runtime" }, want: true},
		{name: "root runtime source", mutate: func(p *MountPlan) { p.Runtime[0].Source = "/" }, want: true},
		{name: "unclean runtime source", mutate: func(p *MountPlan) { p.Runtime[0].Source = "/usr/../etc" }, want: true},
		{name: "unapproved runtime target", mutate: func(p *MountPlan) { p.Runtime[0].Target = "/etc" }, want: true},
		{name: "runtime target traversal", mutate: func(p *MountPlan) { p.Runtime[0].Target = "/usr/../etc/ssl" }, want: true},
		{name: "overlapping runtime targets", mutate: func(p *MountPlan) {
			p.Runtime[1].Target = "/usr/lib"
		}, want: true},
		{name: "duplicate runtime targets", mutate: func(p *MountPlan) {
			p.Runtime[1].Target = "/usr"
		}, want: true},
		{name: "workspace source relative", mutate: func(p *MountPlan) { p.Workspace.Source = "candidate" }, want: true},
		{name: "workspace target redirected", mutate: func(p *MountPlan) { p.Workspace.Target = "/home" }, want: true},
		{name: "tmpfs target redirected", mutate: func(p *MountPlan) { p.Tmpfs.Target = "/var/tmp" }, want: true},
		{name: "tmpfs zero", mutate: func(p *MountPlan) { p.Tmpfs.SizeBytes = 0 }, want: true},
		{name: "tmpfs exceeds hard cap", mutate: func(p *MountPlan) { p.Tmpfs.SizeBytes = MaxTmpfsBytes + 1 }, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := validMountPlan()
			if tt.mutate != nil {
				tt.mutate(&plan)
			}
			err := plan.Validate()
			if tt.want && !errors.Is(err, ErrInvalidMountPlan) {
				t.Fatalf("Validate() error = %v, want ErrInvalidMountPlan", err)
			}
			if !tt.want && err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
		})
	}
}

func TestMountPlanValidateDoesNotMutateInput(t *testing.T) {
	plan := validMountPlan()
	before := append([]ReadOnlyMount(nil), plan.Runtime...)
	if err := plan.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	for i := range before {
		if plan.Runtime[i] != before[i] {
			t.Fatalf("Validate() mutated runtime mount %d", i)
		}
	}
}

func TestValidateNonOverlappingTargets(t *testing.T) {
	if err := validateNonOverlappingTargets([]string{"/usr", "/lib", "/workspace", "/tmp"}); err != nil {
		t.Fatalf("non-overlapping targets rejected: %v", err)
	}
	if err := validateNonOverlappingTargets([]string{"/usr", "/usr/bin"}); err == nil {
		t.Fatal("overlapping targets accepted")
	}
}
