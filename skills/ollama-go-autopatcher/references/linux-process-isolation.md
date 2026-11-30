# Linux Process Isolation Design

Status: partially implemented. The cgroup v2 resource-control adapter and application-level atomic-start coordinator exist with filesystem/fake-based unit tests. The Linux Bubblewrap launcher, reviewed seccomp profile, complete mount plan, process runner, and runtime isolation proof are not implemented. This document is a design specification, not evidence that untrusted execution is safe.

## Decision

Use Bubblewrap (`bwrap`) as the first Linux namespace and mount-isolation adapter, with cgroup v2 as a separate resource-control adapter. Do not treat Bubblewrap alone, seccomp alone, a temporary directory, or `os/exec.CommandContext` as a complete sandbox.

Bubblewrap is a low-level sandbox constructor, not a ready-made security policy. The application must own and test every mount, namespace, environment, and lockdown argument. Its upstream documentation explicitly warns that the resulting security boundary depends on the arguments supplied.

No fallback to plain execution, `chroot`, Docker socket access, setuid helpers, or a partially isolated mode is permitted. If a required control cannot be established, execution must be refused.

## Package boundaries

Proposed packages:

- `internal/startbarrier`: application-layer orchestration port for atomic cgroup launch, process identity verification, and start-gate release. No OS, subprocess, cgroup path, or Bubblewrap imports.
- `internal/processrunner`: future application-layer request/result types, policy validation, bounded output contract, and the `Sandbox` port. No OS, subprocess, cgroup, or Bubblewrap imports.
- `internal/processrunner/linuxbwrap`: infrastructure adapter that constructs a fixed Bubblewrap argument vector and starts the trusted `bwrap` binary. It must not accept arbitrary Bubblewrap flags from callers.
- `internal/resourcecontrol`: resource-limit port and policy types.
- `internal/isolationpolicy`: pure typed mount-plan validation; it rejects arbitrary runtime targets, overlapping mounts, non-canonical paths, and unbounded tmpfs requests. It performs lexical validation only and does not establish filesystem trust.
- `internal/isolationpolicy.OpenPinnedSources`: Linux-only component-by-component `openat(O_NOFOLLOW|O_DIRECTORY)` source opening. It pins directory descriptors, requires root-owned non-group/world-writable runtime sources, and requires the workspace directory to be owned by the current user with mode `0700`-equivalent privacy. It does not mount the descriptors or prove Bubblewrap consumes them safely.
- `internal/bubblewrap`: fixed mount/namespace argument builder. It maps inherited descriptors (child FDs 3+) to `--ro-bind-fd` for runtime and `--bind-fd` for the workspace, creates mountpoint directories in deterministic order, and places `/proc` after descriptor-backed mounts.
- `internal/resourcecontrol/cgroupv2`: Linux cgroup v2 adapter. It owns delegated cgroup creation, limit writes, process membership, telemetry reads, and cleanup.
- `internal/securityprofile`: versioned seccomp policy artifacts and architecture validation. It must not become a general-purpose utility package.

The orchestration layer depends on ports. Linux adapters implement those ports. Domain and application code must not import `os/exec`, `syscall`, filesystem paths for cgroups, or Bubblewrap-specific types.

## Fixed Bubblewrap mount argument builder

The pure `internal/bubblewrap.BuildMountArguments` builder accepts only a non-forgeable `PinnedPlan` and a bounded tmpfs size. It produces a fixed argument prefix and borrowed `ExtraFiles` in the same order. Go `os/exec` maps those files to child descriptors starting at 3, which the builder references with `--ro-bind-fd` for runtime directories and `--bind-fd` for the single staged workspace.

The generated prefix always requests user, PID, IPC, UTS, and network namespaces, a new session, parent-death behavior, and a cleared environment. It creates deterministic mountpoint directories, applies descriptor-backed mounts, then mounts bounded `/tmp`, `/proc`, and minimal `/dev`, and changes directory to `/workspace`. Descriptor-backed mounts are deliberately processed before mounting the new `/proc`, because Bubblewrap v0.11.1 resolves `--ro-bind-fd` and `--bind-fd` through `/proc/self/fd`.

