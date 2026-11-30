//go:build linux

package securityprofile

import (
	"bytes"
	"fmt"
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
	arch, ptraceNR, cloneNR := AMD64, uintptr(101), uintptr(56)
	if runtime.GOARCH == "arm64" {
		arch, ptraceNR, cloneNR = ARM64, 117, 220
	}
	program, err := Compile(arch)
	if err != nil {
		t.Fatalf("compile filter: %v", err)
	}
	if err := installKernelFilter(program); err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("seccomp filter installation is required in CI: %v", err)
		}
		fmt.Printf("SECCOMP_KERNEL_SKIP: filter installation unavailable: %v\n", err)
		t.Skip("filter installation unavailable")
	}
	_, _, errno := syscall.RawSyscall(ptraceNR, 0, 0, 0)
	if errno != syscall.EPERM {
		t.Fatalf("ptrace syscall errno = %v; expected EPERM", errno)
	}
	_, _, errno = syscall.RawSyscall(435, 0, 0, 0)
	if errno != syscall.ENOSYS {
		t.Fatalf("clone3 syscall errno = %v; expected ENOSYS", errno)
	}
	// Use an intentionally invalid child stack. If the namespace-flag rule is
	// not applied, kernel validation should reject the syscall with EFAULT
	// instead of creating a child. EPERM is the filter-specific evidence.
	const cloneNewUser = uintptr(0x10000000)
	_, _, errno = syscall.RawSyscall6(cloneNR, cloneNewUser|uintptr(syscall.SIGCHLD), 1, 0, 0, 0, 0)
	if errno != syscall.EPERM {
		t.Fatalf("clone(CLONE_NEWUSER, invalid stack) errno = %v; expected seccomp EPERM", errno)
	}

	fmt.Println("SECCOMP_KERNEL_OK")
}

func installKernelFilter(program []byte) error {
	if len(program) == 0 || len(program)%8 != 0 || len(program)/8 > 65535 {
		return ErrInvalidProgram
	}
	type sockFprog struct {
		length uint16
		filter uintptr
	}
	fprog := sockFprog{length: uint16(len(program) / 8), filter: uintptr(unsafe.Pointer(&program[0]))}
	_, _, errno := syscall.Syscall(syscall.SYS_PRCTL, 38, 1, 0)
	if errno != 0 {
		runtime.KeepAlive(program)
		return errno
	}
	_, _, errno = syscall.Syscall(syscall.SYS_PRCTL, 22, 2, uintptr(unsafe.Pointer(&fprog)))
	runtime.KeepAlive(program)
	runtime.KeepAlive(fprog)
	if errno != 0 {
		return errno
	}
	return nil
}
