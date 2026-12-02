# Qwen2.5-Coder 1.5B — GGUF Q4_K_M

This directory defines the reproducible runtime profile and GitHub Release packaging for the Qwen2.5-Coder 1.5B GGUF model.

## Provenance

- Base model: [Qwen/Qwen2.5-Coder-1.5B-Instruct](https://huggingface.co/Qwen/Qwen2.5-Coder-1.5B-Instruct)
- Quantized GGUF repository: [bartowski/Qwen2.5-Coder-1.5B-Instruct-GGUF](https://huggingface.co/bartowski/Qwen2.5-Coder-1.5B-Instruct-GGUF)
- Immutable GGUF revision: 1af47f78b1f9b0c242fabe43f7a365d5a67f3207
- File: Qwen2.5-Coder-1.5B-Instruct-Q4_K_M.gguf
- Weight quantization: Q4_K_M
- Size: 986,048,800 bytes (about 941 MiB)
- SHA-256: f530705d447660a4336c329981af164b471b60b974b1d808d57e8ec9fe23b239
- Quantized by: bartowski
- License: Apache-2.0 (base-model license is included in the release)

**Important:** this is the existing upstream bartowski quantization of Qwen weights. This repository does not fine-tune or alter the GGUF weights. The adjustment is the inference/runtime profile below. KV-cache quantization is independent of the GGUF weight quantization.

## Runtime profile

| Setting | Value |
|---|---:|
| Context (num_ctx) | 4096 |
| Maximum prompt tokens | 3328 |
| Output cap (num_predict) | 768 |
| CPU threads | 4 |
| Parallel slots | 1 |
| Context shifting | Disabled |
| K cache type (llama.cpp) | Q8_0 |
| V cache type (llama.cpp) | Q8_0 |
| Temperature | 0.1 |
| Top-p | 0.3 |
| Top-k | 15 |
| Repeat penalty | 1.1 |
| Repeat lookback | 64 |
| Stop sequence | `<|im_end|>` |
| Attempts | 1 |
| Automatic retry | Disabled |

The prompt must fit the configured context budget. The runtime must reject oversized prompts rather than truncate input or silently drop context.

The `run_server.py` launcher reads and validates this profile, then maps its context, output cap, thread, parallel-slot, context-shift, K/V cache, and sampling defaults to llama.cpp arguments. It fails closed if the profile violates the Q8_0, one-attempt, or no-truncation contract. The launcher also exposes `validate_prompt_budget(token_count, profile)` for request clients. Clients must obtain the token count from the same model tokenizer (for example, llama.cpp's `/tokenize` endpoint), call `validate_prompt_budget` and `validate_output_budget` before inference, and pass the profile's sampling values and stop sequence in the completion request. The accepted prompt boundary is 3,328 tokens; 3,329 is rejected. The accepted output boundary is 768 tokens; 769 is rejected. The runtime does not truncate or silently drop prompt content. The llama-server `--predict` setting supplies the default; API clients must still call the validators and keep their request within both limits.

## Download the GitHub Release

The release workflow downloads the pinned GGUF, checks the exact file size and SHA-256, and publishes the model together with the profile and license.

~~~sh
gh release download qwen25-coder-1.5b-gguf-v1.0.0 \
  --repo loxchi-s/code-test-lab
sha256sum --check SHA256SUMS
~~~

The release contains the GGUF file, SHA256SUMS, runtime-profile.json, `run_server.py`, Modelfile, this README, and the Qwen base-model Apache-2.0 license.

## Run with llama.cpp

Build/install a llama.cpp version that supports `--cache-type-k` and `--cache-type-v`, then start the server with the runtime profile settings:

~~~sh
python run_server.py \
  --model ./Qwen2.5-Coder-1.5B-Instruct-Q4_K_M.gguf \
  --llama-server llama-server \
  --host 127.0.0.1 \
  --port 8080
~~~

The launcher passes `--cache-type-k q8_0` and `--cache-type-v q8_0` from the profile. These options quantize the K/V cache; they do not change the GGUF weight quantization from Q4_K_M. Use a llama.cpp build that exposes both options. The manual GitHub Actions workflow `Qwen2.5-Coder Q8_0 Runtime Inference` builds a pinned CPU version, verifies these options, downloads and checks the immutable GGUF, starts the server through this launcher, asserts K/V cache initialization, tokenizes the test prompt, validates both token budgets, and performs one real inference. Because GitHub only exposes `workflow_dispatch` workflows from the default branch, this workflow becomes dispatchable after the PR is merged to `main`.

Send one inference request using the sampling settings in the release profile:

~~~sh
curl --fail --silent --show-error http://127.0.0.1:8080/v1/chat/completions \
  -H 'Content-Type: application/json' \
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

~~~
ollama create qwen25-coder-1.5b-adjusted -f Modelfile
ollama run qwen25-coder-1.5b-adjusted
~~~

Ollama applies the sampling/context parameters in the Modelfile. The llama.cpp K/V cache options above are not configured by this Modelfile. The one-attempt/no-retry rule belongs to the calling application; it is not enforced by a model file.

## Publish a new release

After this change is merged, run **Actions → Release Qwen2.5-Coder GGUF → Run workflow** on main. The workflow accepts only tags matching qwen25-coder-1.5b-gguf-vMAJOR.MINOR.PATCH, downloads from the pinned bartowski revision, verifies SHA-256 and byte size, and refuses to overwrite an existing release.

No model binary is committed to Git.
