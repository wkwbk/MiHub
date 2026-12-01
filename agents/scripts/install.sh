#!/usr/bin/env bash
set -euo pipefail

# MiSub Master / Worker Agent Standalone Linux Installer & Manager (systemd)
# Subcommands:
#   menu        Interactive management menu (default when run with no args on a TTY)
#   worker      Install / reconfigure MiSub Worker Agent (+ Xray, optional sing-box)
#   master      Install / reconfigure MiSub Master Agent
#   upgrade     Upgrade installed Agent binaries in-place (preserves configs)
#   cores       Install or force-upgrade Xray-core / sing-box
#   status      Show service status, config summary, and core versions
#   start       Start installed agent service(s)
#   stop        Stop installed agent service(s)
#   restart     Restart installed agent service(s)
#   logs        Follow journald logs for Worker or Master
#   self-update Update this management script (/usr/local/bin/misub-agent)
#   uninstall   Remove systemd services and installed binaries

CLI_BIN="/usr/local/bin/misub-agent"
CLI_DIR="/etc/misub-agent"
CLI_ENV="${CLI_DIR}/cli.env"
SCRIPT_VERSION="0.3.1"

_ENV_REPO="${MISUB_REPO:-}"
_ENV_BRANCH="${MISUB_SCRIPT_BRANCH:-}"
_ENV_VERSION="${MISUB_VERSION:-}"
_ENV_PROXY="${MISUB_GITHUB_PROXY-__UNSET__}"

_SAVED_REPO=""
_SAVED_BRANCH=""
_SAVED_PROXY=""
if [[ -r "$CLI_ENV" ]]; then
  _SAVED_REPO="$(sed -n 's/^MISUB_REPO=//p' "$CLI_ENV" | head -n 1 | tr -d ' \r\n' || true)"
  _SAVED_BRANCH="$(sed -n 's/^MISUB_SCRIPT_BRANCH=//p' "$CLI_ENV" | head -n 1 | tr -d ' \r\n' || true)"
  _SAVED_PROXY="$(sed -n 's/^MISUB_GITHUB_PROXY=//p' "$CLI_ENV" | head -n 1 | tr -d ' \r\n' || true)"
fi

REPO="${_ENV_REPO:-${_SAVED_REPO:-wkwbk/MiSub}}"
SCRIPT_BRANCH="${_ENV_BRANCH:-${_SAVED_BRANCH:-feat/agent}}"
VERSION="${_ENV_VERSION:-latest}"
if [[ "$_ENV_PROXY" != "__UNSET__" ]]; then
  GITHUB_PROXY="$_ENV_PROXY"
else
  GITHUB_PROXY="${_SAVED_PROXY:-}"
fi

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
  printf '%s[misub-agent]%s %s\n' "$CYAN" "$NC" "$*"
}

log_ok() {
  printf '%s[misub-agent]%s %s\n' "$GREEN" "$NC" "$*"
}

log_warn() {
  printf '%s[misub-agent] WARN:%s %s\n' "$YELLOW" "$NC" "$*"
}

log_err() {
  printf '%s[misub-agent] ERROR:%s %s\n' "$RED" "$NC" "$*" >&2
}

save_cli_env() {
  if [[ "$(id -u)" -ne 0 ]]; then
    return 0
  fi
  mkdir -p "$CLI_DIR"
  cat >"$CLI_ENV" <<EOF
MISUB_REPO=${REPO}
MISUB_SCRIPT_BRANCH=${SCRIPT_BRANCH}
MISUB_GITHUB_PROXY=${GITHUB_PROXY}
EOF
  chmod 0644 "$CLI_ENV"
}

