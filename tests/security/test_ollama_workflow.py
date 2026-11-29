from pathlib import Path


WORKFLOW = (
    Path(__file__).parents[2]
    / ".github"
    / "workflows"
    / "ollama-local-review.yml"
)


def test_ollama_runtime_archive_is_version_pinned_and_checksum_verified() -> None:
    content = WORKFLOW.read_text(encoding="utf-8")
    assert "releases/download/v0.40.19/ollama-linux-amd64.tar.zst" in content
    assert (
        "8eb99f9dd91c82f4c51a2c891415bfbdf07bd43f627d82514c47dfd613d2070f"
        in content
    )
    assert "sha256sum --check" in content
    assert "sudo tar --zstd -xf" in content
    assert 'ollama --version | grep -F "0.40.19"' in content
