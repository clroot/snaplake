# Stage 1: Frontend build
FROM oven/bun:latest AS frontend
WORKDIR /app/frontend
COPY frontend/package.json frontend/bun.lock ./
RUN bun install --frozen-lockfile
COPY frontend/ .
RUN mkdir -p ../internal/adapter/inbound/web/static && bun run build

# Stage 2: Backend build
FROM golang:1.26-bookworm AS backend
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=frontend /app/internal/adapter/inbound/web/static internal/adapter/inbound/web/static
RUN CGO_ENABLED=1 go build -ldflags="-s -w" -o /app/snaplake ./cmd/snaplake

# Stage 3: Runtime
FROM debian:bookworm-slim
WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates libstdc++6 \
    && rm -rf /var/lib/apt/lists/*

RUN groupadd -r snaplake && useradd -r -g snaplake snaplake
RUN mkdir -p /app/data && chown -R snaplake:snaplake /app

COPY --from=backend --chown=snaplake:snaplake /app/snaplake /app/snaplake

USER snaplake

EXPOSE 8080
VOLUME /app/data

ENV SNAPLAKE_DATA_DIR=/app/data

ENTRYPOINT ["/app/snaplake"]
