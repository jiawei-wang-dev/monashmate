# Gate 11A.6.5: BGE-M3 Expanded Real Embedding Evaluation

## Status

- **Expanded Evaluation: PASS**
- **Real Embedding Quality Gate: PENDING REVIEW**

The complete controlled 7-document, 34-chunk, 10-query evaluation executed successfully with real SiliconFlow BGE-M3 embeddings. The repository defines evidence-completeness and metric-range validation, but no numerical retrieval-quality threshold. This report therefore does not promote the full Real Embedding Quality Gate without human review.

## Git and workspace

- Branch: `migration/monashmate-go`
- HEAD: `f62b44ec9608788c07e23e4a0e7d4363522c5f28`
- Gate 11A.6.2 provider changes remained uncommitted and unchanged.
- Existing Production Hardening changes remained uncommitted and unchanged.
- The Gate 11A.6.4 report remained unchanged; SHA-256 after this run: `f3a8dde16ffcddcc1f4ba98200ae4d68986921f7727203a319807d1626af11d3`.
- No Git index changes, commit, push, reset, clean, stash, or restore were performed.
- The two protected untracked files were not read, modified, staged, or committed.

## Corpus verification

The evaluation used the same controlled source declared by `testdata/campus-documents/manifest.json`:

1. All seven source assets were read from the sibling `wenshu-project` repository.
2. Every asset matched the manifest SHA-256.
3. The existing isolated Python PDF/DOCX parser and Go normalization were used.
4. The existing `campus-v1` chunker was used with `min=300`, `target=450`, and `max=600`.
5. Stable chunk IDs were derived from the same version identity, chunk index, strategy version, and content hash used by Gate 11A.6.4.

Verified corpus:

- Documents: **7**
- Chunks: **34**
- Departments: `dept_zfxy` and `dept_hqaq`
- Embedding input version: `campus-title-section-content-v1`

The `watchops_campus_test` database contained no Campus tables, so it was inspected read-only and not used or modified. The permitted in-memory Parser/Chunker fallback supplied the complete corpus.

## Embedding cache decision

No vectors were reused:

- Gate 11A.6.4 temporary index returned HTTP 404.
- No persisted local embedding cache was present.
- No candidate cache could be verified against chunk ID, content hash, model, dimension, input version, vector completeness, and finite-value requirements.
- No production or unknown-version index was read.

The 34 document embeddings were therefore regenerated in two batches. The ten query embeddings were generated in one batch.

## Provider and indexing

| Item | Result |
|---|---:|
| Provider | SiliconFlow |
| Model | `BAAI/bge-m3` |
| Dimension | 1024 |
| Document requests | 2 (`17 + 17`) |
| Query requests | 1 (`10` queries) |
| Total API requests | 3 |
| Provider failures | 0 |
| Document batch latency | 662.381 ms; 209.458 ms |
| Query batch latency | 399.945 ms |
| NaN / Inf | none |
| ES indexing latency | 1189.076 ms |
| Indexed chunks | 34 |
| Matching embedding metadata | 34 |
| Token usage | not exposed by the current provider response model |

No retry, Reranker API, Department LLM, Global LLM, or Agent call occurred.

## Elasticsearch isolation

- Endpoint: local Docker Elasticsearch 9.2.6 bound to `127.0.0.1:9200`
- Temporary index: `campus-bge-m3-gate-11a65-test`
- Mapping: existing Campus v3 mapping
- Dense vector mapping: `dims=1024`, `similarity=cosine`
- Analyzer: CJK
- BM25 fields: `title^3`, `section_path^2`, `content`
- Alias changes: none
- Existing campus indexes before the run: none
- Existing campus indexes after the run: none
- Temporary index after cleanup: HTTP 404
- MySQL writes: none

## Ground truth and metric semantics

All ten cases came unchanged from `testdata/eval/real_document_qa.json`.

- Recall@5, MRR, and NDCG@5 use the repository's existing `evaluation.Calculate` implementation.
- `relevant_files` supplies explicit binary document-level relevance judgments.
- Repeated chunks from one relevant file receive NDCG credit only once.
- `expected_terms` is a supplemental content-coverage check, not an independent semantic-relevance judgment.

## QA inventory and top-five outcome

“Relevant@1” means a file listed in the original `relevant_files` judgment was the first result. Each mode returned up to five chunks; all returned chunks matched the expected department. Detailed source/chunk rankings were inspected during execution. The table records the quality-relevant Top-5 outcome without treating expected-term matching as ground truth.

