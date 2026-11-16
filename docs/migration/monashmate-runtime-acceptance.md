# Campus runtime and release acceptance

Baseline: `015ce791ebc8ea342b8efa8ab4bb51016b3801a1`, branch `migration/monashmate-go`.

## Stage 1: Reranker composition

The Campus composition root now constructs its retriever through `buildCampusRetriever`. External reranking is activated only when `rerank.enabled=true` and `rerank.provider=external`. The existing SiliconFlow-compatible provider is reused. Missing credentials or an invalid external configuration stop runtime construction before a request can be sent.

Disabled external reranking retains the frozen Hybrid/RRF order. The legacy `rule` setting remains a WatchOps-specific behavior and leaves Campus RRF unchanged. An unavailable, timed-out or invalid external response falls back to the original MySQL-validated candidate order, preserving identities, authoritative content and evidence metadata. The fallback does not perform another model request.

Retrieval spans and response statistics expose actual rerank provider, fallback reason and whether external reranking was applied. Composition tests call only local httptest endpoints and cover enabled/disabled selection, invalid output, provider errors, timeout, department filtering and metadata preservation.

## Real-provider budget

The user approved a total ceiling of CNY 5 and at most 200 LLM requests for this acceptance run, on 2026-11-17. Current official prices were checked at https://www.siliconflow.cn/pricing: Qwen/Qwen3.8-27B input CNY 3 / million tokens, output CNY 12 / million tokens; non-Pro BGE-M3 and BGE Reranker were listed as free. Cost enforcement and the runtime evidence must use actual response usage, conservatively reserving a bound before each request. No recharge or automatic budget increase is permitted.

Stages 2–4 will record fixed evaluation contracts, controlled preview acceptance and CI/browser checks here. Engineering tests and real-provider quality results are reported separately.

## Stage 2: Fixed model evidence contracts

Department and global model evidence must contain the complete eleven-case `campus-release-v2` / `v2` suite. External reranker evidence must contain all seven `monash_english_preview_qa.json` cases under `campus-english-reranker-v1` / `v1`. `internal/campus/evalcontract` pins the original fixture byte hashes and case identities; its tests reject fixture drift. The frozen historical retrieval manifest and its original QA are unchanged.

Evidence includes the evaluator version, per-case provider calls/failures, scope violations, pass/failure reasons and latency. Missing, duplicated, unknown, unexecuted or inconsistent cases block admission. The existing controlled rule of every declared case passing and zero provider/scope failures is retained. These are controlled regression criteria and do not approve a production SLA. Existing unversioned summary-only reports require a new evaluation.

`scripts/model-budget-proxy.py` is a loopback-only SiliconFlow admission proxy for this run. It allows only the three explicitly configured models/endpoints, reserves a conservative input/output upper bound before a request, persists the CNY 5 / 200 LLM request ceiling, reconciles returned token usage and denies new requests after any upstream error. Unfinished reservations remain charged across restarts; changing the state file's budget is rejected. Authorization headers, prompts and response bodies are not stored in the ledger. Its HTTP tests use only local mock servers. The proxy is an accounting safeguard for controlled evaluation and preview, not an invoice from the provider.

## Stage 3: Real runtime and isolated preview

`cmd/campus-real-eval` reuses the actual Campus composition root, evidence/replay checks and retrieval evaluator. It refuses unreviewed fixture hashes, non-loopback dependencies, an unnamed non-test database, absent explicit real-call consent and an unavailable/halted CNY 5 / 200-request budget. It reconciles active MySQL chunks against the candidate ES index before evaluation. The optional three-query intent probe selects a candidate only; it cannot qualify a model gate. Per-run memoization reuses successful real vectors and candidate lists between comparisons, without caching failures or inventing vectors.

A real citation metadata defect was fixed: hydrated citation titles now use the authoritative Document title, retaining the section hierarchy separately. A regression test covers a differently cased section heading and a spoofed search-projection title. QA expected document titles were not changed.

