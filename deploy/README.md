# MiHub Deployment Assets

This directory contains production deployment scripts and templates for `mihub-master` and `mihub-worker`.

## Contents

- `scripts/install.sh`: Interactive Linux systemd installer & manager (installs `/usr/local/bin/mihub`) with SHA-256 verification, least-privilege `mihub` user, zero-config `mihub-master init`, 4-way Caddy HTTPS setup (Domain / Domainless Public IP via Let's Encrypt `shortlived` / Custom Certificate Paths `--tls-cert` + `--tls-key` / Skip), and `mihub disable-tls` emergency recovery.
- `scripts/install-worker.sh`: Non-interactive Worker systemd installer (downloads `mihub-worker-linux-<arch>` + verifies `checksums.txt`, or uses `--local-bin`).
- `docker/entrypoint-master.sh` & root `Dockerfile.master` / `Dockerfile.worker` / `docker-compose.master.yml` / `docker-compose.worker.yml`: Containerized multi-arch deployment for Master and Worker (with automatic first-boot `init`, `/api/health` healthcheck, custom cert volume mounts, and optional Caddy reverse proxy profile).
- `systemd/mihub-master.service` & `systemd/master.env.example`: Hardened `systemd` unit and optional environment template for `mihub-master` (`127.0.0.1:18080`, stores SQLite database at `/var/lib/mihub/mihub.db`).
- `systemd/mihub-worker.service` & `systemd/worker.env.example`: `systemd` unit and environment template for `mihub-worker`.
- `caddy/Caddyfile.example`: Caddy reverse proxy templates (standard domain HTTPS, custom `tls <cert> <key>` path HTTPS, and domainless public IP `shortlived` HTTPS on port `443` or custom port).
- `nginx/mihub.conf.example`: Nginx reverse proxy template.

## Quick Install (Linux systemd)

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/install.sh -o install.sh
sudo bash install.sh
```

After installation, run `mihub` anytime to open the management menu (upgrade Master/Worker, configure or switch Caddy HTTPS reverse proxy between domain and public IP `shortlived`, check status & login path, view logs, reset password, reset login path, disable 2FA, or uninstall), or run `mihub https` directly.

> **Domainless Public IP HTTPS (`shortlived`) Notes**: Requires Caddy `v2.10+` and a reachable public IPv4/IPv6 (not NAT/private). By default, `install.sh` picks a random high port in `20000-50000` (avoiding `443` conflicts with Xray/Reality) or allows `443`; non-`443` ports require `80/tcp` open for `http-01` renewal. Certificates last ~6.6 days and auto-renew in `/var/lib/caddy` — do not delete `/var/lib/caddy` to avoid Let's Encrypt rate limits (5 certs / 7 days).

## One-line Worker Onboarding

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/install-worker.sh | sudo bash -s -- \
  --master "https://panel.example.com" \
  --token "<WORKER_TOKEN>"
```

See [docs/guide/getting-started.md](../docs/guide/getting-started.md) for full VPS setup and configuration details.
