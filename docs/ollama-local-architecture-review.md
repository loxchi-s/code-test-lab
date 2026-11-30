# Ollama Local Architecture Review (Experimental)

## Status

This is an opt-in, manually dispatched experiment. It is not a required check and must not be used as merge approval. The workflow does not run on pull requests automatically.

## Execution model

- Uses a standard `ubuntu-latest` GitHub-hosted runner.
- Installs Ollama and downloads the selected model for each run; model caching is intentionally not configured yet.
- Runs inference against the local Ollama HTTP endpoint only.
- Defaults to `qwen2.5-coder:1.5b`; the model input is restricted to a conservative tag character set.
- Reviews a bounded Git diff (maximum 48 KiB); JSON schema v3 is the canonical machine-readable report, with Markdown and SARIF sidecar reports in the seven-day Actions artifact. The single inference call records Ollama prompt/evaluation token counts and duration metrics when supplied by the runtime. Sampling is deterministic-low-variance and bounded: temperature 0.1, top_p 0.3, top_k 15, repeat_penalty 1.1, repeat_last_n 64, num_ctx 16384, num_predict 768, and stop token `<|im_end|>`.
- Has a 25-minute job timeout and no repository write permissions.
- Does not execute code from the reviewed diff, post comments, change files, commit, push, or merge.

## Architecture review contract

The model is asked to inspect five dimensions:

1. Modularity
2. Boundaries
3. Coupling
4. Cohesion
5. Testability

The structured response must include an `assessments` JSON object with exactly five fixed keys: `modularity`, `boundaries`, `coupling`, `cohesion`, and `testability`. Each key maps to an object containing `status` (`candidate_reported` or `no_candidate`) and a bounded `summary`. The JSON Schema requires all five keys and rejects additional keys, so duplicate categories cannot be represented as separate array entries. The JSON parser also rejects duplicate object keys instead of silently accepting the last value. Inference runs exactly once. If structured output is malformed, contains duplicate JSON keys, is truncated, or violates the schema, the review fails closed without retry. This avoids silently masking model instability; it does not guarantee that the model will always emit valid output. Token counts and inference durations are recorded for the single call. `prompt_eval_count` and `eval_count` are token counts; `total_duration`, `prompt_eval_duration`, and `eval_duration` are nanoseconds. Values are preserved for the single call and remain `null` if the runtime omits them. The status is not cross-checked against retained candidates: a model may report a candidate that is later rejected by source-location validation. This keeps model-declared coverage separate from location-validation outcomes. It checks response completeness only. It cannot prove that the model actually inspected the dimension or that a `no_candidate` assessment is correct. Coverage is therefore labeled model-declared and unverified, never as a completed independent architecture check.

A model candidate must include severity, category, title, changed file, positive line number, rationale, and recommendation. The validator rejects unknown categories, invalid severities, invalid line references, and references to files outside the changed-file set. It attaches the exact added source line as a location anchor rather than trusting model-generated quotations. This proves only source-location provenance; it does not prove that the rationale, recommendation, category, or severity is correct. Every candidate is unverified and requires human assessment.

## Data handling and security limits

- The workflow uses `workflow_dispatch` only. Do not change this to automatic PR execution until threat modeling and cost/usage validation are complete.
- No secrets are passed to the model. Diff input is scanned for several common secret formats and rejected if a match is found.
- Secret-pattern scanning is defense in depth, not a complete secret detector. Reviewers must not assume that every credential format is covered.
- Source text is untrusted data. Prompt instructions explicitly prohibit following instructions embedded in code or comments.
- Candidates are retained only when the path is changed and the reported line number identifies an exact added line in the unified diff. The attached source line proves location only, not that a defect exists or that the model severity is justified.
- Model output is advisory and can be wrong, incomplete, or manipulated. Human review and deterministic CI remain authoritative.
- The Linux AMD64 runtime archive is pinned to Ollama v0.40.19 and its published SHA-256 is checked before extraction. TLS and the GitHub release remain trust dependencies.
- The model is downloaded on each run. Runtime, memory pressure, throughput, and total runner duration are not yet measured.

## Running manually

GitHub only exposes `workflow_dispatch` for workflows that exist on the repository's default branch. The workflow file is not currently present on `main`, so this PR's workflow cannot yet be dispatched from the Actions UI. It must first be added to the default branch through a separate reviewed change.

After that change is available:

1. Open Actions → Ollama Local Architecture Review (Experimental).
2. Select Run workflow and choose branch `feat/ollama-local-review-verified`.
3. Set `base_ref` to the branch being compared, normally `feat/evidence-artifact-store`.
4. Keep the default model for the initial experiment.
5. Inspect the Markdown report for a readable summary, JSON for canonical structured data, and SARIF for static-analysis tooling. Compare every finding with the actual diff.

This workflow uses a standard GitHub-hosted runner. Review actual Actions usage after the run; do not assume hosted execution is unlimited or cost-free.

## Acceptance criteria before promotion

- Run succeeds on the standard runner without paid or larger runners.
- Record wall-clock time, peak memory, model download size, and timeout behavior.
- Evaluate known-positive and known-negative architecture fixtures.
- Measure precision, recall, false-positive rate, and missed Critical/High findings.
- Verify every reported file and line against added diff lines.
- Test secret redaction/rejection and prompt-injection fixtures.
- Pin and verify the Ollama runtime archive supply chain.
- Keep the workflow informational until evidence supports a separate merge gate.


## Report formats

- JSON schema v3 is the canonical interchange format used by the validator; it preserves schema version, model identity, fixed-key category assessments, source-line-anchored model candidates, rejected-candidate count, and single-call inference token/latency metrics.
- Markdown is the human-readable review summary and is also published to the Actions job summary.
- SARIF 2.1.0 is a static-analysis interchange format suitable for compatible code-scanning tools. This workflow currently stores SARIF as an artifact; it does not upload it to GitHub Code Scanning.
- Markdown always marks the report as requiring human review and labels model severity as unverified. It also renders all five model-declared category assessments, explicitly warning that coverage is self-reported. SARIF emits candidates at `note` level and preserves the model-assigned severity only as metadata, preventing unverified Critical/High claims from becoming scanner errors. Rejected candidates are excluded and categorized.
- Missing or inconsistent category assessments fail report generation. This is a fail-closed schema/completeness check, not proof of semantic review quality; the workflow remains informational and non-blocking.
- A source-line-anchored candidate is not a confirmed finding. Zero candidates do not establish that the reviewed code is safe or defect-free.
