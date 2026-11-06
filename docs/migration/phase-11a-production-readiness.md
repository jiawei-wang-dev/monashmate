# Phase 11A production readiness policy

Campus readiness is separate from process health:

- `/healthz` continues to report that the process is alive.
- `/readyz` validates Campus production configuration and live dependency
  probes. It returns 503 while any required Campus check is unavailable. Its
  payload separately reports `legacy_ready`, `campus_ready`, `serving_mode`,
  and `kill_switch`, so an alive/legacy-capable process cannot be mistaken for
  a Campus-capable deployment.

Static readiness is fail-closed for MySQL, Redis, Elasticsearch, the Campus
index, Redis Stream/group configuration, parser worker, Campus auth secret,
strategy versions, real embedding, Department LLM, and Global LLM.

Real provider credentials are read only from the configured environment
variable. Reports contain provider/model identifiers and bounded failure
categories, never API keys, Authorization headers, full prompts, or user
memory. Deterministic models and fake embeddings are not accepted by any Real
Model Gate.

The external reranker remains optional to serving correctness because the
existing RRF/rule fallback is retained. Its Real Gate is still reported
independently and cannot be called PASS without a real controlled evaluation.

Business Trace retention is run by `cmd/campus-retention`. It defaults to
dry-run, requires an explicit positive batch size, supports an RFC3339 cutoff,
honors cancellation, and deletes only terminal traces whose
`retention_until <= cutoff`. Trace events and feedback are removed through
existing foreign-key cascades. Approved replay snapshots and release candidate
snapshots are retained independently.

Historical Fact access uses a separate read-only query requiring all of:

- `activated_at <= AsOf`
- `archived_at IS NULL OR archived_at > AsOf`
- `effective_at IS NULL OR effective_at <= AsOf`
- `expires_at IS NULL OR expires_at > AsOf`
- status is `active` or `archived`

Online `ValidateChunks` remains active-only.

Production hardening adds a 1 MiB header cap, bounded multipart parsing, a
separate MySQL idle-connection lifetime, bounded model/trace payloads, and a
minimal reproducible Python parser runtime. Gray or Campus mode with the kill
switch disabled fails configuration validation unless MySQL, Elasticsearch,
auth, embedding, LLM, and required credentials are present. Real Model Gates
still require their separate controlled evaluation and remain blocked.
