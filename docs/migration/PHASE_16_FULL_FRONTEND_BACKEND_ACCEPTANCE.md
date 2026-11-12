# Phase 16 Full Frontend / Backend Acceptance

## Executive summary

Phase 16 replaced the preview-only wiring with the Campus runtime and audited the
single-page MonashMate frontend against the Go API. Authentication, scoped fact
assets, session history, user memory, HITL review, governance projections and the
Agent network now use the existing MySQL/Redis/Elasticsearch-backed services.
Legacy admin URLs are no longer registered as fixed empty responses.

The acceptance status is **PARTIAL**. The connected surfaces below work in the
isolated local environment. A real end-to-end answer was not repeated after the
final fixes because this phase explicitly forbids real Embedding API calls, while
the frozen production-candidate Hybrid path needs a real query embedding. The
automatic evolution-loop trigger also remains unavailable because the repository
does not define approved trigger, deployment and rollback product rules.

## Repositories and runtime

- Go backend: `WatchOps-Lite`, branch `migration/monashmate-go`, baseline HEAD
  `881dc288b16933676ee5826014aab43085eb75dc`.
- Frontend: `wenshu-project/web`, Next.js 15 / React 19 / TypeScript.
- Frontend: `http://127.0.0.1:3001`.
- Backend: `http://127.0.0.1:8081`.
- Test-only dependencies: MySQL database `watchops_monashmate_preview_test`,
  Redis on `127.0.0.1:6379`, Elasticsearch index
  `monashmate-campus-chunks-v3-preview-test`.
- The frozen retrieval manifest, QA, chunk IDs, content hashes, BGE-M3 settings,
  RRF parameters and external-reranker-disabled default were not changed.

## Frontend page inventory

The frontend has one Next.js application route (`/`) and switches the authenticated
workspace by role.

| Surface | Main component | Acceptance |
|---|---|---|
| Login / role recognition | `Login.tsx` | PASS |
| Student trusted-QA workspace | `Chat.tsx` | PARTIAL (UI/session verified; final real answer not rerun) |
| Recent sessions and history | `Chat.tsx` | PASS |
| Explicit user memory | `Chat.tsx` | PASS |
| Governance overview | `OverviewPanel.tsx` | PASS |
| Department and document assets | `DeptPanel.tsx` | PASS for read/scoped display; upload not executed |
| HITL trusted review | `ReviewPanel.tsx` | PASS with empty-state verification |
| Governed learning loop | `LoopPanel.tsx` | PARTIAL; real read model, no approved automatic runner |
| Memory and experiments | `InsightsPanel.tsx` | PASS for system admin |
| Department Agent network | `AgentPanel.tsx` | PASS |

The UI no longer claims that local Agent units are Kubernetes HPA deployments,
that the fact plane uses MongoDB, that upload generates a legacy QA review order,
or that unsupported loop jobs/hooks/rules are running.

## API contract audit

| Frontend function | Method and path | Go handler / service | Result |
|---|---|---|---|
| Login | POST `/api/v1/auth/login` | Campus auth | PASS |
| Current user | GET `/api/v1/auth/me` | Campus auth | PASS |
| Departments | GET/POST `/api/v1/departments` | Campus compatibility/admin | PASS; POST system-admin only |
| Chat | POST `/api/v1/chat` | Campus Graph runtime | WIRED; real Hybrid execution pending permitted gate |
| Sessions | GET `/api/v1/chat/sessions` | Redis conversation service | PASS |
| History | GET `/api/v1/chat/:id/history` | Redis conversation service | PASS |
| Delete session | DELETE `/api/v1/chat/:id` | conversation + session focus | unit/API contract PASS |
| Explicit feedback | POST `/api/v1/feedback` | Campus learning service | PASS |
| Implicit feedback | POST `/api/v1/feedback/implicit` | trace event append | PASS (new) |
| Documents | GET `/api/v1/documents` | Campus admin/fact | PASS |
| Document detail | GET `/api/v1/documents/:id` | Campus admin/fact | contract PASS |
| Upload | POST `/api/v1/documents/upload` | governed ingestion | NOT RUN (would invoke embedding publication) |
| Ingestion job | GET `/api/v1/documents/jobs/:id` | fact outbox job | contract PASS |
| Version status | POST `/api/v1/documents/:id/status` | Campus activation/archive | NOT MUTATED |
| User memory | GET/POST `/api/v1/memory/me` | MySQL memory service | PASS |
| Forget memory | DELETE `/api/v1/memory/me/:id` | owner-checked MySQL delete | PASS |
| Dashboard | GET `/api/v1/admin/dashboard` | scoped portal projection | PASS |
| Agent network | GET `/api/v1/admin/agents` | scoped portal projection | PASS |
| HITL list/review/resolve | `/api/v1/admin/hitl...` | Campus HITL service | PASS; system-admin only |
| Strategy candidates | GET `/api/v1/admin/candidates` | review service | PASS; system-admin only |
| System insights | GET `/api/v1/admin/system-insights` | portal projection | PASS; system-admin only |

