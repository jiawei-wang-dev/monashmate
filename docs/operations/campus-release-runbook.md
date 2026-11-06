# Campus release and rollback runbook

The only permitted future progression is `legacy -> shadow -> gray -> campus`.
Phase 11A.6 does not execute any of these traffic changes.

Before leaving legacy, require Campus readiness, the embedding/reranker/
department-LLM/global-LLM controlled gates, frozen contract regression, real
dependency integration, failure tests, and an approved release candidate.
Campus readiness false or any required Real Model Gate not PASS prohibits gray
and campus mode. Shadow must remain side-effect isolated and its errors must not
change the legacy response.

For an incident, enable the kill switch first. Its effective mode is always
legacy, regardless of configured mode, 100% gray assignment, or release
candidate. This is the primary rollback and does not require a Git revert or
image rebuild. Then confirm legacy health, preserve trace/event evidence, and
diagnose offline. Do not delete legacy handlers until a later explicitly
approved phase.

Stable assignment hashes user identity and falls back to session identity only
when no user exists. It is deterministic, not a security boundary. No
assignment primitive is connected to `/api/v1/chat` in this phase.
