# Phase 13 Deployment and Security Review

Date: 2026-11-08

## Configuration

- `.env.example` contains placeholders and environment-variable names, not credentials.
- SiliconFlow uses `SILICONFLOW_API_KEY`; the key is not stored in tracked configuration.
- Compose requires MySQL root/user passwords and the auth HMAC secret instead of supplying fixed production-like defaults.
- Campus release defaults to legacy mode, gray percentage zero, and kill switch enabled.
- The external reranker is not the default provider; the default is the local rule reranker.
- Embedding remains BGE-M3 with 1024 dimensions. Campus retrieval remains hybrid BM25+dense with RRF K 60.
- Critical production release configuration is validated fail-closed.
- Parser configuration is aligned to Python 3.13.5 and exact dependency pins.

`docker compose config --quiet` passed with non-secret placeholder values.

## Security review

- JWT/HMAC authentication and current database-backed user/scope reload tests pass.
- Redis session errors fail closed and TTL behavior is covered by a real Redis test.
- Provider diagnostics redact API keys and reject credential-bearing URLs and cross-origin redirects.
- HTTP request body, upload, header, and timeout limits are bounded.
- Department scope is checked before tool execution, retrieval results are fact-validated against MySQL, and reranking cannot add candidates.
- Evidence IDs, authoritative metadata, and citation allowlists are validated before final answers.
- HITL administration requires system-admin authorization and does not mutate authoritative facts.
- Internal provider/dependency errors are mapped to bounded external responses.
- The refined tracked-file secret scan passed. A broad initial pattern matched the benign test-case ID `task-switch-to-runbook`; no credential was present.

TLS certificates are not stored or terminated by the Go process. TLS must terminate at an approved ingress or reverse proxy. This is a pending environment action, not an application PASS claim.

## Operational readiness

Repository runbooks cover health/readiness triage, index backlog, pending ingestion, retrieval failures, HITL, retention, provider incidents, backup/restore, dependency restart, and kill-switch rollback.

The following require target-environment owners and remain PENDING MANUAL ACTION:

1. Provision secrets in the production secret manager and verify rotation.
2. Configure TLS certificates, trusted ingress, forwarded-header policy, network restrictions, and production CORS policy.
3. Configure CPU/memory limits, autoscaling policy, log retention, dashboards, alerts, paging, and on-call ownership.
4. Perform and sign off a production-shaped MySQL backup/restore drill with approved non-production data.
5. Verify production Redis and Elasticsearch recovery objectives and capacity.
6. Approve the release candidate and each `legacy -> shadow -> gray -> campus` traffic transition.

## Rollback plan

### Application

Enable the kill switch first so effective mode returns to legacy. Roll back to the previously approved immutable image without rewriting Git history. Verify legacy health before diagnosing Campus offline.

### Database

Migration 0007 is forward-compatible and creates the HITL table without destructive changes. Do not attempt an automatic down migration or delete captured HITL evidence during application rollback. Restore MySQL only for an actual data-loss incident, using the approved backup and binlog procedure.

### Redis

Stop Campus workers, preserve diagnostic pending-entry information, restore connectivity, and use the bounded reclaim/idempotency path. Do not delete streams or manually mark outbox rows processed.

### Elasticsearch

Keep MySQL as the source of truth. Recreate the versioned Campus index and rebuild from active authoritative chunks. Do not switch aliases until count, ID, mapping, department-scope, and retrieval checks pass.

### Parser

Parser rollback must use an image whose Python and dependency tuple is tied to a verified manifest. Rolling back only `pypdf` to 6.1.1 while retaining the current frozen manifest is prohibited because it recreates the known content-hash drift. Any future Python, pypdf, worker, normalization, or chunker change requires a fresh controlled regression comparison before deployment.

## Review result

- Application security controls: PASS.
- Repository deployment configuration: PASS.
- Rollback design: PASS.
- Production operations setup: PENDING MANUAL ACTION.
- Production traffic approval: NOT GRANTED by this review.
