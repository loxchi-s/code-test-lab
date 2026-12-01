# Ollama Auto-Patcher Go Core

Standalone Go module for deterministic CI triage and a safe local Ollama model smoke test.

## Prepare the local tokenizer

Ollama's stable public API documentation does not document a model-tokenization endpoint. The Go harness therefore loads the exact Qwen2.5 tokenizer from a local Hugging Face `tokenizer.json`; it does not approximate token counts and does not download assets at runtime.

Download the tokenizer asset for the same Qwen2.5-Coder model family:

```sh
mkdir -p .model-assets/qwen2.5-coder-1.5b
curl --fail --location --output .model-assets/qwen2.5-coder-1.5b/tokenizer.json \
  https://huggingface.co/Qwen/Qwen2.5-Coder-1.5B-Instruct/resolve/2e1fd397ee46e1388853d2af2c993145b0f1098a/tokenizer.json
```

The upstream tokenizer asset is about 7 MB. The repository revision is pinned to `2e1fd397ee46e1388853d2af2c993145b0f1098a` and verified against SHA-256 `c0382117ea329cdf097041132f6d735924b697924d6f6fc3945713e96ce87539`. Keep model assets outside Git; `.model-assets/` should be ignored. The loader rejects unsupported tokenizer compositions rather than silently using a fallback. CI also downloads this public tokenizer asset and runs the tokenizer-only preflight path; it does not download model weights or run inference.

To validate the local tokenizer asset without contacting Ollama:

```sh
printf 'Tokenizer smoke test' | go run ./cmd/model-smoke \
  -tokenizer-only \
  -tokenizer-json .model-assets/qwen2.5-coder-1.5b/tokenizer.json
```

## Run one model inference

Start Ollama and ensure the model is already available locally:

```sh
ollama serve
ollama list
```

From this directory, provide the prompt through standard input:

```sh
cat prompt.txt | go run ./cmd/model-smoke \
  -model qwen2.5-coder:1.5b \
  -tokenizer-json .model-assets/qwen2.5-coder-1.5b/tokenizer.json
```

Defaults match the current Qwen2.5-Coder test profile:

- context: 16,384
- output cap: 768
- temperature: 0.1
- top_p: 0.3
- top_k: 15
- repeat_penalty: 1.1
- repeat_last_n: 64
- stop: `<|im_end|>`
- num_thread: 4
- hidden template reserve: 1,024 tokens
- safety reserve: 256 tokens
- one retry at most for transient network failures; validation and output-contract failures are never retried
- 10-minute timeout

Change values with explicit CLI flags. The prompt budget includes both the system instruction and user prompt in the exact tokenizer count, plus the hidden-template reserve and is capped at the lower of 90% of context or context minus output and safety reserves. Tokenizer preflight also rejects prompts above 4 KiB because the pinned BPE implementation has quadratic worst-case merge work; this fixed ceiling keeps preflight bounded even when `num_ctx` is configured unusually high. No prompt truncation or context dropping occurs.

## Evidence report

The inference workflow pins the Ollama model manifest SHA-256 to `d7372fd828518a4d38b1eb196c673c31a85f2ed302b3d1e406c4c2d1b64a0668`; it fails closed if the mutable model tag resolves to different bytes. Before inference, the CLI independently reads `/api/tags` from the configured loopback Ollama endpoint, requires exactly one matching model tag, validates its 64-character SHA-256 digest, and compares it with the optional expected digest supplied through `-model-digest` or `OLLAMA_MODEL_DIGEST`. The JSON report contains the API-derived digest. `model_digest_verified` is true only when an expected digest was supplied and matches the API result; without an expected pin, the digest is reported as observed but unpinned (`model_digest_verified=false`). The caller-supplied expected digest is never reported as observed evidence.

The CLI prints one JSON report containing status, API-derived model digest and verification status, tokenizer identity, estimated input tokens, Ollama-reported prompt/output tokens, context limits, attempt/retry counts, wall duration, server total/load/prompt-evaluation/generation durations, throughput, finish reason, and model output. Ollama durations are reported in nanoseconds by the API and converted to milliseconds in the report. If Ollama stops at the output limit, the CLI emits an `incomplete` report with available token/timing telemetry, omits model output, and exits nonzero; partial output is never presented as a usable candidate.

Preserve the complete JSON output for every test. The server's `prompt_eval_count` must not exceed the preflight budget. Inference uses one initial request and permits at most one retry for transient network errors; validation and output-contract failures are not retried.

## Existing core packages

- `internal/logcleaner`: bounded GitHub Actions log cleanup.
- `internal/classifier`: deterministic error labels and fingerprints.
- `internal/sourcelocator`: Go/Python diagnostic parsing and rooted workspace reads.
- `internal/patchvalidator`: strict patch envelope and in-memory candidate validation.
- `internal/promptbudget`: fail-closed 90% context budget.
- `internal/ollama`: loopback-only, bounded Ollama adapter with one request and no retry.
- `internal/tokenizer`: exact Qwen2.5 ByteLevel BPE tokenization from a local tokenizer asset.

## Verification

```sh
go test -race -count=1 ./...
go vet ./...
gofmt -d .
go build ./cmd/model-smoke
```

Unit tests do not require Ollama or network access. The model smoke test requires a running local Ollama service, a pre-pulled model, and the local tokenizer asset.

## Safety boundary

This is an inference and patch-validation harness, not an operating-system security boundary. Model output remains untrusted and is never executed or applied by the CLI or on the host. The CI inference workflow executes the generated `Add` function only inside the separate Go container described below. Unsupported checks are never reported as passed.

## Execute model output in the Go sandbox

After the output-contract validator accepts the model response, CI creates a disposable workspace containing the generated function and trusted table-driven tests. It invokes the existing policy-driven Docker adapter:

- Chainguard Go image: `cgr.dev/chainguard/go:latest`, pinned to the multi-platform image-index digest `sha256:21829afc023818562ed6eb50ece3f6f0e38f81a2a80bd6bd8c229251af6fb93d`; the current Go toolchain is 1.27.4. The public image configuration has no declared volumes, so it passes the adapter's image-volume rejection check.
- Workspace: bind-mounted read-only at `/workspace`; the container working directory is fixed to that path.
- Isolation: network disabled, read-only container root, non-root UID/GID 10001, all capabilities dropped, no-new-privileges, and the existing 2 GiB memory / 2 CPU / 256 PID / 20-minute policy.
- Writable storage: `/tmp` is a bounded no-exec tmpfs. Go build cache and temporary compiler output use a separate 512 MiB disposable `/go-cache` tmpfs because `go test` must execute its compiled test binary.
- Dependency policy: `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, and `-mod=readonly`; the smoke test uses only the Go standard library and does not download dependencies.
- Image supply chain: CI creates an OS-package SBOM for the exact pinned Go image and runs Grype with a high-severity failure threshold; the workflow refuses to pass if the SBOM contains no recognized OS packages.
- Evidence: the Go sandbox report is uploaded with the inference report. Container cleanup is automatic on normal completion; the adapter attempts bounded cleanup after timeout or interruption.

The current AST contract accepts only one `Add(a, b int) int` function whose body returns the sum of its two parameters; the sandbox executes that validated function and the trusted tests, not unrestricted model output. If later contracts permit more expressive code, the same container boundary remains defense-in-depth and is not equivalent to a dedicated VM or hardened micro-VM.