| ID | Department | Query | Relevant document(s) | Expected terms | BM25 Top 5 | Dense Top 5 | Hybrid Top 5 |
|---|---|---|---|---|---|---|---|
| `zf-open-proposal-word-count` | `dept_zfxy` | 双学位硕士研究生的开题报告字数要求是多少？ | 研究生开题报告通知-中法未来.docx | 不少于5000字 | Relevant@1; terms 1/1 | Relevant@1; terms 1/1 | Relevant@1; terms 1/1 |
| `zf-literature-count` | `dept_zfxy` | 开题文献综述需要阅读多少篇文献，其中外文多少篇？ | 研究生开题报告通知-中法未来.docx | 不少于30篇；不少于15篇 | Relevant@1; terms 2/2 | Relevant@1; terms 2/2 | Relevant@1; terms 2/2 |
| `zf-proposal-deadline` | `dept_zfxy` | 研究生最晚什么时候要在系统录入开题信息？ | 研究生开题报告通知-中法未来.docx | 2026年7月10日前 | Relevant@1 | Relevant@1 | Relevant@1 |
| `zf-defense-location` | `dept_zfxy` | 中法未来科技学院研究生开题答辩地点在哪里？ | 开题答辩分组安排.docx | 教学一号楼2001 | Relevant@1 | Relevant@1 | Relevant@1 |
| `zf-luggage-valuables` | `dept_zfxy` | 宿舍寄存行李中能否存放电子产品和学位证书？ | 中法宿舍行李寄存承诺书.docx | 不包含；电子产品；学位证书 | Relevant@1 | Relevant@1 | Relevant@1 |
| `zf-assessment-count` | `dept_zfxy` | 心理测评登录后需要完成几个测评？ | 心理测评操作说明.pdf | 3个测评 | Relevant@1 | Relevant@1 | Relevant@1 |
| `hq-emergency-phone` | `dept_hqaq` | 校园24小时应急电话是多少？ | 防汛通知；暴雨提醒 | 0571-28881110 | Relevant@1 | Relevant@1 | Relevant@1 |
| `hq-venue-close-time` | `dept_hqaq` | 防汛响应期间文体场馆和图书馆从什么时候暂停开放？ | 关于校园防汛应急响应措施的通知.docx | 8月15日8:00起 | Relevant@1; terms 1/1 | Relevant@1; terms 1/1 | Relevant@1; terms 1/1 |
| `hq-gate-control` | `dept_hqaq` | 防汛期间车辆可以从哪些校门通行？ | 关于校园防汛应急响应措施的通知.docx | 西门；东门 | Relevant@1; terms 2/2 | Relevant@1; terms 2/2 | Relevant@1; terms 2/2 |
| `hq-typhoon-outdoor` | `dept_hqaq` | 台风影响期间可以外出围观风雨或涉水拍照吗？ | 关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf | 非必要不外出；杜绝围观风雨；涉水拍照 | Relevant@1; terms 2/3 | Relevant@1; terms 2/3 | Relevant@1; terms 2/3 |

For `hq-typhoon-outdoor`, the relevant PDF was ranked first in every mode. The exact expected string `涉水拍照` was not found because the extracted PDF text/title was split or truncated at `涉水拍`; this is a Parser/text-normalization issue, not a document-retrieval miss.

## Macro metrics

Existing parameters were unchanged: BM25 TopK 20, Dense TopK 20, Fusion TopK 30, final TopK 5, and RRF `k=60`.

| Mode | Cases | Recall@5 | MRR | NDCG@5 | Average latency | p95 latency | Failures | Failure rate |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| BM25 | 10 | 1.0000 | 1.0000 | 1.0000 | 6.503 ms | 9.460 ms | 0 | 0% |
| Dense | 10 | 1.0000 | 1.0000 | 0.9850 | 12.828 ms | 39.509 ms | 0 | 0% |
| Hybrid (BM25 + Dense + RRF) | 10 | 1.0000 | 1.0000 | 1.0000 | 15.141 ms | 18.765 ms | 0 | 0% |

Dense matched BM25 on Recall@5 and MRR. Its NDCG@5 was lower by `0.01497`, caused by ranking across the two explicitly relevant files in the `dept_hqaq` subset. Hybrid restored NDCG@5 to 1.0 and did not regress Recall@5 or MRR.

## Department metrics

| Department | Cases | Mode | Recall@5 | MRR | NDCG@5 |
|---|---:|---|---:|---:|---:|
| `dept_zfxy` | 6 | BM25 | 1.0000 | 1.0000 | 1.0000 |
| `dept_zfxy` | 6 | Dense | 1.0000 | 1.0000 | 1.0000 |
| `dept_zfxy` | 6 | Hybrid | 1.0000 | 1.0000 | 1.0000 |
| `dept_hqaq` | 4 | BM25 | 1.0000 | 1.0000 | 1.0000 |
| `dept_hqaq` | 4 | Dense | 1.0000 | 1.0000 | 0.9626 |
| `dept_hqaq` | 4 | Hybrid | 1.0000 | 1.0000 | 1.0000 |

Department-scope leaks: **0**.

## Comparison with Gate 11A.6.4

| Evaluation | Cases | BM25 R@5 / MRR / NDCG | Dense R@5 / MRR / NDCG | Hybrid R@5 / MRR / NDCG |
|---|---:|---|---|---|
| Gate 11A.6.4 | 3 | 1 / 1 / 1 | 1 / 1 / 1 | 1 / 1 / 1 |
| Gate 11A.6.5 | 10 | 1 / 1 / 1 | 1 / 1 / 0.9850 | 1 / 1 / 1 |

The expanded set exposed a small Dense ordering difference that the three-case sample could not show. It did not expose a Recall@5, first-relevant-rank, failure-rate, or department-scope regression.

Latency should not be compared as a benchmark between gates: the local Elasticsearch cache, query order, JVM state, and sample composition differed.

## Findings and recommendations

1. The real BGE-M3 Dense chain is functioning over the complete controlled corpus.
2. Hybrid preserves the perfect BM25 document-level metrics on this dataset while adding semantic retrieval coverage.
3. The `dept_hqaq` Dense NDCG difference should be retained as a regression baseline rather than hidden by a new threshold.
4. The PDF extraction split in `hq-typhoon-outdoor` should be tracked as Parser/normalization quality work; it must not be misclassified as a retrieval failure.
5. The project currently has no approved numerical quality threshold. Human review should decide whether these 10-case metrics are sufficient evidence for the Real Embedding Quality Gate or whether a larger adjudicated dataset is required.
6. This controlled dataset is not production-scale evidence and should not be presented as such.
