package securityprofile

import (
	"encoding/binary"
	"errors"
	"testing"
)

func decodeInstructions(t *testing.T, program []byte) []instruction {
	t.Helper()
	if len(program) == 0 || len(program)%8 != 0 {
		t.Fatalf("program length = %d, want non-zero multiple of 8", len(program))
	}
	out := make([]instruction, len(program)/8)
	for i := range out {
		offset := i * 8
		out[i] = instruction{
			code: binary.LittleEndian.Uint16(program[offset : offset+2]),
			jt:   program[offset+2],
			jf:   program[offset+3],
			k:    binary.LittleEndian.Uint32(program[offset+4 : offset+8]),
		}
	}
	return out
}

func evaluate(t *testing.T, program []byte, auditArch, syscallNR, arg0 uint32) uint32 {
	t.Helper()
	instructions := decodeInstructions(t, program)
	var accumulator uint32
	for pc, steps := 0, 0; pc < len(instructions); steps++ {
		if steps > len(instructions)*2 {
			t.Fatal("BPF program did not terminate")
		}
		ins := instructions[pc]
		switch ins.code {
		case bpfLDWABS:
			switch ins.k {
			case seccompDataArch:
				accumulator = auditArch
			case seccompDataNR:
				accumulator = syscallNR
			case seccompDataArg0:
				accumulator = arg0
			default:
				t.Fatalf("unsupported BPF load offset %d", ins.k)
			}
			pc++
		case bpfJMPEQK:
			if accumulator == ins.k {
				pc += 1 + int(ins.jt)
			} else {
				pc += 1 + int(ins.jf)
			}
		case bpfJSETK:
			if accumulator&ins.k != 0 {
				pc += 1 + int(ins.jt)
			} else {
				pc += 1 + int(ins.jf)
			}
		case bpfRETK:
			return ins.k
		default:
			t.Fatalf("unsupported BPF opcode %#x", ins.code)
		}
	}
	t.Fatal("BPF program ended without a return")
	return 0
}

func architectureCases() []struct {
	name      string
	arch      Architecture
	auditArch uint32
	cloneNR   uint32
	ptraceNR  uint32
} {
	return []struct {
		name      string
		arch      Architecture
		auditArch uint32
		cloneNR   uint32
		ptraceNR  uint32
	}{
		{name: "amd64", arch: AMD64, auditArch: 0xc000003e, cloneNR: 56, ptraceNR: 101},
		{name: "arm64", arch: ARM64, auditArch: 0xc00000b7, cloneNR: 220, ptraceNR: 117},
	}
}

func TestCompileArchitectureGuardAndDenyRules(t *testing.T) {
	for _, tt := range architectureCases() {
		t.Run(tt.name, func(t *testing.T) {
			program, err := Compile(tt.arch)
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			if len(program)%8 != 0 {
				t.Fatalf("program length = %d, want multiple of 8", len(program))
			}
			if got := evaluate(t, program, tt.auditArch^1, 999999, 0); got != seccompRetKillProcess {
				t.Fatalf("wrong-architecture action = %#x, want kill-process", got)
			}
			if got := evaluate(t, program, tt.auditArch, tt.ptraceNR, 0); got != seccompRetErrno|permissionDenied {
				t.Fatalf("ptrace action = %#x, want EPERM", got)
			}
			if got := evaluate(t, program, tt.auditArch, 999999, 0); got != seccompRetAllow {
				t.Fatalf("unknown syscall action = %#x, want allow", got)
			}
		})
	}
}

func TestCompileRejectsX32SyscallABI(t *testing.T) {
	program, err := Compile(AMD64)
	if err != nil {
		t.Fatal(err)
	}
	const auditArchX8664 = uint32(0xc000003e)
	for _, syscallNR := range []uint32{101, 999999} {
		got := evaluate(t, program, auditArchX8664, x32SyscallBit|syscallNR, 0)
		if got != seccompRetKillProcess {
			t.Errorf("x32 syscall %#x action = %#x, want kill-process", syscallNR, got)
		}
	}
}

func TestCompileDoesNotApplyX32GuardOnARM64(t *testing.T) {
	program, err := Compile(ARM64)
	if err != nil {
		t.Fatal(err)
	}
	const auditArchARM64 = uint32(0xc00000b7)
	const unknownHighSyscall = uint32(0x40000000 | 999999)
	if got := evaluate(t, program, auditArchARM64, unknownHighSyscall, 0); got != seccompRetAllow {
		t.Fatalf("ARM64 high syscall number action = %#x, want allow", got)
	}
}

func TestCompileBlocksNamespaceFlagsInClone(t *testing.T) {
	const cloneFlagsMask = uint32(0x00000080 | 0x00020000 | 0x02000000 | 0x04000000 |
		0x08000000 | 0x10000000 | 0x20000000 | 0x40000000)
	if cloneNamespaceFlags != cloneFlagsMask {
		t.Fatalf("compiled namespace mask = %#08x, expected Linux namespace flags %#08x", cloneNamespaceFlags, cloneFlagsMask)
	}

	for _, tt := range architectureCases() {
		t.Run(tt.name, func(t *testing.T) {
			program, err := Compile(tt.arch)
			if err != nil {
				t.Fatal(err)
			}
			for bit := uint32(1); bit != 0; bit <<= 1 {
				if cloneFlagsMask&bit == 0 {
					continue
				}
				if got := evaluate(t, program, tt.auditArch, tt.cloneNR, bit); got != seccompRetErrno|permissionDenied {
					t.Errorf("clone flags %#x action = %#x, want EPERM", bit, got)
				}
			}
			const ordinaryThreadFlags = uint32(0x00010f00)
			if got := evaluate(t, program, tt.auditArch, tt.cloneNR, ordinaryThreadFlags); got != seccompRetAllow {
				t.Fatalf("ordinary Go thread clone action = %#x, want allow", got)
			}
		})
	}
}

func TestCompileMakesClone3FallbackPossible(t *testing.T) {
	for _, tt := range architectureCases() {
		t.Run(tt.name, func(t *testing.T) {
			program, err := Compile(tt.arch)
			if err != nil {
				t.Fatal(err)
			}
			if got := evaluate(t, program, tt.auditArch, 435, 0); got != seccompRetErrno|linuxENOSYS {
				t.Fatalf("clone3 action = %#x, want ENOSYS", got)
			}
		})
	}
}

func TestCompileIsDeterministic(t *testing.T) {
	first, err := Compile(AMD64)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Compile(AMD64)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatal("Compile() returned different bytecode for identical policy")
	}
}

func TestCompileRejectsUnsupportedArchitecture(t *testing.T) {
	_, err := Compile(Architecture("386"))
	if !errors.Is(err, ErrUnsupportedArchitecture) {
		t.Fatalf("Compile() error = %v, want ErrUnsupportedArchitecture", err)
	}
}
