# MiSub

> 中文说明请见 [README-zh.md](README-zh.md)，从旧版 Cloudflare Workers/Pages + D1 迁移至纯 Go 单二进制部署请见 [docs/migration/cf-to-vps-guide.md](docs/migration/cf-to-vps-guide.md)。

<div align="center">

**A self-hosted, single-binary subscription management panel and Agent Hub orchestrator built with Go (`CGO_ENABLED=0`) + embedded Vue 3 + SQLite WAL.**

[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg)](https://go.dev/)
[![Vue 3](https://img.shields.io/badge/Vue-3.x-green.svg)](https://vuejs.org/)
[![SQLite WAL](https://img.shields.io/badge/Storage-SQLite%20WAL-003B57.svg)](https://sqlite.org/)

[Features](#features) • [Quick Start](#quick-start) • [Deployment](#deployment) • [Local Development](#local-development) • [Documentation](#documentation)

</div>

---

## Overview

MiSub helps you manage upstream subscriptions and manual nodes, combine them into profiles, transform nodes through a visual operator chain, monitor Agent VPS workers, and serve client-ready subscription URLs — all from a **single zero-CGO Go binary (`misub-master`)** with embedded Vue 3 static assets and local SQLite persistence (`misub.db`).

## Screenshots

<div align="center">

| Login | Dashboard |
|------|-----------|
| ![Login screen](images/1.png) | ![Dashboard](images/2.png) |

</div>

## Features

- **Single Binary Fullstack Delivery**: `misub-master` embeds the compiled Vue 3 WebUI (`//go:embed all:dist`), serves all `/api/*`, `/cron/*`, and dynamic subscription routes directly, and runs background cron schedules in-process.
- **SQLite WAL Persistence (`modernc.org/sqlite`)**: Dual writer/reader connection pools with `WAL`, `BEGIN IMMEDIATE` transactions, optimistic concurrency control (`config_version`), and online gzipped hot backups (`VACUUM INTO`).
- **Subscription & Node Engine**: 1:1 Go conversion engine supporting Shadowsocks / SS2022, VMess, VLESS (incl. REALITY / XHTTP), Trojan, Hysteria1/2, TUIC, Snell, WireGuard, AnyTLS, Mieru, NaiveProxy, HTTPS, and SOCKS5.
- **Multi-Client Outputs**: Generates Clash/Mihomo YAML, Sing-Box JSON, Surge, Loon, Quantumult X, Egern, Shadowrocket, V2rayN/V2rayNG, and Base64 outputs, plus an interactive operator chain (filter, regex rename, script/DSL, sort, smart dedup).
- **Agent Hub & Workers**: Built-in WebSocket/HTTP control plane managing lightweight `misub-worker` agents across multiple VPS nodes with atomic single-transaction node synchronization.
- **Security & Operations**: PBKDF2-HMAC-SHA256 admin passwords, HMAC-SHA256 HttpOnly sessions, TOTP 2FA, Turnstile support, SSRF-hardened upstream fetching, Telegram Bot webhook + notifications, WebDAV backup sync, and v1/v2 backup migration.

## Quick Start (VPS Single Binary)

Download `misub-master` matching your server architecture from [GitHub Releases](../../releases), or build it from source with `pnpm build:master`:

```bash
chmod +x misub-master-linux-amd64
export ADMIN_PASSWORD="your-strong-admin-password"
export MISUB_PUBLIC_URL="https://sub.example.com"
./misub-master-linux-amd64 \
  --listen 127.0.0.1:18080 \
  --data-dir /var/lib/misub
```

Place Caddy or Nginx in front of `127.0.0.1:18080` for TLS termination. Full `systemd` service units, reverse proxy configs, and D1 backup migration steps are documented in [docs/migration/cf-to-vps-guide.md](docs/migration/cf-to-vps-guide.md).

## Deployment

### Key Environment Variables & Flags

- `ADMIN_PASSWORD` (**required** for cookie login): admin panel password. Login fails closed if unset.
- `COOKIE_SECRET`: optional HMAC session signing secret (auto-generated and persisted to SQLite settings if omitted).
- `MISUB_MASTER_LISTEN` / `--listen`: HTTP bind address (default `127.0.0.1:18080`).
- `MISUB_MASTER_DATA` / `--data-dir`: directory storing `misub.db` and master data (default `./data/master`).
- `MISUB_PUBLIC_URL`: external HTTPS origin used for generating links and Telegram webhooks.
- `MISUB_MASTER_TOKEN` / `--token` & `MISUB_WORKER_TOKEN` / `--worker-token`: Agent Hub master/worker tokens.
- `CRON_SECRET`: optional Bearer/`?secret=` secret if invoking `/cron/*` externally (built-in in-process scheduler runs automatically).
- `CORS_ORIGINS`: comma-separated allowed browser origins.
- `TURNSTILE_SITE_KEY`, `TURNSTILE_SECRET_KEY`: optional Cloudflare Turnstile verification on `/login`.
- `--allow-private-fetch` (`MISUB_ALLOW_PRIVATE_FETCH=true`): local dev/E2E only; allows upstream fetch to loopback/private hosts. Keep `false` in production.

## Architecture Layout

- **`cmd/master`**: Single-binary fullstack entrypoint (`misub-master`) serving embedded WebUI, APIs, subscription engine, backup/WebDAV, Telegram Bot, in-process Cron, and Agent Hub.
- **`cmd/worker`**: Ultra-lightweight VPS agent binary (`misub-worker`), strictly isolated from heavy master dependencies (`sqlite`, `yaml.v3`, `regexp2`, conversion engine).
- **`internal/`**: Go backend (`app`, `config`, `db`, `repo`, `auth`, `api`, `core`, `subscription`, `backup`, `cron`, `netutil`, `agent`, `webui`).
- **`src/`**: Vue 3 + Vite 8 + Tailwind CSS 4 frontend (incl. `src/core/` pure-TS domain schemas & UI helpers).
- **`testdata/golden/`**: Golden regression fixtures verified by Go tests.

## Local Development

Run Go Master backend and Vite dev server with hot-reload side-by-side (`vite.config.js` proxies `/api`, `/cron`, and subscription routes to `http://127.0.0.1:18080`):

```bash
# Terminal 1: Go Master API + SQLite
ADMIN_PASSWORD=dev-password pnpm dev:master

# Terminal 2: Vite Frontend HMR
pnpm install
pnpm dev
```

Useful commands:

```bash
pnpm build:master     # Build embedded misub-master binary into ./build/
pnpm build:all        # Build embedded misub-master + misub-worker into ./build/
pnpm typecheck        # Run tsc and vue-tsc
pnpm lint             # Run oxlint
pnpm test             # Run frontend Vitest suite
pnpm run test:e2e     # Build Go master and run Playwright E2E suite
go vet ./...          # Static check Go codebase
go test -count=1 ./...# Run all Go unit and Golden Fixture tests
```

## Documentation

- [Cloudflare to Pure-Go VPS Migration & Ops Guide](docs/migration/cf-to-vps-guide.md)
- [Pure-Go Architecture Blueprint](docs/migration/pure-go-architecture.md)
- [Chinese README](README-zh.md)

## Acknowledgements

This project builds upon [imzyb/MiSub](https://github.com/imzyb/MiSub) and [CF-Workers-SUB](https://github.com/cmliu/CF-Workers-SUB).

## License

MIT License. See [LICENSE](LICENSE).
