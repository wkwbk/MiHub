#!/usr/bin/env bash
set -euo pipefail

# Minimal Bootstrapper for MiHub Worker Agent -> delegates setup to `mihub-worker install`
REPO="${MIHUB_REPO:-wkwbk/MiHub}"
VERSION="${MIHUB_VERSION:-latest}"
GITHUB_PROXY="${MIHUB_GITHUB_PROXY:-}"
WORKER_BIN="${MIHUB_WORKER_BIN:-/usr/local/bin/mihub-worker}"
LOCAL_BIN="false"
SHOW_HELP="false"

TMP_DIRS=()
cleanup_tmp_dirs() {
  local d
  for d in "${TMP_DIRS[@]+"${TMP_DIRS[@]}"}"; do [[ -n "$d" ]] && rm -rf "$d"; done
}
trap cleanup_tmp_dirs EXIT

log_info() { printf '[mihub-worker] %s\n' "$*"; }
log_err()  { printf '[mihub-worker] ERROR: %s\n' "$*" >&2; }

usage() {
  cat <<EOF
Usage:
  mihub-worker.sh --master <url> --token <token> [options]
  mihub-worker.sh --mode listen --listen <addr> --token <token> [options]
  mihub-worker.sh uninstall [--purge]

Options:
  --master <url>           Master URL (http/https/ws/wss, or MIHUB_MASTER_URL env)
  --token <token>          Worker authentication token (or MIHUB_WORKER_TOKEN env)
  --mode <pull|listen>     Connection mode: pull (Worker->Master) or listen (Master->Worker)
  --listen <addr>          WebSocket listen address for listen mode (e.g. 127.0.0.1:18443)
  --ws-path <path>         WebSocket path for listen mode (default: /ws)
  --tls-cert <file>        Optional TLS certificate PEM file for listen mode
  --tls-key <file>         Optional TLS private key PEM file for listen mode
  --tls-domain <domain>    Auto-issue & renew Let's Encrypt TLS cert for listen mode
  --tls-self-signed        Auto-generate self-signed TLS cert for listen mode (zero-config wss://)
  --proxy <url>            Optional HTTP/SOCKS5 outbound proxy for pull mode
  --tls-insecure           Skip TLS certificate verification in pull mode
  --id <id>                Unique Worker ID (default: reuse or stable generated ID)
  --name <name>            Display name (default: <hostname>)
  --region <tag>           Region tag (default: AUTO)
  --public-host <host>     Public IP or domain (default: auto-detect IPv4)
  --with-singbox           Install sing-box alongside xray-core
  --skip-xray              Skip xray-core auto installation
  --dry-run                Write configs only without starting proxy cores
  --local-bin              Use existing executable at ${WORKER_BIN}
  --repo <owner/repo>      GitHub repository (default: ${REPO})
  --version <latest|tag>   Release tag (default: latest)
  --github-proxy <prefix>  Optional GitHub proxy URL prefix
EOF
}

gh_url() {
  local raw="$1" prefix="$GITHUB_PROXY"
  prefix="${prefix#"${prefix%%[![:space:]]*}"}"
  prefix="${prefix%"${prefix##*[![:space:]]}"}"
  if [[ -z "$prefix" ]]; then printf '%s' "$raw"; return; fi
  [[ "${prefix: -1}" != "/" ]] && prefix="${prefix}/"
  printf '%s%s' "$prefix" "$raw"
}

detect_arch() {
  [[ "$(uname -s)" == "Linux" ]] || { log_err "MiHub Worker systemd 安装与运维仅支持 Linux 系统。"; exit 1; }
  case "$(uname -m)" in
    x86_64|amd64)  printf 'amd64' ;;
    aarch64|arm64) printf 'arm64' ;;
    *) log_err "不支持的 CPU 架构: $(uname -m)（仅支持 x86_64/amd64, aarch64/arm64）"; exit 1 ;;
  esac
}

