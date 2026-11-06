# Gate 11A.6.8: Embedding Quality Review and Baseline Freeze

## 1. Executive summary

This review accepts Gate 11A.6.7 as the current **controlled Campus Retrieval regression baseline**:

- 7 frozen source documents
- 25 post-parser-fix chunks
- all 10 unchanged controlled QA cases
- real SiliconFlow `BAAI/bge-m3` embeddings with 1024 dimensions
- Elasticsearch BM25, dense retrieval, and Hybrid + RRF
- zero provider failures, retrieval failures, or department-scope leaks

The observed results satisfy every proposed controlled-evaluation threshold in this document. This is sufficient to freeze a regression reference, but it is **not production-quality proof**: ten QA cases cover only two departments, do not represent production traffic, and provide no load, tail-latency, drift, multilingual, adversarial, or long-tail evidence.

Accordingly:

- **Embedding Baseline Review: PASS**
- **Controlled Quality Criteria: PROPOSED**
- **Real Embedding Quality Gate: PENDING REVIEW**

Only a human architecture/product owner may approve these proposed thresholds or promote the production quality gate.

## 2. Evidence and traceability

The review used these actual reports:

| Gate | Scope | Role in this review | Report SHA-256 |
|---|---|---|---|
| 11A.6.4 | 7 documents, 34 chunks, selected 3 QA | Real-provider and retrieval-chain smoke evidence only | `f3a8dde16ffcddcc1f4ba98200ae4d68986921f7727203a319807d1626af11d3` |
| 11A.6.5 | 7 documents, 34 chunks, all 10 QA | Historical pre-parser-fix comparison | `80366f46afd94953fcdb6fc02d974ac523ec55e007711688fadcd6aa25861ae0` |
| 11A.6.7 | 7 documents, 25 chunks, all 10 QA | **Current primary baseline evidence** | `1fbd8ed7ca79de46150695c1fdf9f9a88b559d8ab01b3c04b7732cced629c332` |

Reports:

- `docs/migration/gate-11a6-retrieval-evaluation.md`
- `docs/migration/gate-11a6-expanded-evaluation.md`
- `docs/migration/gate-11a6-post-parser-retrieval-evaluation.md`

The 34-chunk results are not the current baseline. They remain useful only for before/after analysis. Deterministic test-double results in unit and integration tests validate mechanics and failure handling; they are explicitly excluded from semantic-quality evidence.

## 3. Historical evaluation comparison

| Gate | Real model | Documents | Chunks | QA | BM25 R@5 / MRR / NDCG@5 | Dense R@5 / MRR / NDCG@5 | Hybrid R@5 / MRR / NDCG@5 |
|---|---|---:|---:|---:|---|---|---|
| 11A.6.4 | BGE-M3 | 7 | 34 | 3 | 1 / 1 / 1 | 1 / 1 / 1 | 1 / 1 / 1 |
| 11A.6.5 | BGE-M3 | 7 | 34 | 10 | 1 / 1 / 1 | 1 / 1 / 0.9850 | 1 / 1 / 1 |
| 11A.6.7 | BGE-M3 | 7 | 25 | 10 | 1 / 1 / 1 | 1 / 1 / 0.9850 | 1 / 1 / 1 |

Gate 11A.6.4 cannot support the baseline by itself because it used only three selected cases. Gates 11A.6.5 and 11A.6.7 both used all ten cases, but only Gate 11A.6.7 used the corrected parser output and regenerated chunk identities and embeddings.

## 4. Parser-fix impact

Verified facts:

- The original PDF extraction contained `涉水拍\n照`.
- Gate 11A.6.6 repaired PDF visual-line reconstruction without inventing source text.
- The controlled corpus changed from 34 to 25 chunks.
- `hq-typhoon-outdoor` expected-term coverage improved from 2/3 to 3/3.
- BM25, Dense, and Hybrid all ranked the relevant typhoon PDF first after the repair.
- Aggregate Recall@5, MRR, and NDCG@5 did not regress.

Analysis:

- The improvement is attributable to parser/content reconstruction, not to a new embedding model or retrieval parameter change.
- Identical aggregate metrics across different chunk structures do not prove model improvement; they demonstrate stability on this dataset.
- Old chunk IDs, vectors, and 34-chunk indexes must not be reused as the current baseline.

