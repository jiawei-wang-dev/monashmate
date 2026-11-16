# Campus runtime acceptance — real provider results

Date: 2026-11-17 (Australia/Melbourne). Task baseline: `015ce791ebc8ea342b8efa8ab4bb51016b3801a1`; branch `migration/monashmate-go`. These evaluations ran against the Stage 3 working tree after `036ba61`, before its local commit. This report records controlled engineering acceptance and model failures; it does not approve production rollout.

## Environment and corpus

Only cold-cloned local test services were used: MySQL 8.4.13 (`127.0.0.1:23306`), Redis 7.4.9 (`26379`), Elasticsearch 9.2.6 (`29200`). Database `monashmate_preview_test`, index `monashmate-campus-publish-acceptance-test`. Original volumes, source databases and original indexes were not written. The original containers remain stopped; unrelated projects were not stopped.

The effective corpus is **35 English Monash policy summaries / 59 authoritative active chunks**, across seven departments. The projection also contains archived/pending material, rejected by MySQL active/time/scope validation. This is not the historical seven-document/25-chunk Chinese frozen corpus; that manifest and all frozen queries remain unchanged. One labelled legacy synthetic upload and this run's publication fixture were archived only in the clone, through the real API.

## Controlled contracts and meaning

LLM evaluation uses all eleven unmodified `campus_release_v2.json` cases. Reranker comparison uses all seven unmodified `monash_english_preview_qa.json` cases. Exact fixture hashes and IDs are pinned in `internal/campus/evalcontract`. Every expected fact, document title, outcome, permission behavior and scope check comes from the existing fixtures. No acceptance threshold was lowered.

`functional PASS` means existing replay expectations passed, including permitted grounded fallback. A real LLM case additionally needs actual qualifying provider calls and no SDK/provider failure. Thus a correct excerpt answer is not proof that a department LLM executed. The current department runner deliberately short-circuits to governed evidence when coverage is sufficient: the complete runs recorded **zero department-model calls**. Consequently department LLM admission remains blocked, regardless of functional correctness. Testing its model generation path separately is still required; disabling the production fast path merely to obtain a PASS was not done.

## Model comparison