The budget proxy records actual response token counts and supports precisely priced, reviewed faster model candidates. Free chat models still count toward the 200 LLM request cap. Fractional prices use exact rational arithmetic and round upward to integer micro-CNY. After a free-channel 429, all traffic halted; only explicit user approval permitted a paid-channel resume, retaining all spent amounts and request counts. Authentication or balance failures cannot be resumed by this rate-limit command. Real quality findings and all evaluated model results are in [the real-provider report](monashmate-real-provider-acceptance.md).

The local preview is built from current code with isolated cold clones of MySQL 8.4.13, Redis 7.4.9 and ES 9.2.6. It contains 35 effective English Monash policies / 59 chunks and retains historical archived records. Original volumes and source databases/indexes were not changed. The dedicated publisher worker runs on its own stream/group. API, frontend, worker and model budget proxy remain loopback-only. No real key or database password is persisted in the repository or command-line arguments. Preview automation is paused to prevent unrequested background model charges.

## Stage 4: CI and browser coverage

CI now starts Elasticsearch alongside MySQL/Redis and runs the existing real publication/recovery/idempotence pipeline and stale-fact/scope retrieval test against separate disposable databases. Cold ES allocation exceeded the previous five-second integration-client deadline in this shared local environment. Integration deadlines alone were increased to 15 seconds with a two-minute overall bound; all state, ID, rollback, scope and idempotence assertions are retained. Final real dependency runs passed; failed earlier attempts remain recorded outside Git. No production timeout or quality threshold was changed for these tests.

Four Playwright tests cover demo-account filling, a student question with an official citation, department-specific UI restrictions, policy search/filter/version navigation, sign-out, feedback attribution saving and refusal to approve a failed strategy regression. They use explicitly labelled API-contract fixtures, fail on unexpected endpoints, and do not call external models. Real MySQL/Redis/ES and actual browser/API acceptance are separate checks. CI installs Chromium; local validation used the already installed Chrome browser. Browser reports, traces and generated output are ignored. The auto-generated Next.js AGENTS.md is retained as the framework requests.

Validation: full Go suite 1057 passed / 0 failed / 23 skipped; go vet, gofmt/diff checks, relevant six-package race suite, nine budget-proxy HTTP/accounting tests, four browser-contract tests and Next production build passed. Focused Go checks and CLI race were repeated after adding model probes. Two real dependency integration tests passed. macOS linker LC_DYSYMTAB warnings did not cause test failures. GitHub-hosted execution itself has not been run or claimed successful; these workflow commands were validated locally.

Local preview: http://127.0.0.1:3005 (API http://127.0.0.1:8085). Existing demo accounts are available through the login-page buttons. The preview uses the evaluated Qwen3-30B-A3B-Instruct-2507 candidate; checked-in production model defaults are unchanged. This is a local candidate preview, not a production deployment or approval of failed real LLM gates.

Final real browser acceptance: student chat returned HTTP 200 in 11.404 seconds, official library citation expanded, and the persisted conversation reopened after browser reload. Department administrator navigation remained scoped to Academic Affairs. System administrator policy filtering and feedback classification saving worked against the real cloned services. The preview tab is left open for inspection.

Final controlled spend snapshot: 93 LLM requests and 94 BGE embedding/reranker requests, estimated CNY 0.208039; all earlier attempts remain in the same ledger. Further manual preview questions continue under the original ceiling. Strict admission was executed and correctly blocks incomplete embedding/LLM quality evidence while accepting the complete real reranker report.

## Local Git checkpoints

- Stage 1: `4bdf91a` — Campus external reranker composition and preserved RRF fallback.
- Stage 2: `036ba61` — complete model-evidence contracts and persistent approved budget.
- Stage 3: `8b4dbe7` — shared real-runtime evaluator, authoritative citation title, actual model comparison evidence and isolated preview acceptance.
- Stage 4: browser/API-contract coverage and service-backed CI are committed separately after these checkpoints. Formal admission output is retained in `evidence/runtime-acceptance-20261117/model-admission.json`.

The two pre-existing protected untracked files were not read, changed or staged. No prior tracked changes existed at this task's baseline. Only task-owned changes entered these local commits; no push was performed.