## 5. Current measured quality

### Aggregate metrics

| Mode | Recall@5 | MRR | NDCG@5 | Average latency | P95 latency | Failure rate | Scope leaks |
|---|---:|---:|---:|---:|---:|---:|---:|
| BM25 | 1.0000 | 1.0000 | 1.0000 | 5.719 ms | 8.968 ms | 0% | 0 |
| Dense | 1.0000 | 1.0000 | 0.9850 | 7.516 ms | 8.447 ms | 0% | 0 |
| Hybrid + RRF | 1.0000 | 1.0000 | 1.0000 | 11.800 ms | 13.629 ms | 0% | 0 |

Latency is an observed local test-environment value, not an approved SLA.

### Department slices

| Department | Cases | Mode | Recall@5 | MRR | NDCG@5 |
|---|---:|---|---:|---:|---:|
| `dept_zfxy` | 6 | BM25 | 1.0000 | 1.0000 | 1.0000 |
| `dept_zfxy` | 6 | Dense | 1.0000 | 1.0000 | 1.0000 |
| `dept_zfxy` | 6 | Hybrid | 1.0000 | 1.0000 | 1.0000 |
| `dept_hqaq` | 4 | BM25 | 1.0000 | 1.0000 | 1.0000 |
| `dept_hqaq` | 4 | Dense | 1.0000 | 1.0000 | 0.9626 |
| `dept_hqaq` | 4 | Hybrid | 1.0000 | 1.0000 | 1.0000 |

Dense NDCG's small difference is caused by ordering across the two explicitly relevant documents in one headquarters/safety case. It does not affect Recall@5 or first-relevant rank. Hybrid restores NDCG@5 to 1.0 on this dataset.

## 6. Proposed controlled evaluation thresholds

These thresholds are **proposed regression-gate criteria**, not an approved production SLA.

| Category | Criterion | Proposed threshold | Current result | Meets proposal | Meaning and rationale |
|---|---|---:|---:|---|---|
| Retrieval quality | Hybrid Recall@5 | >= 0.95 | 1.0000 | Yes | At most a small controlled-set miss budget while protecting top-five answer coverage. |
| Retrieval quality | Hybrid MRR | >= 0.95 | 1.0000 | Yes | Requires the first relevant document to remain near the top, not merely somewhere in Top 5. |
| Retrieval quality | Hybrid NDCG@5 | >= 0.95 | 1.0000 | Yes | Protects ordering across explicitly judged relevant documents. |
| Retrieval quality | Dense Recall@5 | >= 0.95 | 1.0000 | Yes | Ensures the semantic leg remains independently useful rather than relying entirely on BM25. |
| Retrieval quality | Dense MRR | >= 0.95 | 1.0000 | Yes | Detects semantic ranking regressions that Recall alone can hide. |
| Retrieval quality | Dense NDCG@5 | >= 0.95 | 0.9850 | Yes | Allows the observed minor multi-document ordering variance while still requiring strong ordering quality. |
| Retrieval regression | BM25 Recall@5 / MRR / NDCG@5 | each >= 0.95 | 1 / 1 / 1 | Yes | Parser, analyzer, and mapping changes must not silently damage the lexical safety net. |
| Content integrity | Controlled expected-term coverage | 100% | 100% | Yes | Detects parser/chunker text loss; it supplements rather than replaces document-level relevance. |
| Security | Department scope leakage | exactly 0 | 0 | Yes | Cross-department disclosure is a security failure, not an averageable quality tradeoff. |
| Availability | Retrieval failure rate | exactly 0% | 0% | Yes | The controlled suite is deterministic and small; any execution failure requires investigation. |
| Provider integrity | Provider failures | exactly 0 | 0 | Yes | Invalid count, dimension, non-finite vector, HTTP, and timeout failures must fail closed. |
| Corpus integrity | Frozen corpus identity | 7 documents / 25 chunks / 10 QA | 7 / 25 / 10 | Yes | Prevents accidental evaluation against stale 34-chunk or partial data. |

