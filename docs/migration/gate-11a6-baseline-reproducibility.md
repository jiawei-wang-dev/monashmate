# Gate 11A.6.9: Baseline Reproducibility and Parser Versioning

## Status

- **Parser Versioning: PASS**
- **Chunker Versioning: PASS**
- **Baseline Manifest: PASS**
- **Deterministic Reproducibility: PASS**
- **Baseline Verify: PASS**

This gate converts `campus-retrieval-bge-m3-gate-11a67-25c` from an uncommitted evaluation snapshot into a versioned, machine-verifiable controlled baseline. It does not approve production quality, call a model, rebuild an index, or change production data.

## Original problem

Gate 11A.6.8 identified two reproducibility gaps:

1. The Gate 11A.6.6 PDF visual-line reconstruction had no explicit Parser Strategy Version.
2. The 25-chunk baseline depended on uncommitted parser changes and could not be identified by Git plus a stable manifest.

The existing `campus-v1` Chunker Strategy Version was already explicit, but parser provenance was not carried into chunk metadata.

## Parser version design

Parser, worker, normalization, and chunker versions are intentionally independent:

| Component | Version |
|---|---|
| PDF parser | `pdf-layout-reflow-v2` |
| DOCX parser | `docx-structure-v1` |
| Python parser worker | `campus-python-worker-v2` |
| Go text parser | `text-parser-v1` |
| Go Markdown parser | `markdown-parser-v1` |
| Go HTML parser | `html-parser-v1` |
| Go parser worker | `campus-go-parser-v1` |
| Normalization | `campus-normalization-v1` |

The PDF version advances independently because Gate 11A.6.6 changed only PDF layout reconstruction. DOCX retains its own v1 identity.

The worker emits `parser_strategy_version` and `parser_worker_version` in `ParsedDocument.Metadata`. Go normalization records `normalization_strategy_version`. The chunker copies all three values, plus its own version, into each final chunk's metadata. Ingestion persists the existing metadata JSON unchanged, so no schema migration is required.

Unversioned parser input is represented as `legacy-unknown`. Historical rows without these keys remain unmodified and are never backfilled as a newer parser version.

## Chunker version design

- Strategy Version: `campus-v1`
- Minimum size: 300 runes
- Target size: 450 runes
- Maximum size: 600 runes
- Overlap: 0
- Content hash: SHA-256 of UTF-8 chunk content
- Stable ID input: version ID, NUL separator, chunker strategy, NUL separator, chunk index, NUL separator, content hash
- Stable ID output: `chk_` plus the first 60 hexadecimal digest characters

Parser and normalization versions are provenance fields; they do not masquerade as the Chunker Strategy Version.

## Baseline manifest

Manifest:

`docs/migration/baselines/campus-retrieval-bge-m3-gate-11a67-25c.json`

The manifest freezes:

- baseline and schema IDs;
- all seven source paths and SHA-256 values;
- QA SHA-256 and Expected Terms data version;
- all 25 regenerated chunk IDs, ContentHashes, page ranges, and SectionPaths;
- parser, worker, normalization, and chunker versions;
- actual chunk sizes, zero overlap, ID rule, and hash rule;
- BGE-M3 provider/model/dimension/input version;
- Hybrid/BM25/Dense/RRF and index analyzer/similarity parameters;
- Gate 11A.6.7 and Gate 11A.6.8 evidence paths and SHA-256 values;
- aggregate metrics and baseline creation Git revision.

The manifest records its creation parent revision as `f62b44ec9608788c07e23e4a0e7d4363522c5f28` and explicitly states that the parser implementation was a working-tree change when the manifest was generated. Its `final_commit` field intentionally avoids a self-referential commit hash. The actual commit containing the manifest must be obtained from Git history and the final Gate report.

## Frozen source SHA-256

| Document | SHA-256 | Chunks |
|---|---|---:|
| 中法宿舍行李寄存承诺书.docx | `2bd005d4dd17c6592535dc7b3598061df2c4fb36db33820c68ff8cf8788d4acb` | 1 |
| 开题答辩分组安排.docx | `90415a7e7912e3b1b9d98bdfe8d11569a44d9afad894d60f3c7d697a2a7f04e3` | 4 |
| 心理测评操作说明.pdf | `b0277e601f74ca5dad313f782ef61ccc131e85afc49759546664125fa3e15ee9` | 1 |
| 研究生开题报告通知-中法未来.docx | `02d65847b017394ba0c4a63b2691568a8b501557bf718ea8cbf7be75c8c5a1a6` | 4 |
| 关于校园防汛应急响应措施的通知.docx | `d777eca26183cc9fcbd208f1e433a58fc9c5a0212c951878efd9e12f0d671a8f` | 11 |
| 关于防御第9号超强台风“巴威”的安全提示(1)(1).pdf | `4413a0f147242c5e4509e56e6d810fc31a2fb2d06cec4833ef8fa98371d72f66` | 3 |
| 暴雨天气致全体师生的温馨提醒.docx | `df21aa7cb9d1784dbe03cb304dab5abc91dd625f1664c16084102bd0c5de8d05` | 1 |

