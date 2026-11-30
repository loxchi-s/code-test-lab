"""Run Dorker's pinned remote-audit contract suite against two checked-out commits."""
from __future__ import annotations

import argparse
import os
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def _run_variant(variant: str, source_root: Path, suite: Path) -> int:
    agent_lab = source_root / variant / "agent-lab"
    service = agent_lab / "dorker_agent" / "remote_audit_service.py"
    if not agent_lab.is_dir() or not service.is_file():
        print(f"[ponytail] missing checked-out {variant} source: {service}", file=sys.stderr)
        return 2

    env = os.environ.copy()
    existing_path = env.get("PYTHONPATH", "")
    env["PYTHONPATH"] = os.pathsep.join(
        item for item in (str(agent_lab), existing_path) if item
    )
    started = time.perf_counter()
    result = subprocess.run(
        [sys.executable, "-m", "pytest", "-q", "-p", "no:cacheprovider", str(suite)],
        cwd=agent_lab,
        env=env,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        timeout=300,
        check=False,
    )
    elapsed = time.perf_counter() - started
    print(f"=== Dorker {variant} ===", flush=True)
    print(result.stdout, end="", flush=True)
    print(
        f"[ponytail] variant={variant} exit_code={result.returncode} "
        f"elapsed_seconds={elapsed:.3f}",
        flush=True,
    )
    return result.returncode


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source-root", type=Path, required=True)
    args = parser.parse_args()
    source_root = args.source_root.resolve()
    baseline = source_root / "baseline" / "agent-lab"
    suite = baseline / "tests" / "test_remote_audit_service.py"
    if not suite.is_file():
        parser.error(f"baseline contract suite is missing: {suite}")

    failures = [
        variant
        for variant in ("baseline", "simplified")
        if _run_variant(variant, source_root, suite) != 0
    ]
    if failures:
        print(f"[ponytail] FAILED variants: {', '.join(failures)}", flush=True)
        return 1
    print("[ponytail] Both checked-out Dorker commits passed the same source contract suite.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