The builder returns only a prefix. It does not select or append the command, verify the Bubblewrap binary/version, load seccomp, set resource limits, establish the start barrier, launch a process, or clean up descendants. A future launcher must append only a trusted absolute executable after `--`, preserve the pinned descriptor lifetime, verify the required Bubblewrap feature version, and fail closed if any preflight is unavailable.

## Latest CI runner capability evidence

The Linux capability probe in GitHub Actions run `46351263103` reported:
- Kernel `Linux 7.0.0-1020-azure`, architecture `x86_64`.
- Bubblewrap `0.11.1`; `--block-fd`, `--seccomp`, and the namespace smoke test were reported available.
- Unprivileged user namespaces were unavailable.
- cgroup v2 was mounted, but the runner's current cgroup directory was not writable, `cgroup.subtree_control` was empty, and delegated child `cpu`, `memory`, and `pids` controller files were unavailable.
- Seccomp actions were available, but the probe process itself reported `Seccomp: 0`.

This establishes the presence of Bubblewrap and seccomp kernel support only. It does not establish that the required user namespace or delegated cgroup resource controls can be used. The runner therefore remains ineligible for process-runner execution. Do not weaken the policy or silently fall back when these capabilities are unavailable.

## Pinned filesystem sources

`OpenPinnedSources` first validates the typed plan, then opens each runtime and workspace directory by walking from `/` with directory file descriptors and `openat(O_NOFOLLOW)` for every component. Symlink components and non-directory sources fail closed. The returned `PinnedPlan` owns the descriptors and must remain open until a future launcher has completed its mount setup; `Close` releases them idempotently.

The Linux adapter additionally requires runtime source directories to be root-owned and not group/world writable. The staged workspace directory must be owned by the current effective user and inaccessible to group/other. These checks are conservative preconditions, not a complete integrity proof for the contents below each directory. The non-Linux implementation reports the capability as unsupported.

The pinned Bubblewrap v0.11.1 source provides `--ro-bind-fd FD DEST` and `--bind-fd FD DEST`. Its implementation resolves `/proc/self/fd/FD`, performs the bind mount, then compares `fstat(FD)` with `lstat(DEST)` to detect a source substitution race before closing the FD. This is preferable to passing host path strings. The future adapter must pin the expected Bubblewrap version/feature set and map each runtime descriptor to `--ro-bind-fd` and the workspace descriptor to `--bind-fd`; it must not accept arbitrary caller-provided argv. Source: https://github.com/containers/bubblewrap/blob/v0.11.1/bubblewrap.c

The same pinned source shows `--block-fd` is read after privileged setup operations and privilege dropping, before Bubblewrap proceeds to the child execution path. This is compatible with the planned start barrier only if an integration test verifies that the blocked launcher is already in the target cgroup and that all subsequently created descendants inherit that membership before the gate is released. Source ordering alone is not runtime proof.

No mount operation is implemented here. In particular, the future Bubblewrap adapter must demonstrate how it passes and references these pinned descriptors without reopening mutable host pathnames, must apply read-only flags to runtime mounts, and must keep the workspace writable only at `/workspace`. Until that adapter and runtime integration tests exist, this package does not provide a process sandbox.

## Typed mount-plan policy

The pure Go package `internal/isolationpolicy` defines `MountPlan`, `ReadOnlyMount`, `WorkspaceMount`, and `TmpfsMount`. Callers provide typed values rather than raw Bubblewrap flags or mount-option strings.

