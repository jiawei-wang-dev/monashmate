# Phase 11B.1: SiliconFlow Reranker Integration

## Executive summary

Phase 11B.1 reused the existing `rerank.Reranker`, rule-based fallback, and
`CompositeReranker` instead of introducing a second provider hierarchy. The
current HEAD already contained the SiliconFlow-compatible HTTP provider and the
Gate 11A.7 pilot. This phase audited that implementation, completed the safe
configuration and cancellation coverage, added a strict one-request real smoke
test, and added a controlled 7-document/25-chunk/10-QA mock integration test.

The external reranker remains disabled in the safe example configuration. The
frozen BGE-M3 retrieval baseline and production data were not changed.

## Project identity and Git baseline

| Item | Value |
|---|---|
| Repository | `/Users/wangjiawei/Desktop/行政助手Agent/WatchOps-Lite` |
| Module | `github.com/jiawei-wang-dev/WatchOps-Lite` |
| Branch | `migration/monashmate-go` |
| Starting HEAD | `cbe275a3611889bccac438dff0b86fb306a14164` |
| Starting index | empty |
| Starting worktree | dirty; pre-existing Production Hardening, Embedding, Parser, reports, and protected untracked files preserved |
| Commit / push | none / none |

## Architecture review

The pre-existing architecture is:

```text
BM25 + BGE-M3 Dense
        |
      RRF
        |
MySQL authoritative Fact Validation
  - active and time-valid version
  - allowed department
  - authoritative content hydration
        |
CompositeReranker
  - SiliconFlow ExternalReranker
  - RuleBasedReranker fallback
        |
Rerank Top 20 -> Final Top 5
```

- `internal/retrieval/rerank/model.go` owns the shared interface and immutable
  candidate/result contract.
- `external.go` owns the bounded HTTP call and response validation.
- `composite.go` applies the established rule fallback and records a structured
  fallback reason.
- `internal/campus/retrieval/service.go` performs authoritative validation and
  department filtering before content can leave the process.
- `internal/retrieval/knowledge/service.go` integrates the same reranker for the
  global knowledge path and retains retrieval order on an unavailable reranker.
- `internal/bootstrap/rerank.go` builds one shared configured reranker. There is
  no second Campus-only provider and no double external call in either request
  path.

## Provider contract

Official sources checked on 2026-11-05:

