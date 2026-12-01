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
        ["/usr/bin/go", "test", "-count=1", "./..."],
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
    assert argv[-4:] == [IMAGE_ID, "test", "-count=1", "./..."]
    env_values = [
        argv[index + 1]
        for index, value in enumerate(argv[:-1])
        if value == "--env"
    ]
    assert {
        "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "HOME=/go-cache",
        "GOCACHE=/go-cache/build", "GOTMPDIR=/go-cache",
        "GOPATH=/go-cache/gopath", "GOMODCACHE=/go-cache/gomod",
    }.issubset(env_values)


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


def test_real_inference_workflow_executes_only_validated_output_in_go_sandbox() -> None:
    import yaml

    workflow = yaml.load(
        (ROOT / ".github/workflows/ollama-model-inference.yml").read_text(encoding="utf-8"),
        Loader=yaml.BaseLoader,
    )
    job = workflow["jobs"]["qwen-inference"]
    steps = job["steps"]
    inference_index = next(
        index for index, step in enumerate(steps)
        if step.get("name") == "Run inference with at most one transient retry"
    )
    sandbox_index = next(
        index for index, step in enumerate(steps)
        if step.get("name") == "Execute generated Go function in isolated sandbox"
    )
    assert sandbox_index == inference_index + 1
    sandbox = steps[sandbox_index]
    assert sandbox["timeout-minutes"] == "5"
    script = sandbox["run"]
    assert "jq -er '.output | strings | select(length > 0)'" in script
    assert "docker pull \"$go_image\"" in script
    assert "cgr.dev/chainguard/go:latest@sha256:21829afc023818562ed6eb50ece3f6f0e38f81a2a80bd6bd8c229251af6fb93d" in script
    assert "--workspace \"$candidate_dir\"" in script
    assert "--policy ../../config/test-policy.yml" in script
    assert "-- /usr/bin/go test -mod=readonly -count=1 -v ./..." in script
    adapter = (ROOT / "src/code_test_lab/docker.py").read_text(encoding="utf-8")
    for setting in ("GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOCACHE=/go-cache/build"):
        assert setting in adapter
    assert "TestAdd" in script
    assert "--network" not in script
    assert "--read-only" not in script
    assert "secrets." not in script
    assert "github.token" not in script.lower()

    upload = next(
        step for step in steps
        if step.get("name") == "Upload inference evidence"
    )
    assert "tools/ollama-autopatcher/go-sandbox-report.txt" in upload["with"]["path"]


def test_cli_forwards_workspace_to_the_existing_docker_adapter(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path,
) -> None:
    import subprocess
    import sys

    from code_test_lab import cli
    from code_test_lab.docker import DockerTarget

    workspace = tmp_path / "candidate"
    workspace.mkdir()
    captured: dict[str, object] = {}

    def fake_build(
        image: str,
        command: list[str],
        execution: dict[str, object],
        **kwargs: object,
    ) -> list[str]:
        captured["image"] = image
        captured["command"] = command
        captured.update(kwargs)
        return ["docker", "run"]

    monkeypatch.setattr(sys, "argv", [
        "code-test-lab", "--policy", str(POLICY_PATH), "--image", "local:tag",
        "--workspace", str(workspace), "--", "/usr/bin/go", "test",
    ])
    monkeypatch.setattr(cli, "resolve_docker_target", lambda: DockerTarget("/usr/bin/docker"))
    monkeypatch.setattr(cli, "resolve_image_id", lambda image, target: IMAGE_ID)
    monkeypatch.setattr(cli, "build_docker_command", fake_build)
    monkeypatch.setattr(
        subprocess, "run",
        lambda argv, **kwargs: subprocess.CompletedProcess(argv, 0),
    )

    assert cli.main() == 0
    assert captured["workspace"] == workspace
    assert captured["command"] == ["/usr/bin/go", "test"]


def test_pinned_go_sandbox_image_is_scanned_for_high_vulnerabilities() -> None:
    workflow = (ROOT / ".github/workflows/os-package-scan.yml").read_text(encoding="utf-8")
    image = (
        "cgr.dev/chainguard/go:latest@sha256:"
        "21829afc023818562ed6eb50ece3f6f0e38f81a2a80bd6bd8c229251af6fb93d"
    )
    assert workflow.count(image) == 2
    assert "Generate Go sandbox image SBOM without executing it" in workflow
    assert "Verify Go sandbox SBOM contains operating-system packages" in workflow
    assert "Scan Go sandbox image SBOM with Grype" in workflow
    assert '"sbom:$RUNNER_TEMP/go-image-sbom.json" --fail-on high' in workflow


def test_workspace_symlink_loop_is_rejected_as_invalid_input(tmp_path: Path) -> None:
    loop = tmp_path / "loop"
    loop.symlink_to(loop, target_is_directory=True)
    with pytest.raises(ValueError, match="Workspace directory cannot be resolved"):
        build_docker_command(
            IMAGE_ID, ["go", "test"], load_execution_policy(POLICY_PATH),
            container_name=CONTAINER_NAME, workspace=loop,
        )
