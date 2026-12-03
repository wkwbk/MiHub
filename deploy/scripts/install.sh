#!/usr/bin/env bash
set -euo pipefail

# MiHub Master / Worker Installer & Manager (systemd)
# Global CLI command: /usr/local/bin/mihub
#
# Usage:
#   mihub                                 Open interactive menu (on TTY)
#   mihub master [options]                Install / upgrade MiHub Master (127.0.0.1:18080)
#   mihub worker [options]                Install / upgrade MiHub Worker (+ Xray, optional sing-box)
#   mihub https [options]                 Configure / update Caddy HTTPS (domain or IP shortlived)
#   mihub upgrade [master|worker|all]     Upgrade installed binary in-place (preserves DB & configs)
#   mihub status                          Show systemd status & Master login path
#   mihub logs [master|worker] [-n N]     Follow live journald logs
#   mihub reset-password [--password PW]  Reset admin password & rotate session secret
#   mihub reset-path [--path /custom]     Reset admin custom login path
#   mihub disable-2fa                     Disable TOTP 2FA in emergency
#   mihub disable-tls                     Disable native Panel HTTPS in emergency
#   mihub start|stop|restart [target]     Control systemd service(s)
#   mihub self-update                     Update /usr/local/bin/mihub
#   mihub uninstall [target] [--purge]    Remove service(s), binaries, and optionally data

CLI_BIN="/usr/local/bin/mihub"
CLI_DIR="/etc/mihub"
CLI_ENV="${CLI_DIR}/cli.env"
MASTER_BIN="/usr/local/bin/mihub-master"
WORKER_BIN="/usr/local/bin/mihub-worker"
DEFAULT_DATA_DIR="/var/lib/mihub"
CADDYFILE_PATH="${MIHUB_CADDYFILE:-/etc/caddy/Caddyfile}"
SCRIPT_VERSION="1.1.0"

_ENV_REPO="${MIHUB_REPO:-}"
_ENV_BRANCH="${MIHUB_SCRIPT_BRANCH:-}"
_ENV_VERSION="${MIHUB_VERSION:-}"
_ENV_PROXY="${MIHUB_GITHUB_PROXY-__UNSET__}"
_ENV_DATA_DIR="${MIHUB_DATA_DIR:-}"

_SAVED_REPO=""
_SAVED_BRANCH=""
_SAVED_PROXY=""
_SAVED_DATA_DIR=""
if [[ -r "$CLI_ENV" ]]; then
  _SAVED_REPO="$(sed -n -E 's/^MIHUB_REPO=//p' "$CLI_ENV" | head -n 1 | tr -d ' \r\n' || true)"
  _SAVED_BRANCH="$(sed -n -E 's/^MIHUB_SCRIPT_BRANCH=//p' "$CLI_ENV" | head -n 1 | tr -d ' \r\n' || true)"
  _SAVED_PROXY="$(sed -n -E 's/^MIHUB_GITHUB_PROXY=//p' "$CLI_ENV" | head -n 1 | tr -d ' \r\n' || true)"
  _SAVED_DATA_DIR="$(sed -n -E 's/^MIHUB_DATA_DIR=//p' "$CLI_ENV" | head -n 1 | tr -d ' \r\n' || true)"
fi

REPO="${_ENV_REPO:-${_SAVED_REPO:-wkwbk/MiHub}}"
SCRIPT_BRANCH="${_ENV_BRANCH:-${_SAVED_BRANCH:-main}}"
VERSION="${_ENV_VERSION:-latest}"
if [[ "$_ENV_PROXY" != "__UNSET__" ]]; then
  GITHUB_PROXY="$_ENV_PROXY"
else
  GITHUB_PROXY="${_SAVED_PROXY:-}"
fi
MASTER_DATA_DIR="${_ENV_DATA_DIR:-${_SAVED_DATA_DIR:-$DEFAULT_DATA_DIR}}"

TMP_DIRS=()

