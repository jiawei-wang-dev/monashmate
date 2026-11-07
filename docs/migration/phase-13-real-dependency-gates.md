# Phase 13 Real Dependency Gates

Date: 2026-11-08

## Isolation

Phase 13 created uniquely named, disposable containers with no persistent volumes:

- MySQL `8.4.13`: `watchops-phase13-mysql-20261108`
- Redis `7.4.9`: `watchops-phase13-redis-20261108`
- Elasticsearch `9.2.6`: `watchops-phase13-es-20261108`
- Network: `watchops-phase13-20261108`

Host ports were assigned randomly. Each Go package used a dedicated MySQL database whose name contained `test`; packages ran serially. Redis was flushed between package gates and all Elasticsearch indices used isolated test names. No existing `watchops-lite-*` service, production endpoint, or user volume was used.

## MySQL 8.4.13

| Package | Top-level PASS | SKIP | Result |
| --- | ---: | ---: | --- |
| `migrations/mysql` | 4 | 0 | PASS |
| `internal/campus/fact` | 24 | 0 | PASS |
| `internal/campus/learning` | 17 | 0 | PASS |
| `internal/campus/memory` | 4 | 0 | PASS |

The real migration gate covered clean application, repeat application, legacy-table coexistence, foreign keys, transaction rollback, outbox atomicity, concurrent activation, stale/future/expired activation, batch fact validation, department filtering, user status reload, permission reload, and revoked scope behavior. Package-specific publishing, retrieval, and ingestion databases were validated separately below.

The MySQL container was restarted after writing a Phase 13 marker. The marker remained present after readiness recovery, proving container-local data recovery. Existing integration tests clean their schemas on completion; an initial attempt to inspect their cleaned `schema_migrations` table therefore returned expected `table does not exist` and was replaced by the explicit marker check.

`Fencing Token` is not a schema or runtime feature in this WatchOps-Lite repository. No fencing migration, interface, or test exists here, so this requested check is recorded as NOT APPLICABLE rather than fabricated as PASS.

## Redis 7.4.9

| Package | Top-level PASS | SKIP | Result |
| --- | ---: | ---: | --- |
| `internal/campus/session` | 3 | 0 | PASS |
| `internal/campus/publishing` | included below | 0 | PASS |

The real tests covered session TTL/focus, merge behavior, unavailable Redis handling, Streams consumer groups, pending messages, reclaim, duplicate delivery, idempotency, retry and dead-letter behavior. Redis was restarted, its newly assigned random host port was rediscovered, and the real session package passed again. The first restart check intentionally demonstrated that reusing the stale random port fails closed; the corrected run followed the operations runbook and passed.

## Elasticsearch 9.2.6 and combined pipelines

| Package | Top-level PASS | SKIP | Result |
| --- | ---: | ---: | --- |
| `internal/campus/publishing` | 19 | 0 | PASS |
| `internal/campus/retrieval` | 10 | 0 | PASS |
| `internal/campus/ingestion` | 7 | 2 | PASS with declared provider skips |

Validated behavior includes index creation, v3 mapping, stable chunk IDs, idempotent upsert, partial bulk failure, BM25, dense retrieval, hybrid RRF, MySQL fact validation, department isolation, outbox/stream/index activation, and ingestion of all seven controlled documents through the Docker parser.

A dedicated recovery index and document survived an Elasticsearch restart; the post-restart count was one. The index was then deleted. All integration-created indices used unique names and cleanup handlers.

The two ingestion skips were the explicitly opt-in real reranker quality tests. Deterministic vectors used by integration mechanics are not represented as semantic BGE-M3 quality evidence.

## Provider

Local provider tests passed for request shape, token accounting, cancellation, timeout, connection reset, invalid responses, cross-origin redirect rejection, API-key redaction, BGE-M3 dimension handling, Qwen dimensions compatibility, and reranker fallback. Four real-provider tests remained explicitly skipped during the ordinary local run.

One separately authorized and bounded SiliconFlow chat smoke request was executed:

- Provider: SiliconFlow
- Model: `Qwen/Qwen3.8-27B`
- Requests: 1
- Automatic retries: 0
- Input tokens: 74
- Output tokens: 247
- Total tokens: 321
- Latency: 6.920405 seconds
- Result: PASS

The SiliconFlow price page listed input at CNY 3.00 per million tokens and output at CNY 12.00 per million tokens at review time. Estimated request cost is CNY 0.003186. The key was loaded only into the test process and was never printed or committed.

Fresh real embedding and real external-reranker requests were not repeated. Their current provider mechanics passed locally, previous controlled evidence remains available, and the external reranker remains disabled by default.

## Gate result

- Real MySQL: PASS.
- Real Redis: PASS.
- Real Elasticsearch: PASS.
- Combined ingestion/publishing/retrieval: PASS.
- Bounded real LLM provider smoke: PASS.
- Fresh real embedding quality gate: NOT RE-RUN.
- Fresh external reranker quality gate: NOT RE-RUN; production provider remains disabled.
