# cgroup v2 descriptor-bound refactor

## Motivation
Current Manager validation and mutation use path-based operations after initial checks. Concurrent replacement of a delegated hierarchy can create a validation/use race. Risk depends on delegated hierarchy ownership and permissions; this is conditional threat modeling.

## Target boundary
- RootHandle owns a pinned descriptor for the delegated cgroup root.
- GroupHandle owns a pinned descriptor for one child cgroup.
- Reads, writes, creation, membership checks and removal are descriptor-relative; no path fallback.
- Manager provisions groups and returns the application-facing resourcecontrol.Group.
- LaunchTarget retains a pinned group descriptor for atomic clone3 launch.

## Contract / lifecycle
- Each handle explicitly owns its descriptor and exposes Close.
- Operations after Close fail deterministically.
- Close is idempotent and records its first close result; ownership is not implicitly transferred.
- Context cancellation is checked between control operations; descriptor I/O cancellation is not assumed.
- Rollback errors are joined with the original cause.
- Opened control files are no-follow and validated by fstat on the opened descriptor.

## Adapter seam
- Linux adapter implements descriptor-relative operations.
- Fake adapter models identity, lifecycle, failure injection, race scenarios and rollback without host cgroupfs.
- Non-Linux adapter fails closed; no path-based fallback.
- Avoid adding dependencies or syscall numbers until Go 1.27 compatibility is checked.

## Test matrix
- Handle close/idempotence/closed-operation behavior.
- Symlink and parent replacement resistance.
- Partial control writes and readback failures.
- Rollback failures preserve both errors.
- Concurrent Create/Open/Remove and race detector.
- Descriptor leak checks.
- Opt-in delegated cgroup integration job, clearly separated from regular CI.

## Phases
A. Define contracts and fake tests.
B. Linux pinned-root traversal.
C. Child creation/control operations.
D. Manager migration.
E. Adversarial tests.
F. Real delegated cgroup CI.

## Limitations
This refactor does not implement a process launcher and does not claim kernel enforcement from fake tests or ordinary CI.
