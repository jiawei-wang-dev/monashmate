# Gate 11A.6.7: Post-Parser Retrieval Re-evaluation

## Status

- **Expanded Evaluation: PASS**
- **Real Embedding Quality Gate: PENDING REVIEW**

The post-parser controlled evaluation completed with all seven frozen source documents, the corrected 25-chunk corpus, all ten QA cases, real SiliconFlow BGE-M3 vectors, and isolated Elasticsearch BM25, dense, and hybrid retrieval. The repository still has no approved numerical production-quality threshold, so this evidence does not independently promote the full quality gate.

## Environment and safety boundary

- Branch: `migration/monashmate-go`
- HEAD: `f62b44ec9608788c07e23e4a0e7d4363522c5f28`
- Elasticsearch: local Docker test container `watchops-lite-elasticsearch-1`, version 9.2.6, bound to `127.0.0.1:9200`
- Temporary index: `campus-bge-m3-gate-11a67-test`
- Existing indexes before and after the run: `watchops_logs`, `watchops_knowledge`
- MySQL, Redis, Outbox, aliases, v1/v2/v3 Campus indexes, WatchOps indexes, Reranker, and LLMs were not modified or called.
- The evaluation used an in-memory controlled fact validator so that no test data was written to MySQL.
- Existing uncommitted Gate 11A.6.2, Gate 11A.6.6, Production Hardening, report, and protected-file changes were preserved. No Git index change, commit, push, reset, clean, stash, or restore was performed.

## Corpus reconstruction

The run read the seven source files declared by `testdata/campus-documents/manifest.json` from the sibling frozen `wenshu-project` source, verified every SHA-256, parsed them through the Gate 11A.6.6 Python worker, normalized with the current Go contract, and chunked with `campus-v1` using `min=300`, `target=450`, and `max=600`.

| Source | SHA-256 | Chunks |
|---|---|---:|
| 中法宿舍行李寄存承诺书.docx | `2bd005d4dd17c6592535dc7b3598061df2c4fb36db33820c68ff8cf8788d4acb` | 1 |
| 开题答辩分组安排.docx | `90415a7e7912e3b1b9d98bdfe8d11569a44d9afad894d60f3c7d697a2a7f04e3` | 4 |
| 心理测评操作说明.pdf | `b0277e601f74ca5dad313f782ef61ccc131e85afc49759546664125fa3e15ee9` | 1 |
| 研究生开题报告通知-中法未来.docx | `02d65847b017394ba0c4a63b2691568a8b501557bf718ea8cbf7be75c8c5a1a6` | 4 |
| 关于校园防汛应急响应措施的通知.docx | `d777eca26183cc9fcbd208f1e433a58fc9c5a0212c951878efd9e12f0d671a8f` | 11 |
| 关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf | `4413a0f147242c5e4509e56e6d810fc31a2fb2d06cec4833ef8fa98371d72f66` | 3 |
| 暴雨天气致全体师生的温馨提醒.docx | `df21aa7cb9d1784dbe03cb304dab5abc91dd625f1664c16084102bd0c5de8d05` | 1 |
| **Total** | | **25** |

Stable chunk IDs were regenerated from the corrected content hashes and version identities. All chunks had non-empty section paths and valid content hashes. PDF page metadata remained present. The corrected typhoon chunk contains the contiguous source phrase `涉水拍照`; the corresponding QA now matches all three expected terms.

## Real embedding and indexing

| Item | Result |
|---|---:|
| Provider | SiliconFlow |
| Model | `BAAI/bge-m3` |
| Dimension | 1024 |
| Document request | 1 batch, 25 chunks |
| Query request | 1 batch, 10 queries |
| Total real API requests | 2 |
| Provider failures | 0 |
| Document embedding latency | 678.171 ms |
| Query embedding latency | 208.866 ms |
| NaN / Inf | none |
| Token usage | N/A — not exposed by the current provider response model |
| ES indexing latency | 933.151 ms |
| Indexed chunks | 25/25 |
| Matching model/dimension/input metadata | 25/25 |

The BGE-M3 request omitted the unsupported `dimensions` request field while retaining the internal 1024-dimension, vector-count, and finite-value validations. Query vectors were generated once and reused for Dense and Hybrid; BM25 caused no embedding request. There was no automatic retry.

