# Phase 14 Observability and Alerting

## Runtime signals

The existing Prometheus collector remains the single instrumentation boundary.
Phase 14 added:

- concurrent HTTP requests;
- LLM request count, bounded outcome, latency, prompt tokens, and completion
  tokens;
- dependency readiness by bounded check name;
- empty/non-empty Campus retrieval outcomes.

Existing metrics already cover HTTP counts/latency/status, chat outcomes, tool
calls/errors/latency, retrieval stage latency and candidate counts, indexing
queue backlog, bulk indexing, Agent steps/stops/fan-out, graph-node latency,
Evidence coverage, feedback, regression, and retention.

Labels never contain user prompts, chat content, JWTs, Evidence content, API
keys, arbitrary error messages, or unbounded IDs. Estimated cost is not emitted
because no approved provider price catalog exists; operators can derive cost
from token counters only after approving a versioned price catalog.

## Health model

- `/healthz` is a liveness probe and does not contact dependencies.
- `/readyz` checks static production configuration plus live MySQL, Redis,
  Campus index, and Redis stream-group availability.
- `/metrics` is conditional on runtime metrics being enabled and must remain
  operations-network-only in production.

An isolated runtime smoke test returned HTTP 200 from all three endpoints.

## Alerts and dashboard

`configs/prometheus/alert_rules.yml` contains 13 validated rules covering API
availability/error rate/latency, MySQL, Redis, Elasticsearch, Parser,
index-queue backlog, LLM failures/timeouts/token anomaly, Agent timeouts, and
Evidence degradation. `promtool` successfully validated the Prometheus config
and all rules.

`configs/grafana/dashboards/monashmate-operations.json` adds an operations
dashboard for concurrency, dependency readiness, LLM latency/tokens,
retrieval outcomes/latency, queue backlog, and Agent stop reasons. The existing
runtime dashboard remains available.

Alert thresholds are initial operational defaults, not approved production
SLOs. The hourly 100,000-token alert is explicitly provisional and must be
replaced after finance approves a budget and model-price catalog.

## Logging and gaps

Structured request logs contain request ID, route, status, byte count, and
duration but not request bodies or authorization headers. Provider error
handling redacts the configured credential. Production log access, retention,
regional storage, and PII policy require platform approval.

Connection-pool saturation, Redis command latency, Elasticsearch cluster
capacity, host/container resource metrics, certificate expiry, and parser
process-level metrics must come from platform exporters. Their deployment is
**PENDING** until the production platform is selected.
