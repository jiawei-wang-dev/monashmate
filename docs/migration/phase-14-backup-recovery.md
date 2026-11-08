# Phase 14 Backup and Recovery

## Proposed objectives

| Data plane | Target RPO | Target RTO | Backup policy |
|---|---:|---:|---|
| MySQL authoritative facts/auth | 5 min | 60 min | daily full + continuous encrypted binlog, 35-day retention |
| Redis session/stream | 5 min | 30 min | AOF every second + hourly RDB, 7-day off-host retention |
| Elasticsearch derived index | 24 h | 4 h | daily snapshot, 14-day retention; MySQL rebuild remains authoritative |

These are proposed objectives pending business-owner and platform approval.

## Isolated recovery drill

The drill used only containers named `watchops-phase14-*`, synthetic values,
and a Phase 14 temporary directory. No production endpoint, existing Docker
volume, or business record was used.

### MySQL 8.4.13

1. Created an isolated source database and a three-row `recovery_probe` table.
2. Took a consistent `mysqldump --single-transaction --routines --triggers`.
3. Copied the dump to a second fresh MySQL container.
4. Restored it and verified `3` rows and ordered payload
   `1:alpha|2:beta|3:gamma`.

Backup elapsed time: 0.08 s. Restore elapsed time: 0.07 s. The dump SHA-256 was
`ff840e935dea7da09b18da839d03a1083c22636c4aca9e50606e7aa7c91c2e50`.
The source reported binary logging enabled, ROW format, and a 30-day binlog
expiry. A point-in-time replay was not executed and remains a pre-cutover drill.

### Redis 7.4.9

1. Wrote a synthetic session key and one stream entry.
2. Forced an RDB snapshot and copied it into a fresh Redis container.
3. Verified session value `synthetic-session` and stream length `1`.

Snapshot copy elapsed time: 0.01 s. Restore-container start elapsed time:
0.07 s. RDB SHA-256 was
`189c9657a323156f4cb951b381ad3a1fe2d7fe8bde70fa9c7ac71151ba297dc3`.
Production must enable both AOF and periodic RDB and test consumer-group state.

### Elasticsearch 9.2.6

1. Created a synthetic index, mapping, document, and alias.
2. Registered an isolated filesystem snapshot repository.
3. Completed a snapshot with one successful shard and no failures.
4. Deleted only the synthetic index, restored the snapshot, and verified the
   document count (`1`), mapping, and alias.

Snapshot elapsed time: 0.11 s. Restore elapsed time: 0.12 s. Because Campus
search is derived, a snapshot may be followed by authoritative MySQL count/ID
validation or a full index rebuild using the frozen retrieval baseline.

## Recovery order and consistency

1. Freeze writes and record the incident time.
2. Restore MySQL to the chosen recovery point; verify migrations, FK checks,
   active-version uniqueness, and authoritative counts.
3. Restore Redis sessions/streams; recreate the consumer group only if its
   state was not recovered, using a reviewed start ID.
4. Restore the Elasticsearch snapshot or rebuild from active MySQL facts.
5. Validate index mapping/model/dimension/input version, counts, IDs, aliases,
   department scope, and the frozen retrieval baseline.
6. Start workers, then API, keep the kill switch enabled, and admit traffic
   gradually after readiness and smoke tests pass.

All drill containers and temporary artifacts were removed. Existing Docker
volumes were not listed for deletion or modified.
