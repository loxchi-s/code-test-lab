# Ollama Auto-Patcher Go Core

This is a standalone Go 1.27 module for deterministic, CPU-only triage. It is intentionally isolated from the repository's Python package.

## Current scope

- `internal/logcleaner`: conservative GitHub Actions log cleanup with 4 MiB input and 5,000-line output bounds.
- `internal/classifier`: ordered diagnostic labels and SHA-256 fingerprints. Classification is descriptive only; it never selects or applies a repair.
- `internal/sourcelocator`: Go/Python diagnostic parsing, `os.Root` workspace confinement, regular-file validation, 8 MiB source limit, bounded source windows (radius <= 100), full-file SHA-256 snapshots, and explicit stale-snapshot revalidation.
- `internal/patchvalidator`: strict `<old>/<new>` envelope parsing, bounded UTF-8 payloads, exact unique-match validation (including overlapping matches), in-memory candidate generation, stale-source detection, and before/after SHA-256 integrity checks.
- `internal/patchflow`: application-layer orchestration through a `SourceReader` port; validates normalized relative paths and snapshot hashes, re-reads current source, rejects stale content, then builds an in-memory candidate. Unit tests use fake readers; integration tests exercise the rooted filesystem adapter.
- `internal/promptbudget`: fail-closed prompt budgeting with a 90% input-context ceiling, output-token reservation, and no truncation or context dropping. A model-compatible conservative tokenizer estimator must be injected; missing or failed estimation blocks inference.
- `internal/ollama`: bounded non-streaming `/api/generate` adapter restricted to loopback IPs, with proxies and redirects disabled, request timeouts, response-size limits, and post-generation token-usage checks.

All current packages use only the Go standard library. Their unit tests do not require Ollama, GitHub CLI, a database, or network access.

## Local verification

Run from this directory:

```sh
go test -race -count=1 ./...
go vet ./...
gofmt -d ./internal
```

A non-empty `gofmt -d` result means formatting is not clean. The workflow can be run automatically on matching pushes/PRs or manually from the GitHub Actions tab using `workflow_dispatch`.

## CI evidence

The Go core, strict patch validator, prompt budgeter, and loopback Ollama adapter passed GitHub Actions run [#54](https://github.com/loxchi-s/code-test-lab/actions/runs/46329402145) on commit `8759161a29dc623b88618187d1e97fdfb5731a4b`. The run completed `gofmt` validation, race-enabled unit tests for all six packages, and `go vet ./...`. The production tokenizer implementation is still missing, so the Ollama adapter must not be invoked until a conservative model-compatible estimator is provided. The prompt-budget result is now sealed against accidental field mutation, and the client rejects unverified result literals.

## Explicitly not implemented

There is no production tokenizer implementation, GitHub log-fetch adapter, candidate staging writer, process runner, verification sandbox, persistent evidence store, or PR publisher yet. `patchflow.BuildCandidate` now provides deterministic orchestration for source re-read, full-file SHA-256 verification, and in-memory candidate construction. It does not apply or persist the candidate, execute verification commands, or connect the model proposal flow end to end. Do not assume an upstream `/api/tokenize` endpoint is available in stable Ollama releases; verify the installed Ollama version and endpoint support before designing an adapter. The Ollama adapter cannot be used for inference until a model-compatible conservative tokenizer is provided. The patch validator only creates an in-memory candidate; no code in this module mutates repository files or starts external processes.

## Security boundary

`FilesystemSourceReader` reads bounded regular files through an `os.Root` opened on the workspace and rejects non-local or non-normalized paths. The application layer independently compares the bytes returned by the port with the captured full-file SHA-256 before candidate construction. No writer exists yet. Any future apply stage must close the time-of-check/time-of-use gap with an atomic compare-and-replace or equivalent serialized write protocol.

## Next implementation order

1. Validate prompt budgeting and the Ollama adapter in GitHub Actions.
2. Implement and independently verify a model-compatible conservative tokenizer adapter against the installed Ollama version; do not rely on an unmerged upstream endpoint proposal. Until then, inference remains blocked.
3. Add a candidate workspace/staging adapter that preserves file permissions and line endings without modifying the original working tree, then verify its cleanup and failure semantics.
4. Add isolated process execution with bounded resources and cancellation.
5. Add evidence persistence only after the storage contract is designed, then consider publication adapters behind explicit authorization.
