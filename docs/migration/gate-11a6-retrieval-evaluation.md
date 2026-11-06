# Gate 11A.6.4: SiliconFlow BGE-M3 Small Controlled Retrieval Evaluation

## Gate result

**PASS** — the small controlled real-embedding retrieval chain completed successfully.

This result proves the isolated 7-document/34-chunk path for real BGE-M3 embeddings, Elasticsearch BM25, Elasticsearch kNN, and the existing RRF fusion. It does **not** pass the full Real Embedding Quality Gate and is not a production-quality claim.

## Git and environment

- Branch: `migration/monashmate-go`
- HEAD: `f62b44ec9608788c07e23e4a0e7d4363522c5f28`
- Gate 11A.6.2 provider changes remained uncommitted.
- Existing Production Hardening changes were preserved.
- No Git index changes, commit, push, reset, clean, stash, or restore were performed.
- The two protected untracked files were not read, modified, staged, or committed.
- Elasticsearch: local Docker test container, Elasticsearch `9.2.6`, bound to `127.0.0.1:9200`.
- MySQL: `watchops_campus_test` existed but contained no Campus tables. It was inspected read-only and was not used or modified.

## Corpus source

The authoritative test database did not contain the controlled corpus, so the permitted in-memory fallback was used:

1. Read the seven files named by `testdata/campus-documents/manifest.json` from the sibling `wenshu-project` repository.
2. Verify every file against the manifest SHA-256.
3. Parse with the existing isolated Python PDF/DOCX worker.
4. Normalize with the existing Go parser contract.
5. Chunk with the existing `campus-v1` chunker (`min=300`, `target=450`, `max=600`).

Preflight produced exactly:

- Documents: **7**
- Chunks: **34**
- Departments: `dept_zfxy`, `dept_hqaq`

No incomplete corpus or synthetic ground truth was used.

## Selected QA cases

All queries, relevant files, and expected terms came unchanged from `testdata/eval/real_document_qa.json`.

| ID | Department | Query | Relevant file | Expected terms |
|---|---|---|---|---|
| `zf-defense-location` | `dept_zfxy` | 中法未来科技学院研究生开题答辩地点在哪里？ | 开题答辩分组安排.docx | 教学一号楼2001 |
| `zf-luggage-valuables` | `dept_zfxy` | 宿舍寄存行李中能否存放电子产品和学位证书？ | 中法宿舍行李寄存承诺书.docx | 不包含；电子产品；学位证书 |
| `hq-gate-control` | `dept_hqaq` | 防汛期间车辆可以从哪些校门通行？ | 关于校园防汛应急响应措施的通知.docx | 西门；东门 |

Every expected term was present in the top-five content for every retrieval mode.

## Embedding and indexing

| Item | Result |
|---|---:|
| Provider | SiliconFlow |
| Model | `BAAI/bge-m3` |
| Dimension | 1024 |
| Document embedding requests | 2 (`17 + 17` chunks) |
| Query embedding requests | 1 (3 queries in one batch) |
| Total provider requests | 3 |
| Provider errors | 0 |
| Document batch latency | 597.394 ms; 273.530 ms |
| Query batch latency | 225.747 ms |
| NaN / Inf | none |
| ES indexing latency | 1455.491 ms |
| Indexed chunks | 34 |
| Matching embedding metadata | 34 |
| API token usage | not exposed by the current provider response model |

The existing embedding input remained `title + section hierarchy + content`. No mock, hash, or deterministic embedding was used.

## Elasticsearch isolation

- Temporary index: `campus-bge-m3-gate-11a64-test`
- Mapping: existing Campus v3 mapping
- Dense vector: `dims=1024`, `similarity=cosine`
- BM25 fields: `title^3`, `section_path^2`, `content`
- Department scope: applied to every BM25 and kNN request
- Existing campus indexes before the run: none in the local test cluster
- Temporary index after cleanup: HTTP 404
- Existing campus indexes after the run: none
- Alias changes: none
- MySQL writes: none

## Aggregate metrics

Metrics use the existing evaluation implementation. `relevant_files` supplies explicit binary relevance judgments, so NDCG@5 is available. With three cases, p95 is the slowest observed query and absolute latency is sensitive to Elasticsearch cache warm-up.

| Mode | Recall@5 | MRR | NDCG@5 | Average latency | p95 latency | Failures | Failure rate |
|---|---:|---:|---:|---:|---:|---:|---:|
| BM25 | 1.000 | 1.000 | 1.000 | 35.351 ms | 85.113 ms | 0 | 0% |
| Dense | 1.000 | 1.000 | 1.000 | 31.904 ms | 71.656 ms | 0 | 0% |
| Hybrid (BM25 + Dense + RRF) | 1.000 | 1.000 | 1.000 | 24.593 ms | 29.741 ms | 0 | 0% |

The existing parameters were retained: BM25 TopK 20, Dense TopK 20, Fusion TopK 30, final TopK 5, and RRF `k=60`. No reranker was used.

