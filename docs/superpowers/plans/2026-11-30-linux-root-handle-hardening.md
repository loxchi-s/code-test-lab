# Linux RootHandle Hardening Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Harden Linux RootHandle control-file reads against symlink, special-file, oversized-input, and concurrent-close hazards without changing the public handle contract.

**Architecture:** Keep the Linux adapter responsible for descriptor-relative operations. Validate the opened descriptor with `fstat`, reject non-regular control files, open with `O_NOFOLLOW | O_NONBLOCK | O_CLOEXEC`, and bound reads. The RootHandle mutex continues to serialize descriptor use against Close.

**Tech Stack:** Go 1.27, standard library, Linux `syscall` adapter, Go testing.

**Spec:** `tools/ollama-autopatcher/internal/resourcecontrol/cgroupv2/DESIGN.md`

## Global Constraints
- Do not add dependencies.
- Do not change RootHandle or GroupHandle public interfaces.
- Non-Linux builds must remain fail-closed.
- Do not add a path-based fallback.
- Manager migration and child-group creation are out of scope for this slice.
- Tests using temporary files do not claim kernel cgroup enforcement.

## Review Focus
- Symlink replacement/control-file symlink: open must fail without following the link.
- FIFO/device/directory control entry: reject based on opened descriptor metadata and do not block opening.
- Oversized control data: return a deterministic size error without unbounded allocation.
- Concurrent ReadControl and Close: serialize descriptor access; no panic or descriptor reuse race.
- Invalid control names: reject path separators and dot components before syscalls.

---

### Task 1: Harden Linux RootHandle ReadControl

**Files:**
- Modify: `tools/ollama-autopatcher/internal/resourcecontrol/cgroupv2/root_linux.go`
- Create: `tools/ollama-autopatcher/internal/resourcecontrol/cgroupv2/root_linux_test.go`

**Interfaces:**
- Consumes: `RootHandle.ReadControl(name string) ([]byte, error)`
- Produces: unchanged RootHandle behavior, with a documented maximum control-file read size of 1 MiB and deterministic rejection of non-regular files.

- [ ] **Step 1: Write focused Linux adapter tests first**
  - `TestLinuxRootHandleReadControlRegularFile`: reads exact bytes from a regular file.
  - `TestLinuxRootHandleReadControlRejectsSymlink`: refuses a symlink control entry.
  - `TestLinuxRootHandleReadControlRejectsDirectory`: refuses a directory entry.
  - `TestLinuxRootHandleReadControlRejectsFIFOWithoutBlocking`: refuses a FIFO entry promptly.
  - `TestLinuxRootHandleReadControlRejectsOversizedFile`: rejects content larger than 1 MiB.
  - `TestLinuxRootHandleReadControlConcurrentClose`: concurrent reads and close return only valid results/errors and do not panic.

- [ ] **Step 2: Run the focused tests to verify RED**
  - Run: `cd tools/ollama-autopatcher && go test ./internal/resourcecontrol/cgroupv2 -run 'TestLinuxRootHandleReadControl' -count=1`
  - Expected: compile or test failures because the Linux adapter tests expose missing validation/bounds.

- [ ] **Step 3: Implement minimal descriptor validation**
  - In `root_linux.go`, define a 1 MiB maximum read size.
  - Add `O_NONBLOCK` to the descriptor-relative open flags so special files cannot stall the open operation.
  - Call `syscall.Fstat` on the opened descriptor and reject anything other than a regular file.
  - Read at most max+1 bytes; return a stable sentinel or wrapped error when the size exceeds the limit.
  - Preserve `errors.Join` behavior for read and close errors.
  - Keep the existing mutex held through descriptor open, validation, read, and close.

- [ ] **Step 4: Run focused tests to verify GREEN**
  - Run: `cd tools/ollama-autopatcher && go test ./internal/resourcecontrol/cgroupv2 -run 'TestLinuxRootHandleReadControl' -count=1`
  - Expected: all focused tests pass.

- [ ] **Step 5: Run package and repository Go tests**
  - Run: `cd tools/ollama-autopatcher && go test ./internal/resourcecontrol/cgroupv2 -count=1`
  - Expected: package tests pass.
  - Run: `cd tools/ollama-autopatcher && go test ./...`
  - Expected: full Go test suite passes; report any pre-existing failures exactly.

- [ ] **Step 6: Review the diff and commit**
  - Verify no changes outside the two scoped files.
  - Commit message: `fix(cgroupv2): validate and bound root control reads`

## Completion Gate
- The focused tests must be observed failing before production changes and passing afterward.
- Package and repository test output must be captured and reviewed.
- No merge or PR merge action is authorized by this plan.
- If GitHub-hosted execution is unavailable, do not claim tests passed; leave implementation uncommitted or report the blocker.
