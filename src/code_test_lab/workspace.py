"""Validate the trusted, isolated workspace supplied to an untrusted candidate."""

from __future__ import annotations

import os
import re
import stat
from pathlib import Path

_FORBIDDEN_NAMES = {
    ".aws", ".azure", ".config", ".git", ".ssh", ".netrc", ".npmrc",
    ".pypirc", "credentials", "credential", "secrets", "secret",
    "kubeconfig", "dockerconfig",
}
_FORBIDDEN_SUFFIXES = {".pem", ".key", ".p12", ".pfx", ".tfstate", ".tfvars"}
_MAX_ENTRIES = 50_000
_MAX_DEPTH = 32
_SECRET_NAME_PATTERN = re.compile(r"(^|[._-])(secret|secrets|credential|credentials|token|tokens|access[_-]?token|api[_-]?key)([._-]|$)")


def validate_candidate_workspace(workspace: str, allowed_root: str) -> str:
    """Require one direct-child candidate directory with no links or secret-like names."""
    raw_root = Path(allowed_root)
    raw_workspace = Path(workspace)
    if not raw_root.is_absolute() or not raw_workspace.is_absolute():
        raise ValueError("Candidate workspace and trusted root must be absolute paths")
    root = Path(os.path.realpath(raw_root))
    candidate = Path(os.path.realpath(raw_workspace))
    if (
        raw_root != root
        or raw_workspace != candidate
        or raw_root.is_symlink()
        or raw_workspace.is_symlink()
    ):
        raise ValueError("Candidate workspace paths must not contain symlinks")
    if not root.is_dir() or not candidate.is_dir():
        raise ValueError("Candidate workspace and trusted root must be existing directories")
    if candidate.parent != root or candidate == root:
        raise ValueError("Candidate workspace must be a direct child of the trusted root")

    entries_seen = 0
    pending: list[tuple[Path, int]] = [(candidate, 0)]
    while pending:
        directory, depth = pending.pop()
        if depth > _MAX_DEPTH:
            raise ValueError("Candidate workspace exceeds the maximum directory depth")
        try:
            with os.scandir(directory) as entries:
                for entry in entries:
                    entries_seen += 1
                    if entries_seen > _MAX_ENTRIES:
                        raise ValueError("Candidate workspace exceeds the maximum entry count")
                    name = entry.name.casefold()
                    suffix = Path(name).suffix
                    if (
                        name in _FORBIDDEN_NAMES
                        or name.startswith(".env")
                        or name.startswith("id_rsa")
                        or name.startswith("id_ed25519")
                        or _SECRET_NAME_PATTERN.search(name) is not None
                        or suffix in _FORBIDDEN_SUFFIXES
                    ):
                        raise ValueError(f"Candidate workspace contains a prohibited entry: {entry.name}")
                    if entry.is_symlink():
                        raise ValueError(f"Candidate workspace contains a symlink: {entry.name}")
                    try:
                        metadata = entry.stat(follow_symlinks=False)
                    except OSError as exc:
                        raise ValueError(f"Unable to inspect candidate entry: {entry.name}") from exc
                    if stat.S_ISDIR(metadata.st_mode):
                        pending.append((Path(entry.path), depth + 1))
                    elif stat.S_ISREG(metadata.st_mode):
                        if metadata.st_nlink != 1:
                            raise ValueError(f"Candidate workspace contains a hard-linked file: {entry.name}")
                    else:
                        raise ValueError(f"Candidate workspace contains a non-regular entry: {entry.name}")
        except OSError as exc:
            raise ValueError(f"Unable to inspect candidate workspace: {exc}") from exc
    return str(candidate)
