import json
import os
from pathlib import Path
from subprocess import CompletedProcess

import pytest

from code_test_lab.docker import DockerTarget, build_docker_command
from code_test_lab.policy import load_execution_policy

ROOT = Path(__file__).resolve().parents[1]
IMAGE_ID = "sha256:" + "a" * 64
CONTAINER_NAME = "code-test-lab-" + "a" * 32
POLICY = load_execution_policy(ROOT / "config/test-policy.yml")


@pytest.fixture
def candidate_dirs(tmp_path: Path) -> tuple[Path, Path]:
    trusted_root = tmp_path / "candidate-root"
    candidate = trusted_root / "candidate-001"
    candidate.mkdir(parents=True)
    (candidate / "main.go").write_text("package main\n", encoding="utf-8")
    return trusted_root, candidate


def _build(candidate: Path, trusted_root: Path, target: DockerTarget | None = None) -> list[str]:
    return build_docker_command(
        IMAGE_ID, ["go", "test", "./..."], POLICY,
        container_name=CONTAINER_NAME,
        docker_target=target or DockerTarget(
            "/usr/bin/docker", ("--host", "unix:///var/run/docker.sock"),
        ),
        workspace=str(candidate),
        workspace_root=str(trusted_root),
    )


def test_workspace_is_mounted_read_only_at_fixed_destination(
    candidate_dirs: tuple[Path, Path],
) -> None:
    trusted_root, candidate = candidate_dirs
    argv = _build(candidate, trusted_root)
    mount = argv[argv.index("--mount") + 1]
    assert mount == f"type=bind,src={candidate.resolve()},dst=/workspace,readonly"
    assert argv[argv.index("--network") + 1] == "none"
    assert "--read-only" in argv


def test_workspace_mount_requires_configured_trusted_root(
    candidate_dirs: tuple[Path, Path],
) -> None:
    _, candidate = candidate_dirs
    with pytest.raises(ValueError, match="configured trusted candidate root"):
        build_docker_command(
            IMAGE_ID, ["go", "test", "./..."], POLICY,
            container_name=CONTAINER_NAME,
            docker_target=DockerTarget(
                "/usr/bin/docker", ("--host", "unix:///var/run/docker.sock"),
            ),
            workspace=str(candidate),
        )


def test_go_build_uses_separate_bounded_executable_tmpfs() -> None:
    argv = build_docker_command(
        IMAGE_ID, ["go", "test", "./..."], POLICY,
        container_name=CONTAINER_NAME, docker_target=DockerTarget("/usr/bin/docker"),
    )
    tmpfs_mounts = [
        argv[index + 1] for index, value in enumerate(argv[:-1]) if value == "--tmpfs"
    ]
    assert f"/tmp:rw,noexec,nosuid,nodev,size={POLICY['tmpfs_size']}" in tmpfs_mounts
    assert f"/go-tmp:rw,exec,nosuid,nodev,size={POLICY['tmpfs_size']}" in tmpfs_mounts
    assert "GOTMPDIR=/go-tmp" in argv


@pytest.mark.parametrize("workspace", ["relative/path", "/path/with,comma"])
def test_workspace_rejects_paths_outside_trusted_root(
    workspace: str, tmp_path: Path,
) -> None:
    trusted_root = tmp_path / "candidate-root"
    trusted_root.mkdir()
    with pytest.raises(ValueError):
        build_docker_command(
            IMAGE_ID, ["go", "test", "./..."], POLICY,
            container_name=CONTAINER_NAME,
            workspace=workspace,
            workspace_root=str(trusted_root),
        )


def test_workspace_must_be_direct_child_of_trusted_root(tmp_path: Path) -> None:
    trusted_root = tmp_path / "candidate-root"
    nested = trusted_root / "nested" / "candidate"
    nested.mkdir(parents=True)
    with pytest.raises(ValueError, match="direct child"):
        _build(nested, trusted_root)


def test_workspace_rejects_nonexistent_directory(tmp_path: Path) -> None:
    trusted_root = tmp_path / "candidate-root"
    trusted_root.mkdir()
    with pytest.raises(ValueError, match="existing directories"):
        _build(trusted_root / "missing", trusted_root)


