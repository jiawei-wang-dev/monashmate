# Phase 14 Secret Management Review

## Current loading boundary

Configuration is loaded from the checked-in non-secret JSON defaults and then
overridden by environment variables. `.env` is ignored by Git and is not
loaded automatically. `.env.example` contains names and empty placeholders
only.

The application now supports orchestrator-mounted files for secrets that are
owned directly by the Go configuration:

| Value | Environment variable | Mounted-file alternative |
|---|---|---|
| Redis password | `WATCHOPS_REDIS_PASSWORD` | `WATCHOPS_REDIS_PASSWORD_FILE` |
| Elasticsearch password | `WATCHOPS_ELASTICSEARCH_PASSWORD` | `WATCHOPS_ELASTICSEARCH_PASSWORD_FILE` |
| MySQL DSN | `WATCHOPS_MYSQL_DSN` | `WATCHOPS_MYSQL_DSN_FILE` |
| JWT HMAC secret | `WATCHOPS_AUTH_HMAC_SECRET` | `WATCHOPS_AUTH_HMAC_SECRET_FILE` |

Inline and file sources are mutually exclusive. Missing, unreadable, empty, or
larger-than-64-KiB mounted secrets fail startup with a diagnostic that does not
include the secret value.

SiliconFlow credentials remain referenced indirectly by the configured
environment-variable name (`SILICONFLOW_API_KEY`). This supports injection by
Kubernetes, ECS, Nomad, or another platform without placing the value in the
image or JSON configuration. Provider errors redact the configured credential
and bound diagnostic size.

## Inventory and controls

- SiliconFlow API key: injected at runtime; never baked into the image.
- JWT HMAC secret: required when Campus auth is enabled; minimum length is
  enforced by existing configuration validation.
- MySQL, Redis, and Elasticsearch credentials: runtime-only inputs.
- Grafana administrator password: required by Compose; anonymous access is off.
- TLS private keys: ingress-owned and must never be mounted into the
  application container unless a later platform design explicitly moves TLS
  termination into the service.
- Internal service credentials: none are currently defined beyond the listed
  datastore credentials.

The repository scan used tracked files and the staged/unstaged diff only; it
did not inspect protected untracked files. No API key, bearer token, private
key, or production password was found.

## Production action required

No cloud platform or Secret Manager has been selected. Therefore creation,
rotation, audit policy, workload identity, break-glass access, and revocation
remain **PENDING MANUAL ACTION**. Before cutover, the operator must:

1. select the platform-owned secret service;
2. grant least-privilege workload identity access;
3. mount or inject each secret without command-line echoing;
4. demonstrate rotation of the JWT key and each datastore credential;
5. configure audit-log retention and alerts for secret access;
6. verify that crash logs, traces, support bundles, and deployment manifests do
   not contain secret values.

Production deployment must fail closed when required secret references cannot
be resolved. Placeholder values used in isolated tests are not deployment
credentials.
