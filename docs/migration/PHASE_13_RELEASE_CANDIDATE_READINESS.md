# Phase 13 Release Candidate Readiness

Date: 2026-11-08 (Australia/Melbourne)

## Executive summary

Phase 13 closed the parser dependency blocker identified in Phase 12. The production parser base now uses the exact approved tuple of Python 3.13.5, pypdf 6.19.0, python-docx 1.2.0, and lxml 6.1.3. A real Docker parser image reproduced all seven controlled documents, 25 chunks, and 10 QA cases without changing the frozen manifest, source assets, normalization, or chunker.

Fresh isolated MySQL 8.4.13, Redis 7.4.9, and Elasticsearch 9.2.6 gates passed. Full Go regression, race, vet, build, Python compilation, Compose rendering, and secret scanning passed. One bounded real SiliconFlow Qwen3.8-27B smoke request passed.

The engineering release candidate is ready. Production operations and traffic cutover are not approved: secrets, TLS/ingress, monitoring/alert ownership, backup/restore drill, capacity policy, and the target-environment release approval remain manual actions.

## Git baseline and commits

- Repository: `/Users/wangjiawei/Desktop/行政助手Agent/WatchOps-Lite`
- Branch: `migration/monashmate-go`
- Original Phase 13 HEAD: `8549925068c28b01be130ecc4ba01572a3cc3302`
- Pre-report HEAD: `353d4e7`
- Final HEAD: the independent `docs: add Phase 13 release candidate review` commit containing this report; its hash is emitted by the final acceptance output because a commit cannot embed its own hash.

Phase 13 commits:

1. `094bcfa` — `fix(parser): align PDF dependency with frozen baseline`
   - `Dockerfile`
   - `workers/parser-python/requirements.txt`
   - `internal/campus/document/parser/dependency_lock_test.go`
2. `353d4e7` — `docs: add Phase 13 release gate evidence`
   - `docs/migration/phase-13-parser-dependency-alignment.md`
   - `docs/migration/phase-13-real-dependency-gates.md`
   - `docs/migration/phase-13-deployment-security-review.md`
3. Final documentation commit — this report only.

No Phase 12 commit was amended or rewritten. No push or tag was performed.

## Parser dependency change

| Component | Before | Release candidate |
| --- | --- | --- |
| Python image | `python:3.12-slim-bookworm` | `python:3.13.5-slim-bookworm` |
| pypdf | `6.1.1` | `6.19.0` |
| python-docx | `1.2.0` | `1.2.0` |
| lxml | `6.1.3` | `6.1.3` |
| PDF strategy | `pdf-layout-reflow-v2` | unchanged |
| Worker strategy | `campus-python-worker-v2` | unchanged |

The Dockerfile exposes a Python-only `parser-gate` target and a final production `runtime` target that inherits the identical `parser-runtime` base. The exact dependency regression test prevents silent changes to the approved tuple.

## Docker parser build and frozen baseline

- Base image digest: `sha256:4c2cf9917bd1cbacc5e9b07320025bdb7cdf2df7b0ceaccb55e9dd7e30987419`
- Parser gate image ID: `sha256:ff0c5c2e48625ce65440bdfdef867a406cb023e8ea0d5f635976f0abcf2a2cdf`
- Runtime user: `watchops`
- Worker compile inside container: PASS
- Worker startup/real parse: PASS

Frozen baseline result:

| Check | Result |
| --- | --- |
| Documents | 7/7 PASS |
| Chunks | 25/25 PASS |
| QA | 10/10 PASS |
| Source SHA-256 | PASS |
| Content Hash | PASS |
| Chunk ID Stability | PASS |
| Expected Terms | PASS |
| Parser Version | PASS |
| Chunker Version | PASS |

The previously failing typhoon PDF now matches its frozen chunk hash and preserves `涉水拍照`.

Docker Hub was unavailable during the first attempts. The same exact Python Official Image tag was obtained through public ECR and built offline. The production Go-image target was not rebuilt in Docker because the Go base-image download also timed out; `go build ./...` passed locally, and the required Docker Parser Build passed. The final production image build must be repeated in release CI with registry access before deployment.

## Real dependency results

### MySQL 8.4.13 — PASS

Fresh migration, repeat migration, legacy coexistence, foreign keys, document/chunk/outbox atomicity, rollback, concurrent activation, stale/future/expired activation rejection, batch validation, department scope, user status reload, permission reload, revoked scope, learning, HITL, retention, and memory persistence passed against dedicated test databases.

MySQL restart recovery preserved an explicit Phase 13 marker. `Fencing Token` is absent from this repository and is recorded as NOT APPLICABLE, not PASS.

### Redis 7.4.9 — PASS

Session TTL/focus, unavailable handling, Stream groups, pending, reclaim, duplicate delivery, idempotency, retries, dead-letter behavior, restart, port rediscovery, and recovery passed.

