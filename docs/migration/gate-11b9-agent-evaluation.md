# Phase 11B.9 — Frozen Baseline and Mock Agent Evaluation

## Status

`PHASE 11B.9: PASS`

This gate validates frozen parser/retrieval reproducibility and deterministic Agent mechanics. It does not claim real LLM answer quality or production-service integration readiness.

## Parser environment recovery

The frozen baseline was reproduced with an isolated environment outside the repository:

- Python: `/tmp/watchops-phase11b-parser-venv-pypdf6190/bin/python`
- Python: 3.13.5
- pypdf: 6.19.0
- python-docx: 1.2.0
- lxml: 6.1.3

The declared project dependency remains `pypdf==6.1.1`. The historical manifest was generated with pypdf 6.19.0 extraction behavior, so dependency alignment remains a deployment decision rather than an implicit project dependency change. Neither environment nor the frozen manifest was modified in the repository.

## Frozen baseline reproducibility

The real controlled baseline test ran with both `WATCHOPS_CAMPUS_ASSET_ROOT` and `WATCHOPS_CAMPUS_PARSER_PYTHON` configured; it was not skipped.

| Check | Result |
|---|---|
| Documents | 7/7 |
| Chunks | 25/25 |
| QA | 10/10 |
| Source SHA-256 | PASS |
| Parser/worker/normalization versions | PASS |
| Chunker version | PASS |
| ContentHash | PASS |
| Stable Chunk ID | PASS |
| Page and SectionPath structure | PASS |
| Expected Terms | PASS |

The typhoon PDF chunk 0 exactly matched the frozen manifest when parsed with pypdf 6.19.0.

## Stage C routing recovery

The deterministic intent model may infer an additional department from query terms even when the caller explicitly limits `RequestedDepartments`. Authorization and requested-scope checks correctly rejected the additional department, but its model-proposed required coverage previously remained in global graph state. This produced an impossible coverage obligation and an incorrect limited response.

The minimal fix filters coverage requirements after the authorization-checked route is known:

- route-wide requirements remain;
- requirements for every accepted department remain;
- requirements belonging only to rejected departments are removed;
- `Route.Rejected` and its reason remain available for audit;
- Department Scope checks and Evidence Verification are unchanged.

Regression coverage confirms legal multi-department routes retain both requirements and that missing evidence for an accepted department still produces `OutcomeLimited`.

## Frozen QA Mock E2E

All ten original cases from `testdata/eval/real_document_qa.json` ran through the deterministic Global Agent Graph.

| Department | Passed | Total |
|---|---:|---:|
| `dept_zfxy` | 6 | 6 |
| `dept_hqaq` | 4 | 4 |
| Total | 10 | 10 |

Each case verified:

- explicit department scope and accepted route;
- exact rejected department and rejection reason where an extra entity was inferred;
- governed retrieval evidence identity and department ownership;
- stable Document, Version, Chunk and SectionPath metadata;
- PDF page metadata in the controlled evidence fixture;
- Citation-to-Evidence identity, department, document and snippet integrity;
- answered outcome with complete coverage and no scope leakage.

These deterministic evidence records prove graph mechanics and trust-boundary enforcement. They are not measurements of semantic retrieval or real model answer quality.

## Safety and failure-path coverage

Existing package regressions passed for:

- low-confidence clarification;
- parent cancellation and global timeout;
- unauthorized and unrequested department rejection;
- incomplete required evidence and conservative limited response;
- hallucinated or duplicate citation rejection;
- strict and bounded tool arguments;
- tool permission and department scope;
- tool timeout, unknown tool and parent cancellation;
- maximum steps and maximum tool calls;
- repeated tool calls and no-progress termination;
- malformed model output and deterministic fallback;
- prompt-injection evidence remaining untrusted data.

Scope leakage observed in the controlled Mock E2E: `0`.

## Commands and results

| Command | Result |
|---|---|
| `go test -count=1 -v ./internal/campus/graph -run TestFrozenQA` | PASS, 10/10 |
| `go test -count=1 ./internal/campus/graph ./internal/campus/provider` | PASS |
| Related Department/Evidence/Retrieval/Learning/Agent tests | PASS |
| Real controlled baseline package test with asset root and parser environment | PASS, not skipped |
| `WATCHOPS_CAMPUS_PARSER_PYTHON=... go test -count=1 ./...` with controlled asset root | PASS |
| `gofmt -l .` | PASS, no output |
| `git diff --check` | PASS |

## 2026-11-06 Revalidation

The recovery sequence was rerun from HEAD `cbe275a3611889bccac438dff0b86fb306a14164` without changing the frozen inputs or contacting an external model provider:

- `TestFrozenQAMockRuntimeE2E`: 10/10 PASS (`dept_zfxy` 6/6, `dept_hqaq` 4/4).
- Exact rejected department IDs and `principal_scope_denied` / `requested_scope_denied` reasons were retained and validated.
- Accepted routes, coverage, governed evidence metadata, citation identity and final `OutcomeAnswered` were validated for every case.
- `campus-baseline-verify`: 7/7 documents, 25/25 chunks and 10/10 QA; every version, hash, stable ID and expected-term check passed.
- Department, Retrieval, Evidence and Graph directed packages passed.
- `go test -count=1 ./...` passed with real-provider opt-in flags disabled.

Repository-external workspace snapshot: `/tmp/watchops-phase11b9-phase11b10-baseline-20261106T162417.txt` (`SHA-256 f5d9653d53783007d65d0496a3a29db96bbd391c37ea9c8da6a524afb4a5c343`). The snapshot excludes the contents and hashes of the two protected untracked files.

## Skipped external integrations

The full Go suite contains opt-in integration tests. The following were not promoted as passes because no dedicated endpoints or credentials were supplied:

- real MySQL integration cases;
- real Redis integration cases;
- real Elasticsearch indexing/retrieval cases;
- SiliconFlow embedding and reranker calls;
- real Department or Global LLM calls.

No production service was contacted and no model API request was made.

## Git and side effects

- Branch: `migration/monashmate-go`
- Baseline HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- Staged files: 0
- Commit: no
- Push: no
- Production MySQL/Redis/Elasticsearch changes: 0
- Real LLM requests: 0
- Embedding requests: 0
- Reranker requests: 0

Historical uncommitted work and the protected files were preserved.

## Decision

The frozen baseline and deterministic Agent E2E gate pass. Real LLM quality, real provider behavior, and dedicated production-like service integration remain pending their separately authorized gates.

## Final Gate Revalidation — 2026-11-06

- `campus-baseline-verify`: PASS (7/7 documents, 25/25 chunks, 10/10 QA)
- Parser version, chunker version, content hashes, stable chunk IDs, source SHA-256 values and expected terms: PASS
- `go test -count=1 -v ./internal/campus/graph -run TestFrozenQA`: PASS (10/10)
- `go test -count=1 ./...`: PASS
- Scope leakage in the controlled Mock E2E: 0
- Real LLM quality: PENDING (no real provider request was authorized or made)
- Branch: `migration/monashmate-go`
- HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- Staged files: 0
