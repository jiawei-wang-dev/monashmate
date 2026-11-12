# MonashMate preview release

The backend repository contains the Campus runtime and English preview corpus. The separate frontend repository contains the Next.js application under `web`. Build from committed revisions with `go build ./cmd/server ./cmd/index-worker` and `npm ci && npm run build`. Set `BACKEND_URL` when building and starting the frontend.

## Deploy MySQL and Elasticsearch together

1. Pause document uploads and the old publishing worker. Back up the authoritative MySQL database and retain the old ES index. Record both repository revisions and the deployment configuration.
2. Prepare the replacement ES index with the same mapping and embedding model. Convert legacy department values to their canonical service keys. Compare active MySQL chunk IDs and ES chunk IDs per department. Preserve the original index for rollback.
3. Point both the Campus server and index worker at the replacement index. Start the index worker first for an empty environment so it can create the index and run MySQL migrations. The worker checks for legacy ES keys before applying MySQL migrations. The server in Campus and gray modes also checks ES before applying migrations.
4. Require HTTP 200 from `/readyz` before routing traffic. The `campus_storage_pair` check validates the department migrations, absence of legacy ES keys, and a department-filtered sample of active chunks. The sample supplements the full ID reconciliation in step 2.
5. Validate student chat, historical sessions, department authorization and publication of one controlled document. Use the same MySQL database, ES index, Redis database, stream key and consumer group for the server and publisher.

Roll back by restoring the previous MySQL snapshot, ES index, and server and worker revisions together. Reconcile any writes accepted since the snapshot before restoring traffic.

## Isolated publication acceptance

Use a separate MySQL test database, ES index, Redis database and stream. Enable `WATCHOPS_CAMPUS_OUTBOX_RELAY_ENABLED` and `WATCHOPS_CAMPUS_INDEX_WORKER_ENABLED` for the worker. Upload a reference as a department administrator, poll `/api/v1/documents/jobs/{job_id}` until completed, then verify the version is active and the matching ES chunks have the expected dimension. A cross-department upload should return HTTP 403.

The publishing integration test exercises claim recovery and redelivery with real MySQL, Redis and Elasticsearch. Its MySQL setup resets Campus tables. Supply a dedicated disposable database.

## English QA

Run `python3 scripts/campus-preview-qa.py 8085` with a test student bearer token in `MONASHMATE_PREVIEW_TOKEN`. The script sends seven unscoped queries, reports route and citation results per case, and measures request latency. Use the same active corpus and provider settings for before/after comparisons.
