//go:build linux

package cgroupv2

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/resourcecontrol"
)

const cgroupIntegrationRootEnv = "CODE_TEST_LAB_CGROUP_ROOT"
const cgroupHelperEnv = "CODE_TEST_LAB_CGROUP_HELPER"

func TestCloneIntoCgroupHelper(t *testing.T) {
	if os.Getenv(cgroupHelperEnv) != "1" {
		return
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestClone3PlacesChildInCgroupAtomically(t *testing.T) {
	root := os.Getenv(cgroupIntegrationRootEnv)
	if root == "" {
		t.Skipf("%s is not configured; real cgroup integration test skipped", cgroupIntegrationRootEnv)
	}

	manager, err := New(root, nil)
	if err != nil {
		t.Fatalf("open delegated cgroup root: %v", err)
	}
	groupID := "code-test-lab-clone3-" + strconv.Itoa(os.Getpid())
	group, err := manager.Create(context.Background(), groupID, resourcecontrol.Limits{
		MemoryBytes:     128 << 20,
		MemorySwapBytes: 0,
		CPUQuotaMicros:  100000,
		CPUPeriodMicros: 100000,
		PidsMax:         16,
	})
	if err != nil {
		t.Fatalf("create delegated cgroup: %v", err)
	}
	defer func() {
		if err := group.Remove(); err != nil {
			t.Errorf("remove integration cgroup: %v", err)
		}
	}()

	target, err := group.OpenLaunchTarget()
	if err != nil {
		t.Fatalf("open cgroup launch target: %v", err)
	}

	childStdin, parentWriter, err := os.Pipe()
	if err != nil {
		_ = target.Close()
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCloneIntoCgroupHelper$")
	cmd.Env = []string{cgroupHelperEnv + "=1"}
	cmd.Stdin = childStdin
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	pidfd := -1
	cmd.SysProcAttr = &syscall.SysProcAttr{
		UseCgroupFD: true,
		CgroupFD:    target.FileDescriptor(),
		PidFD:       &pidfd,
	}

	if err := cmd.Start(); err != nil {
		_ = childStdin.Close()
		_ = parentWriter.Close()
		_ = target.Close()
		t.Fatalf("clone3 with CLONE_INTO_CGROUP failed: %v", err)
	}
	if err := target.Close(); err != nil {
		_ = parentWriter.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("close cgroup launch descriptor: %v", err)
	}
	if err := childStdin.Close(); err != nil {
		_ = parentWriter.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("close parent copy of child stdin: %v", err)
	}
	if pidfd < 0 {
		_ = parentWriter.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal("kernel did not return a pidfd; refusing to accept an unpinned process")
	}
	defer func() {
		if err := syscall.Close(pidfd); err != nil {
			t.Errorf("close returned pidfd: %v", err)
		}
	}()

	contained, err := group.Contains(cmd.Process.Pid)
	if err != nil {
		_ = parentWriter.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("read cgroup membership: %v", err)
	}
	if !contained {
		_ = parentWriter.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("child PID %d was not in target cgroup before release", cmd.Process.Pid)
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		_ = parentWriter.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("verify child process through os.Process handle: %v", err)
	}

	if err := parentWriter.Close(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("release helper process: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait for helper process: %v", err)
	}
}
