# Local real-provider preview verification

The preview at http://127.0.0.1:3005 uses the current Campus runtime on API port 8085, with BGE-M3 embedding, external BGE reranking and Qwen/Qwen3-30B-A3B-Instruct-2507 through the controlled loopback proxy. Labelled AUD refund fixtures remain enabled.

The original temporary budget ledger was lost during an environment reset. Cumulative counters were recovered from the last settled repository report, at CNY 0.343191, 230 LLM calls and 186 embedding/reranker calls. Historical per-request events are unavailable. The recovery provenance is retained in the new ledger at ~/.local/state/monashmate/preview-budget.json. Caps remain CNY 5, 300 LLM calls and 200 embedding/reranker calls. No keys are stored in the ledger or this report.

Real preview results:
- Academic transcript policy query returned verified source and HTTP 200 in 12380 ms.
- A compound transcript/refund policy query without requested departments reached the application's 25-second deadline and returned HTTP 504.
- The same policy question with explicit Academic Affairs and Student Finance scope returned both official citations and verification PASS in 14214 ms. This response used policy-excerpt fallback and does not qualify as a complete model Quality Gate PASS.
- A compound transcript policy and personal refund-status question returned verification PASS in 9260 ms, with the official policy citation and a clearly labelled AUD 1250.00 processing demo.
- All three demo accounts returned verified labelled refund answers.
- Frontend returned HTTP 200.

Provider requests during verification returned HTTP 200, with no automatic upstream retry. Local graph timeout remains a recorded failure. The original controlled full model Gate remains pending. The recovered counters are documented as recovery from the latest available settled report, rather than a complete historical billing ledger.

The real Provider preview remains running with process IDs recorded outside Git in ~/.local/state/monashmate/processes.json. New model requests continue consuming the same cumulative budget. The free-provider ceiling is close to exhaustion and will block further retrieval requests when reached. Fixed refund demo queries consume no model requests.

Final settled counters after verification are CNY 0.361679, LLM 250/300 and embedding/reranker 198/200, with zero pending reservation and halted=false. Increasing the free-provider request ceiling to 240 has been requested for continued manual preview and awaits approval.
