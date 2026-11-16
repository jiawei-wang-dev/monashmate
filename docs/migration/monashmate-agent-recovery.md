# Campus agent recovery

Task baseline: `d4cef05` on `migration/monashmate-go`, 2026-11-17.
Only two protected untracked files existed; neither is read or changed. Original QA, expected facts, document judgements and model gate contracts remain unchanged. The same approved CNY 5 / 200 LLM-request ledger starts this task at 93 LLM / 94 free-provider requests, CNY 0.208039, with no pending reservation.

## Stage 1 — Follow-up context

Intent extraction previously received only the prior intent/slots, not the department or topic. It could classify a pronoun follow-up as incomplete even after a successful campus answer. The runtime now supplies the permitted prior department scope and a bounded topic hint. Online session focus retains one authoritative cited document title rather than the user's raw message or a generated policy answer. Ambiguous multi-document topics are not guessed.

A single-department reference can reuse the prior route, but only after current principal-scope intersection and normal route/config validation. Explicit current topics take precedence, revoked departments cannot be restored, and the original question remains unchanged in traces. Retrieval receives the topic plus the literal follow-up. Confidence thresholds are unchanged; low-confidence output still clarifies. Intent and route strategy versions advance to v2, invalidating old model evidence.

Graph/provider package tests passed, including new context propagation, scoped follow-up retrieval, revoked/ambiguous scope, explicit new topic, topic privacy and Unicode length checks. Real fixed-suite acceptance follows after all three fixes; no mock is claimed as a real LLM PASS.

## Stage 2 — Department-specific retrieval coverage

Real BGE-M3 + external reranker diagnosis reproduced the finance gap with the original compound query: the first Student Fee Refunds chunk scored 0.0385929 relevance and 0.531 evidence confidence, below the unchanged 0.60 citable threshold. The transcript department still covered its requirement. The source summaries retain their existing upload authority score of 0.65; that score was not promoted to make this pass. Raw diagnostic evidence is retained separately.

The route now recognises English multi-topic conjunctions and assigns literal clauses to departments only when every clause has one unambiguous department and all accepted departments are covered. A transcript request and a fee-refund request therefore get their own search/rerank input. The full original question remains in the graph and task metadata. Shared qualifiers, pronouns, unknown departments and ambiguous clauses preserve the original input. Scope, MySQL active/time validation, evidence thresholds, RRF parameters and expected QA facts are unchanged. Intent/route strategies advance to v3.

Graph/provider tests and vet passed. Tests cover English/Chinese routing, exact clause preservation, substring false positives, shared context and department-boundary protection. Real retrieval diagnosis made zero LLM calls. Final fixed-suite acceptance follows in Stage 3.


## Stage 3 — Actual department generation and independent validation

Real runtime composition now enables a grounded department-generation profile. After retrieval, current MySQL fact validation and complete evidence coverage, each department makes one bounded model call with only the question, requirements and governed citable policy excerpts. No tool is invoked merely to prove a model call. The existing evidence-only registry remains available for dependency-free consumers.

The response must be strict JSON with a nonempty summary and unique allowed evidence IDs whose selected evidence covers all requirements. Unknown fields, extra output, tool calls, invented/duplicate references, missing models and timeouts fail generation. Governed evidence is retained for safe fallback, while the department status is partial and cannot qualify as real LLM success. Structural/source validation does not prove semantic entailment: summaries remain explicitly non-authoritative and every final claim continues through existing global verification.

Validated department hints, source IDs and generation/call status are traceable. Global synthesis receives those hints plus original evidence; neither a hint nor its source metadata grants permission. The evaluator independently applies the unchanged reviewed facts and document expectations to department-produced text. It requires actual model calls for every answering department, including both departments in compound requests. A correct global answer cannot hide a missing/incorrect department answer. Evaluator version advances to `campus-controlled-v2` without changing dataset hashes, required cases, all-case pass requirements or zero-failure requirements.

A separate scoring defect was found during real tests: RRF fallback fusion scores were incorrectly exposed as model relevance probabilities. They now preserve RRF order and original retrieval scores without setting `RerankScore`. Evidence confidence and source-authority thresholds are unchanged. Global prompts avoid duplicating facts in both answer text and claims; the renderer already builds the answer from claims.

## Real validation results and remaining admission blockers

Both complete real attempts are retained in `evidence/agent-recovery-20261117/`. They used real BGE-M3 vectors, external reranking and `Qwen/Qwen3-30B-A3B-Instruct-2507` through the same persistent budget proxy. They are historical attempts, not acceptance evidence for later strategy revisions.

Latest complete attempt:

| Boundary | Result | Notes |
| --- | --- | --- |
| Functional final answers | 9/11 | Follow-up context and literal `after hours` expectation failed. |
| Independent department answer evaluation | 10/11 | Includes two non-answer control cases; missing-topic follow-up failed. All seven service answers and the compound answer passed independently. |
| Strict department LLM gate | 6/11 | Still requires successful global execution; does not count timed-out synthesis fallback as LLM PASS. |
| Strict global LLM gate | 6/11 | Three model timeouts/errors; maintenance wording and missing-topic follow-up failed. |
| External reranker | 7/7 | Seven actual calls, zero provider failures; this historical configuration only. |
| Scope leakage | 0 | No case returned evidence outside the principal scope. |

The original compound question now has both departments covered, with two actual department generation calls. Before the fix its finance evidence confidence was 0.531 (below unchanged 0.60); the compound question is not used verbatim to rerank each isolated department anymore.

The fixed v2 follow-up fixture contains only `current_intent` and `current_department_scope`; it has no preceding utterance or `current_entities.topic`. Knowing the department cannot identify the object referred to by “it”. The runtime now asks for a topic instead of guessing from department labels. A real first turn persists a bounded cited document title so later turns can resolve that reference. The approved v2 query, expectations and hash are preserved. A new explicitly linked multi-turn suite needs review; fabricating an antecedent from expected answers or silently changing the frozen fixture is prohibited.

