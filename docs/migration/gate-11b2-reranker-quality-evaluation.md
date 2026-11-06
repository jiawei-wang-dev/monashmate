# Phase 11B.2: Reranker Quality Evaluation

## Executive summary

This evaluation compared the frozen Hybrid + RRF order with SiliconFlow
`BAAI/bge-reranker-v2-m3` using unchanged queries, candidate sets, and binary
relevant-document judgments. The real three-case sample retained Recall@5, MRR,
NDCG@5, and Precision@5, but improved none of them. It added an average 202.467
ms provider call and a 295.787 ms P95 provider call.

The controlled Hybrid baseline already has every relevant document at rank 1.
The frozen dataset therefore contains no legitimate “relevant document ranked
low” case. This evaluation did not invent one. It cannot demonstrate ranking
lift where the baseline has no document-level headroom.

Recommendation: keep the external reranker disabled and retain the existing
Rule fallback. Quality approval remains pending a larger hard-negative dataset.

## Project and Git baseline

| Item | Value |
|---|---|
| Repository | `/Users/wangjiawei/Desktop/行政助手Agent/WatchOps-Lite` |
| Branch | `migration/monashmate-go` |
| HEAD | `cbe275a3611889bccac438dff0b86fb306a14164` |
| Starting index | empty |
| Historical dirty worktree | preserved |
| Commit / push | none / none |

No frozen manifest, expected judgment, production configuration, MySQL row,
Redis entry, Elasticsearch index, or alias was changed.

## Experiment design

### A/B contract

- A: the recorded Gate 11A.6.7 Hybrid + RRF Top 5 order.
- B: the exact same five authoritative candidates reordered by the external
  reranker.
- Queries and `relevant_files` came unchanged from
  `testdata/eval/real_document_qa.json`.
- Candidate IDs came unchanged from the Gate 11A.6.7 report.
- Candidate content was reconstructed from the seven frozen source files using
  the baseline Manifest, source SHA-256 validation, current Parser,
  normalization, and `campus-v1` Chunker.
- No Embedding API or retrieval algorithm was run or changed.