cleanup_tmp_dirs() {
  if [[ ${#TMP_DIRS[@]} -eq 0 ]]; then
    return
  fi
  local d
  for d in "${TMP_DIRS[@]}"; do
    [[ -n "$d" ]] && rm -rf "$d"
  done
}
trap cleanup_tmp_dirs EXIT

if [[ -t 1 && "${TERM:-}" != "dumb" ]]; then
  RED=$'\033[0;31m'
  GREEN=$'\033[0;32m'
  YELLOW=$'\033[0;33m'
  CYAN=$'\033[0;36m'
  BOLD=$'\033[1m'
  DIM=$'\033[2m'
  NC=$'\033[0m'
else
  RED=""
  GREEN=""
  YELLOW=""
  CYAN=""
  BOLD=""
  DIM=""
  NC=""
fi

log_info() {
  printf '%s[mihub]%s %s\n' "$CYAN" "$NC" "$*"
}

log_ok() {
  printf '%s[mihub]%s %s\n' "$GREEN" "$NC" "$*"
}

log_warn() {
  printf '%s[mihub] WARN:%s %s\n' "$YELLOW" "$NC" "$*"
}

log_err() {
  printf '%s[mihub] ERROR:%s %s\n' "$RED" "$NC" "$*" >&2
}

save_cli_env() {
  if [[ "$(id -u)" -ne 0 ]]; then
    return 0
  fi
  mkdir -p "$CLI_DIR"
  cat >"$CLI_ENV" <<EOF
MIHUB_REPO=${REPO}
MIHUB_SCRIPT_BRANCH=${SCRIPT_BRANCH}
MIHUB_GITHUB_PROXY=${GITHUB_PROXY}
MIHUB_DATA_DIR=${MASTER_DATA_DIR}
EOF
  chmod 0644 "$CLI_ENV"
}

resolve_master_data_dir() {
  local from_unit=""
  if [[ -r /etc/systemd/system/mihub-master.service ]]; then
    from_unit="$(sed -n -E 's/^Environment=MIHUB_DATA_DIR=//p' /etc/systemd/system/mihub-master.service | head -n 1 | tr -d ' \r\n' || true)"
  fi
  printf '%s' "${from_unit:-${MASTER_DATA_DIR:-$DEFAULT_DATA_DIR}}"
}

resolve_master_listen_addr() {
  local from_unit=""
  if [[ -r /etc/systemd/system/mihub-master.service ]]; then
    from_unit="$(sed -n -E 's/^Environment=MIHUB_LISTEN=//p' /etc/systemd/system/mihub-master.service | head -n 1 | tr -d ' \r\n' || true)"
  fi
  printf '%s' "${from_unit:-127.0.0.1:18080}"
}

usage() {
  cat <<EOF
MiHub Management CLI (v${SCRIPT_VERSION})

Usage:
  mihub                                  Open interactive menu (on TTY)
  mihub menu                             Open interactive menu
  mihub master [options]                 Install / upgrade MiHub Master
  mihub worker [options]                 Install / upgrade MiHub Worker
  mihub https [options]                  Configure / update Caddy HTTPS (domain or IP shortlived)
  mihub upgrade [master|worker|all]      Upgrade installed component(s) in-place
  mihub status                           Show service status & Master login path
  mihub logs [master|worker] [-n N]      Follow live journalctl logs
  mihub reset-password [--password PW]   Reset admin password (rotates sessions)
  mihub reset-path [--path /custom]      Reset admin login path
  mihub disable-2fa                      Disable 2FA in emergency
  mihub disable-tls                      Disable native Panel HTTPS in emergency
  mihub start|stop|restart [target]      Control systemd service(s) (master|worker|all)
  mihub self-update                      Update this script at ${CLI_BIN}
  mihub uninstall [target] [--purge]     Uninstall master|worker|all
  mihub version                          Show script version

Master options:
  --listen <addr:port>     HTTP listen address (default: 127.0.0.1:18080)
  --data-dir <dir>         SQLite & state directory (default: /var/lib/mihub)
  --domain <domain>        Auto-configure Caddy HTTPS reverse proxy for domain
  --ip-https               Auto-configure Caddy HTTPS with Let's Encrypt shortlived IP cert
  --public-ip <ip>         Public IPv4/IPv6 for --ip-https or custom cert (default: auto-detect IPv4)
  --https-port <port>      HTTPS port for --ip-https or custom cert (default: random 20000-50000, or 443 for custom cert)
  --tls-cert <path>        Use custom TLS certificate PEM file path with Caddy
  --tls-key <path>         Use custom TLS private key PEM file path with Caddy
  --skip-caddy             Skip Caddy HTTPS prompt
  --repo <owner/repo>      GitHub repository (default: ${REPO})
  --version <latest|tag>   Release tag (default: latest)
  --github-proxy <prefix>  Optional GitHub proxy URL prefix

HTTPS options (for 'mihub https'):
  --domain <domain>        Configure domain HTTPS via Caddy
  --ip-https               Configure domainless public IP HTTPS (Let's Encrypt shortlived)
  --public-ip <ip>         Public IPv4/IPv6 for --ip-https or custom cert (default: auto-detect IPv4)
  --https-port <port>      HTTPS port (default: random 20000-50000 for --ip-https, 443 for custom cert)
  --tls-cert <path>        Use custom TLS certificate PEM file path with Caddy
  --tls-key <path>         Use custom TLS private key PEM file path with Caddy
  --listen <addr:port>     Master HTTP backend address (default: auto-detect or 127.0.0.1:18080)

Worker options:
  --master <url>           Master URL (required, e.g. https://panel.example.com)
  --token <token>          Worker authentication token (required)
  --id <id>                Unique Worker ID (default: stable generated ID)
  --name <name>            Display name (default: <hostname>)
  --region <tag>           Region tag (default: AUTO)
  --public-host <host>     Public IP or domain for node links (default: auto-detect IPv4)
  --with-singbox           Install sing-box alongside xray for Hysteria2 / TUIC v5
  --skip-xray              Skip xray-core auto installation
  --dry-run                Run worker in --dry-run mode
  --repo <owner/repo>      GitHub repository (default: ${REPO})
  --version <latest|tag>   Release tag (default: latest)
  --github-proxy <prefix>  Optional GitHub proxy URL prefix
EOF
}

require_root() {
  if [[ "$(id -u)" -ne 0 ]]; then
    log_err "请使用 root 权限运行此命令（例如加上 sudo）。"
    exit 1
  fi
}

require_systemd() {
  if ! command -v systemctl >/dev/null 2>&1; then
    log_err "当前 Linux 环境未检测到 systemctl（systemd），无法托管守护进程。"
    exit 1
  fi
}

require_sha256sum() {
  if ! command -v sha256sum >/dev/null 2>&1; then
    log_err "系统缺少 sha256sum 工具，拒绝在不校验 SHA-256 的情况下安装二进制。"
    exit 1
  fi
}

detect_arch() {
  local raw
  raw="$(uname -m)"
  case "$raw" in
    x86_64|amd64)
      printf 'amd64'
      ;;
    aarch64|arm64)
      printf 'arm64'
      ;;
    *)
      log_err "Unsupported architecture: $raw (supported: x86_64/amd64, aarch64/arm64)"
      exit 1
      ;;
  esac
}

gh_url() {
  local raw="$1"
  local prefix="$GITHUB_PROXY"
  prefix="${prefix#"${prefix%%[![:space:]]*}"}"
  prefix="${prefix%"${prefix##*[![:space:]]}"}"
  if [[ -z "$prefix" ]]; then
    printf '%s' "$raw"
    return
  fi
  if [[ "${prefix: -1}" != "/" ]]; then
    prefix="${prefix}/"
  fi
  printf '%s%s' "$prefix" "$raw"
}

is_master_installed() {
  [[ -f /etc/systemd/system/mihub-master.service || -x "$MASTER_BIN" ]]
}

is_worker_installed() {
  [[ -f /etc/systemd/system/mihub-worker.service || -x "$WORKER_BIN" ]]
}

service_state_label() {
  local svc="$1"
  local bin="$2"
  if command -v systemctl >/dev/null 2>&1; then
    if systemctl is-active --quiet "${svc}.service" 2>/dev/null; then
      printf '%s运行中%s' "$GREEN" "$NC"
      return
    fi
    if [[ -f "/etc/systemd/system/${svc}.service" || -x "$bin" ]]; then
      printf '%s已停止%s' "$RED" "$NC"
      return
    fi
  fi
  printf '%s未安装%s' "$DIM" "$NC"
}

read_env_value() {
  local file="$1"
  local key="$2"
  if [[ -r "$file" ]]; then
    sed -n "s/^${key}=//p" "$file" | head -n 1 | tr -d '\r' || true
  fi
}

load_saved_worker_proxy_if_empty() {
  if [[ -z "$GITHUB_PROXY" && -r /etc/mihub-worker/worker.env ]]; then
    local wp
    wp="$(read_env_value /etc/mihub-worker/worker.env MIHUB_GITHUB_PROXY)"
    if [[ -n "$wp" ]]; then
      GITHUB_PROXY="$wp"
    fi
  fi
}

ensure_mihub_user() {
  if id -u mihub >/dev/null 2>&1; then
    return 0
  fi
  local nologin_shell="/usr/sbin/nologin"
  if [[ ! -x "$nologin_shell" ]]; then
    if [[ -x /sbin/nologin ]]; then
      nologin_shell="/sbin/nologin"
    else
      nologin_shell="/bin/false"
    fi
  fi
  if command -v useradd >/dev/null 2>&1; then
    useradd --system --no-create-home --home-dir /nonexistent --shell "$nologin_shell" mihub
  elif command -v adduser >/dev/null 2>&1; then
    adduser --system --no-create-home --disabled-login --shell "$nologin_shell" mihub
  else
    log_err "无法创建系统用户 mihub：未找到 useradd 或 adduser。"
    exit 1
  fi
  log_ok "已创建低权限系统用户: mihub (${nologin_shell})"
}

run_as_mihub() {
  if command -v sudo >/dev/null 2>&1; then
    sudo -u mihub "$@"
  elif command -v runuser >/dev/null 2>&1; then
    runuser -u mihub -- "$@"
  else
    local cmd_str
    cmd_str="$(printf '%q ' "$@")"
    su -s /bin/sh mihub -c "$cmd_str"
  fi
}

download_script_to() {
  local dest="$1"
  local tmp_dir tmp_file
  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")
  tmp_file="${tmp_dir}/install.sh"

  local branches=()
  if [[ "$SCRIPT_BRANCH" == "main" ]]; then
    branches=("main")
  else
    branches=("$SCRIPT_BRANCH" "main")
  fi

  local b raw_url dl_ok="false"
  for b in "${branches[@]}"; do
    raw_url="$(gh_url "https://raw.githubusercontent.com/${REPO}/${b}/deploy/scripts/install.sh")"
    if curl -fsSL --retry 2 --connect-timeout 10 -o "$tmp_file" "$raw_url" 2>/dev/null; then
      if grep -q "MiHub Master / Worker Installer" "$tmp_file" 2>/dev/null && bash -n "$tmp_file" >/dev/null 2>&1; then
        SCRIPT_BRANCH="$b"
        dl_ok="true"
        break
      fi
    fi
  done

  if [[ "$dl_ok" != "true" ]]; then
    return 1
  fi

  mkdir -p "$(dirname "$dest")"
  install -m 0755 "$tmp_file" "${dest}.new.$$"
  mv -f "${dest}.new.$$" "$dest"
  return 0
}

ensure_cli_installed() {
  if [[ "$(id -u)" -ne 0 ]]; then
    return 0
  fi

  local self_path="${BASH_SOURCE[0]:-}"
  if [[ -n "$self_path" && -f "$self_path" && -r "$self_path" ]]; then
    local real_self real_cli="" first_line=""
    real_self="$(readlink -f "$self_path" 2>/dev/null || printf '%s' "$self_path")"
    if [[ -e "$CLI_BIN" ]]; then
      real_cli="$(readlink -f "$CLI_BIN" 2>/dev/null || printf '%s' "$CLI_BIN")"
    fi
    if [[ "$real_self" == "$CLI_BIN" || ( -n "$real_cli" && "$real_self" == "$real_cli" ) ]]; then
      chmod 0755 "$CLI_BIN" 2>/dev/null || true
      save_cli_env
      return 0
    fi
    first_line="$(head -n 1 "$self_path" 2>/dev/null || true)"
    if [[ "$first_line" == "#!"* ]] && grep -q "MiHub Master / Worker Installer" "$self_path" 2>/dev/null; then
      install -m 0755 "$self_path" "${CLI_BIN}.new.$$"
      mv -f "${CLI_BIN}.new.$$" "$CLI_BIN"
      save_cli_env
      log_ok "已安装全局管理命令: ${BOLD}mihub${NC} (${CLI_BIN})"
      return 0
    fi
  fi

  if [[ ! -x "$CLI_BIN" ]]; then
    if download_script_to "$CLI_BIN"; then
      save_cli_env
      log_ok "已安装全局管理命令: ${BOLD}mihub${NC} (${CLI_BIN})"
    else
      log_warn "未能自动下载管理命令至 ${CLI_BIN}（可稍后运行 mihub self-update）。"
    fi
  fi
}

resolve_release_tag() {
  if [[ "$VERSION" != "latest" && -n "$VERSION" ]]; then
    printf '%s' "$VERSION"
    return
  fi

  local latest_api="https://api.github.com/repos/${REPO}/releases/latest"
  local tag=""
  tag="$(
    curl -fsSL -H "Accept: application/vnd.github+json" -H "User-Agent: mihub-installer" "$latest_api" 2>/dev/null \
      | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"[^"]+"' \
      | head -n 1 \
      | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true
  )"

  if [[ -z "$tag" ]]; then
    local effective_url
    effective_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' --max-time 10 "$(gh_url "https://github.com/${REPO}/releases/latest")" 2>/dev/null || true)"
    if [[ "$effective_url" =~ /releases/tag/([^/?#]+) ]]; then
      tag="${BASH_REMATCH[1]}"
    fi
  fi

  if [[ -z "$tag" ]]; then
    local list_api="https://api.github.com/repos/${REPO}/releases?per_page=20"
    tag="$(
      curl -fsSL -H "Accept: application/vnd.github+json" -H "User-Agent: mihub-installer" "$list_api" 2>/dev/null \
        | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"v[0-9][^"]+"' \
        | head -n 1 \
        | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true
    )"
  fi

  if [[ -z "$tag" ]]; then
    log_err "无法从 ${REPO} 获取 Release 标签。"
    log_err "请检查网络连接 / GitHub 代理配置，或通过 --version <vX.Y.Z> 显式指定版本。"
    exit 1
  fi
  printf '%s' "$tag"
}

download_and_verify() {
  local tag="$1"
  local asset_name="$2"
  local dest_path="$3"

  require_sha256sum

  local tmp_dir
  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")

  local bin_url checksum_url
  bin_url="$(gh_url "https://github.com/${REPO}/releases/download/${tag}/${asset_name}")"
  checksum_url="$(gh_url "https://github.com/${REPO}/releases/download/${tag}/checksums.txt")"

  log_info "正在下载 ${asset_name} (${tag})..."
  if ! curl -fSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/${asset_name}" "$bin_url"; then
    log_err "下载 ${asset_name} 失败: ${bin_url}"
    exit 1
  fi

  log_info "正在下载 checksums.txt 并校验 SHA-256..."
  if ! curl -fsSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/checksums.txt" "$checksum_url"; then
    log_err "下载 checksums.txt 失败，已终止安装: ${checksum_url}"
    exit 1
  fi

  local expected_line
  expected_line="$(
    awk -v name="$asset_name" '
      {
        file = $2
        sub(/^\*/, "", file)
        sub(/^.*\//, "", file)
        if (file == name && length($1) == 64) {
          print tolower($1) "  " name
          exit
        }
      }
    ' "${tmp_dir}/checksums.txt" || true
  )"
  if [[ -z "$expected_line" ]]; then
    log_err "checksums.txt 中未找到 ${asset_name} 的 SHA-256 摘要，已终止安装。"
    exit 1
  fi

  printf '%s\n' "$expected_line" >"${tmp_dir}/expected.sha256"
  if ! (cd "$tmp_dir" && sha256sum -c expected.sha256 >/dev/null 2>&1); then
    log_err "SHA-256 校验失败 (${asset_name})，拒绝安装未验证的二进制文件！"
    exit 1
  fi
  log_ok "SHA-256 校验通过: ${asset_name}"

  mkdir -p "$(dirname "$dest_path")"
  install -m 0755 "${tmp_dir}/${asset_name}" "${dest_path}.new.$$"
  mv -f "${dest_path}.new.$$" "${dest_path}"
}

detect_public_ipv4() {
  local ip=""
  local endpoint
  for endpoint in "https://api.ipify.org" "https://ifconfig.me" "https://ipv4.icanhazip.com"; do
    ip="$(curl -4fsSL --max-time 5 "$endpoint" 2>/dev/null | tr -d '[:space:]' || true)"
    if [[ "$ip" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; then
      printf '%s' "$ip"
      return
    fi
  done
  return 1
}

install_xray() {
  local arch="$1"
  local asset_dir="/usr/local/share/xray"
  mkdir -p "$asset_dir"

  local has_bin="false"
  local has_geo="false"
  if command -v xray >/dev/null 2>&1 || [[ -x /usr/local/bin/xray ]]; then
    has_bin="true"
  fi
  if [[ -s "${asset_dir}/geoip.dat" && -s "${asset_dir}/geosite.dat" ]]; then
    has_geo="true"
  fi
  if [[ "$has_bin" == "true" && "$has_geo" == "true" ]]; then
    log_info "Xray 内核与 geodata 资源已就绪，跳过安装。"
    return
  fi

  local asset=""
  case "$arch" in
    amd64) asset="Xray-linux-64.zip" ;;
    arm64) asset="Xray-linux-arm64-v8a.zip" ;;
  esac

  local tmp_dir
  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")

  require_sha256sum

  local url dgst_url
  url="$(gh_url "https://github.com/XTLS/Xray-core/releases/latest/download/${asset}")"
  dgst_url="$(gh_url "https://github.com/XTLS/Xray-core/releases/latest/download/${asset}.dgst")"
  log_info "正在下载并安装 xray-core 与 geodata (${asset})..."
  curl -fSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/${asset}" "$url"

  log_info "正在下载 ${asset}.dgst 并校验 SHA2-256..."
  if ! curl -fsSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/${asset}.dgst" "$dgst_url"; then
    log_err "下载 ${asset}.dgst 失败，已终止安装: ${dgst_url}"
    exit 1
  fi

  local expected_sha=""
  expected_sha="$(
    awk '
      BEGIN { IGNORECASE = 1 }
      /sha2?-?256/ {
        for (i = 1; i <= NF; i++) {
          gsub(/^.*=/, "", $i)
          if ($i ~ /^[0-9a-f]{64}$/) {
            print tolower($i)
            exit
          }
        }
      }
    ' "${tmp_dir}/${asset}.dgst" || true
  )"
  if [[ -z "$expected_sha" ]]; then
    log_err "${asset}.dgst 中未找到有效的 SHA2-256 摘要，已终止安装。"
    exit 1
  fi
  printf '%s  %s\n' "$expected_sha" "$asset" >"${tmp_dir}/expected.sha256"
  if ! (cd "$tmp_dir" && sha256sum -c expected.sha256 >/dev/null 2>&1); then
    log_err "SHA2-256 校验失败 (${asset})，拒绝安装未验证的 Xray 压缩包！"
    exit 1
  fi
  log_ok "SHA2-256 校验通过: ${asset}"

  if command -v unzip >/dev/null 2>&1; then
    unzip -oq "${tmp_dir}/${asset}" -d "${tmp_dir}/out"
  elif command -v python3 >/dev/null 2>&1; then
    python3 -m zipfile -e "${tmp_dir}/${asset}" "${tmp_dir}/out"
  else
    log_err "未安装 unzip 或 python3，无法解压 ${asset}。"
    exit 1
  fi

  if [[ "$has_bin" != "true" ]]; then
    local bin_src
    bin_src="$(find "${tmp_dir}/out" -type f -name 'xray' | head -n 1 || true)"
    if [[ -z "$bin_src" ]]; then
      log_err "压缩包中未找到 xray 二进制文件 (${asset})。"
      exit 1
    fi
    install -m 0755 "$bin_src" /usr/local/bin/xray
    log_ok "已安装 /usr/local/bin/xray。"
  fi

  local dat_name dat_src
  for dat_name in geoip.dat geosite.dat; do
    dat_src="$(find "${tmp_dir}/out" -type f -name "$dat_name" | head -n 1 || true)"
    if [[ -n "$dat_src" ]]; then
      install -m 0644 "$dat_src" "${asset_dir}/${dat_name}"
    fi
  done
  log_ok "已更新 geodata 资源至 ${asset_dir}。"
}

install_singbox() {
  local arch="$1"
  if command -v sing-box >/dev/null 2>&1 || [[ -x /usr/local/bin/sing-box ]]; then
    log_info "sing-box 内核已存在，跳过安装。"
    return
  fi

  local api_url="https://api.github.com/repos/SagerNet/sing-box/releases/latest"
  local dl_url=""
  local api_candidate
  for api_candidate in "$api_url" "$(gh_url "$api_url")"; do
    [[ -z "$api_candidate" ]] && continue
    dl_url="$(
      curl -fsSL -H "Accept: application/vnd.github+json" -H "User-Agent: mihub-installer" "$api_candidate" 2>/dev/null \
        | grep -oE "https://github\\.com/SagerNet/sing-box/releases/download/[^\"]+linux-${arch}\\.tar\\.gz" \
        | grep -vE 'fips|musl|legacy|with-lwip' \
        | head -n 1 || true
    )"
    if [[ -n "$dl_url" ]]; then
      break
    fi
    [[ "$api_candidate" == "$(gh_url "$api_url")" ]] && break
  done
  if [[ -z "$dl_url" ]]; then
    local effective_url="" sb_tag="" sb_ver=""
    effective_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' --max-time 10 "$(gh_url "https://github.com/SagerNet/sing-box/releases/latest")" 2>/dev/null || true)"
    if [[ "$effective_url" =~ /releases/tag/([^/?#]+) ]]; then
      sb_tag="${BASH_REMATCH[1]}"
      sb_ver="${sb_tag#v}"
      dl_url="https://github.com/SagerNet/sing-box/releases/download/${sb_tag}/sing-box-${sb_ver}-linux-${arch}.tar.gz"
    fi
  fi
  if [[ -z "$dl_url" ]]; then
    log_err "未能解析 sing-box linux-${arch}.tar.gz 下载地址。"
    exit 1
  fi

  local tmp_dir
  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")

  log_info "正在下载并安装 sing-box (${arch})..."
  curl -fSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/sing-box.tar.gz" "$(gh_url "$dl_url")"
  tar -xzf "${tmp_dir}/sing-box.tar.gz" -C "$tmp_dir"

  local bin_src
  bin_src="$(find "$tmp_dir" -type f -name 'sing-box' | head -n 1 || true)"
  if [[ -z "$bin_src" ]]; then
    log_err "压缩包中未找到 sing-box 二进制文件。"
    exit 1
  fi
  install -m 0755 "$bin_src" /usr/local/bin/sing-box
  log_ok "已安装 /usr/local/bin/sing-box。"
}

generate_random_token() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 16
  else
    head -c 16 /dev/urandom | od -An -tx1 | tr -d ' \n'
  fi
}

sanitize_id_slug() {
  local raw="${1:-}"
  printf '%s' "$raw" \
    | tr '[:upper:]' '[:lower:]' \
    | sed -E 's/[^a-z0-9-]+/-/g; s/-+/-/g; s/^-+//; s/-+$//' \
    | cut -c1-24
}

build_default_worker_id() {
  local worker_name="${1:-}"
  local host_name="${2:-}"
  local public_host="${3:-}"

  local slug
  slug="$(sanitize_id_slug "$worker_name")"
  if [[ -z "$slug" ]]; then
    slug="$(sanitize_id_slug "$host_name")"
  fi
  if [[ -z "$slug" ]]; then
    slug="node"
  fi

  local machine_id=""
  if [[ -r /etc/machine-id ]]; then
    machine_id="$(tr -d ' \r\n' </etc/machine-id 2>/dev/null || true)"
  elif [[ -r /var/lib/dbus/machine-id ]]; then
    machine_id="$(tr -d ' \r\n' </var/lib/dbus/machine-id 2>/dev/null || true)"
  fi

  local seed="${machine_id}|${public_host}|${worker_name}"
  local suffix=""
  if command -v sha256sum >/dev/null 2>&1; then
    suffix="$(printf '%s' "$seed" | sha256sum | cut -c1-6)"
  elif command -v shasum >/dev/null 2>&1; then
    suffix="$(printf '%s' "$seed" | shasum -a 256 | cut -c1-6)"
  elif command -v md5sum >/dev/null 2>&1; then
    suffix="$(printf '%s' "$seed" | md5sum | cut -c1-6)"
  else
    suffix="$(generate_random_token | cut -c1-6)"
  fi

  printf 'worker-%s-%s' "$slug" "$suffix"
}

write_worker_service_unit() {
  cat >/etc/systemd/system/mihub-worker.service <<'EOF'
[Unit]
Description=MiHub Headless Worker Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/etc/mihub-worker
EnvironmentFile=/etc/mihub-worker/worker.env
ExecStart=/usr/local/bin/mihub-worker
Restart=always
RestartSec=3
LimitNOFILE=65536
PrivateTmp=true
ProtectHome=true
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
EOF
}

write_master_service_unit() {
  local listen_addr="$1"
  local data_dir="$2"
  cat >/etc/systemd/system/mihub-master.service <<EOF
[Unit]
Description=MiHub Master Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=mihub
Group=mihub
WorkingDirectory=${data_dir}
Environment=MIHUB_LISTEN=${listen_addr}
Environment=MIHUB_DATA_DIR=${data_dir}
EnvironmentFile=-/etc/mihub/master.env
ExecStart=/usr/local/bin/mihub-master
Restart=on-failure
RestartSec=3s
TimeoutStopSec=15s
LimitNOFILE=65536

NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=${data_dir}

[Install]
WantedBy=multi-user.target
EOF
}

get_caddy_version() {
  if ! command -v caddy >/dev/null 2>&1; then
    return 0
  fi
  caddy version 2>/dev/null | awk '{print $1}' | head -n 1 || true
}

# Returns: 0 = >= v2.10 (supported), 1 = < v2.10 (too old), 2 = unknown/devel
caddy_version_supports_shortlived() {
  local ver="${1:-}"
  if [[ "$ver" =~ ^v?([0-9]+)\.([0-9]+) ]]; then
    local major=$((10#${BASH_REMATCH[1]}))
    local minor=$((10#${BASH_REMATCH[2]}))
    if (( major > 2 || (major == 2 && minor >= 10) )); then
      return 0
    fi
    return 1
  fi
  return 2
}

install_official_caddy() {
  local force_upgrade="${1:-false}"
  if [[ "$force_upgrade" != "true" ]] && command -v caddy >/dev/null 2>&1; then
    return 0
  fi
  if [[ "$force_upgrade" == "true" ]]; then
    log_info "正在从 Caddy 官方源安装/升级 Caddy..."
  else
    log_info "正在安装官方 Caddy..."
  fi
  if command -v apt-get >/dev/null 2>&1; then
    local tmp_apt
    tmp_apt="$(mktemp -d)" || return 1
    TMP_DIRS+=("$tmp_apt")
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -qq || return 1
    apt-get install -y -qq debian-keyring debian-archive-keyring apt-transport-https curl gnupg || return 1
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' -o "${tmp_apt}/caddy.gpg.key" || return 1
    gpg --dearmor --yes -o "${tmp_apt}/caddy-stable-archive-keyring.gpg" "${tmp_apt}/caddy.gpg.key" || return 1
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' -o "${tmp_apt}/caddy-stable.list" || return 1
    install -m 0644 "${tmp_apt}/caddy-stable-archive-keyring.gpg" /usr/share/keyrings/caddy-stable-archive-keyring.gpg || return 1
    install -m 0644 "${tmp_apt}/caddy-stable.list" /etc/apt/sources.list.d/caddy-stable.list || return 1
    apt-get update -qq || return 1
    apt-get install -y -qq caddy || return 1
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y 'dnf-command(copr)' || return 1
    dnf copr enable -y @caddy/caddy || return 1
    if [[ "$force_upgrade" == "true" ]]; then
      dnf upgrade -y caddy || dnf install -y caddy || return 1
    else
      dnf install -y caddy || return 1
    fi
  elif command -v yum >/dev/null 2>&1; then
    yum install -y yum-plugin-copr || return 1
    yum copr enable -y @caddy/caddy || return 1
    if [[ "$force_upgrade" == "true" ]]; then
      yum update -y caddy || yum install -y caddy || return 1
    else
      yum install -y caddy || return 1
    fi
  else
    log_err "当前系统不支持自动安装 Caddy（未找到 apt-get / dnf / yum），请手动安装官方最新 Caddy。"
    return 1
  fi
  log_ok "官方 Caddy 就绪 ($(get_caddy_version))."
}

is_ipv6_literal() {
  local raw="${1:-}"
  raw="${raw#[}"
  raw="${raw%]}"
  [[ "$raw" == *:* ]]
}

validate_public_ipv4() {
  local ip="${1:-}"
  if [[ ! "$ip" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; then
    log_err "无效的 IPv4 地址格式: ${ip}"
    return 1
  fi
  local IFS='.'
  local o1 o2 o3 o4
  read -r o1 o2 o3 o4 <<<"$ip"
  local oct
  for oct in "$o1" "$o2" "$o3" "$o4"; do
    if [[ ${#oct} -gt 1 && "${oct:0:1}" == "0" ]]; then
      log_err "无效的 IPv4 地址（不允许前导零）: ${ip}"
      return 1
    fi
    if [[ "$oct" -gt 255 ]]; then
      log_err "无效的 IPv4 地址（段值超出 0-255）: ${ip}"
      return 1
    fi
  done

  if [[ "$o1" -eq 0 || "$o1" -eq 10 || "$o1" -eq 127 || "$o1" -ge 224 ]] \
    || [[ "$o1" -eq 100 && "$o2" -ge 64 && "$o2" -le 127 ]] \
    || [[ "$o1" -eq 169 && "$o2" -eq 254 ]] \
    || [[ "$o1" -eq 172 && "$o2" -ge 16 && "$o2" -le 31 ]] \
    || [[ "$o1" -eq 192 && "$o2" -eq 168 ]] \
    || [[ "$o1" -eq 192 && "$o2" -eq 0 && ( "$o3" -eq 0 || "$o3" -eq 2 ) ]] \
    || [[ "$o1" -eq 198 && ( "$o2" -eq 18 || "$o2" -eq 19 ) ]] \
    || [[ "$o1" -eq 198 && "$o2" -eq 51 && "$o3" -eq 100 ]] \
    || [[ "$o1" -eq 203 && "$o2" -eq 0 && "$o3" -eq 113 ]]; then
    log_err "地址 ${ip} 属于私网 / NAT / 回环或保留 IP 段，无法申请 Let's Encrypt 公网 IP 证书。"
    return 1
  fi
  return 0
}

validate_public_ipv6() {
  local raw="${1:-}"
  local ip="${raw#[}"
  ip="${ip%]}"
  ip="${ip,,}"

  if [[ -z "$ip" || "$ip" != *:* ]]; then
    log_err "无效的 IPv6 地址格式: ${raw}"
    return 1
  fi
  if [[ ! "$ip" =~ ^[0-9a-f:]+$ ]]; then
    log_err "无效的 IPv6 地址格式: ${raw}"
    return 1
  fi
  if [[ "$ip" == *:::* ]]; then
    log_err "无效的 IPv6 地址格式（连续三个冒号）: ${raw}"
    return 1
  fi
  local without_first="${ip#*::}"
  if [[ "$ip" == *::* && "$without_first" == *::* ]]; then
    log_err "无效的 IPv6 地址格式（最多仅允许一处 :: 压缩）: ${raw}"
    return 1
  fi
  if [[ ( "$ip" == :* && "$ip" != ::* ) || ( "$ip" == *: && "$ip" != *:: ) ]]; then
    log_err "无效的 IPv6 地址格式: ${raw}"
    return 1
  fi

  local has_dcolon="false"
  [[ "$ip" == *::* ]] && has_dcolon="true"
  local replaced="${ip//::/:}"
  local IFS=':'
  local parts=()
  read -r -a parts <<<"$replaced"
  local count=0 part=""
  for part in "${parts[@]}"; do
    [[ -z "$part" ]] && continue
    if [[ ! "$part" =~ ^[0-9a-f]{1,4}$ ]]; then
      log_err "无效的 IPv6 分段 '${part}': ${raw}"
      return 1
    fi
    count=$((count + 1))
  done

  if [[ "$has_dcolon" == "true" ]]; then
    if [[ "$count" -gt 7 ]]; then
      log_err "无效的 IPv6 地址格式（分段数量过多）: ${raw}"
      return 1
    fi
  elif [[ "$count" -ne 8 ]]; then
    log_err "无效的 IPv6 地址格式（完整 IPv6 须为 8 段）: ${raw}"
    return 1
  fi

  if [[ "$ip" == "::" || "$ip" == "::1" || "$ip" =~ ^(0{1,4}:){7}0{0,3}[01]$ ]]; then
    log_err "不能使用未指定/回环 IPv6 地址 (${raw})：仅公网 IP 可申请证书。"
    return 1
  fi
  if [[ "$ip" == "::ffff:"* ]]; then
    log_err "请直接输入原生公网 IPv4 或 IPv6，而非 IPv4 映射地址 (${raw})。"
    return 1
  fi

  local first="${parts[0]:-}"
  if [[ -z "$first" ]]; then
    log_err "地址 ${raw} 不属于公网单播 IPv6 段 (2000::/3)，无法申请证书。"
    return 1
  fi
  while [[ ${#first} -lt 4 ]]; do
    first="0${first}"
  done
  local first_byte="${first:0:2}"
  if [[ "$first" =~ ^fe[89ab] ]]; then
    log_err "不能使用链路本地 IPv6 地址 fe80::/10 (${raw})：仅公网 IP 可申请证书。"
    return 1
  fi
  if [[ "$first_byte" == fc* || "$first_byte" == fd* ]]; then
    log_err "不能使用内网 ULA IPv6 地址 fc00::/7 (${raw})：仅公网 IP 可申请证书。"
    return 1
  fi
  if [[ "$first_byte" == ff* ]]; then
    log_err "不能使用组播 IPv6 地址 ff00::/8 (${raw})。"
    return 1
  fi
  if [[ "$ip" =~ ^2001:0{0,3}db8(:|$) ]]; then
    log_err "不能使用文档保留 IPv6 地址 2001:db8::/32 (${raw})。"
    return 1
  fi
  local first_nibble="${first:0:1}"
  if [[ "$first_nibble" != "2" && "$first_nibble" != "3" ]]; then
    log_err "地址 ${raw} 不属于全球单播公网 IPv6 段 (2000::/3)，无法申请证书。"
    return 1
  fi
  return 0
}

validate_public_ip() {
  local raw="${1:-}"
  raw="${raw#"${raw%%[![:space:]]*}"}"
  raw="${raw%"${raw##*[![:space:]]}"}"
  raw="${raw#[}"
  raw="${raw%]}"
  if [[ -z "$raw" ]]; then
    log_err "公网 IP 不能为空。"
    return 1
  fi
  if is_ipv6_literal "$raw"; then
    validate_public_ipv6 "$raw"
  else
    validate_public_ipv4 "$raw"
  fi
}

is_tcp_port_in_use() {
  local port="$1"
  if command -v ss >/dev/null 2>&1; then
    ss -tlnH 2>/dev/null | awk -v p=":${port}$" '$4 ~ p { found=1; exit } END { exit (found ? 0 : 1) }'
    return $?
  elif command -v netstat >/dev/null 2>&1; then
    netstat -tln 2>/dev/null | awk -v p=":${port}$" 'NR>2 && $4 ~ p { found=1; exit } END { exit (found ? 0 : 1) }'
    return $?
  fi
  return 1
}

generate_random_https_port() {
  local tries=0
  local port=0
  local rand16=0
  while [[ "$tries" -lt 20 ]]; do
    rand16=""
    if [[ -r /dev/urandom ]] && command -v od >/dev/null 2>&1; then
      rand16="$(od -An -N2 -tu2 /dev/urandom 2>/dev/null | tr -d '[:space:]' || true)"
    fi
    if [[ -z "$rand16" || ! "$rand16" =~ ^[0-9]+$ ]]; then
      rand16="$RANDOM"
    fi
    port=$((20000 + (rand16 % 30001)))
    if ! is_tcp_port_in_use "$port"; then
      printf '%s' "$port"
      return 0
    fi
    tries=$((tries + 1))
  done
  printf '%s' "$port"
}

validate_https_port() {
  local port="${1:-}"
  if [[ ! "$port" =~ ^[1-9][0-9]*$ ]]; then
    log_err "无效的端口号: ${port}（请输入 1-65535 整数，不能有前导零）"
    return 1
  fi
  if (( port < 1 || port > 65535 )); then
    log_err "端口号超出范围 (1-65535): ${port}"
    return 1
  fi
  if (( port == 80 )); then
    log_err "80 端口保留用于 Let's Encrypt HTTP-01 验证与自动续签，不能作为 HTTPS 监听端口。"
    return 1
  fi
  return 0
}

find_non_caddy_port_listeners() {
  local port="$1"
  local matches=""
  if command -v ss >/dev/null 2>&1; then
    matches="$(
      ss -tlnpH 2>/dev/null | awk -v p=":${port}$" '
        $4 ~ p && tolower($0) !~ /caddy/ { print }
      ' || true
    )"
  elif command -v netstat >/dev/null 2>&1; then
    matches="$(
      netstat -tlnp 2>/dev/null | awk -v p=":${port}$" '
        NR>2 && $4 ~ p && tolower($0) !~ /caddy/ { print }
      ' || true
    )"
  elif command -v lsof >/dev/null 2>&1; then
    matches="$(
      lsof -nP -iTCP:"${port}" -sTCP:LISTEN 2>/dev/null | awk '
        NR>1 && tolower($1) !~ /caddy/ { print }
      ' || true
    )"
  fi
  if [[ -n "$matches" ]]; then
    printf '%s\n' "$matches"
    return 0
  fi
  return 1
}

check_port_80_conflict() {
  local conflicts=""
  conflicts="$(find_non_caddy_port_listeners 80 || true)"
  if [[ -z "$conflicts" ]]; then
    return 0
  fi

  log_warn "检测到 80/tcp 端口当前被其他进程占用（非 Caddy）："
  printf '%s\n' "$conflicts" >&2
  log_warn "使用非 443 端口申请/续期公网 IP 证书时，Let's Encrypt 必须通过 80 端口完成 HTTP-01 验证。"
  log_warn "请先释放 80/tcp（停用 Nginx/Apache 等占用进程，或改用 443 端口），否则签发与自动续期将失败。"
  if [[ -t 0 && -t 1 ]]; then
    if ! prompt_confirm "80 端口存在占用冲突，是否仍强制继续写入配置？" "n"; then
      log_info "已取消配置（未修改 ${CADDYFILE_PATH}）。"
      return 1
    fi
  fi
  return 0
}

read_managed_caddy_origin() {
  local caddyfile="${1:-$CADDYFILE_PATH}"
  local raw=""
  if [[ -r "$caddyfile" ]]; then
    raw="$(awk '
      /^# BEGIN MIHUB MANAGED BLOCK$/ { getline; gsub(/\{.*$/, ""); gsub(/^[[:space:]]+|[[:space:]]+$/, ""); print; exit }
    ' "$caddyfile" 2>/dev/null || true)"
  fi
  if [[ -z "$raw" ]]; then
    return 0
  fi
  if [[ "$raw" == https://* || "$raw" == http://* ]]; then
    printf '%s' "$raw"
  else
    printf 'https://%s' "$raw"
  fi
}

restore_caddyfile_backup() {
  local had_existing="$1"
  local backup_file="$2"
  local caddyfile="$3"
  if [[ "$had_existing" == "true" && -f "$backup_file" ]]; then
    cp -a "$backup_file" "$caddyfile"
  else
    rm -f "$caddyfile"
  fi
}

apply_caddy_managed_block() {
  local block_body="$1"
  local mode="${2:-domain}"
  local caddyfile="$CADDYFILE_PATH"

  mkdir -p "$(dirname "$caddyfile")"

  local work_dir backup_file had_existing="false"
  work_dir="$(mktemp -d)"
  TMP_DIRS+=("$work_dir")
  backup_file="${work_dir}/Caddyfile.bak"

  if [[ -f "$caddyfile" ]]; then
    cp -a "$caddyfile" "$backup_file"
    had_existing="true"
    awk '
      /^# BEGIN MIHUB MANAGED BLOCK$/ { skip=1; next }
      /^# END MIHUB MANAGED BLOCK$/ { skip=0; next }
      !skip { print }
    ' "$caddyfile" >"${work_dir}/stripped"
    awk '
      { lines[NR] = $0 }
      END {
        last = NR
        while (last > 0 && lines[last] ~ /^[[:space:]]*$/) {
          last--
        }
        for (i = 1; i <= last; i++) {
          print lines[i]
        }
      }
    ' "${work_dir}/stripped" >"${work_dir}/candidate"
  else
    : >"${work_dir}/candidate"
  fi

  if [[ -s "${work_dir}/candidate" ]]; then
    printf '\n' >>"${work_dir}/candidate"
  fi
  cat >>"${work_dir}/candidate" <<EOF
# BEGIN MIHUB MANAGED BLOCK
${block_body}
# END MIHUB MANAGED BLOCK
EOF

  cp -f "${work_dir}/candidate" "$caddyfile"
  chmod 0644 "$caddyfile"

  if ! command -v caddy >/dev/null 2>&1; then
    restore_caddyfile_backup "$had_existing" "$backup_file" "$caddyfile"
    log_err "未找到 caddy 可执行文件，已回滚 ${caddyfile}。"
    return 1
  fi

  local validate_out=""
  if ! validate_out="$(caddy validate --config "$caddyfile" 2>&1)"; then
    restore_caddyfile_backup "$had_existing" "$backup_file" "$caddyfile"
    log_err "Caddy 配置校验失败，已安全回滚 ${caddyfile}（原有配置未受损坏）。"
    if [[ "$mode" == "ip-shortlived" ]] && printf '%s' "$validate_out" | grep -qiE 'profile|shortlived|disable_tlsalpn_challenge|unrecognized'; then
      log_err "当前 Caddy 版本 ($(get_caddy_version)) 过低，不支持 Let's Encrypt \"profile shortlived\"（需 Caddy v2.10+）。"
      log_err "请从官方源升级 Caddy (https://caddyserver.com/docs/install) 后重新运行: mihub https"
    fi
    printf '%s\n' "$validate_out" >&2
    return 1
  fi

  if ! systemctl enable --now caddy.service; then
    restore_caddyfile_backup "$had_existing" "$backup_file" "$caddyfile"
    log_err "启用 caddy.service 失败，已回滚 ${caddyfile}，请执行 systemctl status caddy.service 排查。"
    return 1
  fi
  if ! (systemctl reload caddy.service || systemctl restart caddy.service); then
    restore_caddyfile_backup "$had_existing" "$backup_file" "$caddyfile"
    if [[ "$had_existing" == "true" ]]; then
      systemctl reload caddy.service >/dev/null 2>&1 || true
    fi
    log_err "Caddy 服务重载/启动失败，已回滚 ${caddyfile}，请执行 journalctl -u caddy.service -n 30 --no-pager 排查。"
    return 1
  fi
}

configure_caddy_site() {
  local domain="$1"
  local listen_addr="$2"
  local login_path="${3:-}"

  if [[ ! "$domain" =~ ^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$ ]]; then
    log_err "无效的域名格式: ${domain}"
    return 1
  fi

  install_official_caddy || return 1

  local block
  block="$(cat <<EOF
${domain} {
    encode zstd gzip
    reverse_proxy ${listen_addr} {
        header_up X-Forwarded-Proto {scheme}
        header_up X-Forwarded-Host {host}
    }
}
EOF
)"

  apply_caddy_managed_block "$block" "domain" || return 1
  log_ok "Caddy 已配置并重载 HTTPS 反代: https://${domain} -> http://${listen_addr}"
  if [[ -n "$login_path" ]]; then
    log_ok "公网登录地址: ${BOLD}https://${domain}${login_path}${NC}"
  fi
}

configure_caddy_ip_https() {
  local raw_ip="$1"
  local port="$2"
  local listen_addr="$3"
  local login_path="${4:-}"

  validate_public_ip "$raw_ip" || return 1
  local clean_ip="${raw_ip#"${raw_ip%%[![:space:]]*}"}"
  clean_ip="${clean_ip%"${clean_ip##*[![:space:]]}"}"
  clean_ip="${clean_ip#[}"
  clean_ip="${clean_ip%]}"

  validate_https_port "$port" || return 1

  if [[ "$port" != "443" ]]; then
    check_port_80_conflict || return 1
  fi

  local port_conflicts=""
  port_conflicts="$(find_non_caddy_port_listeners "$port" || true)"
  if [[ -n "$port_conflicts" ]]; then
    log_warn "检测到目标 HTTPS 端口 ${port}/tcp 当前被其他进程占用："
    printf '%s\n' "$port_conflicts" >&2
    if [[ -t 0 && -t 1 ]]; then
      if ! prompt_confirm "目标端口 ${port}/tcp 存在占用冲突，是否仍继续配置？" "n"; then
        log_info "已取消配置（未修改 ${CADDYFILE_PATH}）。"
        return 1
      fi
    fi
  fi

  install_official_caddy || return 1

  local caddy_ver=""
  caddy_ver="$(get_caddy_version)"
  local ver_rc=0
  caddy_version_supports_shortlived "$caddy_ver" || ver_rc=$?
  if [[ "$ver_rc" -eq 1 ]]; then
    log_warn "当前 Caddy 版本 (${caddy_ver}) 低于 v2.10，Let's Encrypt IP 证书 (shortlived) 可能不被支持，尝试从官方源升级..."
    install_official_caddy "true" || log_warn "自动升级 Caddy 未成功，将继续通过 caddy validate 校验实际支持情况。"
    caddy_ver="$(get_caddy_version)"
  fi
  if [[ -n "$caddy_ver" ]]; then
    log_info "检测到 Caddy 版本: ${caddy_ver}"
  fi

  local host_addr="$clean_ip"
  if is_ipv6_literal "$clean_ip"; then
    host_addr="[${clean_ip}]"
  fi

  local site_origin block
  if [[ "$port" == "443" ]]; then
    site_origin="https://${host_addr}"
    block="$(cat <<EOF
${site_origin} {
    tls {
        issuer acme {
            profile shortlived
        }
    }
    reverse_proxy ${listen_addr}
}
EOF
)"
  else
    site_origin="https://${host_addr}:${port}"
    block="$(cat <<EOF
${site_origin} {
    tls {
        issuer acme {
            profile shortlived
            disable_tlsalpn_challenge
        }
    }
    reverse_proxy ${listen_addr}
}
EOF
)"
  fi

  apply_caddy_managed_block "$block" "ip-shortlived" || return 1

  if [[ -z "$login_path" ]]; then
    login_path="$(read_master_login_path "$(resolve_master_data_dir)")"
  fi

  log_ok "Caddy 已配置并重载公网 IP 自动 HTTPS: ${site_origin} -> http://${listen_addr}"
  printf '\n%s====================================================%s\n' "$GREEN" "$NC"
  printf '  %s完整面板访问地址:%s %s%s%s\n' "$BOLD" "$NC" "${BOLD}${CYAN}" "${site_origin}${login_path}" "${NC}"
  printf '%s----------------------------------------------------%s\n' "$DIM" "$NC"
  printf '  %s重要运维提示:%s\n' "$YELLOW" "$NC"
  printf '  1) 防火墙/安全组需放行 %s80/tcp%s（供自动续签 HTTP-01 验证）与所选 HTTPS 端口 %s%s/tcp%s。\n' \
    "$BOLD" "$NC" "$BOLD" "$port" "$NC"
  printf '  2) 公网 IP 证书（shortlived）有效期约 %s6.6 天%s，由 Caddy 自动续期；\n' "$BOLD" "$NC"
  printf '     %s请勿删除 /var/lib/caddy%s，以免触发 Let'\''s Encrypt 7 天 5 张签发限频。\n' "$BOLD" "$NC"
  printf '%s====================================================%s\n\n' "$GREEN" "$NC"
}

configure_caddy_custom_cert() {
  local raw_host="$1"
  local port="${2:-443}"
  local cert_file="$3"
  local key_file="$4"
  local listen_addr="$5"
  local login_path="${6:-}"

  raw_host="${raw_host#"${raw_host%%[![:space:]]*}"}"
  raw_host="${raw_host%"${raw_host##*[![:space:]]}"}"
  cert_file="${cert_file#"${cert_file%%[![:space:]]*}"}"
  cert_file="${cert_file%"${cert_file##*[![:space:]]}"}"
  key_file="${key_file#"${key_file%%[![:space:]]*}"}"
  key_file="${key_file%"${key_file##*[![:space:]]}"}"

  if [[ -z "$raw_host" ]]; then
    log_err "请提供自定义证书对应的域名或 IP。"
    return 1
  fi
  if [[ "$cert_file" == *$'\n'* || "$cert_file" == *'"'* || "$key_file" == *$'\n'* || "$key_file" == *'"'* ]]; then
    log_err "证书或私钥路径包含非法字符。"
    return 1
  fi
  if [[ ! -f "$cert_file" || ! -s "$cert_file" ]]; then
    log_err "证书文件不存在或为空: ${cert_file}"
    return 1
  fi
  if [[ ! -f "$key_file" || ! -s "$key_file" ]]; then
    log_err "私钥文件不存在或为空: ${key_file}"
    return 1
  fi

  local clean_host="${raw_host#[}"
  clean_host="${clean_host%]}"
  if ! is_ipv6_literal "$clean_host" \
    && [[ ! "$clean_host" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] \
    && [[ ! "$clean_host" =~ ^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$ ]]; then
    log_err "无效的域名或 IP 格式: ${raw_host}"
    return 1
  fi

  validate_https_port "$port" || return 1
  install_official_caddy || return 1

  if id -u caddy >/dev/null 2>&1; then
    if ! su -s /bin/sh caddy -c 'test -r "$1" && test -r "$2"' -- sh "$cert_file" "$key_file" 2>/dev/null; then
      log_warn "检测到 caddy 系统用户可能无权读取证书或私钥（例如文件位于 /root 下或权限为 0600 root:root）。"
      log_warn "如后续重载失败，建议将证书复制到 /etc/mihub/certs/ 并授予 caddy 读权限（如 chown root:caddy && chmod 0640）。"
    fi
  fi

  local host_addr="$clean_host"
  if is_ipv6_literal "$clean_host"; then
    host_addr="[${clean_host}]"
  fi
  local site_origin="https://${host_addr}"
  if [[ "$port" != "443" ]]; then
    site_origin="https://${host_addr}:${port}"
  fi

  local block
  block="$(cat <<EOF
${site_origin} {
    tls "${cert_file}" "${key_file}"
    encode zstd gzip
    reverse_proxy ${listen_addr} {
        header_up X-Forwarded-Proto {scheme}
        header_up X-Forwarded-Host {host}
    }
}
EOF
)"

  apply_caddy_managed_block "$block" "custom-cert" || return 1

  if [[ -z "$login_path" ]]; then
    login_path="$(read_master_login_path "$(resolve_master_data_dir)")"
  fi

  log_ok "Caddy 已配置并重载自定义证书 HTTPS 反代: ${site_origin} -> http://${listen_addr}"
  log_info "  证书路径: ${cert_file}"
  log_info "  私钥路径: ${key_file}"
  if [[ -n "$login_path" ]]; then
    log_ok "公网登录地址: ${BOLD}${site_origin}${login_path}${NC}"
  fi
}

read_master_login_path() {
  local data_dir="$1"
  local lp=""
  if [[ -x "$MASTER_BIN" && -f "${data_dir}/mihub.db" ]]; then
    if id -u mihub >/dev/null 2>&1; then
      lp="$(run_as_mihub "$MASTER_BIN" info --data-dir "$data_dir" 2>/dev/null \
        | sed -n -E 's/^Login Path[[:space:]]*:[[:space:]]*//p' \
        | head -n 1 | tr -d ' \r\n' || true)"
    else
      lp="$("$MASTER_BIN" info --data-dir "$data_dir" 2>/dev/null \
        | sed -n -E 's/^Login Path[[:space:]]*:[[:space:]]*//p' \
        | head -n 1 | tr -d ' \r\n' || true)"
    fi
  fi
  printf '%s' "${lp:-/login}"
}

print_access_hints() {
  local listen_addr="$1"
  local login_path="$2"
  local vps_ip=""
  vps_ip="$(detect_public_ipv4 2>/dev/null || true)"
  vps_ip="${vps_ip:-<VPS_IP>}"

  printf '\n%s--- 外部安全接入方式（任选其一）---%s\n' "$BOLD" "$NC"
  printf '  1) Caddyfile 反代片段:\n'
  printf '     %sexample.com {%s\n' "$DIM" "$NC"
  printf '     %s    reverse_proxy %s%s\n' "$DIM" "$listen_addr" "$NC"
  printf '     %s}%s\n' "$DIM" "$NC"
  printf '  2) Cloudflare Tunnel 映射目标:\n'
  printf '     http://%s\n' "$listen_addr"
  printf '  3) SSH 隧道本地直连:\n'
  printf '     ssh -L 18080:%s root@%s\n' "$listen_addr" "$vps_ip"
  printf '     然后浏览器访问: http://%s%s\n\n' "$listen_addr" "$login_path"
}

wizard_configure_https() {
  local listen_addr="${1:-127.0.0.1:18080}"
  local login_path="${2:-/login}"

  local current_origin=""
  current_origin="$(read_managed_caddy_origin)"

  printf '\n%s--- 配置外部 HTTPS 反代（mihub-master 仍仅监听 %s）---%s\n' "$BOLD" "$listen_addr" "$NC"
  if [[ -n "$current_origin" ]]; then
    printf '  当前已配置反代: %s%s%s（本次操作仅修改 Caddyfile，不会改动 %s/mihub.db）\n' \
      "$CYAN" "$current_origin" "$NC" "$(resolve_master_data_dir)"
  fi
  printf '  %s1.%s 绑定域名自动 HTTPS（Caddy 标准 443 签发）\n' "$GREEN" "$NC"
  printf '  %s2.%s 无域名自动申请公网 IP 证书（Let'\''s Encrypt shortlived 6.6 天短期证书，Caddy 自动续期）\n' "$GREEN" "$NC"
  printf '  %s3.%s 使用已有自定义证书路径（手动指定 fullchain / privkey PEM 文件）\n' "$GREEN" "$NC"
  printf '  %s4.%s 跳过（保持纯本地 %s，查看 Caddy / Cloudflare Tunnel / SSH 隧道方式）\n' "$DIM" "$NC" "$listen_addr"

  local choice=""
  read -r -p "请选择 HTTPS 配置方式 [1-4, 默认 4]: " choice || true
  case "${choice:-4}" in
    1)
      local domain=""
      read -r -p "请输入已解析至本机公网 IP 的域名（例如 panel.example.com，留空取消）: " domain || true
      domain="${domain#"${domain%%[![:space:]]*}"}"
      domain="${domain%"${domain##*[![:space:]]}"}"
      if [[ -z "$domain" ]]; then
        log_warn "未输入域名，已跳过 Caddy 配置。"
        return 1
      fi
      configure_caddy_site "$domain" "$listen_addr" "$login_path"
      ;;
    2)
      log_info "说明：仅真实公网 IPv4 / IPv6 可向 Let's Encrypt 申请证书，NAT / 内网 IP 不适用。"
      local detected_ip="" ip=""
      detected_ip="$(detect_public_ipv4 2>/dev/null || true)"
      if [[ -n "$detected_ip" ]] && ! validate_public_ip "$detected_ip" >/dev/null 2>&1; then
        detected_ip=""
      fi
      while true; do
        ip="$(prompt_with_default "请输入服务器公网 IPv4 或 IPv6（输入 q 取消）" "$detected_ip")"
        ip="${ip#"${ip%%[![:space:]]*}"}"
        ip="${ip%"${ip##*[![:space:]]}"}"
        if [[ "$ip" == "q" || "$ip" == "Q" || -z "$ip" ]]; then
          log_info "已取消公网 IP HTTPS 配置。"
          return 1
        fi
        if validate_public_ip "$ip"; then
          ip="${ip#[}"
          ip="${ip%]}"
          break
        fi
      done

      local default_port port=""
      default_port="$(generate_random_https_port)"
      log_info "默认生成高位随机 HTTPS 端口 ${default_port}（避开同机 Xray/Reality 的 443 端口冲突；也可手动输入 443 或其他端口）。"
      while true; do
        port="$(prompt_with_default "请输入 HTTPS 监听端口（输入 q 取消）" "$default_port")"
        port="${port#"${port%%[![:space:]]*}"}"
        port="${port%"${port##*[![:space:]]}"}"
        if [[ "$port" == "q" || "$port" == "Q" ]]; then
          log_info "已取消公网 IP HTTPS 配置。"
          return 1
        fi
        if validate_https_port "$port"; then
          break
        fi
      done

      configure_caddy_ip_https "$ip" "$port" "$listen_addr" "$login_path"
      ;;
    3)
      local custom_host="" detected_host="" custom_port="443" custom_cert="" custom_key=""
      detected_host="$(detect_public_ipv4 2>/dev/null || true)"
      custom_host="$(prompt_with_default "请输入证书绑定的域名或公网 IP（输入 q 取消）" "$detected_host")"
      custom_host="${custom_host#"${custom_host%%[![:space:]]*}"}"
      custom_host="${custom_host%"${custom_host##*[![:space:]]}"}"
      if [[ "$custom_host" == "q" || "$custom_host" == "Q" || -z "$custom_host" ]]; then
        log_info "已取消自定义证书配置。"
        return 1
      fi
      custom_port="$(prompt_with_default "请输入 HTTPS 监听端口" "443")"
      read -r -p "请输入证书文件路径 (如 /etc/ssl/certs/fullchain.pem): " custom_cert || true
      read -r -p "请输入私钥文件路径 (如 /etc/ssl/private/privkey.pem): " custom_key || true
      if [[ -z "${custom_cert// }" || -z "${custom_key// }" ]]; then
        log_warn "证书或私钥路径为空，已取消配置。"
        return 1
      fi
      configure_caddy_custom_cert "$custom_host" "$custom_port" "$custom_cert" "$custom_key" "$listen_addr" "$login_path"
      ;;
    4|"")
      print_access_hints "$listen_addr" "$login_path"
      ;;
    *)
      log_warn "无效选择 (${choice})，保持纯本地监听 ${listen_addr}。"
      print_access_hints "$listen_addr" "$login_path"
      ;;
  esac
}

cmd_https() {
  require_root
  require_systemd

  local listen_addr=""
  local domain=""
  local ip_https="false"
  local ip_https_explicit="false"
  local public_ip=""
  local https_port=""
  local tls_cert=""
  local tls_key=""

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --domain)
        domain="${2:-}"; shift 2 ;;
      --ip-https)
        ip_https="true"; ip_https_explicit="true"; shift ;;
      --public-ip)
        public_ip="${2:-}"; shift 2 ;;
      --https-port)
        https_port="${2:-}"; shift 2 ;;
      --tls-cert)
        tls_cert="${2:-}"; shift 2 ;;
      --tls-key)
        tls_key="${2:-}"; shift 2 ;;
      --listen)
        listen_addr="${2:-}"; shift 2 ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        log_err "Unknown https option: $1"; usage; exit 1 ;;
    esac
  done

  if [[ ( -n "$tls_cert" && -z "$tls_key" ) || ( -z "$tls_cert" && -n "$tls_key" ) ]]; then
    log_err "--tls-cert 与 --tls-key 必须同时提供。"
    exit 1
  fi
  if [[ -n "$tls_cert" && "$ip_https_explicit" == "true" ]]; then
    log_err "--tls-cert / --tls-key 不能与 --ip-https 同时指定。"
    exit 1
  fi
  if [[ -n "$domain" && "$ip_https_explicit" == "true" ]]; then
    log_err "--domain 与 --ip-https 不能同时指定。"
    exit 1
  fi
  if [[ -n "$domain" && -n "$public_ip" ]]; then
    log_err "--domain 与 --public-ip 不能同时指定。"
    exit 1
  fi
  if [[ -z "$tls_cert" && -n "$public_ip" ]]; then
    ip_https="true"
  fi

  if [[ -z "$listen_addr" ]]; then
    listen_addr="$(resolve_master_listen_addr)"
  fi

  local data_dir login_path
  data_dir="$(resolve_master_data_dir)"
  login_path="$(read_master_login_path "$data_dir")"

  if [[ -n "$tls_cert" ]]; then
    local custom_host="${domain:-$public_ip}"
    if [[ -z "$custom_host" ]]; then
      if [[ -t 0 && -t 1 ]]; then
        custom_host="$(prompt_with_default "请输入证书绑定的域名或 IP" "$(detect_public_ipv4 2>/dev/null || true)")"
      else
        log_err "使用 --tls-cert / --tls-key 时请配合 --domain <domain> 或 --public-ip <ip> 指定访问主机。"
        exit 1
      fi
    fi
    configure_caddy_custom_cert "$custom_host" "${https_port:-443}" "$tls_cert" "$tls_key" "$listen_addr" "$login_path"
  elif [[ -n "$domain" ]]; then
    configure_caddy_site "$domain" "$listen_addr" "$login_path"
  elif [[ "$ip_https" == "true" ]]; then
    if [[ -z "$public_ip" ]]; then
      log_info "正在自动探测公网 IPv4..."
      public_ip="$(detect_public_ipv4 2>/dev/null || true)"
      if [[ -z "$public_ip" ]]; then
        log_err "自动探测公网 IP 失败，请通过 --public-ip <ip> 显式指定。"
        exit 1
      fi
    fi
    if [[ -z "$https_port" ]]; then
      https_port="$(generate_random_https_port)"
    fi
    configure_caddy_ip_https "$public_ip" "$https_port" "$listen_addr" "$login_path"
  elif [[ -t 0 && -t 1 ]]; then
    wizard_configure_https "$listen_addr" "$login_path"
  else
    log_err "非交互终端运行 mihub https 需提供 --domain <domain>、--ip-https 或 --tls-cert/--tls-key。"
    exit 1
  fi
}

cmd_master() {
  require_root
  require_systemd

  local listen_addr=""
  local data_dir="$MASTER_DATA_DIR"
  local domain=""
  local ip_https="false"
  local ip_https_explicit="false"
  local public_ip=""
  local https_port=""
  local tls_cert=""
  local tls_key=""
  local skip_caddy="false"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --listen)
        listen_addr="${2:-}"; shift 2 ;;
      --data-dir)
        data_dir="${2:-}"; shift 2 ;;
      --domain)
        domain="${2:-}"; shift 2 ;;
      --ip-https)
        ip_https="true"; ip_https_explicit="true"; shift ;;
      --public-ip)
        public_ip="${2:-}"; shift 2 ;;
      --https-port)
        https_port="${2:-}"; shift 2 ;;
      --tls-cert)
        tls_cert="${2:-}"; shift 2 ;;
      --tls-key)
        tls_key="${2:-}"; shift 2 ;;
      --skip-caddy)
        skip_caddy="true"; shift ;;
      --repo)
        REPO="${2:-}"; shift 2 ;;
      --version)
        VERSION="${2:-}"; shift 2 ;;
      --github-proxy)
        GITHUB_PROXY="${2:-}"; shift 2 ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        log_err "Unknown master option: $1"; usage; exit 1 ;;
    esac
  done

  if [[ ( -n "$tls_cert" && -z "$tls_key" ) || ( -z "$tls_cert" && -n "$tls_key" ) ]]; then
    log_err "--tls-cert 与 --tls-key 必须同时提供。"
    exit 1
  fi
  if [[ -n "$tls_cert" && "$ip_https_explicit" == "true" ]]; then
    log_err "--tls-cert / --tls-key 不能与 --ip-https 同时指定。"
    exit 1
  fi
  if [[ -n "$domain" && "$ip_https_explicit" == "true" ]]; then
    log_err "--domain 与 --ip-https 不能同时指定。"
    exit 1
  fi
  if [[ -n "$domain" && -n "$public_ip" ]]; then
    log_err "--domain 与 --public-ip 不能同时指定。"
    exit 1
  fi
  if [[ -z "$tls_cert" && -n "$public_ip" ]]; then
    ip_https="true"
  fi

  if [[ -z "$listen_addr" ]]; then
    listen_addr="$(resolve_master_listen_addr)"
  fi

  MASTER_DATA_DIR="$data_dir"

  local master_was_active="false"
  if systemctl is-active --quiet mihub-master.service 2>/dev/null; then
    master_was_active="true"
  fi

  local arch tag
  arch="$(detect_arch)"
  tag="$(resolve_release_tag)"

  ensure_mihub_user
  mkdir -p "$data_dir"
  chown -R mihub:mihub "$data_dir"
  chmod 0700 "$data_dir"

  download_and_verify "$tag" "mihub-master-linux-${arch}" "$MASTER_BIN"

  local already_initialized="false"
  if [[ -f "${data_dir}/mihub.db" ]]; then
    if run_as_mihub "$MASTER_BIN" info --data-dir "$data_dir" 2>/dev/null | grep -qE '^Password Set[[:space:]]*:[[:space:]]*yes$'; then
      already_initialized="true"
    fi
  fi

  if [[ "$already_initialized" != "true" ]]; then
    log_info "首次安装：正在以 mihub 用户初始化数据库并生成随机安全凭据..."
    run_as_mihub "$MASTER_BIN" init --data-dir "$data_dir"
  else
    log_info "检测到已有数据库 ${data_dir}/mihub.db，跳过 init 并完整保留原凭据与数据（无损升级）。"
  fi

  write_master_service_unit "$listen_addr" "$data_dir"

  systemctl daemon-reload
  systemctl enable mihub-master.service
  systemctl restart mihub-master.service
  ensure_cli_installed

  local login_path
  login_path="$(read_master_login_path "$data_dir")"

  log_ok "MiHub Master 已启动！"
  log_info "  运行版本   : ${tag}"
  log_info "  本机监听   : http://${listen_addr}"
  log_info "  数据目录   : ${data_dir} (owner=mihub, mode=0700)"
  log_info "  登录路径   : ${login_path}"
  log_info "  常用命令   : mihub（菜单） | mihub https | mihub status | mihub logs master"

  local existing_origin=""
  existing_origin="$(read_managed_caddy_origin)"

  if [[ -n "$tls_cert" ]]; then
    local custom_host="${domain:-$public_ip}"
    if [[ -z "$custom_host" ]]; then
      if [[ -t 0 && -t 1 ]]; then
        custom_host="$(prompt_with_default "请输入证书绑定的域名或 IP" "$(detect_public_ipv4 2>/dev/null || true)")"
      else
        log_err "使用 --tls-cert / --tls-key 时请配合 --domain <domain> 或 --public-ip <ip> 指定访问主机。"
        exit 1
      fi
    fi
    configure_caddy_custom_cert "$custom_host" "${https_port:-443}" "$tls_cert" "$tls_key" "$listen_addr" "$login_path"
  elif [[ -n "${domain// }" ]]; then
    configure_caddy_site "$domain" "$listen_addr" "$login_path"
  elif [[ "$ip_https" == "true" ]]; then
    if [[ -z "$public_ip" ]]; then
      log_info "正在自动探测公网 IPv4..."
      public_ip="$(detect_public_ipv4 2>/dev/null || true)"
      if [[ -z "$public_ip" ]]; then
        log_err "自动探测公网 IP 失败，请通过 --public-ip <ip> 显式指定。"
        exit 1
      fi
    fi
    if [[ -z "$https_port" ]]; then
      https_port="$(generate_random_https_port)"
    fi
    configure_caddy_ip_https "$public_ip" "$https_port" "$listen_addr" "$login_path"
  elif [[ "$skip_caddy" == "true" ]]; then
    print_access_hints "$listen_addr" "$login_path"
  elif [[ -n "$existing_origin" ]]; then
    log_info "  已保留现有 Caddy HTTPS 配置: ${existing_origin}${login_path}"
    log_info "  如需切换域名或公网 IP 证书，可运行 mihub https 或进入菜单调整。"
  elif [[ -t 0 && -t 1 ]]; then
    if ! wizard_configure_https "$listen_addr" "$login_path"; then
      print_access_hints "$listen_addr" "$login_path"
    fi
  else
    print_access_hints "$listen_addr" "$login_path"
  fi

  if [[ "$master_was_active" == "true" ]]; then
    log_ok "Master 升级完成。"
  fi
}

