# MonashMate

MonashMate is a campus administration assistant that answers questions against versioned policy sources. Students can inspect the evidence behind an answer. Department administrators maintain their own policies, and system administrators handle unresolved cases and evaluate proposed changes to answer quality.

## Product walkthrough

### Student chat

Ask about a campus process, reopen an earlier conversation, and expand the citations to inspect policy excerpts and official links when available.

![Student chat showing a transcript question, its answer and an expanded policy citation](docs/screenshots/student-chat.jpg)

### Knowledge library

The shared administrator workspace groups policies by department and supports title, filename and publication filters. Each row distinguishes the effective version from the latest submission. Open version history to inspect or upload a new version.

[![Knowledge library showing all 36 currently effective policies across seven departments](docs/screenshots/knowledge-library.jpg)](docs/screenshots/knowledge-library.jpg)

Open the image at full size to read the entire list.

### Review queue

System administrators can review flagged answers and their evidence. The queue separates **Needs review**, **Awaiting resolution**, and **Closed** cases.

![Review queue showing a demonstration case awaiting resolution](docs/screenshots/review-queue.jpg)

### Quality improvement

Feedback can become a replay case with explicit expected outcomes and sources. Administrators can compare a candidate with the current strategy. The optional feedback automation drafts candidates and runs diagnostic comparisons. Release review requires the complete regression suite, zero regressions, and at least one improvement. Approval records a decision for release review.

![Quality improvement workspace showing replay cases and strategy proposals](docs/screenshots/quality-improvement.jpg)

The screenshots are from the running local preview. The administrator workspace is shown once per workflow.

## Roles

| Preview account | Workspace and permissions |
| --- | --- |
| `student` | Policy chat, citations, conversation history, preferences and answer feedback |
| `jwc_admin` | Knowledge library, uploads and version management within the account's assigned departments |
| `admin` | Campus-wide knowledge management, review queue, quality improvement, and system insights |

When demo mode is enabled in the local frontend and the preview accounts have been seeded in the backend, the sign-in page offers one-click form fill for these accounts.

## Architecture

```mermaid
flowchart LR
    UI["Next.js web app"] --> API["Go / Gin API"]
    API --> Graph["Eino Campus Graph"]
    Graph --> Dept["Department-scoped execution"]
    Dept --> ES["Elasticsearch: BM25 + dense + RRF"]
    Dept --> SQL["MySQL: active policy and scope validation"]
    Graph --> Answer["Verified answer, citations or human review"]
    Graph --> Redis["Redis: session focus"]
    API --> SQL
    SQL --> Outbox["Outbox → Redis Stream → index worker"]
    Outbox --> ES
```

The graph routes questions to the appropriate departments. Department execution shares the configured campus index, with department filters on retrieval and MySQL validation before a policy excerpt is used as evidence. MySQL holds the authoritative documents, versions, chunks and learning records. The Python parser runs as a document worker.

## Local development

The Go backend is in this repository. The active Next.js frontend is in the companion checkout at `../wenshu-project/web` on `migration/go-gin-eino`. The repository's [release and preview runbook](docs/migration/monashmate-preview-release.md) covers the required MySQL schema, Elasticsearch index, publishing worker, model settings and evaluation workflow. For a full Campus preview, configure a local test database, Redis, Elasticsearch, the parser environment and model credentials, then provision the demo users and load policy documents. Keep credentials in the local environment. See [.env.example](.env.example) for variable names.

With the local dependencies and Campus configuration ready, run the backend and the publishing worker in separate shells using the same environment. Use an explicit local configuration file for the addresses and settings:

```bash
WATCHOPS_SERVER_ADDRESS=127.0.0.1:8085 go run ./cmd/server -config /path/to/local-campus.json
go run ./cmd/index-worker -config /path/to/local-campus.json
```

Then start the frontend from the companion checkout:

```bash
cd ../wenshu-project/web
npm ci
BACKEND_URL=http://127.0.0.1:8085 NEXT_PUBLIC_MONASHMATE_DEMO=true npm run dev -- --hostname 127.0.0.1 --port 3005
```

Open [the local preview](http://127.0.0.1:3005/). Use `/readyz` on the Go API to check runtime readiness and `/releasez` to check the separate model release requirements.

## Development reference

- [Campus publishing and release runbook](docs/migration/monashmate-preview-release.md)
- [English preview policy corpus](testdata/monash-preview-en/README.md)
- [Versioned release regression cases](testdata/eval/campus_release_v1.json)
- [Original WatchOps-Lite OnCall runtime](WATCHOPS-LITE.md)
- [License](LICENSE)