The official [SiliconFlow Rerank API](https://docs.siliconflow.cn/docs/api/rerank-post)
confirmed the request contract. The official [SiliconFlow pricing page](https://siliconflow.cn/pricing)
listed the non-Pro `BAAI/bge-reranker-v2-m3` model as free on 2026-11-05.

### Selected real cases

| QA | Reason |
|---|---|
| `zf-luggage-valuables` | one relevant document already at rank 1 |
| `zf-literature-count` | passage-order sensitivity with relevant and irrelevant chunks |
| `hq-emergency-phone` | two explicitly relevant documents |

There was no eligible low-ranked relevant-document case: all ten frozen Hybrid
cases already have a relevant document at rank 1.

## Frozen baseline

- Documents: 7
- Chunks: 25
- QA: 10
- Hybrid Recall@5 / MRR / NDCG@5: 1.0000 / 1.0000 / 1.0000
- Hybrid average / P95 latency: 11.800 / 13.629 ms
- Department scope leakage: 0
- BM25 TopK: 20
- Dense TopK: 20
- Fusion TopK: 30
- Rerank TopK: 20
- Final TopN: 5
- RRF K: 60

The historical latency is context only. It was not added to the provider
latency and presented as a newly measured end-to-end value.

## Mock full-dataset evaluation

`TestControlledBaselineMockRerankerIntegration` used all 10 unchanged QA cases
and the 7-document/25-chunk Manifest without an external call.

| Check | Result |
|---|---:|
| QA executions | 10 |
| Deterministic mock calls | 10 |
| Candidate-set integrity | PASS |
| Department leakage | 0 |
| Evidence metadata | preserved |
| Fact Validation provenance | preserved |
| Disabled reranker behavior | unchanged |

This proves sorting and security mechanics only. Mock results are excluded from
the real quality decision.

## Real API results

| Metric | Hybrid + RRF | External reranked | Change |
|---|---:|---:|---:|
| Cases | 3 | 3 | 0 |
| Recall@5 | 1.0000 | 1.0000 | 0 |
| MRR | 1.0000 | 1.0000 | 0 |
| NDCG@5 | 1.0000 | 1.0000 | 0 |
| Precision@5 | 0.6000 | 0.6000 | 0 |
| Provider failures | N/A | 0 / 3 | — |

Precision@5 treats each returned chunk as relevant when its source filename is
in the QA's explicit `relevant_files`. Repeated chunks can therefore each count
as relevant; this definition is recorded to avoid confusing passage precision
with unique-document precision.

### Provider observations

| Observation | Result |
|---|---:|
| Requests | 3 |
| Candidate texts | 15 total; 5 per request |
| Successes / failures | 3 / 0 |
| Input / output tokens | 4,715 / 0 |
| Average latency | 202.467 ms |
| P95 latency | 295.787 ms |
| Automatic retries | 0 |
| Estimated fee | CNY 0 / USD 0 under the current free listing |

The first guarded test process stopped before any provider call because the
evaluation harness initially compared the report's prefix-free short IDs with
IDs that still included `chk_`. The short-ID mapping was corrected and the same
test was rerun. That failed process consumed zero API requests; the only real
requests were the three successful calls reported above.

## Per-case ranking changes

### `zf-luggage-valuables`

Relevant document rank: 1 → 1. Latency: 295.787 ms.

| Rank | Before | After |
|---:|---|---|
| 1 | 行李承诺 `chk_3dffe98b` | 行李承诺 `chk_3dffe98b` |
| 2 | 开题通知 `chk_28e6cd7b` | 开题通知 `chk_64e23ca9` |
| 3 | 答辩安排 `chk_38b140f6` | 开题通知 `chk_4de65bac` |
| 4 | 开题通知 `chk_64e23ca9` | 答辩安排 `chk_38b140f6` |
| 5 | 开题通知 `chk_4de65bac` | 开题通知 `chk_28e6cd7b` |

### `zf-literature-count`

Relevant document rank: 1 → 1. Latency: 160.639 ms.

| Rank | Before | After |
|---:|---|---|
| 1 | 开题通知 `chk_3838a11a` | 开题通知 `chk_3838a11a` |
| 2 | 开题通知 `chk_28e6cd7b` | 开题通知 `chk_64e23ca9` |
| 3 | 答辩安排 `chk_38b140f6` | 开题通知 `chk_28e6cd7b` |
| 4 | 开题通知 `chk_64e23ca9` | 答辩安排 `chk_38b140f6` |
| 5 | 答辩安排 `chk_e293011f` | 答辩安排 `chk_e293011f` |

The reranker promoted a relevant chunk from rank 4 to 2, but the relevant
document was already rank 1, so document-level MRR/NDCG did not improve.

### `hq-emergency-phone`

Two relevant document ranks remained 1 and 2. Latency: 150.976 ms.

| Rank | Before | After |
|---:|---|---|
| 1 | 防汛通知 `chk_d17d7bdf` | 防汛通知 `chk_d17d7bdf` |
| 2 | 暴雨提醒 `chk_55de33d3` | 暴雨提醒 `chk_55de33d3` |
| 3 | 防汛通知 `chk_935d8315` | 防汛通知 `chk_6e66960a` |
| 4 | 防汛通知 `chk_9ae2262a` | 防汛通知 `chk_935d8315` |
| 5 | 防汛通知 `chk_6e66960a` | 防汛通知 `chk_9ae2262a` |

All five candidates belong to an explicitly relevant source document; their
internal chunk order changed without affecting the document judgments.

### Change summary

- Relevant documents improved: 0
- Relevant documents degraded: 0
- Relevant documents unchanged: 4
- Chunks whose rank changed: 10 / 15
- Document-level metric regressions: 0
- Demonstrated document-level quality gains: 0

The dataset has no passage-level graded judgments, so changes among chunks from
the same relevant document cannot be labeled as semantic improvements or
errors. No unsupported claim is made from those moves.

## Security and integrity

- Every candidate was present in the frozen Hybrid candidate set.
- Every returned Chunk ID existed in the input candidate set.
- Candidate-set equality was checked after reranking.
- Department ID, content hash, evidence metadata, and Fact Validation provenance
  were checked after reranking.
- Source documents and chunks were reconstructed only after Manifest and
  SHA-256 verification.
- Scope leakage: 0.
- MySQL Fact Validation remains before the external provider in production code.
- Existing timeout/error fallback tests confirm that RRF candidates are retained
  through the Rule fallback.

## Analysis and decision

1. **MRR improvement:** none; 1.0000 → 1.0000.
2. **NDCG@5 improvement:** none; 1.0000 → 1.0000.
3. **Recall@5 regression:** none; 1.0000 → 1.0000.
4. **Clear improvements:** none at the document-judgment level.
5. **Clear regressions:** none at the document-judgment level.
6. **Operational cost:** approximately 202 ms average provider latency plus an
   external dependency, despite no measured document-level gain.

The reranker is technically correct but has no demonstrated value on this
ceiling-saturated dataset. Production enablement is not recommended from this
evidence. Continue using Hybrid + RRF as the default and retain Rule fallback.
Future evaluation requires human-adjudicated hard negatives, ambiguous queries,
and cases with relevant documents below rank 1.

## Validation

- `gofmt -l .`: PASS
- `git diff --check`: PASS
- `go vet ./...`: PASS
- `go test -count=1 ./...`: PASS
- `go test -race ./internal/retrieval/...`: PASS
- `go test -race ./internal/campus/retrieval/...`: PASS
- `go test -race ./internal/campus/ingestion`: PASS

## Final status

- `PHASE 11B.2: PASS`
- `MOCK EVALUATION: PASS`
- `REAL API REQUESTS: 3`
- `RERANKER QUALITY: PENDING REVIEW`
- `HYBRID BASELINE: UNCHANGED`
- `SCOPE LEAKAGE: 0`
- `EVIDENCE INTEGRITY: PASS`
- `FULL REGRESSION: PASS`
- `PRODUCTION RERANKER: DISABLED`
- `GIT COMMIT: NO`
- `GIT PUSH: NO`
