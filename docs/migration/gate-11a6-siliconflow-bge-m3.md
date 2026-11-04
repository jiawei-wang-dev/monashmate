# Gate 11A.6: SiliconFlow BGE-M3 Real Embedding Integration

## Status

Engineering integration is implemented. The controlled real-provider gate is
**BLOCKED** in the 2026-11-04 validation environment because
`SILICONFLOW_API_KEY` is not available and the local Docker daemon is not
available. No mock, hash, or deterministic vector is accepted as real-model
evidence. Provider calls made by this validation run: **0**.

External Reranker, Department LLM, and Global LLM gates retain their previous
states. This gate does not authorize Phase 11B or a Campus traffic cutover.

## Provider architecture

The integration reuses `internal/retrieval/embedding.OpenAICompatible`. With a
base URL of `https://api.siliconflow.cn/v1`, the existing URL builder produces
`https://api.siliconflow.cn/v1/embeddings`; callers must not include
`/embeddings` in `WATCHOPS_EMBEDDING_BASE_URL`.

The provider sends `model`, `input`, and `dimensions`, authenticates with a
Bearer token read from the configured environment variable, and rejects:

- HTTP and timeout failures;
- malformed or oversized responses;
- a response vector count different from the input count;
- missing, duplicated, or non-contiguous response indexes; and
- any vector whose dimension is not exactly 1024.

The publishing processor performs a second count and dimension validation
before Elasticsearch Bulk. A provider or validation failure therefore occurs
before Bulk and before Version Activation. The authoritative Rebuilder never
changes Version status.

## Configuration

```dotenv
WATCHOPS_EMBEDDING_ENABLED=true
WATCHOPS_EMBEDDING_PROVIDER=openai_compatible
WATCHOPS_EMBEDDING_BASE_URL=https://api.siliconflow.cn/v1
WATCHOPS_EMBEDDING_API_KEY_ENV=SILICONFLOW_API_KEY
SILICONFLOW_API_KEY=
WATCHOPS_EMBEDDING_MODEL=BAAI/bge-m3
WATCHOPS_EMBEDDING_DIMENSION=1024
WATCHOPS_CAMPUS_INDEX_NAME=monashmate-campus-chunks-v3
```

The API key must be supplied at runtime. It must not be placed in a committed
configuration or evaluation report.

## Elasticsearch v2 to v3 migration

The former `monashmate-campus-chunks-v2` index has a 1536-dimensional vector
contract. Elasticsearch cannot change an existing `dense_vector` dimension in
place, so BGE-M3 writes to the new versioned
`monashmate-campus-chunks-v3` index. The v2 index is not deleted, overwritten,
or aliased by this change. No production alias or traffic is switched
automatically.

The v3 mapping preserves:

- `dense_vector` with `dims: 1024`, indexing enabled, and cosine similarity;
- CJK analysis for `title`, `section_path`, and `content`;
- BM25 query weights `title^3`, `section_path^2`, and `content`;
- `department_id` filtering;
- Document, Version, Chunk, time-validity, hash, paging, and dynamic metadata;
- `embedding_model`, `embedding_dimension`, and
  `embedding_input_version=campus-title-section-content-v1`.

## Authoritative rebuild

`cmd/campus-embedding-gate` uses the Phase 5 Rebuilder and performs:

1. Select only MySQL versions that are `active`, already effective at `as-of`,
   and not expired.
2. Load their authoritative Document, Version, and Chunk relationships.
3. Build unchanged embedding input as title, section hierarchy, and content.
4. Request real BGE-M3 vectors in configured batches.
5. Bulk index by stable Chunk ID into an isolated v3 test index.
6. Validate every Version's count and Chunk IDs.
7. Run a second identical rebuild pass to prove idempotency.
8. Validate total ES count against MySQL and require every indexed Chunk to
   match model `BAAI/bge-m3`, dimension 1024, and the input version.

