"""Measure real Campus chat via the local preview HTTP API."""

import json
import math
import os
import statistics
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path


def run(base, token, dataset):
    cases = json.loads(dataset.read_text(encoding="utf-8"))
    results = []
    for case in cases:
        request = urllib.request.Request(
            base + "/api/v1/chat",
            data=json.dumps({"query": case["query"]}).encode(),
            headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"},
        )
        started = time.monotonic()
        citations, departments, status = [], [], 0
        try:
            with urllib.request.urlopen(request, timeout=32) as response:
                status = response.status
                payload = json.load(response).get("data") or {}
                departments = payload.get("dept_ids") or []
                citations = payload.get("citations") or []
        except urllib.error.HTTPError as error:
            status = error.code
        except (OSError, ValueError):
            pass
        expected = case["dept_id"]
        titles = {Path(name).stem.casefold() for name in case["relevant_files"]}
        row = {
            "case": case["id"],
            "status": status,
            "seconds": round(time.monotonic() - started, 3),
            "departments": departments,
            "citation_titles": [citation.get("doc_title", "") for citation in citations],
            "route_match": departments == [expected],
            "citation_match": any(
                citation.get("dept_id") == expected
                and citation.get("doc_title", "").casefold() in titles
                for citation in citations
            ),
            "unexpected_citation_department": any(
                citation.get("dept_id") != expected for citation in citations
            ),
        }
        results.append(row)
        print(json.dumps(row), flush=True)
    latencies = sorted(row["seconds"] for row in results)
    print(json.dumps({
        "cases": len(results),
        "route_matches": sum(row["route_match"] for row in results),
        "citation_matches": sum(row["citation_match"] for row in results),
        "unexpected_citation_department_cases": sum(
            row["unexpected_citation_department"] for row in results
        ),
        "http_failures": sum(row["status"] != 200 for row in results),
        "mean_seconds": round(statistics.mean(latencies), 3),
        "p95_seconds": latencies[math.ceil(len(latencies) * 0.95) - 1],
    }), flush=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or sys.argv[1] not in ("8083", "8085"):
        raise SystemExit("Usage: campus-preview-qa.py 8083|8085")
    dataset = Path(__file__).resolve().parents[1] / "testdata/eval/monash_english_preview_qa.json"
    run("http://127.0.0.1:" + sys.argv[1], os.environ["MONASHMATE_PREVIEW_TOKEN"], dataset)