Why 0.95: it is strict enough to reject meaningful quality regressions and is below, rather than fitted exactly to, the observed perfect or near-perfect results. It does not relax the only observed lower metric, Dense NDCG@5 = 0.9850. Because the dataset has only ten questions, a single miss changes Recall by 0.10; therefore threshold crossing is coarse and every individual failure still requires case-level review.

### Gate interpretation

- A future result below a proposed threshold should fail the controlled regression evaluation pending investigation.
- Passing all thresholds proves only that the candidate did not materially regress on this frozen controlled set.
- Security leakage and execution failure are hard failures even when aggregate relevance metrics pass.
- Thresholds must not be lowered after seeing a failing candidate merely to permit promotion.

## 7. Production acceptance criteria

Production acceptance remains **PENDING**. The current data cannot justify production SLA numbers.

Before production approval, the project should define and obtain human approval for:

1. A larger, adjudicated dataset covering all departments, document types, conflicting versions, ambiguous queries, paraphrases, multilingual inputs, negative/no-answer cases, and adversarial scope attempts.
2. Per-department and per-intent minimum sample sizes and thresholds; macro averages must not hide a weak slice.
3. Production-like latency and availability SLOs measured under representative concurrency, index size, cold/warm cache states, and provider rate limits.
4. Provider timeout, quota, cost, and regional availability limits plus observable failure budgets.
5. Continuous drift monitoring for document, query, model, parser, and chunk-distribution changes.
6. Security validation using the real MySQL Fact Validator, auth scopes, revoked scopes, and cross-department attack cases.
7. Shadow/gray-release evidence, rollback criteria, alerting, and incident ownership.
8. A defined review cadence and named approver for model or retrieval-strategy changes.

No production acceptance threshold or SLA is approved by this document.

## 8. Frozen controlled baseline

Baseline identifier for documentation and future comparison:

`campus-retrieval-bge-m3-gate-11a67-25c`

This identifier is documentary; it is not a new runtime configuration value.

### Embedding

| Field | Frozen value | Source |
|---|---|---|
| Runtime enablement | `true` in `configs/config.json`; constructor default remains safely disabled | runtime configuration and `internal/config/config.go` |
| Provider configuration | `openai_compatible`, SiliconFlow endpoint | `configs/config.json`, `internal/config/config.go` |
| Model | `BAAI/bge-m3` | configuration and Gate 11A.6.7 |
| Dimension | 1024 | configuration, provider validation, ES mapping, Gate 11A.6.7 |
| Similarity | cosine | `internal/campus/publishing/elasticsearch_store.go` |
| Input version | `campus-title-section-content-v1` | `publishing.EmbeddingInputVersionV1` |
| Input construction | title + section hierarchy + chunk content | `publishing.EmbeddingInput` |

### Retrieval

| Field | Frozen value |
|---|---:|
| Default mode | `hybrid` |
| BM25 TopK | 20 |
| Dense TopK | 20 |
| Fusion TopK | 30 |
| Rerank TopK | 20 |
| Final TopN | 5 |
| RRF K | 60 |
| BM25 fields | `title^3`, `section_path^2`, `content` |

`Rerank TopK = 20` preserves the candidate boundary. It does not mean an external reranker was enabled or evaluated in this gate.

### Index and facts

| Field | Frozen value |
|---|---|
| Configured versioned index | `monashmate-campus-chunks-v3` |
| Text analyzer | CJK on title, section path, and content |
| Dense vector | 1024 dimensions, indexed, cosine similarity |
| Metadata guard | model + dimension + input-version filters |
| Source of truth | MySQL Campus Fact Plane |
| Online fact validity | active status; `effective_at <= AsOf`; `expires_at > AsOf` |
| Department security | requested scope filtered and revalidated by the MySQL batch Fact Validator |

The configured index name is recorded from code and `configs/config.json`; this review did not create, mutate, or switch that index or any alias.

### Parser and chunker

| Field | Frozen value |
|---|---|
| Parser implementation | Gate 11A.6.6 PDF same-page visual-line reconstruction |
| Parser Strategy Version | **Not defined in current code** |
| Parser implementation SHA-256 | `15399c7d8c8cfe75174b8695bc0417fc46e7c9aa12c6244b24c91627f0739212` |
| Chunker Strategy Version | `campus-v1` |
| Chunker implementation SHA-256 | `18438e74e7c48cfd68535756a861f16ebfcd3ef3a1b6e11ff118ed9505b497be` |
| Chunk sizes | min 300, target 450, max 600 |
| Controlled corpus | 7 documents / 25 chunks |