## Per-query latency

| QA | BM25 | Dense | Hybrid |
|---|---:|---:|---:|
| `zf-defense-location` | 85.113 ms | 71.656 ms | 29.741 ms |
| `zf-luggage-valuables` | 9.965 ms | 12.066 ms | 20.697 ms |
| `hq-gate-control` | 10.974 ms | 11.990 ms | 23.342 ms |

## Top-five results

Each cell contains `source file | chunk ID | score`. All returned chunks matched the QA department scope.

### `zf-defense-location`

| Rank | BM25 | Dense | Hybrid RRF |
|---:|---|---|---|
| 1 | 开题答辩分组安排.docx \| `chk_4b791d6654af2d91fcd4b2300ac3e849250e2b028fe321ade09034901b44` \| 47.187866 | 开题答辩分组安排.docx \| `chk_4b791d6654af2d91fcd4b2300ac3e849250e2b028fe321ade09034901b44` \| 0.854475 | 开题答辩分组安排.docx \| `chk_4b791d6654af2d91fcd4b2300ac3e849250e2b028fe321ade09034901b44` \| 0.032787 |
| 2 | 开题答辩分组安排.docx \| `chk_9d780ca0e8e07527a8784a60415ec791d3027fc9dd63f68b7b955f2f50b9` \| 47.187866 | 开题答辩分组安排.docx \| `chk_9d780ca0e8e07527a8784a60415ec791d3027fc9dd63f68b7b955f2f50b9` \| 0.851400 | 开题答辩分组安排.docx \| `chk_9d780ca0e8e07527a8784a60415ec791d3027fc9dd63f68b7b955f2f50b9` \| 0.032258 |
| 3 | 研究生开题报告通知-中法未来.docx \| `chk_22b8394b800113b59328e54326b0cdf11fa78ea81e5b795da5646d8f77ab` \| 30.378723 | 研究生开题报告通知-中法未来.docx \| `chk_c02150d239eafbd2f4e7691289c8cce974666101e208d067ea6e4efd1cd7` \| 0.808629 | 研究生开题报告通知-中法未来.docx \| `chk_c02150d239eafbd2f4e7691289c8cce974666101e208d067ea6e4efd1cd7` \| 0.031025 |
| 4 | 研究生开题报告通知-中法未来.docx \| `chk_6e2281d93ab1833c100058a8928c41e3ea14c7403c69edd9aa6bdf08b4d8` \| 30.120455 | 研究生开题报告通知-中法未来.docx \| `chk_51259708eb211abdb6140208a6900417f93d2eeda624271d9938b11b0239` \| 0.808180 | 研究生开题报告通知-中法未来.docx \| `chk_51259708eb211abdb6140208a6900417f93d2eeda624271d9938b11b0239` \| 0.031010 |
| 5 | 研究生开题报告通知-中法未来.docx \| `chk_51259708eb211abdb6140208a6900417f93d2eeda624271d9938b11b0239` \| 29.515606 | 研究生开题报告通知-中法未来.docx \| `chk_6e2281d93ab1833c100058a8928c41e3ea14c7403c69edd9aa6bdf08b4d8` \| 0.789309 | 研究生开题报告通知-中法未来.docx \| `chk_6e2281d93ab1833c100058a8928c41e3ea14c7403c69edd9aa6bdf08b4d8` \| 0.031010 |

### `zf-luggage-valuables`

| Rank | BM25 | Dense | Hybrid RRF |
|---:|---|---|---|
| 1 | 中法宿舍行李寄存承诺书.docx \| `chk_bff46e958460ec323e607fed5bf7a8c527499ca4f145309f5a6c26cd1997` \| 37.534122 | 中法宿舍行李寄存承诺书.docx \| `chk_bff46e958460ec323e607fed5bf7a8c527499ca4f145309f5a6c26cd1997` \| 0.846775 | 中法宿舍行李寄存承诺书.docx \| `chk_bff46e958460ec323e607fed5bf7a8c527499ca4f145309f5a6c26cd1997` \| 0.032787 |
| 2 | 研究生开题报告通知-中法未来.docx \| `chk_c02150d239eafbd2f4e7691289c8cce974666101e208d067ea6e4efd1cd7` \| 6.945299 | 研究生开题报告通知-中法未来.docx \| `chk_c02150d239eafbd2f4e7691289c8cce974666101e208d067ea6e4efd1cd7` \| 0.725641 | 研究生开题报告通知-中法未来.docx \| `chk_c02150d239eafbd2f4e7691289c8cce974666101e208d067ea6e4efd1cd7` \| 0.032258 |
| 3 | 开题答辩分组安排.docx \| `chk_167c421fa8348381c696e9a4a50befbbfe4f92d81dd3e6ab2a1e4fc399ed` \| 3.371303 | 开题答辩分组安排.docx \| `chk_167c421fa8348381c696e9a4a50befbbfe4f92d81dd3e6ab2a1e4fc399ed` \| 0.724846 | 开题答辩分组安排.docx \| `chk_167c421fa8348381c696e9a4a50befbbfe4f92d81dd3e6ab2a1e4fc399ed` \| 0.031746 |
| 4 | 研究生开题报告通知-中法未来.docx \| `chk_51259708eb211abdb6140208a6900417f93d2eeda624271d9938b11b0239` \| 2.838826 | 研究生开题报告通知-中法未来.docx \| `chk_22b8394b800113b59328e54326b0cdf11fa78ea81e5b795da5646d8f77ab` \| 0.716619 | 研究生开题报告通知-中法未来.docx \| `chk_51259708eb211abdb6140208a6900417f93d2eeda624271d9938b11b0239` \| 0.031010 |
| 5 | 研究生开题报告通知-中法未来.docx \| `chk_6e2281d93ab1833c100058a8928c41e3ea14c7403c69edd9aa6bdf08b4d8` \| 2.100211 | 研究生开题报告通知-中法未来.docx \| `chk_51259708eb211abdb6140208a6900417f93d2eeda624271d9938b11b0239` \| 0.711695 | 研究生开题报告通知-中法未来.docx \| `chk_22b8394b800113b59328e54326b0cdf11fa78ea81e5b795da5646d8f77ab` \| 0.030777 |

