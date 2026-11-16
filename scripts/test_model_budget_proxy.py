import importlib.util
import tempfile
import threading
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location("budget", Path(__file__).with_name("model-budget-proxy.py"))
budget = importlib.util.module_from_spec(spec)
spec.loader.exec_module(budget)


class BudgetTests(unittest.TestCase):
    def ledger(self, **kwargs):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        ledger = budget.Ledger(Path(directory.name) / "ledger.json", **kwargs)
        self.addCleanup(ledger.lease.close)
        return ledger

    def test_usage_and_failure_stop(self):
        ledger = self.ledger()
        r = ledger.reserve("Qwen/Qwen3.8-27B", {"max_tokens": 100})
        ledger.complete("Qwen/Qwen3.8-27B", r, 200, {"usage": {"prompt_tokens": 20, "completion_tokens": 10}}, 10)
        self.assertEqual(ledger.snapshot()["spent_micro_cny"], 180)
        r = ledger.reserve("BAAI/bge-m3", {})
        ledger.complete("BAAI/bge-m3", r, 429, {}, 5)
        with self.assertRaises(budget.BudgetError):
            ledger.reserve("Qwen/Qwen3.8-27B", {"max_tokens": 100})

    def test_concurrent_admission_cannot_overbook(self):
        ledger = self.ledger(budget_micro=7000)
        admitted = []
        def enter():
            try:
                admitted.append(ledger.reserve("Qwen/Qwen3.8-27B", {"max_tokens": 100, "input": "x" * 500}))
            except budget.BudgetError:
                pass
        workers = [threading.Thread(target=enter) for _ in range(12)]
        for worker in workers: worker.start()
        for worker in workers: worker.join()
        self.assertEqual(len(admitted), 1)
        self.assertLessEqual(ledger.snapshot()["reserved_micro_cny"], 7000)

    def test_request_limit_and_no_secret_in_ledger(self):
        ledger = self.ledger(max_llm=1)
        r = ledger.reserve("Qwen/Qwen3.8-27B", {"max_tokens": 100})
        ledger.complete("Qwen/Qwen3.8-27B", r, 200, {}, 1)
        with self.assertRaises(budget.BudgetError): ledger.reserve("Qwen/Qwen3.8-27B", {"max_tokens": 100})
        self.assertNotIn("Authorization", ledger.path.read_text())
        with self.assertRaises(budget.BudgetError): ledger.reserve("unknown-model", {})

    def test_restart_preserves_reservations(self):
        ledger = self.ledger()
        ledger.reserve("Qwen/Qwen3.8-27B", {"max_tokens": 100})
        reserved = ledger.snapshot()["reserved_micro_cny"]
        ledger.lease.close()
        restored = budget.Ledger(ledger.path)
        self.addCleanup(restored.lease.close)
        self.assertEqual(restored.snapshot()["spent_micro_cny"], reserved)
        self.assertEqual(restored.snapshot()["llm_requests"], 1)
        restored.lease.close()
        with self.assertRaises(budget.BudgetError): budget.Ledger(ledger.path, budget_micro=6_000_000)

    def test_http_error_redacts_key_and_prevents_further_upstream_calls(self):
        import json
        import urllib.request
        import urllib.error
        from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
        calls = []
        key = "local-fixture-private-key"
        class Upstream(BaseHTTPRequestHandler):
            def log_message(self, *_): pass
            def do_POST(self):
                calls.append(1)
                self.send_response(401)
                self.end_headers()
                self.wfile.write(json.dumps({"error": {"message": key}}).encode())
        upstream = ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
        ledger = self.ledger()
        proxy = budget.BudgetServer(("127.0.0.1", 0), ledger, "http://127.0.0.1:" + str(upstream.server_port))
        for server in [upstream, proxy]:
            threading.Thread(target=server.serve_forever, daemon=True).start()
            self.addCleanup(server.server_close)
            self.addCleanup(server.shutdown)
        body = json.dumps({"model": "Qwen/Qwen3.8-27B", "max_tokens": 100}).encode()
        for expected in [401, 402]:
            request = urllib.request.Request("http://127.0.0.1:" + str(proxy.server_port) + "/v1/chat/completions", data=body, headers={"Authorization": "Bearer " + key})
            with self.assertRaises(urllib.error.HTTPError) as error:
                urllib.request.urlopen(request)
            self.assertEqual(error.exception.code, expected)
            self.assertNotIn(key, error.exception.read().decode())
        self.assertEqual(len(calls), 1)
        self.assertNotIn(key, ledger.path.read_text())
