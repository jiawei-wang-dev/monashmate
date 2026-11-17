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

    def test_configuration_resume_keeps_spending_and_rejects_auth_resume(self):
        ledger = self.ledger()
        r = ledger.reserve("Qwen/Qwen3.8-27B", {"max_tokens": 100})
        ledger.complete("Qwen/Qwen3.8-27B", r, 400, {}, 5)
        spent = ledger.snapshot()["spent_micro_cny"]
        ledger.resume_configuration_error()
        self.assertEqual(ledger.snapshot()["llm_requests"], 1)
        self.assertEqual(ledger.snapshot()["spent_micro_cny"], spent)
        r = ledger.reserve("BAAI/bge-m3", {})
        ledger.complete("BAAI/bge-m3", r, 401, {}, 1)
        with self.assertRaises(budget.BudgetError): ledger.resume_configuration_error()

    def test_embedding_proxy_omits_dimensions_and_records_usage(self):
        import json
        import urllib.request
        from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
        documents = []
        class Upstream(BaseHTTPRequestHandler):
            def log_message(self, *_): pass
            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
                documents.append(body)
                self.send_response(200)
                self.end_headers()
                self.wfile.write(json.dumps({"data": [], "usage": {"prompt_tokens": 17}}).encode())
        upstream = ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
        ledger = self.ledger()
        proxy = budget.BudgetServer(("127.0.0.1", 0), ledger, "http://127.0.0.1:" + str(upstream.server_port))
        for server in [upstream, proxy]:
            threading.Thread(target=server.serve_forever, daemon=True).start()
            self.addCleanup(server.server_close)
            self.addCleanup(server.shutdown)
        body = json.dumps({"model": "BAAI/bge-m3", "input": ["campus policy"], "dimensions": 1024}).encode()
        request = urllib.request.Request("http://127.0.0.1:" + str(proxy.server_port) + "/v1/embeddings", data=body, headers={"Authorization": "Bearer local-fixture-key"})
        with urllib.request.urlopen(request) as response: self.assertEqual(response.status, 200)
        self.assertNotIn("dimensions", documents[0])
        self.assertEqual(documents[0]["input"], ["campus policy"])
        self.assertEqual(ledger.snapshot()["events"][-1]["prompt_tokens"], 17)
        self.assertEqual(ledger.snapshot()["spent_micro_cny"], 0)

    def test_free_llm_uses_the_same_request_ceiling(self):
        ledger = self.ledger(max_llm=1)
        reservation = ledger.reserve("Qwen/Qwen3-8B", {"max_tokens": 100})
        ledger.complete("Qwen/Qwen3-8B", reservation, 200, {"usage": {"prompt_tokens": 200, "completion_tokens": 80}}, 10)
        self.assertEqual(ledger.snapshot()["llm_requests"], 1)
        self.assertEqual(ledger.snapshot()["free_requests"], 0)
        self.assertEqual(ledger.snapshot()["spent_micro_cny"], 0)
        with self.assertRaises(budget.BudgetError):
            ledger.reserve("Qwen/Qwen3.5-4B", {"max_tokens": 100})

    def test_fractional_paid_price_rounds_up_without_resetting_usage(self):
        ledger = self.ledger()
        reservation = ledger.reserve("Pro/Qwen/Qwen2.5-7B-Instruct", {"max_tokens": 100})
        ledger.complete("Pro/Qwen/Qwen2.5-7B-Instruct", reservation, 200, {"usage": {"prompt_tokens": 1, "completion_tokens": 2}}, 10)
        self.assertEqual(ledger.snapshot()["spent_micro_cny"], 2)
        reservation = ledger.reserve("Qwen/Qwen3-8B", {"max_tokens": 100})
        ledger.complete("Qwen/Qwen3-8B", reservation, 429, {}, 10)
        ledger.resume_rate_limit()
        self.assertEqual(ledger.snapshot()["spent_micro_cny"], 2)
        self.assertEqual(ledger.snapshot()["llm_requests"], 2)
        self.assertFalse(ledger.snapshot()["halted"])
        with self.assertRaises(budget.BudgetError):
            ledger.resume_rate_limit()
        reservation = ledger.reserve("Qwen/Qwen3-8B", {"max_tokens": 100})
        ledger.complete("Qwen/Qwen3-8B", reservation, 401, {}, 10)
        with self.assertRaises(budget.BudgetError):
            ledger.resume_rate_limit()


    def test_explicit_request_limit_increase_preserves_every_used_amount(self):
        ledger = self.ledger()
        reservation = ledger.reserve("Pro/Qwen/Qwen2.5-7B-Instruct", {"max_tokens": 100})
        ledger.complete("Pro/Qwen/Qwen2.5-7B-Instruct", reservation, 200, {"usage": {"prompt_tokens": 10, "completion_tokens": 20}}, 10)
        before = ledger.snapshot()
        ledger.lease.close()
        with self.assertRaises(budget.BudgetError): budget.Ledger(ledger.path, max_llm=300)
        with self.assertRaises(budget.BudgetError): budget.Ledger(ledger.path, budget_micro=6_000_000, max_llm=300, approve_limit_increase=True)
        restored = budget.Ledger(ledger.path, max_llm=300, approve_limit_increase=True)
        self.addCleanup(restored.lease.close)
        after = restored.snapshot()
        for key in ["budget_micro_cny", "spent_micro_cny", "llm_requests", "free_requests", "events", "halted"]:
            self.assertEqual(after[key], before[key])
        self.assertEqual(after["max_llm_requests"], 300)
        self.assertEqual(after["request_limit_approvals"][0]["from"], 200)
        restored.lease.close()
        reopened = budget.Ledger(ledger.path, max_llm=300)
        self.addCleanup(reopened.lease.close)
        self.assertEqual(reopened.snapshot(), after)

    def test_limit_increase_rejects_pending_reservations(self):
        ledger = self.ledger()
        ledger.reserve("Pro/Qwen/Qwen2.5-7B-Instruct", {"max_tokens": 100})
        ledger.lease.close()
        with self.assertRaises(budget.BudgetError): budget.Ledger(ledger.path, max_llm=300, approve_limit_increase=True)

    def test_gateway_resume_requires_explicit_call_and_preserves_all_usage(self):
        ledger = self.ledger()
        reservation = ledger.reserve("Pro/Qwen/Qwen2.5-7B-Instruct", {"max_tokens": 100})
        ledger.complete("Pro/Qwen/Qwen2.5-7B-Instruct", reservation, 502, {}, 1, {"phase": "connect", "error_type": "URLError"})
        before = ledger.snapshot()
        with self.assertRaises(budget.BudgetError): ledger.reserve("BAAI/bge-m3", {})
        ledger.resume_provider_error()
        after = ledger.snapshot()
        for key in ["spent_micro_cny", "llm_requests", "free_requests", "events", "budget_micro_cny", "max_llm_requests"]:
            self.assertEqual(before[key], after[key])
        self.assertFalse(after["halted"])
        self.assertEqual(after["provider_error_resumptions"], 1)
        with self.assertRaises(budget.BudgetError): ledger.resume_provider_error()
        reservation = ledger.reserve("Pro/Qwen/Qwen2.5-7B-Instruct", {"max_tokens": 100})
        ledger.complete("Pro/Qwen/Qwen2.5-7B-Instruct", reservation, 401, {}, 1)
        with self.assertRaises(budget.BudgetError): ledger.resume_provider_error()

    def test_non_json_gateway_response_preserves_status_and_stops_requests(self):
        import json
        import urllib.request
        import urllib.error
        from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
        calls = []
        key = "private-local-test-key"
        class Upstream(BaseHTTPRequestHandler):
            def log_message(self, *_): pass
            def do_POST(self):
                calls.append(1)
                self.send_response(503)
                self.end_headers()
                self.wfile.write(("<html>" + key + " unavailable</html>").encode())
        upstream = ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
        ledger = self.ledger()
        proxy = budget.BudgetServer(("127.0.0.1", 0), ledger, "http://127.0.0.1:" + str(upstream.server_port))
        for server in [upstream, proxy]:
            threading.Thread(target=server.serve_forever, daemon=True).start()
            self.addCleanup(server.server_close)
            self.addCleanup(server.shutdown)
        body = json.dumps({"model": "Pro/Qwen/Qwen2.5-7B-Instruct", "max_tokens": 100}).encode()
        for expected in [503, 402]:
            request = urllib.request.Request("http://127.0.0.1:" + str(proxy.server_port) + "/v1/chat/completions", data=body, headers={"Authorization": "Bearer " + key})
            with self.assertRaises(urllib.error.HTTPError) as error: urllib.request.urlopen(request)
            self.assertEqual(error.exception.code, expected)
            self.assertNotIn(key, error.exception.read().decode())
        self.assertEqual(len(calls), 1)
        self.assertEqual(ledger.snapshot()["events"][-1]["status"], 503)
        self.assertEqual(ledger.snapshot()["events"][-1]["diagnostic"], {"phase": "decode", "upstream_status": 503, "error_type": "JSONDecodeError"})
        self.assertNotIn(key, ledger.path.read_text())
