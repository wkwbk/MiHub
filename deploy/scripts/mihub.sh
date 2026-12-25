#!/usr/bin/env bash
set -euo pipefail

# MiHub Minimal Bootstrapper -> delegates all operations to `mihub-master ctl`
# Global CLI command: /usr/local/bin/mihub

CLI_BIN="${MIHUB_CLI_BIN:-/usr/local/bin/mihub}"
MASTER_BIN="${MIHUB_MASTER_BIN:-/usr/local/bin/mihub-master}"
SINGBOX_BIN="${MIHUB_SINGBOX_BIN:-/usr/local/bin/sing-box}"
SINGBOX_VERSION="${MIHUB_SINGBOX_VERSION:-1.14.7}"
SINGBOX_SHA256_AMD64="${MIHUB_SINGBOX_SHA256_AMD64:-eeefe94753321ecf679d5f12e5e7c287889304be50a7185b975a55a6e900fc39}"
SINGBOX_SHA256_ARM64="${MIHUB_SINGBOX_SHA256_ARM64:-bac1ea2997b5483704d851bc734a88bad97843c026f3458b6440b064ecc2594f}"
SKIP_SINGBOX="${MIHUB_SKIP_SINGBOX:-false}"

REPO="${MIHUB_REPO:-wkwbk/MiHub}"
VERSION="${MIHUB_VERSION:-latest}"
GITHUB_PROXY="${MIHUB_GITHUB_PROXY:-}"
EXPLICIT_VERSION=""
if [[ -n "$VERSION" && "$VERSION" != "latest" ]]; then
  EXPLICIT_VERSION="$VERSION"
fi

TMP_DIRS=()
cleanup_tmp_dirs() {
  local d
  for d in "${TMP_DIRS[@]+"${TMP_DIRS[@]}"}"; do
    [[ -n "$d" ]] && rm -rf "$d"
  done
}
trap cleanup_tmp_dirs EXIT

log_info() { printf '\033[0;36m[mihub]\033[0m %s\n' "$*"; }
log_ok()   { printf '\033[0;32m[mihub]\033[0m %s\n' "$*"; }
log_err()  { printf '\033[0;31m[mihub] ERROR:\033[0m %s\n' "$*" >&2; }

gh_url() {
  local raw="$1"
  local prefix="$GITHUB_PROXY"
  prefix="${prefix#"${prefix%%[![:space:]]*}"}"
  prefix="${prefix%"${prefix##*[![:space:]]}"}"
  if [[ -z "$prefix" ]]; then
    printf '%s' "$raw"
    return
  fi
  [[ "${prefix: -1}" != "/" ]] && prefix="${prefix}/"
  printf '%s%s' "$prefix" "$raw"
}

detect_arch() {
  if [[ "$(uname -s)" != "Linux" ]]; then
    log_err "MiHub systemd 安装与运维仅支持 Linux 系统。"
    exit 1
  fi
  case "$(uname -m)" in
    x86_64|amd64)  printf 'amd64' ;;
    aarch64|arm64) printf 'arm64' ;;
    *)
      log_err "不支持的 CPU 架构: $(uname -m)（仅支持 x86_64/amd64, aarch64/arm64）"
      exit 1 ;;
  esac
}

require_tools() {
  local cmd
  for cmd in "$@"; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
      log_err "系统缺少必要工具: ${cmd}，无法继续。"
      exit 1
    fi
  done
}

