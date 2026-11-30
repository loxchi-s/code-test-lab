// Package securityprofile builds a narrow, architecture-checked seccomp filter.
//
// The filter is defense in depth. It denies selected kernel-management,
// cross-process inspection, kernel attack-surface, and privileged filesystem
// syscalls; it does not replace namespaces, mount policy, or cgroup limits.
package securityprofile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

type Architecture string

const (
	AMD64 Architecture = "amd64"
	ARM64 Architecture = "arm64"
)

const (
	bpfLDWABS uint16 = 0x20
	bpfJMPEQK uint16 = 0x15
	bpfJSETK  uint16 = 0x45
	bpfRETK   uint16 = 0x06

	seccompDataNR       uint32 = 0
	seccompDataArch     uint32 = 4
	seccompDataArg0     uint32 = 16
	cloneNamespaceFlags uint32 = 0x7e020080
	x32SyscallBit       uint32 = 0x40000000
	linuxENOSYS         uint32 = 38

	seccompRetKillProcess uint32 = 0x80000000
	seccompRetErrno       uint32 = 0x00050000
	seccompRetAllow       uint32 = 0x7fff0000
	permissionDenied      uint32 = 1 // EPERM
	maxInstructions              = 4096
)

var (
	ErrUnsupportedArchitecture = errors.New("unsupported seccomp architecture")
	ErrInvalidProgram          = errors.New("invalid seccomp program")
)

type instruction struct {
	code uint16
	jt   uint8
	jf   uint8
	k    uint32
}

type syscallRule struct {
	name string
	nr   uint32
}

// Compile returns the raw Linux sock_filter instruction stream expected by
// Bubblewrap --seccomp. Bubblewrap derives sock_fprog.len from the byte length;
// therefore each instruction must be exactly eight bytes.
func Compile(arch Architecture) ([]byte, error) {
	auditArch, rules, err := policyFor(arch)
	if err != nil {
		return nil, err
	}

	cloneNR, clone3NR, err := cloneSyscallNumbers(arch)
	if err != nil {
		return nil, err
	}

	instructions := make([]instruction, 0, 12+2*len(rules))
	instructions = append(instructions,
		instruction{code: bpfLDWABS, k: seccompDataArch},
		instruction{code: bpfJMPEQK, jt: 1, k: auditArch},
		instruction{code: bpfRETK, k: seccompRetKillProcess},
		instruction{code: bpfLDWABS, k: seccompDataNR},
	)
	if arch == AMD64 {
		instructions = append(instructions,
			instruction{code: bpfJSETK, jf: 1, k: x32SyscallBit},
			instruction{code: bpfRETK, k: seccompRetKillProcess},
		)
	}
	instructions = append(instructions,
		instruction{code: bpfJMPEQK, jf: 1, k: clone3NR},
		instruction{code: bpfRETK, k: seccompRetErrno | linuxENOSYS},
		instruction{code: bpfJMPEQK, jf: 3, k: cloneNR},
		instruction{code: bpfLDWABS, k: seccompDataArg0},
		instruction{code: bpfJSETK, jf: 1, k: cloneNamespaceFlags},
		instruction{code: bpfRETK, k: seccompRetErrno | permissionDenied},
		instruction{code: bpfLDWABS, k: seccompDataNR},
	)
	for _, rule := range rules {
		instructions = append(instructions,
			instruction{code: bpfJMPEQK, jf: 1, k: rule.nr},
			instruction{code: bpfRETK, k: seccompRetErrno | permissionDenied},
		)
	}
	instructions = append(instructions, instruction{code: bpfRETK, k: seccompRetAllow})
	if len(instructions) > maxInstructions {
		return nil, fmt.Errorf("%w: instruction count exceeds kernel limit", ErrInvalidProgram)
	}

	out := make([]byte, len(instructions)*8)
	for i, ins := range instructions {
		offset := i * 8
		binary.LittleEndian.PutUint16(out[offset:offset+2], ins.code)
		out[offset+2] = ins.jt
		out[offset+3] = ins.jf
		binary.LittleEndian.PutUint32(out[offset+4:offset+8], ins.k)
	}
	return out, nil
}

func cloneSyscallNumbers(arch Architecture) (uint32, uint32, error) {
	switch arch {
	case AMD64:
		return 56, 435, nil
	case ARM64:
		return 220, 435, nil
	default:
		return 0, 0, fmt.Errorf("%w: %q", ErrUnsupportedArchitecture, arch)
	}
}

func policyFor(arch Architecture) (uint32, []syscallRule, error) {
	var auditArch uint32
	var numbers map[string]uint32
	switch arch {
	case AMD64:
		auditArch = 0xc000003e // AUDIT_ARCH_X86_64
		numbers = map[string]uint32{
			"add_key": 248, "bpf": 321, "chroot": 161, "delete_module": 176,
			"finit_module": 313, "init_module": 175, "keyctl": 250,
			"kexec_load": 246, "mount": 165, "name_to_handle_at": 303,
			"open_by_handle_at": 304, "perf_event_open": 298, "pivot_root": 155,
			"process_vm_readv": 310, "process_vm_writev": 311, "ptrace": 101,
			"request_key": 249, "setns": 308, "umount2": 166, "unshare": 272,
			"userfaultfd": 323,
		}
	case ARM64:
		auditArch = 0xc00000b7 // AUDIT_ARCH_AARCH64
		numbers = map[string]uint32{
			"add_key": 217, "bpf": 280, "chroot": 51, "delete_module": 106,
			"finit_module": 273, "init_module": 105, "keyctl": 219,
			"kexec_load": 104, "mount": 40, "name_to_handle_at": 264,
			"open_by_handle_at": 265, "perf_event_open": 241, "pivot_root": 41,
			"process_vm_readv": 270, "process_vm_writev": 271, "ptrace": 117,
			"request_key": 218, "setns": 268, "umount2": 39, "unshare": 97,
			"userfaultfd": 282,
		}
	default:
		return 0, nil, fmt.Errorf("%w: %q", ErrUnsupportedArchitecture, arch)
	}

	rules := make([]syscallRule, 0, len(numbers))
	for name, nr := range numbers {
		rules = append(rules, syscallRule{name: name, nr: nr})
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].nr == rules[j].nr {
			return rules[i].name < rules[j].name
		}
		return rules[i].nr < rules[j].nr
	})
	for i := 1; i < len(rules); i++ {
		if rules[i-1].nr == rules[i].nr {
			return 0, nil, fmt.Errorf("%w: duplicate syscall number for %s and %s", ErrInvalidProgram, rules[i-1].name, rules[i].name)
		}
	}
	return auditArch, rules, nil
}
