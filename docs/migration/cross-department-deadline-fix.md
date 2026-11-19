# Cross-department request deadlines

Baseline 8757ba0 on migration/monashmate-go. The tracked tree and index started clean. Three existing untracked files remain outside this task, including the two protected user documents and the architecture SVG.

The graph's existing 25-second request deadline bounded the total response, but its sequential phases could each spend their full independent allowance. Department work could consume time required by synthesis, synthesis retries could consume time required by verification, and per-claim semantic calls accumulated with claim count. Real preview logs previously recorded a 25-second application timeout. The task changes scheduling inside that request deadline.

A server-owned nodeContext derives each phase deadline from remaining request time. Department fanout retains its 15-second cap and reserves 36% of the configured request budget for later phases. Synthesis, including retries, retains the seven-second cap and reserves 16% for verification and finalization. Semantic verification shares a maximum three-second phase budget and reserves 4% for finalization. With the standard 25-second budget these reserves are nine, four and one seconds. Short configured requests use the same proportions. Exhausted phase time cancels that phase while leaving the parent request available for safe completion.

Coverage and citation checks continue to run. Synthesis timeout may use the existing governed policy-excerpt path. Semantic uncertainty continues to require human review. A deadline reduction does not qualify fallback as successful model generation. A cancelled caller or an earlier parent deadline still cancels the request.

A high-confidence intent whose department set exactly matches explicit topic detection can now propose multiple departments without an additional route-model call when online topic routing is enabled. Multiple topics require the existing conjunction check. All proposals pass the original principal, requested-scope and department-config checks.

Offline tests cover phase deadline calculation, exhausted phase budget with a live parent, exact department agreement, conflicting department detection, a real two-department graph run with a deliberately blocked synthesis model, and deliberately blocked semantic verification. They use local test doubles and the normal graph entry point. Real model and upstream API requests for this task are zero. Prior real quality Gates retain their existing evidence requirements.

Validation passed: gofmt, git diff --check, go vet ./..., full go test -p=2 -json -count=1 ./..., and graph/bootstrap race tests. The full run recorded 1131 passing tests/subtests, 23 skips and 0 failures. Real dependency/model tests retain explicit opt-in skips. Focused slow-call regressions also passed independently. macOS linker LC_DYSYMTAB warnings appeared during race linking without race reports.
