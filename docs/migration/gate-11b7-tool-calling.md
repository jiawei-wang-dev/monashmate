# Phase 11B.7 — Tool Calling

## Status

`PHASE 11B.7: PASS`

## Architecture Reused

The existing department runtime already provides a bounded Eino tool-calling path:

- A data-driven `ToolRegistry` resolves an exact per-department allowlist.
- Default department configuration grants no tools.
- Tool metadata exposes name, description, typed input schema and timeout.
- Go validates every proposed call before execution; model output is never authoritative.
- Principal permission, effective department scope and department configuration are checked before retrieval or tools.
- The scoped guard rejects unknown tools and bounded-field violations.
- The runtime owns timeout, cancellation, structured errors and output validation.
- Tool output becomes governed evidence and is treated as untrusted until evidence processing succeeds.
- Execution budgets limit steps, calls, repeated calls, concurrency and no-progress loops.
- Replay invokes only tools that explicitly opt into replay safety.

The current campus tool interface is intentionally read-only and offers no generic SQL, shell, filesystem, HTTP or code-execution primitive.

## Change

`internal/campus/department/tools.go` now applies strict decoding and campus-specific input bounds before execution:

- Rejects unknown JSON fields and trailing JSON values.
- Requires a non-empty bounded query and department ID.
- Normalizes and bounds result limits.
- Deduplicates and bounds requirement keys.
- Preserves the existing exact department-scope check and Tool Guard validation.

## Tests

Added `internal/campus/department/tool_validation_test.go` for normalization, missing/unknown fields, trailing values, invalid limits, oversized query/requirement keys, and proof that invalid arguments do not reach the tool.

Existing tests cover successful calls, unknown configured tools, scope mismatch, wrong-department evidence, fake evidence IDs, timeouts, parent cancellation, tool failures, repeated calls, maximum steps/calls, no progress, concurrency bounds, replay safety and prompt/memory attempts to expand the allowlist.

Commands and results:

- `gofmt` on changed files: PASS
- `git diff --check`: PASS
- `go test -count=1 ./internal/campus/department ./internal/tool/guard ./internal/tool/runtime`: PASS
- `go test -count=1 ./...`: PASS

## Safety and Data

- Real model API requests: 0
- Production dependency writes: 0
- Default tool access: disabled (empty allowlist)
- External reranker: unchanged and disabled by default
- Frozen retrieval baseline: unchanged

## Git and Workspace

- Branch: `migration/monashmate-go`
- Baseline HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- No staging, commit or push was performed.
- Existing worktree changes and protected files were preserved.

## Remaining Work

No production campus tool is enabled by default. Each future tool still requires explicit registry/configuration, authorization review and integration validation.

## Next Gate

Phase 11B.8 — Agent Execution Loop.

## Final Gate Revalidation — 2026-11-06

- `go test -count=1 ./internal/campus/department ./internal/tool/guard ./internal/tool/runtime`: PASS
- `go test -count=1 ./...`: PASS
- Real model API requests: 0 (provider credentials and real-test switches were removed from the test environment)
- Branch: `migration/monashmate-go`
- HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- Staged files: 0
