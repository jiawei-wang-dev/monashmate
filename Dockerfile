# syntax=docker/dockerfile:1.7
FROM golang:1.23-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/index-worker ./cmd/index-worker && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/campus-retention ./cmd/campus-retention

FROM python:3.12-slim-bookworm AS runtime
ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    WATCHOPS_CONFIG_FILE=/app/configs/config.json
RUN groupadd --system watchops && useradd --system --gid watchops --home-dir /app watchops
WORKDIR /app
COPY workers/parser-python/requirements.txt /tmp/parser-requirements.txt
RUN pip install --no-cache-dir --requirement /tmp/parser-requirements.txt && rm /tmp/parser-requirements.txt
COPY --from=builder /out/server /usr/local/bin/server
COPY --from=builder /out/index-worker /usr/local/bin/index-worker
COPY --from=builder /out/campus-retention /usr/local/bin/campus-retention
COPY --chown=watchops:watchops configs/config.json /app/configs/config.json
COPY --chown=watchops:watchops workers/parser-python/worker.py /app/workers/parser-python/worker.py
USER watchops
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/server"]