## Aggregate retrieval metrics

Parameters remained unchanged: BM25 TopK 20, Dense TopK 20, Fusion TopK 30, final TopK 5, and RRF `k=60`. No reranker was used.

| Mode | Cases | Recall@5 | MRR | NDCG@5 | Avg latency | P95 latency | Failures | Scope leaks |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| BM25 | 10 | 1.0000 | 1.0000 | 1.0000 | 5.719 ms | 8.968 ms | 0 | 0 |
| Dense | 10 | 1.0000 | 1.0000 | 0.9850 | 7.516 ms | 8.447 ms | 0 | 0 |
| Hybrid + RRF | 10 | 1.0000 | 1.0000 | 1.0000 | 11.800 ms | 13.629 ms | 0 | 0 |

Failure rate was 0% for every mode. Latency is a local controlled-run observation, not a production benchmark.

## Department metrics

| Department | Cases | Mode | Recall@5 | MRR | NDCG@5 |
|---|---:|---|---:|---:|---:|
| `dept_zfxy` | 6 | BM25 | 1.0000 | 1.0000 | 1.0000 |
| `dept_zfxy` | 6 | Dense | 1.0000 | 1.0000 | 1.0000 |
| `dept_zfxy` | 6 | Hybrid | 1.0000 | 1.0000 | 1.0000 |
| `dept_hqaq` | 4 | BM25 | 1.0000 | 1.0000 | 1.0000 |
| `dept_hqaq` | 4 | Dense | 1.0000 | 1.0000 | 0.9626 |
| `dept_hqaq` | 4 | Hybrid | 1.0000 | 1.0000 | 1.0000 |

Department-scope leakage was zero in all 30 query-mode executions.

## QA inventory

1. `zf-open-proposal-word-count`: 双学位硕士研究生的开题报告字数要求是多少？ Expected: `不少于5000字`.
2. `zf-literature-count`: 开题文献综述需要阅读多少篇文献，其中外文多少篇？ Expected: `不少于30篇`, `不少于15篇`.
3. `zf-proposal-deadline`: 研究生最晚什么时候要在系统录入开题信息？ Expected: `2026年7月10日前`.
4. `zf-defense-location`: 中法未来科技学院研究生开题答辩地点在哪里？ Expected: `教学一号楼2001`.
5. `zf-luggage-valuables`: 宿舍寄存行李中能否存放电子产品和学位证书？ Expected: `不包含`, `电子产品`, `学位证书`.
6. `zf-assessment-count`: 心理测评登录后需要完成几个测评？ Expected: `3个测评`.
7. `hq-emergency-phone`: 校园24小时应急电话是多少？ Expected: `0571-28881110`.
8. `hq-venue-close-time`: 防汛响应期间文体场馆和图书馆从什么时候暂停开放？ Expected: `8月15日8:00起`.
9. `hq-gate-control`: 防汛期间车辆可以从哪些校门通行？ Expected: `西门`, `东门`.
10. `hq-typhoon-outdoor`: 台风影响期间可以外出围观风雨或涉水拍照吗？ Expected: `非必要不外出`, `杜绝围观风雨`, `涉水拍照`.

## Per-case Top 5

The short hash following each source is the leading portion of its regenerated stable chunk ID. “Terms” reports expected-term coverage across the mode's Top 5 content.

