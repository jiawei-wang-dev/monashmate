# Phase 12 Final Git and Release Review

## Executive summary

- Execution date: 2026-11-07 (Australia/Melbourne)
- Repository: `/Users/wangjiawei/Desktop/行政助手Agent/WatchOps-Lite`
- Branch: `migration/monashmate-go`
- Original HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- Pre-report HEAD: `f75e7fd6b2196458dd9a73ad84c3502e3cfcc958`
- Final HEAD: the independent `docs: add Phase 12 final release review` commit containing this report; its hash is recorded by the final Git acceptance output because a commit cannot embed its own hash.
- Scope: Git history normalization and release review only. No push, tag, deployment, traffic cutover, production data write, or real-model request was performed.

Engineering regression and Git normalization passed. Release review completed with one blocking compatibility risk: the frozen parser baseline reproduces with the approved `pypdf 6.19.0` environment, while the committed runtime lock remains `pypdf 6.1.1`; that locked environment produces a chunk content-hash mismatch. Production cutover is therefore not approved by this review.

## Workspace protection and audit

The initial audit found 48 tracked modifications, 45 untracked entries, no staged entries, no deletions, and no merge conflicts. A repository-external evidence snapshot was created at:

`/tmp/watchops-phase12-baseline-20261106T192818Z.txt`

Its SHA-256 is `d11d01625e98c8cef60c58a03d6ee3f3b2e8a9b79bc3a7e162368e25e8abaeee`.

Two pre-existing protected untracked files were identified by exact path and excluded from every read, scan, stage, and commit operation. They remain untracked. Their names are intentionally not reproduced in this report, in accordance with the Phase 12 protection requirement.

The only generated local artifact was a Python bytecode cache created by the compile check. Its single generated file and empty directory were removed immediately; no historical artifact was deleted.

## Commit inventory

### `1c1dbf7cd455f283d01806c62f88866197c2f57d` — `feat(agent): integrate governed campus agent workflow`

37 files, 2,885 insertions, 109 deletions. This commit adds governed SiliconFlow-compatible LLM/embedding/reranker providers, intent confidence and routing policy, department tool validation, authoritative evidence verification, synthesis, provider error redaction, and the associated unit/contract tests.

Files:

- `.env.example`, `configs/config.example.json`, `configs/config.json`
- `internal/bootstrap/agent.go`
- `internal/config/config.go`, `internal/config/config_test.go`, `internal/config/llm_siliconflow_test.go`
- `internal/llm/errors.go`, `internal/llm/mock.go`, `internal/llm/provider.go`, `internal/llm/provider_test.go`, `internal/llm/siliconflow_integration_test.go`
- `internal/campus/department/runner.go`, `internal/campus/department/tools.go`, `internal/campus/department/tool_validation_test.go`
- `internal/campus/evidence/processor.go`, `internal/campus/evidence/processor_test.go`
- `internal/campus/graph/deterministic.go`, `internal/campus/graph/graph.go`, `internal/campus/graph/graph_test.go`, `internal/campus/graph/intent.go`, `internal/campus/graph/intent_routing.go`, `internal/campus/graph/intent_routing_test.go`, `internal/campus/graph/model.go`, `internal/campus/graph/route.go`, `internal/campus/graph/synthesis.go`, `internal/campus/graph/synthesis_test.go`, `internal/campus/graph/frozen_qa_e2e_test.go`
- `internal/campus/provider/models.go`, `internal/campus/provider/models_test.go`, `internal/campus/provider/synthesis_test.go`
- `internal/retrieval/embedding/openai.go`, `internal/retrieval/embedding/openai_test.go`
- `internal/retrieval/rerank/external.go`, `internal/retrieval/rerank/external_test.go`, `internal/retrieval/rerank/external_security_test.go`, `internal/retrieval/rerank/siliconflow_integration_test.go`

Targeted validation passed for config, LLM, embedding, rerank, department, evidence, graph, provider, and bootstrap packages.

### `40cbd5de98892ab2da3c733a63f8d21a39009709` — `feat(api): add HITL and production safeguards`

27 files, 1,104 insertions, 49 deletions. This commit adds the authenticated Campus chat/HITL transport and persistence path, bounded request/payload handling, MySQL idle-pool control, readiness separation, schema migration 0007, container build units, and deployment-safe environment wiring.

Files:

