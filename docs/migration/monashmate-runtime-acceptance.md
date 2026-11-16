# Campus runtime and release acceptance

Baseline: `015ce791ebc8ea342b8efa8ab4bb51016b3801a1`, branch `migration/monashmate-go`.

## Stage 1: Reranker composition

The Campus composition root now constructs its retriever through `buildCampusRetriever`. External reranking is activated only when `rerank.enabled=true` and `rerank.provider=external`. The existing SiliconFlow-compatible provider is reused. Missing credentials or an invalid external configuration stop runtime construction before a request can be sent.

Disabled external reranking retains the frozen Hybrid/RRF order. The legacy `rule` setting remains a WatchOps-specific behavior and leaves Campus RRF unchanged. An unavailable, timed-out or invalid external response falls back to the original MySQL-validated candidate order, preserving identities, authoritative content and evidence metadata. The fallback does not perform another model request.

Retrieval spans and response statistics expose actual rerank provider, fallback reason and whether external reranking was applied. Composition tests call only local httptest endpoints and cover enabled/disabled selection, invalid output, provider errors, timeout, department filtering and metadata preservation.

## Real-provider budget

The user approved a total ceiling of CNY 5 and at most 200 LLM requests for this acceptance run, on 2026-11-17. Current official prices were checked at https://www.siliconflow.cn/pricing: Qwen/Qwen3.8-27B input CNY 3 / million tokens, output CNY 12 / million tokens; non-Pro BGE-M3 and BGE Reranker were listed as free. Cost enforcement and the runtime evidence must use actual response usage, conservatively reserving a bound before each request. No recharge or automatic budget increase is permitted.

Stages 2–4 will record fixed evaluation contracts, controlled preview acceptance and CI/browser checks here. Engineering tests and real-provider quality results are reported separately.

## Stage 2: Fixed model evidence contracts

Department and global model evidence must contain the complete eleven-case `campus-release-v2` / `v2` suite. External reranker evidence must contain all seven `monash_english_preview_qa.json` cases under `campus-english-reranker-v1` / `v1`. `internal/campus/evalcontract` pins the original fixture byte hashes and case identities; its tests reject fixture drift. The frozen historical retrieval manifest and its original QA are unchanged.

Evidence includes the evaluator version, per-case provider calls/failures, scope violations, pass/failure reasons and latency. Missing, duplicated, unknown, unexecuted or inconsistent cases block admission. The existing controlled rule of every declared case passing and zero provider/scope failures is retained. These are controlled regression criteria and do not approve a production SLA. Existing unversioned summary-only reports require a new evaluation.

`scripts/model-budget-proxy.py` is a loopback-only SiliconFlow admission proxy for this run. It allows only the three explicitly configured models/endpoints, reserves a conservative input/output upper bound before a request, persists the CNY 5 / 200 LLM request ceiling, reconciles returned token usage and denies new requests after any upstream error. Unfinished reservations remain charged across restarts; changing the state file's budget is rejected. Authorization headers, prompts and response bodies are not stored in the ledger. Its HTTP tests use only local mock servers. The proxy is an accounting safeguard for controlled evaluation and preview, not an invoice from the provider.
