# MonashMate

English | [简体中文](README.zh-CN.md)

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

## Architecture and design decisions

A campus answer can be wrong even when the retrieved passage looks relevant. The policy might have expired, belong to a department outside the user's scope, or cover only one part of the question. MonashMate addresses those failures at different points in the request, with explicit checks around routing, retrieval, execution, and verification.

```mermaid
flowchart LR
    UI["Next.js web app"] --> API["Go / Gin API"]
    API --> Intent["Eino: intent and route"]
    Intent --> Memory["Session focus and memory"]
    Intent --> Dept["Parallel department runners"]
    Dept --> ES["Shared Elasticsearch index"]
    Dept --> SQL["MySQL Fact Plane"]
    Memory --> Context["Context assembly"]
    Dept --> Context
    Context --> Verify["Synthesize, verify, finalize"]
    Verify --> Result["Cited answer, clarification, or review"]
```

| Design decision | Why it matters |
| --- | --- |
| **Explicit graph with bounded department ReAct** | Intent and routing can stop early. Department runners handle local tool use with an allowlist, step and call limits, deadlines, repeated-call detection and no-progress stops. The global graph retains control of final synthesis and verification. |
| **Department runners inside one Go service** | Each department can have its own scope, retrieval settings and execution limits. Bounded parallel fan-out reduces waiting on independent branches, and a timeout in one branch can leave usable evidence from another. The configured campus index is shared. |
| **Separate authority from search** | MySQL governs documents, versions and effective dates. Elasticsearch ranks candidates. Batch validation checks department scope and active, time-valid versions before candidates become answer evidence. |
| **Treat evidence as a structured contract** | Retrieval and eligible tool outputs carry provenance. Evidence processing checks eligibility, scores relevance, authority and freshness, and builds a citation allowlist. Verification checks claims and coverage before finalization. |
| **Budget context by role** | Redis session focus helps resolve follow-ups. Episodic, user and organisational memory can provide context. The assembler applies scope and relevance checks, prioritises the current question and validated evidence, and limits context by character count. |
| **Separate feedback from release decisions** | Business traces and replay cases make a reported failure reproducible. A diagnostic run can show whether a candidate helps on a case. Release eligibility also requires evidence of improvement on the versioned suite without regressions or scope leakage. |

## How the main workflows work

### Ask, retrieve and verify

1. The API loads the caller's permissions. Intent recognition and routing decide whether to proceed, ask for clarification, or stop. Department selection is checked against the caller's scope.
2. Each selected department retrieves candidates within its scope. BM25 handles exact wording such as policy names, numbers and clause references. Dense search handles paraphrases. Reciprocal Rank Fusion combines their rankings, with reranking available when configured.
3. The fact layer validates candidates against MySQL. Department results and memory flow into the context assembler. The global graph synthesizes an answer, verifies its evidence and coverage, and finalizes the result. An incomplete result can be limited or sent for human review.

### Publish a new policy version

```mermaid
flowchart LR
    Upload --> Parse["Python parser and Go chunker"]
    Parse --> Write["MySQL transaction: pending version, chunks, outbox"]
    Write --> Stream["Redis Stream"]
    Stream --> Index["Embed, bulk index, and validate chunks"]
    Index --> Activate["MySQL activation transaction"]
```

The pending version, chunks and outbox event commit together. The worker validates the Elasticsearch write before requesting activation. Activation checks the candidate's effective and expiry dates and updates the active version transactionally. The previous version can continue serving while the replacement is being indexed. This keeps the publishing pipeline recoverable when embedding or indexing fails.

### Investigate feedback and evaluate a change

A Business Trace records execution and evidence decisions. Feedback can be attributed to an intent, retrieval, knowledge or generation gap. A reviewer can turn it into a replay case, correct the expected outcome and required sources, and compare the baseline with a candidate.

The optional automation currently handles repeated generation gaps in one department and proposes the allowlisted evidence-excerpt strategy. It creates replay drafts and can run a diagnostic comparison once cases are approved. The formal suite covers seven departments plus follow-up context, a cross-department question, clarification and a denied department request. Human approval creates a release review record. Automatic generation of arbitrary skills, rules or hooks and automatic promotion of learned strategies are outside the current workflow.

