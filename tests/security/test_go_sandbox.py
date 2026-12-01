from __future__ import annotations

from pathlib import Path

import pytest

from code_test_lab.docker import build_docker_command
from code_test_lab.policy import load_execution_policy

ROOT = Path(__file__).resolve().parents[2]
POLICY_PATH = ROOT / "config/test-policy.yml"
IMAGE_ID = "sha256:" + "a" * 64
CONTAINER_NAME = "code-test-lab-" + "b" * 32


def test_workspace_is_mounted_read_only_with_disposable_executable_cache(
    tmp_path: Path,
) -> None:
    workspace = tmp_path / "candidate"
    workspace.mkdir()
    argv = build_docker_command(
        IMAGE_ID,
        ["env", "GOTOOLCHAIN=local", "go", "test", "-count=1", "./..."],
        load_execution_policy(POLICY_PATH),
        container_name=CONTAINER_NAME,
        workspace=workspace,
    )

    mount_index = argv.index("--mount")
    assert argv[mount_index + 1] == (
        f"type=bind,src={workspace.resolve()},dst=/workspace,readonly"
    )
    workdir_index = argv.index("--workdir")
    assert argv[workdir_index + 1] == "/workspace"
    tmpfs_values = [
        argv[index + 1]
        for index, value in enumerate(argv[:-1])
        if value == "--tmpfs"
    ]
    assert tmpfs_values == [
        "/tmp:rw,noexec,nosuid,size=256m",
        "/go-cache:rw,exec,nosuid,nodev,size=512m",
    ]
    assert argv.count("--network") == 1
    assert argv[argv.index("--network") + 1] == "none"
    assert argv.count("--read-only") == 1
    assert argv.count("--mount") == 1
    assert "--privileged" not in argv
    assert argv[-5:] == ["GOTOOLCHAIN=local", "go", "test", "-count=1", "./..."]


def test_workspace_mount_is_omitted_for_existing_container_calls() -> None:
    argv = build_docker_command(
        IMAGE_ID, ["python", "-m", "pytest"],
        load_execution_policy(POLICY_PATH),
        container_name=CONTAINER_NAME,
    )
    assert "--mount" not in argv
    assert "--workdir" not in argv
    assert "/go-cache:rw,exec,nosuid,nodev,size=512m" not in argv


@pytest.mark.parametrize("workspace_name", ["candidate,readonly=false", "candidate\n--privileged"])
def test_workspace_path_rejects_mount_option_injection(
    tmp_path: Path, workspace_name: str,
) -> None:
    workspace = tmp_path / workspace_name
    workspace.mkdir()
    with pytest.raises(ValueError, match="Workspace path"):
        build_docker_command(
            IMAGE_ID, ["go", "test"], load_execution_policy(POLICY_PATH),
            container_name=CONTAINER_NAME, workspace=workspace,
        )


def test_workspace_must_be_an_existing_directory(tmp_path: Path) -> None:
    missing = tmp_path / "missing"
    file_path = tmp_path / "candidate.go"
    file_path.write_text("package candidate\n", encoding="utf-8")
    for workspace in (missing, file_path):
        with pytest.raises(ValueError, match="Workspace"):
            build_docker_command(
                IMAGE_ID, ["go", "test"], load_execution_policy(POLICY_PATH),
                container_name=CONTAINER_NAME, workspace=workspace,
            )


def test_workspace_symlink_is_canonicalized_before_mount(tmp_path: Path) -> None:
    target = tmp_path / "target"
    target.mkdir()
    alias = tmp_path / "alias"
    alias.symlink_to(target, target_is_directory=True)

    argv = build_docker_command(
        IMAGE_ID, ["go", "test"], load_execution_policy(POLICY_PATH),
        container_name=CONTAINER_NAME, workspace=alias,
    )
    mount_index = argv.index("--mount")
    assert f"src={target.resolve()}," in argv[mount_index + 1]
    assert f"src={alias}," not in argv[mount_index + 1]
