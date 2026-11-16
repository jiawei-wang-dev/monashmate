# Campus agent recovery

Task baseline: `d4cef05` on `migration/monashmate-go`, 2026-11-17.
Only two protected untracked files existed; neither is read or changed. Original QA, expected facts, document judgements and model gate contracts remain unchanged. The same approved CNY 5 / 200 LLM-request ledger starts this task at 93 LLM / 94 free-provider requests, CNY 0.208039, with no pending reservation.

## Stage 1 — Follow-up context

Intent extraction previously received only the prior intent/slots, not the department or topic. It could classify a pronoun follow-up as incomplete even after a successful campus answer. The runtime now supplies the permitted prior department scope and a bounded topic hint. Online session focus retains one authoritative cited document title rather than the user's raw message or a generated policy answer. Ambiguous multi-document topics are not guessed.

A single-department reference can reuse the prior route, but only after current principal-scope intersection and normal route/config validation. Explicit current topics take precedence, revoked departments cannot be restored, and the original question remains unchanged in traces. Retrieval receives the topic plus the literal follow-up. Confidence thresholds are unchanged; low-confidence output still clarifies. Intent and route strategy versions advance to v2, invalidating old model evidence.

Graph/provider package tests passed, including new context propagation, scoped follow-up retrieval, revoked/ambiguous scope, explicit new topic, topic privacy and Unicode length checks. Real fixed-suite acceptance follows after all three fixes; no mock is claimed as a real LLM PASS.
