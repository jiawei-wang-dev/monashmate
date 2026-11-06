# Gate 11B.10 Production Readiness

## Executive Summary

- Phase 11B.9 Frozen Baseline 验证、Mock E2E 和 10 条 Frozen QA 均通过。
- Phase 11B.10 发现的 External Reranker API Key 回显泄漏已修复。
- Security、Architecture、Reliability 和 Clean Code Review 通过。
- 全量 Go test、race、vet 和 build 通过。
- External Reranker 没有默认启用；Rule fallback、Hybrid + RRF、Frozen Baseline 和权限/证据边界均未改变。
- 本阶段未调用任何真实模型 API，未修改生产数据，未暂存、提交或推送 Git 变更。

## Phase 11B.9 Final Status

| Check | Result |
| --- | --- |
| Frozen Baseline | PASS（7 Documents / 25 Chunks / 10 QA） |
| Mock E2E | PASS |
| Frozen QA | 10/10 PASS |
| Department Scope Leakage | 0 |
| Citation Integrity | PASS |
| Evidence Integrity | PASS |

Frozen Baseline 本次使用受控资产目录和批准的 pypdf 6.19.0 Python 环境实际执行，不是用 SKIP 代替。

## P1 Secret Leakage Root Cause

`internal/retrieval/rerank/external.go` 在非 2xx 响应中会将 Provider 返回的 `code`、`message` 和 Trace Header 放入 `ProviderError`。原实现只清理空白并限长，没有利用当前 External Reranker 实例的 API Key 进行脱敏。如果 Provider 在错误正文或 Trace Header 中回显凭证，凭证会通过以下出口可见：

- `ProviderError.Code`
- `ProviderError.Message`
- `ProviderError.TraceID`
- `ProviderError.Error()` 及其包装错误
- `ExternalStats.LastTraceID`

## API Key Redaction Remediation

- 在任何空白/控制字符清理和长度截断之前，先将完整 API Key 替换为 `[REDACTED]`。
- 对 `Code`、`Message` 和 `TraceID` 统一执行脱敏。
- Trace Header 在进入错误对象或调用统计之前已脱敏。
- 空 API Key 路径保持安全，不会触发空字符串替换。
- 截断改为按 rune 计数，避免截断 UTF-8 字符。
- HTTP Status、安全错误码、安全消息和安全 Trace ID 仍保留诊断价值。
- Authorization Header 只写入出站请求，不进入日志或错误文本。

## Security Regression Tests

`internal/retrieval/rerank/external_security_test.go` 使用本地 `httptest.Server` 和合成凭证覆盖：

- 错误消息完整等于 API Key。
- 错误消息包含 API Key。
- API Key 在错误消息中多次出现。
- Provider 错误码包含 API Key。
- Trace Header 完整等于或包含 API Key。
- 普通安全错误的诊断信息保留。
- 空 API Key 的 decoder 路径。
- `errors.As`、`err.Error()`、包装错误和所有 `ProviderError` 公开字段均不包含合成凭证。
- `ExternalStats.LastTraceID` 不包含合成凭证。

## Security Review

| Area | Result | Evidence |
| --- | --- | --- |
| External Reranker secret redaction | PASS | 本地假 Provider 回显回归通过 |
| Provider error security | PASS | 错误对象、包装错误和 Trace 统计均脱敏 |
| Authorization logging | PASS | 无 Authorization/API Key 日志路径 |
| LLM provider error redaction | PASS | Provider 边界对 API Key 进行替换，定向与全量测试通过 |
| Department scope | PASS | 路由、Department Runner 和 Evidence Verify 均执行 scope 检查 |
| Fact validation | PASS | Retrieval Evidence 仅在权威 Fact Validation 后进入可引用边界 |
| Citation allowlist | PASS | 伪造、重复、未声明和越权 citation 均会阻断验证 |

## Reliability Review

| Check | Result |
| --- | --- |
| Provider timeout propagation | PASS |
| Context cancellation | PASS |
| Reranker fallback | PASS（External 失败时保留 Rule fallback / 原排序） |
| Malformed JSON handling | PASS（返回安全错误，不暴露原始正文） |
| Tool failure isolation | PASS |
| Loop and retry bounds | PASS（Graph retry budget、Department MaxSteps/MaxToolCalls） |
| Duplicate/no-progress stops | PASS |
| Goroutine/resource ownership | PASS（fanout context/cancel/wait，HTTP body close） |
| No-evidence behavior | PASS（Limited/Fail/HITL，不生成无证据事实结论） |
| Scope enforcement | PASS |

Review 未发现需要扩大修改范围的确定性 Reliability 缺陷。

## Architecture Review

PASS。LLM Provider、Retrieval/Rerank、Department Runtime、Global Graph、Evidence Verification 之间的边界保持清晰；未引入循环依赖、新的跨层状态或生产索引/数据库变更。

