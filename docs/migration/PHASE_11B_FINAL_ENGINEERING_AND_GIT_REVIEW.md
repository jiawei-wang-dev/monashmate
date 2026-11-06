# Phase 11B Final Engineering and Git Review

## Status

`PHASE 11B.14: PASS`

Branch `migration/monashmate-go`, HEAD
`cbe275a3611889bccac438dff0b86fb306a14164`. The index is empty; no commit or
push was performed. The two protected untracked files remain excluded.

## Engineering validation

| Gate | Result |
| --- | --- |
| Frozen baseline | PASS: 7 documents / 25 chunks / 10 QA |
| Parser/chunker/hash/chunk ID | PASS |
| `gofmt -l .` | PASS, no output |
| `git diff --check` | PASS |
| `go vet ./...` | PASS |
| `go test -count=1 ./...` | PASS |
| `go test -count=1 -race ./...` | PASS, no race |
| `go build ./...` | PASS |
| Real dependency suites | PASS when isolated and serial |
| Real Agent QA/tool | PASS: 10/10 + 1/1 |
| Secret scan | PASS |

The race linker emitted the known non-fatal macOS `LC_DYSYMTAB` warning.

## Clean-code review

The changes keep provider transport, model adapters, deterministic policy,
authorization, evidence governance and evaluation separate. Explicit routing
removes an unnecessary model call without granting authorization. Recovery
logic is a named deterministic policy with negative tests. Provider statistics
are synchronized and expose aggregates only. No new framework, global mutable
business state, database schema or API contract was introduced by 11B.11–14.

No broad refactor was performed in the already dirty worktree. Large existing
functions in bootstrap and integration harnesses remain follow-up candidates,
but changing their ownership boundaries in this acceptance gate would add
unnecessary risk.

## Change classification and commit preparation

The current worktree contains work from multiple prior phases. Use explicit
file lists or `git add -p`; never use `git add .`.

1. **Embedding foundation** — `.env.example`, `configs/config*.json`,
   `internal/config/config.go`, `internal/config/config_test.go`,
   `internal/retrieval/embedding/*`, retrieval evaluation commands/tests and
   the Gate 11A.6 reports. Suggested message:
   `feat: integrate siliconflow bge-m3 embeddings`.
2. **Reranker foundation/security** — `internal/retrieval/rerank/*`, bootstrap
   rerank wiring/tests, reranker integration/evaluation reports. Suggested:
   `feat: add governed siliconflow reranking`.
3. **Campus Agent LLM and Graph** — `internal/llm/`,
   `internal/campus/provider/*`, graph intent/route/synthesis/verification
   files and tests, bootstrap agent wiring, chat handler/tests. Suggested:
   `feat: integrate governed campus agent llm`.
4. **Tool/evidence governance** — department runner/tools, tool validation,
   evidence processor/tests. Suggested:
   `feat: enforce campus tool and evidence boundaries`.
5. **Learning/HITL and readiness** — campus learning files/tests, readiness,
   release policy and learning HTTP handler/router. Suggested:
   `feat: add campus hitl and release readiness`.
6. **Production hardening** — MySQL pool/client tests, migration 0007 and
   runner tests, document handlers, retention/index commands, Dockerfile,
   compose, `.dockerignore`, publishing tests and production-readiness docs.
   Suggested: `feat: harden campus production runtime`.
7. **Real acceptance harness** — ingestion pipeline and real LLM E2E tests,
   frozen QA E2E tests, 11B.11–14 reports. Suggested:
   `test: add real campus agent acceptance gates`.
8. **Operations documentation** — `docs/operations/` and final compatibility,
   deployment and Git-review reports. Suggested:
   `docs: add campus deployment and recovery runbooks`.

Mixed files (`.env.example`, `configs/config*.json`, `internal/config/*`,
`internal/bootstrap/agent.go`, `internal/bootstrap/app.go`, Graph and ingestion
tests) span multiple phases and require hunk-level staging with a compile/test
check after each commit. Untracked directories should be expanded and reviewed
by explicit path before staging.

## Do not submit

- `.env` and any local credential file.
- The two protected untracked files.
- `/tmp` reports, test databases, container volumes or generated binaries.
- Any real provider response containing user evidence beyond the summarized
  metrics already recorded in the acceptance report.

## Dependencies between commits

Embedding precedes retrieval/reranking. Provider/config precedes Graph wiring.
Graph/tool/evidence precede the real acceptance harness. Migration/runtime
hardening precedes deployment docs. If commits are split differently, run
`go test ./...` after every boundary so no intermediate commit references an
uncommitted type or configuration field.

Production cutover requires separate human approval.
