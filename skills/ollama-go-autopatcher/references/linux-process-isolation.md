# Linux Process Isolation Design

Status: design only. No process runner, sandbox, cgroup manager, or seccomp profile is implemented by this document.

## Decision

Use Bubblewrap (`bwrap`) as the first Linux namespace and mount-isolation adapter, with cgroup v2 as a separate resource-control adapter. Do not treat Bubblewrap alone, seccomp alone, a temporary directory, or `os/exec.CommandContext` as a complete sandbox.

Bubblewrap is a low-level sandbox constructor, not a ready-made security policy. The application must own and test every mount, namespace, environment, and lockdown argument. Its upstream documentation explicitly warns that the resulting security boundary depends on the arguments supplied.

No fallback to plain execution, `chroot`, Docker socket access, setuid helpers, or a partially isolated mode is permitted. If a required control cannot be established, execution must be refused.

## Package boundaries

Proposed packages:

- `internal/processrunner`: application-layer request/result types, policy validation, bounded output contract, and the `Sandbox` port. No OS, subprocess, cgroup, or Bubblewrap imports.
- `internal/processrunner/linuxbwrap`: infrastructure adapter that constructs a fixed Bubblewrap argument vector and starts the trusted `bwrap` binary. It must not accept arbitrary Bubblewrap flags from callers.
- `internal/resourcecontrol`: resource-limit port and policy types.
- `internal/resourcecontrol/cgroupv2`: Linux cgroup v2 adapter. It owns delegated cgroup creation, limit writes, process membership, telemetry reads, and cleanup.
- `internal/securityprofile`: versioned seccomp policy artifacts and architecture validation. It must not become a general-purpose utility package.

The orchestration layer depends on ports. Linux adapters implement those ports. Domain and application code must not import `os/exec`, `syscall`, filesystem paths for cgroups, or Bubblewrap-specific types.

## Required isolation profile

A runnable profile must establish all of the following before untrusted argv is executed:

1. **User identity and namespaces**
   - Unprivileged user namespace; map the sandbox process to an unprivileged identity.
   - New mount, PID, IPC, UTS, and network namespaces.
   - No host network interfaces; only namespace-local loopback.
   - New session to prevent terminal injection.
   - Parent-death behavior and deterministic descendant cleanup.
   - Disable nested user-namespace creation where the installed Bubblewrap version supports a verified option; otherwise the seccomp policy must deny namespace-creation syscalls.

2. **Filesystem**
   - Construct a fresh mount namespace with a minimal runtime root.
   - Runtime binaries and libraries are read-only.
   - Only the candidate workspace is writable.
   - Temporary storage is private and size-bounded.
   - Do not mount the host home directory, SSH agent, D-Bus, Docker socket, Git credentials, cloud credentials, host `/run`, or host writable caches.
   - Do not expose the original repository tree.
   - Provide only the runtime paths needed by the selected test profile; do not bind broad host paths by default.
   - Apply a secret-exclusion and secret-scanning policy to the staged tree before it is mounted. At minimum, credentials and private-key material must not be copied into the sandbox. Exclusions must be recorded in the execution manifest.

3. **Syscall restrictions**
   - Load a reviewed seccomp-BPF profile through Bubblewrap's seccomp file-descriptor interface.
   - Validate the syscall architecture before evaluating syscall numbers.
   - Deny high-risk operations not required by the selected toolchain, including ptrace, mount/unmount, setns/unshare, bpf, keyctl, perf events, and handle-based filesystem access.
   - The profile must preserve only the process/thread and filesystem operations required by the approved test command.
   - Seccomp is defense in depth, not the sole sandbox boundary.

4. **Resource limits**
   - Require a delegated, writable cgroup v2 subtree.
   - Require the memory, CPU, and pids controllers to be available and enabled.
   - Set hard memory limit (`memory.max`), swap policy (`memory.swap.max`), CPU quota (`cpu.max`), and process/thread ceiling (`pids.max`) before untrusted code starts.
   - Enforce wall-clock timeout, bounded stdout/stderr, bounded temporary storage, and bounded staged workspace size.
   - Capture final cgroup counters/events, including OOM and pids-limit events.
   - If the parent cgroup imposes tighter limits, report the effective limit and do not claim the requested limit was granted.

