---
name: ollama-go-autopatcher
description: >
  Safely triage CI/runtime logs, locate Go or Python source, request minimal
  candidate patches from a local Ollama model, and validate patches with
  deterministic CPU-side checks. Use when building or reviewing an automated
  Go/Python repair workflow. Never apply or publish an unverified patch.
compatibility: Go 1.27+, Python 3.12+, Ollama local HTTP API, and a local
  Qwen2.5-Coder tokenizer.json asset. GitHub CLI is optional.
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

The Go core lives in `tools/ollama-autopatcher/`. It includes bounded log cleanup,
deterministic error classification/fingerprinting, Go/Python source-location
parsing with workspace containment checks, strict `<old>/<new>` envelope
parsing, in-memory candidate generation with SHA-256 validation, a fail-closed
90% prompt budget, a loopback-only Ollama adapter, and a Qwen2.5-Coder
ByteLevel-BPE tokenizer adapter that loads a local Hugging Face `tokenizer.json`.
The `cmd/model-smoke` CLI performs exactly one inference, uses the configured
sampling values, refuses to truncate the prompt, and emits token counts,
server timing metrics, throughput, and explicit attempts/retry counts. The
model smoke path does not execute or apply model output. Unit tests are included
beside each package, and GitHub Actions validates formatting, race-enabled
unit tests, `go vet`, dependency integrity, and CLI compilation.

The model smoke harness is a controlled inference test path, not a complete
auto-patcher or an OS security sandbox for running generated code. GitHub log
acquisition, filesystem-level source re-read/revalidation, staged file writes,
isolated candidate verification, evidence persistence, and publication
adapters remain unimplemented. The candidate validator only creates an
in-memory candidate and never writes files or executes commands. Inference
requires the exact Qwen2.5 tokenizer asset and a budget result sealed by the
prompt-budget constructor. The template reserve is explicit and configurable;
Ollama's server-reported `prompt_eval_count` is retained as runtime evidence.
The local Ollama API documentation does not document `/api/tokenize`, so the
harness does not assume that endpoint exists. Do not describe the full
repair workflow as end-to-end until the missing execution and evidence layers
are implemented and independently verified.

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
   escapes, verify regular files, and extract a bounded line window.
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
   exact old-block match; verify the file hash has not changed since reading;
   reject path escapes, empty patches, oversized patches, and unexpected
   edits. Stage a candidate copy rather than editing the working tree directly.
8. **Verification (Go / CPU):** run formatters, static analysis, unit tests,
   and relevant regression tests in a restricted process/container with
   timeouts and resource limits. Unsupported checks are not success.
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