The current validator enforces:
- 1–32 runtime mounts.
- Runtime targets limited to `/usr`, `/bin`, `/sbin`, `/lib`, `/lib64`, `/opt`, `/etc/ssl`, and `/etc/alternatives` (or descendants).
- Runtime sources restricted to those same trusted runtime roots or `/nix/store` (or descendants); temporary paths and general host directories are rejected as runtime sources.
- No duplicate or ancestor/descendant-overlapping mount targets.
- A fixed workspace target of `/workspace` and tmpfs target of `/tmp`.
- Absolute, non-root, lexically clean source paths.
- A tmpfs size greater than zero and no larger than 1 GiB.

This is a policy-validation boundary, not a mount implementation or proof of isolation. In particular, lexical path validation does not resolve symlinks, pin source inodes, verify ownership or file types, guarantee read-only mount flags, or establish that the workspace source is a staging copy. The future Linux adapter must perform those checks immediately before launch and must fail closed if any check fails. The current runtime target allowlist may need a reviewed profile-specific extension for additional toolchains; do not broaden it with arbitrary caller input.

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

### Bubblewrap v0.11.1 source-order evidence

The pinned Bubblewrap v0.11.1 source was inspected at [bubblewrap.c](https://github.com/containers/bubblewrap/blob/v0.11.1/bubblewrap.c):

1. In privileged mode, Bubblewrap forks an unprivileged setup helper while constructing the new root. The privileged parent completes the privileged-operation protocol and waits for that helper with `waitpid` before continuing.
2. After namespace/root setup, it drops capabilities/privileges.
3. It handles `--block-fd` by reading one byte from the supplied descriptor.
4. Only after that read does it reach the `fork()` used to create the PID-namespace init process (when not using `--as-pid-1`).

The documented `--block-fd` contract is “Block the sandbox on reading from FD until some data is available” ([Bubblewrap manual](https://manpages.debian.org/bookworm/bubblewrap/bwrap.1.en.html)). Go's `os/exec.Cmd.ExtraFiles` can pass a pipe endpoint to the child as descriptor 3+i ([Go os/exec documentation](https://pkg.go.dev/os/exec#Cmd)).

The safe handoff must not write a numeric PID to `cgroup.procs` after process creation. A pidfd pins process identity for liveness and signaling, but it does not make a later PID-based cgroup migration atomic: the process can exit and its numeric PID can be recycled between the liveness check and the write.

Use Linux `clone3(CLONE_INTO_CGROUP)` to create the trusted Bubblewrap process directly in the target cgroup. This flag has been available since Linux 5.7 and takes an open cgroup v2 directory descriptor in `clone_args.cgroup` ([clone(2)](https://man7.org/linux/man-pages/man2/clone.2.html)). Go's Linux `syscall.SysProcAttr` exposes `UseCgroupFD`, `CgroupFD`, and `PidFD`; setting `UseCgroupFD` makes process creation use `CLONE_INTO_CGROUP`, while `PidFD` requests a pidfd as part of the same creation operation ([Go syscall source](https://go.dev/src/syscall/exec_linux.go)). The adapter must fail closed if clone3/CLONE_INTO_CGROUP or pidfd acquisition is unavailable; it must never fall back to post-start PID migration.

For the pinned Bubblewrap v0.11.1 source order, the launcher should:
1. Open the target cgroup directory read-only and keep that descriptor open through `exec.Cmd.Start`.
2. Start Bubblewrap with `SysProcAttr.UseCgroupFD=true`, the cgroup descriptor, and a pidfd output pointer. This atomically places Bubblewrap in the target cgroup at creation time.
3. Keep the `--block-fd` pipe closed to release; Bubblewrap's privileged setup helper and later PID-namespace init process inherit the launcher's cgroup membership.
4. Verify the returned pidfd still identifies a live launcher and independently read back its cgroup membership.
5. Only then write the release byte. If the process exits, membership is wrong, or the release is ambiguous, abort and reap it; there is no unblocked fallback.

This combines kernel-atomic placement with Bubblewrap's source-ordered start gate. The pidfd is used to verify and manage the exact process, not to make a numeric `cgroup.procs` write safe.

This remains design/source-order evidence, not runtime proof. The adapter must still verify the exact Bubblewrap binary version/hash, Go's clone3 behavior on the target kernel, the cgroup descriptor passed to the child, the returned pidfd, membership before release, and cgroup inheritance for the PID-namespace child and all descendants. The `internal/startbarrier` package now models this contract in application orchestration and uses fakes in unit tests; it does not prove that the real launcher or kernel behavior works on a runner.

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
  -> OpenCgroupLaunchDescriptor
  -> StartBlockedLauncherInCgroup (clone3 + CLONE_INTO_CGROUP + pidfd)
  -> VerifyMembershipAndProcessIdentity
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

Observed on 2026-11-30 in workflow run [46345560123](https://github.com/loxchi-s/code-test-lab/actions/runs/46345560123), commit `5905472c06dd0a8a8ce81cb00dec0c6f20622e3a`:

| Probe | Observed result | Interpretation |
|---|---|---|
| Kernel / architecture | Linux `7.0.0-1020-azure`, `x86_64` | Environment identified; this alone proves no isolation capability |
| Unprivileged user namespace | `unshare -Ur true` unavailable | Direct unprivileged user-namespace probe failed |
| Bubblewrap | `0.11.1`, `/usr/bin/bwrap`, owner/mode `root:root 755`, no file capabilities reported | Binary identity/mode observed; privilege mode still needs explicit verification |
| Bubblewrap options | `--block-fd` and `--seccomp` available | Option presence does not prove the selected profile works |
| Bubblewrap namespace smoke test | Available | The tested smoke invocation worked; it does not prove the complete required namespace/mount profile |
| cgroup v2 | Mounted; hierarchy controllers include `cpu`, `memory`, `pids` | Controllers exist in the hierarchy |
| Current cgroup | `/system.slice/hosted-compute-agent.service`; `cpu.max`, `memory.max`, and `pids.max` exist | Current cgroup exposes control files, but this does not establish delegation |
| Current cgroup delegation | `cgroup.subtree_control` empty; directory not writable by runner | Required controllers are not enabled for child cgroups by the runner's parent |
| Privileged child creation | Non-interactive sudo available; disposable child cgroup creation succeeded | Directory creation alone is insufficient |
| Child controller files | Child `cpu.max`, `memory.max`, and `pids.max` unavailable | No usable delegated CPU/memory/pids controls in the created child cgroup |
| seccomp | Kernel actions include `kill_process`; current shell reports `Seccomp: 0` | Kernel supports seccomp actions, but no filter is active in the probed shell |
| clone3 / `CLONE_INTO_CGROUP` | Not tested by this capability probe | Atomic cgroup process creation remains unverified |

The probe is read-only apart from creating and removing a disposable child cgroup with sudo. It does not enable controllers or modify the host hierarchy. The runner does not provide the required delegated CPU, memory, and pids controls. It also does not establish that `clone3(CLONE_INTO_CGROUP)` is permitted, that a pidfd is returned, or that the full Bubblewrap/seccomp profile works. Do not treat the successful CI job or Bubblewrap smoke test as proof that untrusted execution is safe.

## Architecture-aware seccomp policy compiler

The pure Go package `internal/securityprofile` now compiles a deterministic seccomp-BPF instruction stream for the explicitly supported `amd64` and `arm64` architectures. It first loads and checks `seccomp_data.arch`; a mismatched audit architecture returns `SECCOMP_RET_KILL_PROCESS`. It then denies a reviewed, fixed set of syscall numbers with `SECCOMP_RET_ERRNO | EPERM`, and allows other syscalls. Unsupported architectures fail closed at compile time.

The compiler emits the raw eight-byte `struct sock_filter` instruction records expected by Bubblewrap `--seccomp FD`; it does not prepend a length header. This byte layout is based on the pinned Bubblewrap v0.11.1 implementation, which treats the input length as a multiple of eight and derives `sock_fprog.len` from that length. The filter is sorted deterministically and contains no caller-supplied syscall IDs or BPF instructions.

The filter also handles namespace creation through legacy `clone`: it inspects the low 32 bits of argument 0 and returns `EPERM` when any known namespace flag is set, including `CLONE_NEWTIME`, `CLONE_NEWNS`, `CLONE_NEWCGROUP`, `CLONE_NEWUTS`, `CLONE_NEWIPC`, `CLONE_NEWUSER`, `CLONE_NEWPID`, or `CLONE_NEWNET`. Ordinary thread-creation flags remain permitted. The syscall number is architecture-specific (`clone=56` on amd64 and `clone=220` on arm64).

The compiler returns `ENOSYS` for `clone3` on both supported architectures. Classic seccomp-BPF cannot safely inspect the pointed-to `struct clone_args`; returning `ENOSYS` is intended to let runtimes that implement the standard fallback retry with legacy `clone`, where namespace flags can be checked. If the runtime does not fall back, thread/process creation may fail and execution must remain unavailable. Integration tests must verify the actual Go runtime and Bubblewrap version used by the launcher; this behavior must not be inferred from unit tests alone.

This is a denylist defense-in-depth profile, not a syscall allowlist and not a standalone sandbox. It does not prove that every dangerous syscall or kernel attack surface is covered. The profile is not yet attached to a Bubblewrap process, and no runtime test has demonstrated that the kernel accepts or enforces it. The launcher must pass the compiled bytes through a dedicated inherited descriptor, preserve descriptor lifetime until Bubblewrap consumes it, and verify the active filter in a controlled integration test. Do not interpret successful compilation or unit tests as runtime seccomp enforcement.

## Current gaps

- Candidate staging excludes known credential paths and screens file contents for a limited set of secret patterns. This is defense in depth, not a complete secret scanner; new formats and false negatives remain possible.
- The cgroup v2 resource-control port and adapter are implemented with filesystem-contract tests. The tests do not prove kernel enforcement, real cgroup delegation, or race-free path handling. An opt-in Linux integration test now exercises clone3/CLONE_INTO_CGROUP and pidfd when CODE_TEST_LAB_CGROUP_ROOT points to a genuinely delegated cgroup v2 subtree; it has not yet been run on a qualifying host.
- The `internal/startbarrier` application coordinator is implemented and unit-tested with fakes. It requires atomic process creation into the cgroup plus a pidfd; no Bubblewrap launcher adapter currently implements its `Launcher` and `BlockedProcess` contracts.
- The read-only Linux capability report exists in the Go workflow, but the observed runner does not provide the required delegated child controllers. Bubblewrap namespace smoke-test success does not prove the full namespace/mount profile.
- The pure `internal/isolationpolicy` package validates typed mount plans and bounded tmpfs policy. It does not resolve or pin filesystem sources, build Bubblewrap arguments, or mount anything.
- There is no reviewed seccomp profile or verified Bubblewrap mount-plan adapter.
- There is no process runner, bounded process-output collector, or proven descendant teardown implementation.
- The current runner evidence does not yet satisfy the required isolation profile. No untrusted repository command may run until all acceptance criteria are implemented and exercised on the actual Linux execution host.

## References

- Bubblewrap security model and limitations: https://github.com/containers/bubblewrap
- Bubblewrap command-line interface: https://github.com/containers/bubblewrap/blob/main/bwrap.xml
- Linux cgroup v2: https://docs.kernel.org/admin-guide/cgroup-v2.html
- Linux seccomp filter: https://docs.kernel.org/userspace-api/seccomp_filter.html
- Linux no_new_privs: https://docs.kernel.org/userspace-api/no_new_privs.html
- Linux user namespaces: https://man7.org/linux/man-pages/man7/user_namespaces.7.html
- Go process execution and cancellation: https://pkg.go.dev/os/exec
