# Phase 0: MonashMate migration baseline

Freeze date: 2026-10-19 (Australia/Melbourne)

This phase records compatibility and migration inputs only. It does not add
MonashMate business behavior to WatchOps-Lite.

## Git baseline

### WatchOps-Lite (migration target)

- original branch: `main`
- original commit: `c664518` (`docs: add Chinese README`)
- migration branch: `migration/monashmate-go`
- tracked changes before Phase 0: none
- pre-existing untracked files:
  - `Agent面经整理.md`
  - `docs/WatchOps-Lite_今日改动面试说明.docx`
- conflict assessment: neither file overlaps the Phase 0 paths; both remain
  unmodified, untracked, and excluded from the Phase 0 commit.

The migration branch did not exist before this phase and was created locally
from `c664518`. No remote operation was performed.

### Original MonashMate (migration source)

- branch: `migration/go-gin-eino`
- commit: `bc63b9e32c91c84a891dc7e3593ed1b603a6ccce`
- pre-existing untracked files:
  - `docs/GO_MIGRATION_STATUS.md`
  - `docs/go-migration/`
- source-repository files were read only; its dirty files were not used as
  migration authority and were not modified.

## API compatibility freeze

The authoritative client snapshot is
`wenshu-project/web/src/lib/api.ts` with SHA-256
`ff96ef35118e188018d42da2ee59a37740ee7111570db91b0d94a82e3a90da8c`.
Imports and field usage were cross-checked in `web/src/app/` and
`web/src/components/`.

The complete method/path/client-function inventory is in
`testdata/contracts/endpoints.json`. Representative payloads are in the same
directory.

Compatibility responses use:

```json
{
  "code": 0,
  "message": "ok",
  "data": {}
}
```

The frontend rejects both non-2xx HTTP responses and non-zero envelope codes.
The exception is `GET /healthz`, for which the frontend only checks
`Response.ok`. Authenticated requests use `Authorization: Bearer <token>` and
the browser token key is `wenshu_token`.

The confirmed `ChatResult` fields are:

- `session_id`
- `answer`
- `citations[]` with `doc_id`, `doc_title`, `dept_id`, `chunk_index`,
  `section_path`, and `snippet`
- `dept_ids`
- `confidence`
- `intent_type`
- `verification` with `passed`, `score`, and `issues`
- `retrieved_count`
- optional/nullable `route`, with `dept_ids`, `dept_names`, `matched_by`,
  `confidence`, and `reasons`

These payloads are external DTOs only. A later compatibility adapter under
`transport/http/compat` may translate them to new domain types; graph state and
domain models must not import or mirror these legacy DTOs by default.

## Department asset freeze

`testdata/campus/departments.json` freezes seven identifiers from
`wenshu-project/backend/scripts/seed_data.py`:

- five seed-only departments: `dept_jwc`, `dept_xsc`, `dept_cwc`, `dept_rsc`,
  `dept_yjsy`
- two departments with controlled document samples: `dept_zfxy` (4 files) and
  `dept_hqaq` (3 files)

Only ID/name/category metadata is frozen for migration. The seed glossary,
default rules/hooks/skills, demo users, and the hard-coded 2025-2026 calendar
are not classified as authoritative policy data.

## Controlled document freeze

`testdata/campus-documents/manifest.json` records all seven source files with
relative path, department, filename, file type, byte size, and SHA-256. The
binary files remain unchanged in the source repository and are not duplicated
in Phase 0. Their classification is `controlled_sample_evaluation_asset`, not
production-authoritative policy.

## Evaluation freeze

`testdata/eval/real_document_qa.json` preserves all 10 source cases:

- `dept_zfxy`: 6 cases
- `dept_hqaq`: 4 cases
- source-document coverage: all 7 controlled files

The source file SHA-256 is
`0888a0fcf37d0086164c9a4f56ed502e3120e3f5abc4ac457ef863f3c21baeb5`.
Questions, expected terms, and metadata were not rewritten.

## WatchOps validation baseline

Run before any Phase 0 files were added:

| Command | Result |
|---|---|
| `go test ./...` | PASS |
| `go vet ./...` | PASS |
| `go test -race ./internal/agent/...` | PASS |
| `go test -race ./internal/tool/...` | PASS |
| `go test -race ./internal/memory/...` | PASS |

The race commands emitted a macOS linker warning about a malformed
`LC_DYSYMTAB` symbol count. All commands exited 0 and reported no test or race
failure; the warning is recorded as an environment/toolchain observation.

## Phase boundary

This phase does not implement or alter Fact Plane, authentication, document
versions, Elasticsearch, Redis Streams, agent graph/runtime, department agent,
retrieval/evidence, memory runtime, feedback loop, MySQL schema, or Redis
session behavior. No existing runtime or business-chain file is modified.

## Findings that refine the earlier inventory

- The frontend contract contains 37 method/path entries, not only the headline
  auth/chat endpoints; admin loop jobs, review flows, document jobs, user
  memory, department creation, and health probing are active client concerns.
- `route` is optional and nullable, while all other top-level `ChatResult`
  fields shown above are required by the TypeScript interface.
- Document upload bypasses the shared JSON request wrapper so the browser can
  set the multipart boundary, but it still expects the standard response
  envelope.
- `/healthz` has no frontend JSON-shape dependency.
- Only two of seven seeded departments have controlled sample files.
- The QA baseline contains exactly 10 cases and covers every controlled source
  file; the emergency-phone case intentionally references two documents.
