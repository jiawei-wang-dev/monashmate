# Campus deployment units

The production shape has four separate responsibilities:

1. **API server** runs Gin, Campus application services, the Graph target, and
   shared MySQL/Redis/Elasticsearch clients. It does not consume the index
   stream in the HTTP process.
2. **Index worker** runs the transactional-outbox relay and Redis Stream
   consumer, calls the configured embedding provider, and publishes to the
   Campus Elasticsearch index.
3. **Parser runtime** is Python 3.12 inside the API image. The ingestion service
   uses the existing bounded `exec.CommandContext` worker; no RPC system is
   added. Only `pypdf`, `python-docx`, and `lxml` are pinned.
4. **Retention job** is the `campus-retention` command, scheduled externally.
   It deletes at most one configured batch and defaults to dry-run.

The multi-stage `Dockerfile` leaves the Go toolchain, sources, tests, and test
fixtures out of the runtime image and runs as a non-root user. Compose profiles
`campus`, `campus-worker`, and `campus-jobs` expose the three Go units while
reusing MySQL, Redis, and Elasticsearch. Provider secrets are environment-only;
the example file contains no credential values.

Kubernetes is not part of the repository. A future deployment should use
`/healthz` for liveness and `/readyz` for Campus readiness, set termination
grace above the configured shutdown timeout, and set CPU/memory requests and
limits. API scaling can use CPU/request rate; worker scaling can use stream
backlog and CPU. This is a design recommendation, not a supplied HPA.

Do not enable gray/campus mode merely because containers start. Campus
readiness and all real-provider gates must pass first.

## Production boundary checklist

- Terminate TLS at the trusted ingress or reverse proxy and forward only from
  that trusted network boundary. The Go HTTP server does not provision public
  certificates or add a permissive CORS policy.
- Keep `WATCHOPS_AUTH_HMAC_SECRET` and `SILICONFLOW_API_KEY` in the deployment
  secret store. Configuration files contain only empty values or environment
  variable names; never bake credentials into an image.
- Set the MySQL DSN, Redis address, Elasticsearch addresses and Campus index to
  environment-specific resources. Production names must never be reused by
  integration tests.
- Keep the external reranker disabled until a separate production-enablement
  approval. Embedding and LLM readiness must fail closed when their configured
  credential is unavailable.
- Restrict ingress request size, header size and timeouts using the existing
  server configuration, and set the platform termination grace period above
  `server.shutdown_timeout`.

Before deployment, render the effective non-secret configuration and verify
`/readyz`; do not print secret values while performing this check.
