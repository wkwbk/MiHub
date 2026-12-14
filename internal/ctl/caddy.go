package ctl

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

const (
	caddyImportBegin = "# BEGIN MIHUB MANAGED IMPORT"
	caddyImportEnd   = "# END MIHUB MANAGED IMPORT"
)

var (
	caddyVerRe          = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)`)
	shortlivedErrHintRe = regexp.MustCompile(`(?i)profile|shortlived|disable_tlsalpn_challenge|unrecognized`)
)

// StripMihubCaddyImport removes the managed import block from a Caddyfile.
func StripMihubCaddyImport(content string) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	kept := make([]string, 0, len(lines))
	inBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == caddyImportBegin {
			inBlock = true
			continue
		}
		if trimmed == caddyImportEnd {
			inBlock = false
			continue
		}
		if !inBlock {
			kept = append(kept, line)
		}
	}
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	if len(kept) == 0 {
		return ""
	}
	return strings.Join(kept, "\n") + "\n"
}

// CaddyfileHasEffectiveConfig reports whether content contains any non-empty, non-comment directive.
func CaddyfileHasEffectiveConfig(content string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			return true
		}
	}
	return false
}

// HasMihubCaddyConfig reports whether a MiHub Caddy snippet or managed import block exists.
func (a *App) HasMihubCaddyConfig() bool {
	if _, err := os.Stat(a.Cfg.CaddySnippetFile()); err == nil {
		return true
	}
	raw, err := os.ReadFile(a.Cfg.Caddyfile)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == caddyImportBegin {
			return true
		}
	}
	return false
}

// ReadManagedCaddyOrigin reads the configured site origin from mihub.caddy, or "" if absent.
func (a *App) ReadManagedCaddyOrigin() string {
	raw, err := os.ReadFile(a.Cfg.CaddySnippetFile())
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if idx := strings.IndexByte(trimmed, '{'); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[:idx])
		}
		if trimmed == "" {
			return ""
		}
		if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
			return trimmed
		}
		return "https://" + trimmed
	}
	return ""
}

type caddySnapshot struct {
	caddyfilePath  string
	hadCaddyfile   bool
	caddyfileBytes []byte

	snippetDir    string
	hadSnippetDir bool

	snippetPath  string
	hadSnippet   bool
	snippetBytes []byte
}

func (a *App) takeCaddySnapshot() caddySnapshot {
	snap := caddySnapshot{
		caddyfilePath: a.Cfg.Caddyfile,
		snippetDir:    a.Cfg.CaddySnippetDirResolved(),
		snippetPath:   a.Cfg.CaddySnippetFile(),
	}
	if b, err := os.ReadFile(snap.caddyfilePath); err == nil {
		snap.hadCaddyfile = true
		snap.caddyfileBytes = b
	}
	if info, err := os.Stat(snap.snippetDir); err == nil && info.IsDir() {
		snap.hadSnippetDir = true
	}
	if b, err := os.ReadFile(snap.snippetPath); err == nil {
		snap.hadSnippet = true
		snap.snippetBytes = b
	}
	return snap
}

func (s caddySnapshot) restore() {
	if s.hadCaddyfile {
		_ = releaseutil.AtomicWriteFile(s.caddyfilePath, s.caddyfileBytes, 0o644)
	} else {
		_ = os.Remove(s.caddyfilePath)
	}

	if s.hadSnippet {
		_ = releaseutil.AtomicWriteFile(s.snippetPath, s.snippetBytes, 0o644)
	} else {
		_ = os.Remove(s.snippetPath)
		if !s.hadSnippetDir {
			_ = os.Remove(s.snippetDir)
		}
	}
}

func containsLineTrimmed(content, target string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == target {
			return true
		}
	}
	return false
}

// ApplyCaddyManagedBlock writes mihub.caddy, ensures a single managed import in Caddyfile, validates, and reloads/starts Caddy.
func (a *App) ApplyCaddyManagedBlock(blockBody, mode string) error {
	caddyfile := a.Cfg.Caddyfile
	snippetDir := a.Cfg.CaddySnippetDirResolved()
	snippetFile := a.Cfg.CaddySnippetFile()

	if err := os.MkdirAll(filepath.Dir(caddyfile), 0o755); err != nil {
		return err
	}
	snap := a.takeCaddySnapshot()

	if err := os.MkdirAll(snippetDir, 0o755); err != nil {
		return err
	}
	snippetContent := "# Managed by MiHub (do not edit manually; managed via 'mihub https')\n" +
		strings.TrimRight(blockBody, "\r\n") + "\n"
	if err := releaseutil.AtomicWriteFile(snippetFile, []byte(snippetContent), 0o644); err != nil {
		snap.restore()
		return err
	}

	candidate := ""
	if snap.hadCaddyfile {
		candidate = StripMihubCaddyImport(string(snap.caddyfileBytes))
	}
	importLine := "import " + filepath.ToSlash(snippetDir) + "/*.caddy"
	if !containsLineTrimmed(candidate, importLine) {
		var b strings.Builder
		b.WriteString(candidate)
		if candidate != "" {
			b.WriteByte('\n')
		}
		b.WriteString(caddyImportBegin)
		b.WriteByte('\n')
		b.WriteString(importLine)
		b.WriteByte('\n')
		b.WriteString(caddyImportEnd)
		b.WriteByte('\n')
		candidate = b.String()
	}

	if err := releaseutil.AtomicWriteFile(caddyfile, []byte(candidate), 0o644); err != nil {
		snap.restore()
		return err
	}

	if _, err := a.Runner.LookPath("caddy"); err != nil {
		snap.restore()
		return fmt.Errorf("未找到 caddy 可执行文件，已回滚 %s 与 %s", caddyfile, snippetFile)
	}

	if validateOut, err := a.Runner.CombinedOutput("caddy", "validate", "--config", caddyfile); err != nil {
		snap.restore()
		a.logErr("Caddy 配置校验失败，已安全回滚 %s 与 %s（原有配置未受损坏）。", caddyfile, snippetFile)
		if mode == "ip-shortlived" && shortlivedErrHintRe.MatchString(validateOut) {
			a.logErr("当前 Caddy 版本 (%s) 过低，不支持 Let's Encrypt \"profile shortlived\"（需 Caddy v2.10+）。", a.GetCaddyVersion())
			a.logErr("请从官方源升级 Caddy (https://caddyserver.com/docs/install) 后重新运行: mihub https")
		}
		if strings.TrimSpace(validateOut) != "" {
			fmt.Fprintln(a.ErrOut, strings.TrimSpace(validateOut))
		}
		return fmt.Errorf("caddy validate 失败: %w", err)
	}

	if a.isServiceActive("caddy") {
		if err := a.Runner.Run("systemctl", "reload", "caddy.service"); err != nil {
			snap.restore()
			_ = a.Runner.Run("systemctl", "reload", "caddy.service")
			return fmt.Errorf("Caddy 服务重载失败，已回滚 %s 与 %s（原有站点未受影响），请执行 journalctl -u caddy.service -n 30 --no-pager 排查", caddyfile, snippetFile)
		}
	} else {
		if err := a.Runner.Run("systemctl", "enable", "--quiet", "--now", "caddy.service"); err != nil {
			snap.restore()
			return fmt.Errorf("启用 caddy.service 失败，已回滚 %s 与 %s，请执行 systemctl status caddy.service 排查", caddyfile, snippetFile)
		}
	}
	return nil
}

// RemoveMihubCaddyConfig removes mihub.caddy and the managed import block while preserving other Caddy sites.
func (a *App) RemoveMihubCaddyConfig() error {
	if !a.HasMihubCaddyConfig() {
		return nil
	}

	caddyfile := a.Cfg.Caddyfile
	snippetDir := a.Cfg.CaddySnippetDirResolved()
	snippetFile := a.Cfg.CaddySnippetFile()
	snap := a.takeCaddySnapshot()

	_ = os.Remove(snippetFile)
	_ = os.Remove(snippetDir) // only succeeds if empty

	cleaned := ""
	if snap.hadCaddyfile {
		cleaned = StripMihubCaddyImport(string(snap.caddyfileBytes))
		if err := releaseutil.AtomicWriteFile(caddyfile, []byte(cleaned), 0o644); err != nil {
			snap.restore()
			return err
		}
	}

	hasCaddy := false
	if _, err := a.Runner.LookPath("caddy"); err == nil {
		hasCaddy = true
	}
	caddyActive := a.isServiceActive("caddy")

	if CaddyfileHasEffectiveConfig(cleaned) {
		if hasCaddy {
			if validateOut, err := a.Runner.CombinedOutput("caddy", "validate", "--config", caddyfile); err != nil {
				snap.restore()
				if strings.TrimSpace(validateOut) != "" {
					fmt.Fprintln(a.ErrOut, strings.TrimSpace(validateOut))
				}
				return fmt.Errorf("摘除 MiHub 配置后 Caddyfile 校验失败，已回滚以免影响其他站点: %s", caddyfile)
			}
			if caddyActive {
				if err := a.Runner.Run("systemctl", "reload", "caddy.service"); err != nil {
					snap.restore()
					_ = a.Runner.Run("systemctl", "reload", "caddy.service")
					return fmt.Errorf("重载 Caddy 失败，已回滚配置以保护其他站点")
				}
			}
		}
		a.logOK("已摘除 MiHub 专属 Caddy 配置片段，宿主机其余 Caddy 站点保持不变。")
		return nil
	}

	if snap.hadCaddyfile && hasCaddy && caddyActive {
		if _, err := a.Runner.CombinedOutput("caddy", "validate", "--config", caddyfile); err == nil {
			_ = a.Runner.Run("systemctl", "reload", "caddy.service")
		}
	}
	a.logOK("已摘除 MiHub 专属 Caddy 配置（%s 与 %s 中的托管块）。", snippetFile, caddyfile)
	a.logInfo("当前 %s 已无其他有效站点配置；MiHub 不会自动停用或卸载共享的 caddy 软件包。", caddyfile)
	a.logInfo("若该主机不再需要 Caddy，可自行执行: systemctl disable --now caddy")
	return nil
}

// GetCaddyVersion returns the installed Caddy version token, or "" if unavailable.
func (a *App) GetCaddyVersion() string {
	if _, err := a.Runner.LookPath("caddy"); err != nil {
		return ""
	}
	out, err := a.Runner.Output("caddy", "version")
	if err != nil {
		return ""
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// CaddyVersionSupportsShortlived returns 0 if >= v2.10, 1 if < v2.10, or 2 if unknown.
func CaddyVersionSupportsShortlived(ver string) int {
	m := caddyVerRe.FindStringSubmatch(strings.TrimSpace(ver))
	if len(m) != 3 {
		return 2
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 2
	}
	if major > 2 || (major == 2 && minor >= 10) {
		return 0
	}
	return 1
}

// InstallOfficialCaddy installs or upgrades Caddy from the official apt/dnf/yum repository.
func (a *App) InstallOfficialCaddy(forceUpgrade bool) error {
	if !forceUpgrade {
		if _, err := a.Runner.LookPath("caddy"); err == nil {
			return nil
		}
	}
	if forceUpgrade {
		a.logInfo("正在从 Caddy 官方源安装/升级 Caddy...")
	} else {
		a.logInfo("正在安装官方 Caddy...")
	}

	var script string
	if _, err := a.Runner.LookPath("apt-get"); err == nil {
		script = `set -e