resolve_release_tag() {
  if [[ "$VERSION" != "latest" && -n "$VERSION" ]]; then printf '%s' "$VERSION"; return; fi
  local tag="" eff=""
  if [[ -n "$GITHUB_PROXY" ]]; then
    eff="$(curl -fsSLI -o /dev/null -w '%{url_effective}' --connect-timeout 8 --max-time 15 "$(gh_url "https://github.com/${REPO}/releases/latest")" 2>/dev/null || true)"
    [[ "$eff" =~ /releases/tag/([^/?#]+) ]] && tag="${BASH_REMATCH[1]}"
  fi
  if [[ -z "$tag" ]]; then
    tag="$(curl -fsSL --connect-timeout 8 --max-time 15 -H "Accept: application/vnd.github+json" -H "User-Agent: mihub-worker-installer" \
      "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null \
      | sed -n -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' | head -n 1 || true)"
  fi
  if [[ -z "$tag" ]]; then
    eff="$(curl -fsSLI -o /dev/null -w '%{url_effective}' --connect-timeout 8 --max-time 15 "$(gh_url "https://github.com/${REPO}/releases/latest")" 2>/dev/null || true)"
    [[ "$eff" =~ /releases/tag/([^/?#]+) ]] && tag="${BASH_REMATCH[1]}"
  fi
  if [[ -z "$tag" ]]; then
    tag="$(curl -fsSL --connect-timeout 8 --max-time 15 -H "Accept: application/vnd.github+json" -H "User-Agent: mihub-worker-installer" \
      "https://api.github.com/repos/${REPO}/releases?per_page=20" 2>/dev/null \
      | sed -n -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"(v[0-9][^"]+)".*/\1/p' | head -n 1 || true)"
  fi
  [[ -n "$tag" ]] || { log_err "无法从 ${REPO} 获取 Release 标签，请检查网络或指定 --version。"; exit 1; }
  printf '%s' "$tag"
}

download_and_verify_worker() {
  local arch="$1" tag local_ver asset_name tmp_dir bin_url checksum_url expected_line
  for cmd in curl sha256sum; do
    command -v "$cmd" >/dev/null 2>&1 || { log_err "系统缺少必要工具: ${cmd}。"; exit 1; }
  done
  tag="$(resolve_release_tag)"
  if [[ -x "$WORKER_BIN" ]]; then
    local_ver="$("$WORKER_BIN" --version 2>/dev/null | head -n 1 | tr -d '[:space:]' || true)"
    if [[ -n "$local_ver" && "${local_ver#v}" == "${tag#v}" ]]; then
      log_info "本地 ${WORKER_BIN} 已是目标版本 (${tag})，跳过下载。"
      return 0
    fi
  fi
  asset_name="mihub-worker-linux-${arch}"
  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")
  bin_url="$(gh_url "https://github.com/${REPO}/releases/download/${tag}/${asset_name}")"
  checksum_url="$(gh_url "https://github.com/${REPO}/releases/download/${tag}/checksums.txt")"

  log_info "正在下载 ${asset_name} (${tag})..."
  curl -fSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/${asset_name}" "$bin_url" || { log_err "下载 ${asset_name} 失败: ${bin_url}"; exit 1; }
  log_info "正在下载并校验 checksums.txt..."
  curl -fsSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/checksums.txt" "$checksum_url" || { log_err "下载 checksums.txt 失败: ${checksum_url}"; exit 1; }

  expected_line="$(awk -v name="$asset_name" '{ f=$2; sub(/^\*/, "", f); sub(/^.*\//, "", f); if (f==name && length($1)==64) { print tolower($1) "  " name; exit } }' "${tmp_dir}/checksums.txt" || true)"
  [[ -n "$expected_line" ]] || { log_err "checksums.txt 中未找到 ${asset_name} 的 SHA-256 摘要。"; exit 1; }
  printf '%s\n' "$expected_line" >"${tmp_dir}/expected.sha256"
  (cd "$tmp_dir" && sha256sum -c expected.sha256 >/dev/null 2>&1) || { log_err "SHA-256 校验失败 (${asset_name})！"; exit 1; }
  log_info "SHA-256 校验通过: ${asset_name}"

  mkdir -p "$(dirname "$WORKER_BIN")"
  install -m 0755 "${tmp_dir}/${asset_name}" "${WORKER_BIN}.new.$$"
  mv -f "${WORKER_BIN}.new.$$" "$WORKER_BIN"
}

_args=("$@"); _i=0
FORWARD_ARGS=()
while [[ $_i -lt ${#_args[@]} ]]; do
  case "${_args[$_i]}" in
    --repo)
      if (( _i + 1 >= ${#_args[@]} )); then log_err "选项 ${_args[$_i]} 缺少参数值"; exit 1; fi
      REPO="${_args[$((_i + 1))]:-$REPO}"
      FORWARD_ARGS+=("${_args[$_i]}" "${_args[$((_i + 1))]}")
      _i=$((_i + 2))
      ;;
    --repo=*)         REPO="${_args[$_i]#--repo=}"; FORWARD_ARGS+=("${_args[$_i]}"); _i=$((_i + 1)) ;;
    --version)
      if (( _i + 1 >= ${#_args[@]} )); then log_err "选项 ${_args[$_i]} 缺少参数值"; exit 1; fi
      VERSION="${_args[$((_i + 1))]:-$VERSION}"
      _i=$((_i + 2))
      ;;
    --version=*)      VERSION="${_args[$_i]#--version=}"; _i=$((_i + 1)) ;;
    --github-proxy)
      if (( _i + 1 >= ${#_args[@]} )); then log_err "选项 ${_args[$_i]} 缺少参数值"; exit 1; fi
      GITHUB_PROXY="${_args[$((_i + 1))]}"
      FORWARD_ARGS+=("${_args[$_i]}" "${_args[$((_i + 1))]}")
      _i=$((_i + 2))
      ;;
    --github-proxy=*) GITHUB_PROXY="${_args[$_i]#--github-proxy=}"; FORWARD_ARGS+=("${_args[$_i]}"); _i=$((_i + 1)) ;;
    --local-bin)      LOCAL_BIN="true"; _i=$((_i + 1)) ;;
    -h|--help)        SHOW_HELP="true"; _i=$((_i + 1)) ;;
    *)                FORWARD_ARGS+=("${_args[$_i]}"); _i=$((_i + 1)) ;;
  esac
done

if [[ "${1:-}" == "uninstall" ]]; then
  if [[ "$SHOW_HELP" == "true" ]]; then
    [[ -x "$WORKER_BIN" ]] && exec "$WORKER_BIN" uninstall --help
    usage; exit 0
  fi
  [[ "$(id -u)" -eq 0 ]] || { log_err "请使用 root 权限运行（例如使用 sudo）。"; exit 1; }
  detect_arch >/dev/null
  [[ -x "$WORKER_BIN" ]] && exec "$WORKER_BIN" "$@"
  log_err "未找到已安装的 ${WORKER_BIN}，无法执行卸载。"; exit 1
fi

if [[ "$SHOW_HELP" == "true" ]]; then
  usage; exit 0
fi

[[ "$(id -u)" -eq 0 ]] || { log_err "请使用 root 权限运行（例如使用 sudo）。"; exit 1; }
ARCH="$(detect_arch)"

if [[ "$LOCAL_BIN" == "true" ]]; then
  [[ -x "$WORKER_BIN" ]] || { log_err "--local-bin 已指定，但未找到可执行文件: ${WORKER_BIN}"; exit 1; }
else
  download_and_verify_worker "$ARCH"
fi

if (( ${#FORWARD_ARGS[@]} > 0 )); then
  exec "$WORKER_BIN" install "${FORWARD_ARGS[@]}"
else
  exec "$WORKER_BIN" install
fi
