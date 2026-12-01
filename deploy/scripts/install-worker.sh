#!/usr/bin/env bash
set -euo pipefail

# Lightweight no-Docker systemd installer for MiHub Worker Agent
# Usage:
#   MASTER_URL="https://master.example.com" WORKER_TOKEN="your-token" PUBLIC_HOST="1.2.3.4" WORKER_NAME="JP-01" ./install-worker.sh

MASTER_URL="${MASTER_URL:?MASTER_URL is required}"
WORKER_TOKEN="${WORKER_TOKEN:?WORKER_TOKEN is required}"
PUBLIC_HOST="${PUBLIC_HOST:?PUBLIC_HOST is required}"
WORKER_NAME="${WORKER_NAME:-$(hostname)}"
WORKER_ID="${WORKER_ID:-worker-${WORKER_NAME}}"
WORKER_REGION="${WORKER_REGION:-AUTO}"
BIN_PATH="${BIN_PATH:-/usr/local/bin/mihub-worker}"

if [[ ! -x "$BIN_PATH" ]]; then
  echo "Error: $BIN_PATH not found or not executable."
  echo "Build it first with: CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o mihub-worker ./cmd/worker"
  exit 1
fi

mkdir -p /etc/mihub-worker

cat >/etc/mihub-worker/worker.env <<EOF
MIHUB_MASTER_URL=${MASTER_URL}
MIHUB_WORKER_TOKEN=${WORKER_TOKEN}
MIHUB_WORKER_ID=${WORKER_ID}
MIHUB_WORKER_NAME=${WORKER_NAME}
MIHUB_WORKER_REGION=${WORKER_REGION}
MIHUB_PUBLIC_HOST=${PUBLIC_HOST}
MIHUB_XRAY_CONFIG=/etc/mihub-worker/xray-config.json
MIHUB_XRAY_BIN=/usr/local/bin/xray
EOF
chmod 600 /etc/mihub-worker/worker.env

cat >/etc/systemd/system/mihub-worker.service <<EOF
[Unit]
Description=MiHub Headless Worker Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=/etc/mihub-worker/worker.env
ExecStart=${BIN_PATH}
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now mihub-worker.service
systemctl status mihub-worker.service --no-pager
