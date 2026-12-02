# Qwen2.5-Coder 1.5B — GGUF Q4_K_M

This directory defines the reproducible runtime profile and GitHub Release packaging for the Qwen2.5-Coder 1.5B GGUF model.

## Provenance

- Upstream repository: [Qwen/Qwen2.5-Coder-1.5B-Instruct-GGUF](https://huggingface.co/Qwen/Qwen2.5-Coder-1.5B-Instruct-GGUF)
- Immutable upstream revision: f86cb2c1fa58255f8052cc32aeede1b7482d4361
- File: qwen2.5-coder-1.5b-instruct-q4_k_m.gguf
- Quantization: Q4_K_M
- Size: 1,117,320,768 bytes
- SHA-256: cc324af070c2ecbfd324a30884d2f951a7ff756aba85cb811a6ec436933bb046
- License: Apache-2.0 (upstream license is included in the release)

**Important:** the GGUF weights are the original upstream Qwen weights. This repository does not fine-tune or alter the model weights. The adjustment is the inference/runtime profile below.

## Runtime profile

| Setting | Value |
|---|---:|
| Context (num_ctx) | 4096 |
| Output cap (num_predict) | 768 |
| CPU threads | 4 |
| Temperature | 0.1 |
| Top-p | 0.3 |
| Top-k | 15 |
| Repeat penalty | 1.1 |
| Repeat lookback | 64 |
| Stop sequence | <|im_end|> |
| Attempts | 1 |
| Automatic retry | Disabled |

The prompt must fit the configured context budget. The runtime must reject oversized prompts rather than truncate input or silently drop context.

## Download the GitHub Release

The release workflow downloads the pinned upstream GGUF, checks the exact file size and SHA-256, and publishes the model together with the profile and license.

~~~sh
gh release download qwen25-coder-1.5b-gguf-v1.0.0 \\
  --repo loxchi-s/code-test-lab
sha256sum --check SHA256SUMS
~~~

The release contains the GGUF file, SHA256SUMS, runtime-profile.json, Modelfile, this README, and the upstream Apache-2.0 license.

## Run with llama.cpp

Build/install llama.cpp separately, then start the local server:

~~~sh
llama-server \\
  --model ./qwen2.5-coder-1.5b-instruct-q4_k_m.gguf \\
  --host 127.0.0.1 \\
  --port 8080 \\
  --ctx-size 4096 \\
  --threads 4
~~~

Send one inference request using the release profile:

~~~sh
curl --fail --silent --show-error http://127.0.0.1:8080/v1/chat/completions \\
  -H 'Content-Type: application/json' \\
  --data-binary @- <<'JSON'
{
  "model": "qwen2.5-coder-1.5b",
  "messages": [
    {
      "role": "user",
      "content": "Write one Go function that adds two integers. Output code only."
    }
  ],
  "max_tokens": 768,
  "temperature": 0.1,
  "top_p": 0.3,
  "top_k": 15,
  "repeat_penalty": 1.1,
  "repeat_last_n": 64,
  "stop": ["<|im_end|>"]
}
JSON
~~~

Use one request per inference. Do not automatically retry malformed, duplicated, incomplete, or contract-invalid model output. Validate the output before passing it to any execution sandbox.

## Import into Ollama

Place the downloaded GGUF beside Modelfile, then run:

~~~sh
ollama create qwen25-coder-1.5b-adjusted -f Modelfile
ollama run qwen25-coder-1.5b-adjusted
~~~

Ollama applies the sampling/context parameters in the Modelfile. The one-attempt/no-retry rule belongs to the calling application; it is not enforced by a model file.

## Publish a new release

After this change is merged, run **Actions → Release Qwen2.5-Coder GGUF → Run workflow** on main. The workflow accepts only tags matching qwen25-coder-1.5b-gguf-vMAJOR.MINOR.PATCH, downloads from the pinned upstream revision, verifies SHA-256 and byte size, and refuses to overwrite an existing release.

No model binary is committed to Git.
