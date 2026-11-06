# Phase 11B.6 — Evidence Verification

## Status

`PHASE 11B.6: PASS`

## Existing Safety Chain Reused

The campus retrieval service performs one authoritative MySQL batch validation before any external reranker. The validation JOIN admits only chunks whose document/version relationship is intact, department is allowed, version is active, and effective/expiry timestamps are valid at the request `AsOf` time. Retrieval results carry explicit validation provenance into the evidence processor.

The existing evidence and graph layers already enforce:

- Stable Evidence IDs and a governed citation allowlist.
- Actual retrieval document/version/chunk identity.
- Active status and effective/expiry boundaries.
- Department route scope.
- Content hashes and authoritative content matching.
- Claim-level citations, declared citation use and coverage requirements.
- Conservative outcomes for missing evidence, conflicts and uncertain semantic support.
- Final rendering from allowlisted evidence only.

## Change

`internal/campus/evidence/processor.go` now also compares untrusted/legacy retrieval evidence with authoritative Fact Plane department and page provenance. A claimed source document, department or page range that differs from MySQL is rejected rather than propagated into a citation. Authoritative section/page metadata is retained after successful validation.

No new Fact Plane or retrieval implementation was introduced.

## Tests

Added regression coverage in `internal/campus/evidence/processor_test.go` for:

- Unknown/incorrect source document identity.
- Department metadata differing from the authoritative chunk/document.
- Forged page provenance.

Existing coverage verifies active/pending/archived status, future-effective and expired evidence, content tampering, fake/duplicate citations, missing evidence, route scope, conflicts, incomplete citations and conservative finalization.

Commands and results:

- `gofmt` on changed files: PASS
- `git diff --check`: PASS
- `go test -count=1 ./internal/campus/evidence ./internal/campus/graph ./internal/campus/retrieval`: PASS
- `go test -count=1 ./...`: PASS

## Security Review

- MySQL Fact Validation remains before reranking and was not bypassed.
- Model-produced citation IDs cannot enter the allowlist.
- Prompt-injection text remains untrusted evidence data.
- Scope and provenance failures are blocking.
- No external model or dependency request was made.

## Git and Workspace

- Branch: `migration/monashmate-go`
- Baseline HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- No staging, commit or push was performed.
- Historical uncommitted work and protected files were preserved.

## Remaining Work

Real database integration was not run in this gate; its previously implemented MySQL behavior is covered here by unit/integration abstractions. Production dependency validation remains a separate readiness condition.

## Next Gate

Phase 11B.7 — Tool Calling.

## Final Gate Revalidation — 2026-11-06

- `go test -count=1 ./internal/campus/graph ./internal/campus/retrieval`: PASS
- `go test -count=1 ./...`: PASS
- Real model API requests: 0 (provider credentials and real-test switches were removed from the test environment)
- Branch: `migration/monashmate-go`
- HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- Staged files: 0
