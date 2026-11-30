# Ollama Auto-Patcher Go Core

Standalone Go module for deterministic, CPU-side CI triage and a safe local Ollama model smoke test.

## Model smoke test

The CLI performs exactly one inference against a loopback Ollama endpoint. It does not retry, write source files, execute model output, create branches, or publish changes.

Start Ollama and ensure the model is already available locally:

```sh
ollama serve
ollama list
```

From this directory, provide a prompt through standard input:

```sh
cat prompt.txt | go run ./cmd/model-smoke
```

Defaults match the current Qwen2.5-Coder test profile:

- model: `qwen2.5-coder:1.5b`
- context: 16,384
- output cap: 768
- temperature: 0.1
- top_p: 0.3
- top_k: 15
- repeat_penalty: 1.1
- repeat_last_n: 64
- num_thread: 4
- one request, zero retries
- 10-minute timeout

Override settings with CLI flags, for example:

```sh
cat prompt.txt | go run ./cmd/model-smoke \
  -model qwen2.5-coder:1.5b \
  -num-ctx 16384 -num-predict 768 \
  -template-reserve 1024 -timeout 10m
```

The report includes preflight upper-bound tokens, Ollama-reported prompt/output tokens, server phase durations, wall duration, and throughput. Preserve the complete JSON report for each test run.

## Token preflight contract

The tokenizer adapter is deliberately scoped to Qwen2.5-Coder's byte-level BPE family. It uses UTF-8 byte length as a conservative upper bound and adds an explicit hidden-template reserve (default 1,024 tokens). This is not an exact tokenizer count. The budget fails closed if the model family, prompt, reserve, or context does not validate. The Ollama-reported `prompt_eval_count` is retained as runtime evidence and must not exceed the preflight budget.

Do not lower the template reserve without a measured validation against the installed model's actual prompt template. For a different model family, implement and independently validate a compatible estimator before enabling inference.

## Existing core packages

- `internal/logcleaner`: bounded GitHub Actions log cleanup.
- `internal/classifier`: deterministic error labels and fingerprints.
- `internal/sourcelocator`: Go/Python diagnostic parsing and rooted workspace reads.
- `internal/patchvalidator`: strict patch envelope and in-memory candidate validation.
- `internal/promptbudget`: fail-closed 90% context budget.
- `internal/ollama`: loopback-only, bounded Ollama adapter with one request and no retry.
- `internal/tokenizer`: Qwen2.5-Coder byte-level BPE upper-bound estimator.

## Verification

```sh
go test -race -count=1 ./...
go vet ./...
gofmt -d .
```

The model smoke test requires a running local Ollama service and a pre-pulled model. Unit tests do not require Ollama or network access.

## Safety boundary

This is an inference and patch-validation harness, not an operating-system security boundary for executing arbitrary generated code. Model output remains untrusted and is never executed or applied by this CLI. Candidate execution requires a separately isolated container/VM with network disabled, bounded CPU/memory/PIDs, read-only inputs, and disposable storage. Unsupported checks are never reported as passed.
