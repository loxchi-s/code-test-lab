"""Create and verify bounded, checksum-backed execution evidence bundles."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import re
import sys
from collections.abc import Mapping
from datetime import UTC, datetime
from pathlib import Path, PurePosixPath
from typing import Any

SCHEMA_VERSION = 1
MAX_FILES = 1000
MAX_FILE_BYTES = 20 * 1024 * 1024
MAX_TOTAL_BYTES = 50 * 1024 * 1024
MAX_MANIFEST_BYTES = 1024 * 1024
MAX_CHECKSUM_BYTES = 256 * 1024
_SHA256_RE = re.compile(r"^[0-9a-f]{64}$")


class EvidenceStoreError(ValueError):
    """Evidence bundle is unsafe, oversized, or inconsistent."""


def _safe_relative_path(value: str) -> PurePosixPath:
    path = PurePosixPath(value)
    if (
        path.is_absolute()
        or not path.parts
        or ":" in path.parts[0]
        or any(part in {"", ".", ".."} for part in path.parts)
        or "\\" in value
    ):
        raise EvidenceStoreError(f"Unsafe evidence path: {value!r}")
    return path


def _hash_file(path: Path) -> tuple[str, int]:
    digest = hashlib.sha256()
    size = 0
    try:
        if path.is_symlink() or not path.is_file():
            raise EvidenceStoreError(f"Evidence entry is not a regular file: {path.name}")
        with path.open("rb") as stream:
            while chunk := stream.read(1024 * 1024):
                size += len(chunk)
                if size > MAX_FILE_BYTES:
                    raise EvidenceStoreError(
                        f"Evidence file exceeds {MAX_FILE_BYTES} bytes: {path.name}"
                    )
                digest.update(chunk)
    except OSError as exc:
        raise EvidenceStoreError(f"Unable to read evidence file {path.name}: {exc}") from exc
    return digest.hexdigest(), size


def _list_payload_files(root: Path) -> list[Path]:
    files: list[Path] = []
    total_size = 0
    for current, directories, filenames in os.walk(root, followlinks=False):
        current_path = Path(current)
        for directory in list(directories):
            if (current_path / directory).is_symlink():
                raise EvidenceStoreError(
                    f"Symbolic-link directory is not allowed: {directory}"
                )
        for filename in filenames:
            candidate = current_path / filename
            relative = candidate.relative_to(root).as_posix()
            if relative in {"manifest.json", "checksums.sha256"}:
                continue
            if candidate.is_symlink() or not candidate.is_file():
                raise EvidenceStoreError(
                    f"Evidence entry is not a regular file: {filename}"
                )
            files.append(candidate)
            if len(files) > MAX_FILES:
                raise EvidenceStoreError(f"Evidence bundle exceeds {MAX_FILES} files")
            try:
                total_size += candidate.stat().st_size
            except OSError as exc:
                raise EvidenceStoreError(
                    f"Unable to stat evidence file {filename}: {exc}"
                ) from exc
            if total_size > MAX_TOTAL_BYTES:
                raise EvidenceStoreError(
                    f"Evidence bundle exceeds {MAX_TOTAL_BYTES} bytes"
                )
    return sorted(files, key=lambda item: item.relative_to(root).as_posix())


def _write_json(path: Path, payload: Mapping[str, Any]) -> None:
    serialized = json.dumps(
        payload,
        ensure_ascii=False,
        indent=2,
        sort_keys=True,
    )
    path.write_text(serialized + "\n", encoding="utf-8")


def create_evidence_bundle(
    evidence_dir: Path,
    metadata: Mapping[str, Any],
) -> dict[str, Any]:
    """Write allowlisted execution metadata, a file manifest, and SHA-256 sums."""
    if evidence_dir.is_symlink():
        raise EvidenceStoreError("Evidence directory must not be a symbolic link")
    evidence_dir.mkdir(parents=True, exist_ok=True)
    if not evidence_dir.is_dir():
        raise EvidenceStoreError("Evidence path must be a directory")

    _write_json(
        evidence_dir / "execution.json",
        {
            "schema_version": SCHEMA_VERSION,
            "metadata": dict(metadata),
            "environment": {
                "python": platform.python_version(),
                "implementation": platform.python_implementation(),
                "platform": platform.platform(),
            },
        },
    )

    payload_paths = _list_payload_files(evidence_dir)
    records: list[dict[str, Any]] = []
    for path in payload_paths:
        digest, size = _hash_file(path)
        records.append(
            {
                "path": path.relative_to(evidence_dir).as_posix(),
                "size_bytes": size,
                "sha256": digest,
            }
        )

    manifest: dict[str, Any] = {
        "schema_version": SCHEMA_VERSION,
        "created_at": datetime.now(UTC).isoformat(),
        "file_count": len(records),
        "total_size_bytes": sum(item["size_bytes"] for item in records),
        "files": records,
    }
    _write_json(evidence_dir / "manifest.json", manifest)

    checksum_paths = [*payload_paths, evidence_dir / "manifest.json"]
    checksum_lines: list[str] = []
    for path in checksum_paths:
        digest, _ = _hash_file(path)
        checksum_lines.append(
            f"{digest}  {path.relative_to(evidence_dir).as_posix()}"
        )
    (evidence_dir / "checksums.sha256").write_text(
        "\n".join(checksum_lines) + "\n",
        encoding="utf-8",
    )
    return manifest


def _read_control_text(path: Path, max_bytes: int) -> str:
    """Read a small UTF-8 manifest/control file without unbounded allocation."""
    try:
        with path.open("rb") as stream:
            content = stream.read(max_bytes + 1)
    except OSError as exc:
        raise EvidenceStoreError(f"Unable to read {path.name}: {exc}") from exc
    if len(content) > max_bytes:
        raise EvidenceStoreError(f"Control file exceeds {max_bytes} bytes: {path.name}")
    try:
        return content.decode("utf-8")
    except UnicodeDecodeError as exc:
        raise EvidenceStoreError(f"Control file must be UTF-8: {path.name}") from exc


def verify_evidence_bundle(evidence_dir: Path) -> list[str]:
    """Verify checksums, safe paths, and manifest-to-checksum consistency."""
    if evidence_dir.is_symlink() or not evidence_dir.is_dir():
        return ["Evidence directory is missing or is not a regular directory"]

    manifest_path = evidence_dir / "manifest.json"
    checksums_path = evidence_dir / "checksums.sha256"
    if manifest_path.is_symlink() or checksums_path.is_symlink():
        return ["Manifest and checksum files must not be symbolic links"]
    if not manifest_path.is_file() or not checksums_path.is_file():
        return ["Manifest or checksum file is missing"]

    try:
        manifest_text = _read_control_text(manifest_path, MAX_MANIFEST_BYTES)
        checksum_text = _read_control_text(checksums_path, MAX_CHECKSUM_BYTES)
        manifest = json.loads(manifest_text)
    except (EvidenceStoreError, json.JSONDecodeError) as exc:
        return [f"Unable to read manifest/checksums: {exc}"]
    if not isinstance(manifest, dict):
        return ["Manifest root must be a JSON object"]

    errors: list[str] = []
    if manifest.get("schema_version") != SCHEMA_VERSION:
        errors.append("Unsupported manifest schema version")

    expected: dict[str, str] = {}
    actual_sizes: dict[str, int] = {}
    for line_number, line in enumerate(checksum_text.splitlines(), start=1):
        try:
            digest, relative = line.split("  ", 1)
            safe_path = _safe_relative_path(relative)
        except (ValueError, EvidenceStoreError):
            errors.append(f"Invalid checksum entry at line {line_number}")
            continue
        if not _SHA256_RE.fullmatch(digest) or relative in expected:
            errors.append(f"Invalid or duplicate checksum entry at line {line_number}")
            continue

        expected[relative] = digest
        target = evidence_dir
        try:
            for part in safe_path.parts:
                target = target / part
                if target.is_symlink():
                    raise EvidenceStoreError(
                        f"Symbolic link in evidence path: {relative}"
                    )
            actual, actual_size = _hash_file(target)
            actual_sizes[relative] = actual_size
        except EvidenceStoreError as exc:
            errors.append(str(exc))
            continue
        if actual != digest:
            errors.append(f"Checksum mismatch: {relative}")

    manifest_files = manifest.get("files")
    if not isinstance(manifest_files, list):
        errors.append("Manifest files field must be a list")
    else:
        manifest_paths: set[str] = set()
        for record in manifest_files:
            if not isinstance(record, dict):
                errors.append("Manifest contains an invalid file record")
                continue
            record_path = record.get("path")
            record_digest = record.get("sha256")
            if not isinstance(record_path, str) or not isinstance(record_digest, str):
                errors.append("Manifest file record is missing path or sha256")
                continue
            if record_path in manifest_paths:
                errors.append(f"Duplicate manifest file record: {record_path}")
            manifest_paths.add(record_path)
            if expected.get(record_path) != record_digest:
                errors.append(f"Manifest/checksum disagreement: {record_path}")
            if record.get("size_bytes") != actual_sizes.get(record_path):
                errors.append(f"Manifest size disagreement: {record_path}")
        if manifest_paths != set(expected) - {"manifest.json"}:
            errors.append("Manifest file list does not match checksummed payload files")
        if manifest.get("file_count") != len(manifest_files):
            errors.append("Manifest file_count does not match file records")
        expected_total = sum(
            actual_sizes.get(relative, 0) for relative in manifest_paths
        )
        if manifest.get("total_size_bytes") != expected_total:
            errors.append("Manifest total_size_bytes does not match payload files")

    if "manifest.json" not in expected:
        errors.append("Manifest checksum is missing")
    try:
        actual_files = {
            path.relative_to(evidence_dir).as_posix()
            for path in _list_payload_files(evidence_dir)
        } | {"manifest.json"}
        if actual_files != set(expected):
            errors.append("Evidence bundle contains missing or unchecksummed files")
    except EvidenceStoreError as exc:
        errors.append(str(exc))
    return errors



def capture_stream(output_path: Path, max_bytes: int = MAX_FILE_BYTES) -> bool:
    """Forward stdin to stdout while retaining at most max_bytes on disk."""
    if max_bytes < 1 or max_bytes > MAX_FILE_BYTES:
        raise EvidenceStoreError(f"Capture limit must be between 1 and {MAX_FILE_BYTES}")
    output_path.parent.mkdir(parents=True, exist_ok=True)
    written = 0
    truncated = False
    try:
        with output_path.open("wb") as output:
            while chunk := sys.stdin.buffer.read(64 * 1024):
                sys.stdout.buffer.write(chunk)
                sys.stdout.buffer.flush()
                remaining = max_bytes - written
                if remaining > 0:
                    retained = chunk[:remaining]
                    output.write(retained)
                    written += len(retained)
                if len(chunk) > remaining:
                    truncated = True
    except OSError as exc:
        raise EvidenceStoreError(f"Unable to capture execution output: {exc}") from exc
    if truncated:
        marker = output_path.with_name(output_path.name + ".truncated")
        marker.write_text("true\n", encoding="ascii")
        print(f"Evidence log truncated at {max_bytes} bytes: {output_path.name}", file=sys.stderr)
    return truncated


def _metadata_from_environment() -> dict[str, Any]:
    repository = os.environ.get("GITHUB_REPOSITORY", "")
    server_url = os.environ.get("GITHUB_SERVER_URL", "https://github.com").rstrip("/")
    run_id = os.environ.get("GITHUB_RUN_ID", "")
    return {
        "run": {
            "id": run_id,
            "attempt": os.environ.get("GITHUB_RUN_ATTEMPT", ""),
            "url": f"{server_url}/{repository}/actions/runs/{run_id}" if run_id else "",
        },
        "workflow": os.environ.get("GITHUB_WORKFLOW", ""),
        "job": os.environ.get("GITHUB_JOB", ""),
        "job_status": os.environ.get("JOB_STATUS", "unknown"),
        "source": {
            "repository": repository,
            "harness_sha": os.environ.get("GITHUB_SHA", ""),
            "target_repository": os.environ.get("TARGET_REPOSITORY", ""),
            "target_ref": os.environ.get("TARGET_REF", ""),
            "target_sha": os.environ.get("TARGET_SHA", ""),
        },
        "stages": {
            "target_checkout": os.environ.get("TARGET_CHECKOUT_OUTCOME", "unknown"),
            "image_build": os.environ.get("IMAGE_BUILD_OUTCOME", "unknown"),
            "dependency_preparation": os.environ.get("PREPARE_OUTCOME", "unknown"),
            "target_metadata": os.environ.get("METADATA_OUTCOME", "unknown"),
            "test_execution": os.environ.get("TEST_OUTCOME", "unknown"),
            "cleanup": os.environ.get("CLEANUP_OUTCOME", "unknown"),
        },
    }


def main() -> int:
    """Create or verify a bundle from the command line."""
    parser = argparse.ArgumentParser(description=__doc__)
    subparsers = parser.add_subparsers(dest="command", required=True)
    create_parser = subparsers.add_parser("create")
    create_parser.add_argument("--output", type=Path, required=True)
    verify_parser = subparsers.add_parser("verify")
    verify_parser.add_argument("--evidence-dir", type=Path, required=True)
    capture_parser = subparsers.add_parser("capture")
    capture_parser.add_argument("--output", type=Path, required=True)
    capture_parser.add_argument("--max-bytes", type=int, default=MAX_FILE_BYTES)
    args = parser.parse_args()

    try:
        if args.command == "capture":
            capture_stream(args.output, args.max_bytes)
            return 0
        if args.command == "create":
            metadata = _metadata_from_environment()
            metadata["logs"] = {
                "target_test_truncated": (
                    args.output / "target-test.log.truncated"
                ).is_file()
            }
            manifest = create_evidence_bundle(args.output, metadata)
            print(f"Created evidence manifest with {manifest['file_count']} files")
            return 0
        errors = verify_evidence_bundle(args.evidence_dir)
        if errors:
            for error in errors:
                print(error, file=sys.stderr)
            return 1
        print("Evidence bundle checksums verified")
        return 0
    except EvidenceStoreError as exc:
        print(f"Evidence store error: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
