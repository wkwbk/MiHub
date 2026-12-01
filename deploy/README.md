# MiHub Deployment Assets

This directory contains production deployment scripts and templates for `mihub-master` and `mihub-worker`.

## Contents

- `scripts/install.sh`: Interactive Linux systemd installer & manager (`mihub-agent` CLI) for Master and Worker.
- `scripts/install-worker.sh`: Minimal non-interactive Worker systemd installer using an existing local binary.
- `systemd/mihub-master.service` & `systemd/master.env.example`: Hardened `systemd` unit and environment template for `mihub-master` (stores SQLite database as `mihub.db`).
- `systemd/mihub-worker.service` & `systemd/worker.env.example`: `systemd` unit and environment template for `mihub-worker`.
- `caddy/Caddyfile.example`: Caddy reverse proxy template.
- `nginx/mihub.conf.example`: Nginx reverse proxy template.

## Quick Install (Linux systemd)

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/install.sh -o install.sh
sudo bash install.sh
```

See [docs/guide/getting-started.md](../docs/guide/getting-started.md) for full VPS setup and configuration details.
