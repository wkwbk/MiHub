#!/bin/sh
set -eu

DATA_DIR="${MIHUB_DATA_DIR:-/data}"

case "${1:-}" in
  healthcheck|-h|--help|-version|--version)
    exec /usr/local/bin/mihub-master "$@"
    ;;
esac

ensure_data_dir() {
  mkdir -p "${DATA_DIR}"
  if [ "$(id -u)" -eq 0 ] && [ "$(stat -c '%u:%g' "${DATA_DIR}" 2>/dev/null || echo '')" != "10001:10001" ]; then
    chown -R mihub:mihub "${DATA_DIR}"
  fi
}

run_master() {
  if [ "$(id -u)" -eq 0 ]; then
    exec su-exec mihub:mihub /usr/local/bin/mihub-master "$@"
  fi
  exec /usr/local/bin/mihub-master "$@"
}

case "${1:-}" in
  init|reset-password|reset-path|disable-2fa|disable-tls|info)
    ensure_data_dir
    run_master "$@"
    ;;
esac

ensure_data_dir

if [ -z "${ADMIN_PASSWORD:-}" ] && [ ! -f "${DATA_DIR}/mihub.db" ]; then
  echo "[docker-entrypoint] Initializing MiHub Master in ${DATA_DIR}..."
  if [ "$(id -u)" -eq 0 ]; then
    su-exec mihub:mihub /usr/local/bin/mihub-master init --data-dir "${DATA_DIR}"
  else
    /usr/local/bin/mihub-master init --data-dir "${DATA_DIR}"
  fi
fi

run_master "$@"
