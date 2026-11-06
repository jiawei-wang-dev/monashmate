# Campus operations runbook

## API not ready

Read `/healthz` first, then `/readyz`. Check failed bounded readiness entries in
this order: MySQL ping/schema, Redis ping and stream group, Elasticsearch Campus
index, parser executable/worker, auth secret, and provider configuration. A
healthy process with `legacy_ready=true` and `campus_ready=false` must stay on
legacy. Never paste secrets or full prompts into incident logs.

## Index backlog

Compare MySQL outbox pending count, Redis group pending/idle messages, worker
health, retry counters, and DLQ count. Restart the worker only after checking
whether embedding or Elasticsearch is rejecting requests. Pending messages are
recovered by XAUTOCLAIM; do not delete the stream or mark rows processed by
hand. Inspect event/version IDs, not document contents.

## Document stuck pending

Follow its outbox event through relay, embedding batch, Elasticsearch bulk,
fact validation, and activation. Provider timeout, wrong dimensions, partial
embeddings, empty embeddings, or bulk failure must leave the version non-active
and preserve the old active version. Retry the bounded job or correct the
dependency; do not directly update version status.

## Retrieval failure

Check Elasticsearch reachability/index mapping, BM25/dense/rerank timings,
batch Fact Validation, `AsOf`, and authenticated department scope. Never bypass
Fact Validation or broaden scope to restore an answer.

## Agent or HITL failure

Use request/trace/session IDs to follow intent, route, department run, governed
evidence, verification outcome, and Business Trace status. HITL detail is
system-admin only. Approval/rejection is an audit decision and must not mutate
facts, memories, prompts, or candidates. Trace persistence failure is degraded
and should be investigated without converting an otherwise safe answer to 500.

## Retention

Run `campus-retention` in dry-run mode first, then use a small positive batch.
Repeat scheduled batches instead of issuing an unbounded delete. Cancellation
must stop the current invocation; monitor eligible/deleted metrics and database
lock time.

## Backup and restore

Treat MySQL as the authoritative Campus fact store. Back up MySQL with a
transactionally consistent method appropriate to the deployment, retain the
binlog window required by the recovery objective, and test restoration in an
isolated database. Redis Streams and Elasticsearch are derived delivery/search
planes: preserve them when practical, but rebuild them from MySQL and the
transactional outbox instead of treating them as more authoritative than
MySQL. Never restore a test snapshot into production.

After a restore, run migrations idempotently, verify active-version uniqueness
and department scopes, then reconcile outbox, stream and index counts before
allowing Campus traffic. Keep the kill switch in legacy mode until `/readyz`,
frozen contract checks and a small authenticated retrieval smoke test pass.

## Dependency restart and recovery

For MySQL, Redis or Elasticsearch interruption, keep authentication and fact
validation fail-closed. Do not convert a dependency error into an empty success
response. After recovery, verify connectivity and data/index identity before
restarting workers. In Docker Desktop, a container published with a random
host port can receive a different port after restart; rediscover the mapped
port instead of assuming the old endpoint is still valid.

## Provider incident

For 401, 429, timeout or 5xx responses, use the redacted provider error code,
trace ID, model and node latency. Never log Authorization headers, keys, full
prompts or user-sensitive evidence. Keep retries bounded; disable the affected
optional provider or use the documented safe fallback rather than increasing
timeouts without evidence.