- [SiliconFlow Rerank API](https://docs.siliconflow.cn/docs/api/rerank-post)
- [SiliconFlow pricing](https://siliconflow.cn/pricing)

| Item | Value |
|---|---|
| Endpoint | `POST https://api.siliconflow.cn/v1/rerank` |
| Model | `BAAI/bge-reranker-v2-m3` |
| Authentication | `Authorization: Bearer`, sourced from `SILICONFLOW_API_KEY` |
| Request | `model`, `query`, `documents`, `top_n`, `return_documents=false` |
| Response | `results[].index`, `results[].relevance_score`, optional token metadata |
| Trace | `x-siliconcloud-trace-id` retained as bounded operational metadata |
| Retry | none |

The provider requires an exact result count, unique in-range indexes, and finite
scores. It maps each index back to the original candidate, preserving Chunk ID,
Document ID, metadata, and department-governed provenance. HTTP error bodies are
bounded and sanitized; credentials and Authorization headers are never emitted.

## Configuration

Safe examples now document:

```env
WATCHOPS_RERANK_ENABLED=false
WATCHOPS_RERANK_PROVIDER=external
WATCHOPS_RERANK_BASE_URL=https://api.siliconflow.cn/v1
WATCHOPS_RERANK_API_KEY_ENV=SILICONFLOW_API_KEY
WATCHOPS_RERANK_MODEL=BAAI/bge-reranker-v2-m3
WATCHOPS_RERANK_TIMEOUT=5s
```

The direct `WATCHOPS_RERANK_API_KEY` placeholder remains empty. No secret was
written to source, examples, logs, test output, or Git. `configs/config.json`
and production traffic settings were not changed by this phase.

## Fallback policy

- disabled: current retrieval order and frozen RRF behavior remain unchanged;
- success: the external relevance scores order the existing authorized
  candidates;
- timeout, invalid response, HTTP failure, or empty response: the established
  rule-based fallback runs and records `FallbackReason`;
- canceled request: cancellation propagates through the provider and is not
  hidden;
- no fallback path can introduce a candidate absent from the original set.

## Unit and integration tests

Provider tests cover request path, Authorization, model, request shape, ordering,
empty candidates, HTTP 400/401/429/500, connection failure, timeout, explicit
context cancellation, invalid JSON, missing results, duplicate/out-of-range
indexes, non-finite/invalid scores, bounded error diagnostics, and trace/token
statistics. Bootstrap tests cover disabled, rule, and missing-key fallback modes.

`TestControlledBaselineMockRerankerIntegration` loads the frozen manifest and
the unmodified `real_document_qa.json`:

| Controlled input | Result |
|---|---:|
| Documents | 7 |
| Chunks | 25 |
| QA cases | 10 |
| Mock reranker calls | 10 |
| Scope leakage | 0 |
| Final Top N | 5 |
| Metadata and Fact Validation provenance | preserved |
| Reranker disabled behavior | unchanged rerank fields |

This is a mechanical integration test, not a reranker quality measurement. It
uses no external model call and does not alter the frozen baseline manifest.

## Real API smoke test

The official price page listed the non-Pro `BAAI/bge-reranker-v2-m3` model as
free at execution time. Pricing is externally controlled and must be checked
again before future runs.

| Observation | Result |
|---|---:|
| Requests | 1 |
| Query / candidates | 1 / 5 |
| HTTP outcome | success (2xx) |
| Returned candidates | 5 |
| Input / output tokens | 125 / 0 |
| API latency | 292.452 ms |
| Finite scores | yes |
| Trace ID | present |
| Top candidate | `luggage-policy` |
| Top score | 0.992743 |
| Estimated API fee | CNY 0 / USD 0 under the current official free listing |
| Automatic retries | 0 |

No Embedding API, Reranker quality batch, Agent LLM, Department LLM, or Global
LLM call was made.

## Validation

- `gofmt -l .`: PASS (no output)
- `git diff --check`: PASS
- `go vet ./...`: PASS
- `go test -count=1 ./...`: PASS
- `go test -race ./internal/retrieval/...`: PASS
- `go test -race ./internal/campus/retrieval/...`: PASS

The macOS linker emitted non-fatal pre-existing `LC_DYSYMTAB` warnings during
some Race builds; all Race tests completed successfully.

## Files changed for Phase 11B.1

- `.env.example`: safe, disabled SiliconFlow example with an empty secret
  placeholder.
- `configs/config.example.json`: equivalent safe example configuration.
- `internal/config/config.go`: prefer the existing `SILICONFLOW_API_KEY` secret
  name.
- `internal/config/config_test.go`: lock the safe secret-name default.
- `internal/retrieval/rerank/external_test.go`: cancellation and empty-candidate
  coverage.
- `internal/retrieval/rerank/siliconflow_integration_test.go`: opt-in,
  single-request real smoke test.
- `internal/campus/retrieval/reranker_baseline_integration_test.go`: controlled
  7/25/10 mock integration test.
- this report.

Some configuration files already contained unrelated unstaged Production
Hardening changes. This phase did not stage or commit any file and did not
discard or rewrite those earlier changes.

## Known limitations and next step

The existing five-case Gate 11A.7 pilot showed no quality lift over the already
perfect Hybrid baseline and added about 228.5 ms average latency. This phase's
single API call proves connectivity and contract compatibility only. It does not
approve production enablement, a latency SLO, data-processing policy, or a
quality threshold.

The next review should use approved hard-negative cases with non-trivial Hybrid
ranks and explicit benefit/latency thresholds. Phase 11B.2 must not begin until
that review is approved.

## Final status

- `PHASE 11B.1: PASS`
- `SILICONFLOW RERANKER IMPLEMENTATION: PASS`
- `UNIT TESTS: PASS`
- `RETRIEVAL INTEGRATION: PASS`
- `REAL API SMOKE TEST: PASS`
- `REAL API REQUEST COUNT: 1`
- `RERANKER QUALITY GATE: PENDING REVIEW`
- `EMBEDDING BASELINE: UNCHANGED`
- `PRODUCTION DATA CHANGES: 0`
- `GIT COMMIT: NO`
- `GIT PUSH: NO`
