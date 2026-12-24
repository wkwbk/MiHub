# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go-builder
WORKDIR /src

ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/worker ./cmd/worker
COPY internal/agent ./internal/agent
COPY internal/certstore ./internal/certstore
COPY internal/logging ./internal/logging
COPY internal/netutil ./internal/netutil
COPY internal/releaseutil ./internal/releaseutil
COPY internal/workerinstall ./internal/workerinstall

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X main.workerVersion=${VERSION}" \
    -o /out/mihub-worker ./cmd/worker

FROM --platform=$BUILDPLATFORM alpine:3.21 AS cores
ARG TARGETARCH
ARG SINGBOX_VERSION=1.14.7
ARG SINGBOX_SHA256_AMD64=eeefe94753321ecf679d5f12e5e7c287889304be50a7185b975a55a6e900fc39
ARG SINGBOX_SHA256_ARM64=bac1ea2997b5483704d851bc734a88bad97843c026f3458b6440b064ecc2594f
ARG XRAY_VERSION=v26.12.22
ARG INSTALL_XRAY=true
ARG INSTALL_SINGBOX=true

RUN apk add --no-cache curl unzip tar
COPY deploy/docker/fetch-cores.sh /tmp/fetch-cores.sh
RUN chmod +x /tmp/fetch-cores.sh && \
    COPY_XRAY_ASSETS=true /tmp/fetch-cores.sh && \
    rm -f /tmp/fetch-cores.sh

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata iptables ip6tables nftables iputils-tracepath && \
    mkdir -p /data /certs /usr/local/share/xray && \
    chmod 0755 /data /certs /usr/local/share/xray

COPY --from=go-builder /out/mihub-worker /usr/local/bin/mihub-worker
COPY --from=cores /out/bin/ /usr/local/bin/
COPY --from=cores /out/xray-assets/ /usr/local/share/xray/
RUN chmod 0755 /usr/local/bin/mihub-worker

ENV XRAY_LOCATION_ASSET=/usr/local/share/xray \
    MIHUB_XRAY_BIN=/usr/local/bin/xray \
    MIHUB_SINGBOX_BIN=/usr/local/bin/sing-box \
    MIHUB_XRAY_CONFIG=/data/xray-config.json \
    MIHUB_SINGBOX_CONFIG=/data/singbox-config.json \
    MIHUB_CERTS_DIR=/certs

VOLUME ["/data", "/certs"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["pidof", "mihub-worker"]

ENTRYPOINT ["/usr/local/bin/mihub-worker"]
