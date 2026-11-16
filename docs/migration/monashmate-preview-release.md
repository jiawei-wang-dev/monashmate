# MonashMate preview release

The backend repository contains the Campus runtime and English preview corpus. The Next.js application is included under `frontend/`. Build from committed revisions with `go build ./cmd/server ./cmd/index-worker` and `npm ci && npm run build`. Set `BACKEND_URL` when building and starting the frontend.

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

Review the versioned `testdata/eval/campus_release_v2.json` fixture against the target corpus before installing it. Its eleven cases cover all seven departments, a follow-up with frozen session context, a cross-department answer, clarification and a denied department request. The context case tests resuming from a saved focus rather than replaying the preceding HTTP turn.

```bash
go run ./cmd/campus-release-suite -file testdata/eval/campus_release_v2.json
# Run only against the intended environment with its WATCHOPS_MYSQL_DSN:
go run ./cmd/campus-release-suite -file testdata/eval/campus_release_v2.json -install
```

In **Quality improvement**, a diagnostic comparison helps investigate one feedback item. The automatic loop can also create drafts and run a small departmental diagnostic. Only **Run formal release regression** can qualify a candidate for approval. It compares both strategies against the complete suite using one run timestamp; candidate expectations must all pass, scope leakage and regressions must be zero, and at least one case must improve. A run where both versions pass every case does not qualify. Approval creates a release review record and does not change live traffic.

Use **Refresh comparison** to check the background run. Jobs are bounded to eight minutes per attempt and persisted in MySQL. The job worker serializes execution across API instances and recovers interrupted attempts. A passing local fixture test does not establish real-model quality or production acceptance.

## Source maintenance

Run `go run ./cmd/campus-source-review -active-mysql -max-age-days 90` with the intended database credentials to list active versions that lack an official source, need an initial review, or are overdue. The audit is read-only. Use the file-based `-check-links` mode separately to check official links. Review the material against the official source before publishing a new version with a real review date; this audit never rewrites or deactivates policies.

## Isolated publication acceptance

Use a separate MySQL test database, ES index, Redis database and stream. Enable `WATCHOPS_CAMPUS_OUTBOX_RELAY_ENABLED` and `WATCHOPS_CAMPUS_INDEX_WORKER_ENABLED` for the worker. Upload a reference as a department administrator, poll `/api/v1/documents/jobs/{job_id}` until completed, then verify the version is active and the matching ES chunks have the expected dimension. A cross-department upload should return HTTP 403.

The publishing integration test exercises claim recovery and redelivery with real MySQL, Redis and Elasticsearch. Its MySQL setup resets Campus tables. Supply a dedicated disposable database.

## English QA

Run `python3 scripts/campus-preview-qa.py 8085` with a test student bearer token in `MONASHMATE_PREVIEW_TOKEN`. The script sends seven unscoped queries, reports route and citation results per case, and measures request latency. Use the same active corpus and provider settings for before/after comparisons.

## Reliability update

The checked-in frontend uses Next.js 16 and React 19. Node 24 is used in the frontend image and CI. Run `npm ci` from `frontend/` after updating the checkout. The Go image uses BuildKit compilation caching and limits build-stage Go concurrency to two to bound memory pressure. Runtime concurrency remains independent of the builder.

Formal release comparisons now enqueue a durable `campus_regression_jobs` record. Apply migration 0011 using the explicit storage release command before starting the new server. Every configured Campus server can poll the queue. A connection-scoped MySQL advisory lock serializes formal jobs across instances. Workers verify lock ownership during execution, recover a running job after a process exit, and stop after three interrupted attempts. A provider or evaluation failure marks the job failed and requires a manual new run. Configuration drift marks the job failed before model work starts.

The candidate detail endpoint returns the latest regression plus the durable job ID, status, attempt count and safe error code. Completion and candidate promotion commit together. Approval rechecks the stored result, candidate version and latest formal run in a transaction. The configured runtime hash must match, including reranker settings and the target index name, and queued or running jobs block approval. Existing reports or runs with an earlier fingerprint require fresh evidence.

Manual feedback classification takes precedence over the initial attribution during automatic clustering. Replay expectation editing supports required answer phrases and forbidden claims, checked independently of verifier status. These lexical assertions supplement human-reviewed outcomes and sources. They do not measure arbitrary semantic correctness.

Chat history retains the existing configured Redis TTL. Storage is capped at 2,000 messages per conversation. The paginated messages endpoint returns up to 100 messages, a cursor, retention duration and the storage cap. The frontend provides an earlier-messages action and displays retention. Unknown dashboard metrics return null and display “Not measured”.

Admission control currently applies per API instance: 10 login attempts per client IP per minute, 20 chat requests per user per minute, two simultaneous chat requests per user and 32 per instance. Saturated requests return HTTP 429 with Retry-After. An ingress quota can coordinate the aggregate across replicas.

### Controlled model evidence

The server reads `WATCHOPS_CAMPUS_MODEL_REPORT` and the CLI accepts `-model-report`. Both apply the same validation. Run `go run ./cmd/campus-model-gates -describe` with the deployment configuration to obtain hashes for `department_llm`, `global_llm`, and `external_reranker`.

A trusted evaluation runner can emit a JSON object containing a `model_gates` array. Each entry includes `gate`, `configuration_sha256`, `suite`, `suite_version`, `dataset_sha256`, `real_provider`, `provider_calls`, `provider_failures`, `total`, `passed`, `scope_violations`, and `completed_at`. Approval requires a matching configuration, a real run, every declared case passed, zero provider failures and zero scope violations. Report files are trusted operator artifacts and must be generated from actual runs. Unit test evidence is never a release artifact. Missing evidence keeps the corresponding gate blocked.

GitHub Actions checks Go formatting, vet, tests, race tests, frontend audit/build, both images, and isolated MySQL/Redis integration tests. CI execution on GitHub requires pushing the workflow commit.

The answer-fact checks use the new immutable `campus-release-v2` suite. Install `testdata/eval/campus_release_v2.json` once for this deployment. Existing v1 cases and runs remain available as historical evidence.

### Local verification for this change

The implementation was checked with `gofmt`, `git diff --check`, `go vet ./...`, and `go test -count=1 ./...`: 1,042 test/subtest pass events and no failures. The normal environment skipped 23 optional tests; these are not reported as passes. Separate disposable MySQL 8.4.13 and Redis 7.4.9 runs passed the migration, learning lifecycle, permission reload, current/historical fact validation, feedback classification, durable job recovery and bounded conversation tests. The two portal integration tests allow two minutes for fresh schema installation plus the complete workflow; application timeouts are unchanged.

Race checks passed for learning, portal, conversation, readiness and HTTP middleware. The durable multi-worker job test also passed with race detection against real MySQL. macOS emitted a non-fatal linker LC_DYSYMTAB warning during race builds. Frontend production build, type checking and npm audit passed with zero reported dependency vulnerabilities. Both final container images built successfully. Temporary API and web containers returned HTTP 200 for `/healthz`, the home page and a JavaScript asset, then were removed. These are startup/static-asset checks rather than a full real-model chat E2E. No external model requests were issued. No real-provider quality gate was promoted by these engineering checks.

Test databases, test credentials and task-owned MySQL/Redis containers were removed. Existing databases, indices, frozen retrieval assets and protected user files were left untouched. This verification does not install migration 0011 or the v2 suite into an existing preview or production environment; use the explicit release procedure above. The GitHub workflow has not run remotely until the local commits are pushed.
