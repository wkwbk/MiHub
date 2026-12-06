package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type workerCmdRunner interface {
	Run(name string, args ...string) error
	LookPath(file string) (string, error)
}

type workerExecRunner struct {
	out    io.Writer
	errOut io.Writer
}

func (r *workerExecRunner) Run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = r.out
	cmd.Stderr = r.errOut
	return cmd.Run()
}

func (r *workerExecRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

type workerInstallPaths struct {
	WorkerBin    string
	WorkerEtcDir string
	SystemdDir   string
	XrayBin      string
	XrayAssetDir string
	SingboxBin   string
}

func loadWorkerInstallPaths(lookupEnv func(string) (string, bool)) workerInstallPaths {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	get := func(key, fallback string) string {
		if v, ok := lookupEnv(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return fallback
	}
	return workerInstallPaths{
		WorkerBin:    get("MIHUB_WORKER_BIN", "/usr/local/bin/mihub-worker"),
		WorkerEtcDir: get("MIHUB_WORKER_ETC_DIR", "/etc/mihub-worker"),
		SystemdDir:   get("MIHUB_SYSTEMD_DIR", "/etc/systemd/system"),
		XrayBin:      get("MIHUB_XRAY_BIN", "/usr/local/bin/xray"),
		XrayAssetDir: get("MIHUB_XRAY_ASSET_DIR", "/usr/local/share/xray"),
		SingboxBin:   get("MIHUB_SINGBOX_BIN", "/usr/local/bin/sing-box"),
	}
}

type workerInstallOptions struct {
	MasterURL   string
	Token       string
	Mode        string
	ListenAddr  string
	WSPath      string
	TLSCert       string
	TLSKey        string
	TLSDomain     string
	TLSSelfSigned bool
	ProxyURL      string
	TLSInsecure bool
	WorkerID    string
	Name        string
	Region      string
	PublicHost  string
	WithSingbox bool
	SkipXray    bool
	DryRun      bool
	GitHubProxy string
	LocalBin    bool
	Repo        string
	Version     string
}

type workerCLI struct {
	Out        io.Writer
	ErrOut     io.Writer
	HTTPClient *http.Client
	Runner     workerCmdRunner
	IsRoot     func() bool
	GOOS       string
	GOARCH     string
	LookupEnv  func(string) (string, bool)
	Paths      workerInstallPaths
}

var (
	errWorkerHelpRequested = errors.New("help requested")
	workerSHA256Re         = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	workerNonSlugRe        = regexp.MustCompile(`[^a-z0-9-]+`)
	workerMultiDashRe      = regexp.MustCompile(`-+`)
	workerSingboxURLRe     = regexp.MustCompile(`https://github\.com/SagerNet/sing-box/releases/download/[^"]+linux-(amd64|arm64)\.tar\.gz`)
	workerSingboxExcludeRe = regexp.MustCompile(`fips|musl|legacy|with-lwip`)
	workerRedirectTagRe    = regexp.MustCompile(`/releases/tag/([^/?#]+)`)
)

func newDefaultWorkerCLI() *workerCLI {
	return &workerCLI{
		Out:        os.Stdout,
		ErrOut:     os.Stderr,
		HTTPClient: &http.Client{Timeout: 60 * time.Second},
		Runner:     &workerExecRunner{out: os.Stdout, errOut: os.Stderr},
		IsRoot:     func() bool { return os.Geteuid() == 0 },
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		LookupEnv:  os.LookupEnv,
		Paths:      loadWorkerInstallPaths(os.LookupEnv),
	}
}

func runWorkerCLI(subcmd string, args []string) int {
	cli := newDefaultWorkerCLI()
	var err error
	switch subcmd {
	case "install":
		err = cli.cmdInstall(args)
	case "uninstall":
		err = cli.cmdUninstall(args)
	default:
		cli.logErr("Unknown worker subcommand: %s", subcmd)
		return 2
	}
	if err != nil {
		if errors.Is(err, errWorkerHelpRequested) {
			cli.printInstallUsage(subcmd)
			return 0
		}
		cli.logErr("%v", err)
		return 1
	}
	return 0
}

func (c *workerCLI) logInfo(format string, args ...any) {
	fmt.Fprintf(c.Out, "[mihub-worker] "+format+"\n", args...)
}

func (c *workerCLI) logErr(format string, args ...any) {
	fmt.Fprintf(c.ErrOut, "[mihub-worker] ERROR: "+format+"\n", args...)
}

func (c *workerCLI) printInstallUsage(subcmd string) {
	if subcmd == "uninstall" {
		fmt.Fprintln(c.Out, `Usage:
  mihub-worker uninstall [--purge]

Options:
  --purge    Remove /etc/mihub-worker configuration directory as well`)
		return
	}
	fmt.Fprintln(c.Out, `Usage:
  mihub-worker install --master <url> --token <token> [options]
  mihub-worker install --mode listen --listen <addr> --token <token> [options]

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
  --id <id>                Unique Worker ID (default: reuse existing or stable generated ID)
  --name <name>            Display name (default: <hostname>)
  --region <tag>           Region tag (default: AUTO)
  --public-host <host>     Public IP or domain (default: auto-detect IPv4)
  --with-singbox           Install sing-box alongside xray-core
  --skip-xray              Skip xray-core auto installation
  --dry-run                Write configs only without starting proxy cores
  --local-bin              Bootstrap compatibility flag (uses current binary)
  --repo <owner/repo>      GitHub repository (pass-through compatibility)
  --version <latest|tag>   Release tag (pass-through compatibility)
  --github-proxy <prefix>  Optional GitHub proxy URL prefix`)
}

func (c *workerCLI) requireLinuxRootAndSystemd() error {
	if c.GOOS != "linux" {
		return fmt.Errorf("MiHub Worker systemd 安装与卸载仅支持 Linux 系统（当前平台: %s/%s）", c.GOOS, c.GOARCH)
	}
	if !c.IsRoot() {
		return fmt.Errorf("请使用 root 权限运行（例如使用 sudo）")
	}
	if _, err := c.Runner.LookPath("systemctl"); err != nil {
		return fmt.Errorf("当前系统未检测到 systemctl（systemd），无法托管守护进程")
	}
	return nil
}

func (c *workerCLI) detectArch() (string, error) {
	switch c.GOARCH {
	case "amd64", "x86_64":
		return "amd64", nil
	case "arm64", "aarch64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("不支持的 CPU 架构: %s（仅支持 amd64 / arm64）", c.GOARCH)
	}
}

func splitWorkerFlag(arg string) (name, val string, hasInline bool) {
	if idx := strings.IndexByte(arg, '='); idx > 0 {
		return arg[:idx], arg[idx+1:], true
	}
	return arg, "", false
}

func consumeWorkerFlagVal(args []string, idx int, inline string, hasInline bool) (string, int, error) {
	if hasInline {
		return inline, idx, nil
	}
	if idx+1 >= len(args) {
		return "", idx, fmt.Errorf("参数 %s 缺少取值", args[idx])
	}
	return args[idx+1], idx + 1, nil
}

func parseWorkerInstallOptions(args []string, lookupEnv func(string) (string, bool), defaultName string) (workerInstallOptions, error) {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	envGet := func(key, fallback string) string {
		if v, ok := lookupEnv(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return fallback
	}

	opts := workerInstallOptions{
		MasterURL:   envGet("MIHUB_MASTER_URL", ""),
		Token:       envGet("MIHUB_WORKER_TOKEN", ""),
		Mode:        envGet("MIHUB_WORKER_MODE", ""),
		ListenAddr:  envGet("MIHUB_WORKER_LISTEN", ""),
		WSPath:      envGet("MIHUB_WORKER_WS_PATH", "/ws"),
		TLSCert:       envGet("MIHUB_WORKER_TLS_CERT", ""),
		TLSKey:        envGet("MIHUB_WORKER_TLS_KEY", ""),
		TLSDomain:     envGet("MIHUB_WORKER_TLS_DOMAIN", ""),
		TLSSelfSigned: envGet("MIHUB_WORKER_TLS_SELF_SIGNED", "") == "true",
		ProxyURL:      envGet("MIHUB_PROXY", ""),
		TLSInsecure: envGet("MIHUB_TLS_INSECURE", "") == "true",
		WorkerID:    envGet("MIHUB_WORKER_ID", ""),
		Name:        envGet("MIHUB_WORKER_NAME", defaultName),
		Region:      envGet("MIHUB_WORKER_REGION", "AUTO"),
		PublicHost:  envGet("MIHUB_PUBLIC_HOST", ""),
		DryRun:      envGet("MIHUB_WORKER_DRY_RUN", "") == "true",
		GitHubProxy: envGet("MIHUB_GITHUB_PROXY", ""),
		Repo:        envGet("MIHUB_REPO", "wkwbk/MiHub"),
		Version:     envGet("MIHUB_VERSION", "latest"),
	}

	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitWorkerFlag(args[i])
		switch name {
		case "-h", "--help":
			return opts, errWorkerHelpRequested
		case "--master":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.MasterURL = v
			i = next
		case "--token":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Token = v
			i = next
		case "--mode":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Mode = v
			i = next
		case "--listen":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.ListenAddr = v
			i = next
		case "--ws-path":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.WSPath = v
			i = next
		case "--tls-cert":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.TLSCert = v
			i = next
		case "--tls-key":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.TLSKey = v
			i = next
		case "--tls-domain":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.TLSDomain = v
			i = next
		case "--tls-self-signed":
			opts.TLSSelfSigned = true
		case "--proxy":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.ProxyURL = v
			i = next
		case "--tls-insecure":
			opts.TLSInsecure = true
		case "--id":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.WorkerID = v
			i = next
		case "--name":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Name = v
			i = next
		case "--region":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Region = v
			i = next
		case "--public-host":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.PublicHost = v
			i = next
		case "--with-singbox":
			opts.WithSingbox = true
		case "--skip-xray":
			opts.SkipXray = true
		case "--dry-run":
			opts.DryRun = true
		case "--local-bin":
			opts.LocalBin = true
		case "--repo":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Repo = v
			i = next
		case "--version":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Version = v
			i = next
		case "--github-proxy":
			v, next, err := consumeWorkerFlagVal(args, i, inline, hasInline)
			if err != nil {
				return opts, err
			}
			opts.GitHubProxy = v
			i = next
		default:
			return opts, fmt.Errorf("Unknown option: %s", args[i])
		}
	}
	return opts, nil
}

func readWorkerEnvValue(filePath, key string) string {
	f, err := os.Open(filePath)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	prefix := key + "="
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

func sanitizeWorkerIDSlug(raw string) string {
	s := strings.ToLower(raw)
	s = workerNonSlugRe.ReplaceAllString(s, "-")
	s = workerMultiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 24 {
		s = s[:24]
	}
	return s
}

func readWorkerMachineID() string {
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if b, err := os.ReadFile(p); err == nil {
			if id := strings.TrimSpace(string(b)); id != "" {
				return id
			}
		}
	}
	return ""
}

func buildDefaultWorkerID(workerName, hostName, publicHost, machineID string) string {
	slug := sanitizeWorkerIDSlug(workerName)
	if slug == "" {
		slug = sanitizeWorkerIDSlug(hostName)
	}
	if slug == "" {
		slug = "node"
	}
	sum := sha256.Sum256([]byte(machineID + "|" + publicHost + "|" + workerName))
	return fmt.Sprintf("worker-%s-%s", slug, hex.EncodeToString(sum[:])[:6])
}

func (c *workerCLI) detectPublicIPv4(ctx context.Context) (string, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(dCtx context.Context, _ string, addr string) (net.Conn, error) {
			return dialer.DialContext(dCtx, "tcp4", addr)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Timeout: 5 * time.Second, Transport: tr}

	for _, endpoint := range []string{"https://api.ipify.org", "https://ifconfig.me", "https://ipv4.icanhazip.com"} {
		reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", "curl/8.0")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 128))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
			continue
		}
		if addr, err := netip.ParseAddr(strings.TrimSpace(string(body))); err == nil && addr.Is4() {
			return addr.String(), nil
		}
	}
	return "", fmt.Errorf("自动探测公网 IPv4 失败")
}

func (c *workerCLI) httpGetBytes(ctx context.Context, rawURL string, headers map[string]string, retries int) ([]byte, error) {
	if retries < 1 {
		retries = 1
	}
	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && readErr == nil {
			return body, nil
		}
		if readErr != nil {
			lastErr = readErr
		} else {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
		}
	}
	return nil, lastErr
}

