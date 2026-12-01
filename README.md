# MiHub

> 中文说明请见 [README-zh.md](README-zh.md)。

<div align="center">

**A self-hosted, single-binary subscription management panel and Agent Hub orchestrator built with Go (`CGO_ENABLED=0`) + embedded Vue 3 + SQLite WAL.**

[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg)](https://go.dev/)
[![Vue 3](https://img.shields.io/badge/Vue-3.x-green.svg)](https://vuejs.org/)
[![SQLite WAL](https://img.shields.io/badge/Storage-SQLite%20WAL-003B57.svg)](https://sqlite.org/)

[Features](#features) • [Quick Start](#quick-start-vps-single-binary) • [Deployment](#deployment) • [Project Structure](#project-structure) • [Local Development](#local-development) • [Documentation](#documentation)

</div>

---

## Overview

MiHub (`github.com/wkwbk/MiHub`) helps you manage upstream subscriptions and manual nodes, combine them into profiles, transform nodes through a visual operator chain, monitor Agent VPS workers, and serve client-ready subscription URLs — all from a **single zero-CGO Go binary (`mihub-master`)** with embedded Vue 3 static assets (`web/embed.go`) and local SQLite persistence (`mihub.db`).

## Screenshots

<div align="center">

| Login | Dashboard |
|------|-----------|
| ![Login screen](images/1.png) | ![Dashboard](images/2.png) |

</div>

## Features

- **Single Binary Fullstack Delivery**: `mihub-master` embeds the compiled Vue 3 WebUI directly from `web/dist` via `web.DistFS`, serves all `/api/*`, `/cron/*`, and dynamic subscription routes, and runs background cron schedules in-process.
- **SQLite WAL Persistence (`modernc.org/sqlite`)**: Dual writer/reader connection pools with `WAL`, `BEGIN IMMEDIATE` transactions, optimistic concurrency control (`config_version`), and online gzipped hot backups (`VACUUM INTO`).
- **Subscription & Node Engine**: 1:1 Go conversion engine supporting Shadowsocks / SS2022, VMess, VLESS (incl. REALITY / XHTTP), Trojan, Hysteria1/2, TUIC, Snell, WireGuard, AnyTLS, Mieru, NaiveProxy, HTTPS, and SOCKS5.
- **Multi-Client Outputs**: Generates Clash/Mihomo YAML, Sing-Box JSON, Surge, Loon, Quantumult X, Egern, Shadowrocket, V2rayN/V2rayNG, and Base64 outputs, plus an interactive operator chain (filter, regex rename, script/DSL, sort, smart dedup).
- **Agent Hub & Workers**: Built-in control plane managing lightweight `mihub-worker` agents across multiple VPS nodes with atomic single-transaction node synchronization.
- **Security & Operations**: Argon2/PBKDF2-compatible password verification, HMAC-SHA256 HttpOnly sessions, TOTP 2FA, Turnstile support, SSRF-hardened upstream fetching, Telegram Bot webhook + notifications, WebDAV backup sync, and v1/v2 backup migration.

## Quick Start (VPS Single Binary)

Download `mihub-master` matching your server architecture from [GitHub Releases](../../releases), or build from source with `go run ./scripts/build.go -target master` (or `make build-master`):

```bash
chmod +x mihub-master-linux-amd64
export ADMIN_PASSWORD="your-strong-admin-password"
export MIHUB_PUBLIC_URL="https://sub.example.com"
./mihub-master-linux-amd64 \
  --listen 127.0.0.1:18080 \
  --data-dir /var/lib/mihub
```

Or use the interactive Linux `systemd` installer under [`deploy/scripts/install.sh`](deploy/scripts/install.sh):

```bash
curl -fsSL https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/install.sh -o install.sh
sudo bash install.sh
```

Place Caddy or Nginx in front of `127.0.0.1:18080` for TLS termination. Ready-to-use reverse proxy and `systemd` templates live in [`deploy/`](deploy/).

## Deployment

### Key Environment Variables & Flags

- `ADMIN_PASSWORD` (**required** for cookie login): admin panel password. Login fails closed if unset.
- `COOKIE_SECRET`: optional HMAC session signing secret (auto-generated and persisted to SQLite settings if omitted).
- `MIHUB_MASTER_LISTEN` / `--listen`: HTTP bind address (default `127.0.0.1:18080`).
- `MIHUB_MASTER_DATA` / `--data-dir`: directory storing `mihub.db` and master data (default `./data/master`).
- `MIHUB_PUBLIC_URL`: external HTTPS origin used for generating links and Telegram webhooks.
- `MIHUB_MASTER_TOKEN` / `--token` & `MIHUB_WORKER_TOKEN` / `--worker-token`: Agent Hub master/worker tokens.
- `CRON_SECRET`: optional Bearer/`?secret=` secret if invoking `/cron/*` externally (built-in in-process scheduler runs automatically).
- `CORS_ORIGINS`: comma-separated allowed browser origins.
- `TURNSTILE_SITE_KEY`, `TURNSTILE_SECRET_KEY`: optional Cloudflare Turnstile verification on `/login`.
- `--allow-private-fetch` (`MIHUB_ALLOW_PRIVATE_FETCH=true`): local dev/E2E only; allows upstream fetch to loopback/private hosts. Keep `false` in production.

## Project Structure

```text
├── cmd/
│   ├── desktop/         # Cross-platform MyGo WebView desktop client (mihub-desktop)
│   ├── master/          # Single-binary fullstack server entrypoint (mihub-master)
│   └── worker/          # Ultra-lightweight headless VPS agent (mihub-worker)
├── internal/
│   ├── agent/           # Agent Hub control plane, Xray/sing-box config & worker helpers
│   ├── api/             # HTTP middleware, /api/*, /api/ext/v1/*, /cron/*, subscription routes
│   ├── app/             # Application lifecycle wiring (Start / Shutdown)
│   ├── auth/            # Password hashing, Cookie/Bearer auth, TOTP 2FA, rate limiting
│   ├── backup/          # JSON v1/v2 backup export/restore & WebDAV sync
│   ├── config/          # Environment & flag configuration
│   ├── core/            # NodeIR, 18+ protocol parsers/serializers, operators, DSL
│   ├── cron/            # In-process scheduler
│   ├── db/              # modernc.org/sqlite WAL dual pools & embedded SQL migrations
│   ├── netutil/         # SSRF-safe HTTP & TCPing helpers
│   ├── repo/            # SQLite repositories & in-memory caches
│   ├── subscription/    # 7-client generators, INI/YAML templates & Safe-DNS
│   └── webui/           # Static handler & SPA fallback importing web.DistFS
├── web/                 # Self-contained Vue 3 + Vite 8 + Tailwind CSS 4 frontend
│   ├── embed.go         # //go:embed all:dist exporting web.DistFS
│   ├── dist/            # Production build output (placeholder index.html tracked in Git)
│   ├── src/             # Vue components, stores, services, i18n
│   └── tests/           # Vitest unit tests & Playwright E2E suite
├── deploy/              # systemd units, Caddy/Nginx examples, and Linux install scripts
├── scripts/
│   └── build.go         # Pure-Go cross-platform build tool (outputs to bin/)
├── testdata/golden/     # Golden regression fixtures for Go core & subscription tests
├── Makefile             # Common dev, build, test, vet, e2e, and clean targets
└── go.mod               # Go module: github.com/wkwbk/MiHub
```

## Local Development

Run Go Master backend and Vite dev server with hot-reload side-by-side (`web/vite.config.js` proxies `/api`, `/cron`, and subscription routes to `http://127.0.0.1:18080`):

```bash
# Terminal 1: Go Master API + SQLite
ADMIN_PASSWORD=dev-password go run ./cmd/master

# Terminal 2: Vite Frontend HMR
cd web
pnpm install
pnpm dev
```

Useful commands (from repo root):

```bash
go run ./scripts/build.go -target master   # Build embedded mihub-master into ./bin/
go run ./scripts/build.go -target all      # Build embedded mihub-master + mihub-worker into ./bin/
go run ./scripts/build.go -target desktop  # Build embedded mihub-desktop into ./bin/
go vet ./...                               # Static check Go codebase
go test -count=1 ./...                     # Run all Go unit and Golden Fixture tests
make e2e                                   # Build Go master and run Playwright E2E suite
```

### Desktop Client (MyGo)

`cmd/desktop` wraps `internal/app` and the embedded Vue 3 WebUI (`web/embed.go`) with native system WebView (`WebView2` / `WKWebView` / `WebKitGTK`) and system tray integration without requiring Bun.

```bash
# Run locally (uses embedded web/dist; set MIHUB_DEV_PROXY_URL=http://127.0.0.1:5173 for Vite HMR)
make dev-desktop

# Build standalone desktop binary into ./bin/mihub-desktop(.exe)
make build-desktop

# Cross-platform MyGo desktop packaging (build web/dist first!)
pnpm --dir web build
go tool mygo build -platform windows/amd64 ./cmd/desktop
# Other targets: darwin/universal, linux/amd64, linux/arm64
```

Frontend commands (from `web/`):

```bash
cd web
pnpm typecheck                             # Run tsc and vue-tsc
pnpm lint                                  # Run oxlint
pnpm test                                  # Run frontend Vitest suite
pnpm build                                 # Build frontend bundle to web/dist/
pnpm test:e2e                              # Run Playwright E2E tests
```

## Documentation

- [Pure-Go Architecture Blueprint](docs/architecture/pure-go-architecture.md)
- [Deployment Templates & Scripts](deploy/README.md)
- [Chinese README](README-zh.md)

## License

MIT License. See [LICENSE](LICENSE).
