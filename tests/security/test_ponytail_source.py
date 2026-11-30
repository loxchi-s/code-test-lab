from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW_PATH = ROOT / ".github/workflows/ci.yml"

CHECKOUT_ACTION = "actions/checkout@9c091bb21b7c1c1d1991bb908d89e4e9dddfe3e0"
BASELINE_COMMIT = "56fd3d70d31038381687557fda8c957c19f66258"
SIMPLIFIED_COMMIT = "86b12fd078f6ddb94de2515ab8dbbf7a55b653f9"
BASELINE_SERVICE_BLOB = "891ef1ff11982e5802d136ceefec2eaa0ca15cb6"
SIMPLIFIED_SERVICE_BLOB = "e700558db3aba8589bda02f4d87d30d374a8648a"
CONTRACT_SUITE_BLOB = "4b0c8e6355dc6f8463fa012eb453dea563dd8f8b"


def _workflow_steps() -> list[dict]:
    workflow = yaml.load(WORKFLOW_PATH.read_text(encoding="utf-8"), Loader=yaml.BaseLoader)
    return workflow["jobs"]["quality"]["steps"]


def test_ci_checks_out_exact_dorker_commits_and_verifies_blobs() -> None:
    steps = _workflow_steps()
    baseline = next(
        step for step in steps if step.get("name") == "Checkout Dorker baseline source"
    )
    simplified = next(
        step for step in steps if step.get("name") == "Checkout Dorker simplified source"
    )
    for step in (baseline, simplified):
        assert step["uses"] == CHECKOUT_ACTION
        assert step["with"]["repository"] == "loxchi-s/dorker-skills"
        assert step["with"]["sparse-checkout"] == "agent-lab"
        assert step["with"]["persist-credentials"] == "false"

    assert baseline["with"]["ref"] == BASELINE_COMMIT
    assert baseline["with"]["path"] == ".external/dorker-source/baseline"
    assert simplified["with"]["ref"] == SIMPLIFIED_COMMIT
    assert simplified["with"]["path"] == ".external/dorker-source/simplified"

    verify = next(step for step in steps if step.get("id") == "dorker-source-validation")
    script = verify["run"]
    for expected in (
        BASELINE_COMMIT,
        SIMPLIFIED_COMMIT,
        BASELINE_SERVICE_BLOB,
        SIMPLIFIED_SERVICE_BLOB,
        CONTRACT_SUITE_BLOB,
    ):
        assert expected in script
    assert "git -C" in script
    assert "rev-parse HEAD:" in script
    assert "git status --porcelain" in script


def test_contract_runner_uses_checked_out_source_and_read_only_mount() -> None:
    steps = _workflow_steps()
    quality = next(
        step for step in steps
        if step.get("name") == "Run quality checks without network or credentials"
    )
    run = quality["run"]
    assert "--network none" in run
    assert "--read-only" in run
    assert "dst=/workspace/dorker-source,readonly" in run
    assert "--source-root /workspace/dorker-source" in run
    assert "tests/fixtures/ponytail" not in run

    runner = (ROOT / "tests/ponytail/run_comparison.py").read_text(encoding="utf-8")
    assert "tests/fixtures/ponytail" not in runner
    assert 'source_root / "baseline" / "agent-lab"' in runner
    assert '"test_remote_audit_service.py"' in runner
