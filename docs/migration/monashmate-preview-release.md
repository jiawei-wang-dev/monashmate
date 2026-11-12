# MonashMate preview release

The backend repository contains the Campus runtime and English preview corpus. The separate frontend repository contains the Next.js application under `web`. Build from committed revisions with `go build ./cmd/server ./cmd/index-worker` and `npm ci && npm run build`. Set `BACKEND_URL` when building and starting the frontend.

## Deploy MySQL and Elasticsearch together

1. Pause document uploads and the old publishing worker. Back up the authoritative MySQL database and retain the old ES index. Record both repository revisions and the deployment configuration.
2. Run the explicit storage release commands below. Apply MySQL migrations, then prepare a concrete versioned candidate index and populate it with the compatible projection. Keep the previous index and do not switch an alias.
3. With writes still paused, run the storage command without a write flag. It checks the entire active MySQL corpus against the refreshed Elasticsearch projection, including department, document, version, chunk identity and content hash, and validates the concrete index mapping.
4. Point both the server and worker at the verified pair and require HTTP 200 from `/readyz` before preview traffic. Campus/gray startup checks the MySQL ledger; the worker checks both the ledger and mapping without applying DDL. `/releasez` additionally requires real-model quality evidence and can remain HTTP 503 while preview works.
5. Validate student chat, historical sessions, department authorization and publication of one controlled document. Use the same MySQL database, ES index, Redis database, stream key and consumer group for the server and publisher.

Roll back by restoring the previous MySQL snapshot, ES index, and server and worker revisions together. Reconcile any writes accepted since the snapshot before restoring traffic.

Use the same environment for the release command as for the new deployment. Run the following commands from the repository root after reviewing their target configuration:

```bash
go run ./cmd/campus-storage-release -apply-migrations
go run ./cmd/campus-storage-release -prepare-index
# Populate the candidate index using the publishing/rebuild workflow.
go run ./cmd/campus-storage-release
```

The image also ships the `campus-storage-release` binary. Never use `-prepare-index` against the serving index during a rollout. Set `WATCHOPS_CAMPUS_EMBEDDING_REPORT` to the trusted controlled evaluation artifact for this deployment to let the server assess embedding evidence. Reports for another provider, model, dimension or index do not qualify. The current release endpoint still blocks when the required LLM evaluation evidence is unavailable. A green readiness sample does not substitute for full reconciliation. Pending and archived chunks may coexist in the projection; Fact Validation remains authoritative when answering.

## Strategy release regression

Review the versioned `testdata/eval/campus_release_v1.json` fixture against the target corpus before installing it. Its eleven cases cover all seven departments, a follow-up with frozen session context, a cross-department answer, clarification and a denied department request. The context case tests resuming from a saved focus rather than replaying the preceding HTTP turn.

```bash
go run ./cmd/campus-release-suite -file testdata/eval/campus_release_v1.json
# Run only against the intended environment with its WATCHOPS_MYSQL_DSN:
go run ./cmd/campus-release-suite -file testdata/eval/campus_release_v1.json -install
```

In **Quality improvement**, a diagnostic comparison helps investigate one feedback item. The automatic loop can also create drafts and run a small departmental diagnostic. Only **Run formal release regression** can qualify a candidate for approval. It compares both strategies against the complete suite using one run timestamp; candidate expectations must all pass, scope leakage and regressions must be zero, and at least one case must improve. A run where both versions pass every case does not qualify. Approval creates a release review record and does not change live traffic.

Use **Refresh comparison** to check the background run. Jobs are bounded to eight minutes per server and interrupted jobs can be run again. This job is not a durable distributed job queue; run admin evaluations from a single active preview server. A passing local fixture test does not establish real-model quality or production acceptance.

## Source maintenance

Run `go run ./cmd/campus-source-review -active-mysql -max-age-days 90` with the intended database credentials to list active versions that lack an official source, need an initial review, or are overdue. The audit is read-only. Use the file-based `-check-links` mode separately to check official links. Review the material against the official source before publishing a new version with a real review date; this audit never rewrites or deactivates policies.

## Isolated publication acceptance

Use a separate MySQL test database, ES index, Redis database and stream. Enable `WATCHOPS_CAMPUS_OUTBOX_RELAY_ENABLED` and `WATCHOPS_CAMPUS_INDEX_WORKER_ENABLED` for the worker. Upload a reference as a department administrator, poll `/api/v1/documents/jobs/{job_id}` until completed, then verify the version is active and the matching ES chunks have the expected dimension. A cross-department upload should return HTTP 403.

The publishing integration test exercises claim recovery and redelivery with real MySQL, Redis and Elasticsearch. Its MySQL setup resets Campus tables. Supply a dedicated disposable database.

## English QA

Run `python3 scripts/campus-preview-qa.py 8085` with a test student bearer token in `MONASHMATE_PREVIEW_TOKEN`. The script sends seven unscoped queries, reports route and citation results per case, and measures request latency. Use the same active corpus and provider settings for before/after comparisons.
