import json
from pathlib import Path

MODEL_DIR = Path(__file__).resolve().parents[1] / "models" / "qwen2.5-coder-1.5b"


def test_runtime_profile_uses_q8_0_for_both_kv_caches() -> None:
    profile = json.loads((MODEL_DIR / "runtime-profile.json").read_text(encoding="utf-8"))

    runtime = profile["runtime"]
    assert runtime["cache_type_k"] == "q8_0"
    assert runtime["cache_type_v"] == "q8_0"


def test_kv_cache_quantization_does_not_change_gguf_weight_quantization() -> None:
    profile = json.loads((MODEL_DIR / "runtime-profile.json").read_text(encoding="utf-8"))

    assert profile["model"]["quantization"] == "Q4_K_M"


def test_llama_cpp_readme_applies_runtime_kv_cache_settings() -> None:
    readme = (MODEL_DIR / "README.md").read_text(encoding="utf-8")

    assert "--cache-type-k q8_0" in readme
    assert "--cache-type-v q8_0" in readme
    assert "not configured by this Modelfile" in readme
