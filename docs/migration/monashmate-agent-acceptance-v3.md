# Campus real two-turn acceptance

Baseline: `bbb4c45087f336aa72b9232b4516dee7821044b4`, branch `migration/monashmate-go`, 2026-11-17. Initial index/tracked tree were clean, with only the two protected untracked files. Neither protected file is read or staged.

## Approved scope and budget

The user explicitly approved the real two-turn suite and a cumulative increase from 200 to 300 LLM requests. The same CNY 5 budget and every previously used request/charge are retained. Start: 191 LLM requests, 159 free-provider requests, CNY 0.306392, zero reservation, not halted. The independent 200 free-provider ceiling is unchanged. Auth/balance/rate errors stop further real calls, with no automatic retry or resume.

The budget proxy accepts the 200-to-300 increase only through an explicit operator flag, a settled non-halted ledger and the unchanged CNY 5 cap. Its approval record contains old/new limits and existing usage. Reopening a ledger cannot implicitly raise the limit or clear usage. Unit tests cover approval, denied implicit expansion, cost-cap changes, pending reservations and restart preservation.

## Stage 1 — Genuine conversation setup

`testdata/eval/campus_release_v3.json` preserves all eleven v2 case IDs, query texts, expected facts, expected documents, principal scopes and structured requests. The only setup change replaces the incomplete follow-up focus with `context_from_case_id: release-v2-transcript`. The original v2 file/hash and historical failures remain intact. A regression compares every reviewed query/expectation/scope in both versions.

The evaluation runner caches the preceding actual output only after both strict global and independent department checks pass. The follow-up derives its bounded topic solely from that result's unique governed citation title and current authorised department. Missing/failed/unverified first turns, ambiguous documents, wrong users and revoked scopes reject setup. Expected titles/facts are never passed to the runtime as context. Setup failure counts as a failed case, not a skip or a fabricated answer. Case details retain the setup reference and actual focus for auditing.

Contract: `campus-release-v3` / v3, evaluator `campus-controlled-v3`. The eleven-case all-pass, actual-provider-call, zero-provider-failure and zero-scope-leakage requirements are unchanged. Seven-case external-reranker dataset/judgements are unchanged. Old evidence cannot qualify under the new contract.

Validation: Python budget tests 11 PASS; real-eval, evalcontract, readiness, provider, graph and bootstrap Go packages PASS. No real model calls were made for Stage 1.


## Stage 2 — Bounded synthesis without duplicate output

Global provider synthesis now uses a compact wire contract: one answer per covered requirement, its supporting stable evidence IDs, missing requirements and confidence. The adapter losslessly derives factual Claim IDs/types and the unique citation union for the existing graph verifier. It never generates policy facts itself. Context fields use explicit JSON names matching the prompt.

Unknown/duplicate requirements, unknown/duplicate evidence IDs, empty answers, omitted required coverage, conflicting missing/answered requirements, undeclared fields and invalid confidence all fail closed. Every resulting factual claim still undergoes unchanged source, requirement, scope and real semantic verification. Source wording, spaces/hyphens, conditions and qualifications are retained; no expected QA facts are given to the model. Original timeout and retry budgets, fact authority, citable thresholds, permission checks and Gate acceptance thresholds are unchanged. Synthesis strategy advances to `campus-synthesis-v4` so old evidence cannot certify this implementation.

Focused Go package tests, `go vet ./...`, complete offline Go tests and graph/provider/department/retrieval/bootstrap/readiness/evaluator race checks pass before real execution. The original structural-output tests were adapted to the new wire format, preserving their untrusted-content and hallucinated-source checks; new cases reject partial, duplicated and malformed output. No original QA assertion was deleted or relaxed.


## Stage 3 — First real attempt stopped safely

Code revision: `e517aee` after suite/budget commit `7967787`. Full offline Go run: **1104 PASS, 0 FAIL, 23 SKIP**. Vet, relevant race, formatting and diff checks pass. Skipped external integration/model tests are not counted as passes.

The first v3 complete-suite attempt was started with at least 60 remaining LLM requests and 30 remaining free-provider requests. Its first intent call returned HTTP 200; real BGE-M3 embedding and external reranking returned 200. The subsequent department-model request was recorded as **HTTP 502** by the budget proxy after 894 ms. The proxy halted admission immediately. The graph made blocked local synthesis attempts but no further upstream call or automatic upstream retry occurred. The CLI stopped before the second case. Results: one case executed/failed, ten not run, zero reranker evaluation cases executed. The complete quality Gate remains **BLOCKED**, not FAIL/PASS inferred from unexecuted cases. The original first-attempt report and trace are preserved separately.

The previous proxy collapsed connection, read and JSON-decode errors to 502 without a diagnostic phase. It is therefore **UNKNOWN** whether this failure came from an actual upstream gateway response, connection/read failure or non-JSON response. It is not evidence that the new synthesis format failed: no real synthesis call was admitted after the department failure. No cause is invented from the HTTP code alone.

The proxy now records only safe failure phase, upstream status (when received) and exception class. It preserves non-JSON HTTP error statuses instead of misclassifying them all as 502. Error messages, response bodies, prompts, Authorization and API keys are not persisted. Local HTTP tests prove that a non-JSON 503 retains its status, halts further requests, sends only a safe diagnostic response and never writes the test key into the ledger. A settled 502/503/504 can only be resumed through a newly explicit operator flag; no automatic resume or retry exists. Auth failures cannot use that resume path. All 13 local budget tests pass.

Budget after this attempt: **CNY 0.311579 / 5**, **193 / 300 LLM requests**, **161 / 200 free-provider requests**, zero pending reservations, **halted=true**. Failed-request cost is conservatively accounted for because usage is unavailable; this ledger is not a provider invoice. Previously used amounts, approvals and failures are unchanged. The two new LLM requests consist of the successful intent call and the failed department call.

### Required operator confirmation

The earlier approval covered the new two-turn suite and the request-cap increase. It did not authorise resuming after a new provider failure. In accordance with the stop-on-error/no-automatic-retry rule, further real calls remain stopped. The concrete next action, if approved, is to restart the same loopback proxy with `--max-llm-requests 300 --resume-provider-error`, preserve the same ledger and run a **new complete v3 attempt** without overwriting this failure. Total CNY 5, cumulative 300 LLM calls, 200 free-provider calls, all original Gate thresholds and stop-on-next-error rules stay enforced. No automatic resume has been performed.

## Complete v3 attempt after gateway recovery

All eleven LLM cases and seven reranker cases ran. Functional answers passed 10/11. Strict department and global Gates passed 6/11 and 8/11 respectively. External reranking passed 7/7. The linked follow-up acquired the exact verified source title from the transcript answer, but the model classified it as a clarification response with no pending question. Department generation failed for library, payslip and exchange. Global execution recorded provider deadline failures for exchange and the compound query, although their functional responses passed. Scope violations were zero.

The follow-up guard now reconciles that contradictory classification only when the user has a single permitted topic and no pending clarification or explicit conflicting department. It preserves model confidence and other required slots. Both generation prompts now request short answers while retaining applicable qualifications. Timeouts and acceptance thresholds are unchanged. These final revisions require fresh real evidence.

The ledger is settled at CNY 0.343191, 230/300 LLM calls and 186/200 embedding/reranker calls. This complete attempt consumed 25 embedding/reranker calls. Fourteen remain under the independently enforced 200 ceiling, so a fresh full run has insufficient headroom. No further real requests were made after this attempt.
