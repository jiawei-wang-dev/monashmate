# Phase 1: Campus Domain and authoritative Fact Plane

MySQL is the authoritative source for campus facts. Elasticsearch remains a
future search index and Redis remains a future session/stream dependency.

## Domain boundary

The campus model lives in `internal/campus/fact` and does not import or modify
the WatchOps diagnosis, Agent, Retrieval, Evidence, Tool, or Memory domains.
The package defines:

- `Department`: the seven Phase 0 IDs, names, and categories
- `Document`: a logical document without version state
- `DocumentVersion`: one immutable source publication and its lifecycle
- `Chunk`: authoritative text and traceability fields
- `DocumentRelation`: `references`, `supersedes`, and `related`
- `OutboxEvent`: a transactional publication record; no relay is implemented

`DocumentVersion.SupersedesVersionID` is authoritative for the publication
chain. `DocumentRelation` supports `supersedes` as a general relation type, but
Phase 1 does not duplicate activation-chain writes into that table.

Document, version, chunk, relation, and outbox IDs are caller-visible string
identities. `NewStableID` uses cryptographic random bytes when a caller needs a
new ID; no database auto-increment value is exposed as identity.

## Tables

The versioned migrations create:

- `campus_departments`
- `campus_documents`
- `campus_document_versions`
- `campus_chunks`
- `campus_document_relations`
- `campus_outbox_events`

The `campus_` prefix prevents collisions with existing WatchOps tables. The
existing feedback, eval, long-term-memory, and profile schema statements are
still applied unchanged before the migration runner.

Foreign keys and composite foreign keys guarantee:

- document department existence
- version document existence
- chunk department existence
- chunk `(document_id, department_id)` consistency
- chunk `(version_id, document_id)` consistency
- version/document consistency for optional relation endpoints

The database also constrains lifecycle/relation/outbox status values and
effective/expiry and page ranges. A unique `(document_id, source_sha256)` key
prevents duplicate source bytes inside one logical document without banning
the same bytes in another document or department.

## Versioned migration runner

`migrations/mysql` embeds ordered `*.up.sql` files. The runner:

1. obtains a MySQL advisory lock;
2. creates `schema_migrations` when needed;
3. skips recorded versions;
4. executes each idempotent statement in lexical order;
5. records a version only after every statement succeeds.

MySQL implicitly commits DDL, so the runner does not pretend schema changes are
transactional. `CREATE TABLE IF NOT EXISTS`, idempotent seed upserts, the
migration ledger, and the advisory lock make interrupted execution safely
repeatable. No down migration is supplied because Phase 1 must not introduce a
destructive application path.

## Business transaction

`Service.CommitPendingVersion` writes an optional new logical document, a
pending version, all authoritative chunk bodies, and one outbox event through
one `database/sql` transaction. Any chunk or outbox failure rolls the complete
unit back.

Activation uses a separate transaction:

1. lock the logical document row with `SELECT ... FOR UPDATE`;
2. lock and require the target version to be `pending`;
3. require the target to be effective at the activation time and not expired;
4. lock the current active version, if any;
5. require the target's `SupersedesVersionID` to match the current active
   version;
6. archive the current active version;
7. activate the target and commit.

All activation attempts for one document serialize on the document row. A
stale concurrent candidate fails with `ErrConflict`, leaving at most one active
version. A future-effective candidate fails with `ErrVersionNotEffective`; a
candidate whose expiry is at or before the activation time fails with
`ErrVersionExpired`. Both remain pending, and the transaction leaves the
current active version unchanged. Archived and failed versions cannot be
reactivated.

## Batch fact validation

`ValidateChunks` takes chunk IDs plus explicit allowed departments and an
`AsOf` time. The MySQL repository executes one JOIN query and returns a map by
chunk ID so retrieval can restore its original ranking.

The query requires the chunk, document, department, and version to exist; joins
the chunk to the same document/version/department; requires active status;
applies allowed-department scope; and applies inclusive effective / exclusive
expiry time semantics. Missing, pending, archived, failed, future-effective,
expired, or out-of-scope candidates are absent from the result.

## Real MySQL integration test

Set `WATCHOPS_CAMPUS_MYSQL_TEST_DSN` to a dedicated database whose name contains
`test` to run the destructive clean-schema integration test. It verifies clean
migration, repeat application, coexistence with a legacy sentinel table,
transaction rollback on outbox failure, concurrent activation, and real SQL
fact validation. It also checks that rejected future-effective and expired
activations do not archive the current active version. Without this variable,
the test explicitly reports `SKIP`; all domain, service, repository-query, and
race tests still run without MySQL.

## Deliberate exclusions

Phase 1 does not implement Elasticsearch mappings/indexing, Redis Streams or
outbox relay, authentication, HTTP compatibility handlers, document parsing or
chunking, Agent Graph changes, rollback workflow, or physical deletion of
failed/active versions.