cmd_worker() {
  require_root
  require_systemd

  local host_name
  host_name="$(hostname)"
  local master_url=""
  local token=""
  local worker_id=""
  local worker_name="${host_name}"
  local region="AUTO"
  local public_host=""
  local with_singbox="false"
  local skip_xray="false"
  local dry_run="false"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --master)
        master_url="${2:-}"; shift 2 ;;
      --token)
        token="${2:-}"; shift 2 ;;
      --id)
        worker_id="${2:-}"; shift 2 ;;
      --name)
        worker_name="${2:-}"; shift 2 ;;
      --region)
        region="${2:-}"; shift 2 ;;
      --public-host)
        public_host="${2:-}"; shift 2 ;;
      --with-singbox)
        with_singbox="true"; shift ;;
      --skip-xray)
        skip_xray="true"; shift ;;
      --dry-run)
        dry_run="true"; shift ;;
      --repo)
        REPO="${2:-}"; shift 2 ;;
      --version)
        VERSION="${2:-}"; shift 2 ;;
      --github-proxy)
        GITHUB_PROXY="${2:-}"; shift 2 ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        log_err "Unknown worker option: $1"; usage; exit 1 ;;
    esac
  done

  if [[ -z "$master_url" || -z "$token" ]]; then
    log_err "Worker 安装必须提供 --master 与 --token 参数。"
    exit 1
  fi

  if [[ -z "$public_host" ]]; then
    log_info "正在自动探测公网 IPv4..."
    if ! public_host="$(detect_public_ipv4)"; then
      log_err "自动探测公网 IPv4 失败，请通过 --public-host <ip-or-domain> 显式指定。"
      exit 1
    fi
    log_info "探测到公网 IPv4: ${public_host}"
  fi

  if [[ -z "$worker_id" ]]; then
    local existing_id=""
    if [[ -r /etc/mihub-worker/worker.env ]]; then
      existing_id="$(read_env_value /etc/mihub-worker/worker.env MIHUB_WORKER_ID | tr -d ' ')"
    fi
    if [[ -n "$existing_id" && "$existing_id" != "worker-${host_name}" ]]; then
      worker_id="$existing_id"
    else
      worker_id="$(build_default_worker_id "$worker_name" "$host_name" "$public_host")"
    fi
  fi

  local arch tag
  arch="$(detect_arch)"
  tag="$(resolve_release_tag)"

  download_and_verify "$tag" "mihub-worker-linux-${arch}" "$WORKER_BIN"

  if [[ "$skip_xray" != "true" && "$dry_run" != "true" ]]; then
    install_xray "$arch"
  fi
  if [[ "$with_singbox" == "true" && "$dry_run" != "true" ]]; then
    install_singbox "$arch"
  fi

  install -d -m 0700 /etc/mihub-worker /etc/mihub-worker/certs
  (
    umask 077
    cat >/etc/mihub-worker/worker.env.tmp.$$ <<EOF
MIHUB_MASTER_URL=${master_url}
MIHUB_WORKER_TOKEN=${token}
MIHUB_WORKER_ID=${worker_id}
MIHUB_WORKER_NAME=${worker_name}
MIHUB_WORKER_REGION=${region}
MIHUB_PUBLIC_HOST=${public_host}
MIHUB_XRAY_CONFIG=/etc/mihub-worker/xray-config.json
MIHUB_XRAY_BIN=/usr/local/bin/xray
XRAY_LOCATION_ASSET=/usr/local/share/xray
MIHUB_SINGBOX_CONFIG=/etc/mihub-worker/singbox-config.json
MIHUB_SINGBOX_BIN=/usr/local/bin/sing-box
MIHUB_CERTS_DIR=/etc/mihub-worker/certs
MIHUB_GITHUB_PROXY=${GITHUB_PROXY}
MIHUB_WORKER_DRY_RUN=${dry_run}
EOF
    mv -f /etc/mihub-worker/worker.env.tmp.$$ /etc/mihub-worker/worker.env
  )

  write_worker_service_unit

  systemctl daemon-reload
  systemctl enable mihub-worker.service
  systemctl restart mihub-worker.service
  ensure_cli_installed

  log_ok "MiHub Worker 已安装并启动！"
  log_info "  Worker ID  : ${worker_id}"
  log_info "  名称/地区  : ${worker_name} (${region})"
  log_info "  公网地址   : ${public_host}"
  log_info "  常用命令   : mihub（菜单） | mihub logs worker | mihub upgrade worker"
}

