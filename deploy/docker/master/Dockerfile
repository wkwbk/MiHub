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
ARG SINGBOX_SHA256_AMD64=eeefe94753321ecf679d5f12e5e7c287889304be50a7185b975a55a6e900fc39
ARG SINGBOX_SHA256_ARM64=bac1ea2997b5483704d851bc734a88bad97843c026f3458b6440b064ecc2594f
ARG XRAY_VERSION=v26.12.22
ARG INSTALL_XRAY=true

RUN apk add --no-cache curl tar unzip
COPY deploy/docker/fetch-cores.sh /tmp/fetch-cores.sh
RUN chmod +x /tmp/fetch-cores.sh && \
    COPY_XRAY_ASSETS=false /tmp/fetch-cores.sh && \
    rm -f /tmp/fetch-cores.sh

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata su-exec && \
    addgroup -g 10001 -S mihub && \
    adduser -u 10001 -S -G mihub -h /data -s /sbin/nologin mihub && \
    mkdir -p /data /certs && \
    chown -R mihub:mihub /data /certs && \
    chmod 0755 /data /certs

COPY --from=go-builder /out/mihub-master /usr/local/bin/mihub-master
COPY --from=cores /out/bin/ /usr/local/bin/
COPY deploy/docker/master/entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod 0755 /usr/local/bin/mihub-master /usr/local/bin/docker-entrypoint.sh

ENV MIHUB_LISTEN=0.0.0.0:18080 \
    MIHUB_DATA_DIR=/data \
    MIHUB_CERTS_DIR=/data/certs

EXPOSE 18080
VOLUME ["/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/usr/local/bin/docker-entrypoint.sh", "healthcheck"]

ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
