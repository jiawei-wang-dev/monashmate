![MonashMate student interface at Clayton, with the Learning and Teaching Building, guides and a weekly planner](docs/screenshots/concept/clayton-en.png)

# MonashMate

**MonashMate helps Monash students find and verify campus policies.** Ask about enrolment, extensions or academic transcripts and open the source behind each claim. The Go backend uses CloudWeGo Eino to orchestrate retrieval-augmented generation (RAG), checking access, policy versions and effective dates before answering.

[Chinese](README.zh-CN.md) · [Student experience](#student-experience) · [Architecture](#architecture) · [Citation test](#citation-test) · [Run locally](#run-locally) · [Screenshots](#screenshots)

## Student experience

> How do I prepare for a graduate research milestone?

MonashMate brings the requirements from two documents into one answer. The first citation opens the graduate research handbook at the sentence about agreeing on a date. The second opens the instructions for the progress report and research plan.

[![Graduate research milestone answer with the matching sentence highlighted in the source reader](docs/screenshots/campus/research-sources.png)](docs/screenshots/campus/research-sources.png)

- **Ask a follow-up.** Reopen a conversation to check eligibility, documents or deadlines without repeating the whole question.
- **Read the source.** Citations open beside the answer on desktop and in a bottom sheet on mobile. Exact matches are highlighted. Paraphrases retain the full excerpt for comparison.
- **Flag an issue.** Students can inspect verification details and send feedback. When evidence is incomplete, the assistant can request clarification, limit its answer to supported claims or refer the question for review.

## Architecture

**Next.js and React** serve the student and administrator interfaces. The **Go / Gin API** authenticates requests, checks permissions and routes work to three branches covering questions, policy publication and feedback.

```mermaid
flowchart LR
    Web["Next.js<br/>Web app"] --> API["Go / Gin<br/>Access control"] --> Graph["Eino Graph<br/>Intent routing"]
    Graph --> Retrieval["Department search<br/>Elasticsearch"] --> Facts["MySQL<br/>Scope + version"] --> Answer["Verify answer<br/>Cite sources"]
    Graph --> Memory["Session memory<br/>Redis + MySQL"] --> Answer
    API --> Ingest["Ingestion<br/>Python + Go"] --> Outbox["MySQL<br/>Version + outbox"] --> Index["Redis Streams<br/>Index worker"] --> Activate["Check index<br/>Activate version"]
    API --> Review["Feedback<br/>Execution trace"] --> Replay["Replay cases<br/>Compare strategies"] --> Gate["Regression suite<br/>Human review"]

    classDef entry fill:#1d4ed8,stroke:#1e40af,color:#ffffff
    classDef chat fill:#edf4ff,stroke:#6595df,color:#153d76
    classDef publish fill:#eaf8f4,stroke:#53a495,color:#135b54
    classDef review fill:#fff6e7,stroke:#d89f4d,color:#754212
    class Web,API entry
    class Graph,Retrieval,Facts,Memory,Answer chat
    class Ingest,Outbox,Index,Activate publish
    class Review,Replay,Gate review
```

[Full-size diagram](docs/images/campus-workflows.svg) · [API routes](internal/transport/http/router.go) · [Eino graph](internal/campus/graph/graph.go) · [Source reader](frontend/src/components/Sources.tsx)

### How a question becomes a cited answer

1. **Route the request.** `POST /api/v1/chat` reloads account status and permissions. CloudWeGo Eino loads memory in parallel with [department tasks](internal/campus/department/fanout.go). These share an overall deadline, with per-task limits on time and tool calls.
2. **Retrieve passages.** Each department runs Elasticsearch BM25 first, followed by dense retrieval. [Each search returns up to 20 chunks](configs/config.json). Reciprocal Rank Fusion (RRF) combines rankings by chunk ID and retains up to 30 candidates.
3. **Check sources.** A [batched MySQL query](internal/campus/fact/mysql_store.go) checks department scope, active version and effective dates. Only eligible passages reach the [optional reranker](internal/campus/retrieval/service.go). Each retrieval returns up to five results. The [evidence processor](internal/campus/evidence/processor.go) verifies each copy’s content hash before deduplication.
4. **Generate and verify.** The [context assembler](internal/campus/context/assembler.go) combines evidence with the current topic from Redis and longer-term memory from MySQL. The [verifier](internal/campus/graph/verify.go) checks citation validity, coverage and conflicts between sources.

### Publication and quality controls

| Scenario | Design and safeguards |
| --- | --- |
| Keeping policies available during updates | Python extracts text and Go splits it into chunks. MySQL commits the pending version, chunks and outbox event together. Redis Streams sends the job to the [index worker](internal/campus/publishing/processor.go). Activation requires matching chunk counts and IDs. If indexing fails, the current policy remains available while it is in force. |
| Evaluating strategy changes | Reviewers turn feedback into [replay cases](internal/campus/learning/replay.go) with expected outcomes and required sources. The [11 release cases](testdata/eval/campus_release_v2.json) cover seven departments, follow-ups, cross-department questions, clarification and denied access. A candidate must pass the full suite, improve at least one outcome and introduce no regressions before [human review](internal/campus/learning/release_regression.go). |

## Citation test

**What happens if both searches rank a retired policy first?**

In the [workshop enrolment test](internal/transport/http/handler/campus_citation_test.go), version validation excludes the top-ranked policy. The API returns one citation to the active 2026 guide and preserves the original chunk index, `7`.

[![The 2026 workshop guide is the only source, with the excerpt located at Section 7](docs/screenshots/campus/workshop.png)](docs/screenshots/campus/workshop.png)

The `1` beside the answer identifies the first citation in this reply. `Section #7` identifies the source chunk. The reader uses the section path when available. The three-day deadline in the example is fictional.

Run the test from the repository root. Local fixtures stand in for search, embedding and storage services. No model key is required.

```bash
go test -p 2 -count=1 -v -run '^TestCampusChatVerifiedCitationRoundTrip$' \
  ./internal/transport/http/handler
```

Related tests cover [year boundaries and access scope](internal/campus/evidence/validation_scope_test.go), [deadlines and cancellation](internal/campus/retrieval/budget_test.go) and [blocking activation after indexing failures](internal/campus/publishing/publishing_test.go).

## Run locally

The full stack requires Go 1.23+, Node.js 24, Python 3, MySQL, Redis, Elasticsearch and configured embedding and language models.

<details>
<summary>Configure the services and start the API, index worker and web app</summary>

1. Follow the [runbook](docs/migration/monashmate-preview-release.md) to prepare an isolated database, migrations and index. Install the [Python parser dependencies](workers/parser-python/README.md), provision test users and load the [campus guides](testdata/monash-preview-en/README.md).
2. Use the [configuration](configs/config.json) and [environment example](.env.example) to set `WATCHOPS_CAMPUS_RELEASE_MODE=campus` and `WATCHOPS_CAMPUS_KILL_SWITCH=false`. Configure authentication, storage and models. External reranking requires credentials when enabled. Keep secrets local. Model providers may charge for requests.
3. Replace the example path with your local configuration. Start three terminals in the repository root. The API and worker should use the same configuration and environment.

**Terminal 1 · Go API**

```bash
WATCHOPS_SERVER_ADDRESS=127.0.0.1:8085 go run ./cmd/server -config /path/to/local-campus.json
```

**Terminal 2 · Index worker**

```bash
go run ./cmd/index-worker -config /path/to/local-campus.json
```

**Terminal 3 · Web app**

```bash
cd frontend
npm ci
BACKEND_URL=http://127.0.0.1:8085 NEXT_PUBLIC_MONASHMATE_DEMO=true \
  npm run dev -- --hostname 127.0.0.1 --port 3005
```

Open the [local web app](http://127.0.0.1:3005/). The account buttons autofill the form. The backend authenticates each login. Use `student` for questions, `jwc_admin` for scoped document management and `admin` for campus-wide policies and review.

[`/readyz`](http://127.0.0.1:8085/readyz) checks runtime dependencies. [`/releasez`](http://127.0.0.1:8085/releasez) also checks real-model evaluation reports.

</details>

[CI workflow](.github/workflows/verify.yml) · [Reliability checks](docs/migration/monashmate-preview-release.md#reliability-update) · [Apache 2.0 licence](LICENSE)

## Screenshots

### Sign in and ask a question

| Select a role | Start a conversation |
| :---: | :---: |
| [![Sign-in page with three account roles](docs/screenshots/campus/sign-in.png)](docs/screenshots/campus/sign-in.png) | [![Student workspace with previous chats and suggested questions](docs/screenshots/campus/chat-home.png)](docs/screenshots/campus/chat-home.png) |

### Mobile

Students can open a source in a bottom sheet, stop waiting or retry after a 30-second timeout. Switching conversations keeps a late response out of the new thread.

| View source | Needs review | Retry |
| :---: | :---: | :---: |
| [![Source excerpt on mobile](docs/screenshots/campus/mobile-source.png)](docs/screenshots/campus/mobile-source.png) | [![Review notice when evidence is missing](docs/screenshots/campus/mobile-review.png)](docs/screenshots/campus/mobile-review.png) | [![Retry action after a timeout](docs/screenshots/campus/mobile-timeout.png)](docs/screenshots/campus/mobile-timeout.png) |

*The chat screenshots use synthetic data and a simulated login. Mobile views use Chrome device emulation.*

### Campus views

The cover and the views below show a standalone student interface. Students can search eight bilingual guides, save checklists, plan their week and mix ambient sounds during a focus session. This interface uses local keyword search and a sample timetable. It runs independently of the Go service.

| Flinders Street at dusk | Lighthouse after dark |
| :---: | :---: |
| [![Student homepage at sunset](docs/screenshots/concept/flinders-dusk-en.png)](docs/screenshots/concept/flinders-dusk-en.png) | [![Student homepage at night](docs/screenshots/concept/lighthouse-night-en.png)](docs/screenshots/concept/lighthouse-night-en.png) |
| **Extension checklist** | **Focus timer and ambient sounds** |
| [![Extension guide with a checklist and university reference](docs/screenshots/concept/guide-en.png)](docs/screenshots/concept/guide-en.png) | [![A focus timer and ambient sound mixer](docs/screenshots/concept/focus.png)](docs/screenshots/concept/focus.png) |
