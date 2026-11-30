# Ollama Auto-Patcher Go Core

This is a standalone Go 1.27 module for deterministic, CPU-only triage. It is intentionally isolated from the repository's Python package.

## Current scope

- `internal/logcleaner`: conservative GitHub Actions log cleanup with 4 MiB input and 5,000-line output bounds.
- `internal/classifier`: ordered diagnostic labels and SHA-256 fingerprints. Classification is descriptive only; it never selects or applies a repair.
- `internal/sourcelocator`: Go/Python diagnostic parsing, `os.Root` workspace confinement, regular-file validation, 8 MiB source limit, bounded source windows (radius <= 100), full-file SHA-256 snapshots, and explicit stale-snapshot revalidation.
- `internal/patchvalidator`: strict `<old>/<new>` envelope parsing, bounded UTF-8 payloads, exact unique-match validation (including overlapping matches), in-memory candidate generation, stale-source detection, and before/after SHA-256 integrity checks.
- `internal/patchflow`: application-layer orchestration through a `SourceReader` port; validates normalized relative paths and snapshot hashes, re-reads current source, rejects stale content, then builds an in-memory candidate. Unit tests use fake readers; integration tests exercise the rooted filesystem adapter.
- `internal/candidateworkspace`: bounded staging of a repository copy; rejects symlinks and special files, excludes `.git` and known credential paths, screens file contents for common private-key/API-token markers, exposes non-secret exclusion metadata, enforces entry/depth/per-file/aggregate byte limits, preserves file permissions and line endings, applies the candidate only to the staged copy, and removes the workspace through an idempotent cleanup method.
- `internal/modeltokenizer`: bounded, SHA-256-verified Hugging Face `tokenizer.json` loader using a pinned Go tokenizer implementation. It records the caller-supplied Ollama model digest, model tag, tokenizer repository revision, and effective template digest as provenance; a separate model-inspection step must verify those values against the running server before inference. It counts already-rendered raw prompts and rejects unsupported tokenizer pipelines. It does not download assets or render chat templates.
- `internal/promptbudget`: fail-closed prompt budgeting with a 90% input-context ceiling, output-token reservation, and no truncation or context dropping. An exact model-compatible tokenizer estimator must be injected; missing or failed estimation blocks inference.
- `internal/ollama`: bounded loopback-only Ollama adapter. `Inspect` reads the exact local model digest from `/api/tags` and its template/architecture/context length from `/api/show`. `Generate` sends an already-rendered prompt with `raw: true`, disables server-side template expansion, and rejects any mismatch between tokenizer preflight and Ollama's `prompt_eval_count`. Proxies and redirects are disabled.
- `internal/inferencegate`: application orchestration through injected inspection, template-rendering, model-bound-tokenizer, and generation ports. It validates the inspected model/template identity before rendering, derives `num_ctx` only from inspected metadata, bounds untrusted render input/template sizes, builds the 90% prompt budget, and validates the returned model/token usage before accepting output. Unit tests use fakes and do not require Ollama or network access. The renderer is an interface only; no production renderer is supplied.
- `internal/ollamaadapter`: translates the Ollama HTTP client into the inference-gate ports; a loopback `httptest` verifies inspection and raw generation without an external Ollama process.
- `internal/inferencecomposition`: the sole composition root that owns the Ollama adapter and gate. It rejects nil and typed-nil renderers before opening transport, exposes generation through a lifecycle-guarded runtime, prevents new requests after `Close`, waits for in-flight requests before closing idle transport connections, and has transport-free lifecycle tests. It still requires a caller-supplied production renderer and model-bound tokenizer; it does not provide a runnable CLI or silently select a model.
- `internal/architecture`: AST-based import-boundary test; only the composition root may import the Ollama adapter, and only the adapter may import the low-level Ollama transport.

All packages are CPU-only. The tokenizer adapter uses the Apache-2.0 `github.com/tmc/lib/hf/hftokenizer` module; its tokenizer asset is supplied by the operator and is never fetched at runtime. Unit tests do not require Ollama, GitHub CLI, a database, or network access.

## Local verification

Run from this directory:

```sh
go test -race -count=1 ./...
go vet ./...
gofmt -d ./internal
```

A non-empty `gofmt -d` result means formatting is not clean. The workflow can be run automatically on matching pushes/PRs or manually from the GitHub Actions tab using `workflow_dispatch`.

## CI evidence

