#!/usr/bin/env python3
"""Render unverified Ollama architecture candidates as Markdown and SARIF."""

from __future__ import annotations

import argparse
import html
import json
from pathlib import Path
from typing import Any
from urllib.parse import quote

SEVERITY_LEVELS = {
    "critical": "error", "high": "error", "medium": "warning",
    "low": "note", "info": "note",
}
CATEGORIES = {"modularity", "boundaries", "coupling", "cohesion", "testability"}
ASSESSMENT_STATUSES = {"candidate_reported", "no_candidate"}
FINDING_FIELDS = {
    "severity", "category", "title", "file", "line",
    "evidence", "rationale", "recommendation",
}


def _validate_report(report: dict[str, Any]) -> list[dict[str, Any]]:
    if type(report.get("schema_version")) is not int or report["schema_version"] != 2:
        raise ValueError("Unsupported review report schema version")
    if report.get("review_type") != "experimental_non_blocking":
        raise ValueError("Unexpected review type")
    if not isinstance(report.get("model"), str) or not report["model"]:
        raise ValueError("Report model is missing")
    findings = report.get("findings")
    rejected = report.get("rejected_findings")
    if not isinstance(findings, list):
        raise ValueError("Report findings must be a list")
    assessments = report.get("assessments")
    if not isinstance(assessments, list) or len(assessments) != len(CATEGORIES):
        raise ValueError("Report must include all five architecture category assessments")
    assessed_categories: set[str] = set()
    for assessment in assessments:
        if (
            not isinstance(assessment, dict)
            or set(assessment) != {"category", "status", "summary"}
            or not isinstance(assessment.get("category"), str)
            or assessment["category"] not in CATEGORIES
            or not isinstance(assessment.get("status"), str)
            or assessment["status"] not in ASSESSMENT_STATUSES
            or not isinstance(assessment.get("summary"), str)
            or not assessment["summary"].strip()
            or len(assessment["summary"]) > 300
        ):
            raise ValueError("Report contains an invalid category assessment")
        if assessment["category"] in assessed_categories:
            raise ValueError("Report contains a duplicate architecture category assessment")
        assessed_categories.add(assessment["category"])
    if assessed_categories != CATEGORIES:
        raise ValueError("Report does not cover all five architecture categories")
    if isinstance(rejected, bool) or not isinstance(rejected, int) or rejected < 0:
        raise ValueError("Rejected finding count must be a non-negative integer")
    for finding in findings:
        if not isinstance(finding, dict) or set(finding) != FINDING_FIELDS:
            raise ValueError("Finding does not match the validated finding schema")
        if (
            not isinstance(finding["severity"], str)
            or finding["severity"] not in SEVERITY_LEVELS
        ):
            raise ValueError("Finding has an unsupported severity")
        if (
            not isinstance(finding["category"], str)
            or finding["category"] not in CATEGORIES
        ):
            raise ValueError("Finding has an unsupported category")
        if not isinstance(finding["file"], str) or not finding["file"]:
            raise ValueError("Finding file path is invalid")
        if (
            isinstance(finding["line"], bool)
            or not isinstance(finding["line"], int)
            or finding["line"] < 1
        ):
            raise ValueError("Finding line number is invalid")
        for field in ("title", "evidence", "rationale", "recommendation"):
            if not isinstance(finding[field], str) or not finding[field].strip():
                raise ValueError(f"Finding {field} must be non-empty text")
    reasons = report.get("rejection_reasons", {})
    if not isinstance(reasons, dict) or any(
        not isinstance(key, str)
        or isinstance(count, bool)
        or not isinstance(count, int)
        or count < 0
        for key, count in reasons.items()
    ):
        raise ValueError("Rejection reason counts are invalid")
    if reasons and sum(reasons.values()) != rejected:
        raise ValueError("Rejection reason counts do not match rejected findings")
    accepted_categories = {finding["category"] for finding in findings}
    for assessment in assessments:
        if (assessment["status"] == "candidate_reported") != (
            assessment["category"] in accepted_categories
        ):
            raise ValueError(
                "Category assessment status does not match source-anchored candidates"
            )
    return findings


def _escape(value: str) -> str:
    return (
        html.escape(value, quote=False)
        .replace("\r", " ")
        .replace("\n", " ")
        .replace("|", "&#124;")
    )


def _code_span(value: str) -> str:
    escaped = html.escape(value, quote=False).replace("`", "&#96;")
    escaped = escaped.replace("\r", " ").replace("\n", " ")
    return "`" + escaped + "`"


def _fenced(value: str) -> str:
    fence = "```"
    while fence in value:
        fence += "`"
    return fence + "text\n" + _escape(value) + "\n" + fence


