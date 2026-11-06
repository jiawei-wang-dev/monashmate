# Phase 11A.6 compatibility and cutover inventory

Authority remains the Phase 0 `testdata/contracts/endpoints.json`: 37 method/path
combinations and 41 frozen JSON fixtures. This is an inventory, not a traffic
switch. The legacy WatchOps handler still owns `POST /api/v1/chat`.

| Category | Count | Frozen routes | Current decision |
|---|---:|---|---|
| A. Cutover Required | 14 | auth login/me (2), departments GET (1), chat (1), chat sessions/history/delete (3), explicit feedback (1), documents (5), health (1) | 9 routed to Campus-compatible services; Campus chat and feedback targets are ready but deliberately not routed; 3 Campus session routes remain |
| B. Admin-only / Later | 13 | departments POST (1), implicit feedback (1), dashboard (1), review orders (3), document review (1), pending feedback (1), traces (1), insights (1), user memory (3) | Department create is routed. Candidate review and HITL use new system-admin APIs rather than claiming frozen compatibility. The other 12 are later work |
| C. Legacy-only | 5 | agents (1), skills (2), hooks (1), rules (1) | Preserve with the legacy console; these WatchOps concepts do not map to the Campus first release |
| D. No longer needed | 5 | loop run/jobs/job/stats/phase (5) | Do not migrate the automatic mutation loop. Campus replay/regression/candidate review is human-gated |

The four categories total exactly 37. Frozen implemented-and-routed count remains
10/37: auth (2), departments (2), documents (5), and health (1). Implemented
but intentionally not routed is now 2/37: Campus chat and explicit Campus
feedback. The five Category A routing gaps are chat, three session endpoints,
and feedback delegation.

## Same-path conflicts

- `POST /api/v1/chat`: the new authenticated `CampusChat` target accepts the
  frozen body, enforces department scope, runs the Campus Graph, maps through
  the frozen response adapter, and persists HITL output. It is not registered.
- `POST /api/v1/feedback`: safe Campus feedback resolves a server-owned trace
  by authenticated owner + session + exact query. The router retains one route
  and `CampusFeedbackCutover=false` keeps legacy behavior.
- A future router delegation must evaluate release policy before selecting a
  target. The kill switch must win over mode, gray assignment, or candidate.

Clients cannot supply trusted `trace_id`, `user_id`, Evidence IDs, or claim IDs
through the frozen feedback API. The service reloads the trace, checks owner and
response identity, derives evidence/claims from the stored response, and
revalidates them before persistence.

## Non-frozen readiness APIs

`/api/v1/admin/candidates/*` and `/api/v1/admin/hitl/*` are system-admin-only
operational APIs. They are not counted as frozen endpoint compatibility and do
not replace the old dashboard contract. HITL review records a decision only; it
does not mutate facts, prompts, memories, models, or release candidates.

Release modes, stable assignment, kill switch, and shadow isolation remain
policy/test primitives. No request-routing code consumes them in Phase 11A.6.