The old frontend client still contains unreferenced compatibility methods for
`review/orders`, `skills`, `hooks`, `rules` and `loop/jobs`. No component calls
them after this phase, and the backend deliberately does not return fake `200 []`
responses for them.

## Root causes and repairs

1. `/api/v1/chat` was registered against the generic WatchOps DTO/runtime. The
   bootstrap now composes the Campus Graph, providers, retrieval, evidence,
   session focus, memory, learning trace and department execution path and injects
   it into the Campus handler.
2. Session history was not represented by a frontend-compatible persistence
   service. An owner-keyed Redis conversation service now stores, lists, reads and
   deletes user/assistant messages with TTL.
3. Long-term-memory APIs were missing. Owner-checked MySQL list/put/delete handlers
   were added.
4. Agent network returned 404. A MySQL/config-backed portal projection now exposes
   scoped department units and fact counts.
5. Eight legacy governance paths returned fixed empty arrays. They were removed;
   the frontend now uses real HITL cases and strategy candidates and labels the
   unsupported automatic loop honestly.
6. Department dashboards could expose global department rows. Portal queries now
   restrict departments to the authenticated principal; global insights remain
   system-admin only.
7. Implicit copy/follow-up/abandon calls had no route. They now append owner-bound
   business-trace events without converting them into false helpful/unhelpful votes.
8. React effects returned state-setter values. The effects now return `void`,
   avoiding invalid cleanup behavior.

## Role and browser acceptance

### Student

- Login: PASS.
- Student workspace and quick questions: PASS.
- Existing persisted sessions/history: PASS (two sessions displayed and opened).
- Memory API create/list/delete: PASS using a temporary record that was removed.
- Fresh real answer/citations: NOT RUN after final changes because real embedding
  calls are prohibited in this phase.

### Department administrator

- Login and scoped dashboard/Agent endpoints: PASS.
- Dashboard returned only `dept_jwc`; student admin access returned 403.
- Global insights and cross-department HITL are explicitly unavailable (403 / UI
  explanation), rather than leaking global data.
- Upload/archive/activation mutations were not executed.

### System administrator

- Login: PASS.
- Overview, knowledge assets (7 documents / 25 chunks), HITL empty state,
  read-only governed loop, memory/experiments and all seven Agent units rendered
  successfully in the browser.
- Dashboard, agents, insights, HITL and candidates endpoints returned 200.

## Persistence and security

- JWT authentication is enforced server-side; no API key is present in frontend
  source or build output.
- Student access to `/api/v1/admin/dashboard`: 403.
- Department-admin access to global insights: 403.
- Department-admin dashboard department IDs: only `dept_jwc`.
- User-memory ownership is checked by the service. A temporary acceptance record
  survived a read and was then deleted; no test record remains.
- MySQL remains the fact source of truth. Redis owns conversation/session focus.
- No production database, production alias or production index was modified.

## Validation

- `gofmt`: PASS.
- `git diff --check`: PASS in both repositories.
- `go vet ./...`: PASS.
- `go test -count=1 ./...`: PASS.
- `go build ./...`: PASS.
- `go test -count=1 -race ./...`: PASS (macOS linker emitted non-fatal
  `LC_DYSYMTAB` warnings; all packages completed successfully).
- Frontend `npm run build`: PASS.
- Frontend has no `npm test` script; this is a test-coverage gap, not a skipped
  passing suite.
- Browser console/page checks: no application error visible on the audited pages.

## Remaining gaps

1. Real fresh chat completion and citation display require a separately approved
   run that may call the real BGE-M3 query embedding endpoint.
2. Automatic Loop triggering, phase mutation, hook/rule deployment and rollback
   need explicit product rules and a persisted worker; they remain disabled.
3. Upload and version mutations need a disposable ingestion acceptance run with
   explicit embedding-call approval.
4. The frontend needs a dedicated automated component/E2E test suite.
5. Department-level learning records need an authoritative queryable department
   column before department admins can receive scoped feedback/trace aggregates.

## Final status

```text
FRONTEND PAGE AUDIT: PASS
API CONTRACT AUDIT: PASS
CHAT WORKFLOW: PARTIAL
SESSION MANAGEMENT: PASS
LONG-TERM MEMORY: PASS
KNOWLEDGE ASSETS: PASS (READ PATH)
TRUSTED REVIEW: PASS
EVOLUTION LOOP: PARTIAL
AGENT NETWORK: PASS
STUDENT PREVIEW: PARTIAL
DEPARTMENT ADMIN: PASS
SUPER ADMIN: PASS

RBAC: PASS
DEPARTMENT SCOPE: PASS
DATA PERSISTENCE: PASS
BROWSER E2E: PARTIAL

GO TEST: PASS
GO RACE: PASS
GO VET: PASS
GO BUILD: PASS
FRONTEND BUILD: PASS

FROZEN BASELINE: UNCHANGED
PRODUCTION DATA CHANGES: 0
GIT COMMIT: NO
GIT PUSH: NO

PHASE 16 FINAL STATUS: PARTIAL
```
