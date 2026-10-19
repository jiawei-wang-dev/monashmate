# Phase 3: Reliable Campus Index Publishing

Phase 3 publishes authoritative Campus chunks from MySQL to a dedicated
Elasticsearch index through a Redis Stream. MySQL remains the source of truth;
Elasticsearch remains a rebuildable search index.

## Process

1. `CommitPendingVersion` commits the document, pending version, chunks, and a
   `campus.document_version.index_requested` outbox event in one MySQL
   transaction.
2. The outbox relay claims eligible rows with `FOR UPDATE SKIP LOCKED`, changes
   them to `processing`, increments `attempts`, and gives the claim a lease by
   moving `available_at` forward.
3. The relay publishes only event and fact identity fields to
   `campus:index:stream`. Chunk content is never copied into the outbox or
   stream message.
4. The index worker uses the `campus-index-workers` consumer group. It loads the
   version and chunks again from MySQL, bulk upserts them using `chunk_id` as
   the Elasticsearch `_id`, validates count and identity, and calls the Phase 1
   activation service.
5. Only a successful or idempotently already-active version is acknowledged.
   The worker then marks the outbox event processed. A crash between ACK and
   the MySQL update is safe because the outbox lease causes a duplicate publish
   and the worker treats the already-active version as success.

## Delivery and recovery

- MySQL-to-Redis delivery is at least once. Duplicate stream entries are
  expected and safe.
- Expired `processing` outbox leases are claimable again.
- Redis pending messages are recovered with `XAUTOCLAIM` after
  `claim_idle_timeout`.
- Relay retries cover Redis publication failures. Worker delivery counts cover
  indexing and activation retries; these are deliberately separate counters.
- A worker task that reaches `max_attempts` is written to
  `campus:index:dead-letter`, its still-pending version is marked failed, and
  the original stream entry is acknowledged.
- Stale jobs are dead-lettered and acknowledged without changing an already
  active, archived, or failed version.

## Elasticsearch

The default index is `monashmate-campus-chunks-v1`. It is separate from the
WatchOps knowledge index. The mapping contains Campus identity, version state,
effective time, expiry, content, and metadata fields. An `embedding` mapping is
reserved, but Phase 3 does not create or index embeddings.

Bulk responses are checked item by item. A version is not activated until both
the version chunk count and every expected chunk ID have been validated with a
refresh-aware index write.

Archived Elasticsearch documents are not deleted on the activation path.
Later retrieval must still run MySQL Fact Validation, which rejects archived,
pending, expired, future-effective, and out-of-scope chunks.

## Running the worker

Enable MySQL and the desired components in configuration, then run:

```text
go run ./cmd/index-worker -config configs/config.json
```

The relay and consumer are independent components in the same process. Either
can be enabled separately. The index worker additionally requires
Elasticsearch. Both use the existing Redis, MySQL, logging, OpenTelemetry, and
Prometheus client infrastructure.

The process handles `SIGINT` and `SIGTERM`, stops new reads through context
cancellation, and uses `campus_publishing.shutdown_timeout` as the bounded
graceful-shutdown window.
