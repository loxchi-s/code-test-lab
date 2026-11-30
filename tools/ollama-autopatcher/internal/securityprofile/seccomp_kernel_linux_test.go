//go:build linux

package securityprofile

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

const seccompHelperEnv = "SECCOMP_KERNEL_HELPER"

func TestKernelFilterInSubprocess(t *testing.T) {
	if os.Getenv(seccompHelperEnv) == "1" {
		runSeccompKernelHelper(t)
		return
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("kernel integration test supports amd64 and arm64 only")
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestKernelFilterInSubprocess$")
	cmd.Env = append(os.Environ(), seccompHelperEnv+"=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		if bytes.Contains(output, []byte("SECCOMP_KERNEL_SKIP:")) {
			t.Skip(string(output))
		}
		t.Fatalf("seccomp helper failed: %v\n%s", err, output)
	}
	if !bytes.Contains(output, []byte("SECCOMP_KERNEL_OK")) {
		t.Fatalf("helper did not report kernel enforcement evidence: %s", output)
	}
}

func runSeccompKernelHelper(t *testing.T) {
	t.Helper()
	arch := AMD64
	ptraceNR := uintptr(101)
	if runtime.GOARCH == "arm64" {
		arch = ARM64
		ptraceNR = 117
	}
	program, err := Compile(arch)
	if err != nil {
		t.Fatalf("compile filter: %v", err)
	}

	if err := installKernelFilter(program); err != nil {
		t.Skipf("SECCOMP_KERNEL_SKIP: filter installation unavailable: %v", err)
	}

	_, _, errno := syscall.RawSyscall(ptraceNR, 0, 0, 0)
	if errno != syscall.EPERM {
		t.Fatalf("ptrace syscall errno = %v; expected EPERM", errno)
	}
	// clone3 is intentionally translated to ENOSYS so runtimes can fall back
	// to legacy clone, where namespace flags are inspected by this filter.
	_, _, errno = syscall.RawSyscall(435, 0, 0, 0)
	if errno != syscall.ENOSYS {
		t.Fatalf("clone3 syscall errno = %v; expected ENOSYS", errno)
	}
	t.Log("SECCOMP_KERNEL_OK")
}

func installKernelFilter(program []byte) error {
	if len(program) == 0 || len(program)%8 != 0 || len(program)/8 > 65535 {
		return ErrInvalidProgram
	}
	// sock_fprog is { unsigned short len; struct sock_filter *filter; }.
	// The compiled byte slice is kept alive until both prctl calls complete.
	type sockFprog struct {
		length uint16
		filter uintptr
	}
	fprog := sockFprog{
		length: uint16(len(program) / 8),
		filter: uintptr(unsafe.Pointer(&program[0])),
	}
	_, _, errno := syscall.Syscall(syscall.SYS_PRCTL, 38, 1, 0) // PR_SET_NO_NEW_PRIVS
	if errno != 0 {
		runtime.KeepAlive(program)
		return errno
	}
	_, _, errno = syscall.Syscall(syscall.SYS_PRCTL, 22, 2, uintptr(unsafe.Pointer(&fprog))) // PR_SET_SECCOMP, FILTER
	runtime.KeepAlive(program)
	runtime.KeepAlive(fprog)
	if errno != 0 {
		return errno
	}
	return nil
}

// Ensure the integration helper's filter bytes use the native sock_filter
// layout, which is eight bytes per instruction on supported Linux arches.
func TestSockFilterInstructionSize(t *testing.T) {
	var ins instruction
	if unsafe.Sizeof(ins) != 8 {
		t.Fatalf("instruction size = %d, want 8", unsafe.Sizeof(ins))
	}
	_ = binary.LittleEndian
}
