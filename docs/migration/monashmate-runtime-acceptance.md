# Campus runtime and release acceptance

Baseline: `015ce791ebc8ea342b8efa8ab4bb51016b3801a1`, branch `migration/monashmate-go`.

## Stage 1: Reranker composition

The Campus composition root now constructs its retriever through `buildCampusRetriever`. External reranking is activated only when `rerank.enabled=true` and `rerank.provider=external`. The existing SiliconFlow-compatible provider is reused. Missing credentials or an invalid external configuration stop runtime construction before a request can be sent.

Disabled external reranking retains the frozen Hybrid/RRF order. The legacy `rule` setting remains a WatchOps-specific behavior and leaves Campus RRF unchanged. An unavailable, timed-out or invalid external response falls back to the original MySQL-validated candidate order, preserving identities, authoritative content and evidence metadata. The fallback does not perform another model request.

Retrieval spans and response statistics expose actual rerank provider, fallback reason and whether external reranking was applied. Composition tests call only local httptest endpoints and cover enabled/disabled selection, invalid output, provider errors, timeout, department filtering and metadata preservation.

## Real-provider budget

The user approved a total ceiling of CNY 5 and at most 200 LLM requests for this acceptance run, on 2026-11-17. Current official prices were checked at https://www.siliconflow.cn/pricing: Qwen/Qwen3.8-27B input CNY 3 / million tokens, output CNY 12 / million tokens; non-Pro BGE-M3 and BGE Reranker were listed as free. Cost enforcement and the runtime evidence must use actual response usage, conservatively reserving a bound before each request. No recharge or automatic budget increase is permitted.

Stages 2–4 will record fixed evaluation contracts, controlled preview acceptance and CI/browser checks here. Engineering tests and real-provider quality results are reported separately.
