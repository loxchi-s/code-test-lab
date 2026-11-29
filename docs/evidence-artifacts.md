# Execution Evidence Artifacts

The manual Python Repository Sandbox workflow uploads one evidence bundle per
workflow run and attempt as a GitHub Actions artifact named
`sandbox-evidence-<run-id>-<attempt>`. The default retention is 14 days.

## Contents

- `execution.json`: allowlisted run, source, stage-outcome, and runner metadata.
- `target-test.log`: target test execution output, capped at 20 MiB.\n- `target-test.log.truncated`: marker created when the captured log exceeded the cap.
- `manifest.json`: schema version, UTC creation time, file sizes, and SHA-256 digests.
- `checksums.sha256`: SHA-256 checksums for payload files and the manifest.

The collector records only explicitly selected GitHub context fields. It does
not dump the process environment, GitHub tokens, repository secrets, or Docker
credentials. Evidence collection rejects symbolic links, non-regular files,
path traversal, more than 1,000 files, files larger than 20 MiB, and bundles
larger than 50 MiB.

## Verification

After downloading and extracting the artifact, run:

```sh
python -I src/code_test_lab/evidence_store.py verify --evidence-dir ./evidence
```

A successful checksum verification detects changes to collected files. It
does not establish provenance by itself, protect an artifact after retention,
or guarantee that external dependencies remain available for replay. Source
commit identifiers are captured to support a later, separately controlled
reproduction workflow.
