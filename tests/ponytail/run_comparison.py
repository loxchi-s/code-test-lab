"""Run the unchanged Dorker remote-audit contract suite against two source snapshots."""
from __future__ import annotations

import os
from pathlib import Path
import subprocess
import sys
import time

ROOT = Path(__file__).resolve().parents[2]
SUITE = ROOT / "tests" / "ponytail" / "remote_audit_contract_suite.py"
FIXTURES = ROOT / "tests" / "fixtures" / "ponytail"


def main() -> int:
    failures = []
    for variant in ("baseline", "simplified"):
        env = os.environ.copy()
        variant_path = str(FIXTURES / variant)
        existing_path = env.get("PYTHONPATH", "")
        env["PYTHONPATH"] = os.pathsep.join(
            item for item in (variant_path, existing_path) if item
        )
        started = time.perf_counter()
        result = subprocess.run(
            [sys.executable, "-m", "pytest", "-q", "-p", "no:cacheprovider", str(SUITE)],
            cwd=ROOT,
            env=env,
            text=True,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            timeout=300,
            check=False,
        )
        elapsed = time.perf_counter() - started
        print(f"=== Ponytail {variant} ===", flush=True)
        print(result.stdout, end="", flush=True)
        print(f"[ponytail] variant={variant} exit_code={result.returncode} elapsed_seconds={elapsed:.3f}", flush=True)
        if result.returncode:
            failures.append(variant)
    if failures:
        print(f"[ponytail] FAILED variants: {', '.join(failures)}", flush=True)
        return 1
    print("[ponytail] Both snapshots passed the same contract suite.", flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
