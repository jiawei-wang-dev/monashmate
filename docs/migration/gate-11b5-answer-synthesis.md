# Phase 11B.5 — Answer Synthesis

## Status

`PHASE 11B.5: PASS`

This gate validates the deterministic, evidence-governed answer-synthesis path. No real model API was called.

## Implementation

- `internal/campus/graph/model.go`
  - Makes the user question and resolved intent explicit inputs to synthesis.
- `internal/campus/graph/synthesis.go`
  - Passes the current question, intent, governed context, evidence and citation allowlist to the configured provider.
- `internal/campus/provider/models.go`
  - Separates trusted system instructions from the serialized user/intent/evidence payload.
  - Treats retrieved evidence and memory as untrusted data.
  - Requires structured output and restricts citations to the supplied evidence IDs.
  - Prohibits invented policy, source, date, location, department and citation claims.

The existing graph behavior remains responsible for bounded provider retries, output normalization, evidence verification and conservative finalization when evidence is absent, conflicting or unsupported.

## Tests

Added coverage in:

- `internal/campus/graph/synthesis_test.go`
  - Explicit question, intent and governed context propagation.
  - Provider failure cannot become a successful answer.
  - Prompt-injection text remains evidence data and cannot enter trusted rules.
- `internal/campus/provider/synthesis_test.go`
  - System/user message separation.
  - Structured response parsing.
  - Citation allowlist transport.
  - Untrusted evidence instruction.

Commands and results:

- `gofmt` on the changed Go files: PASS
- `git diff --check`: PASS
- `go test -count=1 ./internal/campus/graph ./internal/llm ./internal/campus/provider`: PASS
- `go test -count=1 ./...`: PASS

Existing graph/provider tests also cover empty and invalid structured output, context cancellation, timeout/error propagation, conflicting evidence, insufficient evidence, citation validation and bounded synthesis retry.

## Safety Review

- Document text is serialized into the untrusted user payload; it cannot replace system instructions.
- The provider receives only governed evidence and the existing citation allowlist.
- A provider failure or unsupported output cannot bypass the verification/finalization boundary.
- No external model, MySQL, Redis or Elasticsearch request was made.
- The embedding baseline and reranker configuration were not changed.

## Performance and Usage

No real provider latency or token-quality claim is made. Deterministic tests verify usage propagation; real LLM quality remains pending model configuration and authorization.

## Git and Workspace

- Branch: `migration/monashmate-go`
- Baseline HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- No staging, commit or push was performed.
- Historical uncommitted work was preserved.
- Protected untracked files were not read or modified.

## Remaining Work

- Real chat-model quality evaluation remains pending a valid Chat Model configuration and explicit authorization.
- Evidence provenance and fact-validity enforcement are reviewed separately in Phase 11B.6.

## Next Gate

Phase 11B.6 — Evidence Verification.

## Final Gate Revalidation — 2026-11-06

- `go test -count=1 ./internal/campus/graph ./internal/llm`: PASS
- `go test -count=1 ./...`: PASS
- Real model API requests: 0 (provider credentials and real-test switches were removed from the test environment)
- Branch: `migration/monashmate-go`
- HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- Staged files: 0
