# MiSub-Go Deployment Assets

This directory contains production deployment scripts and templates for `misub-master` and `misub-worker`.

## Contents

- `scripts/install.sh`: Interactive Linux systemd installer & manager (`misub-agent` CLI) for Master and Worker.
- `scripts/install-worker.sh`: Minimal non-interactive Worker systemd installer using an existing local binary.
- `systemd/misub-master.service` & `systemd/master.env.example`: Hardened `systemd` unit and environment template for `misub-master`.
- `systemd/misub-worker.service` & `systemd/worker.env.example`: `systemd` unit and environment template for `misub-worker`.
- `caddy/Caddyfile.example`: Caddy reverse proxy template.
- `nginx/misub.conf.example`: Nginx reverse proxy template.

## Quick Install (Linux systemd)

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiSub-Go/main/deploy/scripts/install.sh -o install.sh
sudo bash install.sh
```

See [docs/migration/cf-to-vps-guide.md](../docs/migration/cf-to-vps-guide.md) for full VPS setup, TLS termination, and backup migration steps.