| QA | Dept | Terms | BM25 Top 5 | Dense Top 5 | Hybrid Top 5 |
|---|---|---:|---|---|---|
| `zf-open-proposal-word-count` | `dept_zfxy` | 1/1 | 开题通知 `28e6cd7b` → 开题通知 `3838a11a` → 开题通知 `64e23ca9` → 开题通知 `4de65bac` → 答辩安排 `e293011f` | 开题通知 `3838a11a` → 开题通知 `28e6cd7b` → 开题通知 `64e23ca9` → 开题通知 `4de65bac` → 答辩安排 `38b140f6` | 开题通知 `28e6cd7b` → 开题通知 `3838a11a` → 开题通知 `64e23ca9` → 开题通知 `4de65bac` → 答辩安排 `38b140f6` |
| `zf-literature-count` | `dept_zfxy` | 2/2 | 开题通知 `3838a11a` → 开题通知 `28e6cd7b` → 开题通知 `64e23ca9` → 答辩安排 `e293011f` → 答辩安排 `38b140f6` | 开题通知 `3838a11a` → 开题通知 `28e6cd7b` → 答辩安排 `38b140f6` → 答辩安排 `f74aaf05` → 开题通知 `64e23ca9` | 开题通知 `3838a11a` → 开题通知 `28e6cd7b` → 答辩安排 `38b140f6` → 开题通知 `64e23ca9` → 答辩安排 `e293011f` |
| `zf-proposal-deadline` | `dept_zfxy` | 1/1 | 开题通知 `64e23ca9` → 开题通知 `28e6cd7b` → 开题通知 `3838a11a` → 开题通知 `4de65bac` → 答辩安排 `38b140f6` | 开题通知 `64e23ca9` → 开题通知 `28e6cd7b` → 开题通知 `4de65bac` → 开题通知 `3838a11a` → 答辩安排 `e293011f` | 开题通知 `64e23ca9` → 开题通知 `28e6cd7b` → 开题通知 `3838a11a` → 开题通知 `4de65bac` → 答辩安排 `e293011f` |
| `zf-defense-location` | `dept_zfxy` | 1/1 | 答辩安排 `e293011f` → 答辩安排 `28b59f0e` → 开题通知 `28e6cd7b` → 开题通知 `3838a11a` → 开题通知 `64e23ca9` | 答辩安排 `e293011f` → 答辩安排 `28b59f0e` → 开题通知 `28e6cd7b` → 开题通知 `64e23ca9` → 开题通知 `3838a11a` | 答辩安排 `e293011f` → 答辩安排 `28b59f0e` → 开题通知 `28e6cd7b` → 开题通知 `3838a11a` → 开题通知 `64e23ca9` |
| `zf-luggage-valuables` | `dept_zfxy` | 3/3 | 行李承诺 `3dffe98b` → 开题通知 `28e6cd7b` → 答辩安排 `38b140f6` → 开题通知 `64e23ca9` → 开题通知 `3838a11a` | 行李承诺 `3dffe98b` → 答辩安排 `38b140f6` → 开题通知 `28e6cd7b` → 开题通知 `4de65bac` → 开题通知 `64e23ca9` | 行李承诺 `3dffe98b` → 开题通知 `28e6cd7b` → 答辩安排 `38b140f6` → 开题通知 `64e23ca9` → 开题通知 `4de65bac` |
| `zf-assessment-count` | `dept_zfxy` | 1/1 | 心理测评 `54c51f03` → 开题通知 `4de65bac` → 开题通知 `28e6cd7b` → 开题通知 `64e23ca9` | 心理测评 `54c51f03` → 开题通知 `3838a11a` → 开题通知 `4de65bac` → 开题通知 `64e23ca9` → 答辩安排 `38b140f6` | 心理测评 `54c51f03` → 开题通知 `4de65bac` → 开题通知 `64e23ca9` → 开题通知 `28e6cd7b` → 开题通知 `3838a11a` |
| `hq-emergency-phone` | `dept_hqaq` | 1/1 | 防汛通知 `d17d7bdf` → 暴雨提醒 `55de33d3` → 防汛通知 `9ae2262a` → 防汛通知 `935d8315` → 防汛通知 `b0d34ea2` | 防汛通知 `e40206dd` → 防汛通知 `6e66960a` → 防汛通知 `d17d7bdf` → 防汛通知 `935d8315` → 暴雨提醒 `55de33d3` | 防汛通知 `d17d7bdf` → 暴雨提醒 `55de33d3` → 防汛通知 `935d8315` → 防汛通知 `9ae2262a` → 防汛通知 `6e66960a` |
| `hq-venue-close-time` | `dept_hqaq` | 1/1 | 防汛通知 `935d8315` → 防汛通知 `9ae2262a` → 防汛通知 `d17d7bdf` → 防汛通知 `b0d34ea2` → 防汛通知 `daff5d76` | 防汛通知 `9d7262ec` → 防汛通知 `935d8315` → 防汛通知 `b37c3fcc` → 防汛通知 `b0d34ea2` → 防汛通知 `d17d7bdf` | 防汛通知 `935d8315` → 防汛通知 `d17d7bdf` → 防汛通知 `b0d34ea2` → 防汛通知 `9ae2262a` → 防汛通知 `9d7262ec` |
| `hq-gate-control` | `dept_hqaq` | 2/2 | 防汛通知 `d17d7bdf` → 台风提示 `84673426` → 台风提示 `d3463e2f` → 防汛通知 `9ae2262a` → 防汛通知 `935d8315` | 防汛通知 `d17d7bdf` → 防汛通知 `9d7262ec` → 防汛通知 `daff5d76` → 防汛通知 `935d8315` → 防汛通知 `24d8481c` | 防汛通知 `d17d7bdf` → 防汛通知 `935d8315` → 防汛通知 `daff5d76` → 防汛通知 `9d7262ec` → 防汛通知 `24d8481c` |
| `hq-typhoon-outdoor` | `dept_hqaq` | 3/3 | 台风提示 `d3463e2f` → 台风提示 `84673426` → 台风提示 `3ee6b690` → 暴雨提醒 `55de33d3` → 防汛通知 `9ae2262a` | 台风提示 `d3463e2f` → 台风提示 `84673426` → 暴雨提醒 `55de33d3` → 防汛通知 `daff5d76` → 防汛通知 `6e66960a` | 台风提示 `d3463e2f` → 台风提示 `84673426` → 暴雨提醒 `55de33d3` → 防汛通知 `9ae2262a` → 防汛通知 `935d8315` |

