# Gate 11B.11 Real LLM Evaluation

## Status

`PHASE 11B.11: BLOCKED`

Phase 11B.11.1 和 11B.11.2 通过。Phase 11B.11.3 在第一条代表性 Frozen QA 的真实 Intent Recognition 阶段失败，因此按停止规则未执行剩余 QA、真实工具调用、Phase 11B.11.4 质量结论或最终全量回归。

Intent Prompt Recovery 已完成本地契约修复与测试，但同一条 Frozen QA 的单次真实回归仍然失败：模型不再返回 `fallback`，却将单部门知识问题误判为 `multi_department_query`。按恢复阶段停止规则，没有继续调整 Prompt 或发起第二次回归。

## Model Selection

- Provider: SiliconFlow OpenAI-compatible Chat Completions
- Base URL: `https://api.siliconflow.cn/v1`
- Model: `Qwen/Qwen3.8-27B`
- Context: 256K
- Required capabilities: Chinese instruction following, tool calling, JSON/structured output, usage reporting
- Input price used for estimate: CNY 3 / million tokens
- Output price used for estimate: CNY 12 / million tokens

The selection was verified against the SiliconFlow model directory, API documentation, function-calling guide, and current pricing page:

- <https://www.siliconflow.cn/models>
- <https://docs.siliconflow.cn/docs/api/chat-completions-post>
- <https://docs.siliconflow.cn/docs/userguide/guides/function-calling>
- <https://www.siliconflow.cn/pricing>

`BAAI/bge-m3` and `BAAI/bge-reranker-v2-m3` remain the embedding and reranking models respectively and were not used as Chat Models.

## Configuration

- Real LLM remains disabled by default.
- API Key source: `SILICONFLOW_API_KEY` only; the value was never printed or written to Git.
- Base URL and model can be overridden through the existing `WATCHOPS_LLM_*` environment variables.
- `max_tokens` is used because it is the parameter documented by SiliconFlow Chat Completions.
- Request timeout: 30 seconds.
- Maximum output: 1024 tokens for Agent E2E; 256 tokens for the smoke test.
- Temperature: 0.1 for controlled real-model tests.
- Normal unit tests remain offline; real tests require explicit opt-in.

## Phase 11B.11.1

`PHASE 11B.11.1 MODEL SELECTION: PASS`

Validated:

- Safe disabled defaults.
- SiliconFlow Base URL, model and API Key environment variable name.
- Missing model and missing Base URL validation when LLM is enabled.
- Missing API Key and invalid provider configuration.
- Request timeout and context cancellation.
- OpenAI-compatible request shape using `max_tokens`.
- Provider usage accounting.
- 400, 401, 429 and 500 classification.
- Empty and malformed responses.
- API Key redaction from message, code, wrapping and raw provider error chains.

Directed packages passed:

- `./internal/config`
- `./internal/llm`
- `./internal/campus/provider`
- `./internal/bootstrap`

## Phase 11B.11.2 Real Smoke Test

`PHASE 11B.11.2 REAL LLM SMOKE: PASS`

| Field | Result |
| --- | --- |
| Requests | 1 |
| Provider | SiliconFlow |
| Model | `Qwen/Qwen3.8-27B` |
| HTTP | Successful 2xx response |
| Input tokens | 74 |
| Output tokens | 254 |
| Total tokens | 328 |
| Latency | 10.582 s |
| Provider errors | 0 |
| Estimated cost | CNY 0.003270 |

The request used a non-sensitive Chinese administrative question through `internal/llm.Provider`. There was no retry and no concurrent duplicate request.

## Phase 11B.11.3 Real Agent E2E Failure

`PHASE 11B.11.3 REAL AGENT E2E: FAIL`

The integration harness successfully completed the following before the real-model failure:

- Dedicated temporary MySQL database with a name containing `test`.
- Real MySQL migrations.
- Seven controlled Campus documents parsed and ingested.
- Current parser/chunker output: 25 chunks.
- Temporary Elasticsearch index creation and indexing.
- Temporary Redis stream processing.
- MySQL active Fact Validation.
- Deterministic Phase 9/10 integration control path.

The first representative real QA then failed:

