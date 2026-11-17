#!/usr/bin/env python3
"""Loopback-only, persistent budget admission for controlled SiliconFlow runs."""
import argparse
import fcntl
import json
import math
from fractions import Fraction
import os
import tempfile
import threading
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

MODEL_PATHS = {"Qwen/Qwen3.8-27B": "/v1/chat/completions", "BAAI/bge-m3": "/v1/embeddings", "BAAI/bge-reranker-v2-m3": "/v1/rerank"}
# Prices in CNY per million tokens, verified at siliconflow.cn/pricing on
# 2026-11-17. Free chat models still consume the same approved LLM request ceiling.
LLM_PRICES = {
    "Qwen/Qwen3.8-27B": (3, 12),
    "Qwen/Qwen3-8B": (0, 0),
    "Qwen/Qwen3.5-4B": (0, 0),
    "Pro/Qwen/Qwen2.5-7B-Instruct": (Fraction(35, 100), Fraction(35, 100)),
    "Qwen/Qwen3-30B-A3B-Instruct-2507": (Fraction(7, 10), Fraction(28, 10)),
}
MODEL_PATHS.update({model: "/v1/chat/completions" for model in LLM_PRICES})
MAX_BODY = 512 * 1024


class BudgetError(Exception):
    pass


class Ledger:
    def __init__(self, path, budget_micro=5_000_000, max_llm=200, approve_limit_increase=False):
        self.path = Path(path)
        self.mu = threading.Lock()
        self.lease = open(str(self.path) + ".lock", "a")
        os.chmod(str(self.path) + ".lock", 0o600)
        try:
            fcntl.flock(self.lease, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError as error:
            self.lease.close()
            raise BudgetError("budget already in use") from error
        self.data = json.loads(self.path.read_text()) if self.path.exists() else {
            "budget_micro_cny": budget_micro, "max_llm_requests": max_llm,
            "spent_micro_cny": 0, "reserved_micro_cny": 0,
            "llm_requests": 0, "free_requests": 0, "halted": False, "events": []}
        if (self.data["budget_micro_cny"], self.data["max_llm_requests"]) != (budget_micro, max_llm):
            if (approve_limit_increase and self.data["budget_micro_cny"] == budget_micro == 5_000_000
                    and self.data["max_llm_requests"] == 200 and max_llm == 300
                    and not self.data["reserved_micro_cny"] and not self.data["halted"]):
                self.data.setdefault("request_limit_approvals", []).append({
                    "from": 200, "to": 300, "llm_requests": self.data["llm_requests"],
                    "spent_micro_cny": self.data["spent_micro_cny"], "approved_at": int(time.time())})
                self.data["max_llm_requests"] = 300
            else:
                self.lease.close()
                raise BudgetError("existing budget cannot be reset or expanded without explicit approval")
        # A crash must not release an unknown upstream charge.
        self.data["spent_micro_cny"] += self.data["reserved_micro_cny"]
        self.data["reserved_micro_cny"] = 0
        self.save()

    def save(self):
        fd, name = tempfile.mkstemp(prefix=".budget-", dir=self.path.parent)
        try:
            with os.fdopen(fd, "w") as out:
                json.dump(self.data, out, indent=2)
                out.flush()
                os.fsync(out.fileno())
            os.replace(name, self.path)
        finally:
            if os.path.exists(name):
                os.unlink(name)

    def reserve(self, model, body):
        if model not in MODEL_PATHS or body.get("stream"):
            raise BudgetError("model or streaming is not allowed")
        llm = model in LLM_PRICES
        output = body.get("max_tokens", 0) if llm else 0
        if llm and (type(output) is not int or not 1 <= output <= 1024):
            raise BudgetError("bounded max_tokens is required")
        input_bound = len(json.dumps(body, ensure_ascii=False).encode()) + 1024
        input_price, output_price = LLM_PRICES.get(model, (0, 0))
        reserve = math.ceil(input_bound * input_price + output * output_price)
        with self.mu:
            d = self.data
            if d["halted"]:
                raise BudgetError("real-provider calls halted after an error")
            if llm and d["llm_requests"] >= d["max_llm_requests"]:
                raise BudgetError("LLM request budget exhausted")
            if not llm and d["free_requests"] >= 200:
                raise BudgetError("free-provider request limit exhausted")
            if d["spent_micro_cny"] + d["reserved_micro_cny"] + reserve > d["budget_micro_cny"]:
                raise BudgetError("cost budget exhausted")
            d["reserved_micro_cny"] += reserve
            d["llm_requests" if llm else "free_requests"] += 1
            self.save()
        return reserve, input_bound, output

    def complete(self, model, reservation, status, payload, latency_ms, diagnostic=None):
        reserve, input_bound, output_bound = reservation
        usage = payload.get("usage", {}) if isinstance(payload, dict) else {}
        if model not in LLM_PRICES:
            usage = payload.get("meta", {}).get("tokens", usage)
        prompt = usage.get("prompt_tokens", usage.get("input_tokens"))
        output = usage.get("completion_tokens", usage.get("output_tokens", 0) if model not in LLM_PRICES else None)
        valid_usage = type(prompt) is int and type(output) is int and prompt >= 0 and output >= 0
        input_price, output_price = LLM_PRICES.get(model, (0, 0))
        charged = math.ceil(prompt * input_price + output * output_price) if valid_usage else reserve
        with self.mu:
            d = self.data
            d["reserved_micro_cny"] -= reserve
            d["spent_micro_cny"] += charged
            if status != 200 or charged > reserve:
                d["halted"] = True
            d["events"].append({"model": model, "status": status, "latency_ms": latency_ms,
                                "prompt_tokens": prompt if valid_usage else None,
                                "completion_tokens": output if valid_usage else None,
                                "charged_micro_cny": charged, "conservative_charge": not valid_usage,
                                "diagnostic": diagnostic or {}})
            self.save()

    def resume_rate_limit(self):
        """Explicit operator authorization only; no reset or automatic retry."""
        with self.mu:
            failures = [event["status"] for event in self.data["events"] if event["status"] != 200]
            if (not self.data["halted"] or self.data["reserved_micro_cny"] or not failures or failures[-1] != 429
                    or any(code not in (400, 429) for code in failures)):
                raise BudgetError("only a settled rate-limit halt can be explicitly resumed")
            self.data["halted"] = False
            self.data["rate_limit_resumptions"] = self.data.get("rate_limit_resumptions", 0) + 1
            self.save()

    def resume_provider_error(self):
        """Only explicit operator approval may resume a settled gateway failure."""
        with self.mu:
            errors = [e for e in self.data["events"] if e["status"] != 200]
            if (not self.data["halted"] or self.data["reserved_micro_cny"] or not errors
                    or errors[-1]["status"] not in (502, 503, 504)):
                raise BudgetError("only a settled gateway failure can be explicitly resumed")
            self.data["halted"] = False
            self.data["provider_error_resumptions"] = self.data.get("provider_error_resumptions", 0) + 1
            self.save()

    def resume_configuration_error(self):
        with self.mu:
            errors = [e for e in self.data["events"] if e["status"] != 200]
            if not self.data["halted"] or self.data["reserved_micro_cny"] != 0 or not errors or any(e["status"] != 400 for e in errors):
                raise BudgetError("only a settled HTTP 400 configuration error can be resumed")
            self.data["halted"] = False
            self.data["configuration_resumptions"] = self.data.get("configuration_resumptions", 0) + 1
            self.save()

    def snapshot(self):
        with self.mu:
            return json.loads(json.dumps(self.data))


class BudgetServer(ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self, address, ledger, upstream="https://api.siliconflow.cn"):
        self.ledger, self.upstream = ledger, upstream
        super().__init__(address, Handler)


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass  # Never log request bodies or authorization headers.

    def respond(self, status, payload):
        data = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path != "/budget":
            return self.respond(404, {"error": "unknown endpoint"})
        self.respond(200, self.server.ledger.snapshot())

    def do_POST(self):
        try:
            size = int(self.headers.get("Content-Length", "0"))
            if not 0 < size <= MAX_BODY:
                raise BudgetError("request body outside budget bounds")
            data = self.rfile.read(size)
            body = json.loads(data)
            model = body.get("model", "")
            if MODEL_PATHS.get(model) != self.path:
                raise BudgetError("model and endpoint do not match")
            authorization = self.headers.get("Authorization", "")
            if not authorization.startswith("Bearer ") or len(authorization) < 14:
                raise BudgetError("provider authorization is missing")
            # A loopback proxy changes SDK host-based capability detection.
            # SiliconFlow BGE-M3 must never receive the Qwen-only dimensions parameter.
            if model == "BAAI/bge-m3":
                body.pop("dimensions", None)
                data = json.dumps(body, ensure_ascii=False).encode()
            reservation = self.server.ledger.reserve(model, body)
        except (BudgetError, ValueError, AttributeError):
            return self.respond(402, {"error": {"code": "controlled_budget_blocked", "message": "Request not admitted by the controlled budget"}})
        started = time.monotonic()
        status, response, payload = 502, b"", {}
        diagnostic = {"phase": "connect"}
        try:
            request = urllib.request.Request(self.server.upstream + self.path, data=data,
                headers={"Content-Type": "application/json", "Authorization": authorization})
            try:
                upstream = urllib.request.urlopen(request, timeout=90)
            except urllib.error.HTTPError as error:
                upstream = error
            with upstream:
                status = upstream.code
                diagnostic = {"phase": "read", "upstream_status": status}
                response = upstream.read(2 * 1024 * 1024 + 1)
                if len(response) > 2 * 1024 * 1024:
                    raise BudgetError("provider response too large")
                diagnostic["phase"] = "decode"
                payload = json.loads(response)
                diagnostic = {} if status == 200 else {"phase": "upstream_http", "upstream_status": status}
        except Exception as error:
            diagnostic["error_type"] = type(error).__name__
            status = diagnostic.get("upstream_status", 502)
            if status == 200:
                status = 502
            payload = {"error": {"code": "controlled_provider_failed", "message": "Provider request failed; further calls halted"}}
            response = json.dumps(payload).encode()
        self.server.ledger.complete(model, reservation, status, payload, round((time.monotonic() - started) * 1000), diagnostic)
        key = authorization.removeprefix("Bearer ").encode()
        response = response.replace(key, b"[REDACTED]")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(response)))
        self.end_headers()
        try:
            self.wfile.write(response)
        except OSError:
            pass  # The reservation has already been accounted for.


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state", required=True)
    parser.add_argument("--port", type=int, default=19110)
    parser.add_argument("--resume-configuration-error", action="store_true", help="resume a fixed HTTP 400 without resetting any usage")
    parser.add_argument("--resume-rate-limit", action="store_true", help="explicit operator authorization after a settled 429; preserve all usage")
    parser.add_argument("--resume-provider-error", action="store_true", help="explicit operator authorization after a settled HTTP 502/503/504; no retry or usage reset")
    parser.add_argument("--max-llm-requests", type=int, choices=[200, 300], default=200)
    parser.add_argument("--approve-limit-increase", action="store_true", help="explicit approval for settled 200 to 300 request increase; cost and usage preserved")
    args = parser.parse_args()
    ledger = Ledger(args.state, max_llm=args.max_llm_requests, approve_limit_increase=args.approve_limit_increase)
    if args.resume_configuration_error:
        ledger.resume_configuration_error()
    if args.resume_rate_limit:
        ledger.resume_rate_limit()
    if args.resume_provider_error:
        ledger.resume_provider_error()
    server = BudgetServer(("127.0.0.1", args.port), ledger)
    print(f"Controlled provider proxy ready on loopback; CNY 5 / {args.max_llm_requests} LLM calls maximum", flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
