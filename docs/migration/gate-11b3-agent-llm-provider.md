# Gate 11B.3 Agent LLM Provider Foundation

## Executive Summary

Phase 11B.3 在不改变 Agent Loop、Retrieval、Evidence 和冻结 Embedding Baseline 的前提下，建立了统一的 Agent LLM Provider 边界。实现继续使用 CloudWeGo Eino `model.ToolCallingChatModel`，因此 ReAct、Intent、Summary、Multi-Agent 和 Campus Graph 不需要依赖任何具体 HTTP Provider。

离线实现、Mock 和全量回归已通过。当前没有明确选定 Chat Model，`.env` 中也没有配置 LLM Base URL；虽然 LLM API Key 占位已有非空值，本阶段仍未发起真实请求。Real API Smoke Test 为 **SKIP / PENDING MODEL SELECTION**，不是 PASS。

## Original Architecture Review

- Agent-facing abstraction already existed as Eino `model.ToolCallingChatModel`.
- `internal/agent/eino`, `internal/intent`, `internal/memory/session/summary`, `internal/multiagent`, and `internal/campus/provider` already consume that abstraction.
- Eino `schema.Message` already carries multi-turn messages, tool calls, finish reason, token usage, and provider-specific extra metadata.
- Model construction was duplicated between `internal/bootstrap/agent.go` and `internal/campus/provider/models.go`.
- The previous OpenAI-compatible construction had timeout support but no centralized validation, safe error categories, call statistics, or redirect policy.

The implementation therefore extends the existing boundary instead of introducing a parallel `ChatRequest` / `ChatResponse` protocol.

## Provider Design

`internal/llm.Provider` implements Eino `model.ToolCallingChatModel` and delegates wire compatibility to the existing Eino OpenAI-compatible client.

Capabilities:

- `Generate`, `Stream`, and immutable `WithTools` compatibility.
- Context cancellation and configured HTTP timeout.
- OpenAI-compatible multi-turn message serialization.
- Tool-call response preservation for later Function Calling phases.
- Provider/model metadata attached to `schema.Message.Extra`.
- Prompt, completion, and total token accounting for non-streaming responses.
- Calls, successes, failures, and aggregate latency snapshot.
- Empty assistant-response validation.
- Cross-origin redirects rejected before credentials can be forwarded.
- No automatic retry.

Streaming remains delegated without eagerly consuming or copying the reader. Stream creation is counted, but final streaming token usage is owned by the stream consumer and is not aggregated by this provider wrapper.

## Configuration

The existing `config.LLMConfig` remains the application configuration contract. Phase 11B.3 adds `max_tokens` and its environment override.

| Setting | Environment variable | Default |
| --- | --- | --- |
| Provider | `WATCHOPS_LLM_PROVIDER` | `openai_compatible` |
| Base URL | `WATCHOPS_LLM_BASE_URL` | empty |
| API key variable name | `WATCHOPS_LLM_API_KEY_ENV` | `WATCHOPS_LLM_API_KEY` |
| Model | `WATCHOPS_LLM_MODEL` | empty |
| Temperature | `WATCHOPS_LLM_TEMPERATURE` | `0.2` |
| Max completion tokens | `WATCHOPS_LLM_MAX_TOKENS` | `1024` |
| Request timeout | `WATCHOPS_LLM_REQUEST_TIMEOUT` | `30s` |

The key value remains environment-only. No key is hardcoded, logged, added to examples, or included in errors.

## Error Model

`ProviderError` retains the underlying error chain and exposes machine-checkable categories:

- `ErrInvalidConfig`
- `ErrInvalidRequest`
- `ErrUnauthorized`
- `ErrRateLimited`
- `ErrUnavailable`
- `ErrInvalidResponse`

HTTP 400/404/409/422, 401/403, 429, and service/network failures are distinguishable. Context cancellation and deadline errors remain discoverable through `errors.Is`. Provider messages are scrubbed if they contain the configured API key.

## Mock Provider

`internal/llm.Mock` implements the same Eino interface and supports deterministic response, error, delay/cancellation, streaming of a fixed response, and immutable tool binding. It performs no network I/O.

Covered offline behavior includes:

- normal response and usage metadata;
- deterministic provider error;
- context cancellation and timeout boundary;
- multi-turn input through the real HTTP adapter;
- tool-call compatibility;
- missing/invalid provider configuration.

## HTTP and Reliability Tests

The `httptest` suite verifies:

- request path, Authorization format, model, messages, and max completion tokens;
- response content, finish metadata, token usage, provider/model metadata;
- tool calls with empty text content;
- HTTP 400, 401, 429, and 500 classification;
- API-key redaction from provider errors;
- invalid JSON and empty content;
- timeout and context cancellation;
- connection reset;
- cross-origin redirect rejection;
- malformed or incomplete configuration.

## Real API Smoke Test

- API key: **PRESENT** in local `.env`; value was not read or printed.
- Chat model: **MISSING**.
- LLM Base URL: **MISSING**.
- External requests: **0**.
- Latency/token usage: **UNAVAILABLE** because no real request was allowed.
- Result: **SKIP / PENDING MODEL SELECTION**.

An explicit Chat Model, compatible endpoint, and confirmed price are required before the guarded real smoke test may be enabled. Embedding and reranker models were not treated as chat models.

## Agent Compatibility

Bootstrap and Campus Graph model construction now use the centralized provider. Downstream Agent code continues to receive only `model.ToolCallingChatModel`:

```text
Agent / Intent / Summary / Multi-Agent / Campus Graph
                       |
             ToolCallingChatModel
                       |
              internal/llm.Provider
                       |
          Eino OpenAI-compatible client
```

Agent code does not read keys, build Authorization headers, or decode HTTP responses. No Agent Loop, tool execution, routing, RAG synthesis, or evidence behavior was changed.

## Validation

| Check | Result |
| --- | --- |
| `gofmt -l .` | PASS (no output) |
| `git diff --check` | PASS |
| `go vet ./...` | PASS |
| `go test -count=1 ./...` | PASS |
| `go test -race ./...` | PASS; macOS linker emitted non-fatal `LC_DYSYMTAB` warnings |
| Real external API | SKIP; 0 requests |

## Safety and Change Boundary

- Embedding model/dimension and frozen baseline: unchanged.
- BM25, Dense, Hybrid + RRF and reranker ranking: unchanged.
- External reranker production state: disabled and unchanged.
- Department scope and evidence validation: unchanged.
- Elasticsearch, MySQL, and Redis writes: 0.
- No Git staging, commit, or push was performed.
- Historical dirty worktree changes and protected untracked files were preserved.

## Known Limitations and Next Decision

1. A Chat Model and endpoint still require human selection; the provider foundation does not imply provider/model approval.
2. Production pricing and real-model behavior remain unverified.
3. Aggregate token usage currently covers non-streaming `Generate`; a future streaming phase should account usage after the caller consumes the stream.
4. Phase 11B.4 must not start until the model, endpoint, budget, and smoke-test criteria are approved.

## Gate Status

- Unit Test: **PASS**
- Mock Integration: **PASS**
- Real API Smoke Test: **SKIP / PENDING MODEL SELECTION**
- Phase 11B.3 engineering foundation: **PASS**