usage() {
  cat <<EOF
MiSub Agent Management CLI (v${SCRIPT_VERSION})

Usage:
  misub-agent                                Open interactive menu (on TTY)
  misub-agent menu                           Open interactive menu
  misub-agent worker [options]               Install / reconfigure Worker Agent
  misub-agent master [options]               Install / reconfigure Master Agent
  misub-agent upgrade [worker|master|all]    Upgrade installed Agent(s) in-place (keeps configs)
  misub-agent cores [xray|singbox|all]       Install / force-upgrade Xray or sing-box
  misub-agent status                         Show service status & configuration summary
  misub-agent start|stop|restart [target]    Control systemd service(s) (worker|master|all)
  misub-agent logs [worker|master] [-n N]    Follow live journalctl logs
  misub-agent self-update                    Update this script at ${CLI_BIN}
  misub-agent uninstall [target] [--purge]   Uninstall worker|master|all
  misub-agent version                        Show script and installed agent versions

Worker options:
  --master <url>           Master Agent URL (required, e.g. https://master.example.com)
  --token <token>          Worker authentication token (required)
  --id <id>                Unique Worker ID (default: persistent unique ID)
  --name <name>            Display name (default: <hostname>)
  --region <tag>           Region tag (default: AUTO)
  --public-host <host>     Public IP or domain for share links (default: auto-detect IPv4)
  --with-singbox           Install sing-box alongside xray for Hysteria2 / TUIC v5
  --skip-xray              Skip xray-core auto installation
  --dry-run                Run worker-agent in --dry-run mode (write configs only)
  --repo <owner/repo>      GitHub repository (default: ${REPO})
  --version <latest|tag>   Agent release tag (default: latest agent-v*)
  --github-proxy <prefix>  Optional GitHub proxy URL prefix (e.g. https://gh-proxy.com/)

Master options:
  --listen <addr:port>     HTTP listen address (default: 127.0.0.1:18080)
  --token <token>          Admin/Worker Bearer token (default: auto-generate 32-char hex)
  --worker-token <token>   Optional separate Worker token
  --data-dir <dir>         State directory (default: /var/lib/misub-master)
  --core-bin <path>        Optional probe core path (sing-box or mihomo)
  --repo <owner/repo>      GitHub repository (default: ${REPO})
  --version <latest|tag>   Agent release tag (default: latest agent-v*)
  --github-proxy <prefix>  Optional GitHub proxy URL prefix

Upgrade / Cores / Self-update options:
  --repo <owner/repo>      GitHub repository override
  --version <latest|tag>   Target agent-v* tag (for upgrade)
  --branch <name>          Git branch for self-update (default: ${SCRIPT_BRANCH})
  --github-proxy <prefix>  Optional GitHub proxy URL prefix

Uninstall options:
  worker | master | all    Component to uninstall (default: all)
  --purge                  Also remove /etc/misub-* config directories and master state
EOF
}

require_root() {
  if [[ "$(id -u)" -ne 0 ]]; then
    log_err "请使用 root 权限运行此命令（例如前缀加上 sudo）。"
    exit 1
  fi
}

require_systemd() {
  if ! command -v systemctl >/dev/null 2>&1; then
    log_err "当前 Linux 环境未检测到 systemctl（systemd），无法托管守护进程。"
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
  [[ -f /etc/systemd/system/misub-master.service || -x /usr/local/bin/misub-master ]]
}

is_worker_installed() {
  [[ -f /etc/systemd/system/misub-worker.service || -x /usr/local/bin/misub-worker ]]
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
  if [[ -z "$GITHUB_PROXY" && -r /etc/misub-worker/worker.env ]]; then
    local wp
    wp="$(read_env_value /etc/misub-worker/worker.env MISUB_GITHUB_PROXY)"
    if [[ -n "$wp" ]]; then
      GITHUB_PROXY="$wp"
    fi
  fi
}

download_script_to() {
  local dest="$1"
  local tmp_dir tmp_file
  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")
  tmp_file="${tmp_dir}/install.sh"

  local branches=()
  if [[ "$SCRIPT_BRANCH" == "feat/agent" ]]; then
    branches=("feat/agent" "main")
  elif [[ "$SCRIPT_BRANCH" == "main" ]]; then
    branches=("main" "feat/agent")
  else
    branches=("$SCRIPT_BRANCH" "feat/agent" "main")
  fi

  local b raw_url dl_ok="false"
  for b in "${branches[@]}"; do
    raw_url="$(gh_url "https://raw.githubusercontent.com/${REPO}/${b}/agents/scripts/install.sh")"
    if curl -fsSL --retry 2 --connect-timeout 10 -o "$tmp_file" "$raw_url" 2>/dev/null; then
      if grep -q "MiSub Master / Worker Agent" "$tmp_file" 2>/dev/null && bash -n "$tmp_file" >/dev/null 2>&1; then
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
  install -m 0755 "$tmp_file" "$dest"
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
    if [[ "$first_line" == "#!"* ]] && grep -q "MiSub Master / Worker Agent" "$self_path" 2>/dev/null; then
      install -m 0755 "$self_path" "$CLI_BIN"
      save_cli_env
      log_ok "已安装全局管理命令: ${BOLD}misub-agent${NC} (${CLI_BIN})"
      return 0
    fi
  fi

  if [[ ! -x "$CLI_BIN" ]]; then
    if download_script_to "$CLI_BIN"; then
      save_cli_env
      log_ok "已安装全局管理命令: ${BOLD}misub-agent${NC} (${CLI_BIN})"
    else
      log_warn "未能自动下载快捷脚本至 ${CLI_BIN}（可稍后运行 misub-agent self-update）。"
    fi
  fi
}

resolve_agent_tag() {
  if [[ "$VERSION" != "latest" && -n "$VERSION" ]]; then
    printf '%s' "$VERSION"
    return
  fi
  local api_url="https://api.github.com/repos/${REPO}/releases?per_page=30"
  local tag=""
  tag="$(
    curl -fsSL -H "Accept: application/vnd.github+json" -H "User-Agent: misub-installer" "$api_url" 2>/dev/null \
      | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"agent-v[^"]+"' \
      | head -n 1 \
      | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true
  )"
  if [[ -z "$tag" ]]; then
    log_err "无法从 ${REPO} 获取 agent-v* Release 标签。"
    log_err "请检查网络连接 / GitHub 代理配置，或通过 --version <agent-vX.Y.Z> 显式指定版本。"
    exit 1
  fi
  printf '%s' "$tag"
}

