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

RUN mkdir -p /out/bin /out/xray-assets && \
    case "${TARGETARCH}" in \
      amd64) XRAY_ASSET="Xray-linux-64.zip"; SINGBOX_SHA256="${SINGBOX_SHA256_AMD64}" ;; \
      arm64) XRAY_ASSET="Xray-linux-arm64-v8a.zip"; SINGBOX_SHA256="${SINGBOX_SHA256_ARM64}" ;; \
      *) echo "Unsupported TARGETARCH: ${TARGETARCH}" >&2; exit 1 ;; \
    esac && \
    if [ "${INSTALL_XRAY}" = "true" ]; then \
      curl -fsSL --retry 3 --connect-timeout 15 -o /tmp/xray.zip "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/${XRAY_ASSET}" && \
      curl -fsSL --retry 3 --connect-timeout 15 -o /tmp/xray.dgst "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/${XRAY_ASSET}.dgst" && \
      EXPECTED_SHA="$(awk 'tolower($0) ~ /^sha2?-?256=/ { for (i = 1; i <= NF; i++) { sub(/^.*=/, "", $i); if ($i ~ /^[0-9a-fA-F]{64}$/) { print tolower($i); exit } } }' /tmp/xray.dgst)" && \
      test -n "${EXPECTED_SHA}" && \
      printf '%s  %s\n' "${EXPECTED_SHA}" "/tmp/xray.zip" | sha256sum -c - && \
      unzip -oq /tmp/xray.zip -d /tmp/xray-out && \
      cp /tmp/xray-out/xray /out/bin/xray && \
      chmod 0755 /out/bin/xray && \
      if [ -f /tmp/xray-out/geoip.dat ]; then cp /tmp/xray-out/geoip.dat /out/xray-assets/geoip.dat; fi && \
      if [ -f /tmp/xray-out/geosite.dat ]; then cp /tmp/xray-out/geosite.dat /out/xray-assets/geosite.dat; fi; \
    fi && \
    if [ "${INSTALL_SINGBOX}" = "true" ]; then \
      curl -fsSL --retry 3 --connect-timeout 15 -o /tmp/sing-box.tar.gz \
        "https://github.com/SagerNet/sing-box/releases/download/v${SINGBOX_VERSION}/sing-box-${SINGBOX_VERSION}-linux-${TARGETARCH}-musl.tar.gz" && \
      printf '%s  %s\n' "${SINGBOX_SHA256}" "/tmp/sing-box.tar.gz" | sha256sum -c - && \
      tar -xzf /tmp/sing-box.tar.gz -C /tmp && \
      SB_BIN="$(find /tmp -maxdepth 3 -type f -name 'sing-box' | head -n 1)" && \
      test -n "${SB_BIN}" && \
      cp "${SB_BIN}" /out/bin/sing-box && \
      chmod 0755 /out/bin/sing-box; \
    fi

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
