# Phase 14 Docker Release Evidence

Date: 2026-11-08 (Australia/Melbourne)  
Baseline Git revision: `222e88a619a5dd2a646a7ed08717627129453199`

## Build result

The complete `runtime` target was built successfully as
`watchops-lite:phase14-222e88a` after the first Docker Hub metadata request
stalled. No substitute distribution was used. The exact Docker Official Image
tags were fetched through the public ECR Docker Official Images mirror and
tagged locally before an offline build:

| Stage | Tag | Verified digest |
|---|---|---|
| parser/runtime | `python:3.13.5-slim-bookworm` | `sha256:4c2cf9917bd1cbacc5e9b07320025bdb7cdf2df7b0ceaccb55e9dd7e30987419` |
| builder | `golang:1.23-bookworm` | `sha256:167053a2bb901972bf2c1611f8f52c44d5fe7e762e5cab213708d82c421614db` |

Final image manifest: `sha256:cf16b3c3707a266ed98c28aff3d3900bb5f0819ab4bacd5761d21eccce6410e0`.
Docker reported an unpacked image size of 76,314,038 bytes.

## Runtime inspection

- Runtime user: `watchops` (`uid=999`, `gid=999`), not root.
- Entrypoint: `/usr/local/bin/server`.
- Image health check: `GET http://127.0.0.1:8080/healthz`, 30-second interval,
  3-second timeout, 10-second start period, three retries.
- Parser dependencies observed in the final image: pypdf 6.19.0,
  python-docx 1.2.0, lxml 6.1.3.
- `go`, `gcc`, `make`, `git`, `curl`, and `wget` were absent from the final image.
- The Compose application containers use a read-only root filesystem, a
  bounded `/tmp` tmpfs where needed, `no-new-privileges`, and all Linux
  capabilities dropped.

## Runtime smoke test

An isolated network was created with fresh MySQL 8.4.13, Redis 7.4.9, and
Elasticsearch 9.2.6 containers. A synthetic Campus index and Redis consumer
group were created. The production image then returned:

| Probe | Result |
|---|---|
| Docker image health | healthy |
| `/healthz` | HTTP 200 |
| `/readyz` | HTTP 200 |
| `/metrics` | HTTP 200; readiness and in-flight metrics present |

No model request was made. All test containers and the test network were
removed after verification.

## Compose and supply-chain validation

- `docker compose config --quiet`: PASS with placeholder-only test secrets.
- The Compose MySQL tag now matches the validated 8.4.13 release.
- Grafana anonymous access is disabled and an injected admin password is
  required.
- Docker SBOM plugin: PENDING. The installed plugin uses Docker API 1.41 while
  the daemon requires at least 1.44.
- Docker Scout CVE scan: PENDING. The local command did not complete while
  obtaining remote vulnerability data and was stopped; no clean scan is
  claimed.

Release CI must generate and retain an SBOM and complete a vulnerability scan
with an approved, current scanner before registry promotion.
