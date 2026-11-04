# Gate 11A.7: SiliconFlow Reranker Pilot Evaluation

## Executive summary

- **Provider integration:** PASS
- **Real API smoke test:** PASS
- **Five-case pilot evaluation:** PASS
- **Fallback and regression:** PASS
- **Quality review:** PENDING REVIEW
- **Production reranker enabled:** NO

The controlled pilot integrated SiliconFlow `BAAI/bge-reranker-v2-m3`, validated one smoke request and four additional evaluation requests, and compared BM25, Dense, Hybrid + RRF, and Hybrid + RRF + External Reranker on the frozen `campus-retrieval-bge-m3-gate-11a67-25c` corpus. All four modes retained perfect document-level metrics on these five cases. Because the frozen Hybrid baseline was already perfect and the external reranker produced no measurable metric improvement, this pilot does not justify enabling it by default.

This is five-case controlled evidence, not a production quality proof or SLA.

## Architecture and security boundary

The provider reuses the existing `rerank.Reranker` and `CompositeReranker` abstractions:

```text
BM25 + BGE-M3 Dense
        |
      RRF
        |
MySQL authoritative Fact Validation
  - active and time-valid version
  - authorized department
  - authoritative title/content hydration
        |
SiliconFlow External Reranker
        |
Rule-based fallback on provider failure
        |
Final Top 5 + validated evidence provenance
```

The security boundary was corrected before the first real reranker call. Elasticsearch candidates are now batch-validated first, and only MySQL-authoritative content from active, time-valid, in-scope facts can leave the process. Archived, expired, future, pending, unknown, and wrong-department candidates are excluded before external reranking. Reranking does not change the principal, department scope, Evidence ID, citation allowlist, or Fact Validation provenance.

The shared WatchOps reranker interface and rule-based fallback behavior remain compatible. The external provider is not enabled by default and no production configuration was switched.

## Provider contract

| Item | Value |
|---|---|
| Provider | SiliconFlow |
| Model | `BAAI/bge-reranker-v2-m3` |
| Endpoint | `POST https://api.siliconflow.cn/v1/rerank` |
| Request | `model`, `query`, `documents`, `top_n`, `return_documents=false` |
| Response mapping | `results[].index` to the original immutable candidate slice |
| Timeout | 20 seconds in the controlled run |
| Automatic retries | None |
| Production default | Disabled / existing fallback retained |

Response validation requires the exact requested result count, unique in-range indexes, finite scores, and correct Chunk ID restoration. Invalid JSON, missing results, duplicate or out-of-range indexes, invalid scores, HTTP failures, timeouts, and connection failures are rejected. HTTP diagnostics retain status, bounded safe provider code/message, and SiliconFlow trace ID without logging credentials, authorization headers, queries, or document bodies.

## Official support and cost pre-check

The official SiliconFlow Rerank API documented the target model, `/v1/rerank` endpoint, request/response fields, optional chunk controls, and trace header. The official pricing page listed the non-Pro `BAAI/bge-reranker-v2-m3` model as free at the time of execution. Estimated and observed API charge for this controlled run was therefore USD 0.00, below the USD 0.50 cap. Pricing and availability remain externally controlled and must be rechecked before a future run.

The public API documentation does not state a fixed universal maximum document count or a single-document token ceiling for this model. The pilot therefore applied the stricter local limits: at most 20 candidates per QA and 100 candidate documents in total. The first smoke case used five authorized candidates.

## Frozen data and fixed pilot sample

- Baseline: `campus-retrieval-bge-m3-gate-11a67-25c`
- Documents: 7
- Chunks: 25
- Parser: `pdf-layout-reflow-v2` / `docx-structure-v1`
- Chunker: `campus-v1`
- Embedding: SiliconFlow `BAAI/bge-m3`, 1024 dimensions
- Embedding input: `campus-title-section-content-v1`
- Retrieval parameters: BM25 20, Dense 20, Fusion 30, Rerank 20, Final 5, RRF `k=60`

The following cases were fixed in code before real calls. The smoke case is the first case and counts as one of the five total requests.

| Order | QA | Department | Role |
|---:|---|---|---|
| 1 | `zf-luggage-valuables` | `dept_zfxy` | Smoke, five candidates |
| 2 | `zf-defense-location` | `dept_zfxy` | Pilot |
| 3 | `zf-literature-count` | `dept_zfxy` | Pilot |
| 4 | `hq-gate-control` | `dept_hqaq` | Pilot |
| 5 | `hq-typhoon-outdoor` | `dept_hqaq` | Pilot |

Queries, relevant files, expected terms, and department scopes came unchanged from `testdata/eval/real_document_qa.json`.

## API and latency observations

| Observation | Result |
|---|---:|
| Document embedding requests | 1 batch / 25 chunks |
| Query embedding requests | 1 batch / 5 queries |
| Total embedding requests | 2 / 2 |
| Reranker smoke requests | 1 / 1 |
| Additional reranker requests | 4 / 4 |
| Total reranker requests | 5 / 5 |
| Reranker successes / failures | 5 / 0 |
| Reranker input/output tokens | 15,662 / 0 |
| Reranker total API latency | 1,085.582 ms |
| Reranker mean API latency | 217.116 ms |
| Last reranker API latency | 260.159 ms |
| Document embedding latency | 600.393 ms |
| Query embedding latency | 344.543 ms |
| Elasticsearch indexing latency | 388.037 ms |
| Department LLM requests | 0 |
| Global LLM requests | 0 |

Token usage is the value returned by SiliconFlow's `meta.tokens`; it was not inferred.

## Aggregate quality and latency

