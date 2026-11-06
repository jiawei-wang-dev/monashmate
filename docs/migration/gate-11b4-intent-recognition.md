# Gate 11B.4 Intent Recognition and Routing

## Goal

Complete the Campus Agent intent gate with deterministic entity extraction, confidence-aware decisions, safe failure behavior, and department routing that remains subordinate to authenticated scope.

## Architecture Review

The Campus Eino Graph already contained `IntentModel`, `RouteModel`, session focus merge, structured input precedence, department configuration, and scope validation. Phase 11B.4 extended those boundaries instead of creating a second intent framework.

Intent protocol compatibility is preserved:

- `knowledge_query`
- `multi_department_query`
- `clarification_response`
- `fallback`

Campus business categories are represented through `Domain` and `Action`, so existing graph branching and API fields remain compatible.

## Implementation

### Structured entities

`IntentEntities` records only facts extracted from user input:

- department IDs;
- document name;
- date expression;
- location;
- query keywords.

It deliberately contains no role, permission, or authorization decision.

### Deterministic enrichment

The deterministic recognizer identifies the seven frozen Campus departments and classifies supported requests as:

- administrative notice search;
- administrative procedure explanation;
- campus document search;
- department service query;
- general campus policy query.

Multiple department matches produce `multi_department_query`. Extracted department entities are passed to deterministic route planning, but Go-side authorization remains authoritative.

### Confidence policy

`IntentConfidencePolicy` defaults to:

- High: `0.75`
- Medium: `0.50`

Results at or above the medium boundary may proceed after deterministic enrichment. Results below the medium boundary terminate at clarification and do not run route, retrieval, or synthesis nodes. Missing required slots continue to take precedence and trigger a targeted clarification.

### Safe failure

Invalid or failed intent-provider output becomes `fallback`. Context cancellation remains visible as `context.Canceled`; it is not converted into a successful fallback response.

### Department security

Detected departments are candidates, not permissions. `validateAndBuildRoute` still verifies:

1. frozen department existence;
2. Campus knowledge permission;
3. principal department scope;
4. explicit requested scope;
5. department configuration allowlist.

An out-of-scope detected department produces `principal_scope_denied` and no task.

## Files

Production:

- `internal/campus/graph/model.go`
- `internal/campus/graph/graph.go`
- `internal/campus/graph/intent.go`
- `internal/campus/graph/deterministic.go`
- `internal/campus/graph/intent_routing.go`

Tests:

- `internal/campus/graph/graph_test.go`
- `internal/campus/graph/intent_routing_test.go`

## Test Evidence

Commands:

```text
go test -count=1 ./internal/campus/graph ./internal/campus/provider
go test -count=1 ./...
git diff --check
```

Results:

- Campus Graph: PASS
- Campus Provider: PASS
- Full Go test suite: PASS
- Diff whitespace validation: PASS
- External model calls: 0

Coverage added:

- administrative notice recognition;
- administrative procedure recognition;
- document and department queries;
- date, document, location, keyword, and department entities;
- multi-department intent;
- high, medium, low, and custom confidence boundaries;
- merge precedence compatibility;
- provider failure fallback;
- context cancellation;
- in-scope routing and out-of-scope rejection.

## Security and Performance

- No authentication data enters model output schemas.
- Model output cannot grant department access.
- Low-confidence output cannot reach department routing.
- No database, Redis, Elasticsearch, or external API writes occurred.
- Deterministic extraction performs bounded scans over a fixed department and keyword table; no external latency was added.

## Git Boundary

- Branch: `migration/monashmate-go`
- HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- Staged files: 0
- Commit: no
- Push: no
- Historical dirty worktree and protected untracked files preserved.

## Remaining Limitations

- Real Chat Model intent quality remains untested because no Chat Model and endpoint are approved.
- Deterministic keyword coverage is deliberately limited to currently supported frozen Campus departments and known controlled domains.

## Gate

## Final Gate Revalidation — 2026-11-06

- `go test -count=1 ./internal/campus/graph ./internal/campus/provider`: PASS.
- `go test -count=1 ./...`: PASS with all real-provider credentials and opt-in switches removed from the process environment.
- Intent Policy Guard, explicit/inferred department distinction, confidence boundaries, cancellation, safe Provider fallback and deterministic Department Scope enforcement remain covered.
- Real model requests in this revalidation: 0.
- Branch/HEAD: `migration/monashmate-go` / `cbe275a3611889bccac438dff0b86fb306a14164`; staged files: 0.

`PHASE 11B.4: PASS`

Next stage: Phase 11B.5 Answer Synthesis.
