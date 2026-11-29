#!/usr/bin/env python3
"""Deterministic, conservative Python architecture checks for code-test-lab.

Checks import cycles, declared domain boundary violations, and oversized modules.
Testability checks are advisory heuristics; this tool never claims semantic proof.
"""
from __future__ import annotations

import argparse
import ast
from collections import defaultdict
from pathlib import Path

FORBIDDEN = {
    "execution_policy": {"policy", "cli", "docker", "isolation", "target_preparation"},
    "policy": {"cli", "docker", "isolation", "target_preparation"},
    "docker": {"cli", "policy", "isolation", "target_preparation"},
    "cli": {"isolation", "target_preparation"},
    "target_preparation": {"cli", "docker", "isolation", "policy"},
}
MAX_MODULE_LINES = 500


def module_name(path: Path, root: Path) -> str:
    relative = path.relative_to(root).with_suffix("")
    parts = list(relative.parts)
    if parts[-1] == "__init__":
        parts.pop()
    return ".".join(parts)


def analyze(root: Path) -> list[dict[str, object]]:
    root = root.resolve()
    files = sorted(root.rglob("*.py"))
    modules = {module_name(p, root): p for p in files}
    graph: dict[str, set[str]] = defaultdict(set)
    findings: list[dict[str, object]] = []

    for name, path in modules.items():
        try:
            tree = ast.parse(path.read_text(encoding="utf-8"), filename=str(path))
        except (SyntaxError, UnicodeError) as exc:
            findings.append({"rule": "parse-error", "file": str(path.relative_to(root)), "line": getattr(exc, "lineno", 1), "detail": str(exc)})
            continue
        for node in ast.walk(tree):
            imported: list[str] = []
            if isinstance(node, ast.Import):
                imported.extend(alias.name for alias in node.names)
            elif isinstance(node, ast.ImportFrom):
                if node.level:
                    base_parts = name.split(".")[:-node.level]
                    if node.module:
                        base_parts.extend(node.module.split("."))
                    base = ".".join(base_parts)
                else:
                    base = node.module or ""
                imported.append(base)
                imported.extend(f"{base}.{alias.name}" for alias in node.names if base)
            for target in imported:
                if target in modules:
                    graph[name].add(target)
                # Boundaries are checked on package module names, independent of resolution.
                source_leaf = name.rsplit(".", 1)[-1]
                target_leaf = target.rsplit(".", 1)[-1]
                if target_leaf in FORBIDDEN.get(source_leaf, set()):
                    findings.append({"rule": "boundary-forbidden-import", "file": str(path.relative_to(root)), "line": node.lineno, "detail": f"{source_leaf} imports forbidden module {target_leaf}"})

        lines = path.read_text(encoding="utf-8").splitlines()
        if len(lines) > MAX_MODULE_LINES:
            findings.append({"rule": "large-module-heuristic", "file": str(path.relative_to(root)), "line": 1, "detail": f"{len(lines)} lines exceeds advisory threshold {MAX_MODULE_LINES}; inspect cohesion and responsibilities"})

    # DFS detects cycles in the resolved in-root import graph.
    state: dict[str, int] = {}
    stack: list[str] = []
    cycles: set[tuple[str, ...]] = set()

    def visit(node: str) -> None:
        state[node] = 1
        stack.append(node)
        for nxt in sorted(graph.get(node, set())):
            if state.get(nxt, 0) == 0:
                visit(nxt)
            elif state.get(nxt) == 1:
                cycle = stack[stack.index(nxt):] + [nxt]
                cycles.add(tuple(cycle))
        stack.pop()
        state[node] = 2

    for node in sorted(graph):
        if state.get(node, 0) == 0:
            visit(node)
    for cycle in sorted(cycles):
        findings.append({"rule": "circular-import", "file": cycle[0], "line": 1, "detail": " -> ".join(cycle)})

    # Heuristic only: signal dependency-heavy production modules and suggest isolated unit tests.
    for name, path in modules.items():
        if name.startswith("tests"):
            continue
        text = path.read_text(encoding="utf-8")
        if any(token in text for token in ("requests.", "httpx.", "socket.", "sqlite3.", "psycopg")):
            findings.append({"rule": "testability-dependency-heuristic", "file": str(path.relative_to(root)), "line": 1, "detail": "External I/O dependency detected by heuristic; ensure domain logic is isolated and unit-tested without network/database"})

    return findings


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    args = parser.parse_args()
    findings = analyze(args.root)
    for item in findings:
        print(f"{item['rule']}:{item['file']}:{item['line']}: {item['detail']}")
    print(f"Architecture checks: {len(findings)} advisory/structural finding(s)")
    return 1 if any(item["rule"] in {"parse-error", "boundary-forbidden-import", "circular-import"} for item in findings) else 0


if __name__ == "__main__":
    raise SystemExit(main())
