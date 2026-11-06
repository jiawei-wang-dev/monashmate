# Gate 11B.12 Real Dependency Reliability

## Status

`PHASE 11B.12: PASS`

## Environment

An isolated Docker network, three isolated volumes and dedicated containers
were used. Existing user containers and volumes were not changed.

- MySQL: `mysql:8.4.13`, database `watchops_phase11b_test`
- Redis: `redis:7.4.9-alpine`
- Elasticsearch: `9.2.6`, security disabled only in the isolated test node
- Test indices and Redis keys used test-specific names
- Real model API calls during this phase: 0

## Real integration results

The following packages were executed serially with real dependency endpoints:

- `migrations/mysql`: fresh/repeat migration, schema, foreign keys, auth reload,
  transaction rollback, outbox atomicity and concurrent activation PASS.
- `internal/campus/fact`: repository and historical validation PASS.
- `internal/campus/session`: TTL, owner isolation, optimistic version conflict,
  concurrent merge, corrupt value, clear and unavailable Redis PASS.
- `internal/campus/publishing`: outbox/stream/index pipeline, duplicate delivery,
  pending reclaim, worker restart, idempotent ES mapping/upsert PASS.
- `internal/campus/retrieval`: BM25, deterministic dense test vector, hybrid RRF,
  scope and fact validation against real MySQL/Elasticsearch PASS.
- `internal/campus/memory`, `learning`, and `ingestion`: PASS.

## Fault injection

| Scenario | Result |
| --- | --- |
| MySQL stopped | connection failure detected; no false success |
| MySQL restarted | probe row preserved; integration package passed again |
| Redis stopped | connection failure detected; no auth/session bypass |
| Redis restarted | probe value preserved; session/publishing passed again |
| Elasticsearch stopped | endpoint failure detected |
| Elasticsearch restarted | probe document preserved; publishing/retrieval passed again |
| Provider timeout/cancel | local provider and Graph tests PASS |
| Context cancellation | Graph/publisher tests PASS |
| Concurrent activation/writes | PASS |
| Worker graceful shutdown | PASS |

Docker Desktop reassigned the randomly published Elasticsearch host port after
restart. The first recovery probe therefore reached the old port and failed.
Rediscovering the port from container metadata showed Elasticsearch healthy,
with the probe index intact. This was environment endpoint drift, not data
loss. Operations documentation now calls out this behavior.

## Cleanup and data preservation

- MySQL probe table removed: verified absent.
- Redis probe key removed: verified absent.
- Elasticsearch probe index removed: verified HTTP 404.
- Production MySQL/Redis/Elasticsearch writes: 0.
- No existing index, alias, container or volume was deleted.

## Test isolation limitation

Running all Go packages in parallel while injecting one shared MySQL test DSN
is unsafe because the migration integration test intentionally resets the test
schema while the ingestion integration test uses it. That combined invocation
failed with `campus fact not found`. Real dependency packages therefore run
serially; the normal full repository suite runs without external DSNs. Both
separated gates pass. CI should provision a database per integration package
before enabling parallel real-dependency execution.

Commit/push: NO/NO.
