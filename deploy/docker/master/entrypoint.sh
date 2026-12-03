#!/bin/sh
set -eu

DATA_DIR="${MIHUB_DATA_DIR:-/data}"

case "${1:-}" in
  init|reset-password|reset-path|disable-2fa|disable-tls|info|healthcheck|-h|--help|-version|--version)
    exec /usr/local/bin/mihub-master "$@"
    ;;
esac

mkdir -p "${DATA_DIR}"

if [ -z "${ADMIN_PASSWORD:-}" ] && [ ! -f "${DATA_DIR}/mihub.db" ]; then
  echo "[docker-entrypoint] Initializing MiHub Master in ${DATA_DIR}..."
  /usr/local/bin/mihub-master init --data-dir "${DATA_DIR}"
fi

exec /usr/local/bin/mihub-master "$@"