## Clean Code Review

PASS。本次生产修复保持在 External Reranker 边界，使用单一的 `sanitizeProviderField` 处理所有 Provider 可见字段。函数的输入、脱敏顺序和长度边界明确，没有引入新 interface、反射或不必要抽象。对其他重点模块的审查未发现值得在本 Gate 冒险重构的可读性问题。

## Frozen Configuration

| Item | Value | Status |
| --- | --- | --- |
| Campus Retrieval | Hybrid + RRF | UNCHANGED |
| BM25 / Dense / Fusion TopK | 20 / 20 / 30 | UNCHANGED |
| Rerank TopK / Final TopN | 20 / 5 | UNCHANGED |
| RRF K | 60 | UNCHANGED |
| Embedding | SiliconFlow `BAAI/bge-m3`, 1024 dimensions | UNCHANGED |
| External Reranker | Disabled by default; configured provider remains `rule` | UNCHANGED |
| Rule fallback | Enabled/preserved | UNCHANGED |
| Frozen Manifest / QA / Expected Terms | No diff | UNCHANGED |

## Files Changed by This Gate

- `internal/retrieval/rerank/external.go`: 对 Provider 错误字段和 Trace 统计统一进行 API Key 脱敏。
- `internal/retrieval/rerank/external_security_test.go`: 新增本地 Provider 回显安全回归。
- `docs/migration/gate-11b10-production-readiness.md`: 本验收报告。

其他 tracked/untracked 变更均为本 Gate 之前已有成果，本次未覆盖、回滚、暂存或提交。

## Validation

| Command | Exit | Result |
| --- | ---: | --- |
| `go test -count=1 -v ./internal/retrieval/rerank/...` | 0 | PASS；真实 SiliconFlow smoke 按开关 SKIP |
| `go test -count=1 -race ./internal/retrieval/rerank/...` | 0 | PASS |
| `go test -count=1 ./internal/retrieval/...` | 0 | PASS |
| Reliability/Clean Code 重点包定向测试 | 0 | PASS |
| `gofmt -l .` | 0 | PASS（无输出） |
| `git diff --check` | 0 | PASS |
| `go vet ./...` | 0 | PASS |
| `go test -count=1 ./...` | 0 | PASS |
| `go test -count=1 -race ./...` | 0 | PASS |
| `go build ./...` | 0 | PASS |

全量 test/race 使用：

- `WATCHOPS_CAMPUS_PARSER_PYTHON=/tmp/watchops-phase11b-parser-venv-pypdf6190/bin/python`
- 受控 Campus Asset Root，用于真实执行 Frozen Baseline 测试。

Race 期间 macOS linker 输出了非致命 `LC_DYSYMTAB` warning；命令退出码为 0，没有 data race 报告。需要 MySQL/Redis/Elasticsearch 或真实模型凭证的 integration/smoke 测试未对生产环境发起请求；真实模型 smoke 明确 SKIP，不计为真实 API PASS。

The final validation was rerun on 2026-11-06 from HEAD `cbe275a3611889bccac438dff0b86fb306a14164`. External provider credentials and all real-model opt-in flags were explicitly removed from the test/build process environment. Exit codes were independently observed as follows:

| Command | Exit |
| --- | ---: |
| `gofmt -l .` | 0, no output |
| `git diff --check` | 0 |
| `go vet ./...` | 0 |
| `WATCHOPS_CAMPUS_PARSER_PYTHON=... go test -count=1 ./...` | 0 |
| `WATCHOPS_CAMPUS_PARSER_PYTHON=... go test -count=1 -race ./...` | 0 |
| `go build ./...` | 0 |

The reproducibility CLI was also executed separately against the controlled seven-document asset root and approved pypdf 6.19.0 environment; it passed all 7-document, 25-chunk and 10-QA checks. Opt-in service integration tests without explicit test DSNs/endpoints remain SKIP/PENDING and are not represented as real dependency passes.

## Safety and Git State

- Real LLM API requests: 0
- Embedding API requests: 0
- Reranker API requests: 0
- Production MySQL/Redis/Elasticsearch changes: 0
- Staged files: 0
- Commit: NO
- Push: NO
- Protected untracked files: 未读取、未修改、未暂存、未提交

## Remaining Issues and Recommendations

- External Reranker 仍应保持默认关闭，直到完成独立的生产启用审批、成本/延迟评估和运行告警配置。
- 建议在 CI 保留 Provider 回显合成凭证回归，防止后续新增错误字段绕过脱敏。
- macOS linker `LC_DYSYMTAB` warning 属工具链噪声，不影响本次 Gate；可在后续开发环境维护中单独跟踪。

## Final Status

`PHASE 11B.10: PASS`
