# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:22-alpine AS web-builder
WORKDIR /src/web

RUN corepack enable && corepack prepare pnpm@10 --activate

COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile

COPY web/ ./
ARG VERSION=0.0.0-dev
ENV VITE_APP_VERSION=${VERSION}
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go-builder
WORKDIR /src

ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=0.0.0-dev

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/master ./cmd/master
COPY internal ./internal
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X main.masterVersion=${VERSION}" \
    -o /out/mihub-master ./cmd/master

FROM --platform=$BUILDPLATFORM alpine:3.21 AS cores
ARG TARGETARCH
ARG SINGBOX_VERSION=1.14.7

RUN apk add --no-cache curl tar && \
    mkdir -p /out/bin && \
    case "${TARGETARCH}" in \
      amd64|arm64) ;; \
      *) echo "Unsupported TARGETARCH for sing-box: ${TARGETARCH}" >&2; exit 1 ;; \
    esac && \
    curl -fsSL --retry 3 --connect-timeout 15 -o /tmp/sing-box.tar.gz \
      "https://github.com/SagerNet/sing-box/releases/download/v${SINGBOX_VERSION}/sing-box-${SINGBOX_VERSION}-linux-${TARGETARCH}-musl.tar.gz" && \
    tar -xzf /tmp/sing-box.tar.gz -C /tmp && \
    SB_BIN="$(find /tmp -maxdepth 3 -type f -name 'sing-box' | head -n 1)" && \
    test -n "${SB_BIN}" && \
    cp "${SB_BIN}" /out/bin/sing-box && \
    chmod 0755 /out/bin/sing-box

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && \
    mkdir -p /data /certs && \
    chmod 0755 /data /certs

COPY --from=go-builder /out/mihub-master /usr/local/bin/mihub-master
COPY --from=cores /out/bin/sing-box /usr/local/bin/sing-box
COPY deploy/docker/master/entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod 0755 /usr/local/bin/mihub-master /usr/local/bin/docker-entrypoint.sh

ENV MIHUB_LISTEN=0.0.0.0:18080 \
    MIHUB_DATA_DIR=/data \
    MIHUB_CERTS_DIR=/data/certs

EXPOSE 18080
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/usr/local/bin/mihub-master", "healthcheck"]

ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
