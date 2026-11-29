# Project usage guide

## Requirements

- Python 3.12+
- Git
- Docker for the local policy-driven container runner and GitHub Actions sandbox jobs
- Optional: uv
- Runtime dependency: PyYAML
- Development dependencies: pytest, pytest-cov, Ruff, mypy, pip-audit, Bandit, and types-PyYAML

## Install

Using venv:

```bash
python -m venv .venv
. .venv/bin/activate
python -m pip install --upgrade pip
python -m pip install -e ".[dev]"
```

Or using uv:

```bash
uv sync --extra dev
. .venv/bin/activate
```

Activate the environment in each new shell before running checks.

## Run checks

```bash
sh scripts/test.sh
sh scripts/lint.sh
sh scripts/security.sh
```

Individual commands:

```bash
python -m pytest -q --cov=code_test_lab --cov-branch --cov-fail-under=80
ruff check src tests
mypy src
pip-audit
bandit -r src
```

## Run the isolated Docker test runner

Build the image only from a trusted checkout:

```bash
docker build --tag code-test-lab:local .
python -m code_test_lab.isolation \\
  --policy config/test-policy.yml \\
  --image code-test-lab:local \\
  -- python -m pytest -q
```

For untrusted checkouts, use a disposable builder with no proxy credentials or sensitive host mounts. The runner uses `config/test-policy.yml` and passes arguments directly without a shell. If forced container cleanup cannot be confirmed after a timeout, it returns exit code `125`; inspect the original Docker daemon before retrying. A confirmed timeout cleanup returns `124`.

## Test another public Python repository

Use **Actions → Python Repository Sandbox → Run workflow**.

### Dispatch inputs

- The workflow file must exist on the repository's default branch before GitHub exposes **Run workflow**.
- The Actions branch selector chooses the branch containing the workflow definition; the `ref` input independently selects the target repository revision.
- Only public target repositories are accepted.
- Enter the target as `owner/repository` and select a branch, tag, or commit in `ref` (default: `main`).

### Preparation and execution contract

The workflow checks out the harness and target repository separately and builds the trusted harness image from the harness checkout only. It creates a size-bounded 2 GiB host tmpfs workspace and copies the target source into that workspace from a restricted container. The original target checkout remains read-only.

Dependency installation occurs in a **network-enabled preparation container** with no GitHub credentials, repository secrets, or Docker socket. Its root filesystem is read-only, it runs as a non-root user with dropped capabilities and no-new-privileges, and CPU, memory, process count, logs, workspace size, and execution time are bounded. The **15-minute dependency-preparation timeout** applies to this stage.

The target must provide static PEP 621 `project.dependencies` and a static `project.optional-dependencies.dev` extra containing pytest, unless the target distribution itself is pytest. Dependency distributions must be available as wheels. The preparation adapter writes the declared dependencies and `dev` extra to a requirements file, then installs them using `--requirement /tmp/target-requirements.txt`. Target build backends and package installation scripts are untrusted and execute only inside this restricted preparation container.

After dependency resolution, the workflow removes a resolver-installed copy of the target distribution when present, then installs the target source with `--no-deps --editable .`. This preserves the resolver-compatible seed version for projects whose development extra constrains their own package version. Dynamic version support covers setuptools-scm and hatch-vcs; other VCS version providers and dynamic PEP 621 dependencies are outside the current contract.

A separate **trusted metadata-only container** reads the original target `pyproject.toml` to identify the target distribution. It has no network and does not execute target code. The test stage uses a separate **trusted test runner** and a read-only mount of the original target checkout. Prepared dependencies are mounted read-only as well.

The test container runs with `--network none`, no credentials, no Docker socket, non-root UID, dropped capabilities, no-new-privileges, bounded CPU/memory/PIDs, and a 20-minute timeout. Pytest plugin auto-loading is enabled for the target suite; plugins execute only inside this restricted networkless container. When the target distribution itself is pytest, the runner imports pytest from the target source tree. That mode exercises pytest's own suite but is not an independent validation of pytest's test runner.

The workflow removes its containers and unmounts the tmpfs workspace on completion or failure. A passing run means only that the selected target's test suite exited successfully under this harness; it is not an independent proof of the target's correctness or a security certification.

### Security boundaries

- Dependency preparation is the only network-enabled execution stage; test execution has no network.
- The target Dockerfile is not built or executed by the workflow.
- Target code is never executed on the GitHub Actions host.
- GitHub credentials and repository secrets are not passed to either container.
- The manual workflow is separate from normal pull-request CI.
- Protect the default branch and review workflow changes because workflow definitions are part of the repository's trust boundary.

## Pull request security gates

- **Test Coverage Gate** requires at least 80% combined line and branch coverage.
- **Dependency Review** evaluates dependency changes for vulnerability severity.
- **OS Package Vulnerability Scan** generates and scans the complete container image SBOM; High and Critical image findings block the check, while lower-severity findings remain visible.
- **Workflow Security** audits GitHub Actions configuration and scans for secrets.
- **CodeQL** performs static security analysis.

A passing workflow validates only the checks it executes. It does not prove interactive ChatGPT Sandbox connectivity, the absence of all vulnerabilities, or every production security property. Unit tests must remain runnable without a database or network.

## GitHub Codespaces (development only)

The `.devcontainer/devcontainer.json` file provides a Python 3.12 development environment for
editing, debugging, and running ordinary unit tests. Create a Codespace from the repository's
**Code → Codespaces** menu and select the branch you want to work on. The environment installs
the repository's `.[dev]` dependencies during setup.

Codespaces is a development environment, not the untrusted-code sandbox and not a GitHub Actions
runner. Do not use it to execute code from untrusted external repositories or untrusted
branches, including unreviewed pull-request branches, or to replace the restricted container
workflow. This configuration does not enable Docker-in-Docker; use GitHub Actions for
the authoritative sandbox and CI checks.

Cost controls:
- No Codespaces Prebuild configuration or Prebuild workflow is enabled by this repository.
- Stop a Codespace when you are not actively using it to stop ongoing compute usage.
- Delete Codespaces that are no longer needed to release their retained storage.
- Compute and storage charges depend on the account's included quota and current GitHub pricing.
  Check the account's Codespaces usage and spending limit before creating or resizing a Codespace.