### `hq-gate-control`

| Rank | BM25 | Dense | Hybrid RRF |
|---:|---|---|---|
| 1 | 关于校园防汛应急响应措施的通知.docx \| `chk_ad0a79c2844b62607ad145396e0163deafa22356ae524a76282651a861a1` \| 9.932010 | 关于校园防汛应急响应措施的通知.docx \| `chk_ad0a79c2844b62607ad145396e0163deafa22356ae524a76282651a861a1` \| 0.846979 | 关于校园防汛应急响应措施的通知.docx \| `chk_ad0a79c2844b62607ad145396e0163deafa22356ae524a76282651a861a1` \| 0.032787 |
| 2 | 关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf \| `chk_ab02af51b0971e52fdb60d18035ef98cad1cb498475c7f8f03092edd8ab6` \| 8.089318 | 关于校园防汛应急响应措施的通知.docx \| `chk_33af11b39dab812291dbb481ca355fb4c926df91a86adb201c1e55aeb188` \| 0.833427 | 关于校园防汛应急响应措施的通知.docx \| `chk_1b75db31954f07a008fdb0184b93e4769c9e42d50f3041d17b3945444acf` \| 0.031010 |
| 3 | 关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf \| `chk_1f6fb3f1b9605b15057ed3efeb6fc4353af7b3e6a56119881d96ee0403d2` \| 3.606426 | 关于校园防汛应急响应措施的通知.docx \| `chk_9cd75db33aa10828809a274381218c3837d6b3accbf47cc53cdc3980adfb` \| 0.824555 | 关于校园防汛应急响应措施的通知.docx \| `chk_9cd75db33aa10828809a274381218c3837d6b3accbf47cc53cdc3980adfb` \| 0.030798 |
| 4 | 关于校园防汛应急响应措施的通知.docx \| `chk_e1bd9c15624d29e767d805ae6cab0846e85908a3dab3dae443b9049d3b3a` \| 3.422002 | 关于校园防汛应急响应措施的通知.docx \| `chk_1b75db31954f07a008fdb0184b93e4769c9e42d50f3041d17b3945444acf` \| 0.820012 | 关于校园防汛应急响应措施的通知.docx \| `chk_33af11b39dab812291dbb481ca355fb4c926df91a86adb201c1e55aeb188` \| 0.030018 |
| 5 | 关于校园防汛应急响应措施的通知.docx \| `chk_1b75db31954f07a008fdb0184b93e4769c9e42d50f3041d17b3945444acf` \| 3.422002 | 关于校园防汛应急响应措施的通知.docx \| `chk_be33be0cdf8c85c995c79288fdd0f743bb2e7572c0ee01fd8c371db9e847` \| 0.818231 | 关于校园防汛应急响应措施的通知.docx \| `chk_be33be0cdf8c85c995c79288fdd0f743bb2e7572c0ee01fd8c371db9e847` \| 0.029877 |

## Findings and limitations

- No functional retrieval failure was observed.
- All three modes ranked a relevant file first for all three cases.
- All expected terms were covered in each mode's top five.
- No department-scope leakage occurred.
- Dense retrieval used real SiliconFlow BGE-M3 vectors; BM25 and Hybrid used the same corpus, queries, scope, and final TopK.
- Hybrid latency was measured after earlier searches and therefore benefited from a warm local Elasticsearch cache; it should not be interpreted as intrinsically faster than either component.
- The sample contains only three selected QA cases. Full quality-gate thresholds still require the controlled full evaluation and must not be inferred from this result.
