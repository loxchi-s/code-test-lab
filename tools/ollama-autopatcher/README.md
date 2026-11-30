# Ollama Auto-Patcher Go Core

This is a standalone Go module for deterministic, CPU-only triage. It is intentionally isolated from the repository's Python package.

## Current scope

- `internal/logcleaner`: conservative GitHub Actions log cleanup with 4 MiB input and 5,000-line output bounds.
- `internal/classifier`: ordered diagnostic labels and SHA-256 fingerprints. Classification is descriptive only; it never selects or applies a repair.
- `internal/sourcelocator`: Go/Python diagnostic parsing, workspace containment checks, regular-file validation, 8 MiB source limit, and bounded source windows (radius <= 100).

All current packages use only the Go standard library. Their unit tests do not require Ollama, GitHub CLI, a database, or network access.

## Local verification

Run from this directory:

```sh
go test -race -count=1 ./...
go vet ./...
gofmt -d ./internal
```

A non-empty `gofmt -d` result means formatting is not clean.

## Explicitly not implemented

There is no GitHub log-fetch adapter, Ollama client, prompt/token-budget builder, patch parser/validator, file writer, process runner, verification sandbox, persistent memory, or PR publisher yet. No code in this module mutates repository files or starts external processes.

## Security boundary

Source path checks reject traversal and symlink targets outside the workspace. They are suitable for a workspace that is not being concurrently modified by an untrusted actor; they are not yet a race-free file-descriptor sandbox. Do not use this module to process hostile concurrently-mutated workspaces until descriptor-relative path handling is implemented.

## Next implementation order

1. Verify this core with the GitHub Actions workflow.
2. Add strict patch-envelope parsing and in-memory unique-match validation.
3. Add prompt-size budgeting and an Ollama adapter with loopback-only transport.
4. Add staged candidate generation and isolated verification.
5. Add evidence persistence only after the storage contract is designed.
6. Consider publication adapters only behind an explicit authorization gate.