resolve_release_tag() {
  if [[ "$VERSION" != "latest" && -n "$VERSION" ]]; then
    printf '%s' "$VERSION"
    return
  fi
  local tag="" eff=""
  if [[ -n "$GITHUB_PROXY" ]]; then
    eff="$(curl -fsSLI -o /dev/null -w '%{url_effective}' --connect-timeout 8 --max-time 15 \
      "$(gh_url "https://github.com/${REPO}/releases/latest")" 2>/dev/null || true)"
    if [[ "$eff" =~ /releases/tag/([^/?#]+) ]]; then
      tag="${BASH_REMATCH[1]}"
    fi
  fi
  if [[ -z "$tag" ]]; then
    tag="$(
      curl -fsSL --connect-timeout 8 --max-time 15 -H "Accept: application/vnd.github+json" -H "User-Agent: mihub-installer" \
        "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null \
        | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"[^"]+"' | head -n 1 \
        | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true
    )"
  fi
  if [[ -z "$tag" ]]; then
    eff="$(curl -fsSLI -o /dev/null -w '%{url_effective}' --connect-timeout 8 --max-time 15 \
      "$(gh_url "https://github.com/${REPO}/releases/latest")" 2>/dev/null || true)"
    if [[ "$eff" =~ /releases/tag/([^/?#]+) ]]; then
      tag="${BASH_REMATCH[1]}"
    fi
  fi
  if [[ -z "$tag" ]]; then
    tag="$(
      curl -fsSL --connect-timeout 8 --max-time 15 -H "Accept: application/vnd.github+json" -H "User-Agent: mihub-installer" \
        "https://api.github.com/repos/${REPO}/releases?per_page=20" 2>/dev/null \
        | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"v[0-9][^"]+"' | head -n 1 \
        | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true
    )"
  fi
  if [[ -z "$tag" ]]; then
    log_err "无法从 ${REPO} 获取 Release 标签，请检查网络或指定 --version <vX.Y.Z>。"
    exit 1
  fi
  printf '%s' "$tag"
}

bootstrap_master_binary() {
  local arch="$1"
  local tag asset_name tmp_dir bin_url checksum_url expected_line
  require_tools curl sha256sum
  tag="$(resolve_release_tag)"
  asset_name="mihub-master-linux-${arch}"

  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")
  bin_url="$(gh_url "https://github.com/${REPO}/releases/download/${tag}/${asset_name}")"
  checksum_url="$(gh_url "https://github.com/${REPO}/releases/download/${tag}/checksums.txt")"

  log_info "正在下载 ${asset_name} (${tag})..."
  if ! curl -fSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/${asset_name}" "$bin_url"; then
    log_err "下载 ${asset_name} 失败: ${bin_url}"
    exit 1
  fi
  log_info "正在下载 checksums.txt 并校验 SHA-256..."
  if ! curl -fsSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/checksums.txt" "$checksum_url"; then
    log_err "下载 checksums.txt 失败: ${checksum_url}"
    exit 1
  fi
  expected_line="$(
    awk -v name="$asset_name" '
      { f=$2; sub(/^\*/, "", f); sub(/^.*\//, "", f); if (f==name && length($1)==64) { print tolower($1) "  " name; exit } }
    ' "${tmp_dir}/checksums.txt" || true
  )"
  if [[ -z "$expected_line" ]]; then
    log_err "checksums.txt 中未找到 ${asset_name} 的 SHA-256 摘要。"
    exit 1
  fi
  printf '%s\n' "$expected_line" >"${tmp_dir}/expected.sha256"
  if ! (cd "$tmp_dir" && sha256sum -c expected.sha256 >/dev/null 2>&1); then
    log_err "SHA-256 校验失败 (${asset_name})，已拒绝安装！"
    exit 1
  fi
  log_ok "SHA-256 校验通过: ${asset_name}"

  mkdir -p "$(dirname "$MASTER_BIN")"
  install -m 0755 "${tmp_dir}/${asset_name}" "${MASTER_BIN}.new.$$"
  mv -f "${MASTER_BIN}.new.$$" "$MASTER_BIN"
}

install_singbox_binary() {
  local arch="$1"
  local tmp_dir sb_ver archive_name dl_url extracted_bin

  if [[ "$SKIP_SINGBOX" == "true" ]]; then
    return 0
  fi
  if command -v sing-box >/dev/null 2>&1 || [[ -x "$SINGBOX_BIN" ]]; then
    return 0
  fi
  if ! command -v curl >/dev/null 2>&1 || ! command -v tar >/dev/null 2>&1; then
    log_info "警告: 缺少 curl 或 tar，已跳过 sing-box 探测内核安装（将使用 tcp-fallback）。"
    return 0
  fi

  sb_ver="${SINGBOX_VERSION#v}"
  archive_name="sing-box-${sb_ver}-linux-${arch}-musl.tar.gz"
  dl_url="$(gh_url "https://github.com/SagerNet/sing-box/releases/download/v${sb_ver}/${archive_name}")"

  local expected_sha=""
  case "$arch" in
    amd64)
      if [[ "$sb_ver" == "1.14.7" || -n "${MIHUB_SINGBOX_SHA256_AMD64:-}" ]]; then
        expected_sha="$SINGBOX_SHA256_AMD64"
      fi
      ;;
    arm64)
      if [[ "$sb_ver" == "1.14.7" || -n "${MIHUB_SINGBOX_SHA256_ARM64:-}" ]]; then
        expected_sha="$SINGBOX_SHA256_ARM64"
      fi
      ;;
  esac

  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")
  log_info "正在下载探测内核 ${archive_name} (v${sb_ver})..."
  if ! curl -fSL --retry 3 --connect-timeout 15 -o "${tmp_dir}/${archive_name}" "$dl_url"; then
    log_info "警告: 下载 sing-box 失败，将自动降级为 tcp-fallback: ${dl_url}"
    return 0
  fi
  if [[ -n "$expected_sha" ]]; then
    local actual_sha=""
    if command -v sha256sum >/dev/null 2>&1; then
      actual_sha="$(sha256sum "${tmp_dir}/${archive_name}" | awk '{print tolower($1)}')"
    elif command -v shasum >/dev/null 2>&1; then
      actual_sha="$(shasum -a 256 "${tmp_dir}/${archive_name}" | awk '{print tolower($1)}')"
    else
      log_err "缺少 sha256sum / shasum 工具，无法校验 sing-box 压缩包完整性。"
      exit 1
    fi
    if [[ "$actual_sha" != "$(printf '%s' "$expected_sha" | tr '[:upper:]' '[:lower:]')" ]]; then
      log_err "sing-box SHA-256 校验失败 (${archive_name})：期望 ${expected_sha}，实际 ${actual_sha}"
      exit 1
    fi
    log_ok "sing-box SHA-256 校验通过: ${archive_name}"
  fi
  if ! tar -xzf "${tmp_dir}/${archive_name}" -C "$tmp_dir"; then
    log_info "警告: 解压 ${archive_name} 失败，已跳过 sing-box 安装。"
    return 0
  fi
  extracted_bin="$(find "$tmp_dir" -maxdepth 3 -type f -name 'sing-box' | head -n 1 || true)"
  if [[ -z "$extracted_bin" || ! -f "$extracted_bin" ]]; then
    log_info "警告: 压缩包内未找到 sing-box 可执行文件，已跳过安装。"
    return 0
  fi

  mkdir -p "$(dirname "$SINGBOX_BIN")"
  install -m 0755 "$extracted_bin" "${SINGBOX_BIN}.new.$$"
  mv -f "${SINGBOX_BIN}.new.$$" "$SINGBOX_BIN"
  log_ok "已安装 sing-box 探测内核: ${SINGBOX_BIN}"
}

write_cli_wrapper() {
  local tmp_wrap escaped_bin
  mkdir -p "$(dirname "$CLI_BIN")"
  tmp_wrap="${CLI_BIN}.new.$$"
  escaped_bin="${MASTER_BIN//\'/\'\\\'\'}"
  printf "#!/bin/sh\nexec '%s' ctl \"\$@\"\n" "$escaped_bin" >"$tmp_wrap"
  chmod 0755 "$tmp_wrap"
  mv -f "$tmp_wrap" "$CLI_BIN"
}

run_worker_fastpath() {
  require_tools curl
  local tmp_dir worker_sh raw_url ref
  if [[ -n "$EXPLICIT_VERSION" && "$EXPLICIT_VERSION" != "latest" ]]; then
    ref="$EXPLICIT_VERSION"
  else
    ref="$(resolve_release_tag || true)"
    [[ -z "$ref" ]] && ref="main"
  fi
  tmp_dir="$(mktemp -d)"
  TMP_DIRS+=("$tmp_dir")
  worker_sh="${tmp_dir}/mihub-worker.sh"

  raw_url="$(gh_url "https://raw.githubusercontent.com/${REPO}/${ref}/deploy/scripts/mihub-worker.sh")"
  if ! curl -fsSL --retry 2 --connect-timeout 10 -o "$worker_sh" "$raw_url" 2>/dev/null \
    || [[ ! -s "$worker_sh" ]] \
    || ! bash -n "$worker_sh" >/dev/null 2>&1; then
    log_err "无法下载 deploy/scripts/mihub-worker.sh，请检查网络或代理设置。"
    exit 1
  fi

  export MIHUB_REPO="$REPO"
  export MIHUB_VERSION="$VERSION"
  export MIHUB_GITHUB_PROXY="$GITHUB_PROXY"
  bash "$worker_sh" "${@+"$@"}"
  exit $?
}

# Pre-scan global flags without consuming "$@"
_args=("$@")
_i=0
while [[ $_i -lt ${#_args[@]} ]]; do
  case "${_args[$_i]}" in
    --repo)
      if (( _i + 1 >= ${#_args[@]} )); then log_err "选项 ${_args[$_i]} 缺少参数值"; exit 1; fi
      REPO="${_args[$((_i + 1))]:-$REPO}"
      _i=$((_i + 2))
      ;;
    --repo=*)       REPO="${_args[$_i]#--repo=}"; _i=$((_i + 1)) ;;
    --version)
      if (( _i + 1 >= ${#_args[@]} )); then log_err "选项 ${_args[$_i]} 缺少参数值"; exit 1; fi
      VERSION="${_args[$((_i + 1))]:-$VERSION}"
      EXPLICIT_VERSION="$VERSION"
      _i=$((_i + 2))
      ;;
    --version=*)    VERSION="${_args[$_i]#--version=}"; EXPLICIT_VERSION="$VERSION"; _i=$((_i + 1)) ;;
    --github-proxy)
      if (( _i + 1 >= ${#_args[@]} )); then log_err "选项 ${_args[$_i]} 缺少参数值"; exit 1; fi
      GITHUB_PROXY="${_args[$((_i + 1))]}"
      _i=$((_i + 2))
      ;;
    --github-proxy=*) GITHUB_PROXY="${_args[$_i]#--github-proxy=}"; _i=$((_i + 1)) ;;
    *)              _i=$((_i + 1)) ;;
  esac
done

if [[ $# -gt 0 ]] && [[ "$1" == "-h" || "$1" == "--help" || "$1" == "help" || "$1" == "version" || "$1" == "-v" || "$1" == "--version" ]]; then
  if [[ -x "$MASTER_BIN" ]]; then
    exec "$MASTER_BIN" ctl "$@"
  fi
fi

if [[ "$(id -u)" -ne 0 ]]; then
  log_err "请使用 root 权限运行此命令（例如加上 sudo）。"
  exit 1
fi

ARCH="$(detect_arch)"

# Pure Worker fast path: avoid downloading mihub-master on worker-only nodes
if [[ "${1:-}" == "worker" && ! -x "$MASTER_BIN" ]]; then
  shift
  run_worker_fastpath "$@"
fi

NEED_DOWNLOAD="false"
if [[ ! -x "$MASTER_BIN" ]]; then
  NEED_DOWNLOAD="true"
elif [[ -n "$EXPLICIT_VERSION" && "$EXPLICIT_VERSION" != "latest" ]]; then
  INSTALLED_VER="$("$MASTER_BIN" --version 2>/dev/null | tr -d ' \r\n' || true)"
  if [[ "${INSTALLED_VER#v}" != "${EXPLICIT_VERSION#v}" ]]; then
    NEED_DOWNLOAD="true"
  fi
fi

if [[ "$NEED_DOWNLOAD" == "true" ]]; then
  bootstrap_master_binary "$ARCH"
  install_singbox_binary "$ARCH"
fi

write_cli_wrapper

if [[ $# -gt 0 ]]; then
  exec "$MASTER_BIN" ctl "$@"
fi
if [[ -t 0 && -t 1 ]]; then
  exec "$MASTER_BIN" ctl menu
elif [[ -r /dev/tty && -w /dev/tty ]]; then
  exec "$MASTER_BIN" ctl menu </dev/tty
else
  exec "$MASTER_BIN" ctl --help
fi