export DEBIAN_FRONTEND=noninteractive
tmp_apt="$(mktemp -d)"
trap 'rm -rf "$tmp_apt"' EXIT
apt-get update -qq
apt-get install -y -qq debian-keyring debian-archive-keyring apt-transport-https curl gnupg
curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' -o "${tmp_apt}/caddy.gpg.key"
gpg --dearmor --yes -o "${tmp_apt}/caddy-stable-archive-keyring.gpg" "${tmp_apt}/caddy.gpg.key"
curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' -o "${tmp_apt}/caddy-stable.list"
install -m 0644 "${tmp_apt}/caddy-stable-archive-keyring.gpg" /usr/share/keyrings/caddy-stable-archive-keyring.gpg
install -m 0644 "${tmp_apt}/caddy-stable.list" /etc/apt/sources.list.d/caddy-stable.list
apt-get update -qq
apt-get install -y -qq caddy`
	} else if _, err := a.Runner.LookPath("dnf"); err == nil {
		if forceUpgrade {
			script = "set -e; dnf install -y 'dnf-command(copr)'; dnf copr enable -y @caddy/caddy; dnf upgrade -y caddy || dnf install -y caddy"
		} else {
			script = "set -e; dnf install -y 'dnf-command(copr)'; dnf copr enable -y @caddy/caddy; dnf install -y caddy"
		}
	} else if _, err := a.Runner.LookPath("yum"); err == nil {
		if forceUpgrade {
			script = "set -e; yum install -y yum-plugin-copr; yum copr enable -y @caddy/caddy; yum update -y caddy || yum install -y caddy"
		} else {
			script = "set -e; yum install -y yum-plugin-copr; yum copr enable -y @caddy/caddy; yum install -y caddy"
		}
	} else {
		return fmt.Errorf("当前系统不支持自动安装 Caddy（未找到 apt-get / dnf / yum），请手动安装官方最新 Caddy")
	}

	if err := a.Runner.Run("sh", "-c", script); err != nil {
		return fmt.Errorf("安装官方 Caddy 失败: %w", err)
	}
	a.logOK("官方 Caddy 就绪 (%s).", a.GetCaddyVersion())
	return nil
}

// ConfigureCaddySite configures domain-based automatic HTTPS via Caddy.
func (a *App) ConfigureCaddySite(domain, listenAddr, loginPath string) error {
	if err := ValidateDomain(domain); err != nil {
		return err
	}
	hintLoginPath := loginPath
	if hintLoginPath == "" {
		hintLoginPath = a.ReadMasterLoginPath(a.Cfg.ResolveMasterDataDir())
	}
	if err := a.CheckCaddyPortConflicts(443, listenAddr, hintLoginPath, true); err != nil {
		return err
	}
	if err := a.InstallOfficialCaddy(false); err != nil {
		return err
	}

	block := fmt.Sprintf(`%s {
    encode zstd gzip
    reverse_proxy %s {
        header_up X-Forwarded-Proto {scheme}
        header_up X-Forwarded-Host {host}
    }
}`, strings.TrimSpace(domain), listenAddr)

	if err := a.ApplyCaddyManagedBlock(block, "domain"); err != nil {
		return err
	}
	a.logOK("Caddy 已配置并重载 HTTPS 反代: https://%s -> http://%s", domain, listenAddr)
	if loginPath != "" {
		a.logOK("公网登录地址: %shttps://%s%s%s", a.bold(), domain, loginPath, a.nc())
	}
	return nil
}

// ConfigureCaddyIPHTTPS configures domainless public IP HTTPS with Let's Encrypt shortlived certificates.
func (a *App) ConfigureCaddyIPHTTPS(rawIP, portStr, listenAddr, loginPath string) error {
	cleanIP, err := ValidatePublicIP(rawIP)
	if err != nil {
		return err
	}
	port, err := ValidateHTTPSPort(portStr)
	if err != nil {
		return err
	}

	hintLoginPath := loginPath
	if hintLoginPath == "" {
		hintLoginPath = a.ReadMasterLoginPath(a.Cfg.ResolveMasterDataDir())
	}
	if err := a.CheckCaddyPortConflicts(port, listenAddr, hintLoginPath, true); err != nil {
		return err
	}
	if err := a.InstallOfficialCaddy(false); err != nil {
		return err
	}

	caddyVer := a.GetCaddyVersion()
	if CaddyVersionSupportsShortlived(caddyVer) == 1 {
		a.logWarn("当前 Caddy 版本 (%s) 低于 v2.10，Let's Encrypt IP 证书 (shortlived) 可能不被支持，尝试从官方源升级...", caddyVer)
		if upErr := a.InstallOfficialCaddy(true); upErr != nil {
			a.logWarn("自动升级 Caddy 未成功，将继续通过 caddy validate 校验实际支持情况。")
		}
		caddyVer = a.GetCaddyVersion()
	}
	if caddyVer != "" {
		a.logInfo("检测到 Caddy 版本: %s", caddyVer)
	}

	hostAddr := cleanIP
	if strings.Contains(cleanIP, ":") {
		hostAddr = "[" + cleanIP + "]"
	}

	var siteOrigin, block string
	if port == 443 {
		siteOrigin = "https://" + hostAddr
		block = fmt.Sprintf(`%s {
    tls {
        issuer acme {
            profile shortlived
        }
    }
    reverse_proxy %s
}`, siteOrigin, listenAddr)
	} else {
		siteOrigin = fmt.Sprintf("https://%s:%d", hostAddr, port)
		block = fmt.Sprintf(`%s {
    tls {
        issuer acme {
            profile shortlived
            disable_tlsalpn_challenge
        }
    }
    reverse_proxy %s
}`, siteOrigin, listenAddr)
	}

	if err := a.ApplyCaddyManagedBlock(block, "ip-shortlived"); err != nil {
		return err
	}

	if loginPath == "" {
		loginPath = hintLoginPath
	}

	a.logOK("Caddy 已配置并重载公网 IP 自动 HTTPS: %s -> http://%s", siteOrigin, listenAddr)
	cardLines := []string{
		a.styleGreen("✓ 公网 IP 自动 HTTPS 已就绪"),
		fmt.Sprintf("%s  %s", a.styleDim("面板地址"), a.styleBold(a.styleCyan(siteOrigin+loginPath))),
		boxDivider,
		a.styleYellow("! 重要运维提示"),
		fmt.Sprintf("1) 防火墙/安全组需放行 %s（HTTP-01 续签）与 HTTPS 端口 %s",
			a.styleBold("80/tcp"), a.styleBold(fmt.Sprintf("%d/tcp", port))),
		fmt.Sprintf("2) 公网 IP 证书（shortlived）有效期约 %s，由 Caddy 自动续期", a.styleBold("6.6 天")),
		fmt.Sprintf("   %s，以免触发 Let's Encrypt 7 天 5 张签发限频", a.styleBold("请勿删除 /var/lib/caddy")),
	}
	fmt.Fprintf(a.Out, "\n%s\n", a.box(defaultBoxWidth, cardLines))
	return nil
}

// ConfigureCaddyCustomCert configures Caddy HTTPS reverse proxy using user-supplied PEM files.
func (a *App) ConfigureCaddyCustomCert(rawHost, portStr, certFile, keyFile, listenAddr, loginPath string) error {
	cleanHost := strings.Trim(strings.TrimSpace(rawHost), "[]")
	certFile = strings.TrimSpace(certFile)
	keyFile = strings.TrimSpace(keyFile)

	if cleanHost == "" {
		return fmt.Errorf("请提供自定义证书对应的域名或 IP")
	}
	if strings.ContainsAny(certFile, "\r\n\"") || strings.ContainsAny(keyFile, "\r\n\"") {
		return fmt.Errorf("证书或私钥路径包含非法字符")
	}
	if !fileNonEmpty(certFile) {
		return fmt.Errorf("证书文件不存在或为空: %s", certFile)
	}
	if !fileNonEmpty(keyFile) {
		return fmt.Errorf("私钥文件不存在或为空: %s", keyFile)
	}
	if strings.ContainsAny(cleanHost, " \t\r\n{}\"") {
		return fmt.Errorf("无效的域名或 IP 格式: %s", rawHost)
	}
	if _, ipErr := netip.ParseAddr(cleanHost); ipErr != nil && !ipv4LiteralRe.MatchString(cleanHost) && !domainRe.MatchString(cleanHost) {
		return fmt.Errorf("无效的域名或 IP 格式: %s", rawHost)
	}

	if portStr == "" {
		portStr = "443"
	}
	port, err := ValidateHTTPSPort(portStr)
	if err != nil {
		return err
	}

	hintLoginPath := loginPath
	if hintLoginPath == "" {
		hintLoginPath = a.ReadMasterLoginPath(a.Cfg.ResolveMasterDataDir())
	}
	if err := a.CheckCaddyPortConflicts(port, listenAddr, hintLoginPath, true); err != nil {
		return err
	}
	if err := a.InstallOfficialCaddy(false); err != nil {
		return err
	}

	if _, err := a.Runner.CombinedOutput("id", "-u", "caddy"); err == nil {
		if _, rErr := a.Runner.CombinedOutput("su", "-s", "/bin/sh", "caddy", "-c", `test -r "$1" && test -r "$2"`, "--", "sh", certFile, keyFile); rErr != nil {
			a.logWarn("检测到 caddy 系统用户可能无权读取证书或私钥（例如文件位于 /root 下或权限为 0600 root:root）。")
			a.logWarn("如后续重载失败，建议将证书复制到 /etc/mihub/certs/ 并授予 caddy 读权限（如 chown root:caddy && chmod 0640）。")
		}
	}

	hostAddr := cleanHost
	if strings.Contains(cleanHost, ":") {
		hostAddr = "[" + cleanHost + "]"
	}
	siteOrigin := "https://" + hostAddr
	if port != 443 {
		siteOrigin = fmt.Sprintf("https://%s:%d", hostAddr, port)
	}

	block := fmt.Sprintf(`%s {
    tls "%s" "%s"
    encode zstd gzip
    reverse_proxy %s {
        header_up X-Forwarded-Proto {scheme}
        header_up X-Forwarded-Host {host}
    }
}`, siteOrigin, certFile, keyFile, listenAddr)

	if err := a.ApplyCaddyManagedBlock(block, "custom-cert"); err != nil {
		return err
	}
	if loginPath == "" {
		loginPath = a.ReadMasterLoginPath(a.Cfg.ResolveMasterDataDir())
	}

	a.logOK("Caddy 已配置并重载自定义证书 HTTPS 反代: %s -> http://%s", siteOrigin, listenAddr)
	a.logInfo("  证书路径: %s", certFile)
	a.logInfo("  私钥路径: %s", keyFile)
	if loginPath != "" {
		a.logOK("公网登录地址: %s%s%s%s", a.bold(), siteOrigin, loginPath, a.nc())
	}
	return nil
}

func (a *App) applyHTTPSOptions(opts HTTPSOptions, loginPath string) error {
	listenAddr := opts.ListenAddr
	if listenAddr == "" {
		listenAddr = a.Cfg.ResolveMasterListenAddr()
	}

	if opts.TLSCert != "" {
		customHost := opts.Domain
		if customHost == "" {
			customHost = opts.PublicIP
		}
		if customHost == "" {
			if a.IsTTY() {
				detected, _ := netutil.DetectPublicIPv4(context.Background())
				customHost = a.promptWithDefault("请输入证书绑定的域名或 IP", detected)
			} else {
				return fmt.Errorf("使用 --tls-cert / --tls-key 时请配合 --domain <domain> 或 --public-ip <ip> 指定访问主机")
			}
		}
		port := opts.HTTPSPort
		if port == "" {
			port = "443"
		}
		return a.ConfigureCaddyCustomCert(customHost, port, opts.TLSCert, opts.TLSKey, listenAddr, loginPath)
	}

	if strings.TrimSpace(opts.Domain) != "" {
		return a.ConfigureCaddySite(strings.TrimSpace(opts.Domain), listenAddr, loginPath)
	}

	if opts.IPHTTPS {
		pubIP := strings.TrimSpace(opts.PublicIP)
		if pubIP == "" {
			a.logInfo("正在自动探测公网 IPv4...")
			detected, err := netutil.DetectPublicIPv4(context.Background())
			if err != nil || detected == "" {
				return fmt.Errorf("自动探测公网 IP 失败，请通过 --public-ip <ip> 显式指定")
			}
			pubIP = detected
		}
		port := strings.TrimSpace(opts.HTTPSPort)
		if port == "" {
			port = strconv.Itoa(GenerateRandomHTTPSPort())
		}
		return a.ConfigureCaddyIPHTTPS(pubIP, port, listenAddr, loginPath)
	}

	return nil
}

func (a *App) cmdHTTPS(args []string) error {
	if err := a.requireRoot(); err != nil {
		return err
	}
	if err := a.requireSystemd(); err != nil {
		return err
	}

	opts, err := ParseHTTPSOptions(args)
	if err != nil {
		return err
	}

	listenAddr := opts.ListenAddr
	if listenAddr == "" {
		listenAddr = a.Cfg.ResolveMasterListenAddr()
		opts.ListenAddr = listenAddr
	}
	dataDir := a.Cfg.ResolveMasterDataDir()
	loginPath := a.ReadMasterLoginPath(dataDir)

	if opts.TLSCert != "" || strings.TrimSpace(opts.Domain) != "" || opts.IPHTTPS {
		return a.applyHTTPSOptions(opts, loginPath)
	}
	if a.IsTTY() {
		return a.wizardConfigureHTTPS(listenAddr, loginPath)
	}
	return fmt.Errorf("非交互终端运行 mihub https 需提供 --domain <domain>、--ip-https 或 --tls-cert/--tls-key")
}