- `.dockerignore`, `Dockerfile`, `docker-compose.yml`
- `cmd/campus-retention/main.go`, `cmd/campus-retrieval-eval/main.go`, `cmd/index-worker/main.go`
- `internal/bootstrap/app.go`
- `internal/campus/learning/hitl.go`, `internal/campus/learning/hitl_mysql.go`, `internal/campus/learning/hitl_test.go`, `internal/campus/learning/model.go`, `internal/campus/learning/service.go`, `internal/campus/learning/service_test.go`
- `internal/campus/readiness/readiness.go`, `internal/campus/readiness/readiness_test.go`
- `internal/campus/release/policy_test.go`
- `internal/platform/mysql/client.go`, `internal/platform/mysql/client_test.go`
- `internal/transport/http/handler/campus_chat.go`, `internal/transport/http/handler/campus_chat_test.go`, `internal/transport/http/handler/campus_document.go`, `internal/transport/http/handler/campus_document_test.go`, `internal/transport/http/handler/campus_learning.go`, `internal/transport/http/router.go`
- `migrations/mysql/0007_campus_hardening.up.sql`, `migrations/mysql/runner_test.go`
- `workers/parser-python/requirements.txt`

Targeted Go tests, Python syntax compilation, and `docker compose config --quiet` with non-secret placeholders passed.

### `21d4a6611fa8371000b0859f428144cdeffd6672` — `test: add real dependency and quality acceptance coverage`

6 files, 985 insertions, 3 deletions. This commit preserves opt-in real dependency/model acceptance coverage without enabling external calls in ordinary test runs.

Files:

- `internal/campus/ingestion/pipeline_integration_test.go`
- `internal/campus/ingestion/real_llm_e2e_integration_test.go`
- `internal/campus/ingestion/reranker_quality_integration_test.go`
- `internal/campus/learning/readiness_integration_test.go`
- `internal/campus/publishing/pipeline_integration_test.go`
- `internal/campus/retrieval/reranker_baseline_integration_test.go`

Targeted ingestion, learning, publishing, and Campus retrieval tests passed with real-provider opt-ins disabled.

### `f75e7fd6b2196458dd9a73ad84c3502e3cfcc958` — `docs: add engineering and release documentation`

27 files, 3,201 insertions, 47 deletions. This commit records the Phase 11A/11B controlled evaluations, acceptance evidence, deployment guidance, operations runbook, release/rollback procedure, and historical limitations. Historical results were not rewritten.

Files:

- `docs/migration/PHASE_11B_FINAL_ENGINEERING_ACCEPTANCE.md`
- `docs/migration/PHASE_11B_FINAL_ENGINEERING_AND_GIT_REVIEW.md`
- `docs/migration/PHASE_11B_FINAL_PRODUCTION_READINESS.md`
- `docs/migration/gate-11a6-embedding-quality-review.md`
- `docs/migration/gate-11a6-expanded-evaluation.md`
- `docs/migration/gate-11a6-post-parser-retrieval-evaluation.md`
- `docs/migration/gate-11a6-retrieval-evaluation.md`
- `docs/migration/gate-11b1-siliconflow-reranker.md`
- `docs/migration/gate-11b2-reranker-quality-evaluation.md`
- `docs/migration/gate-11b3-agent-llm-provider.md`
- `docs/migration/gate-11b4-intent-recognition.md`
- `docs/migration/gate-11b5-answer-synthesis.md`
- `docs/migration/gate-11b6-evidence-verification.md`
- `docs/migration/gate-11b7-tool-calling.md`
- `docs/migration/gate-11b8-agent-execution-loop.md`
- `docs/migration/gate-11b9-agent-evaluation.md`
- `docs/migration/gate-11b10-production-readiness.md`
- `docs/migration/gate-11b11-real-llm-acceptance.md`
- `docs/migration/gate-11b11-real-llm-evaluation.md`
- `docs/migration/gate-11b12-real-dependency-reliability.md`
- `docs/migration/gate-11b13-production-security-operations.md`
- `docs/migration/phase-11a-compatibility-matrix.md`
- `docs/migration/phase-11a-production-readiness.md`
- `docs/migration/phase-11b-parser-environment.md`
- `docs/operations/campus-deployment.md`
- `docs/operations/campus-release-runbook.md`
- `docs/operations/campus-runbook.md`

The staged documentation passed whitespace and secret-shaped value checks.

### Final documentation commit

`docs: add Phase 12 final release review` contains only this report. Its exact hash is emitted by Phase 12.7 final Git acceptance and the user-facing completion report.

## Final regression performed in Phase 12

| Validation | Result |
| --- | --- |
| `gofmt -l .` | PASS, no files listed |
| `git diff --check` | PASS |
| `go vet ./...` | PASS |
| `go test -count=1 ./...` | PASS |
| `go test -count=1 -race ./...` | PASS, no data race |
| `go build ./...` | PASS |
| Python worker `py_compile` | PASS |
| Docker Compose static render | PASS with non-secret placeholders |

