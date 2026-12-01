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
        container_name=CONTAINER_NAME, docker_target=DockerTarget("/usr/bin/docker", ("--host", "unix:///var/run/docker.sock")),
        workspace=str(tmp_path),
    )
    mount = argv[argv.index("--mount") + 1]
    assert mount == f"type=bind,src={tmp_path.resolve()},dst=/workspace,readonly"
    assert argv[argv.index("--network") + 1] == "none"
    assert "--read-only" in argv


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


@pytest.mark.parametrize("endpoint", ["tcp://docker.example:2376", "ssh://docker.example"])
def test_workspace_rejects_remote_docker_hosts(endpoint: str, tmp_path: Path) -> None:
    with pytest.raises(ValueError, match="local Docker daemon"):
        build_docker_command(
            IMAGE_ID, ["go", "test", "./..."], POLICY,
            container_name=CONTAINER_NAME,
            docker_target=DockerTarget("/usr/bin/docker", ("--host", endpoint)),
            workspace=str(tmp_path),
        )


def test_workspace_rejects_remote_docker_context(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path,
) -> None:
    from subprocess import CompletedProcess
    import json

    def inspect_context(argv: list[str], **kwargs: object) -> CompletedProcess[str]:
        assert argv == [
            "/usr/bin/docker", "--context", "remote-ci",
            "context", "inspect", "--format", "{{json .Endpoints.docker.Host}}",
            "remote-ci",
        ]
        return CompletedProcess(argv, 0, stdout=json.dumps("ssh://docker.example"), stderr="")

    monkeypatch.setattr("code_test_lab.docker.subprocess.run", inspect_context)
    with pytest.raises(ValueError, match="local Docker daemon"):
        build_docker_command(
            IMAGE_ID, ["go", "test", "./..."], POLICY,
            container_name=CONTAINER_NAME,
            docker_target=DockerTarget("/usr/bin/docker", ("--context", "remote-ci")),
            workspace=str(tmp_path),
        )


def test_workspace_accepts_local_docker_context(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path,
) -> None:
    from subprocess import CompletedProcess
    import json

    def inspect_context(argv: list[str], **kwargs: object) -> CompletedProcess[str]:
        return CompletedProcess(
            argv, 0, stdout=json.dumps("unix:///var/run/docker.sock"), stderr="",
        )

    monkeypatch.setattr("code_test_lab.docker.subprocess.run", inspect_context)
    argv = build_docker_command(
        IMAGE_ID, ["go", "test", "./..."], POLICY,
        container_name=CONTAINER_NAME,
        docker_target=DockerTarget("/usr/bin/docker", ("--context", "local-ci")),
        workspace=str(tmp_path),
    )
    assert "--mount" in argv
