from pathlib import Path
from subprocess import CompletedProcess

import pytest

from code_test_lab.cli import main
from code_test_lab.docker import DockerTarget

ROOT = Path(__file__).resolve().parents[1]
POLICY_PATH = ROOT / "config/test-policy.yml"
IMAGE_ID = "sha256:" + "a" * 64
DOCKER_TARGET = DockerTarget("/usr/bin/docker")


@pytest.mark.parametrize("error_type", [OSError, FileNotFoundError])
def test_main_cleans_up_after_docker_client_os_error(
    error_type: type[OSError],
    monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str],
) -> None:
    cleanup_calls: list[str] = []

    def fail_during_docker_run(argv: list[str], **kwargs: object) -> CompletedProcess[str]:
        raise error_type("docker attach stream failed")

    monkeypatch.setattr("sys.argv", [
        "code-test-lab", "--policy", str(POLICY_PATH), "--image", IMAGE_ID,
        "--", "python", "-m", "pytest",
    ])
    monkeypatch.setattr("code_test_lab.cli.resolve_docker_target", lambda: DOCKER_TARGET)
    monkeypatch.setattr("code_test_lab.cli.resolve_image_id", lambda *args: IMAGE_ID)
    monkeypatch.setattr("code_test_lab.cli.subprocess.run", fail_during_docker_run)
    monkeypatch.setattr(
        "code_test_lab.cli.remove_container",
        lambda name, target=None: cleanup_calls.append(name) or True,
    )

    assert main() == 125
    assert len(cleanup_calls) == 1
    assert "Docker execution failed: docker attach stream failed" in capsys.readouterr().err


def test_main_returns_125_when_nonzero_docker_exit_cannot_be_cleaned_up(
    monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str],
) -> None:
    cleanup_calls: list[str] = []

    def fail_to_remove(name: str, target: DockerTarget | None = None) -> bool:
        cleanup_calls.append(name)
        return False

    monkeypatch.setattr("sys.argv", [
        "code-test-lab", "--policy", str(POLICY_PATH), "--image", IMAGE_ID,
        "--", "python", "-m", "pytest",
    ])
    monkeypatch.setattr("code_test_lab.cli.resolve_docker_target", lambda: DOCKER_TARGET)
    monkeypatch.setattr("code_test_lab.cli.resolve_image_id", lambda *args: IMAGE_ID)
    monkeypatch.setattr(
        "code_test_lab.cli.subprocess.run",
        lambda *args, **kwargs: CompletedProcess(args[0], 1),
    )
    monkeypatch.setattr("code_test_lab.cli.remove_container", fail_to_remove)

    assert main() == 125
    assert len(cleanup_calls) == 1
    assert "cleanup could not be confirmed" in capsys.readouterr().err