cmd_upgrade() {
  require_root
  require_systemd

  local target="all"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      worker|master|all)
        target="$1"; shift ;;
      --repo)
        REPO="${2:-}"; shift 2 ;;
      --version)
        VERSION="${2:-}"; shift 2 ;;
      --github-proxy)
        GITHUB_PROXY="${2:-}"; shift 2 ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        log_err "Unknown upgrade option: $1"; usage; exit 1 ;;
    esac
  done

  load_saved_worker_proxy_if_empty

  local upgrade_master="false"
  local upgrade_worker="false"
  if [[ "$target" == "master" || "$target" == "all" ]] && is_master_installed; then
    upgrade_master="true"
  fi
  if [[ "$target" == "worker" || "$target" == "all" ]] && is_worker_installed; then
    upgrade_worker="true"
  fi

  if [[ "$upgrade_master" != "true" && "$upgrade_worker" != "true" ]]; then
    log_warn "当前主机未检测到已安装的 Master 或 Worker（目标: ${target}）。"
    log_info "如需全新安装，请使用 mihub master / mihub worker 或进入菜单安装。"
    return 1
  fi

  local arch tag
  arch="$(detect_arch)"
  tag="$(resolve_release_tag)"

  if [[ "$upgrade_master" == "true" ]]; then
    log_info "正在原地升级 MiHub Master 至 ${tag}（保留原有数据库）..."
    download_and_verify "$tag" "mihub-master-linux-${arch}" "$MASTER_BIN"
    if [[ -f /etc/systemd/system/mihub-master.service ]]; then
      systemctl restart mihub-master.service || systemctl start mihub-master.service
      log_ok "Master 已升级至 ${tag} 并恢复运行。"
    fi
  fi

  if [[ "$upgrade_worker" == "true" ]]; then
    log_info "正在原地升级 MiHub Worker 至 ${tag}（保留原有配置）..."
    download_and_verify "$tag" "mihub-worker-linux-${arch}" "$WORKER_BIN"
    if [[ -f /etc/systemd/system/mihub-worker.service ]]; then
      systemctl restart mihub-worker.service || systemctl start mihub-worker.service
      log_ok "Worker 已升级至 ${tag} 并恢复运行。"
    fi
  fi

  ensure_cli_installed
}

