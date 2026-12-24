#!/bin/sh
set -eu

: "${TARGETARCH:?TARGETARCH is required}"
SINGBOX_VERSION="${SINGBOX_VERSION:-1.14.7}"
SINGBOX_SHA256_AMD64="${SINGBOX_SHA256_AMD64:-eeefe94753321ecf679d5f12e5e7c287889304be50a7185b975a55a6e900fc39}"
SINGBOX_SHA256_ARM64="${SINGBOX_SHA256_ARM64:-bac1ea2997b5483704d851bc734a88bad97843c026f3458b6440b064ecc2594f}"
XRAY_VERSION="${XRAY_VERSION:-v26.12.22}"
INSTALL_SINGBOX="${INSTALL_SINGBOX:-true}"
INSTALL_XRAY="${INSTALL_XRAY:-true}"
COPY_XRAY_ASSETS="${COPY_XRAY_ASSETS:-false}"
OUT_BIN_DIR="${OUT_BIN_DIR:-/out/bin}"
OUT_XRAY_ASSETS_DIR="${OUT_XRAY_ASSETS_DIR:-/out/xray-assets}"

case "${TARGETARCH}" in
  amd64)
    XRAY_ASSET="Xray-linux-64.zip"
    SINGBOX_SHA256="${SINGBOX_SHA256_AMD64}"
    ;;
  arm64)
    XRAY_ASSET="Xray-linux-arm64-v8a.zip"
    SINGBOX_SHA256="${SINGBOX_SHA256_ARM64}"
    ;;
  *)
    echo "Unsupported TARGETARCH: ${TARGETARCH}" >&2
    exit 1
    ;;
esac

cleanup() {
  rm -rf /tmp/sing-box.tar.gz /tmp/singbox-out /tmp/xray.zip /tmp/xray.dgst /tmp/xray-out
}
trap cleanup EXIT

mkdir -p "${OUT_BIN_DIR}"
if [ "${COPY_XRAY_ASSETS}" = "true" ]; then
  mkdir -p "${OUT_XRAY_ASSETS_DIR}"
fi

if [ "${INSTALL_SINGBOX}" = "true" ]; then
  curl -fsSL --retry 3 --connect-timeout 15 -o /tmp/sing-box.tar.gz \
    "https://github.com/SagerNet/sing-box/releases/download/v${SINGBOX_VERSION}/sing-box-${SINGBOX_VERSION}-linux-${TARGETARCH}-musl.tar.gz"
  printf '%s  %s\n' "${SINGBOX_SHA256}" "/tmp/sing-box.tar.gz" | sha256sum -c -
  mkdir -p /tmp/singbox-out
  tar -xzf /tmp/sing-box.tar.gz -C /tmp/singbox-out
  SB_BIN="$(find /tmp/singbox-out -maxdepth 3 -type f -name 'sing-box' | head -n 1)"
  test -n "${SB_BIN}"
  cp "${SB_BIN}" "${OUT_BIN_DIR}/sing-box"
  chmod 0755 "${OUT_BIN_DIR}/sing-box"
fi

if [ "${INSTALL_XRAY}" = "true" ]; then
  curl -fsSL --retry 3 --connect-timeout 15 -o /tmp/xray.zip \
    "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/${XRAY_ASSET}"
  curl -fsSL --retry 3 --connect-timeout 15 -o /tmp/xray.dgst \
    "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VERSION}/${XRAY_ASSET}.dgst"
  EXPECTED_SHA="$(awk 'tolower($0) ~ /^sha2?-?256=/ { for (i = 1; i <= NF; i++) { sub(/^.*=/, "", $i); if ($i ~ /^[0-9a-fA-F]{64}$/) { print tolower($i); exit } } }' /tmp/xray.dgst)"
  test -n "${EXPECTED_SHA}"
  printf '%s  %s\n' "${EXPECTED_SHA}" "/tmp/xray.zip" | sha256sum -c -
  mkdir -p /tmp/xray-out
  unzip -oq /tmp/xray.zip -d /tmp/xray-out
  cp /tmp/xray-out/xray "${OUT_BIN_DIR}/xray"
  chmod 0755 "${OUT_BIN_DIR}/xray"
  if [ "${COPY_XRAY_ASSETS}" = "true" ]; then
    if [ -f /tmp/xray-out/geoip.dat ]; then cp /tmp/xray-out/geoip.dat "${OUT_XRAY_ASSETS_DIR}/geoip.dat"; fi
    if [ -f /tmp/xray-out/geosite.dat ]; then cp /tmp/xray-out/geosite.dat "${OUT_XRAY_ASSETS_DIR}/geosite.dat"; fi
  fi
fi
