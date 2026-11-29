from __future__ import annotations

import importlib.util
from pathlib import Path

SCRIPT = Path(__file__).parents[1] / "scripts" / "architecture_analyzer.py"
SPEC = importlib.util.spec_from_file_location("architecture_analyzer", SCRIPT)
assert SPEC is not None and SPEC.loader is not None
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


def test_detects_import_cycle(tmp_path: Path) -> None:
    (tmp_path / "a.py").write_text("import b\n", encoding="utf-8")
    (tmp_path / "b.py").write_text("import a\n", encoding="utf-8")
    findings = MODULE.analyze(tmp_path)
    assert any(item["rule"] == "circular-import" for item in findings)


def test_detects_forbidden_boundary_import(tmp_path: Path) -> None:
    (tmp_path / "execution_policy.py").write_text("import docker\n", encoding="utf-8")
    findings = MODULE.analyze(tmp_path)
    assert any(item["rule"] == "boundary-forbidden-import" for item in findings)


def test_large_module_and_io_testability_are_advisory(tmp_path: Path) -> None:
    (tmp_path / "module.py").write_text("import requests\n" + ("# line\n" * 501), encoding="utf-8")
    findings = MODULE.analyze(tmp_path)
    rules = {item["rule"] for item in findings}
    assert "large-module-heuristic" in rules
    assert "testability-dependency-heuristic" in rules


def test_clean_module_has_no_findings(tmp_path: Path) -> None:
    (tmp_path / "pure.py").write_text("def add(a, b):\n    return a + b\n", encoding="utf-8")
    assert MODULE.analyze(tmp_path) == []
