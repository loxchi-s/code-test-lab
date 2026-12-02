# Trusted Go Sandbox Harness

This harness is maintained on the protected `main` branch and is executed by
`.github/workflows/trusted-go-sandbox.yml` through a reusable workflow call
from the pull request workflow. The reusable workflow itself must be referenced
by an immutable protected-main commit SHA.

The workflow checks out this directory from `main`. It fetches only the
candidate Go module as source data, validates the staged workspace with the
protected `workspace.py`, and mounts that module read-only at `/workspace`.
The candidate's Dockerfile, test files, workflow files, and policy files are
never used to build or configure the trusted runner.

The test container has no network, a read-only root filesystem, a non-root
UID, dropped Linux capabilities, no-new-privileges, bounded memory/CPU/PIDs,
a bounded executable temporary filesystem for Go build artifacts, and a
separate non-executable `/tmp`. No GitHub token, repository secret, Docker
socket, or host workspace is mounted into the test container.

This is an independent contract and isolation check for the candidate Go
module. It is not a proof against Linux kernel or Docker daemon vulnerabilities,
and it does not replace review of the adapter implementation or the repository's
other security controls.

Only same-repository pull requests targeting `main` are currently eligible.
The reusable workflow emits a separate GitHub Actions check for the trusted-test job.
Repository administrators must configure that check as required if it is to gate merges.