### Operational checks

- **Runtime readiness** checks whether the configured dependencies can serve requests. **Release readiness** checks for the required real-model evaluation evidence separately.
- **Storage reconciliation** verifies that current MySQL chunks match the configured Elasticsearch index by department, document, version, chunk identity and content hash.
- **Prometheus metrics and business traces** help investigate execution and publishing failures. Integration tests and versioned replay fixtures exercise failure paths and permissions.

## Implementation details

| Feature | How it works and why | Code |
| --- | --- | --- |
| Sign-in and department access | Login checks a bcrypt password hash and issues an HMAC-signed token. Subsequent requests verify the token and reload the user's status and permissions so account disabling and scope changes can take effect on the next request. | [Auth service](internal/campus/auth/service.go) · [HTTP routes](internal/transport/http/router.go) |
| Cross-department answers | The global graph creates scoped department tasks. Fan-out has a concurrency limit and an overall deadline. Each runner has its own deadline and tool budget. The graph combines the available evidence and decides how to finalize the answer. | [Graph](internal/campus/graph/graph.go) · [Fan-out](internal/campus/department/fanout.go) · [Department runner](internal/campus/department/runner.go) |
| Knowledge publishing | Documents, versions, and chunks have separate records. A Redis Stream consumer indexes the version and checks chunk count and IDs before activation. The consumer group can reclaim idle deliveries. Exhausted retries go to a dead-letter stream. | [Ingestion](internal/campus/ingestion/service.go) · [Processor](internal/campus/publishing/processor.go) · [Worker](internal/campus/publishing/worker.go) |
| Context and verification | Redis session focus supports follow-ups, and MySQL memory supplies additional context. The verifier checks claims, citations, coverage and conflicts, with a controlled synthesis retry path. | [Session store](internal/campus/session/redis_store.go) · [Context assembler](internal/campus/context/assembler.go) · [Verifier](internal/campus/graph/verify.go) |
| Review and strategy evaluation | Answer reviews track case decisions. Strategy replays track expected outcomes, comparison results and release decisions. The formal release gate requires the complete suite, which keeps a single diagnostic success from qualifying a candidate for release. | [Human review](internal/campus/learning/hitl.go) · [Replay](internal/campus/learning/replay.go) · [Release gate](internal/campus/learning/release_regression.go) |

### Hybrid retrieval order

The Campus service runs BM25 followed by dense retrieval, with a department filter on both. RRF groups candidates by chunk ID and adds `1 / (k + rank)` for each ranking in which a chunk appears. Using ranks lets the two retrievers contribute without comparing their raw scores directly. The checked-in configuration requests up to 20 candidates per retriever, sets `k` to 60, and returns up to five results.

After fusion, batch validation drops invalid candidates and uses MySQL text and metadata to hydrate the survivors. A configured reranker sees only validated candidates. A failed query embedding or an invalid vector dimension returns a retrieval error. The controlled evaluation documents the measured corpus and scope. [Retrieval service](internal/campus/retrieval/service.go) · [Configuration](configs/config.json) · [Controlled evaluation](docs/migration/gate-11a6-post-parser-retrieval-evaluation.md)

### Evaluation and deployment scope

Department agents run within one Go process, with per-task scope and execution limits. Release regression uses the checked-in cases, while retrieval quality has a separate controlled evaluation. Learning automation proposes the predefined evidence-excerpt strategy for human review. [Release cases](testdata/eval/campus_release_v1.json) · [Learning automation](internal/campus/portal/automation.go)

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

Open [the local preview](http://127.0.0.1:3005/).

![MonashMate sign-in page with three demo account cards](docs/screenshots/sign-in.png)

In local demo mode, click the Student, Department administrator, or System administrator card to autofill the sign-in form, then click **Sign in**.

Use `/readyz` on the Go API to check runtime readiness and `/releasez` to check the separate model release requirements.

## Development reference

- [Campus publishing and release runbook](docs/migration/monashmate-preview-release.md)
- [English preview policy corpus](testdata/monash-preview-en/README.md)
- [Versioned release regression cases](testdata/eval/campus_release_v1.json)
- [Original WatchOps-Lite OnCall runtime](WATCHOPS-LITE.md)
- [License](LICENSE)
