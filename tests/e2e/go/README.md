# Go Sandbox E2E harness

The trusted test module is baked into the runner image. Candidate source is supplied via a read-only workspace mount at `/workspace`, with its module rooted at `/workspace/candidate`. The image executes the fixed command `go test -v ./...` from `/harness`; the candidate cannot modify the trusted test files or the runner image.

This fixture uses the Go standard library only. The Docker adapter must enforce network isolation, read-only root/workspace, non-root UID, resource limits, no-new-privileges, and container cleanup.