An explicit Parser Strategy Version is pending. This review does not invent one.

### Git and reproducibility

- Branch: `migration/monashmate-go`
- HEAD during review: `f62b44ec9608788c07e23e4a0e7d4363522c5f28`
- `configs/config.json` SHA-256: `9be82d04721d46ef4373fa1656e98aaf541e519c76d0afe3ce6bffa346eb9028`
- Embedding/publishing model constants SHA-256 (`internal/campus/publishing/model.go`): `a3cd0145f999eee6ee1c099d3e4361f1f98bc1547deb7adc20bb93ba6ebbf8a3`

Important limitation: the Gate 11A.6.6 parser fix and the evaluation reports were uncommitted when this review was written. Therefore HEAD alone cannot reproduce the 25-chunk baseline. The file fingerprints above make the reviewed working-tree snapshot identifiable, but a future approved commit and explicit Parser Strategy Version are required before calling this an immutable release baseline.

## 9. Scope-security review

Verified in the current implementation:

- Elasticsearch BM25 and kNN requests include department filters.
- Retrieval candidates are batch validated again through `ValidateChunks`.
- The MySQL online query requires the chunk department to be within the allowed scope.
- It joins chunks to document/version ownership.
- It requires `status = active`, effective time not in the future, and expiry after `AsOf`.
- Gate 11A.6.7 observed zero scope leaks across 30 mode/query executions.

The Gate 11A.6.7 in-memory controlled evaluator verified filtering behavior without database writes. Existing MySQL integration tests are separate evidence for authoritative SQL enforcement; the controlled retrieval metric alone is not a substitute for those tests.

## 10. Limitations and known risks

1. Ten questions across two departments are statistically small and subject to 0.10 Recall steps.
2. Six cases are `dept_zfxy` and four are `dept_hqaq`; five other frozen department identities have no semantic-quality cases here.
3. Expected terms help detect text loss but are not full semantic relevance judgments.
4. Document-level binary judgments do not evaluate passage completeness, answer faithfulness, citation correctness, or no-answer calibration.
5. Local Elasticsearch latency is not representative of production load or network conditions.
6. Provider price, quota, throttling, and long-duration failure rates were not measured.
7. External reranking and Agent LLM behavior are outside this baseline.
8. Parser versioning is implicit and the reviewed parser change remains uncommitted.
9. The configured production-candidate index was not rebuilt or switched in this review.

## 11. Freeze and change-control policy

This freeze is a comparison baseline, not a permanent ban on upgrades. Any change to the following requires a fresh controlled regression evaluation against this baseline:

- embedding provider, model, dimension, endpoint behavior, or input version;
- parser behavior or future Parser Strategy Version;
- chunker strategy or size parameters;
- index mapping, analyzer, vector similarity, or metadata filters;
- BM25/Dense candidate limits, RRF K, Final TopN, or retrieval mode;
- relevance judgments, controlled source documents, or QA dataset.

The new report must identify intentional corpus changes, use regenerated vectors where identities changed, preserve security hard-fail criteria, compare every aggregate and department slice, and retain the prior report rather than overwrite it.

## 12. Recommendations

1. Have the human owner approve or revise the proposed controlled thresholds.
2. Commit the parser fix, its regression tests, and evaluation reports in a clean, scoped local commit when authorized.
3. Add an explicit Parser Strategy Version before the next parser behavior change.
4. Expand adjudicated QA coverage before setting production acceptance thresholds.
5. Keep the full Real Embedding Quality Gate pending until production criteria and an approver are recorded.

## 13. Final status

- `EMBEDDING BASELINE REVIEW: PASS`
- `CONTROLLED QUALITY CRITERIA: PROPOSED`
- `REAL EMBEDDING QUALITY GATE: PENDING REVIEW`
- `EXTERNAL MODEL API REQUESTS: 0`
- `ELASTICSEARCH CHANGES: 0`
- `MYSQL WRITES: 0`
- `REDIS WRITES: 0`
- `COMMIT: NO`
- `PUSH: NO`