func (c *workerCLI) httpDownloadFile(ctx context.Context, rawURL, destPath string, retries int) error {
	if retries < 1 {
		retries = 1
	}
	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "mihub-worker-installer")
		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			_ = resp.Body.Close()
			return err
		}
		_, copyErr := io.Copy(f, resp.Body)
		closeErr := f.Close()
		_ = resp.Body.Close()
		if copyErr != nil {
			lastErr = copyErr
			continue
		}
		if closeErr != nil {
			lastErr = closeErr
			continue
		}
		return nil
	}
	return lastErr
}

func atomicInstallWorkerFile(srcPath, destPath string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	tmpDest := destPath + ".new." + strconv.Itoa(os.Getpid())
	out, err := os.OpenFile(tmpDest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpDest)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDest)
		return err
	}
	if err := os.Chmod(tmpDest, perm); err != nil {
		_ = os.Remove(tmpDest)
		return err
	}
	if err := os.Rename(tmpDest, destPath); err != nil {
		_ = os.Remove(tmpDest)
		return err
	}
	return nil
}

func parseXrayDgstSHA256(content string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "sha2-256") && !strings.Contains(lower, "sha256") {
			continue
		}
		for _, field := range strings.Fields(line) {
			if idx := strings.LastIndexByte(field, '='); idx >= 0 {
				field = field[idx+1:]
			}
			if workerSHA256Re.MatchString(field) {
				return strings.ToLower(field), nil
			}
		}
	}
	return "", fmt.Errorf(".dgst 中未找到有效的 SHA2-256 摘要")
}