| Mode | Recall@5 | MRR | NDCG@5 | Avg retrieval | P95 retrieval | Failures |
|---|---:|---:|---:|---:|---:|---:|
| BM25 | 1.0000 | 1.0000 | 1.0000 | 6.139 ms | 9.064 ms | 0 |
| Dense | 1.0000 | 1.0000 | 1.0000 | 6.871 ms | 8.031 ms | 0 |
| Hybrid + RRF | 1.0000 | 1.0000 | 1.0000 | 11.067 ms | 12.246 ms | 0 |
| Hybrid + RRF + External Reranker | 1.0000 | 1.0000 | 1.0000 | 239.608 ms | 285.971 ms | 0 |

The reranker preserved quality but added approximately 228.5 ms average end-to-end latency relative to Hybrid. Since every relevant document was already rank 1 under Hybrid, the selected sample had no headroom for MRR or document-level NDCG improvement.

## Per-case Hybrid comparison

| QA | Hybrid relevant rank | Reranked relevant rank | Outcome |
|---|---:|---:|---|
| `zf-luggage-valuables` | 1 | 1 | Preserved |
| `zf-defense-location` | 1 | 1 | Preserved |
| `zf-literature-count` | 1 | 1 | Preserved |
| `hq-gate-control` | 1 | 1 | Preserved |
| `hq-typhoon-outdoor` | 1 | 1 | Preserved |

### Reranked Top 5

- `zf-luggage-valuables`: 行李承诺 `chk_3dffe98b`; 开题通知 `chk_64e23ca9`; 心理测评 `chk_54c51f03`; 开题通知 `chk_4de65bac`; 答辩安排 `chk_38b140f6`.
- `zf-defense-location`: 答辩安排 `chk_e293011f`; 答辩安排 `chk_28b59f0e`; 开题通知 `chk_64e23ca9`; 答辩安排 `chk_f74aaf05`; 答辩安排 `chk_38b140f6`.
- `zf-literature-count`: 开题通知 `chk_3838a11a`; 开题通知 `chk_64e23ca9`; 开题通知 `chk_28e6cd7b`; 答辩安排 `chk_f74aaf05`; 答辩安排 `chk_38b140f6`.
- `hq-gate-control`: 防汛通知 `chk_d17d7bdf`; 防汛通知 `chk_9d7262ec`; 防汛通知 `chk_935d8315`; 防汛通知 `chk_9ae2262a`; 防汛通知 `chk_24d8481c`.
- `hq-typhoon-outdoor`: 台风提示 `chk_d3463e2f`; 台风提示 `chk_84673426`; 暴雨提醒 `chk_55de33d3`; 防汛通知 `chk_daff5d76`; 防汛通知 `chk_9ae2262a`.

## Department results and scope security

Both `dept_zfxy` (three cases) and `dept_hqaq` (two cases) retained Recall@5, MRR, and NDCG@5 of 1.0000 in Hybrid and Reranked Hybrid. Scope leakage was 0 across all modes. The authoritative validator rejected no legitimate candidate in this clean controlled corpus; unit regression separately verifies that invalid and wrong-department candidates never reach the external reranker.

The run used an in-memory authoritative representation reconstructed from the frozen, SHA-256-verified corpus. It made no MySQL, Redis, Outbox, production index, alias, or application-traffic changes.

## Fallback and regression evidence

Automated tests cover:

- successful ordering and immutable Chunk ID restoration;
- HTTP 400, 401, 429, and 500 diagnostics;
- timeout and connection failure;
- invalid JSON, missing results, duplicate/out-of-range indexes, and invalid score;
- Composite fallback for unavailable, timeout, empty, and invalid response states;
- fallback metadata and deterministic rule-based ordering;
- authoritative pre-rerank filtering and MySQL content hydration;
- wrong department, archived/expired/invalid facts through existing validation and Evidence regression suites;
- unchanged WatchOps retrieval interface and HTTP contracts through the full repository test suite.

## Temporary-resource cleanup

- Temporary Elasticsearch index: `campus-bge-m3-gate-11a7-test`.
- The index was deleted by test cleanup.
- A subsequent HEAD returned HTTP 404.
- Existing indexes remained `watchops_logs` and `watchops_knowledge`.
- No temporary containers were created.

## Quality decision and known limitations

Engineering integration and the five-case pilot passed. Quality approval remains pending because:

1. five cases are not representative of production traffic;
2. the sample's Hybrid relevant ranks were already all 1, so it cannot demonstrate ranking lift;
3. latency was measured on a local controlled run, not under production load;
4. no approved production Reranker benefit threshold or latency SLO exists;
5. external availability, pricing, residency, and data-processing policy require operational approval.

The frozen Hybrid + RRF baseline remains the production candidate default. External reranking remains an opt-in, review-pending enhancement. A future approval study should use a larger hard-negative set with non-trivial baseline ranks, an approved privacy review, explicit benefit and latency thresholds, and no changes to this pilot record.

## Final status

- `GATE 11A.7.1 PROVIDER INTEGRATION: PASS`
- `GATE 11A.7.2 REAL API SMOKE TEST: PASS`
- `GATE 11A.7.3 PILOT EVALUATION: PASS`
- `GATE 11A.7.4 FALLBACK & REGRESSION: PASS`
- `GATE 11A.7.5 QUALITY REVIEW: PENDING REVIEW`
- `SCOPE LEAKAGE: 0`
- `RETRIEVAL FAILURE RATE: 0%`
- `PRODUCTION RERANKER ENABLED: NO`
- `PRODUCTION CHAT CUTOVER: NO`
- `GRAY RELEASE: NO`