download_and_verify() {
  local tag="$1"
  local asset_name="$2"
  local dest_path="$3"

  local tmp_dir
  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")

  local bin_url checksum_url
  bin_url="$(gh_url "https://github.com/${REPO}/releases/download/${tag}/${asset_name}")"
  checksum_url="$(gh_url "https://github.com/${REPO}/releases/download/${tag}/checksums.txt")"

  log_info "正在下载 ${asset_name} (${tag})..."
  curl -fSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/${asset_name}" "$bin_url"

  if command -v sha256sum >/dev/null 2>&1; then
    if curl -fsSL --connect-timeout 10 -o "${tmp_dir}/checksums.txt" "$checksum_url" 2>/dev/null; then
      local expected_hash actual_hash
      expected_hash="$(awk -v name="$asset_name" '$2 == name { print $1; exit }' "${tmp_dir}/checksums.txt" || true)"
      if [[ -n "$expected_hash" ]]; then
        actual_hash="$(sha256sum "${tmp_dir}/${asset_name}" | awk '{ print $1 }')"
        if [[ "$expected_hash" != "$actual_hash" ]]; then
          log_err "SHA256 校验失败 (${asset_name}): 期望 ${expected_hash}, 实际 ${actual_hash}"
          exit 1
        fi
        log_ok "SHA256 校验通过: ${asset_name}"
      fi
    fi
  fi

  install -m 0755 "${tmp_dir}/${asset_name}" "${dest_path}"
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
  local force="${2:-false}"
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
  if [[ "$force" != "true" && "$has_bin" == "true" && "$has_geo" == "true" ]]; then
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

  local url
  url="$(gh_url "https://github.com/XTLS/Xray-core/releases/latest/download/${asset}")"
  log_info "正在下载并安装 xray-core 与 geodata (${asset})..."
  curl -fSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/xray.zip" "$url"

  if command -v unzip >/dev/null 2>&1; then
    unzip -oq "${tmp_dir}/xray.zip" -d "${tmp_dir}/out"
  elif command -v python3 >/dev/null 2>&1; then
    python3 -m zipfile -e "${tmp_dir}/xray.zip" "${tmp_dir}/out"
  else
    log_err "未安装 unzip 或 python3，无法解压 ${asset}。"
    exit 1
  fi

  if [[ "$force" == "true" || "$has_bin" != "true" ]]; then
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
  local force="${2:-false}"
  if [[ "$force" != "true" ]] && { command -v sing-box >/dev/null 2>&1 || [[ -x /usr/local/bin/sing-box ]]; }; then
    log_info "sing-box 内核已存在，跳过安装。"
    return
  fi

  local api_url="https://api.github.com/repos/SagerNet/sing-box/releases/latest"
  local dl_url=""
  dl_url="$(
    curl -fsSL -H "Accept: application/vnd.github+json" -H "User-Agent: misub-installer" "$api_url" 2>/dev/null \
      | grep -oE "https://github\\.com/SagerNet/sing-box/releases/download/[^\"]+linux-${arch}\\.tar\\.gz" \
      | grep -vE 'fips|musl|legacy|with-lwip' \
      | head -n 1 || true
  )"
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
  cat >/etc/systemd/system/misub-worker.service <<'EOF'
[Unit]
Description=MiSub Headless Worker Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/etc/misub-worker
EnvironmentFile=/etc/misub-worker/worker.env
ExecStart=/usr/local/bin/misub-worker
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
}

