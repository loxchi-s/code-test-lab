#!/usr/bin/env python3
"""Launch llama-server using the adjacent, validated runtime profile."""

from __future__ import annotations

import argparse
import json
import math
import os
import shutil
from pathlib import Path
from typing import Any


PROFILE_PATH = Path(__file__).with_name("runtime-profile.json")


def load_profile(path: Path = PROFILE_PATH) -> dict[str, Any]:
    try:
        profile = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise ValueError(f"Cannot read runtime profile: {path}") from exc

    if not isinstance(profile, dict) or type(profile.get("schema_version")) is not int or profile["schema_version"] != 1:
        raise ValueError("Unsupported runtime profile schema")

    model = profile.get("model")
    runtime = profile.get("runtime")
    if not isinstance(model, dict) or not isinstance(runtime, dict):
        raise ValueError("Profile must contain model and runtime objects")
    if runtime.get("engine") != "llama.cpp":
        raise ValueError("Runtime engine must be llama.cpp")
    model_file = model.get("file")
    if model.get("format") != "GGUF" or not isinstance(model_file, str) or Path(model_file).name != model_file:
        raise ValueError("Profile must identify a safe GGUF filename")

    integer_fields = ("context_tokens", "max_prompt_tokens", "max_output_tokens", "threads", "parallel_slots")
    for field in integer_fields:
        if type(runtime.get(field)) is not int or runtime[field] <= 0:
            raise ValueError(f"runtime.{field} must be a positive integer")
    if runtime["max_prompt_tokens"] + runtime["max_output_tokens"] > runtime["context_tokens"]:
        raise ValueError("Prompt budget plus output cap exceeds the context window")

    for field in ("cache_type_k", "cache_type_v"):
        if runtime.get(field) != "q8_0":
            raise ValueError(f"runtime.{field} must be q8_0 for this profile")

    if runtime.get("context_shift") is not False:
        raise ValueError("Context shifting must remain disabled")
    if runtime.get("max_attempts") != 1 or runtime.get("retry") is not False:
        raise ValueError("Runtime must use one attempt with automatic retry disabled")
    if runtime.get("truncate_prompt") is not False or runtime.get("drop_context") is not False:
        raise ValueError("Prompt truncation and context dropping must remain disabled")

    for field in ("temperature", "top_p", "repeat_penalty"):
        value = runtime.get(field)
        if type(value) not in (int, float) or not math.isfinite(value):
            raise ValueError(f"runtime.{field} must be finite and numeric")
    if runtime["temperature"] < 0:
        raise ValueError("runtime.temperature must be non-negative")
    if not 0 < runtime["top_p"] <= 1:
        raise ValueError("runtime.top_p must be in (0, 1]")
    if runtime["repeat_penalty"] <= 0:
        raise ValueError("runtime.repeat_penalty must be positive")
    if type(runtime.get("top_k")) is not int or runtime["top_k"] <= 0:
        raise ValueError("runtime.top_k must be a positive integer")
    if type(runtime.get("repeat_last_n")) is not int or runtime["repeat_last_n"] <= 0:
        raise ValueError("runtime.repeat_last_n must be a positive integer")
    if not isinstance(runtime.get("stop"), list) or not runtime["stop"] or not all(
        isinstance(item, str) and item for item in runtime["stop"]
    ):
        raise ValueError("runtime.stop must be a non-empty list of strings")

    return profile


def build_server_command(
    profile: dict[str, Any],
    model_path: Path,
    server_binary: str = "llama-server",
    host: str = "127.0.0.1",
    port: int = 8080,
) -> list[str]:
    runtime = profile["runtime"]
    if not host or not 1 <= port <= 65535:
        raise ValueError("A non-empty host and valid TCP port are required")

    return [
        server_binary,
        "--model",
        str(model_path),
        "--host",
        host,
        "--port",
        str(port),
        "--ctx-size",
        str(runtime["context_tokens"]),
        "--threads",
        str(runtime["threads"]),
        "--parallel",
        str(runtime["parallel_slots"]),
        "--predict",
        str(runtime["max_output_tokens"]),
        "--temp",
        str(runtime["temperature"]),
        "--top-p",
        str(runtime["top_p"]),
        "--top-k",
        str(runtime["top_k"]),
        "--repeat-penalty",
        str(runtime["repeat_penalty"]),
        "--repeat-last-n",
        str(runtime["repeat_last_n"]),
        "--no-context-shift",
        "--cache-type-k",
        runtime["cache_type_k"],
        "--cache-type-v",
        runtime["cache_type_v"],
    ]



def validate_prompt_budget(prompt_token_count: int, profile: dict[str, Any]) -> None:
    """Reject requests that exceed the profile's token budget; never truncate."""
    if type(prompt_token_count) is not int or prompt_token_count < 0:
        raise ValueError("Prompt token count must be a non-negative integer")
    limit = profile["runtime"]["max_prompt_tokens"]
    if prompt_token_count > limit:
        raise ValueError(
            f"Prompt has {prompt_token_count} tokens; profile limit is {limit}"
        )


def completion_parameters(profile: dict[str, Any], max_tokens: int | None = None) -> dict[str, Any]:
    """Return request-level sampling defaults from the validated profile."""
    runtime = profile["runtime"]
    output_limit = runtime["max_output_tokens"] if max_tokens is None else max_tokens
    if type(output_limit) is not int or not 1 <= output_limit <= runtime["max_output_tokens"]:
        raise ValueError("Request max_tokens must be between 1 and the profile output cap")
    return {
        "max_tokens": output_limit,
        "temperature": runtime["temperature"],
        "top_p": runtime["top_p"],
        "top_k": runtime["top_k"],
        "repeat_penalty": runtime["repeat_penalty"],
        "repeat_last_n": runtime["repeat_last_n"],
        "stop": list(runtime["stop"]),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", type=Path, default=PROFILE_PATH)
    parser.add_argument("--model", type=Path)
    parser.add_argument("--llama-server", default="llama-server")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=8080)
    args = parser.parse_args()

    try:
        profile = load_profile(args.profile)
        model_path = args.model or args.profile.parent / profile["model"]["file"]
        if not model_path.is_file():
            raise ValueError(f"GGUF model file does not exist: {model_path}")
        if shutil.which(args.llama_server) is None and not Path(args.llama_server).is_file():
            raise ValueError(f"llama-server executable not found: {args.llama_server}")

        command = build_server_command(
            profile,
            model_path.resolve(),
            args.llama_server,
            args.host,
            args.port,
        )
    except ValueError as exc:
        parser.error(str(exc))

    os.execvp(command[0], command)


if __name__ == "__main__":
    main()
