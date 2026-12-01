#!/usr/bin/env bash
set -euo pipefail

# Lightweight no-Docker systemd installer for MiSub Worker Agent
# Usage:
#   MASTER_URL="https://master.example.com" WORKER_TOKEN="your-token" PUBLIC_HOST="1.2.3.4" WORKER_NAME="JP-01" ./install-worker.sh

MASTER_URL="${MASTER_URL:?MASTER_URL is required}"
WORKER_TOKEN="${WORKER_TOKEN:?WORKER_TOKEN is required}"
PUBLIC_HOST="${PUBLIC_HOST:?PUBLIC_HOST is required}"
WORKER_NAME="${WORKER_NAME:-$(hostname)}"
WORKER_ID="${WORKER_ID:-worker-${WORKER_NAME}}"
WORKER_REGION="${WORKER_REGION:-AUTO}"
BIN_PATH="${BIN_PATH:-/usr/local/bin/misub-worker-agent}"

if [[ ! -x "$BIN_PATH" ]]; then
  echo "Error: $BIN_PATH not found or not executable."
  echo "Build it first with: GOOS=linux GOARCH=amd64 go build -o misub-worker-agent ./cmd/worker-agent"
  exit 1
fi

mkdir -p /etc/misub-worker

cat >/etc/misub-worker/worker.env <<EOF
MISUB_MASTER_URL=${MASTER_URL}
MISUB_WORKER_TOKEN=${WORKER_TOKEN}
MISUB_WORKER_ID=${WORKER_ID}
MISUB_WORKER_NAME=${WORKER_NAME}
MISUB_WORKER_REGION=${WORKER_REGION}
MISUB_PUBLIC_HOST=${PUBLIC_HOST}
MISUB_XRAY_CONFIG=/etc/misub-worker/xray-config.json
MISUB_XRAY_BIN=/usr/local/bin/xray
EOF
chmod 600 /etc/misub-worker/worker.env

cat >/etc/systemd/system/misub-worker.service <<EOF
[Unit]
Description=MiSub Headless Worker Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=/etc/misub-worker/worker.env
ExecStart=${BIN_PATH}
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now misub-worker.service
systemctl status misub-worker.service --no-pager