cmd_service_action() {
  local action="$1"
  shift
  require_root
  require_systemd

  local target="${1:-all}"
  case "$target" in
    worker|master|all) ;;
    -h|--help)
      usage; exit 0 ;;
    *)
      log_err "Unknown service target: $target (expected worker|master|all)"
      exit 1 ;;
  esac

  local acted="false"
  if [[ "$target" == "master" || "$target" == "all" ]] && is_master_installed; then
    systemctl "$action" mihub-master.service
    log_ok "mihub-master: ${action} 完成（当前状态: $(service_state_label mihub-master "$MASTER_BIN")）"
    acted="true"
  fi
  if [[ "$target" == "worker" || "$target" == "all" ]] && is_worker_installed; then
    systemctl "$action" mihub-worker.service
    log_ok "mihub-worker: ${action} 完成（当前状态: $(service_state_label mihub-worker "$WORKER_BIN")）"
    acted="true"
  fi

  if [[ "$acted" != "true" ]]; then
    log_warn "未找到可操作的目标服务 (${target})。"
  fi
}

cmd_status() {
  local data_dir
  data_dir="$(resolve_master_data_dir)"

  local https_origin=""
  https_origin="$(read_managed_caddy_origin)"

  local cli_label="未全局安装"
  if [[ -x "$CLI_BIN" ]]; then
    cli_label="$CLI_BIN"
  fi
  printf '%s=== MiHub 服务状态与登录路径 ===%s\n' "$BOLD" "$NC"
  printf '  CLI 命令   : v%s (%s)\n' "$SCRIPT_VERSION" "$cli_label"
  printf '  Master     : %b\n' "$(service_state_label mihub-master "$MASTER_BIN")"
  printf '  Worker     : %b\n' "$(service_state_label mihub-worker "$WORKER_BIN")"
  if [[ -n "$https_origin" ]]; then
    local login_path=""
    login_path="$(read_master_login_path "$data_dir")"
    printf '  HTTPS 反代 : %s\n' "$https_origin"
    printf '  访问地址   : %s%s\n' "$https_origin" "$login_path"
  fi
  printf '\n'

  if [[ -x "$MASTER_BIN" ]]; then
    printf '%s[Master 运行信息]%s\n' "$BOLD" "$NC"
    if id -u mihub >/dev/null 2>&1; then
      run_as_mihub "$MASTER_BIN" info --data-dir "$data_dir" || true
    else
      "$MASTER_BIN" info --data-dir "$data_dir" || true
    fi
    printf '\n'
  fi

  if command -v systemctl >/dev/null 2>&1; then
    if is_master_installed; then
      printf '%s[systemd: mihub-master]%s\n' "$BOLD" "$NC"
      systemctl status mihub-master.service --no-pager -l || true
      printf '\n'
    fi
    if is_worker_installed; then
      printf '%s[systemd: mihub-worker]%s\n' "$BOLD" "$NC"
      systemctl status mihub-worker.service --no-pager -l || true
      printf '\n'
    fi
  fi
}