The race build emitted the known non-fatal macOS `LC_DYSYMTAB` linker warning. The command exited zero and reported no data race. Tests requiring explicit real-provider or real-database opt-in did not issue external calls and are not claimed as fresh real-dependency PASS results.

## Secret scan

The audit covered tracked additions, staged diffs, non-protected new files, deployment configuration, `.env.example`, private-key markers, bearer tokens, provider-key shapes, and password-like literals.

Result: PASS. No real API key, access token, private key, certificate, production password, or `.env` file was staged or committed. `.env.example` contains empty values or environment-variable names only. Historical reports contain local reproducibility paths; these are not credentials.

## Frozen and retrieval baseline

No file under `docs/migration/baselines` or `testdata/eval` changed between the original HEAD and the pre-report HEAD.

The approved parser environment `/tmp/watchops-phase11b-parser-venv-pypdf6190/bin/python` reports `pypdf 6.19.0`. A fresh Phase 12 verification produced:

- Documents: 7/7
- Chunks: 25/25
- QA: 10/10
- Parser version: PASS
- Chunker version: PASS
- Content hash: PASS
- Chunk ID stability: PASS
- Document SHA-256: PASS
- Expected terms: PASS
- Baseline reproducibility: PASS

The retrieval configuration remains BGE-M3, 1024 dimensions, hybrid BM25+dense retrieval, BM25 TopK 20, dense TopK 20, fusion TopK 30, rerank TopK 20, final TopN 5, and RRF K 60. The Campus release mode remains `legacy` with gray percent 0 and kill switch enabled. The external reranker is not the default provider; the configured default is the rule reranker.

## Architecture and security review

- Agent responsibilities remain separated across intent, route, department execution, governed tools, evidence processing, verification, synthesis, trace, and HITL.
- Tool arguments are bounded and permission checks remain authoritative; reranking cannot expand the candidate set or department scope.
- Evidence and citation validation require authoritative metadata and allowlisted evidence.
- MySQL remains the fact source of truth. Active-only and department-scope validation remain in the retrieval/evidence path.
- Provider failures preserve bounded, redacted diagnostic data and do not expose authorization headers or keys.
- Campus chat and upload endpoints bound body sizes. Server header and timeout limits are configurable.
- JWT/HMAC credentials, provider credentials, MySQL credentials, and Redis credentials are environment-provided. Compose no longer supplies fixed database passwords.
- Campus readiness is separated from legacy readiness; release mode remains legacy and the kill switch takes precedence.
- TLS termination remains an ingress/reverse-proxy responsibility and is not implemented by the Go process.

No architecture regression, scope widening, citation bypass, or default external-reranker enablement was found in the Phase 12 diff.

## Deployment and operational review

Present:

- Multi-stage non-root runtime image.
- Separate API, index-worker, and retention units.
- Health/readiness checks and bounded timeouts.
- Ordered migration 0007 for HITL persistence.
- Environment-only secret injection.
- Legacy-first release and kill-switch rollback guidance.
- Runbooks for readiness, indexing backlog, pending ingestion, retrieval, HITL, retention, provider incidents, backup/restore, and dependency recovery.

Pending before production:

1. Resolve parser dependency reproducibility. The committed `workers/parser-python/requirements.txt` and Docker image use `pypdf 6.1.1`; verification with that environment fails at chunk 0 of the typhoon PDF, while the approved 6.19.0 environment passes. Do not change the manifest to hide this drift. Approve and test a forward dependency change or recreate a baseline only through the controlled baseline process.
2. Provision real secrets through the target secret manager and validate fail-closed startup without printing values.
3. Complete target-environment TLS/ingress, resource limits, monitoring, alerts, ownership, and escalation configuration.
4. Perform an isolated production-shaped backup/restore and rollback drill against approved non-production data.
5. Re-run real MySQL, Redis, Elasticsearch, provider, and controlled model gates in the release-candidate environment. Historical Phase 11 evidence is retained but is not represented as a fresh Phase 12 execution.
6. Obtain explicit human approval for release candidate, traffic progression, production deployment, and any external-reranker enablement.

## Release decision

- Engineering implementation: COMPLETE for the reviewed scope.
- Git commit preparation: COMPLETE after the final report commit.
- Release review: COMPLETE.
- Release candidate readiness: BLOCKED by parser dependency/baseline drift and the pending environment-specific approvals above.
- Production cutover approval: NOT GRANTED.

No push, tag, deployment, alias switch, traffic change, or production data mutation was performed.