def render_markdown(report: dict[str, Any]) -> str:
    findings = _validate_report(report)
    rejected = report["rejected_findings"]
    lines = [
        "# Ollama Architecture Review", "",
        "**Status:** HUMAN REVIEW REQUIRED",
        f"**Model:** {_code_span(report['model'])}",
        f"**Source-line-anchored model candidates:** {len(findings)}",
        f"**Rejected model candidates:** {rejected}", "",
        "## Model-declared category coverage", "",
        "| Dimension | Model status | Model summary |",
        "|---|---|---|",
        *[
            "| "
            + _escape(item["category"])
            + " | "
            + _escape(item["status"])
            + " | "
            + _escape(item["summary"])
            + " |"
            for item in sorted(report["assessments"], key=lambda item: item["category"])
        ],
        "",
        "> Coverage is self-reported by the model and is not independently verified. "
        "A no_candidate status is not proof that the dimension is defect-free.", "",
        "> The validator checks only that each location is an exact added source line. "
        "It does not verify the model's rationale, recommendation, category, or severity. "
        "Every candidate must be independently reviewed by a human; "
        "model severity is untrusted.", "",
    ]
    if rejected:
        lines.extend([
            "> Some model candidates failed source-location validation and were excluded. "
            "The remaining candidates are still unverified and require human review.", "",
        ])
        reasons = report.get("rejection_reasons", {})
        if reasons:
            lines.extend(["**Rejection reasons**", ""])
            lines.extend(
                f"- {_escape(reason)}: {count}"
                for reason, count in sorted(reasons.items())
            )
            lines.append("")
    if not findings:
        lines.extend([
            "No model candidates passed source-location validation. This is not evidence that the "
            "reviewed code is safe or defect-free.", "",
        ])
    else:
        lines.extend(["## Findings", ""])
        for index, finding in enumerate(findings, start=1):
            lines.extend([
                f"### {index}. [MODEL SEVERITY: {finding['severity'].upper()} — UNVERIFIED] "
                f"{_escape(finding['title'])}", "",
                f"- Category: {_escape(finding['category'])}",
                f"- Location: {_code_span(finding['file'])}:{finding['line']}", "",
                "**Added source line (location only; not proof of a defect)**", "",
                _fenced(finding["evidence"]), "",
                f"**Rationale:** {_escape(finding['rationale'])}", "",
                f"**Recommendation:** {_escape(finding['recommendation'])}", "",
            ])
    lines.extend([
        "---", "",
        "Experimental, non-blocking model candidates; not confirmed defects or merge approval. "
        "Human review and deterministic checks remain authoritative.", "",
    ])
    return "\n".join(lines)


def render_sarif(report: dict[str, Any]) -> dict[str, Any]:
    findings = _validate_report(report)
    categories = sorted({item["category"] for item in findings})
    rules = [{
        "id": f"architecture/{category}",
        "name": f"Architecture {category.title()}",
        "shortDescription": {"text": f"Architecture review: {category}"},
        "helpUri": (
            "https://github.com/loxchi-s/code-test-lab/blob/main/"
            "docs/ollama-local-architecture-review.md"
        ),
    } for category in categories]
    results = [{
        "ruleId": f"architecture/{item['category']}",
        "level": "note",
        "message": {"text": (
            f"{item['title']}\n\n{item['rationale']}\n\n"
            f"Recommendation: {item['recommendation']}"
        )},
        "locations": [{
            "physicalLocation": {
                "artifactLocation": {"uri": quote(item["file"], safe="/-._~")},
                "region": {"startLine": item["line"]},
            }
        }],
        "properties": {
            "modelSeverity": item["severity"],
            "candidateStatus": "unverified",
            "evidence": item["evidence"],
            "reviewType": "experimental_non_blocking",
        },
    } for item in findings]
    return {
        "$schema": "https://json.schemastore.org/sarif-2.1.0.json",
        "version": "2.1.0",
        "runs": [{
            "tool": {"driver": {
                "name": "Ollama Local Architecture Review",
                "rules": rules,
            }},
            "results": results,
            "properties": {
                "reviewType": "experimental_non_blocking",
                "model": report["model"],
                "rejectedFindings": report["rejected_findings"],
                "rejectionReasons": report.get("rejection_reasons", {}),
                "categoryAssessments": report["assessments"],
                "coverageStatus": "model_declared_unverified",
                "reviewStatus": "human_review_required",
            },
        }],
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--report", required=True, type=Path)
    parser.add_argument("--markdown", required=True, type=Path)
    parser.add_argument("--sarif", required=True, type=Path)
    args = parser.parse_args()
    report = json.loads(args.report.read_text(encoding="utf-8"))
    if not isinstance(report, dict):
        raise ValueError("Review report root must be an object")
    markdown = render_markdown(report)
    sarif = render_sarif(report)
    args.markdown.parent.mkdir(parents=True, exist_ok=True)
    args.sarif.parent.mkdir(parents=True, exist_ok=True)
    args.markdown.write_text(markdown, encoding="utf-8")
    args.sarif.write_text(json.dumps(sarif, indent=2) + "\n", encoding="utf-8")
    print(
        f"Rendered {len(report['findings'])} unverified model candidate(s) to Markdown and SARIF; "
        f"{report['rejected_findings']} candidate(s) rejected"
    )
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        raise SystemExit(f"Review report rendering failed: {exc}") from exc
