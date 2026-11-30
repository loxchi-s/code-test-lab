---
name: ollama-go-autopatcher
description: >
  Safely triage CI/runtime logs, locate Go or Python source, request minimal
  candidate patches from a local Ollama model, and validate patches with
  deterministic CPU-side checks. Use when building or reviewing an automated
  Go/Python repair workflow. Never apply or publish an unverified patch.
compatibility: Go 1.27+, Python 3.12+, Ollama local HTTP API. GitHub CLI is
  optional and must be available only when fetching Actions logs.
metadata:
  category: software-engineering
  risk: code-modification
---

# Ollama Go/Python Auto-Patcher

## Mission

Use Go for bounded, deterministic orchestration and CPU-side work. Use Ollama
only for reasoning about a small, relevant source window and proposing a patch.
Treat every model response as untrusted data. The model must never write files,
run commands, access credentials, or publish a branch.

## Repository implementation status

The initial Go core lives in `tools/ollama-autopatcher/` as a standalone
standard-library-only module. Current packages cover bounded log cleanup,
coarse deterministic error classification/fingerprinting, Go/Python
source-location parsing with workspace containment checks, full-file SHA-256
snapshots and filesystem stale-snapshot revalidation, strict `<old>/<new>`
envelope parsing, in-memory unique-match candidate generation with SHA-256
hashes, a `patchflow` application service that re-reads and verifies snapshots
through a `SourceReader` port before candidate construction, a
`candidateworkspace` staging adapter that applies a candidate only to a
bounded temporary repository copy, a fail-closed prompt budget package, and a
loopback-only Ollama `/api/generate` adapter with bounded I/O and token-usage
checks. The prompt budget package requires a conservative model-compatible
token estimator; no production tokenizer adapter is implemented yet, so
inference must remain disabled. Unit tests are included beside each package,
and a dedicated GitHub
Actions workflow runs race-enabled tests, `go vet`, and formatting checks.

This is not yet a complete auto-patcher. GitHub log acquisition, a production tokenizer adapter, OS-level process isolation, evidence persistence, and publication adapters remain unimplemented. `patchflow.BuildCandidate` reads current source through the `SourceReader` port, independently verifies its full-file SHA-256 against the captured snapshot, and delegates exact-match candidate construction to `patchvalidator`. `candidateworkspace.Stage` copies a bounded repository tree into a disposable temporary directory, excludes `.git` and known credential paths, screens for common private-key/API-token markers, rejects symlinks and special files, enforces file-count/depth/byte limits, preserves file modes and raw line endings, and applies the candidate only after rechecking the copied target. Exclusion metadata contains paths/reasons but never secret values. This is defense-in-depth, not a complete secret scanner. Its cleanup is idempotent and handles read-only directories. This staging component does not execute commands and is not a process sandbox. The Ollama adapter rejects inference unless a budget result created by the
prompt-budget constructor is supplied; the result is sealed against accidental
field mutation. This provenance seal does not make an untrusted estimator
reliable. No production tokenizer is included, so the caller must not enable
inference. Do not assume `/api/tokenize` exists in a stable Ollama release: the
upstream endpoint proposal remains open at the time this skill was reviewed. Do
not describe the current core as end-to-end or verified until the workflow
results are available.

## Linux process isolation design

The Linux isolation architecture and acceptance criteria are documented in
[`references/linux-process-isolation.md`](references/linux-process-isolation.md).
The selected direction is Bubblewrap for namespace/mount isolation plus a
separate cgroup v2 resource-control adapter. The cgroup v2 adapter and
application-level start-barrier coordinator are partially implemented and
unit-tested with filesystem/fake contracts. They are not runtime proof. No
Bubblewrap launcher adapter, reviewed seccomp profile, or process runner is
implemented. Process placement must use clone3 with CLONE_INTO_CGROUP and a
pidfd; never move an already-running process by writing its numeric PID to
cgroup.procs.

Do not execute untrusted repository code until the capability preflight proves
that the required user/mount/PID/IPC/UTS/network namespaces, reviewed seccomp
profile, delegated cgroup v2 controllers, hard resource limits, race-free
cgroup placement, bounded output, cancellation, and cleanup are available.
Any missing or unverifiable control must block execution. Never fall back to
plain host execution or describe a staging directory as a sandbox.

## Operating modes

### Mode A — Exact patch

When the caller requests a patch, emit only:

<old>
exact source text, preserving indentation and whitespace</old>
<new>
replacement source text</new>

Rules:
- Copy the old block byte-for-byte from the supplied source.
- Attach each closing tag directly after the final source byte; do not add a separator newline. This preserves whether the original block ends with a newline.
- Do not invent surrounding context or normalize whitespace.
- Require one unique exact occurrence. If zero or multiple matches exist,
  do not guess; request a narrower source excerpt.
- Keep the patch minimal and preserve public interfaces unless explicitly asked.
- Do not include explanations, Markdown fences, or additional tags.

### Mode B — Function generation

When the caller requests a function, emit only:

<write>
one complete function</write>

Rules:
- Generate only the requested Go or Python function.
- Attach `</write>` directly after the final function byte so trailing newline state is unambiguous.
- Keep it below 40 physical lines, excluding the wrapper tags.
- Do not add imports, package declarations, tests, comments outside the
  function, explanations, or Markdown fences.
- If required types or dependencies are unknown, do not fabricate them.

## Architecture

1. **Log acquisition (Go / CPU):** fetch only failed GitHub Actions logs. Use
   the GitHub CLI with a validated run ID, bounded timeout, bounded output,
   and no shell interpolation.
