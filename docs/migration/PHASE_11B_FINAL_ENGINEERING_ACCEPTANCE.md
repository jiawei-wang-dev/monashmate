# Phase 11B Final Engineering Acceptance

## Decision

| Dimension | Status |
| --- | --- |
| Engineering Complete | PASS |
| Real LLM Quality Accepted | PASS for controlled 10-QA set |
| Real Dependency Validated | PASS |
| Production Ready | PASS for deployment-readiness engineering |
| Production Cutover Approved | **NO — human approval required** |

## Acceptance evidence

- Frozen baseline: 7 documents, 25 chunks, 10 QA; parser/chunker versions,
  source SHA-256, content hashes and chunk IDs all PASS.
- Real SiliconFlow Agent: 10/10 answered and verified, 10/10 intent and route,
  10/10 citations, one real tool call successful, scope leakage 0.
- Final real run: 21 requests, 44,121 tokens, average 15.026 s, P95 19.752 s,
  estimated CNY 0.1440432.
- Entire development run: estimated CNY 0.4996206, within CNY 1.00.
- MySQL 8.4.13, Redis 7.4.9 and Elasticsearch 9.2.6 integration/restart
  verification PASS in isolated containers.
- Full gofmt, diff check, vet, test, race and build PASS.
- Secret scan PASS; production data changes 0.
- Frozen manifest, QA, expected terms, source files and production indices were
  not modified.

## Material fixes

- Explicit department routing avoids a redundant LLM call but retains all
  authorization checks.
- SiliconFlow thinking is explicitly disabled through a provider-scoped
  extension; generic OpenAI-compatible behavior is preserved.
- Strict synthesis schema and authoritative wording requirements improve
  structured output and controlled-term fidelity.
- Invalid intent output recovery is restricted to strong campus queries with a
  trusted explicit department.
- Evaluation checks authoritative Document IDs, retrieved Evidence allowlists
  and department scope.
- Structured node usage, latency and failed-result diagnostics are retained.
- Deployment/runbook documentation now covers TLS, secrets, backup/restore,
  restart recovery and provider incidents.

## Known limitations

- Ten controlled QA are meaningful acceptance evidence, not a production SLA.
- Full real-dependency tests must use isolated databases per package or run
  serially because migration tests intentionally reset their database.
- TLS/ingress, backup scheduling and restore drills are platform concerns that
  still require deployment-specific implementation.
- External reranker remains disabled by default.
- Production traffic remains on the existing release policy until human gray
  release/cutover approval.

## Git safety

- Branch/HEAD unchanged.
- Staged files: 0.
- Commit: NO.
- Push: NO.
- Existing dirty worktree preserved.
- Protected untracked files excluded.

Final result: `PHASE 11B.11–11B.14: PASS`.
