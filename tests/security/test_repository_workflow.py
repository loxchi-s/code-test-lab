from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def test_readme_is_a_reference_index() -> None:
    readme = (ROOT / "README.md").read_text(encoding="utf-8")

    assert "[Project usage guide](docs/usage.md)" in readme
    assert "[Sandbox execution policy](config/test-policy.yml)" in readme
    assert "[External Python repository workflow](.github/workflows/python-repository-sandbox.yml)" in readme
    assert "## Execution model" not in readme
    assert "## Test another public Python repository" not in readme


def test_usage_guide_documents_manual_dispatch_and_dependency_contract() -> None:
    usage = (ROOT / "docs/usage.md").read_text(encoding="utf-8")
    assert "default branch" in usage
    assert "branch selector" in usage
    assert "Only public target repositories are accepted" in usage
    assert "15-minute dependency-preparation timeout" in usage
    assert "network-enabled preparation container" in usage
    assert "trusted metadata-only container" in usage
    assert "trusted test runner" in usage
    assert "--requirement /tmp/target-requirements.txt" in usage
    assert "--no-deps --editable ." in usage
    assert "resolver-compatible seed version" in usage
    assert "--network none" in usage
