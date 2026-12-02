import json
import runpy
from pathlib import Path

import pytest

MODEL_DIR = Path(__file__).resolve().parents[1] / "models" / "qwen2.5-coder-1.5b"
RUNTIME_MODULE = runpy.run_path(str(MODEL_DIR / "run_server.py"))
load_profile = RUNTIME_MODULE["load_profile"]
build_server_command = RUNTIME_MODULE["build_server_command"]
validate_prompt_budget = RUNTIME_MODULE["validate_prompt_budget"]
completion_parameters = RUNTIME_MODULE["completion_parameters"]


def test_runtime_profile_uses_q8_0_for_both_kv_caches() -> None:
    profile = json.loads((MODEL_DIR / "runtime-profile.json").read_text(encoding="utf-8"))

    runtime = profile["runtime"]
    assert runtime["cache_type_k"] == "q8_0"
    assert runtime["cache_type_v"] == "q8_0"


def test_kv_cache_quantization_does_not_change_gguf_weight_quantization() -> None:
    profile = load_profile()

    assert profile["model"]["quantization"] == "Q4_K_M"


def test_launcher_maps_profile_to_llama_cpp_arguments() -> None:
    profile = load_profile()
    command = build_server_command(
        profile,
        Path("/models/Qwen2.5-Coder-1.5B-Instruct-Q4_K_M.gguf"),
        "/usr/bin/llama-server",
        "127.0.0.1",
        8080,
    )

    assert command[0] == "/usr/bin/llama-server"
    assert "--cache-type-k" in command
    assert command[command.index("--cache-type-k") + 1] == "q8_0"
    assert "--cache-type-v" in command
    assert command[command.index("--cache-type-v") + 1] == "q8_0"
    assert command[command.index("--ctx-size") + 1] == "4096"
    assert command[command.index("--predict") + 1] == "768"
    assert command[command.index("--temp") + 1] == "0.1"
    assert command[command.index("--top-p") + 1] == "0.3"
    assert command[command.index("--top-k") + 1] == "15"
    assert command[command.index("--repeat-penalty") + 1] == "1.1"
    assert command[command.index("--repeat-last-n") + 1] == "64"
    assert "--no-context-shift" in command


@pytest.mark.parametrize("field", ["cache_type_k", "cache_type_v"])
def test_profile_rejects_non_q8_0_kv_cache(tmp_path: Path, field: str) -> None:
    profile = json.loads((MODEL_DIR / "runtime-profile.json").read_text(encoding="utf-8"))
    profile["runtime"][field] = "f16"
    path = tmp_path / "profile.json"
    path.write_text(json.dumps(profile), encoding="utf-8")

    with pytest.raises(ValueError, match=field):
        load_profile(path)


@pytest.mark.parametrize(
    ("field", "value"),
    [
        ("context_shift", True),
        ("retry", True),
        ("truncate_prompt", True),
        ("drop_context", True),
        ("context_tokens", True),
        ("max_output_tokens", 4096),
    ],
)
def test_profile_rejects_unsafe_runtime_settings(
    tmp_path: Path, field: str, value: object
) -> None:
    profile = json.loads((MODEL_DIR / "runtime-profile.json").read_text(encoding="utf-8"))
    profile["runtime"][field] = value
    path = tmp_path / "profile.json"
    path.write_text(json.dumps(profile), encoding="utf-8")

    with pytest.raises(ValueError):
        load_profile(path)


def test_launcher_rejects_invalid_port() -> None:
    with pytest.raises(ValueError, match="TCP port"):
        build_server_command(load_profile(), Path("model.gguf"), port=70000)


def test_llama_cpp_readme_documents_profile_driven_launcher() -> None:
    readme = (MODEL_DIR / "README.md").read_text(encoding="utf-8")

    assert "python run_server.py" in readme
    assert "--cache-type-k q8_0" in readme
    assert "--cache-type-v q8_0" in readme
    assert "not configured by this Modelfile" in readme



def test_prompt_budget_accepts_exact_boundary() -> None:
    profile = load_profile()

    validate_prompt_budget(3328, profile)


def test_prompt_budget_rejects_one_token_over_boundary() -> None:
    profile = load_profile()

    with pytest.raises(ValueError, match="profile limit is 3328"):
        validate_prompt_budget(3329, profile)


def test_completion_parameters_come_from_runtime_profile() -> None:
    parameters = completion_parameters(load_profile(), max_tokens=64)

    assert parameters == {
        "max_tokens": 64,
        "temperature": 0.1,
        "top_p": 0.3,
        "top_k": 15,
        "repeat_penalty": 1.1,
        "repeat_last_n": 64,
        "stop": ["<|im_end|>"],
    }


def test_completion_parameters_cannot_exceed_profile_output_cap() -> None:
    with pytest.raises(ValueError, match="profile output cap"):
        completion_parameters(load_profile(), max_tokens=769)
