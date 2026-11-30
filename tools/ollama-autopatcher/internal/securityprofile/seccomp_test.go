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

func TestCompileArchitectureGuardAndDenyRules(t *testing.T) {
	tests := []struct {
		name      string
		arch      Architecture
		auditArch uint32
	}{
		{name: "amd64", arch: AMD64, auditArch: 0xc000003e},
		{name: "arm64", arch: ARM64, auditArch: 0xc00000b7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, err := Compile(tt.arch)
			if err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
			instructions := decodeInstructions(t, program)
			if len(instructions) < 5 {
				t.Fatalf("instruction count = %d, want at least 5", len(instructions))
			}
			if got := instructions[0]; got.code != bpfLDWABS || got.k != seccompDataArch {
				t.Fatalf("architecture load = %#v", got)
			}
			if got := instructions[1]; got.code != bpfJMPEQK || got.jt != 1 || got.jf != 0 || got.k != tt.auditArch {
				t.Fatalf("architecture comparison = %#v", got)
			}
			if got := instructions[2]; got.code != bpfRETK || got.k != seccompRetKillProcess {
				t.Fatalf("architecture mismatch action = %#v", got)
			}
			if got := instructions[3]; got.code != bpfLDWABS || got.k != seccompDataNR {
				t.Fatalf("syscall number load = %#v", got)
			}

			if (len(instructions)-5)%2 != 0 {
				t.Fatalf("deny-rule instruction layout is malformed: %d instructions", len(instructions))
			}
			for i := 4; i < len(instructions)-1; i += 2 {
				compare, action := instructions[i], instructions[i+1]
				if compare.code != bpfJMPEQK || compare.jt != 0 || compare.jf != 1 {
					t.Fatalf("deny comparison %d = %#v", i, compare)
				}
				if action.code != bpfRETK || action.k != seccompRetErrno|permissionDenied {
					t.Fatalf("deny action %d = %#v", i+1, action)
				}
			}
			if got := instructions[len(instructions)-1]; got.code != bpfRETK || got.k != seccompRetAllow {
				t.Fatalf("default action = %#v, want allow", got)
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
