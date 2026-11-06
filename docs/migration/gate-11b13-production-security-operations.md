# Gate 11B.13 Production Security and Operations

## Status

`PHASE 11B.13: PASS`

Production cutover remains unapproved.

## Security review

| Boundary | Result |
| --- | --- |
| Campus authentication and disabled-user reload | PASS |
| Department authorization and scope revocation | PASS |
| JWT/HMAC minimum secret validation | PASS |
| Password hashing and credential errors | PASS |
| SQL parameterization / repository boundaries | PASS |
| Prompt injection treatment | PASS; evidence/memory is untrusted data |
| Evidence trust and citation allowlist | PASS |
| Tool exact allowlist and scoped guard | PASS |
| Provider API-key redaction | PASS |
| External reranker secret echo regression | PASS |
| Structured metadata redaction | PASS |
| CORS | no permissive CORS middleware installed |
| TLS | required at trusted ingress; documented |

The worktree diff and repository files excluding `.env` and the two protected
files were scanned for common bearer/API-key patterns. No real credential was
found. `.env.example`, `configs/config.json`, and
`configs/config.example.json` contain no SiliconFlow key value. External
reranking remains disabled by default.

## Reliability and observability

- HTTP header/read/write/idle/shutdown limits are configuration-bound.
- App shutdown cancels workers and closes owned resources in bounded order.
- Graph timeout, node events, retry budgets, tool limits and cancellation are
  enforced and covered by tests.
- Provider operation metrics record calls, failures, token counts and latency
  by intent/route/synthesis/semantic judge without prompts or credentials.
- Graph traces record request/response/session IDs, node duration, retrieval,
  evidence, citations, outcome and safe error code.
- MySQL, Redis and Elasticsearch interruption/recovery passed the real
  dependency gate.
- Directed security/reliability tests and related race tests passed.

## Operations documentation

Updated:

- `docs/operations/campus-deployment.md`: secret boundary, TLS termination,
  environment isolation, readiness and shutdown checklist.
- `docs/operations/campus-runbook.md`: MySQL-authoritative backup/restore,
  derived-plane recovery, restart verification and provider incident handling.
- Existing release runbook retains legacy → shadow → gray → campus progression
  and kill-switch rollback.

## Remaining operational risks

- TLS certificate automation, ingress policy, backup scheduler and restoration
  drills belong to the deployment platform and are documented but not supplied
  as Kubernetes/IaC in this repository.
- The controlled QA set is small. Runtime monitoring and staged release remain
  mandatory.
- Random Docker host ports can change after restart; production deployments
  should use stable service discovery.

Real model calls: 0. Production data changes: 0. Commit/push: NO/NO.