Maintenance failed because the final model used `after-hours` while the unchanged fact matcher requires `after hours`; its department answer preserved the expected phrase. The strict result remains failed. No synonym normalisation or relaxed assertion was introduced to turn this into a PASS.

Intent/route versions now advance to v4 and synthesis to v3, with department generation v2. `current-admission.json` records the current gate command rejecting historical configuration hashes. Embedding is also blocked because no complete matching controlled embedding report was supplied in this task. No previous Gate PASS is reused under a new configuration.

## Stage 4 — HTTP response deadline alignment

A live preview first turn completed successfully in 18,956 ms and persisted `Academic Transcripts` as its session topic. The HTTP log recorded 200, but the client received `RemoteDisconnected`: the checked-in HTTP write timeout was still 15 seconds. The graph itself had completed within its unchanged 25-second deadline. The checked-in and example HTTP write timeout are now 35 seconds, allowing graph completion and response bookkeeping. Intent 4s, department summary 5s, synthesis 7s and judge 3s model boundaries remain unchanged. The transport correction does not make a timed-out model eligible for a Gate PASS.

The completed first answer is reused from its stored conversation; it is not generated again to recover a transport response. Original failed-client diagnostics are retained. Only this task-owned local preview server is restarted; source MySQL/ES volumes and other projects are untouched.

## Offline validation

- `gofmt -l` on all changed Go files: clean.
- `git diff --check`: clean.
- `go vet ./...`: PASS.
- `go test -p=2 -json -count=1 ./...`: 1081 test/subtest passes, 0 failures, 23 skips.
- Race tests: graph, department, provider, retrieval, bootstrap, learning, readiness and real-eval command all PASS. macOS linker LC_DYSYMTAB warnings were present, with no race reports.
- Configuration/bootstrap package tests after the HTTP timeout correction: PASS.

Offline runs remove provider opt-in environment variables. Skips include real MySQL/Redis/ES integration tests, original controlled-file fixtures and real-provider tests; they are not claimed as passes. Real suite and live preview results are recorded separately.


## Live follow-up and compound-question verification

After the transport correction, the stored successful transcript conversation was reopened without regenerating its first answer. The original follow-up query `Can I get it digitally?` returned HTTP 200 in 14,144 ms, with the `Academic Transcripts` source, `academic-affairs` route and verification PASS. It used six real model calls. The subject was obtained from the previous real answer's cited document title, not from QA expectations. The offline two-turn graph regression also checks that citation-derived topic persistence is actually consumed by the next turn.

The original compound transcript/refund question returned HTTP 200 in 12,025 ms, cited both `Academic Transcripts` and `Student Fee Refunds`, and passed final evidence verification. It used six real model calls, including two department generations. Its business trace records a synthesis timeout and policy-excerpt fallback. This is a functional/coverage PASS, **not** a real global-LLM quality PASS. `focused-preview.json` retains both API responses and their business traces; it is explicitly diagnostic, not a substitute for the approved complete model suite.

Final cumulative budget: CNY **0.306392 / 5**, **191 / 200** LLM requests, **159 / 200** free-provider requests, zero pending reservations, proxy not halted. This task added 98 LLM calls and CNY 0.098353 to the existing ledger; earlier usage was not discarded. No upstream API request is retried automatically. The first client transport failure was recovered through read-only history and persisted session focus, not a repeated generation.

## Git boundaries

- `0e79b7f fix: preserve scoped context for campus follow-up questions`
- `93c5ce3 fix: scope compound campus queries to their department clauses`
- `b4339e7 fix: validate grounded department model answers and sources`
- `caa4f8b fix: allow bounded campus graph responses to finish writing`
- A separate documentation/evidence commit follows this report.

The task began with a clean index/tracked tree plus the two protected untracked files. Neither protected file was opened, changed, staged or committed. Only this task's explicit paths are staged. No push, schema/index migration, source-data modification, unrelated service shutdown or destructive Git operation is performed. The task-owned cloned preview stores contain the explicitly tested conversations/traces; original stores are unchanged. Preview remains at `http://127.0.0.1:3005/` with API 8085.

## Required decisions before complete real-Gate closure

The engineering fixes and direct live follow-up/compound coverage checks are complete. The strict full quality Gate remains **BLOCKED**; it has not passed for the final strategy versions. Nine remaining approved LLM requests cannot cover another complete eleven-case suite with per-department generation, synthesis and independent semantic checks. No new model requests will be started pending the decisions below.

1. **Reviewed multi-turn suite:** propose a new version while retaining the original v2 file/hash/results. Keep all eleven query texts, expected facts, document judgements, scope controls and pass thresholds unchanged. Explicitly link the follow-up setup to the actual output of the preceding transcript case. Derive its topic only from that successful answer's unique governed citation; if that first answer fails or its subject is ambiguous, the follow-up must fail or clarify. Never inject an expected title into runtime inputs. This corrects the missing antecedent; it does not lower the expected answer requirements.
2. **Request-count headroom:** propose increasing the cumulative cap from 200 to 300 LLM requests, while preserving all 191 already used calls and the same total CNY 5 ceiling. Stop on upstream auth/balance/rate errors; no automatic retries or budget reset. Spend remains independently enforced. The larger count cap only permits meaningful full validation; it does not approve any production rollout or change any Gate standard.

After approval, implement the linked setup with automatic tests, further reduce synthesis redundancy/latency without enlarging node deadlines, run the complete unchanged-expectation suite and preserve every failed attempt. Until then department/global model admission, production model release and complete quality approval remain blocked.