2. **Normalization (Go / CPU):** remove ANSI control sequences, timestamps,
   runner prefixes, and known noise. Preserve stack traces, command output,
   exit codes, and relevant surrounding lines. Never discard all evidence
   merely to meet a token target.
3. **Classification (Go / CPU):** compute a normalized error fingerprint.
   Consult a versioned local memory store. Apply deterministic rules only
   when the rule is exact, scoped, and previously verified. A similar error
   is not proof that the same fix applies.
4. **Source location (Go / CPU):** parse Go and Python diagnostics. Resolve
   paths against an explicit workspace root, reject traversal and symlink
   escapes, verify regular files, extract a bounded line window, and capture a
   full-file SHA-256 snapshot. Revalidate that snapshot before using a candidate.
5. **Prompt construction:** include the error summary, fingerprint, relevant
   source window, language, and strict output contract. Require a tokenizer
   compatible with the target model; if no estimator is available or estimation
   fails, stop before inference. Keep estimated input at or below 90% of the
   configured context and reserve output tokens plus a safety margin. Never
   truncate, summarize away, or rely on Ollama silently truncating input.
6. **Patch proposal (Ollama):** request only the exact patch format. Use a
   loopback-only endpoint by default, bounded request/response sizes, and
   explicit connect/read timeouts. Treat output as untrusted.
7. **Patch validation (Go / CPU):** parse the wrapper strictly; require one
   exact old-block match; call `patchflow.BuildCandidate` with the filesystem
   `SourceReader` adapter so the current source is re-read and its full-file
   hash is verified before candidate construction. Reject stale hashes, path
   escapes, empty patches, oversized patches, and unexpected edits. Pass the
   candidate to `candidateworkspace.Stage` to create a bounded disposable copy;
   the original working tree is never modified. This copy is not an execution
   sandbox and no commands are run by the staging package.
8. **Verification (Go / CPU):** run formatters, static analysis, unit tests,
   and relevant regression tests only through the Linux isolation design in
   `references/linux-process-isolation.md` (Bubblewrap plus delegated cgroup
   v2 and a reviewed seccomp profile). Enforce timeouts and bounded output.
   Unsupported or unverifiable isolation controls block execution; they are
   not success and must never trigger a host-execution fallback.
9. **Evidence and memory:** persist the input fingerprint, model/version,
   proposed diff, before/after hashes, commands, exit codes, test results,
   and final disposition. Mark a resolution reusable only after human approval
   or an explicitly trusted deterministic policy.

## Safety invariants

- Default to dry-run. Never auto-apply, commit, push, open a PR, or merge.
- Never run commands supplied by the model.
- Never pass secrets, tokens, environment dumps, or unrelated repository
  contents to the model.
- Do not execute untrusted code on the host. Use an isolated, least-privilege
  verification environment.
- Use exec.CommandContext; do not invoke a shell for fixed commands.
- Bound log bytes, source-window lines, model response bytes, process time,
  retries, and concurrent jobs.
- Do not follow redirects from the local Ollama endpoint.
- Do not report skipped or unsupported checks as passed.
- Preserve original file permissions and line endings when staging a patch.
- Exclude `.git` and known credential paths, screen common secret markers,
  reject symlinks/special files, and enforce entry, depth, and byte limits when
  copying a candidate workspace. Secret screening is not exhaustive.
- Treat a staged workspace as a copy only; it does not provide process, network,
  or resource isolation.
- Use atomic replacement only after all preconditions pass; retain a recoverable
  backup or content-addressed snapshot.
- A failed verification must leave the original workspace unchanged.
- No automatic PR creation until a separate policy gate verifies a clean
  branch, complete test results, and explicit authorization.

## Language-specific verification

### Go

- Run gofmt -d to verify formatting without mutating source.
- Run go vet against the owning package/module, not an isolated filename
  unless the command semantics are verified for that use.
- Run targeted go test first, then the relevant package/module suite.
- Check build tags, module boundaries, race-sensitive behavior, and error
  handling where applicable.

### Python

- Run python -m py_compile for syntax only; it is not a correctness test.
- Run Ruff (lint/format checks) when configured.
- Run targeted pytest tests, then relevant regression tests.
- Keep business logic unit-testable without network or database access.

## Required error and patch contracts

The Go orchestrator should represent outcomes explicitly, for example:
matched, no_match, ambiguous_match, unsafe_path, stale_source,
validation_failed, verification_failed, and verified.

Never collapse unsupported, skipped, or inconclusive states into success.

## Review checklist

- **Modularity:** log parsing, source locating, memory, model adapter, patch
  validation, and verification are separate cohesive components.
- **Boundaries:** core logic depends on interfaces; GitHub CLI, filesystem,
  SQLite, process execution, and Ollama are adapters.
- **Coupling:** dependencies point inward; avoid a generic God utility package.
- **Cohesion:** names and package locations describe one responsibility.
- **Testability:** core logic tests run without Ollama, GitHub, network, or DB.
- **Reliability:** check idempotency, bounded resources, cancellation, stale
  source detection, atomicity, rollback, and duplicate job handling.
- **Security:** validate paths, avoid shell injection, restrict permissions,
  prevent secret leakage, and treat model output as hostile input.

## Known implementation hazards to reject

- Ignoring backup/write/rollback errors.
- Replacing the first substring when multiple exact matches exist.
- Returning success when a file extension is unsupported.
- Using gofmt as a substitute for go vet or tests.
- Assuming py_compile proves runtime correctness.
- Parsing only one stack-trace format without a safe fallback.
- Compiling regular expressions on every log line.
- Allowing arbitrary paths or symlinks outside the workspace.
- Creating a branch, pushing, or opening a PR before verification and approval.