5. **Process lifecycle**
   - Pass executable and arguments as an argv vector; do not construct a shell command string.
   - Use a fixed, trusted Bubblewrap executable path and a cleared environment with an explicit allowlist.
   - Never inherit secrets or ambient proxy variables.
   - Cancellation must terminate the complete sandbox process tree, not only the direct `bwrap` PID.
   - Always wait/reap the launcher and all descendants, close pipes, collect bounded output, and remove the cgroup/workspace on success, failure, timeout, or cancellation.
   - Cleanup failures are execution failures and must be preserved in the result.

## Race-free cgroup placement

Do not start the untrusted command and move it into a cgroup afterward: it could fork before the move and escape the intended resource limits.

The launcher must hold the sandbox before command execution, place the complete launcher process in the delegated cgroup, verify membership, and only then release the start barrier. Bubblewrap exposes a blocking file-descriptor option, but the exact process/fork sequence and cgroup inheritance must be verified against the pinned Bubblewrap version. If the barrier cannot prove that every process capable of launching the command is already constrained, the adapter must not run the command.

A cgroup v2 `cgroup.kill` interface should be used for whole-cgroup termination when available. Otherwise, the implementation needs a separately proven PID-namespace teardown strategy; killing only the direct child is insufficient.

## Capability preflight

A read-only preflight should report, without changing host settings:

- Linux kernel and architecture.
- Bubblewrap presence, absolute path, version, and required option support.
- Whether unprivileged user namespaces can actually be created in the current environment.
- Whether mount, PID, IPC, UTS, and network namespace setup succeeds.
- Whether seccomp filter support is available and the selected architecture profile matches.
- cgroup v2 mount and current cgroup path.
- Delegated writable subtree and availability of memory, CPU, and pids controllers.
- Whether all requested limits can be set and read back.
- Whether the start barrier and cleanup semantics are supported.

Capability detection must use a harmless probe process and disposable resources. It must not run repository code. Do not infer support merely from kernel version, the presence of `/sys/fs/cgroup`, or the existence of the `bwrap` binary.

## Fail-closed state machine

```text
Requested
  -> ValidatePolicy
  -> PreflightCapabilities
  -> CreateResourceGroup
  -> PrepareSeccompProfile
  -> PreparePrivateMountPlan
  -> StartBlockedLauncher
  -> AttachAndVerifyCgroup
  -> ReleaseStartBarrier
  -> Execute
  -> TerminateDescendants
  -> CollectExitAndResourceEvidence
  -> CleanupCgroupAndWorkspace
  -> Completed | Failed | TimedOut | Cancelled
```

Any failure before `ReleaseStartBarrier` must prevent command execution. Any failure to verify isolation, resource limits, cancellation, or cleanup must produce a failed execution result, never a successful verification.

## Acceptance criteria before enabling execution

- Unit tests for policy validation, argv construction, environment allowlisting, output caps, timeout handling, and state transitions.
- Linux integration tests for namespace isolation, read-only host mounts, writable staged workspace, network denial, seccomp denials, cgroup limits, process/thread ceilings, and descendant termination.
- Adversarial tests for fork bombs, memory exhaustion, output floods, path traversal, symlink races, detached descendants, cancellation races, and cleanup failures.
- Tests verify that the original repository and host credentials are inaccessible and unchanged.
- Tests verify all descendants are in the intended cgroup before the start barrier is released.
- Capability failures prove the command was never invoked.
- CI records kernel, architecture, Bubblewrap version, cgroup controller availability, and test outcomes. A green unit-test job alone is not evidence that the runner host supports the security boundary.

## Observed GitHub Actions runner evidence

