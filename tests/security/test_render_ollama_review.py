from __future__ import annotations

import importlib.util
import json
from pathlib import Path

import pytest

SCRIPT = Path(__file__).parents[2] / "scripts" / "render_ollama_review.py"
SPEC = importlib.util.spec_from_file_location("render_ollama_review", SCRIPT)
assert SPEC is not None and SPEC.loader is not None
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


def _report(**overrides: object) -> dict[str, object]:
    report: dict[str, object] = {
        "schema_version": 1,
        "model": "qwen2.5-coder:1.5b",
        "review_type": "experimental_non_blocking",
        "findings": [{
            "severity": "high",
            "category": "boundaries",
            "title": "Domain imports database adapter",
            "file": "src/domain layer.py",
            "line": 12,
            "evidence": "from database import Session",
            "rationale": "Domain code is coupled to persistence.",
            "recommendation": "Introduce a port and inject an adapter.",
        }],
        "rejected_findings": 0,
        "rejection_reasons": {},
    }
    report.update(overrides)
    if "assessments" not in overrides:
        findings = report["findings"]
        finding_categories = {
            item["category"] for item in findings if isinstance(item, dict)
        }
        categories = sorted(MODULE.CATEGORIES)
        report["assessments"] = [
            {
                "category": category,
                "status": (
                    "candidate_reported"
                    if category in finding_categories
                    else "no_candidate"
                ),
                "summary": "Inspected the changed code for this architecture dimension.",
            }
            for category in categories
        ]
    return report


def test_sarif_uses_note_level_for_unverified_model_candidates() -> None:
    sarif = MODULE.render_sarif(_report())
    assert sarif["version"] == "2.1.0"
    run = sarif["runs"][0]
    assert run["tool"]["driver"]["name"] == "Ollama Local Architecture Review"
    assert run["results"][0]["ruleId"] == "architecture/boundaries"
    assert run["results"][0]["level"] == "note"
    assert run["results"][0]["properties"]["modelSeverity"] == "high"
    assert run["results"][0]["properties"]["candidateStatus"] == "unverified"
    assert run["properties"]["reviewStatus"] == "human_review_required"
    location = run["results"][0]["locations"][0]["physicalLocation"]
    assert location["artifactLocation"]["uri"] == "src/domain%20layer.py"
    assert location["region"]["startLine"] == 12


def test_markdown_marks_rejected_candidates_as_inconclusive() -> None:
    markdown = MODULE.render_markdown(_report(
        findings=[],
        rejected_findings=5,
        rejection_reasons={"unknown_file": 3, "evidence_mismatch": 2},
    ))
    assert "**Status:** HUMAN REVIEW REQUIRED" in markdown
    assert "**Source-line-anchored model candidates:** 0" in markdown
    assert "does not verify the model's rationale" in markdown
    assert "**Rejected model candidates:** 5" in markdown
    assert "Model-declared category coverage" in markdown
    assert "Coverage is self-reported by the model" in markdown
    assert "- evidence_mismatch: 2" in markdown
    assert "- unknown_file: 3" in markdown
    assert "not evidence that the reviewed code is safe" in markdown
    assert "failed source-location validation" in markdown


def test_markdown_never_labels_model_severity_as_confirmed() -> None:
    markdown = MODULE.render_markdown(_report())
    assert "MODEL SEVERITY: HIGH — UNVERIFIED" in markdown
    assert "not proof of a defect" in markdown
    assert "not confirmed defects" in markdown


def test_markdown_escapes_untrusted_model_markup() -> None:
    report = _report(findings=[{
        "severity": "low",
        "category": "cohesion",
        "title": "<script>alert(1)</script>",
        "file": "src/a.py",
        "line": 1,
        "evidence": "print(`untrusted`)",
        "rationale": "<img src=x onerror=alert(1)>",
        "recommendation": "Keep responsibilities focused.",
    }])
    markdown = MODULE.render_markdown(report)
    assert "&lt;script&gt;" in markdown
    assert "&lt;img" in markdown
    assert "<script>" not in markdown


def test_renderer_rejects_invalid_finding_line() -> None:
    finding = _report()["findings"][0]
    assert isinstance(finding, dict)
    finding["line"] = True
    with pytest.raises(ValueError, match="line number"):
        MODULE.render_sarif(_report(findings=[finding]))


def test_renderer_rejects_unsupported_report_schema() -> None:
    with pytest.raises(ValueError, match="schema version"):
        MODULE.render_markdown(_report(schema_version=2))


def test_renderer_cli_writes_both_formats(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    report = tmp_path / "review.json"
    markdown = tmp_path / "review.md"
    sarif = tmp_path / "review.sarif"
    report.write_text(json.dumps(_report()), encoding="utf-8")
    monkeypatch.setattr("sys.argv", [
        "render_ollama_review",
        "--report", str(report),
        "--markdown", str(markdown),
        "--sarif", str(sarif),
    ])
    assert MODULE.main() == 0
    assert "Ollama Architecture Review" in markdown.read_text(encoding="utf-8")
    assert json.loads(sarif.read_text(encoding="utf-8"))["version"] == "2.1.0"


def test_renderer_rejects_mismatched_rejection_diagnostics() -> None:
    with pytest.raises(ValueError, match="do not match"):
        MODULE.render_markdown(_report(
            findings=[],
            rejected_findings=2,
            rejection_reasons={"unknown_file": 1},
        ))


def test_renderer_rejects_missing_architecture_dimension() -> None:
    report = _report()
    report["assessments"] = report["assessments"][:-1]
    with pytest.raises(ValueError, match="all five"):
        MODULE.render_markdown(report)


def test_renderer_rejects_duplicate_architecture_dimension() -> None:
    report = _report()
    assessments = report["assessments"]
    assert isinstance(assessments, list)
    assessments[-1] = dict(assessments[0])
    with pytest.raises(ValueError, match="duplicate"):
        MODULE.render_sarif(report)


def test_renderer_exposes_model_declared_coverage_in_sarif() -> None:
    run = MODULE.render_sarif(_report())["runs"][0]
    assert run["properties"]["coverageStatus"] == "model_declared_unverified"
    assert len(run["properties"]["categoryAssessments"]) == 5