Source abbreviations: 开题通知 = 研究生开题报告通知-中法未来.docx; 答辩安排 = 开题答辩分组安排.docx; 行李承诺 = 中法宿舍行李寄存承诺书.docx; 心理测评 = 心理测评操作说明.pdf; 防汛通知 = 关于校园防汛应急响应措施的通知.docx; 台风提示 = 关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf; 暴雨提醒 = 暴雨天气致全体师生的温馨提醒.docx.

## Before/after comparison

| Metric | Gate 11A.6.5 | Gate 11A.6.7 |
|---|---:|---:|
| Documents | 7 | 7 |
| Chunks | 34 | 25 |
| QA | 10 | 10 |
| BM25 Recall@5 | 1.0000 | 1.0000 |
| Dense Recall@5 | 1.0000 | 1.0000 |
| Hybrid Recall@5 | 1.0000 | 1.0000 |
| Dense NDCG@5 | 0.9850 | 0.9850 |
| Hybrid NDCG@5 | 1.0000 | 1.0000 |
| Scope leakage | 0 | 0 |
| `hq-typhoon-outdoor` expected terms | 2/3 | 3/3 |

The parser correction changed chunk boundaries and stable IDs but did not regress document-level Recall@5, MRR, or NDCG@5. Dense retained the same small NDCG difference in the two-relevant-document `dept_hqaq` case; Hybrid retained the BM25 document-level metrics. The parser fix specifically restored the missing textual evidence without changing the embedding model or retrieval parameters. Because corpus structure changed, equal aggregate metrics should not be interpreted as an embedding-quality improvement by themselves.

## Cleanup and exceptions

- Bulk response contained 25 successful items; count and embedding metadata validation both returned 25.
- Temporary index deletion completed and a subsequent HEAD request returned HTTP 404.
- Existing Elasticsearch index inventory was unchanged after cleanup.
- Provider errors, retrieval failures, scope leaks, and unhandled index errors: zero.
- Token usage is N/A because the current provider response model does not expose it.
- No numerical production quality threshold has been approved. Human review remains required for the Real Embedding Quality Gate.

## Final result

- `GATE 11A.6.7 EXPANDED EVALUATION: PASS`
- `REAL EMBEDDING QUALITY GATE: PENDING REVIEW`
- `REAL EMBEDDING API REQUESTS: 2`
- `RERANKER API REQUESTS: 0`
- `LLM API REQUESTS: 0`
- `MYSQL WRITES: 0`
- `REDIS WRITES: 0`
- `PRODUCTION ES INDEX CHANGES: 0`
- `COMMIT: NO`
- `PUSH: NO`
