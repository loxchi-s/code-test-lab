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
IO_MODULES = {"requests", "httpx", "socket", "sqlite3", "psycopg"}
MAX_MODULE_LINES = 500


def module_name(path: Path, root: Path) -> str:
    relative = path.relative_to(root).with_suffix("")
    parts = list(relative.parts)
    if parts[-1] == "__init__":
        parts.pop()
    return ".".join(parts)


def imported_modules(tree: ast.AST, name: str) -> set[str]:
    imported: set[str] = set()
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            imported.update(alias.name for alias in node.names)
        elif isinstance(node, ast.ImportFrom):
            if node.level:
                parts = name.split(".")[:-node.level]
                if node.module:
                    parts.extend(node.module.split("."))
                base = ".".join(parts)
            else:
                base = node.module or ""
            if base:
                imported.add(base)
                imported.update(
                    f"{base}.{alias.name}" for alias in node.names
                )
    return imported


def analyze(root: Path) -> list[dict[str, object]]:
    root = root.resolve()
    files = sorted(root.rglob("*.py"))
    modules = {module_name(path, root): path for path in files}
    graph: dict[str, set[str]] = defaultdict(set)
    findings: list[dict[str, object]] = []

    for name, path in modules.items():
        try:
            source = path.read_text(encoding="utf-8")
            tree = ast.parse(source, filename=str(path))
        except (SyntaxError, UnicodeError) as exc:
            findings.append(
                {
                    "rule": "parse-error",
                    "file": str(path.relative_to(root)),
                    "line": getattr(exc, "lineno", 1),
                    "detail": str(exc),
                }
            )
            continue

        for target in imported_modules(tree, name):
            if target in modules:
                graph[name].add(target)
            source_leaf = name.rsplit(".", 1)[-1]
            target_leaf = target.rsplit(".", 1)[-1]
            if target_leaf in FORBIDDEN.get(source_leaf, set()):
                findings.append(
                    {
                        "rule": "boundary-forbidden-import",
                        "file": str(path.relative_to(root)),
                        "line": 1,
                        "detail": (
                            f"{source_leaf} imports forbidden module "
                            f"{target_leaf}"
                        ),
                    }
                )

        lines = source.splitlines()
        if len(lines) > MAX_MODULE_LINES:
            findings.append(
                {
                    "rule": "large-module-heuristic",
                    "file": str(path.relative_to(root)),
                    "line": 1,
                    "detail": (
                        f"{len(lines)} lines exceeds advisory threshold "
                        f"{MAX_MODULE_LINES}; inspect cohesion and responsibilities"
                    ),
                }
            )

        imported_roots = {
            target.split(".", 1)[0] for target in imported_modules(tree, name)
        }
        if name.split(".", 1)[0] != "tests" and imported_roots & IO_MODULES:
            findings.append(
                {
                    "rule": "testability-dependency-heuristic",
                    "file": str(path.relative_to(root)),
                    "line": 1,
                    "detail": (
                        "External I/O dependency detected by import heuristic; "
                        "ensure domain logic is isolated and unit-tested "
                        "without network/database"
                    ),
                }
            )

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
                cycle = [*stack[stack.index(nxt):], nxt]
                cycles.add(tuple(cycle))
        stack.pop()
        state[node] = 2

    for node in sorted(modules):
        if state.get(node, 0) == 0:
            visit(node)

    for cycle in sorted(cycles):
        findings.append(
            {
                "rule": "circular-import",
                "file": cycle[0],
                "line": 1,
                "detail": " -> ".join(cycle),
            }
        )
    return findings


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    args = parser.parse_args()
    findings = analyze(args.root)
    for item in findings:
        print(
            f"{item['rule']}:{item['file']}:{item['line']}: "
            f"{item['detail']}"
        )
    print(
        f"Architecture checks: {len(findings)} "
        "advisory/structural finding(s)"
    )
    blocking_rules = {
        "parse-error",
        "boundary-forbidden-import",
        "circular-import",
    }
    return 1 if any(item["rule"] in blocking_rules for item in findings) else 0


if __name__ == "__main__":
    raise SystemExit(main())