cmd_logs() {
  require_systemd
  if ! command -v journalctl >/dev/null 2>&1; then
    log_err "当前系统未安装 journalctl。"
    exit 1
  fi

  local target=""
  local lines="80"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      worker|master)
        target="$1"; shift ;;
      -n|--lines)
        lines="${2:-80}"; shift 2 ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        log_err "Unknown logs option: $1"; exit 1 ;;
    esac
  done

  if [[ -z "$target" ]]; then
    if is_master_installed; then
      target="master"
    elif is_worker_installed; then
      target="worker"
    else
      log_err "尚未安装 Master 或 Worker 服务。"
      exit 1
    fi
  fi

  log_info "正在实时跟踪 mihub-${target}.service 日志（按 Ctrl+C 退出查看）..."
  journalctl -u "mihub-${target}.service" -n "$lines" -f
}

cmd_reset_password() {
  require_root
  if [[ ! -x "$MASTER_BIN" ]]; then
    log_err "未检测到 ${MASTER_BIN}，请先安装 Master。"
    exit 1
  fi
  ensure_mihub_user
  local data_dir
  data_dir="$(resolve_master_data_dir)"
  run_as_mihub "$MASTER_BIN" reset-password --data-dir "$data_dir" "$@"
}

cmd_reset_path() {
  require_root
  if [[ ! -x "$MASTER_BIN" ]]; then
    log_err "未检测到 ${MASTER_BIN}，请先安装 Master。"
    exit 1
  fi
  ensure_mihub_user
  local data_dir
  data_dir="$(resolve_master_data_dir)"
  run_as_mihub "$MASTER_BIN" reset-path --data-dir "$data_dir" "$@"
}

