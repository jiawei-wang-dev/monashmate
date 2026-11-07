# Phase 13 Parser Dependency Alignment

Date: 2026-11-08

## Decision

The frozen Campus retrieval baseline was produced and approved with:

- Python `3.13.5`
- `pypdf==6.19.0`
- `python-docx==1.2.0`
- `lxml==6.1.3`
- PDF strategy `pdf-layout-reflow-v2`
- worker strategy `campus-python-worker-v2`

The repository previously pinned Python 3.12 in the runtime image and `pypdf==6.1.1` in the parser requirements. That environment changed the first chunk content hash for the typhoon PDF. The manifest, source PDF, expected content hash, chunk ID, parser strategy, normalization, and chunker were not changed.

Phase 13 aligns the runtime to the approved environment by pinning `python:3.13.5-slim-bookworm` and `pypdf==6.19.0`. The other dependency pins remain unchanged.

## Docker structure

The Dockerfile now has an isolated `parser-runtime` base containing the exact Python runtime, dependency lock, configuration, and worker. Both targets inherit it:

- `parser-gate`: Python worker only, used for real container reproducibility checks.
- `runtime`: the production server/worker/retention binaries layered on the same parser runtime.

This keeps parser verification independent from the Go builder without creating a second dependency definition. The production target remains the final/default target. Both targets run as the non-root `watchops` user.

The dependency lock regression test checks the exact Python image, all three exact Python package pins, and the presence of the isolated parser gate. Ranges such as `pypdf>=6.19.0` are rejected by the exact-line assertions.

## Build evidence

Docker Hub was unreachable from the test host during the first two build attempts. The same official Python image tag was retrieved through the public ECR Docker Official Images mirror and locally tagged for an offline `--pull=false` build.

- Base image digest: `sha256:4c2cf9917bd1cbacc5e9b07320025bdb7cdf2df7b0ceaccb55e9dd7e30987419`
- Parser gate image ID: `sha256:ff0c5c2e48625ce65440bdfdef867a406cb023e8ea0d5f635976f0abcf2a2cdf`
- Container user: `watchops`
- Worker entrypoint: `python3 /app/workers/parser-python/worker.py`

The container reported:

```text
python=3.13.5
pypdf=6.19.0
python-docx=1.2.0
lxml=6.1.3
```

Python worker compilation inside the container passed.

## Docker frozen-baseline gate

The Go baseline verifier used a repository-external launcher that executes every Python worker invocation inside the `parser-gate` container. Source assets and parser temporary inputs were mounted read-only. Normalization, chunking, manifest validation, and QA validation used the committed Go implementation.

```text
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

The content-hash pass includes the previously failing typhoon PDF and confirms that `涉水拍照` remains complete.

## Safety

- Frozen manifest modified: no.
- Frozen QA modified: no.
- Source documents modified: no.
- Parser or chunker business semantics modified: no.
- Production data accessed: no.
- Existing Docker volumes or user containers modified: no.