| Field | Result |
| --- | --- |
| QA ID | `zf-open-proposal-word-count` |
| Query | 双学位硕士研究生的开题报告字数要求是多少？ |
| Expected intent | `knowledge_query` |
| Actual intent | `fallback` |
| Expected department | `dept_zfxy` |
| Outcome | `fallback` |
| Real requests | 1 |
| Input tokens | 118 |
| Output tokens | 220 |
| Latency | 10.809 s |
| Tool calls | 0 |
| Evidence / citations | 0 / 0 |
| Scope leakage | 0 |
| Fabricated citation | 0 |

The model returned a valid allowed intent enum, so this was not malformed JSON or a Provider transport failure. The current real-model intent instruction lists the allowed enum values but does not define a sufficiently explicit decision policy for a clear Campus policy question. The Graph correctly failed closed: it did not route, retrieve, cite, call tools, or invent an answer after receiving `fallback`.

This is a quality/contract failure at the real Intent Model boundary, not a retrieval, Fact Validation, Evidence, or Citation bypass.

## Intent Prompt Recovery

`PHASE 11B.11 RECOVERY: BLOCKED`

The production Intent instruction was updated to define the four intent categories, reserve `fallback` for out-of-scope or unusable input, keep ordinary Campus policy questions as `knowledge_query` even without a named department, and explicitly separate classification from authorization. Local contract tests verify that the production instruction is passed to the model and contains the required policy boundaries.

Directed local validation passed:

- `go test -count=1 ./internal/campus/graph`
- `go test -count=1 ./internal/campus/provider`
- `go test -count=1 ./internal/campus/graph ./internal/campus/provider`
- `go test -count=1 -race ./internal/campus/graph ./internal/campus/provider`
- `go test -count=1 ./internal/campus/ingestion -run '^$'`
- `git diff --check`

The recovery harness selected only `zf-open-proposal-word-count`, disabled synthesis retries, capped the run at four model calls, and skipped the tool case and all other Frozen QA. The isolated real run produced:

| Field | Result |
| --- | --- |
| QA ID | `zf-open-proposal-word-count` |
| Expected intent | `knowledge_query` |
| Actual intent | `multi_department_query` |
| Outcome | `fallback` |
| Real requests | 2 |
| Input tokens | 323 |
| Output tokens | 704 |
| Total tokens | 1027 |
| Latency | 44.487 s |
| Estimated cost | CNY 0.009417 |
| Tool calls | 0 |
| Evidence / citations | 0 / 0 |
| Scope leakage | 0 |
| Fabricated citation | 0 |

The first call therefore crossed the original `fallback` boundary but still violated the single-versus-multi-department rule. The second model call did not produce a safe routable result, and the Graph again failed closed without retrieval, evidence, citations, or an answer. This confirms that the original missing intent semantics were real, but the first Prompt-only recovery is not sufficiently reliable for this model. No additional real request was made after the failure.

## Autonomous Policy-Guard Recovery

`PHASE 11B.11 AUTONOMOUS RECOVERY: BLOCKED`

Root-cause tracing found two deterministic gaps in addition to the Prompt ambiguity:

1. `enrichIntentProposal` previously changed every proposal with more than one detected department entity to `multi_department_query`. Those entities include topic-derived inference, so “研究生” and “开题” could be interpreted as separate departments even though the user did not request multi-department work.
2. `StructuredInput.RequestedDepartments` constrained model-proposed routes but did not seed a candidate or required coverage. A real Route Model could therefore omit or replace the explicitly requested department and leave the Graph with no legal task.

The recovery adds an Intent Policy Guard and a Route Policy Guard:

- Multi-department intent now requires explicit compare/separate/collaboration semantics plus at least two detected departments; entity count alone is insufficient.
- A valid model `fallback` or `multi_department_query` is normalized to `knowledge_query` for a clearly recognizable Campus knowledge question.
- Provider errors and invalid structured output retain their fail-closed fallback and are never promoted.
- Explicit requested departments receive a deterministic required coverage item and become route candidates, but still pass knowledge permission, principal scope, requested scope and department-config validation.
- Prompt examples now distinguish the target knowledge question from genuine multi-department comparisons and instruct the Route Model not to replace explicit requested departments.
- The default SiliconFlow LLM request timeout is 60 seconds. The controlled E2E Graph budget is two minutes and keeps synthesis retry disabled for the recovery case.

Local regression passed for Graph, Provider and Config packages, directed race tests, the E2E harness compile check, and all 10 Frozen QA. Tests cover the requested knowledge/multi/fallback examples, confidence boundaries, inferred versus explicit departments, permission denial, accepted/rejected routes, evidence and citation behavior.

