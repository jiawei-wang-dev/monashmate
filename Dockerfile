FROM python:3.13.5-slim-bookworm AS parser-runtime
ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    WATCHOPS_CONFIG_FILE=/app/configs/config.json
RUN groupadd --system watchops && useradd --system --gid watchops --home-dir /app watchops
WORKDIR /app
COPY workers/parser-python/requirements.txt /tmp/parser-requirements.txt
RUN pip install --no-cache-dir --requirement /tmp/parser-requirements.txt && rm /tmp/parser-requirements.txt
COPY --chown=watchops:watchops configs/config.json /app/configs/config.json
COPY --chown=watchops:watchops workers/parser-python/worker.py /app/workers/parser-python/worker.py
USER watchops
EXPOSE 8080

FROM parser-runtime AS parser-gate
ENTRYPOINT ["python3", "/app/workers/parser-python/worker.py"]

FROM golang:1.23-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV GOMAXPROCS=2
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/index-worker ./cmd/index-worker && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/campus-retention ./cmd/campus-retention && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/campus-storage-release ./cmd/campus-storage-release && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/campus-release-suite ./cmd/campus-release-suite

FROM parser-runtime AS runtime
COPY --from=builder /out/server /usr/local/bin/server
COPY --from=builder /out/index-worker /usr/local/bin/index-worker
COPY --from=builder /out/campus-retention /usr/local/bin/campus-retention
COPY --from=builder /out/campus-storage-release /usr/local/bin/campus-storage-release
COPY --from=builder /out/campus-release-suite /usr/local/bin/campus-release-suite
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD ["python3", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/healthz', timeout=2)"]
ENTRYPOINT ["/usr/local/bin/server"]
