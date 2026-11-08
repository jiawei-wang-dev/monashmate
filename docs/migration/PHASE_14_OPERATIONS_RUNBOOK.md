# Phase 14 Operations Runbook

## Deployment

1. Confirm the approved Git commit, image digest, SBOM, vulnerability result,
   change ticket, rollback owner, and maintenance window.
2. Provision private MySQL, Redis, Elasticsearch, telemetry, and backup
   services. Do not expose datastore ports publicly.
3. Resolve secrets through workload identity and the approved secret manager.
   Never place values in images, source files, command history, or tickets.
4. Run migrations as a single controlled job with advisory locking. Back up
   MySQL first and stop on schema mismatch. Do not mark a partially applied
   migration successful.
5. Start MySQL and validate schema/version/FKs, then Redis and its stream
   consumer group, then Elasticsearch and the versioned Campus index.
6. Start the index worker and parser-capable API image. Keep external reranking
   disabled and the Campus kill switch enabled.
7. Validate `/healthz`, `/readyz`, `/metrics`, structured logs, traces, alert
   routing, queue depth, and parser availability.
8. Execute auth, department-scope, document, chat, citation, and failure-mode
   smoke tests without production-destructive writes.
9. Open traffic in approved increments. At each step inspect errors, p95,
   provider failures/tokens, Agent timeouts, Evidence coverage, and backlog.
10. Disable the kill switch only after the human cutover approver accepts all
    evidence. Record the exact time and image digest.

## Incident response

1. Acknowledge the alert, assign incident commander and scribe, and preserve
   logs/traces/metrics without copying secrets or raw user content.
2. Determine scope: API, auth, Agent/provider, retrieval/index, MySQL, Redis,
   parser, or ingress. Check `/healthz` separately from `/readyz`.
3. Protect data first: enable the kill switch or stop writes/workers when
   integrity is uncertain. Do not repeatedly retry provider 401/402/429 errors.
4. Mitigate with traffic reduction, provider disablement/fallback, worker
   pause, credential rotation, or application rollback as appropriate.
5. For data corruption, follow Database Recovery below; an application image
   rollback alone is insufficient.
6. Communicate impact and update cadence. After recovery, confirm scope
   isolation, Evidence integrity, department permissions, and queues before
   closing.

## Database recovery

1. Select a recovery timestamp and immutable backup; verify checksum and key
   availability in a separate recovery environment.
2. Restore MySQL full backup, then replay only reviewed binlogs to the target
   timestamp. Verify migrations and domain invariants before any application
   connects.
3. Restore Redis AOF/RDB and validate session TTLs, stream entries, pending
   entries, and consumer groups. Prefer losing reconstructible session state to
   replaying unsafe stream work.
4. Restore Elasticsearch snapshot mapping and alias, or rebuild from active
   MySQL facts. MySQL remains the source of truth.
5. Compare document/version/chunk counts and IDs, run Fact Validation and the
   frozen retrieval verification, then resume workers before API traffic.

## Rollback

### Application rollback

Deploy the previously approved image digest, keep the same compatible schema,
enable the kill switch, and repeat health/readiness/smoke checks. Do not use an
unversioned tag.

### Database rollback

Do not run reverse DDL on an irreversible migration. Prefer a forward-fix
migration. If data recovery is required, stop writes and restore to an isolated
database, validate, then perform an approved endpoint cutover. Document the
accepted RPO loss.

### Search and stream rollback

Switch only to a previously validated versioned index alias after confirming
mapping/model/input-version compatibility. Pause consumers before changing
stream recovery positions. Never delete the current index or stream as a
rollback shortcut.

## Escalation and manual prerequisites

Production DNS/TLS, ingress/WAF, secret manager, alert receivers/on-call
schedule, backup object storage and encryption, vulnerability exception
process, RPO/RTO approval, and traffic cutover all require named human owners.
Absence of any one keeps Production Operations or Cutover in PENDING state.