The gate command refuses a MySQL database whose name does not contain `test`
and refuses an evaluation index that does not contain both `v3` and `test`.
It never deletes v2 or activates a Version.

Example isolated run after the seven controlled documents have been loaded:

```bash
export SILICONFLOW_API_KEY='set-outside-git'
export WATCHOPS_MYSQL_ENABLED=true
export WATCHOPS_CAMPUS_MYSQL_TEST_DSN='.../watchops_campus_test?...'
export WATCHOPS_MYSQL_DSN="$WATCHOPS_CAMPUS_MYSQL_TEST_DSN"
export WATCHOPS_ELASTICSEARCH_ENABLED=true
export WATCHOPS_ELASTICSEARCH_ADDRESSES='http://127.0.0.1:9200'
export WATCHOPS_CAMPUS_INDEX_NAME='monashmate-campus-chunks-v3-bge-m3-test'

go run ./cmd/campus-embedding-gate \
  -report data/eval/gate-11a6-siliconflow-bge-m3.json
```

The real ingestion integration test also runs the same two-pass BGE-M3 rebuild
and four retrieval experiments when all real dependency variables and
`SILICONFLOW_API_KEY` are present.

## Retrieval evaluation

The controlled suite contains seven real campus files, 34 Chunks, and ten
`real_document_qa` cases. It evaluates:

- BM25;
- Dense Retrieval;
- Hybrid Retrieval before reranking; and
- Hybrid Retrieval with the current rule-based fallback reranker.

The report records Recall@5, MRR, retrieval average/P95 latency, embedding
average/P95 latency, provider calls, and provider failure rate. The dataset has
explicit binary `relevant_files` judgments, so NDCG@5 is calculated. Repeated
Chunks from one relevant file receive relevance credit only once. If a future
dataset lacks explicit judgments, NDCG is omitted rather than fabricated.

### Historical mechanical baseline

| Mode | Phase 5 Recall@5 | Interpretation |
|---|---:|---|
| BM25 | 1.00 | lexical controlled-corpus baseline |
| Dense | 0.90 | deterministic test double; not semantic quality |
| Hybrid | 1.00 | deterministic test double plus lexical retrieval |

### Current real-model result

| Mode | Recall@5 | MRR | NDCG@5 | Retrieval latency |
|---|---:|---:|---:|---:|
| BM25 | not run | not run | not run | not run |
| Dense | not run | not run | not run | not run |
| Hybrid | not run | not run | not run | not run |
| Hybrid + fallback reranker | not run | not run | not run | not run |

Embedding latency and provider failure rate are also **not available** because
the real provider was not called. These values must be replaced only by output
from the controlled real-provider command or integration test.

No project-level retrieval quality threshold existed before this gate, so none
was invented or lowered. A successful controlled run records the real metrics;
the evidence is accepted only when the provider, model, dimension, v3 index,
input version, corpus counts, provider calls, zero failures, and all four
experiment records match the current configuration.

## Model Gate evidence

The evaluation JSON contains a credential-free `embedding_gate` object. The
existing model-gate command can consume it:

```bash
go run ./cmd/campus-model-gates \
  -embedding-report data/eval/gate-11a6-siliconflow-bge-m3.json
```

Only the Embedding Gate can become PASS from this evidence. The command still
returns non-zero while External Reranker, Department LLM, or Global LLM remain
BLOCKED.

## Known limitations

- The 2026-11-04 environment has no SiliconFlow credential, so semantic quality
  and real latency are not yet measured.
- Docker is unavailable in the same environment, so the isolated MySQL and
  Elasticsearch rebuild could not be executed here.
- The report is an auditable local artifact, not a cryptographically signed
  attestation. Production review must verify its origin and configuration.
- No alias switch, traffic cutover, External Reranker, Department LLM, Global
  LLM, Agent Graph, Chunker, Fact Plane, Evidence, or frontend change is part of
  this gate.
