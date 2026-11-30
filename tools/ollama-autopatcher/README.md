# Ollama Auto-Patcher Go Core

This is a standalone Go module for deterministic, CPU-only triage. It is intentionally isolated from the repository's Python package.

## Current scope

- `internal/logcleaner`: conservative GitHub Actions log cleanup with 4 MiB input and 5,000-line output bounds.
- `internal/classifier`: ordered diagnostic labels and SHA-256 fingerprints. Classification is descriptive only; it never selects or applies a repair.
- `internal/sourcelocator`: Go/Python diagnostic parsing, `os.Root` workspace confinement, regular-file validation, 8 MiB source limit, and bounded source windows (radius <= 100).
- `internal/patchvalidator`: strict `<old>/<new>` envelope parsing, bounded UTF-8 payloads, exact unique-match validation (including overlapping matches), in-memory candidate generation, stale-source detection, and before/after SHA-256 integrity checks.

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

The Go core passed GitHub Actions run [#50](https://github.com/loxchi-s/code-test-lab/actions/runs/46328276206) on commit `71b56534ce7d3e5aa2db9a1008a67daee419cd7a`. The run completed formatting validation, race-enabled unit tests for all four packages, and `go vet ./...`. This evidence applies to the Go source at that commit; re-run CI after any subsequent Go source changes.

## Explicitly not implemented

There is no GitHub log-fetch adapter, Ollama client, prompt/token-budget builder, file writer, process runner, verification sandbox, persistent memory, or PR publisher yet. The patch validator only creates an in-memory candidate; no code in this module mutates repository files or starts external processes.

## Security boundary

Source reads are anchored to an `os.Root` opened on the workspace. Traversal and symlink escapes are rejected by the rooted filesystem API. Reads are capped even if a file grows after its initial stat. The source can still be modified in place while being read; a later patch stage must bind proposals to a content hash and reject stale snapshots.

## Next implementation order

1. Verify the parser and validator with the GitHub Actions workflow.
2. Add prompt-size budgeting and an Ollama adapter with loopback-only transport.
3. Add stale-source revalidation and staged candidate verification without touching the working tree.
4. Add isolated process execution with bounded resources and cancellation.
5. Add evidence persistence only after the storage contract is designed.
6. Consider publication adapters only behind an explicit authorization gate.
