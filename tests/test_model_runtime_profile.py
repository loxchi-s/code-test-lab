import json
import runpy
import sys
from pathlib import Path

import pytest

MODEL_DIR = Path(__file__).resolve().parents[1] / "models" / "qwen2.5-coder-1.5b"
RUNTIME_MODULE = runpy.run_path(str(MODEL_DIR / "run_server.py"))
load_profile = RUNTIME_MODULE["load_profile"]
build_server_command = RUNTIME_MODULE["build_server_command"]
validate_prompt_budget = RUNTIME_MODULE["validate_prompt_budget"]
validate_output_budget = RUNTIME_MODULE["validate_output_budget"]
main = RUNTIME_MODULE["main"]


def test_runtime_profile_uses_q8_0_for_both_kv_caches() -> None:
    profile = load_profile()

    assert profile["runtime"]["cache_type_k"] == "q8_0"
    assert profile["runtime"]["cache_type_v"] == "q8_0"
    assert profile["model"]["quantization"] == "Q4_K_M"


def test_launcher_maps_profile_to_llama_cpp_arguments() -> None:
    command = build_server_command(
        load_profile(),
        Path("/models/Qwen2.5-Coder-1.5B-Instruct-Q4_K_M.gguf"),
        "/usr/bin/llama-server",
    )

    assert command[0] == "/usr/bin/llama-server"
    expected = {
        "--cache-type-k": "q8_0",
        "--cache-type-v": "q8_0",
        "--ctx-size": "4096",
        "--predict": "768",
        "--temp": "0.1",
        "--top-p": "0.3",
        "--top-k": "15",
        "--repeat-penalty": "1.1",
        "--repeat-last-n": "64",
    }
    for flag, value in expected.items():
        assert command[command.index(flag) + 1] == value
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
        ("max_attempts", True),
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


def test_prompt_budget_accepts_exact_boundary() -> None:
    validate_prompt_budget(3328, load_profile())


def test_prompt_budget_rejects_one_token_over_boundary() -> None:
    with pytest.raises(ValueError, match="profile limit is 3328"):
        validate_prompt_budget(3329, load_profile())


def test_launcher_rejects_invalid_port() -> None:
    with pytest.raises(ValueError, match="TCP port"):
        build_server_command(load_profile(), Path("model.gguf"), port=70000)


def test_readme_documents_profile_driven_launcher() -> None:
    readme = (MODEL_DIR / "README.md").read_text(encoding="utf-8")

    assert "python run_server.py" in readme
    assert "not configured by this Modelfile" in readme


def test_output_budget_accepts_profile_boundary() -> None:
    validate_output_budget(768, load_profile())


def test_output_budget_rejects_one_token_over_boundary() -> None:
    with pytest.raises(ValueError, match="between 1 and 768"):
        validate_output_budget(769, load_profile())


@pytest.mark.parametrize("field", ["temperature", "top_p", "repeat_penalty"])
def test_profile_rejects_boolean_sampling_values(tmp_path: Path, field: str) -> None:
    profile = json.loads((MODEL_DIR / "runtime-profile.json").read_text(encoding="utf-8"))
    profile["runtime"][field] = True
    path = tmp_path / "profile.json"
    path.write_text(json.dumps(profile), encoding="utf-8")

    with pytest.raises(TypeError, match="must be numeric"):
        load_profile(path)


def test_cli_reports_malformed_nested_profile_without_traceback(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    profile_path = tmp_path / "profile.json"
    profile_path.write_text(
        json.dumps({"schema_version": 1, "model": [], "runtime": {}}),
        encoding="utf-8",
    )
    monkeypatch.setattr(sys, "argv", ["run_server.py", "--profile", str(profile_path)])

    with pytest.raises(SystemExit) as error:
        main()

    assert error.value.code == 2
    stderr = capsys.readouterr().err
    assert "Profile must contain model and runtime objects" in stderr
    assert "Traceback" not in stderr
