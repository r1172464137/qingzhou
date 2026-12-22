# syntax=docker/dockerfile:1
# Build from the repository root. The release archives and images share these files.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /app
COPY vite-frontend/package.json vite-frontend/pnpm-lock.yaml vite-frontend/pnpm-workspace.yaml ./
RUN corepack enable pnpm && pnpm install --frozen-lockfile
COPY vite-frontend/ ./
ARG GITHUB_REPO=r1172464137/qingzhou
ENV VITE_GITHUB_REPO=https://github.com/${GITHUB_REPO}
RUN pnpm run build:status-theme && pnpm run build

FROM --platform=$BUILDPLATFORM golang:1.25-bookworm AS build
WORKDIR /src
COPY go-backend/go.mod go-backend/go.sum ./
RUN go mod download
COPY go-backend/ ./
COPY --from=web /app/dist-status-theme/ ./internal/statustheme/builtin/dist/
COPY --from=web /app/dist/ ./internal/panelui/dist/
ARG TARGETOS
ARG TARGETARCH
ARG GITHUB_REPO=r1172464137/qingzhou
ENV CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH}
RUN --mount=type=cache,target=/root/.cache/go-build \
    set -eu; test -s internal/statustheme/builtin/dist/index.html; \
    flags="-s -w -X go-backend/internal/http/handler.githubRepo=${GITHUB_REPO}"; \
    go build -trimpath -ldflags="$flags" -o /out/paneld ./cmd/paneld; \
    go build -trimpath -tags panelui -ldflags="$flags" -o /out/qingzhou ./cmd/paneld; \
    go build -trimpath -tags panelui -ldflags="-s -w" -o /out/frontend ./cmd/frontend

FROM scratch AS packages
COPY --from=build /out/paneld /out/qingzhou /
COPY --from=web /app/dist/ /web/

FROM scratch AS frontend
COPY --from=build /out/frontend /frontend
EXPOSE 80
ENTRYPOINT ["/frontend"]

FROM debian:bookworm-slim AS base
WORKDIR /app
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates wget && rm -rf /var/lib/apt/lists/*
ENV SERVER_ADDR=:6365 DB_PATH=/app/data/qingzhou.db LOG_DIR=/app/logs
EXPOSE 6365

FROM base AS allinone
COPY --from=build /out/qingzhou /app/qingzhou
VOLUME /app/data
ENTRYPOINT ["/app/qingzhou"]

FROM docker:27-cli AS dockercli
FROM base AS backend
COPY --from=build /out/paneld /app/paneld
COPY --from=dockercli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=dockercli /usr/local/libexec/docker/cli-plugins/docker-compose /usr/local/libexec/docker/cli-plugins/docker-compose
ENTRYPOINT ["/app/paneld"]