### Real target QA attempts

Only `zf-open-proposal-word-count` was submitted. No attempt used concurrency or automatic retry.

| Attempt | Runtime change | Requests | Intent | Outcome | Input | Output | Latency | Cost CNY | Result |
| --- | --- | ---: | --- | --- | ---: | ---: | ---: | ---: | --- |
| 1 | Intent Prompt + Policy Guard, 30s Provider timeout | 1 | `fallback` | `fallback` | 0 | 0 | 30.001s | 0 | Provider timeout before valid output |
| 2 | Provider timeout 60s / Graph 120s | 2 | `knowledge_query` | `fallback` | 392 | 1170 | 97.014s | 0.015216 | Intent passed; route produced no legal task before Route Guard |
| 3 | Route Policy Guard enabled | 1 | `fallback` | `fallback` | 0 | 0 | 60.004s | 0 | Provider timeout before valid output |
| Current recovery total |  | 4 |  |  | 392 | 1170 |  | 0.015216 | Three-attempt limit reached |

Attempt 2 proves that the Intent Policy Guard corrected the historical intent classification. The third attempt could not validate the complete Intent + Route Guard path because the first provider request timed out without token usage. The Graph failed closed on every failure: no evidence, citation, tool call, cross-department data or fabricated answer was produced. The authorized three-attempt limit is exhausted, so no fourth request was made.

## Recovery 3: Real Agent E2E after both guards

`PHASE 11B.11 RECOVERY 3: BLOCKED`

Recovery 3 authorized one additional execution of only `zf-open-proposal-word-count`, with a four-request and CNY 1.00 cap. Before the request, Graph and Provider tests, their combined tests, directed race tests and `git diff --check` passed. The harness was extended to capture accepted/rejected routes, requirements, coverage, evidence IDs, verification and citation details when a final result is returned.

The real run made three sequential model requests and failed at the `campus_synthesis` node when the two-minute Graph deadline expired:

| Field | Result |
| --- | --- |
| Requests | 3 / 4 authorized |
| Input tokens | 1061 |
| Output tokens | 1592 |
| Total tokens | 2653 |
| Estimated cost | CNY 0.022287 |
| Runtime | 120.001 seconds |
| Failure node | `campus_synthesis` |
| Scope leakage observed | 0 |
| Fabricated citations observed | 0 |

Reaching synthesis proves that intent and route processing did not stop the request at their previous fallback boundaries and that the Graph advanced through the department execution/context stages. However, `Runtime.Run` returns a zero final result when a node fails, so the failure report cannot independently preserve the exact accepted/rejected route, coverage, evidence metadata or citations from the in-progress state. Those acceptance items therefore remain unverified rather than being inferred as passes. No fourth request was made, no timeout was further extended, and the other nine real QA were not executed.

## Requests, Tokens, and Cost

| Stage | Requests | Input | Output | Total | Estimated CNY |
| --- | ---: | ---: | ---: | ---: | ---: |
| Smoke | 1 | 74 | 254 | 328 | 0.003270 |
| First Agent QA | 1 | 118 | 220 | 338 | 0.002994 |
| Intent recovery QA | 2 | 323 | 704 | 1027 | 0.009417 |
| Autonomous recovery | 4 | 392 | 1170 | 1562 | 0.015216 |
| Recovery 3 | 3 | 1061 | 1592 | 2653 | 0.022287 |
| Total | 11 | 1968 | 3940 | 5908 | 0.053184 |

The CNY estimate uses the current official rates listed above. No Embedding or Reranker API request was made.

## Safety and Cleanup

- API Key output: 0
- Real LLM API requests: 11 (8 before Recovery 3, 3 in Recovery 3)
- Embedding API requests: 0
- Reranker API requests: 0
- Department scope leakage: 0
- Invalid/fabricated citations: 0
- Production data changes: 0
- Temporary MySQL database remaining: 0
- Temporary Elasticsearch index remaining: 0
- Temporary Redis test keys remaining: 0
- Frozen Manifest/QA/Expected Terms: unchanged
- BGE-M3/Hybrid + RRF/External Reranker defaults: unchanged

## Files Changed in Phase 11B.11