write_master_service_unit() {
  local data_dir="$1"
  cat >/etc/systemd/system/misub-master.service <<EOF
[Unit]
Description=MiSub Master Agent Control Plane
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${data_dir}
EnvironmentFile=/etc/misub-master/master.env
ExecStart=/usr/local/bin/misub-master
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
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
    if [[ -r /etc/misub-worker/worker.env ]]; then
      existing_id="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_ID | tr -d ' ')"
    fi
    if [[ -n "$existing_id" && "$existing_id" != "worker-${host_name}" ]]; then
      worker_id="$existing_id"
    else
      worker_id="$(build_default_worker_id "$worker_name" "$host_name" "$public_host")"
    fi
  fi

  local arch tag
  arch="$(detect_arch)"
  tag="$(resolve_agent_tag)"

  if systemctl is-active --quiet misub-worker.service 2>/dev/null; then
    systemctl stop misub-worker.service
  fi

  download_and_verify "$tag" "misub-worker-linux-${arch}" "/usr/local/bin/misub-worker"

  if [[ "$skip_xray" != "true" && "$dry_run" != "true" ]]; then
    install_xray "$arch"
  fi
  if [[ "$with_singbox" == "true" && "$dry_run" != "true" ]]; then
    install_singbox "$arch"
  fi

  mkdir -p /etc/misub-worker /etc/misub-worker/certs
  cat >/etc/misub-worker/worker.env <<EOF
MISUB_MASTER_URL=${master_url}
MISUB_WORKER_TOKEN=${token}
MISUB_WORKER_ID=${worker_id}
MISUB_WORKER_NAME=${worker_name}
MISUB_WORKER_REGION=${region}
MISUB_PUBLIC_HOST=${public_host}
MISUB_XRAY_CONFIG=/etc/misub-worker/xray-config.json
MISUB_XRAY_BIN=/usr/local/bin/xray
XRAY_LOCATION_ASSET=/usr/local/share/xray
MISUB_SINGBOX_CONFIG=/etc/misub-worker/singbox-config.json
MISUB_SINGBOX_BIN=/usr/local/bin/sing-box
MISUB_CERTS_DIR=/etc/misub-worker/certs
MISUB_GITHUB_PROXY=${GITHUB_PROXY}
MISUB_WORKER_DRY_RUN=${dry_run}
EOF
  chmod 0600 /etc/misub-worker/worker.env

  write_worker_service_unit

  systemctl daemon-reload
  systemctl enable --now misub-worker.service
  ensure_cli_installed

  log_ok "MiSub Worker Agent 已安装并启动！"
  log_info "  Worker ID  : ${worker_id}"
  log_info "  名称/地区  : ${worker_name} (${region})"
  log_info "  公网地址   : ${public_host}"
  log_info "  常用命令   : misub-agent（菜单） | misub-agent logs worker | misub-agent upgrade"
}

cmd_master() {
  require_root
  require_systemd

  local listen_addr="127.0.0.1:18080"
  local admin_token=""
  local worker_token=""
  local data_dir="/var/lib/misub-master"
  local core_bin=""
  local generated_token="false"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --listen)
        listen_addr="${2:-}"; shift 2 ;;
      --token)
        admin_token="${2:-}"; shift 2 ;;
      --worker-token)
        worker_token="${2:-}"; shift 2 ;;
      --data-dir)
        data_dir="${2:-}"; shift 2 ;;
      --core-bin)
        core_bin="${2:-}"; shift 2 ;;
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

  if [[ -z "$admin_token" ]]; then
    admin_token="$(generate_random_token)"
    generated_token="true"
  fi

  local arch tag
  arch="$(detect_arch)"
  tag="$(resolve_agent_tag)"

  if systemctl is-active --quiet misub-master.service 2>/dev/null; then
    systemctl stop misub-master.service
  fi

  download_and_verify "$tag" "misub-master-linux-${arch}" "/usr/local/bin/misub-master"

  mkdir -p /etc/misub-master "$data_dir"
  cat >/etc/misub-master/master.env <<EOF
