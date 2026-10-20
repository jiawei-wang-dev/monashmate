# Campus parser worker

This isolated worker parses PDF and DOCX files into the neutral
`ParsedDocument` JSON contract. It does not access MySQL, Redis,
Elasticsearch, version state, retrieval, or agent code.

Install only its parser dependencies in an isolated environment:

```sh
python3 -m venv .venv
.venv/bin/pip install -r workers/parser-python/requirements.txt
```

The Go ingestion service invokes the worker with an explicit temporary input
file, a context deadline, bounded stdout/stderr, and argument-array execution
(never shell string concatenation).

PDF support is text extraction only. OCR and scanned PDFs are intentionally
unsupported in Phase 4.
