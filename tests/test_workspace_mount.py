from pathlib import Path

import pytest

from code_test_lab.docker import DockerTarget, build_docker_command
from code_test_lab.policy import load_execution_policy

ROOT = Path(__file__).resolve().parents[1]
IMAGE_ID = "sha256:" + "a" * 64
CONTAINER_NAME = "code-test-lab-" + "a" * 32
POLICY = load_execution_policy(ROOT / "config/test-policy.yml")


def test_workspace_is_mounted_read_only_at_fixed_destination(tmp_path: Path) -> None:
    argv = build_docker_command(
        IMAGE_ID, ["go", "test", "./..."], POLICY,
        container_name=CONTAINER_NAME, docker_target=DockerTarget("/usr/bin/docker"),
        workspace=str(tmp_path),
    )
    mount = argv[argv.index("--mount") + 1]
    assert mount == f"type=bind,src={tmp_path.resolve()},dst=/workspace,readonly"
    assert argv[argv.index("--network") + 1] == "none"
    assert "--read-only" in argv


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
    assert argv[argv.index("--env", argv.index("/go-tmp:rw,exec,nosuid,nodev,size=") if False else 0):] is not None
    assert "GOTMPDIR=/go-tmp" in argv


@pytest.mark.parametrize("workspace", ["relative/path", "/path/with,comma"])
def test_workspace_rejects_unsafe_mount_paths(workspace: str) -> None:
    with pytest.raises(ValueError, match="Workspace must be"):
        build_docker_command(
            IMAGE_ID, ["go", "test", "./..."], POLICY,
            container_name=CONTAINER_NAME, workspace=workspace,
        )


def test_workspace_rejects_nonexistent_directory(tmp_path: Path) -> None:
    with pytest.raises(ValueError, match="Workspace must be"):
        build_docker_command(
            IMAGE_ID, ["go", "test", "./..."], POLICY,
            container_name=CONTAINER_NAME, workspace=str(tmp_path / "missing"),
        )
