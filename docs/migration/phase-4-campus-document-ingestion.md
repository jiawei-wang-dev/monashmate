# Phase 4: Campus document parsing and chunking

Phase 4 adds the application path from a source file to a pending Campus Fact
Plane version. MySQL remains authoritative, and Phase 3 remains the only path
from a committed outbox event to Redis, Elasticsearch, validation, and
activation.

## Boundary

```text
source reader
  -> bounded read + SHA-256
  -> format parser
  -> ParsedDocument normalization
  -> Go Campus Chunker (campus-v1)
  -> FactPlane.CommitPendingVersion
  -> pending version + chunks + outbox
```

The ingestion service never writes Redis or Elasticsearch and never activates
a version. No upload HTTP handler is added in this phase.

## Parser split

- TXT, Markdown, and HTML are parsed in Go.
- PDF and DOCX are parsed by `workers/parser-python/worker.py` using only
  `pypdf` and `python-docx`.
- The Python process receives one explicitly created temporary file and emits
  the neutral `ParsedDocument` JSON schema. It has no database, queue, search,
  authorization, retrieval, or agent access.
- The Go adapter uses argument-array process execution, context cancellation,
  bounded stdout/stderr, strict JSON decoding, a controlled temporary
  directory, and cleanup.
- PDF support is text extraction only. OCR and scanned PDF support are not
  included.

Parser errors distinguish unsupported format, corrupted input, empty/no
extractable text, timeout, output limit, and general parsing failure.

## Chunk strategy

`campus-v1` uses heading hierarchy, section boundaries, clauses, paragraphs,
lists, tables, and available PDF pages. Defaults are min 300, target 450, and
max 600 Unicode characters. Small units merge only inside one section. Long
paragraphs split first at sentence punctuation; tables remain whole even when
larger than the normal maximum.

Clause markers include `第X条`, `一、`, `（一）`, `1.`, `1、`, and `（1）`.
Markers are detected after sentence boundaries as well as at line start, so
multiple clauses on one physical line are preserved as distinct semantic
units.

Chunk content is normalized without changing punctuation, numbers, or policy
wording. `content_hash` is SHA-256 of normalized chunk content. A stable chunk
ID is derived from version ID, chunk index, content hash, and strategy version;
the same version retry therefore produces the same chunk identities.

## Configuration

```json
"campus_ingestion": {
  "max_document_bytes": 20971520,
  "parser_timeout": "30s",
  "chunk_target_size": 450,
  "chunk_min_size": 300,
  "chunk_max_size": 600,
  "python_executable": "python3",
  "python_worker_path": "workers/parser-python/worker.py"
}
```

Install the isolated worker dependencies with:

```sh
python3 -m venv .venv
.venv/bin/pip install -r workers/parser-python/requirements.txt
```

Real controlled-asset tests additionally require:

```sh
WATCHOPS_CAMPUS_ASSET_ROOT=/path/to/wenshu-project
WATCHOPS_CAMPUS_PARSER_PYTHON=/path/to/.venv/bin/python
```

The asset root is checked against the frozen manifest SHA-256 values. The
seven binaries remain controlled evaluation assets and are not promoted to
production-authoritative policy by these tests.