MISUB_MASTER_LISTEN=${listen_addr}
MISUB_MASTER_TOKEN=${admin_token}
MISUB_WORKER_TOKEN=${worker_token}
MISUB_MASTER_DATA=${data_dir}
MISUB_PROBE_CORE_BIN=${core_bin}
EOF
  chmod 0600 /etc/misub-master/master.env

  write_master_service_unit "$data_dir"

  systemctl daemon-reload
  systemctl enable --now misub-master.service
  ensure_cli_installed

  log_ok "MiSub Master Agent 已安装并启动！"
  log_info "  监听地址   : http://${listen_addr}"
  log_info "  数据目录   : ${data_dir}"
  if [[ "$generated_token" == "true" ]]; then
    log_info "  控制密钥   : ${admin_token}  （已自动生成，请妥善保存用于面板连接）"
  else
    log_info "  控制密钥   : (已使用 --token 配置)"
  fi
  log_info "  常用命令   : misub-agent（菜单） | misub-agent logs master | misub-agent upgrade"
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
    log_info "如需全新安装，请使用 misub-agent master / misub-agent worker 或进入菜单安装。"
    return 1
  fi

  local arch tag
  arch="$(detect_arch)"
  tag="$(resolve_agent_tag)"

  if [[ "$upgrade_master" == "true" ]]; then
    log_info "正在原地升级 MiSub Master Agent 至 ${tag}..."
    local master_was_active="false"
    if systemctl is-active --quiet misub-master.service 2>/dev/null; then
      master_was_active="true"
      systemctl stop misub-master.service
    fi
    download_and_verify "$tag" "misub-master-linux-${arch}" "/usr/local/bin/misub-master"
    if [[ "$master_was_active" == "true" || -f /etc/systemd/system/misub-master.service ]]; then
      systemctl restart misub-master.service || systemctl start misub-master.service
      log_ok "Master Agent 已升级至 ${tag} 并恢复运行（现有配置已完整保留）。"
    fi
  fi

  if [[ "$upgrade_worker" == "true" ]]; then
    log_info "正在原地升级 MiSub Worker Agent 至 ${tag}..."
    local worker_was_active="false"
    if systemctl is-active --quiet misub-worker.service 2>/dev/null; then
      worker_was_active="true"
      systemctl stop misub-worker.service
    fi
    download_and_verify "$tag" "misub-worker-linux-${arch}" "/usr/local/bin/misub-worker"
    if [[ "$worker_was_active" == "true" || -f /etc/systemd/system/misub-worker.service ]]; then
      systemctl restart misub-worker.service || systemctl start misub-worker.service
      log_ok "Worker Agent 已升级至 ${tag} 并恢复运行（现有配置已完整保留）。"
    fi
  fi

  ensure_cli_installed
}

cmd_upgrade_cores() {
  require_root

  local target="all"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      xray|singbox|all)
        target="$1"; shift ;;
      --github-proxy)
        GITHUB_PROXY="${2:-}"; shift 2 ;;
      -h|--help)
        usage; exit 0 ;;
      *)
        log_err "Unknown cores option: $1"; usage; exit 1 ;;
    esac
  done

  load_saved_worker_proxy_if_empty
  local arch
  arch="$(detect_arch)"

  local worker_was_active="false"
  if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet misub-worker.service 2>/dev/null; then
    worker_was_active="true"
    log_info "暂停 misub-worker 服务以便安全替换内核二进制..."
    systemctl stop misub-worker.service
  fi

  if [[ "$target" == "xray" || "$target" == "all" ]]; then
    install_xray "$arch" "true"
  fi
  if [[ "$target" == "singbox" || "$target" == "all" ]]; then
    install_singbox "$arch" "true"
  fi

  if [[ "$worker_was_active" == "true" ]]; then
    systemctl start misub-worker.service
    log_ok "已重启 misub-worker 服务。"
  fi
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
    systemctl "$action" misub-master.service
    log_ok "misub-master: ${action} 完成（当前状态: $(service_state_label misub-master /usr/local/bin/misub-master)）"
    acted="true"
  fi
  if [[ "$target" == "worker" || "$target" == "all" ]] && is_worker_installed; then
    systemctl "$action" misub-worker.service
    log_ok "misub-worker: ${action} 完成（当前状态: $(service_state_label misub-worker /usr/local/bin/misub-worker)）"
    acted="true"
  fi

  if [[ "$acted" != "true" ]]; then
    log_warn "未找到可操作的目标服务 (${target})。"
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
    if is_worker_installed && ! is_master_installed; then
      target="worker"
    elif is_master_installed && ! is_worker_installed; then
      target="master"
    elif is_worker_installed; then
      target="worker"
    elif is_master_installed; then
      target="master"
    else
      log_err "尚未安装 Master 或 Worker 服务。"
      exit 1
    fi
  fi

  log_info "正在实时跟踪 misub-${target}.service 日志（按 Ctrl+C 退出查看）..."
  journalctl -u "misub-${target}.service" -n "$lines" -f
}

