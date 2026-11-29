from __future__ import annotations

import hashlib
import io
import sys
from pathlib import Path
from types import SimpleNamespace

import pytest

from code_test_lab.evidence_store import (
    EvidenceStoreError,
    capture_stream,
    create_evidence_bundle,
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
    with pytest.raises(EvidenceStoreError, match="Symbolic-link|regular file"):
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
