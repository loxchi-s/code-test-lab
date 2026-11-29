from __future__ import annotations

import hashlib
import io
import json
import sys
from pathlib import Path
from types import SimpleNamespace

import pytest

from code_test_lab.evidence_store import (
    EvidenceStoreError,
    capture_stream,
    create_evidence_bundle,
    main,
    verify_evidence_bundle,
)


def test_create_and_verify_evidence_bundle(tmp_path: Path) -> None:
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    (evidence / "target-test.log").write_text("2 passed\n", encoding="utf-8")
    manifest = create_evidence_bundle(evidence, {"run": {"id": "123"}})
    assert manifest["schema_version"] == 1
    assert manifest["file_count"] == 2
    assert verify_evidence_bundle(evidence) == []
    checksums = (evidence / "checksums.sha256").read_text(encoding="utf-8")
    assert hashlib.sha256((evidence / "execution.json").read_bytes()).hexdigest() in checksums


def test_verification_detects_modified_evidence(tmp_path: Path) -> None:
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    (evidence / "target-test.log").write_text("original\n", encoding="utf-8")
    create_evidence_bundle(evidence, {"run": {"id": "123"}})
    (evidence / "target-test.log").write_text("tampered\n", encoding="utf-8")
    assert any("Checksum mismatch" in error for error in verify_evidence_bundle(evidence))


def test_creation_rejects_symbolic_link_files(tmp_path: Path) -> None:
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    outside = tmp_path / "outside.log"
    outside.write_text("outside", encoding="utf-8")
    try:
        (evidence / "linked.log").symlink_to(outside)
    except (NotImplementedError, OSError):
        pytest.skip("Symbolic links are unavailable on this platform")
    with pytest.raises(EvidenceStoreError, match=r"Symbolic-link|regular file"):
        create_evidence_bundle(evidence, {})


def test_creation_rejects_oversized_evidence_file(tmp_path: Path) -> None:
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    (evidence / "large.log").write_bytes(b"x" * (20 * 1024 * 1024 + 1))
    with pytest.raises(EvidenceStoreError, match="exceeds"):
        create_evidence_bundle(evidence, {})


def test_verification_rejects_path_traversal_in_checksum_file(tmp_path: Path) -> None:
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    manifest = evidence / "manifest.json"
    manifest.write_text(
        '{"schema_version": 1, "files": []}\n',
        encoding="utf-8",
    )
    (evidence / "checksums.sha256").write_text(f'{"0" * 64}  ../outside\n', encoding="utf-8")
    assert any("Invalid checksum entry" in error for error in verify_evidence_bundle(evidence))


def test_capture_stream_bounds_saved_log_but_forwards_full_output(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    source = io.BytesIO(b"0123456789")
    forwarded = io.BytesIO()
    monkeypatch.setattr(sys, "stdin", SimpleNamespace(buffer=source))
    monkeypatch.setattr(sys, "stdout", SimpleNamespace(buffer=forwarded))
    output = tmp_path / "target-test.log"

    truncated = capture_stream(output, max_bytes=5)

    assert truncated is True
    assert output.read_bytes() == b"01234"
    assert forwarded.getvalue() == b"0123456789"
    assert (tmp_path / "target-test.log.truncated").is_file()


def test_cli_create_records_allowlisted_metadata_only(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    evidence = tmp_path / "evidence"
    monkeypatch.setattr(sys, "argv", ["evidence_store", "create", "--output", str(evidence)])
    monkeypatch.setenv("GITHUB_REPOSITORY", "owner/repository")
    monkeypatch.setenv("GITHUB_RUN_ID", "456")
    monkeypatch.setenv("GITHUB_RUN_ATTEMPT", "2")
    monkeypatch.setenv("GITHUB_SHA", "a" * 40)
    monkeypatch.setenv("TARGET_REPOSITORY", "pytest-dev/pytest")
    monkeypatch.setenv("TARGET_REF", "main")
    monkeypatch.setenv("TARGET_SHA", "b" * 40)
    monkeypatch.setenv("SECRET_VALUE", "must-not-be-collected")

    assert main() == 0

    execution = json.loads((evidence / "execution.json").read_text(encoding="utf-8"))
    assert execution["metadata"]["run"]["id"] == "456"
    assert execution["metadata"]["source"]["target_sha"] == "b" * 40
    assert "SECRET_VALUE" not in json.dumps(execution)


def test_cli_verify_returns_success_then_failure_after_tampering(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    log = evidence / "target-test.log"
    log.write_text("test output\n", encoding="utf-8")
    create_evidence_bundle(evidence, {"run": {"id": "789"}})
    monkeypatch.setattr(
        sys,
        "argv",
        ["evidence_store", "verify", "--evidence-dir", str(evidence)],
    )

    assert main() == 0
    log.write_text("modified output\n", encoding="utf-8")
    assert main() == 1


def test_cli_capture_forwards_and_bounds_stream(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    source = io.BytesIO(b"abcdefgh")
    forwarded = io.BytesIO()
    monkeypatch.setattr(sys, "stdin", SimpleNamespace(buffer=source))
    monkeypatch.setattr(sys, "stdout", SimpleNamespace(buffer=forwarded))
    output = tmp_path / "capture.log"
    monkeypatch.setattr(
        sys,
        "argv",
        ["evidence_store", "capture", "--output", str(output), "--max-bytes", "4"],
    )

    assert main() == 0
    assert output.read_bytes() == b"abcd"
    assert forwarded.getvalue() == b"abcdefgh"
    assert output.with_name("capture.log.truncated").is_file()


def test_cli_capture_rejects_invalid_size_limit(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(
        sys,
        "argv",
        [
            "evidence_store", "capture", "--output", str(tmp_path / "capture.log"),
            "--max-bytes", "0",
        ],
    )
    assert main() == 2


def test_verification_detects_unchecksummed_extra_file(tmp_path: Path) -> None:
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    create_evidence_bundle(evidence, {"run": {"id": "extra"}})
    (evidence / "injected.log").write_text("extra\n", encoding="utf-8")
    assert any(
        "unchecksummed files" in error
        for error in verify_evidence_bundle(evidence)
    )


def test_nested_manifest_named_files_are_included_in_bundle(tmp_path: Path) -> None:
    evidence = tmp_path / "evidence"
    nested = evidence / "nested"
    nested.mkdir(parents=True)
    (nested / "manifest.json").write_text("payload\n", encoding="utf-8")

    manifest = create_evidence_bundle(evidence, {"run": {"id": "nested"}})

    assert any(item["path"] == "nested/manifest.json" for item in manifest["files"])
    assert verify_evidence_bundle(evidence) == []


def test_verification_bounds_manifest_control_file_size(tmp_path: Path) -> None:
    evidence = tmp_path / "evidence"
    evidence.mkdir()
    create_evidence_bundle(evidence, {"run": {"id": "bounded"}})
    (evidence / "manifest.json").write_bytes(b" " * (1024 * 1024 + 1))

    assert any(
        "Control file exceeds" in error
        for error in verify_evidence_bundle(evidence)
    )
