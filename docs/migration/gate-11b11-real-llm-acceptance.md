# Gate 11B.11 Real LLM Agent Acceptance

## Status

`PHASE 11B.11: PASS`

This gate used the real SiliconFlow Chat Completions API with
`Qwen/Qwen3.8-27B`. It did not call the real embedding or reranker APIs. The
frozen QA, manifest, expected terms and source documents were not modified.

## Git baseline

- Branch: `migration/monashmate-go`
- HEAD: `cbe275a3611889bccac438dff0b86fb306a14164`
- Start: 48 tracked modified, 40 untracked, 0 staged, 0 deleted
- External snapshot: `/tmp/watchops-phase11b11-14-baseline-20261107.txt`
- Snapshot SHA-256: `d1553b1249d87e4bf038d1a10aa982b0f1f6ddada66f07c8f01147ce9829bf64`

## Problems and remediation

1. Explicit requested departments previously caused a redundant route-model
   call. The Graph now skips semantic routing only when the request contract
   already supplies an exact department. The normal permission, principal
   scope, requested scope and department configuration checks still run.
2. SiliconFlow thinking output consumed latency and structured-output budget.
   The existing OpenAI-compatible provider now sends the documented
   `enable_thinking=false` extension only when configured. Generic providers
   omit the extension by default.
3. Synthesis did not receive the exact nested claim schema. The prompt now
   defines claims, stable Evidence IDs, requirement keys and the union rule.
4. Policy wording could be paraphrased and miss frozen terms. Synthesis is now
   instructed to retain authoritative prohibitions, obligations, numbers,
   dates, locations and document names.
5. An invalid model intent output could fail a clear controlled campus query.
   Recovery is allowed only when the query has strong campus-policy semantics
   and the trusted request contains an explicit department. Provider failure
   without an explicit route and unrelated input remain safe fallback.
6. The first citation harness compared a display section title with a source
   filename. It now validates authoritative Document IDs, the retrieved
   Evidence allowlist, department scope, and requires at least one frozen
   relevant document while permitting additional supporting in-scope evidence.
7. Graph execution errors now return a structured failed result with response,
   session, event and error-code diagnostics instead of a zero value.

## Real acceptance result

The final clean run used all 10 frozen QA and one real tool-call case.

| Metric | Result |
| --- | ---: |
| QA answered and verified | 10/10 |
| Intent accuracy | 10/10 |
| Route accuracy | 10/10 |
| Expected-term completion | 10/10 |
| Citation integrity | 10/10 |
| Evidence allowlist violations | 0 |
| Department scope leakage | 0 |
| Tool calls | 1/1 successful |
| Provider requests | 21 |
| Input tokens | 38,992 |
| Output tokens | 5,129 |
| Total tokens | 44,121 |
| Average QA latency | 15,025.7 ms |
| P95 QA latency | 19,752 ms |
| Minimum / maximum | 10,895 / 19,752 ms |
| Provider failures in final run | 0 |
| Estimated final-run cost | CNY 0.1440432 |

Cost uses the observed 2026-11-07 rates of CNY 1.8/M input tokens and CNY
14.4/M output tokens. All development/recovery runs in this task consumed 74
requests, 133,143 input tokens and 18,053 output tokens, estimated at CNY
0.4996206, below the CNY 1.00 task cap. No automatic retry loop was used.

## Per-case latency

| Case | Latency ms | Citations | Evidence |
| --- | ---: | ---: | ---: |
| zf-open-proposal-word-count | 18,284 | 2 | 5 |
| hq-emergency-phone | 11,622 | 2 | 5 |
| hq-typhoon-outdoor | 18,504 | 3 | 5 |
| zf-literature-count | 16,601 | 1 | 5 |
| zf-proposal-deadline | 19,752 | 1 | 5 |
| zf-defense-location | 14,413 | 3 | 5 |
| zf-luggage-valuables | 14,613 | 1 | 5 |
| zf-assessment-count | 10,895 | 1 | 4 |
| hq-venue-close-time | 13,289 | 1 | 5 |
| hq-gate-control | 12,284 | 1 | 5 |

## Validation and side effects

- Directed provider, graph and ingestion tests: PASS
- Directed race tests: PASS
- Real MySQL/Redis/Elasticsearch were isolated test dependencies.
- Production data changes: 0
- Real embedding API requests: 0
- Real reranker API requests: 0
- Commit/push: NO/NO

The result is controlled real-model acceptance, not approval to cut over
production traffic.