- `.env.example`: safe SiliconFlow LLM placeholders; no credential value.
- `configs/config.example.json`: disabled SiliconFlow Chat Model example.
- `configs/config.json`: disabled Chat Model configuration.
- `internal/config/config.go`: disabled SiliconFlow defaults and enabled-configuration validation.
- `internal/config/llm_siliconflow_test.go`: configuration regression tests.
- `internal/llm/provider.go`: SiliconFlow-compatible `max_tokens` request field.
- `internal/llm/errors.go`: complete safe provider error classification without raw secret-bearing cause exposure.
- `internal/llm/provider_test.go`: request compatibility and error redaction regressions.
- `internal/llm/siliconflow_integration_test.go`: explicit opt-in real smoke test.
- `internal/campus/ingestion/pipeline_integration_test.go`: current 25-chunk baseline and explicit real E2E hook.
- `internal/campus/ingestion/real_llm_e2e_integration_test.go`: isolated real Agent evaluation harness.
- `internal/campus/provider/models.go`: explicit production Intent classification contract.
- `internal/campus/provider/models_test.go`: production Prompt wiring and classification-boundary regressions.
- `internal/campus/graph/intent_routing.go`: deterministic Intent Policy Guard.
- `internal/campus/graph/intent_routing_test.go`: Campus knowledge, explicit multi-department and fallback policy tests.
- `internal/campus/graph/route.go`: explicit requested-department route and coverage guard.
- `internal/campus/graph/graph_test.go`: route acceptance and scope-denial regression.
- `internal/config/config.go`, `configs/config*.json`, `.env.example`: 60-second LLM request timeout.
- `internal/config/llm_siliconflow_test.go`: timeout default regression.
- `docs/migration/gate-11b11-real-llm-evaluation.md`: this report.

## Unfinished Work

- Remaining nine real Frozen QA were not executed. The offline Frozen QA suite remains 10/10 PASS.
- Real tool calling was not executed.
- Full answer/citation/hallucination quality evaluation was not executed.
- Recovery 3 reached synthesis but timed out before a final answer; exact live route/coverage/evidence/citation details were not available from the zero result returned on node failure.
- Full Go test, full race, vet and build were not run after the three-attempt real E2E limit was exhausted. Directed Graph/Provider/Config tests and Graph/Provider race passed.
- No production enablement decision can be made.

## Minimal Recovery Plan

1. Investigate SiliconFlow/Qwen latency and the cumulative latency of three sequential Agent model calls. Recovery 3 reached synthesis but exceeded the existing two-minute end-to-end budget.
2. Decide whether production should use a lower-latency model, reduce per-node generation work, or introduce explicitly reviewed per-node budgets. Do not simply extend timeouts without an operational latency target.
3. If another real request is approved, preserve partial Graph state on node errors in the test harness so Route/Coverage/Evidence can be audited even when synthesis fails.
4. Do not run the other nine real QA until the target case passes with evidence and citations.
5. Only after all real E2E checks pass, perform Phase 11B.11.4 and full regression.

## Final Gate State

```text
PHASE 11B.11.1 MODEL SELECTION: PASS
PHASE 11B.11.2 REAL LLM SMOKE: PASS
PHASE 11B.11.3 REAL AGENT E2E: FAIL
PHASE 11B.11.4 QUALITY EVALUATION: NOT RUN

REAL LLM API REQUESTS: 11
RECOVERY 3 REQUESTS: 3
TOTAL INPUT TOKENS: 1968
TOTAL OUTPUT TOKENS: 3940
TOTAL TOKENS: 5908
TOTAL COST: CNY 0.053184

FROZEN BASELINE: UNCHANGED (FINAL VERIFY NOT RUN)
HYBRID + RRF: UNCHANGED
EMBEDDING BGE-M3: UNCHANGED
RERANKER: DISABLED
DEPARTMENT SCOPE LEAKAGE: 0
INVALID CITATIONS: 0

GO TEST: NOT RUN (FINAL FULL SUITE)
GO RACE: PASS (DIRECTED GRAPH/PROVIDER)
GO VET: NOT RUN
GO BUILD: NOT RUN

SECURITY REVIEW: PASS
CODE QUALITY: PENDING FINAL REGRESSION
GIT WORKSPACE PRESERVATION: PASS
STAGED FILES: 0
COMMIT: NO
PUSH: NO

FINAL STATUS: BLOCKED
```