cmd_disable_2fa() {
  require_root
  if [[ ! -x "$MASTER_BIN" ]]; then
    log_err "未检测到 ${MASTER_BIN}，请先安装 Master。"
    exit 1
  fi
  ensure_mihub_user
  local data_dir
  data_dir="$(resolve_master_data_dir)"
  run_as_mihub "$MASTER_BIN" disable-2fa --data-dir "$data_dir" "$@"
}

cmd_disable_tls() {
  require_root
  if [[ ! -x "$MASTER_BIN" ]]; then
    log_err "未检测到 ${MASTER_BIN}，请先安装 Master。"
    exit 1
  fi
  ensure_mihub_user
  local data_dir
  data_dir="$(resolve_master_data_dir)"
  run_as_mihub "$MASTER_BIN" disable-tls --data-dir "$data_dir" "$@"
  if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet mihub-master.service 2>/dev/null; then
    systemctl restart mihub-master.service
    log_ok "已重启 mihub-master.service 并切回纯 HTTP 模式。"
  fi
}

cmd_self_update() {
  require_root

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --repo)
        REPO="${2:-}"; shift 2 ;;
      --branch)
        SCRIPT_BRANCH="${2:-}"; shift 2 ;;
      --github-proxy)
        GITHUB_PROXY="${2:-}"; shift 2 ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        log_err "Unknown self-update option: $1"; exit 1 ;;
    esac
  done

  log_info "正在从 ${REPO} (${SCRIPT_BRANCH}) 获取最新管理脚本..."
  if ! download_script_to "$CLI_BIN"; then
    log_err "下载或校验新版本脚本失败，请检查网络或配置 GitHub 代理前缀。"
    return 1
  fi
  save_cli_env
  local new_ver
  new_ver="$(sed -n 's/^SCRIPT_VERSION="\([^"]*\)"/\1/p' "$CLI_BIN" | head -n 1 || true)"
  log_ok "脚本已更新至 v${new_ver:-latest} (${CLI_BIN})，可直接运行 mihub 管理。"
}

remove_service_unit() {
  local name="$1"
  local bin_path="$2"
  if systemctl list-unit-files "${name}.service" >/dev/null 2>&1; then
    systemctl stop "${name}.service" 2>/dev/null || true
    systemctl disable "${name}.service" 2>/dev/null || true
  fi
  rm -f "/etc/systemd/system/${name}.service" "$bin_path"
}

cmd_uninstall() {
  require_root
  require_systemd

  local target="all"
  local purge="false"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      worker|master|all)
        target="$1"; shift ;;
      --purge)
        purge="true"; shift ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        log_err "Unknown uninstall argument: $1"; usage; exit 1 ;;
    esac
  done

  local data_dir
  data_dir="$(resolve_master_data_dir)"

  if [[ "$target" == "worker" || "$target" == "all" ]]; then
    remove_service_unit "mihub-worker" "$WORKER_BIN"
    if [[ "$purge" == "true" ]]; then
      rm -rf /etc/mihub-worker
    fi
    log_ok "已卸载 mihub-worker 服务与二进制文件。"
  fi

  if [[ "$target" == "master" || "$target" == "all" ]]; then
    remove_service_unit "mihub-master" "$MASTER_BIN"
    if [[ "$purge" == "true" ]]; then
      local canonical_data_dir
      canonical_data_dir="$(realpath -m "$data_dir" 2>/dev/null || readlink -m "$data_dir" 2>/dev/null || printf '%s' "$data_dir")"
      case "$canonical_data_dir" in
        ""|"/"|"/bin"|"/boot"|"/dev"|"/etc"|"/home"|"/lib"|"/lib64"|"/opt"|"/proc"|"/root"|"/run"|"/sbin"|"/sys"|"/tmp"|"/usr"|"/var"|"/var/lib")
          log_err "拒绝删除不安全的数据目录路径: ${canonical_data_dir:-<empty>}"
          exit 1
          ;;
      esac
      rm -rf "$canonical_data_dir"
      rm -f /etc/mihub/master.env
    fi
    log_ok "已卸载 mihub-master 服务与二进制文件。"
  fi

  if [[ "$target" == "all" && "$purge" == "true" ]]; then
    rm -f "$CLI_BIN"
    rm -rf "$CLI_DIR"
    log_ok "已清理全局命令 ${CLI_BIN} 与配置目录 ${CLI_DIR}。"
  fi

  systemctl daemon-reload
  log_ok "卸载流程完成。"
}

