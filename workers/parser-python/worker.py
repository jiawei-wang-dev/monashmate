#!/usr/bin/env python3
"""Isolated PDF/DOCX parser for MonashMate.

The worker accepts one explicitly named local file and emits only the neutral
ParsedDocument JSON contract. It has no database, Redis, Elasticsearch, RAG,
or version-state responsibilities.
"""

from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path
from typing import Any, Iterable


HEADING_RE = re.compile(
    r"^(?:第[一-龥\d]+张[章节部分篇编]|[一二三四五六七八九十百]+、|\d+[.、．]\s*\D)"
)
LIST_RE = re.compile(r"^\s*(?:[-*+•·]|\d+[.、．]|[（(][一-龥\d]+[)）])")


def block(
    kind: str,
    content: str,
    *,
    heading_level: int = 0,
    page: int | None = None,
    metadata: dict[str, Any] | None = None,
) -> dict[str, Any]:
    value: dict[str, Any] = {
        "type": kind,
        "content": content,
        "order": 0,
    }
    if heading_level:
        value["heading_level"] = heading_level
    if page is not None:
        value["page"] = page
    if metadata:
        value["metadata"] = metadata
    return value


def parse_pdf(path: Path, logical_name: str) -> dict[str, Any]:
    try:
        from pypdf import PdfReader

        reader = PdfReader(str(path))
        if reader.is_encrypted:
            try:
                reader.decrypt("")
            except Exception as exc:  # noqa: BLE001
                raise ValueError("encrypted PDF is not supported") from exc
        blocks: list[dict[str, Any]] = []
        extracted_pages = 0
        for page_number, page in enumerate(reader.pages, start=1):
            text = page.extract_text() or ""
            if text.strip():
                extracted_pages += 1
            for raw_line in text.splitlines():
                line = raw_line.strip()
                if not line:
                    continue
                if HEADING_RE.match(line) and len(line) <= 80:
                    level = 1 if any(marker in line for marker in ("章", "篇", "编")) else 2
                    blocks.append(block("heading", line, heading_level=level, page=page_number))
                elif LIST_RE.match(line):
                    blocks.append(block("list", line, page=page_number))
                else:
                    blocks.append(block("paragraph", line, page=page_number))
        if not blocks:
            fail("EMPTY_DOCUMENT", "PDF has no extractable text; OCR is not enabled")
        return {
            "title": Path(logical_name).stem,
            "blocks": blocks,
            "metadata": {
                "format": "pdf",
                "page_count": len(reader.pages),
                "text_pages": extracted_pages,
                "ocr": False,
            },
        }
    except SystemExit:
        raise
    except (ValueError, OSError) as exc:
        fail("CORRUPTED_DOCUMENT", str(exc))
    except Exception as exc:  # noqa: BLE001
        name = type(exc).__name__
        if name in {"PdfReadError", "FileNotDecryptedError"}:
            fail("CORRUPTED_DOCUMENT", str(exc))
        fail("PARSE_FAILED", f"PDF parser failed: {exc}")


def iter_docx_blocks(document: Any) -> Iterable[tuple[str, Any]]:
    from docx.table import Table
    from docx.text.paragraph import Paragraph

    for child in document.element.body.iterchildren():
        if child.tag.endswith("}p"):
            yield "paragraph", Paragraph(child, document)
        elif child.tag.endswith("}tbl"):
            yield "table", Table(child, document)


def parse_docx(path: Path, logical_name: str) -> dict[str, Any]:
    try:
        import docx
        from docx.opc.exceptions import PackageNotFoundError
    except ImportError as exc:
        fail("PARSE_FAILED", f"DOCX parser dependency missing: {exc}")
    try:
        document = docx.Document(str(path))
        blocks: list[dict[str, Any]] = []
        title = Path(logical_name).stem
        for kind, item in iter_docx_blocks(document):
            if kind == "table":
                rows: list[str] = []
                for row in item.rows:
                    cells = [cell.text.strip().replace("\n", " ") for cell in row.cells]
                    rows.append(" | ".join(cells))
                content = "\n".join(row for row in rows if row.strip(" |"))
                if content:
                    blocks.append(block("table", content, metadata={"rows": len(rows)}))
                continue

            text = item.text.strip()
            if not text:
                continue
            style = item.style.name if item.style is not None else ""
            heading_match = re.search(r"(?:Heading|标题)\s*(\d+)?", style, re.IGNORECASE)
            if heading_match:
                level = int(heading_match.group(1) or "1")
                blocks.append(block("heading", text, heading_level=max(1, min(6, level))))
                if level == 1 and title == Path(logical_name).stem:
                    title = text
            elif LIST_RE.match(text) or "List" in style or "列表" in style:
                blocks.append(block("list", text))
            elif HEADING_RE.match(text) and len(text) <= 80:
                level = 1 if any(marker in text for marker in ("章", "篇", "编")) else 2
                blocks.append(block("heading", text, heading_level=level))
            else:
                blocks.append(block("paragraph", text))
        if not blocks:
            fail("EMPTY_DOCUMENT", "DOCX has no paragraphs or tables")
        return {
            "title": title,
            "blocks": blocks,
            "metadata": {"format": "docx"},
        }
    except SystemExit:
        raise
    except (PackageNotFoundError, ValueError, OSError, KeyError) as exc:
        fail("CORRUPTED_DOCUMENT", str(exc))
    except Exception as exc:  # noqa: BLE001
        fail("PARSE_FAILED", f"DOCX parser failed: {exc}")


def fail(code: str, message: str) -> None:
    print(f"{code}: {message}", file=sys.stderr)
    raise SystemExit(2)


def main() -> int:
    arguments = argparse.ArgumentParser()
    arguments.add_argument("--input", required=True)
    arguments.add_argument("--format", required=True, choices=("pdf", "docx"))
    arguments.add_argument("--filename", required=True)
    args = arguments.parse_args()
    path = Path(args.input)
    if not path.is_file():
        fail("CORRUPTED_DOCUMENT", "input file does not exist")
    if args.format == "pdf":
        result = parse_pdf(path, args.filename)
    elif args.format == "docx":
        result = parse_docx(path, args.filename)
    else:
        fail("UNSUPPORTED_FORMAT", args.format)
    for index, value in enumerate(result["blocks"]):
        value["order"] = index
    json.dump(result, sys.stdout, ensure_ascii=False, separators=(",", ":"))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