Observed on 2026-11-30 in workflow run [46336561325](https://github.com/loxchi-s/code-test-lab/actions/runs/46336561325), commit `90803719febfe52d5e2b6003da94c08b589dec10` (job conclusion: success):

| Probe | Observed result | Interpretation |
|---|---|---|
| Kernel / architecture | Linux `7.0.0-1020-azure`, `x86_64` | Environment identified; this alone proves no isolation capability |
| Unprivileged user namespace | `unshare -Ur true` unavailable | Direct unprivileged user-namespace probe failed |
| Bubblewrap | `/usr/bin/bwrap`, version `0.11.1`, owner/mode `root:root 755`, no file capabilities reported | Executable is present; no setuid bit or file capability is evidenced by this report |
| Bubblewrap options | `--block-fd` and `--seccomp` available; namespace smoke test available | Option presence and smoke test do not prove the full isolation profile or the required privilege model |
| cgroup v2 | Mounted; hierarchy controllers include `cpu`, `memory`, `pids` | Controllers exist in the parent hierarchy |
| Current cgroup | `/system.slice/hosted-compute-agent.service`; workflow user cannot write; `cgroup.subtree_control` is empty | Parent does not expose controllers to child cgroups |
| Privileged child creation | Non-interactive sudo available; temporary child cgroup creation succeeded and was removed | Root can create a child directory, but that is not equivalent to a delegated resource-control subtree |
| Child controllers | `cpu.max`, `memory.max`, and `pids.max` unavailable in the temporary child | CPU, memory, and pids limits cannot currently be managed in that child using the observed hierarchy state |
| seccomp | Actions include `kill_process`; current shell reports `Seccomp: 0` | Kernel supports seccomp actions; no filter is active in the probed shell |

The capability step uses non-invasive probes plus one bounded temporary cgroup child create/remove attempt through non-interactive sudo. It does not enable controllers, change resource limits, or run repository code. The child directory was creatable, but its `cpu.max`, `memory.max`, and `pids.max` files were unavailable because the parent `cgroup.subtree_control` was empty. Therefore the observed Runner does not currently provide the resource-control interface required by this design. The step also reports Bubblewrap owner/mode, file capabilities, and support for `--block-fd` and `--seccomp`. It still does not prove the complete namespace/mount profile, seccomp profile loading, race-free start-barrier behavior, or descendant cleanup. Do not treat the successful CI job or Bubblewrap smoke test as proof that untrusted execution is safe.

## Current gaps

- Candidate staging now excludes known credential paths and screens file contents for a limited set of secret patterns. This is defense in depth, not a complete secret scanner; new formats and false negatives remain possible.
- The Linux capability report exists in the Go workflow. Sudo can create a temporary cgroup child, but the parent `cgroup.subtree_control` is empty and the child lacks CPU/memory/pids control files; usable resource delegation is not available in the observed runner configuration.
- There is no Bubblewrap adapter or reviewed seccomp profile.
- There is no cgroup v2 adapter or verified delegated-resource management.
- There is no process runner, bounded process-output collector, or descendant teardown implementation.
- The current runner evidence does not satisfy the required isolation profile: direct unprivileged user-namespace creation fails, the workflow user cannot write its current cgroup, and the root-created child has no enabled CPU/memory/pids controllers. The Bubblewrap smoke test does not resolve these gaps.
- No untrusted repository command may run until all acceptance criteria are implemented and exercised on the actual Linux execution host.

## References

- Bubblewrap security model and limitations: https://github.com/containers/bubblewrap
- Bubblewrap command-line interface: https://github.com/containers/bubblewrap/blob/main/bwrap.xml
- Linux cgroup v2: https://docs.kernel.org/admin-guide/cgroup-v2.html
- Linux seccomp filter: https://docs.kernel.org/userspace-api/seccomp_filter.html
- Linux no_new_privs: https://docs.kernel.org/userspace-api/no_new_privs.html
- Linux user namespaces: https://man7.org/linux/man-pages/man7/user_namespaces.7.html
- Go process execution and cancellation: https://pkg.go.dev/os/exec