# ---------------- Interactive Menu Helpers ----------------

prompt_with_default() {
  local prompt_text="$1"
  local default_val="${2:-}"
  local out=""
  if [[ -n "$default_val" ]]; then
    read -r -p "${prompt_text} [默认: ${default_val}]: " out || true
    printf '%s' "${out:-$default_val}"
  else
    read -r -p "${prompt_text}: " out || true
    printf '%s' "$out"
  fi
}

prompt_confirm() {
  local prompt_text="$1"
  local default_yn="${2:-n}"
  local hint="[y/N]"
  if [[ "$default_yn" == "y" || "$default_yn" == "Y" ]]; then
    hint="[Y/n]"
  fi
  local ans=""
  read -r -p "${prompt_text} ${hint}: " ans || true
  ans="${ans:-$default_yn}"
  [[ "$ans" == "y" || "$ans" == "Y" ]]
}

pause_menu() {
  printf '\n'
  read -r -p "按回车键返回主菜单..." _ || true
}

wizard_install_or_upgrade_worker() {
  if is_worker_installed; then
    printf '\n检测到已安装 MiHub Worker。\n'
    printf '  1. 原地升级 Worker 二进制（保留现有配置）\n'
    printf '  2. 重新配置并安装 Worker\n'
    local wmode=""
    read -r -p "请选择 [1-2, 默认 1]: " wmode || true
    if [[ "${wmode:-1}" == "1" ]]; then
      cmd_upgrade worker
      return
    fi
  fi

  local def_master def_token def_id def_name def_region def_host
  def_master="$(read_env_value /etc/mihub-worker/worker.env MIHUB_MASTER_URL)"
  def_token="$(read_env_value /etc/mihub-worker/worker.env MIHUB_WORKER_TOKEN)"
  def_id="$(read_env_value /etc/mihub-worker/worker.env MIHUB_WORKER_ID)"
  def_name="$(read_env_value /etc/mihub-worker/worker.env MIHUB_WORKER_NAME)"
  def_region="$(read_env_value /etc/mihub-worker/worker.env MIHUB_WORKER_REGION)"
  def_host="$(read_env_value /etc/mihub-worker/worker.env MIHUB_PUBLIC_HOST)"

  printf '\n%s--- 安装 / 重配 Worker ---%s\n' "$BOLD" "$NC"
  local master_val token_val name_val region_val id_val host_val args=()
  master_val="$(prompt_with_default "Master 访问地址 (如 https://panel.example.com)" "$def_master")"
  token_val="$(prompt_with_default "Worker 通信 Token" "$def_token")"
  if [[ -z "$master_val" || -z "$token_val" ]]; then
    log_err "Master 地址与 Token 不能为空。"
    return 1
  fi
  name_val="$(prompt_with_default "节点显示名称" "${def_name:-$(hostname)}")"
  region_val="$(prompt_with_default "地区标签 (如 JP / SG / US)" "${def_region:-AUTO}")"
  id_val="$(prompt_with_default "Worker ID（留空自动生成稳定 ID）" "$def_id")"
  host_val="$(prompt_with_default "公网 IP / 域名（留空自动探测 IPv4）" "$def_host")"

  args=(--master "$master_val" --token "$token_val" --name "$name_val" --region "$region_val")
  if [[ -n "$id_val" ]]; then
    args+=(--id "$id_val")
  fi
  if [[ -n "$host_val" ]]; then
    args+=(--public-host "$host_val")
  fi
  if prompt_confirm "是否同步安装 sing-box 双内核（支持 Hysteria2 / TUIC v5）？" "y"; then
    args+=(--with-singbox)
  fi

  cmd_worker "${args[@]}"
}

choose_target_interactive() {
  local action_label="$1"
  local has_m="false" has_w="false"
  is_master_installed && has_m="true"
  is_worker_installed && has_w="true"

  if [[ "$has_m" == "true" && "$has_w" == "true" ]]; then
    printf '\n请选择要%s的组件:\n' "$action_label" >&2
    printf '  1. Master\n' >&2
    printf '  2. Worker\n' >&2
    printf '  3. 全部 (Master + Worker)\n' >&2
    local ch=""
    read -r -p "输入选项 [1-3, 默认 3]: " ch || true
    case "${ch:-3}" in
      1) printf 'master' ;;
      2) printf 'worker' ;;
      *) printf 'all' ;;
    esac
  elif [[ "$has_m" == "true" ]]; then
    printf 'master'
  elif [[ "$has_w" == "true" ]]; then
    printf 'worker'
  else
    printf 'none'
  fi
}

cmd_menu() {
  require_root
  ensure_cli_installed

  while true; do
    if [[ -t 1 ]]; then
      clear 2>/dev/null || true
    fi
    local https_origin=""
    https_origin="$(read_managed_caddy_origin)"
    printf '%s====================================================%s\n' "$CYAN" "$NC"
    printf '  %sMiHub 运维管理菜单%s  %s(v%s)%s\n' "$BOLD" "$NC" "$DIM" "$SCRIPT_VERSION" "$NC"
    printf '%s====================================================%s\n' "$CYAN" "$NC"
    printf '  Master : %-18b  Worker : %b\n' \
      "$(service_state_label mihub-master "$MASTER_BIN")" \
      "$(service_state_label mihub-worker "$WORKER_BIN")"
    if [[ -n "$https_origin" ]]; then
      printf '  HTTPS  : %s%s%s\n' "$CYAN" "$https_origin" "$NC"
    fi
    printf '%s----------------------------------------------------%s\n' "$DIM" "$NC"
    printf '  %s1.%s 安装 / 升级 Master\n' "$GREEN" "$NC"
    printf '  %s2.%s 安装 / 升级 Worker\n' "$GREEN" "$NC"
    printf '  %s3.%s 配置 / 更新 HTTPS 反代（域名 / IP 证书）\n' "$GREEN" "$NC"
    printf '  %s4.%s 查看服务状态与登录路径\n' "$GREEN" "$NC"
    printf '  %s5.%s 查看实时日志\n' "$GREEN" "$NC"
    printf '  %s6.%s 重置管理员密码\n' "$GREEN" "$NC"
    printf '  %s7.%s 重置登录路径\n' "$GREEN" "$NC"
    printf '  %s8.%s 关闭 2FA\n' "$GREEN" "$NC"
    printf '  %s9.%s 卸载\n' "$RED" "$NC"
    printf '  %s0.%s 退出\n' "$DIM" "$NC"
    printf '%s====================================================%s\n' "$CYAN" "$NC"

    local choice=""
    if ! read -r -p "请输入选项 [0-9]: " choice; then
      printf '\n'
      exit 0
    fi

    case "$choice" in
      1)
        cmd_master || true
        pause_menu ;;
      2)
        wizard_install_or_upgrade_worker || true
        pause_menu ;;
      3)
        (cmd_https) || true
        pause_menu ;;
      4)
        printf '\n'
        cmd_status || true
        pause_menu ;;
      5)
        local lg_t=""
        if is_master_installed && is_worker_installed; then
          printf '\n  1. Master 日志\n  2. Worker 日志\n'
          local lch=""
          read -r -p "请选择 [1-2, 默认 1]: " lch || true
          if [[ "$lch" == "2" ]]; then
            lg_t="worker"
          else
            lg_t="master"
          fi
        elif is_master_installed; then
          lg_t="master"
        elif is_worker_installed; then
          lg_t="worker"
        fi
        if [[ -z "$lg_t" ]]; then
          log_warn "未安装任何组件。"
          pause_menu
        else
          cmd_logs "$lg_t" || true
          pause_menu
        fi ;;
      6)
        cmd_reset_password || true
        pause_menu ;;
      7)
        local custom_lp=""
        read -r -p "输入新的自定义登录路径（以 / 开头，直接回车则自动生成随机路径）: " custom_lp || true
        if [[ -n "${custom_lp// }" ]]; then
          cmd_reset_path --path "$custom_lp" || true
        else
          cmd_reset_path || true
        fi
        pause_menu ;;
      8)
        if prompt_confirm "确认紧急关闭管理员两步验证 (2FA)？" "n"; then
          cmd_disable_2fa || true
        else
          log_info "已取消关闭 2FA。"
        fi
        pause_menu ;;
      9)
        local un_t=""
        un_t="$(choose_target_interactive "卸载")"
        if [[ "$un_t" == "none" ]]; then
          log_warn "未检测到已安装的服务。"
        else
          local uargs=("$un_t")
          local current_data_dir
          current_data_dir="$(resolve_master_data_dir)"
          if prompt_confirm "是否同时删除数据库 (${current_data_dir}) 与配置目录 (/etc/mihub*)？" "n"; then
            uargs+=(--purge)
          fi
          if prompt_confirm "确认执行卸载 (${uargs[*]})？" "n"; then
            cmd_uninstall "${uargs[@]}" || true
          else
            log_info "已取消卸载。"
          fi
        fi
        pause_menu ;;
      0|q|exit)
        exit 0 ;;
      *)
        log_warn "无效选项: ${choice}"
        sleep 1 ;;
    esac
  done
}

cmd_version() {
  printf 'mihub CLI v%s (repo=%s branch=%s)\n' "$SCRIPT_VERSION" "$REPO" "$SCRIPT_BRANCH"
}

main() {
  if [[ $# -eq 0 ]]; then
    if [[ -t 0 && -t 1 ]]; then
      cmd_menu
      exit 0
    fi
    usage
    exit 1
  fi
  local sub="$1"
  shift
  case "$sub" in
    menu)
      cmd_menu "$@" ;;
    master)
      cmd_master "$@" ;;
    worker)
      cmd_worker "$@" ;;
    https|caddy)
      cmd_https "$@" ;;
    upgrade|update)
      cmd_upgrade "$@" ;;
    status)
      cmd_status "$@" ;;
    logs|log)
      cmd_logs "$@" ;;
    reset-password)
      cmd_reset_password "$@" ;;
    reset-path)
      cmd_reset_path "$@" ;;
    disable-2fa)
      cmd_disable_2fa "$@" ;;
    disable-tls)
      cmd_disable_tls "$@" ;;
    start|stop|restart)
      cmd_service_action "$sub" "$@" ;;
    self-update|selfupdate)
      cmd_self_update "$@" ;;
    uninstall)
      cmd_uninstall "$@" ;;
    version|-v|--version)
      cmd_version ;;
    -h|--help|help)
      usage ;;
    *)
      log_err "Unknown subcommand: $sub"
      usage
      exit 1 ;;
  esac
}

if [[ "${MIHUB_SOURCE_ONLY:-}" != "true" ]]; then
  main "$@"
fi