func extractXrayZipFiles(zipPath, binDest, assetDir string, installBin bool) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()

	tmpDir, err := os.MkdirTemp("", "mihub-xray-ext-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	extracted := make(map[string]string)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := path.Base(f.Name)
		if base != "xray" && base != "geoip.dat" && base != "geosite.dat" {
			continue
		}
		if _, exists := extracted[base]; exists {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		outPath := filepath.Join(tmpDir, base)
		outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(outFile, rc)
		closeErr := outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		extracted[base] = outPath
	}

	if installBin {
		binSrc, ok := extracted["xray"]
		if !ok {
			return fmt.Errorf("压缩包中未找到 xray 二进制文件")
		}
		if err := atomicInstallWorkerFile(binSrc, binDest, 0o755); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return err
	}
	for _, datName := range []string{"geoip.dat", "geosite.dat"} {
		if datSrc, ok := extracted[datName]; ok {
			if err := atomicInstallWorkerFile(datSrc, filepath.Join(assetDir, datName), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *workerCLI) hasExecutable(cmdName, fallbackPath string) bool {
	if _, err := c.Runner.LookPath(cmdName); err == nil {
		return true
	}
	info, err := os.Stat(fallbackPath)
	return err == nil && !info.IsDir()
}

func workerFileNonEmpty(pathStr string) bool {
	info, err := os.Stat(pathStr)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func (c *workerCLI) installWorkerXray(ctx context.Context, arch, proxyPrefix string) error {
	assetDir := c.Paths.XrayAssetDir
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return err
	}
	hasBin := c.hasExecutable("xray", c.Paths.XrayBin)
	hasGeo := workerFileNonEmpty(filepath.Join(assetDir, "geoip.dat")) && workerFileNonEmpty(filepath.Join(assetDir, "geosite.dat"))
	if hasBin && hasGeo {
		c.logInfo("Xray 内核与 geodata 资源已就绪，跳过安装。")
		return nil
	}

	var asset string
	switch arch {
	case "amd64":
		asset = "Xray-linux-64.zip"
	case "arm64":
		asset = "Xray-linux-arm64-v8a.zip"
	default:
		return fmt.Errorf("不支持的 Xray 架构: %s", arch)
	}

	tmpDir, err := os.MkdirTemp("", "mihub-xray-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	zipURL := applyGitHubProxyPrefix("https://github.com/XTLS/Xray-core/releases/latest/download/"+asset, proxyPrefix)
	dgstURL := applyGitHubProxyPrefix("https://github.com/XTLS/Xray-core/releases/latest/download/"+asset+".dgst", proxyPrefix)

	c.logInfo("正在下载并安装 xray-core (%s)...", asset)
	zipPath := filepath.Join(tmpDir, asset)
	if err := c.httpDownloadFile(ctx, zipURL, zipPath, 3); err != nil {
		return fmt.Errorf("下载 %s 失败: %w", asset, err)
	}

	c.logInfo("正在下载 %s.dgst 并校验 SHA2-256...", asset)
	dgstBytes, err := c.httpGetBytes(ctx, dgstURL, map[string]string{"User-Agent": "mihub-worker-installer"}, 3)
	if err != nil {
		return fmt.Errorf("下载 %s.dgst 失败: %w", asset, err)
	}
	expectedSHA, err := parseXrayDgstSHA256(string(dgstBytes))
	if err != nil {
		return fmt.Errorf("%s.dgst 解析失败: %w", asset, err)
	}
	if err := verifyFileSHA256(zipPath, expectedSHA); err != nil {
		return fmt.Errorf("SHA2-256 校验失败 (%s)，拒绝安装未验证的 Xray 压缩包: %w", asset, err)
	}
	c.logInfo("SHA2-256 校验通过: %s", asset)

	if err := extractXrayZipFiles(zipPath, c.Paths.XrayBin, assetDir, !hasBin); err != nil {
		return err
	}
	if !hasBin {
		c.logInfo("已安装 %s。", c.Paths.XrayBin)
	}
	c.logInfo("已更新 geodata 资源至 %s。", assetDir)
	return nil
}

func extractSingboxTarGzAtomic(tarGzPath, binDest string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()

	tmpDir, err := os.MkdirTemp("", "mihub-sb-ext-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if path.Base(hdr.Name) != "sing-box" {
			continue
		}
		outPath := filepath.Join(tmpDir, "sing-box")
		outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(outFile, tr)
		closeErr := outFile.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		return atomicInstallWorkerFile(outPath, binDest, 0o755)
	}
	return fmt.Errorf("压缩包中未找到 sing-box 二进制文件")
}

func (c *workerCLI) resolveSingboxDownloadURL(ctx context.Context, arch, proxyPrefix string) (string, error) {
	apiURL := "https://api.github.com/repos/SagerNet/sing-box/releases/latest"
	candidates := []string{apiURL}
	if proxied := applyGitHubProxyPrefix(apiURL, proxyPrefix); proxied != apiURL {
		candidates = append(candidates, proxied)
	}
	headers := map[string]string{
		"Accept":     "application/vnd.github+json",
		"User-Agent": "mihub-worker-installer",
	}

	for _, candidate := range candidates {
		body, err := c.httpGetBytes(ctx, candidate, headers, 1)
		if err != nil {
			continue
		}
		for _, m := range workerSingboxURLRe.FindAllStringSubmatch(string(body), -1) {
			if len(m) >= 2 && m[1] == arch && !workerSingboxExcludeRe.MatchString(m[0]) {
				return m[0], nil
			}
		}
	}

	latestURL := applyGitHubProxyPrefix("https://github.com/SagerNet/sing-box/releases/latest", proxyPrefix)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, latestURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", "mihub-worker-installer")
		if resp, doErr := c.HTTPClient.Do(req); doErr == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.Request != nil && resp.Request.URL != nil {
				if m := workerRedirectTagRe.FindStringSubmatch(resp.Request.URL.Path); len(m) == 2 {
					tag := m[1]
					ver := strings.TrimPrefix(tag, "v")
					return fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-linux-%s.tar.gz", tag, ver, arch), nil
				}
			}
		}
	}
	return "", fmt.Errorf("未能解析 sing-box linux-%s.tar.gz 下载地址", arch)
}

func (c *workerCLI) installWorkerSingbox(ctx context.Context, arch, proxyPrefix string) error {
	if c.hasExecutable("sing-box", c.Paths.SingboxBin) {
		c.logInfo("sing-box 内核已存在，跳过安装。")
		return nil
	}

	dlURL, err := c.resolveSingboxDownloadURL(ctx, arch, proxyPrefix)
	if err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "mihub-sb-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	c.logInfo("正在下载并安装 sing-box (%s)...", arch)
	tarPath := filepath.Join(tmpDir, "sing-box.tar.gz")
	if err := c.httpDownloadFile(ctx, applyGitHubProxyPrefix(dlURL, proxyPrefix), tarPath, 3); err != nil {
		return fmt.Errorf("下载 sing-box 失败: %w", err)
	}
	if err := extractSingboxTarGzAtomic(tarPath, c.Paths.SingboxBin); err != nil {
		return err
	}
	c.logInfo("已安装 %s。", c.Paths.SingboxBin)
	return nil
}

func renderWorkerEnvFile(opts workerInstallOptions, workerID, publicHost string, p workerInstallPaths) string {
	wsPath := strings.TrimSpace(opts.WSPath)
	if wsPath == "" {
		wsPath = "/ws"
	}
	return fmt.Sprintf(`MIHUB_MASTER_URL=%s
MIHUB_WORKER_TOKEN=%s
MIHUB_WORKER_MODE=%s
MIHUB_WORKER_LISTEN=%s
MIHUB_WORKER_WS_PATH=%s
MIHUB_WORKER_TLS_CERT=%s
MIHUB_WORKER_TLS_KEY=%s
MIHUB_WORKER_TLS_DOMAIN=%s
MIHUB_WORKER_TLS_SELF_SIGNED=%t
MIHUB_PROXY=%s
MIHUB_TLS_INSECURE=%t
MIHUB_WORKER_ID=%s
MIHUB_WORKER_NAME=%s
MIHUB_WORKER_REGION=%s
MIHUB_PUBLIC_HOST=%s
MIHUB_XRAY_CONFIG=%s/xray-config.json
MIHUB_XRAY_BIN=%s
XRAY_LOCATION_ASSET=%s
MIHUB_SINGBOX_CONFIG=%s/singbox-config.json
MIHUB_SINGBOX_BIN=%s
MIHUB_CERTS_DIR=%s/certs
MIHUB_GITHUB_PROXY=%s
MIHUB_WORKER_DRY_RUN=%t
`, opts.MasterURL, opts.Token, opts.Mode, opts.ListenAddr, wsPath, opts.TLSCert, opts.TLSKey, opts.TLSDomain, opts.TLSSelfSigned, opts.ProxyURL, opts.TLSInsecure,
		workerID, opts.Name, opts.Region, publicHost,
		p.WorkerEtcDir, p.XrayBin, p.XrayAssetDir, p.WorkerEtcDir, p.SingboxBin, p.WorkerEtcDir,
		opts.GitHubProxy, opts.DryRun)
}

func writeWorkerEnvFileAtomic(workerEtcDir, content string) error {
	if err := os.MkdirAll(workerEtcDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(workerEtcDir, 0o700); err != nil {
		return err
	}
	certsDir := filepath.Join(workerEtcDir, "certs")
	if err := os.MkdirAll(certsDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(certsDir, 0o700); err != nil {
		return err
	}

	envPath := filepath.Join(workerEtcDir, "worker.env")
	tmpPath := fmt.Sprintf("%s.tmp.%d", envPath, os.Getpid())
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, envPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func pathUnderHomeDir(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	clean := filepath.Clean(trimmed)
	return clean == "/root" || strings.HasPrefix(clean, "/root/") ||
		clean == "/home" || strings.HasPrefix(clean, "/home/") ||
		clean == "/run/user" || strings.HasPrefix(clean, "/run/user/")
}

func renderWorkerUnitFile(workerEtcDir, workerBin string, readOnlyHome bool) string {
	protectHome := "true"
	if readOnlyHome {
		protectHome = "read-only"
	}
	return fmt.Sprintf(`[Unit]
Description=MiHub Headless Worker Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=%s
EnvironmentFile=%s/worker.env
ExecStart=%s
Restart=always
RestartSec=3
LimitNOFILE=65536
PrivateTmp=true
ProtectHome=%s
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
`, workerEtcDir, workerEtcDir, workerBin, protectHome)
}

func (c *workerCLI) cmdInstall(args []string) error {
	if err := c.requireLinuxRootAndSystemd(); err != nil {
		return err
	}
	hostName, _ := os.Hostname()
	opts, err := parseWorkerInstallOptions(args, c.LookupEnv, hostName)
	if err != nil {
		return err
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		if strings.TrimSpace(opts.ListenAddr) != "" && strings.TrimSpace(opts.MasterURL) == "" {
			mode = "listen"
		} else {
			mode = "pull"
		}
	}
	opts.Mode = mode
	if mode != "pull" && mode != "listen" {
		return fmt.Errorf("无效的 --mode %q（仅支持 pull 或 listen）", mode)
	}
	if strings.TrimSpace(opts.Token) == "" {
		return fmt.Errorf("必须提供 --token 与 --master（pull 模式）或 --listen（listen 模式）")
	}
	if mode == "pull" && strings.TrimSpace(opts.MasterURL) == "" {
		return fmt.Errorf("pull 模式下必须提供 --master 与 --token 参数（或 MIHUB_MASTER_URL / MIHUB_WORKER_TOKEN 环境变量）")
	}
	if mode == "listen" && strings.TrimSpace(opts.ListenAddr) == "" {
		return fmt.Errorf("listen 模式下必须提供 --listen 参数（或 MIHUB_WORKER_LISTEN 环境变量）")
	}
	if (strings.TrimSpace(opts.TLSCert) == "") != (strings.TrimSpace(opts.TLSKey) == "") {
		return fmt.Errorf("--tls-cert 与 --tls-key 必须成对配置")
	}
	if strings.TrimSpace(opts.TLSCert) != "" {
		if absCert, err := filepath.Abs(strings.TrimSpace(opts.TLSCert)); err == nil {
			opts.TLSCert = absCert
		}
		if absKey, err := filepath.Abs(strings.TrimSpace(opts.TLSKey)); err == nil {
			opts.TLSKey = absKey
		}
	}

	arch, err := c.detectArch()
	if err != nil {
		return err
	}

	ctx := context.Background()
	publicHost := strings.TrimSpace(opts.PublicHost)
	if publicHost == "" {
		c.logInfo("正在自动探测公网 IPv4...")
		detected, dErr := c.detectPublicIPv4(ctx)
		if dErr != nil {
			return fmt.Errorf("自动探测公网 IPv4 失败，请通过 --public-host 显式指定")
		}
		publicHost = detected
		c.logInfo("探测到公网 IPv4: %s", publicHost)
	}

	workerID := strings.TrimSpace(opts.WorkerID)
	if workerID == "" {
		if existingID := readWorkerEnvValue(filepath.Join(c.Paths.WorkerEtcDir, "worker.env"), "MIHUB_WORKER_ID"); existingID != "" {
			workerID = existingID
		} else {
			workerID = buildDefaultWorkerID(opts.Name, hostName, publicHost, readWorkerMachineID())
		}
	}

	if !opts.SkipXray && !opts.DryRun {
		if err := c.installWorkerXray(ctx, arch, opts.GitHubProxy); err != nil {
			return err
		}
	}
	if opts.WithSingbox && !opts.DryRun {
		if err := c.installWorkerSingbox(ctx, arch, opts.GitHubProxy); err != nil {
			return err
		}
	}

	envContent := renderWorkerEnvFile(opts, workerID, publicHost, c.Paths)
	if err := writeWorkerEnvFileAtomic(c.Paths.WorkerEtcDir, envContent); err != nil {
		return err
	}
	if err := os.MkdirAll(c.Paths.SystemdDir, 0o755); err != nil {
		return err
	}
	readOnlyHome := pathUnderHomeDir(opts.TLSCert) || pathUnderHomeDir(opts.TLSKey)
	unit := renderWorkerUnitFile(c.Paths.WorkerEtcDir, c.Paths.WorkerBin, readOnlyHome)
	if err := os.WriteFile(filepath.Join(c.Paths.SystemdDir, "mihub-worker.service"), []byte(unit), 0o644); err != nil {
		return err
	}

	if err := c.Runner.Run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	if err := c.Runner.Run("systemctl", "enable", "mihub-worker.service"); err != nil {
		return err
	}
	if err := c.Runner.Run("systemctl", "restart", "mihub-worker.service"); err != nil {
		return err
	}
	_ = c.Runner.Run("systemctl", "status", "mihub-worker.service", "--no-pager", "-l")

	c.logInfo("MiHub Worker 已安装并启动！")
	c.logInfo("  Worker ID  : %s", workerID)
	c.logInfo("  名称/地区  : %s (%s)", opts.Name, opts.Region)
	c.logInfo("  公网地址   : %s", publicHost)
	c.logInfo("  卸载命令   : %s uninstall [--purge]", c.Paths.WorkerBin)
	return nil
}

var workerProtectedDirs = map[string]struct{}{
	"/": {}, "/bin": {}, "/boot": {}, "/dev": {}, "/etc": {}, "/home": {},
	"/lib": {}, "/lib64": {}, "/opt": {}, "/proc": {}, "/root": {}, "/run": {},
	"/sbin": {}, "/sys": {}, "/tmp": {}, "/usr": {}, "/usr/local": {},
	"/usr/local/bin": {}, "/var": {}, "/var/lib": {},
}

func isWorkerProtectedDir(cleaned string) bool {
	if _, ok := workerProtectedDirs[cleaned]; ok {
		return true
	}
	if vol := filepath.VolumeName(cleaned); vol != "" {
		rest := strings.TrimPrefix(cleaned, vol)
		if rest == "" || rest == `\` || rest == "/" {
			return true
		}
	}
	return false
}

func validateWorkerSafePurgePath(rawPath, label string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("拒绝删除非绝对或为空的%s: <empty>", label)
	}
	var canonical string
	if strings.HasPrefix(trimmed, "/") {
		canonical = path.Clean(trimmed)
	} else if filepath.IsAbs(trimmed) {
		canonical = filepath.Clean(trimmed)
	} else {
		return "", fmt.Errorf("拒绝删除非绝对或为空的%s: %s", label, trimmed)
	}
	if isWorkerProtectedDir(canonical) {
		return "", fmt.Errorf("拒绝删除受保护的系统目录 (%s): %s", label, canonical)
	}
	if resolved, err := filepath.EvalSymlinks(canonical); err == nil {
		cleanResolved := resolved
		if strings.HasPrefix(cleanResolved, "/") {
			cleanResolved = path.Clean(cleanResolved)
		} else {
			cleanResolved = filepath.Clean(cleanResolved)
		}
		if isWorkerProtectedDir(cleanResolved) {
			return "", fmt.Errorf("拒绝删除受保护的系统目录 (%s): %s -> %s", label, canonical, cleanResolved)
		}
	}
	return canonical, nil
}

func (c *workerCLI) cmdUninstall(args []string) error {
	if err := c.requireLinuxRootAndSystemd(); err != nil {
		return err
	}
	purge := false
	for _, a := range args {
		switch a {
		case "-h", "--help":
			return errWorkerHelpRequested
		case "--purge":
			purge = true
		default:
			return fmt.Errorf("Unknown uninstall option: %s", a)
		}
	}

	_ = c.Runner.Run("systemctl", "stop", "mihub-worker.service")
	_ = c.Runner.Run("systemctl", "disable", "mihub-worker.service")
	_ = os.Remove(filepath.Join(c.Paths.SystemdDir, "mihub-worker.service"))

	if matches, err := filepath.Glob(filepath.Join(c.Paths.WorkerEtcDir, "worker.env.tmp.*")); err == nil {
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}
	_ = os.Remove(c.Paths.WorkerBin)
	if matches, err := filepath.Glob(c.Paths.WorkerBin + ".new.*"); err == nil {
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}

	_ = c.Runner.Run("systemctl", "daemon-reload")
	_ = c.Runner.Run("systemctl", "reset-failed", "mihub-worker.service")

	if purge {
		canonicalEtc, err := validateWorkerSafePurgePath(c.Paths.WorkerEtcDir, "Worker 配置目录")
		if err != nil {
			return err
		}
		if err := os.RemoveAll(canonicalEtc); err != nil {
			return err
		}
		c.logInfo("已卸载 mihub-worker 服务、二进制文件及配置目录 (%s)。", canonicalEtc)
	} else {
		c.logInfo("已卸载 mihub-worker 服务与二进制文件（已保留 %s，如需清理请追加 --purge）。", c.Paths.WorkerEtcDir)
	}
	c.logInfo("提示：共享代理内核（%s / %s）与宿主 Web 服务未受影响；如确认不再复用可自行手动删除。", c.Paths.XrayBin, c.Paths.SingboxBin)
	return nil
}