### Elasticsearch 9.2.6 — PASS

Index creation, mapping, stable IDs, idempotent upsert, bulk failure, BM25, dense retrieval, Hybrid+RRF, department/fact validation, index restart, retained test document, and cleanup passed.

### Combined pipeline — PASS

All seven controlled documents passed through the real Docker parser, MySQL transaction/outbox, Redis Stream, Elasticsearch indexing, activation, and retrieval pipeline. Real BGE-M3 and external-reranker quality calls were not repeated; deterministic vectors in this integration gate are mechanical test doubles and are not represented as semantic quality evidence.

## Provider validation

Local tests passed for configuration, timeout, cancellation, invalid responses, token accounting, BGE-M3 dimensions, Qwen dimension support, redirect rejection, API-key redaction, and fallback behavior.

One real request was executed:

- Provider: SiliconFlow
- Model: `Qwen/Qwen3.8-27B`
- Requests: 1; retries: 0
- Input tokens: 74
- Output tokens: 247
- Total tokens: 321
- Latency: 6.920405 seconds
- Result: PASS
- Estimated cost: CNY 0.003186 using the reviewed CNY 3/M input and CNY 12/M output rates

The API key was reported only as present, injected into one process, and never printed or committed. External reranking remains disabled by default.

## Full regression

| Command | Exit | Result |
| --- | ---: | --- |
| `gofmt -l .` | 0 | PASS, no files listed |
| `git diff --check` | 0 | PASS |
| `go vet ./...` | 0 | PASS |
| `go test -count=1 ./...` | 0 | PASS |
| `go test -count=1 -race ./...` | 0 | PASS, no data race |
| `go build ./...` | 0 | PASS |
| Python worker compile | 0 | PASS |
| `docker compose config --quiet` | 0 | PASS with placeholders |
| Docker parser build | 0 | PASS |
| Docker frozen baseline verify | 0 | PASS |
| Refined tracked secret scan | 0 | PASS |

The race command emitted the known macOS `LC_DYSYMTAB` linker warning and exited zero without a data-race report. Ordinary full tests did not opt into external providers.

## Security and deployment review

PASS:

- Environment-only credentials and fail-closed release validation.
- JWT/HMAC auth, current database-backed scope reload, and Redis sessions.
- API-key redaction and bounded provider diagnostics.
- Request/upload/header/time limits.
- Department scope, MySQL fact validation, tool permissions, evidence validation, and citation allowlists.
- Legacy default, gray zero, kill switch enabled, and rule reranker default.
- Non-root parser/runtime base and exact dependency pins.
- Deployment, operations, backup/restore, incident, and rollback runbooks.

PENDING MANUAL ACTION:

- Production secret-manager provisioning and rotation test.
- TLS certificates, trusted ingress, network policy, and forwarded-header policy.
- Production resource sizing, autoscaling, dashboards, alerts, paging, and on-call ownership.
- Production-shaped backup/restore and rollback drill with approved non-production data.
- Release CI build of the complete final production image and registry publication.
- Target-environment capacity and real dependency verification.
- Release candidate approval and staged traffic authorization.

## Rollback summary

1. Enable the kill switch and return effective mode to legacy.
2. Roll back to the prior immutable application image without rewriting Git history.
3. Retain forward-compatible migration 0007; do not automatically drop HITL evidence.
4. Recover Redis via bounded reclaim/idempotency rather than deleting streams.
5. Rebuild versioned Elasticsearch indices from MySQL/outbox and validate before alias changes.
6. Roll back parser only to an image tied to a verified manifest. Never combine pypdf 6.1.1 with the current frozen manifest.

## Cleanup and workspace preservation

All Phase 13 containers, network, parser image tags, and temporary launcher were removed. No existing container or Docker volume was modified. Repository-external audit logs and the Phase 13 baseline snapshot remain under `/tmp` for review.

The two protected pre-existing untracked files remain untouched. No real secret was staged or committed.

## Final status

- PARSER DEPENDENCY ALIGNMENT: PASS
- DOCKER REPRODUCIBILITY: PASS
- FROZEN BASELINE: PASS
- REAL MYSQL: PASS
- REAL REDIS: PASS
- REAL ELASTICSEARCH: PASS
- PROVIDER: PASS for local controls and one bounded real LLM smoke; embedding/reranker quality not re-run
- FULL REGRESSION: PASS
- SECURITY REVIEW: PASS
- DEPLOYMENT READINESS: ENGINEERING PASS; MANUAL PRODUCTION ACTIONS PENDING
- RELEASE CANDIDATE READINESS: PASS
- PRODUCTION CUTOVER APPROVAL: NOT GRANTED

Therefore:

- ENGINEERING COMPLETE: YES
- RELEASE CANDIDATE READY: YES
- PRODUCTION OPERATIONS READY: NO, pending manual actions
- PRODUCTION CUTOVER APPROVED: NO