QA SHA-256: `0888a0fcf37d0086164c9a4f56ed502e3120e3f5abc4ac457ef863f3c21baeb5`.

## Reproducibility tests

The real-asset regression performs this path twice for every document:

`Original Document → Python Parser → Go Normalization → campus-v1 Chunker`

It compares the complete parsed documents and chunk drafts, then validates the manifest fields. The checks cover:

- 7/7 documents and original SHA-256;
- exactly 25 chunks;
- deterministic parser output and chunk output;
- stable chunk IDs and ContentHashes;
- PageStart/PageEnd and SectionPath;
- PDF/DOCX/worker/normalization/chunker versions;
- valid Unicode;
- unchanged 10-case QA and Expected Terms coverage;
- contiguous `涉水拍照` in the corrected PDF chunk.

No Chunk ID is hardcoded into the parser or chunker. The manifest contains expected identities so the verifier can detect future drift rather than silently rewrite the baseline.

## Baseline Verify command

```bash
WATCHOPS_CAMPUS_ASSET_ROOT=/path/to/wenshu-project \
WATCHOPS_CAMPUS_PARSER_PYTHON=/path/to/python \
go run ./cmd/campus-baseline-verify
```

The command is read-only and has no model, Elasticsearch, MySQL, Redis, Outbox, migration, or manifest-write path. Any mismatch returns a non-zero exit code and identifies the failing class/file/chunk.

Verified output:

```text
BASELINE ID: campus-retrieval-bge-m3-gate-11a67-25c

DOCUMENTS: 7/7
CHUNKS: 25/25
QA: 10/10

PARSER VERSION: PASS
CHUNKER VERSION: PASS
CONTENT HASH: PASS
CHUNK ID STABILITY: PASS
DOCUMENT SHA256: PASS
EXPECTED TERMS: PASS

BASELINE REPRODUCIBILITY: PASS
```

## Compatibility

- No database migration was needed because `campus_chunks.metadata` already stores provenance.
- Newly ingested chunks receive complete parser/normalization/chunker provenance.
- Historical chunks remain compatible; missing version keys mean legacy/unknown and are not rewritten.
- PDF and DOCX strategy versions are independent.
- Embedding input, retrieval ranking, Fact Plane, Evidence, Agent Graph, Memory, and frontend behavior are unchanged.

## Test results

The final Gate report records the completed validation commands and results. Required coverage includes:

- `gofmt -l .`
- `git diff --check`
- `go vet ./...`
- `go test -count=1 ./...`
- Python worker unit tests and compile check
- Parser, Chunker, Ingestion, Baseline package tests
- related Race tests
- real controlled-asset baseline verification

All normal Go tests run with `SILICONFLOW_API_KEY` removed from the process environment so they cannot accidentally invoke the real provider.

## Freeze and change policy

The frozen baseline is `campus-retrieval-bge-m3-gate-11a67-25c`. Any change to PDF/DOCX parsing, normalization, chunking, chunk identity, embedding input/model/dimension, analyzer/similarity, or retrieval parameters requires a new Baseline ID and a fresh regression evaluation. The old manifest must not be overwritten.

This is a controlled evaluation baseline. It does not approve the production Real Embedding Quality Gate or establish a production SLA.

## Unresolved items

- The seven binary source documents remain frozen in the sibling source repository rather than duplicated into this repository; verification requires an explicit asset root.
- Production quality thresholds remain proposed and await human approval.
- External reranker and Agent LLM gates remain outside this scope.

## Final status

- `PARSER VERSIONING: PASS`
- `CHUNKER VERSIONING: PASS`
- `BASELINE MANIFEST: PASS`
- `DETERMINISTIC REPRODUCIBILITY: PASS`
- `BASELINE VERIFY: PASS`
- `EMBEDDING API REQUESTS: 0`
- `RERANKER API REQUESTS: 0`
- `LLM API REQUESTS: 0`
- `PRODUCTION DATA CHANGES: 0`