cmd_status() {
  printf '%s=== MiSub Agent 运行状态与配置概览 ===%s\n' "$BOLD" "$NC"
  printf '  脚本版本   : v%s (%s)\n' "$SCRIPT_VERSION" "$([[ -x "$CLI_BIN" ]] && printf '%s' "$CLI_BIN" || printf '未全局安装')"
  printf '  仓库/分支  : %s (%s)\n' "$REPO" "$SCRIPT_BRANCH"
  printf '  GitHub 代理: %s\n' "${GITHUB_PROXY:-无 (直连)}"
  printf '\n'

  printf '%s[Master Agent]%s 状态: %s\n' "$BOLD" "$NC" "$(service_state_label misub-master /usr/local/bin/misub-master)"
  if [[ -r /etc/misub-master/master.env ]]; then
    local m_listen m_data m_token
    m_listen="$(read_env_value /etc/misub-master/master.env MISUB_MASTER_LISTEN)"
    m_data="$(read_env_value /etc/misub-master/master.env MISUB_MASTER_DATA)"
    m_token="$(read_env_value /etc/misub-master/master.env MISUB_MASTER_TOKEN)"
    printf '  监听地址   : http://%s\n' "${m_listen:--}"
    printf '  数据目录   : %s\n' "${m_data:--}"
    printf '  控制密钥   : %s\n' "$([[ -n "$m_token" ]] && printf '已配置 (%s 字符)' "${#m_token}" || printf '未设置')"
  fi
  printf '\n'

  printf '%s[Worker Agent]%s 状态: %s\n' "$BOLD" "$NC" "$(service_state_label misub-worker /usr/local/bin/misub-worker)"
  if [[ -r /etc/misub-worker/worker.env ]]; then
    local w_master w_id w_name w_region w_host w_dry
    w_master="$(read_env_value /etc/misub-worker/worker.env MISUB_MASTER_URL)"
    w_id="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_ID)"
    w_name="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_NAME)"
    w_region="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_REGION)"
    w_host="$(read_env_value /etc/misub-worker/worker.env MISUB_PUBLIC_HOST)"
    w_dry="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_DRY_RUN)"
    printf '  Worker ID  : %s\n' "${w_id:--}"
    printf '  名称/地区  : %s (%s)\n' "${w_name:--}" "${w_region:-AUTO}"
    printf '  公网地址   : %s\n' "${w_host:--}"
    printf '  Master URL : %s\n' "${w_master:--}"
    if [[ "$w_dry" == "true" ]]; then
      printf '  运行模式   : Dry-Run\n'
    fi
  fi
  printf '\n'

  printf '%s[代理内核]%s\n' "$BOLD" "$NC"
  if [[ -x /usr/local/bin/xray ]]; then
    local xv
    xv="$(/usr/local/bin/xray version 2>/dev/null | head -n 1 || printf '已安装')"
    printf '  Xray-core  : %s (geodata: %s)\n' "$xv" "$([[ -s /usr/local/share/xray/geoip.dat && -s /usr/local/share/xray/geosite.dat ]] && printf '完整' || printf '缺失')"
  else
    printf '  Xray-core  : %s未安装%s\n' "$DIM" "$NC"
  fi
  if [[ -x /usr/local/bin/sing-box ]]; then
    local sbv
    sbv="$(/usr/local/bin/sing-box version 2>/dev/null | head -n 1 || printf '已安装')"
    printf '  sing-box   : %s\n' "$sbv"
  else
    printf '  sing-box   : %s未安装%s\n' "$DIM" "$NC"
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
  log_ok "脚本已更新至 v${new_ver:-latest} (${CLI_BIN})，以后可直接运行 misub-agent 管理。"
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

  if [[ "$target" == "worker" || "$target" == "all" ]]; then
    remove_service_unit "misub-worker" "/usr/local/bin/misub-worker"
    if [[ "$purge" == "true" ]]; then
      rm -rf /etc/misub-worker
    fi
    log_ok "已卸载 misub-worker 服务与二进制文件。"
  fi

  if [[ "$target" == "master" || "$target" == "all" ]]; then
    remove_service_unit "misub-master" "/usr/local/bin/misub-master"
    if [[ "$purge" == "true" ]]; then
      rm -rf /etc/misub-master /var/lib/misub-master
    fi
    log_ok "已卸载 misub-master 服务与二进制文件。"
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

wizard_install_master() {
  local def_listen def_token def_wtoken def_dir def_core
  def_listen="$(read_env_value /etc/misub-master/master.env MISUB_MASTER_LISTEN)"
  def_token="$(read_env_value /etc/misub-master/master.env MISUB_MASTER_TOKEN)"
  def_wtoken="$(read_env_value /etc/misub-master/master.env MISUB_WORKER_TOKEN)"
  def_dir="$(read_env_value /etc/misub-master/master.env MISUB_MASTER_DATA)"
  def_core="$(read_env_value /etc/misub-master/master.env MISUB_PROBE_CORE_BIN)"

  printf '\n%s--- 安装 / 重配 Master Agent ---%s\n' "$BOLD" "$NC"
  local listen_val token_val wtoken_val dir_val core_val args=()
  listen_val="$(prompt_with_default "监听地址" "${def_listen:-0.0.0.0:18080}")"
  if [[ -n "$def_token" ]]; then
    token_val="$(prompt_with_default "Master 控制密钥（直接回车沿用现有密钥）" "$def_token")"
  else
    read -r -p "Master 控制密钥（留空自动生成随机 32 位密钥）: " token_val || true
  fi
  wtoken_val="$(prompt_with_default "独立 Worker 接入密钥（留空与控制密钥一致）" "$def_wtoken")"
  dir_val="$(prompt_with_default "状态数据目录" "${def_dir:-/var/lib/misub-master}")"
  core_val="$(prompt_with_default "真连接探测内核路径（留空自动探测 sing-box/mihomo）" "$def_core")"

  args=(--listen "$listen_val" --data-dir "$dir_val")
  if [[ -n "$token_val" ]]; then
    args+=(--token "$token_val")
  fi
  if [[ -n "$wtoken_val" ]]; then
    args+=(--worker-token "$wtoken_val")
  fi
  if [[ -n "$core_val" ]]; then
    args+=(--core-bin "$core_val")
  fi

  cmd_master "${args[@]}"
}

wizard_install_worker() {
  local def_master def_token def_id def_name def_region def_host
  def_master="$(read_env_value /etc/misub-worker/worker.env MISUB_MASTER_URL)"
  def_token="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_TOKEN)"
  def_id="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_ID)"
  def_name="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_NAME)"
  def_region="$(read_env_value /etc/misub-worker/worker.env MISUB_WORKER_REGION)"
  def_host="$(read_env_value /etc/misub-worker/worker.env MISUB_PUBLIC_HOST)"

  printf '\n%s--- 安装 / 重配 Worker Agent ---%s\n' "$BOLD" "$NC"
  local master_val token_val name_val region_val id_val host_val args=()
  master_val="$(prompt_with_default "Master Agent 地址 (如 https://master.example.com)" "$def_master")"
  token_val="$(prompt_with_default "Worker 认证 Token" "$def_token")"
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
    printf '  1. Worker Agent\n' >&2
    printf '  2. Master Agent\n' >&2
    printf '  3. 全部 (Master + Worker)\n' >&2
    local ch=""
    read -r -p "输入选项 [1-3, 默认 3]: " ch || true
    case "${ch:-3}" in
      1) printf 'worker' ;;
      2) printf 'master' ;;
      *) printf 'all' ;;
    esac
  elif [[ "$has_w" == "true" ]]; then
    printf 'worker'
  elif [[ "$has_m" == "true" ]]; then
    printf 'master'
  else
    printf 'none'
  fi
}