Latest verified run [46372179270](https://github.com/loxchi-s/code-test-lab/actions/runs/46372179270) passed on branch `feat/ollama-go-autopatcher-v1`, commit `8701c60d65d1bb55b69ef3c1035fbb59f54a4087`. The run completed Go toolchain verification, bounded Linux isolation capability probe, pinned module verification, formatting, seccomp kernel integration, unit tests with the race detector (including runtime-close/cancellation lifecycle coverage), and static analysis. A subsequent documentation-only change clarifies that production `TemplateRenderer` implementations must promptly honor context cancellation because `Runtime.Close` waits for in-flight generation calls; that documentation commit still requires its own CI run. This is CI evidence for that exact commit only; it does not establish production readiness or prove behavior on every target Linux host. The branch is currently unprotected (`protected: false`); required-check enforcement is therefore not established. No production Ollama model has been selected or inspected. The exact production model digest, full tokenizer repository revision/asset SHA-256, and effective Ollama template SHA-256 remain unprovisioned. The existing `qwen2.5-coder:1.5b` string appears in unit tests only and is not an approved production model binding. Inference remains not production-ready.

## Explicitly not implemented

There is no production template renderer, production tokenizer asset binding, GitHub log-fetch adapter, process runner, isolated verification environment, persistent evidence store, or PR publisher yet. The gate, Ollama adapter, and composition root are implemented, but no CLI or production renderer is wired. The low-level `ollama.Client.Generate` method remains exported inside its package; an AST architecture test restricts imports of that package to `internal/ollamaadapter` and restricts adapter imports to `internal/inferencecomposition`. This is a CI-enforced architecture boundary, not a Go language-level capability boundary; do not bypass or disable the architecture test. `patchflow.BuildCandidate` provides deterministic source re-read, full-file SHA-256 verification, and in-memory candidate construction. `candidateworkspace.Stage` copies a bounded repository tree into a temporary workspace and applies the candidate only to that copy. It does not execute verification commands, provide OS-level process isolation, or connect the model proposal flow end to end. Do not assume an upstream `/api/tokenize` endpoint is available in stable Ollama releases; verify the installed Ollama version and endpoint support before designing an adapter. The patch validator only creates an in-memory candidate; no code in this module mutates repository files or starts external processes.

## Security boundary

`FilesystemSourceReader` reads bounded regular files through an `os.Root` opened on the workspace. `candidateworkspace.Stage` separately opens the source root with `os.Root`, rejects symlinks and special files, excludes `.git`, known credential directories/files (including `.env`, SSH/cloud credentials, private-key/keystore extensions), and files matching common private-key/API-token markers. It enforces 20,000 entries, depth 64, 32 MiB per file, and 256 MiB aggregate content, then applies the candidate only after revalidating the copied target's hashes. Safe example files such as `.env.example` remain eligible. The workspace exposes excluded paths/reasons without copying secret values. It preserves file modes and raw bytes (including CRLF), and `Workspace.Close` restores directory writability before removal. The staging directory must be outside the source tree. This is defense-in-depth, not a complete secret scanner: unknown formats and novel credentials may evade the rules. It remains a disposable copy, not a process sandbox; no repository commands are run. A future publication/apply stage must still use an atomic compare-and-replace or equivalent serialized protocol.

## Next implementation order

1. Provision the exact tokenizer.json for the installed Ollama model at a full immutable Hugging Face revision, record its SHA-256, and generate a golden token-count corpus with the reference tokenizer. Capture the installed Ollama model digest and effective template digest; inference remains blocked until all identity values match. The adapter intentionally does not depend on an undocumented or unverified `/api/tokenize` endpoint.
2. Implement a production template renderer for the pinned model template with a reviewed compatibility policy, then add a CLI entry point that composes the renderer and pinned model-bound tokenizer through `internal/inferencecomposition`. The adapter and import-boundary test are implemented; production rendering and runnable wiring remain open.
3. Run a read-only capability preflight on the intended Linux host for Bubblewrap, unprivileged namespaces, seccomp, and delegated cgroup v2 controllers. The architecture and acceptance criteria are in [the Linux process-isolation design](../../skills/ollama-go-autopatcher/references/linux-process-isolation.md).
4. Implement the Bubblewrap and cgroup v2 adapters only after the preflight proves the required controls are available. Keep execution fail-closed; the candidate workspace is only a staging copy and is not a sandbox.
5. Add adversarial process-isolation tests, bounded output collection, descendant cancellation, and evidence capture before enabling repository commands.
6. Add evidence persistence only after the storage contract is designed; consider publication adapters only behind a separate policy gate and explicit authorization.
