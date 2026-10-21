# Phase 11A compatibility and cutover readiness

Authority: Phase 0 `testdata/contracts/endpoints.json` (37 method/path combinations,
41 JSON contract fixtures) and its frozen `web/src/lib/api.ts` snapshot.

This inventory describes readiness only. `/api/v1/chat` and production traffic
remain on the legacy WatchOps handler.

| Area | Frozen routes | Phase 11A state | Notes |
|---|---:|---|---|
| Auth | 2 | Implemented and routed | Campus JWT, current user/status/scope reload |
| Departments | 2 | Implemented and routed | Create remains system-admin only |
| Chat answer | 1 | Legacy WatchOps conflict | Campus DTO mapper exists; no cutover |
| Chat session/history | 3 | Missing for Campus | Current WatchOps history paths differ |
| Explicit feedback | 1 | Implemented, not routed by default | Safe server-side trace binding; explicit router delegation required |
| Implicit feedback | 1 | Missing | No safe Campus learning semantic frozen for copy/follow-up/abandon |
| Documents | 5 | Implemented and routed | Upload is async pending/outbox; department RBAC enforced |
| Review/dashboard/loop/skills/hooks/rules/traces | 18 | Legacy-only or not needed for first cutover | Candidate review has a new minimal system-admin backend; old automatic loop is not migrated |
| User memory | 3 | Missing compatibility HTTP | Campus Memory domain exists; old CRUD contract is not yet routed |
| Health | 1 | Preserved | `/healthz` unchanged; `/readyz` is a separate readiness endpoint |

Summary:

- Implemented and routed from the frozen inventory: 10/37.
- Implemented but intentionally not routed by default: 1/37 (Campus feedback).
- Same-path legacy conflicts: `POST /api/v1/chat`, `POST /api/v1/feedback`.
- Document handlers call Campus application services only; they do not write
  MySQL, Redis, or Elasticsearch directly.
- Candidate review endpoints are readiness APIs, not replacements for the old
  automatic loop/admin dashboard.

## Feedback binding

The frozen feedback body cannot name a trusted Trace/Response identity. The
Campus handler therefore resolves the most recent completed trace by the
authenticated owner, session ID, and exact query. Client-provided answer text
is never used as response identity. Evidence and claim associations are taken
from that persisted trace and revalidated by the Learning Service.

The router retains one route registration. `CampusFeedbackCutover=false` keeps
the existing WatchOps handler; a future explicit cutover may delegate the same
path to the Campus handler. Phase 11A leaves the flag false.

## Release boundary

Release modes (`legacy`, `shadow`, `gray`, `campus`), stable assignment, kill
switch, and shadow execution are implemented as policy primitives only. The
default configuration is `legacy`, `gray_percent=0`, `kill_switch=true`. No
request-routing code consumes the assignment utility in Phase 11A.