wizard_configure_proxy() {
  printf '\n%s--- 设置 GitHub 代理与更新源 ---%s\n' "$BOLD" "$NC"
  printf '当前仓库: %s | 分支: %s | 代理: %s\n' "$REPO" "$SCRIPT_BRANCH" "${GITHUB_PROXY:-无 (直连)}"
  local new_proxy new_repo new_branch
  read -r -p "GitHub 代理前缀（如 https://gh-proxy.com/，输入 none 清空，直接回车保持不变）: " new_proxy || true
  if [[ "$new_proxy" == "none" || "$new_proxy" == "-" ]]; then
    GITHUB_PROXY=""
  elif [[ -n "$new_proxy" ]]; then
    GITHUB_PROXY="$new_proxy"
  fi
  new_repo="$(prompt_with_default "GitHub 仓库" "$REPO")"
  new_branch="$(prompt_with_default "管理脚本跟踪分支 (feat/agent 或 main)" "$SCRIPT_BRANCH")"
  REPO="$new_repo"
  SCRIPT_BRANCH="$new_branch"
  save_cli_env
  log_ok "已保存脚本源设置 -> 仓库: ${REPO} | 分支: ${SCRIPT_BRANCH} | 代理: ${GITHUB_PROXY:-无}"
}

cmd_menu() {
  require_root
  ensure_cli_installed

  while true; do
    if [[ -t 1 ]]; then
      clear 2>/dev/null || true
    fi
    printf '%s====================================================%s\n' "$CYAN" "$NC"
    printf '  %sMiSub Agent 管理面板%s  %s(v%s)%s\n' "$BOLD" "$NC" "$DIM" "$SCRIPT_VERSION" "$NC"
    printf '%s====================================================%s\n' "$CYAN" "$NC"
    printf '  Master : %-18b  Worker : %b\n' \
      "$(service_state_label misub-master /usr/local/bin/misub-master)" \
      "$(service_state_label misub-worker /usr/local/bin/misub-worker)"
    printf '  代理源 : %s (%s)  |  加速: %s\n' "$REPO" "$SCRIPT_BRANCH" "${GITHUB_PROXY:-直连}"
    printf '%s----------------------------------------------------%s\n' "$DIM" "$NC"
    printf '  %s1.%s 安装 / 重配 Master Agent\n' "$GREEN" "$NC"
    printf '  %s2.%s 安装 / 重配 Worker Agent\n' "$GREEN" "$NC"
    printf '  %s3.%s 一键升级 Agent（保留现有配置）\n' "$GREEN" "$NC"
    printf '  %s4.%s 查看运行状态与配置详情\n' "$GREEN" "$NC"
    printf '%s----------------------------------------------------%s\n' "$DIM" "$NC"
    printf '  %s5.%s 启动服务        %s6.%s 停止服务        %s7.%s 重启服务\n' "$GREEN" "$NC" "$GREEN" "$NC" "$GREEN" "$NC"
    printf '  %s8.%s 查看实时日志 (journalctl)\n' "$GREEN" "$NC"
    printf '  %s9.%s 安装 / 强制更新 Xray 或 sing-box 内核\n' "$GREEN" "$NC"
    printf '%s----------------------------------------------------%s\n' "$DIM" "$NC"
    printf ' %s10.%s 设置 GitHub 代理与分支\n' "$GREEN" "$NC"
    printf ' %s11.%s 更新管理脚本自身 (self-update)\n' "$GREEN" "$NC"
    printf ' %s12.%s 卸载服务 / 清理配置\n' "$RED" "$NC"
    printf '  %s0.%s 退出\n' "$DIM" "$NC"
    printf '%s====================================================%s\n' "$CYAN" "$NC"

    local choice=""
    if ! read -r -p "请输入选项 [0-12]: " choice; then
      printf '\n'
      exit 0
    fi

    case "$choice" in
      1)
        wizard_install_master || true
        pause_menu ;;
      2)
        wizard_install_worker || true
        pause_menu ;;
      3)
        local up_t
        up_t="$(choose_target_interactive "升级")"
        if [[ "$up_t" == "none" ]]; then
          log_warn "尚未安装 Master 或 Worker，请先选择 1 或 2 进行安装。"
        else
          cmd_upgrade "$up_t" || true
        fi
        pause_menu ;;
      4)
        printf '\n'
        cmd_status
        pause_menu ;;
      5)
        local st_t
        st_t="$(choose_target_interactive "启动")"
        [[ "$st_t" != "none" ]] && cmd_service_action start "$st_t" || log_warn "未安装任何组件。"
        pause_menu ;;
      6)
        local sp_t
        sp_t="$(choose_target_interactive "停止")"
        [[ "$sp_t" != "none" ]] && cmd_service_action stop "$sp_t" || log_warn "未安装任何组件。"
        pause_menu ;;
      7)
        local rs_t
        rs_t="$(choose_target_interactive "重启")"
        [[ "$rs_t" != "none" ]] && cmd_service_action restart "$rs_t" || log_warn "未安装任何组件。"
        pause_menu ;;
      8)
        local lg_t
        if is_master_installed && is_worker_installed; then
          printf '\n  1. Worker 日志\n  2. Master 日志\n'
          local lch=""
          read -r -p "请选择 [1-2, 默认 1]: " lch || true
          lg_t="$([[ "$lch" == "2" ]] && printf 'master' || printf 'worker')"
        elif is_master_installed; then
          lg_t="master"
        elif is_worker_installed; then
          lg_t="worker"
        else
          lg_t=""
        fi
        if [[ -z "$lg_t" ]]; then
          log_warn "未安装任何组件。"
          pause_menu
        else
          cmd_logs "$lg_t" || true
          pause_menu
        fi ;;
      9)
        printf '\n  1. 更新 Xray-core + geodata\n  2. 更新 sing-box\n  3. 全部更新 (Xray + sing-box)\n'
        local cch=""
        read -r -p "请选择 [1-3, 默认 3]: " cch || true
        case "${cch:-3}" in
          1) cmd_upgrade_cores xray || true ;;
          2) cmd_upgrade_cores singbox || true ;;
          *) cmd_upgrade_cores all || true ;;
        esac
        pause_menu ;;
      10)
        wizard_configure_proxy
        pause_menu ;;
      11)
        if cmd_self_update; then
          if prompt_confirm "是否立即重新加载新版管理菜单？" "y"; then
            exec "$CLI_BIN" menu
          fi
        fi
        pause_menu ;;
      12)
        local un_t=""
        un_t="$(choose_target_interactive "卸载")"
        if [[ "$un_t" == "none" ]]; then
          log_warn "未检测到已安装的服务。"
        else
          local uargs=("$un_t")
          if prompt_confirm "是否彻底删除配置目录 (/etc/misub-*) 与 Master 状态数据？" "n"; then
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
  printf 'misub-agent CLI v%s (repo=%s branch=%s)\n' "$SCRIPT_VERSION" "$REPO" "$SCRIPT_BRANCH"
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
    worker)
      cmd_worker "$@" ;;
    master)
      cmd_master "$@" ;;
    upgrade|update)
      cmd_upgrade "$@" ;;
    cores|core)
      cmd_upgrade_cores "$@" ;;
    status)
      cmd_status "$@" ;;
    start|stop|restart)
      cmd_service_action "$sub" "$@" ;;
    logs|log)
      cmd_logs "$@" ;;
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

main "$@"