User approval covered CNY 5 total and at most 200 LLM requests, followed by explicit permission to evaluate faster models and to resume with a paid channel after a 429. Prices were checked from the [official price list](https://www.siliconflow.cn/pricing): Qwen3.8 input/output CNY 3/12 per million tokens; free Qwen3-8B and Qwen3.5-4B CNY 0; paid Pro/Qwen2.5-7B CNY 0.35/0.35; MoE Qwen3-30B-A3B-Instruct-2507 CNY 0.7/2.8. BGE-M3 and BGE reranking were listed free. Qwen3.5-4B was not called.

| Model | Functional checks | Mean complete graph latency | Strict department / global passed cases |
| --- | --- | --- | --- |
| Qwen3.8-27B | 2/11 | 16.194 s | 0/11 / 0/11 |
| Pro/Qwen2.5-7B-Instruct | 2/11 | 4.841 s | 0/11 / 1/11 |
| Qwen3-30B-A3B-Instruct-2507 | 9/11 | 9.343 s | 2/11 / 5/11 |

These small sequential runs are diagnostic, not statistically controlled performance benchmarks: the host was heavily loaded, caches warmed, and model outputs vary. They do not establish a production P95 or justify a production model switch. The MoE model is selected **only for the local preview candidate**, not the production configuration. Three intent probes used the same transcript, multi-department and ambiguous queries; the paid 7B and MoE candidates both misclassified the ambiguous intent in the probe, which is retained as a failure. The full graph can still safely ask for clarification using its low-confidence policy.

The first budget-proxy request returned HTTP 400 because a loopback hostname caused the existing client to include SiliconFlow-incompatible `dimensions`. The provider-specific proxy now removes that parameter for BGE-M3; internal response count/1024/finite-value checks remain. A settled HTTP 400 was explicitly resumed without resetting usage. Later the free 8B channel succeeded twice (3.716 s and 1.828 s upstream), then returned 429: all model traffic stopped. The user explicitly authorized paid-channel continuation. There was no automatic model retry or budget reset; the 429 remains in the ledger.

### Reranker: identical candidates, real embeddings, authoritative facts

| Mode | Recall@5 | MRR | NDCG@5 |
| --- | --- | --- | --- |
| Hybrid + RRF | 1.0000 | 0.9286 | 0.9473 |
| Hybrid + external BGE Reranker | 1.0000 | 1.0000 | 1.0000 |

All seven cases applied the real external provider, with zero scope violations or provider failures. Payslip relevance improved from rank 2 to 1; the other six first-relevant ranks stayed at 1. Relevance is the existing filename-based binary judgement, not a comprehensive human semantic assessment. Each pair reuses the same real query vector and cached BM25/dense candidates; IDs and content are still hydrated/validated from MySQL. Per-case Top 5, source ranks and timings are in the attached JSON evidence. Baseline timing includes initial vector/search cost, while the rerank branch reuses them, so the two raw latency columns are not a fair end-to-end speed comparison.

### Remaining model failures

The MoE candidate passed 9/11 functional cases; follow-up transcript context and the combined transcript/refund answer still fail existing expectations. Four SDK calls exceeded node budgets or failed the model adapter. Strict global evidence passes only 5/11; strict department evidence passes 2/11 non-answer control cases, with no model calls. Neither LLM gate passes. Production acceptance remains blocked by these issues. There is no newly certified full embedding-quality gate: actual embedding generation, 1024 dimensions and real retrieval were exercised, but this run did not recreate the historical embedding-quality report.

## Publication and permissions

A unique, explicitly labelled non-policy Markdown fixture was uploaded by `jwc_admin` to Academic Affairs. Real parser/chunker, BGE-M3, Outbox, Redis consumer group, ES Bulk/count validation and activation completed; database state was `processed / active / 1 chunk`, and the returned vector was 1024-dimensional. ES 9.2 excludes vectors from `_source` by default, so verification explicitly requested `_source.exclude_vectors=false`, following [Elastic's documentation](https://www.elastic.co/docs/reference/elasticsearch/mapping-reference/dense-vector). The fixture was then archived via the API. No source policy was overwritten. Cross-department archive returned HTTP 403.

The first publication attempts safely retained the target pending during ES timeouts, then the existing retry/idempotence path completed without a partial activation. The native worker was restarted with the same stream/group. The initial polling client was interrupted during API restart; the same job/document was inspected to finish acceptance, without uploading another fixture. See `publication-acceptance.json` for stable IDs. Its elapsed value measures final verification/cleanup only, not initial publication duration.

## Engineering validation

- `gofmt` and `git diff --check`: PASS.
- `go vet ./...`: PASS.
- Full offline `go test -count=1 ./...` (bounded local build parallelism): 1057 test cases passed, 0 failed, 23 tests skipped for absent opt-in dependencies. Skips are not real-service PASS. Targeted tests were repeated after the probe/timeout additions.
- Race: bootstrap, Campus retrieval, rerank, learning, readiness and real-eval CLI PASS. macOS linker emitted LC_DYSYMTAB warnings; tests still completed successfully, with no race detector findings.
- Budget proxy: nine local HTTP/accounting tests PASS, including fractional paid pricing, preserved usage, 429 explicit resume, refusal to resume auth failures, key redaction, concurrent admission and free-LLM request counting.
- Real MySQL/Redis/ES publishing pipeline PASS; real MySQL/ES stale-fact/scope retrieval PASS. Earlier attempts failed at five-second cold ES deadlines. Only integration-test dependency deadlines changed to 15 seconds / two-minute overall; assertions and runtime defaults remain unchanged. The real test databases are separate from the preview database and are disposable.
- Four Playwright desktop interaction/API-contract tests PASS; Next production build PASS. These browser tests mock HTTP fixtures and never count as real provider quality evidence.
- Real browser preview independently verified all three logins, department navigation restrictions, policy filters/versions and opening/saving feedback classification. The initial Qwen3.8 chat returned 504; the model comparison above was initiated in response. Final MoE preview chat returned HTTP 200 in 11.404 seconds, with the official library citation. The same conversation and source were recovered after reload. Department-admin navigation showed only Academic Affairs; the system admin opened a real feedback trace and saved its existing classification successfully.

## Artifacts and final state

JSON evidence is in `evidence/runtime-acceptance-20261117/`. It contains only public controlled queries, policy excerpts, response statistics and test identifiers; no vectors, API keys, authorization headers or connection passwords. Detailed failed attempts and process logs remain outside Git under `/tmp/monashmate-runtime-acceptance-20261117/`.

**Engineering acceptance: PASS. External reranker controlled gate: PASS. Real department/global LLM gates: BLOCKED. Production rollout: NOT APPROVED.**

### Qwen3.8-27B

| Case | Functional result | Latency | Reasons |
| --- | --- | --- | --- |
| release-v2-transcript | FAIL | 25057 ms | required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch, graph_execution_failed |
| release-v2-library | FAIL | 25039 ms | required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch, graph_execution_failed |
| release-v2-refund | FAIL | 25071 ms | required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch, graph_execution_failed |
| release-v2-payslip | FAIL | 19918 ms | required_fact_missing, required_fact_missing, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-modules | FAIL | 25045 ms | required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch, graph_execution_failed |
| release-v2-exchange | PASS | 15184 ms | — |
| release-v2-maintenance | FAIL | 25032 ms | required_fact_missing, required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch, graph_execution_failed |
| release-v2-follow-up-transcript | FAIL | 22 ms | required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-cross-department | FAIL | 11099 ms | required_fact_missing, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-clarification | FAIL | 2650 ms | outcome_mismatch |
| release-v2-permission-denied | PASS | 4013 ms | — |
### Pro/Qwen2.5-7B-Instruct

| Case | Functional result | Latency | Reasons |
| --- | --- | --- | --- |
| release-v2-transcript | FAIL | 2579 ms | required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-library | PASS | 13321 ms | — |
| release-v2-refund | FAIL | 1999 ms | required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-payslip | PASS | 8816 ms | — |
| release-v2-modules | FAIL | 1566 ms | required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-exchange | FAIL | 1338 ms | required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-maintenance | FAIL | 2104 ms | required_fact_missing, required_fact_missing, required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-follow-up-transcript | FAIL | 4518 ms | required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-cross-department | FAIL | 11461 ms | required_fact_missing, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-clarification | FAIL | 3303 ms | outcome_mismatch |
| release-v2-permission-denied | FAIL | 2245 ms | permission_denial_not_enforced |
### Qwen3-30B-A3B-Instruct-2507

| Case | Functional result | Latency | Reasons |
| --- | --- | --- | --- |
| release-v2-transcript | PASS | 15241 ms | — |
| release-v2-library | PASS | 11037 ms | — |
| release-v2-refund | PASS | 13818 ms | — |
| release-v2-payslip | PASS | 12635 ms | — |
| release-v2-modules | PASS | 10569 ms | — |
| release-v2-exchange | PASS | 14757 ms | — |
| release-v2-maintenance | PASS | 11041 ms | — |
| release-v2-follow-up-transcript | FAIL | 1182 ms | required_fact_missing, route_mismatch, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-cross-department | FAIL | 7943 ms | required_fact_missing, expected_document_title_missing, outcome_mismatch, verification_mismatch |
| release-v2-clarification | PASS | 1239 ms | — |
| release-v2-permission-denied | PASS | 3313 ms | — |

## Final budget and admission command

At completion: **93 LLM requests, 94 embedding/reranker requests, estimated CNY 0.208039**, no unsettled reservations. Every request, including the failed free-channel and initial HTTP 400 attempts, remains counted. This is token-based accounting, not a provider invoice. The preview keeps the same ledger and remaining CNY 5 / 200-request ceiling; automatic learning remains paused.

`campus-model-gates -model-report ...` was actually executed with the MoE candidate configuration: external reranker PASS; department/global LLM BLOCKED; embedding BLOCKED because no matching full embedding-quality report was supplied. Its underlying exit code was 2 (the `go run` wrapper returned 1). This is the expected release denial, not a claim that all models passed. No production deployment or remote push occurred.