@pytest.mark.parametrize(
    "name",
    [".env", ".env.production", ".git", ".aws", "credentials.json",
     "service-token.txt", "private.key", "client.pem", "terraform.tfstate"],
)
def test_workspace_rejects_secret_like_entries(
    name: str, candidate_dirs: tuple[Path, Path],
) -> None:
    trusted_root, candidate = candidate_dirs
    (candidate / name).write_text("sensitive", encoding="utf-8")
    with pytest.raises(ValueError, match="prohibited entry"):
        _build(candidate, trusted_root)


def test_workspace_allows_ordinary_tokenizer_source(
    candidate_dirs: tuple[Path, Path],
) -> None:
    trusted_root, candidate = candidate_dirs
    (candidate / "tokenizer.go").write_text("package candidate\\n", encoding="utf-8")
    assert "--mount" in _build(candidate, trusted_root)


def test_workspace_rejects_nested_secret_like_entries(
    candidate_dirs: tuple[Path, Path],
) -> None:
    trusted_root, candidate = candidate_dirs
    nested = candidate / "config"
    nested.mkdir()
    (nested / ".env.local").write_text("sensitive", encoding="utf-8")
    with pytest.raises(ValueError, match="prohibited entry"):
        _build(candidate, trusted_root)


def test_workspace_rejects_symlinks(
    candidate_dirs: tuple[Path, Path], tmp_path: Path,
) -> None:
    trusted_root, candidate = candidate_dirs
    outside = tmp_path / "outside.txt"
    outside.write_text("sensitive", encoding="utf-8")
    (candidate / "linked.txt").symlink_to(outside)
    with pytest.raises(ValueError, match="symlink"):
        _build(candidate, trusted_root)


def test_workspace_rejects_hard_links(
    candidate_dirs: tuple[Path, Path], tmp_path: Path,
) -> None:
    trusted_root, candidate = candidate_dirs
    outside = tmp_path / "outside.txt"
    outside.write_text("sensitive", encoding="utf-8")
    try:
        os.link(outside, candidate / "linked.txt")
    except OSError:
        pytest.skip("Hard links are not supported by this filesystem")
    with pytest.raises(ValueError, match="hard-linked file"):
        _build(candidate, trusted_root)


@pytest.mark.parametrize("endpoint", ["tcp://docker.example:2376", "ssh://docker.example"])
def test_workspace_rejects_remote_docker_hosts(
    endpoint: str, candidate_dirs: tuple[Path, Path],
) -> None:
    trusted_root, candidate = candidate_dirs
    with pytest.raises(ValueError, match="local Docker daemon"):
        _build(
            candidate, trusted_root,
            DockerTarget("/usr/bin/docker", ("--host", endpoint)),
        )


def test_workspace_rejects_remote_docker_context(
    monkeypatch: pytest.MonkeyPatch,
    candidate_dirs: tuple[Path, Path],
) -> None:
    trusted_root, candidate = candidate_dirs

    def inspect_context(argv: list[str], **kwargs: object) -> CompletedProcess[str]:
        assert argv == [
            "/usr/bin/docker", "context", "inspect", "--format",
            "{{json .Endpoints.docker.Host}}", "remote-ci",
        ]
        return CompletedProcess(argv, 0, stdout=json.dumps("ssh://docker.example"), stderr="")

    monkeypatch.setattr("code_test_lab.docker.subprocess.run", inspect_context)
    with pytest.raises(ValueError, match="local Docker daemon"):
        _build(
            candidate, trusted_root,
            DockerTarget("/usr/bin/docker", ("--context", "remote-ci")),
        )


def test_workspace_accepts_local_docker_context(
    monkeypatch: pytest.MonkeyPatch,
    candidate_dirs: tuple[Path, Path],
) -> None:
    trusted_root, candidate = candidate_dirs

    def inspect_context(argv: list[str], **kwargs: object) -> CompletedProcess[str]:
        return CompletedProcess(
            argv, 0, stdout=json.dumps("unix:///var/run/docker.sock"), stderr="",
        )

    monkeypatch.setattr("code_test_lab.docker.subprocess.run", inspect_context)
    argv = _build(
        candidate, trusted_root,
        DockerTarget("/usr/bin/docker", ("--context", "local-ci")),
    )
    assert "--mount" in argv
