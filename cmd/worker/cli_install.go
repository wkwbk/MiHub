package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/releaseutil"
	"github.com/wkwbk/MiHub/internal/workerinstall"
)

type workerCmdRunner interface {
	Run(name string, args ...string) error
	LookPath(file string) (string, error)
}

type workerCmdOutputRunner interface {
	Output(name string, args ...string) ([]byte, error)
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

func (r *workerExecRunner) Output(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).Output()
}

func (r *workerExecRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

type workerInstallPaths = workerinstall.Paths

func loadWorkerInstallPaths(lookupEnv func(string) (string, bool)) workerInstallPaths {
	return workerinstall.LoadPaths(lookupEnv)
}

type workerInstallOptions struct {
	MasterURL     string
	Token         string
	Mode          string
	ListenAddr    string
	WSPath        string
	TLSCert       string
	TLSKey        string
	TLSDomain     string
	TLSSelfSigned bool
	ProxyURL      string
	TLSInsecure   bool
	WorkerID      string
	Name          string
	Region        string
	PublicHost    string
	WithSingbox   bool
	SkipXray      bool
	DryRun        bool
	GitHubProxy   string
	LocalBin      bool
	Repo          string
	Version       string
}

type workerCLI struct {
	Out            io.Writer
	ErrOut         io.Writer
	HTTPClient     *http.Client
	Runner         workerCmdRunner
	IsRoot         func() bool
	GOOS           string
	GOARCH         string
	LookupEnv      func(string) (string, bool)
	Paths          workerInstallPaths
	DetectIPv4Func func(context.Context) (string, error)
	DetectIPv6Func func(context.Context) (string, error)
}

var errWorkerHelpRequested = errors.New("help requested")

func newDefaultWorkerCLI() *workerCLI {
	return &workerCLI{
		Out:        os.Stdout,
		ErrOut:     os.Stderr,
		HTTPClient: netutil.NewPooledHTTPClient(60 * time.Second),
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
	return workerinstall.DetectLinuxArch(c.GOARCH)
}

func splitWorkerFlag(arg string) (name, val string, hasInline bool) {
	return workerinstall.SplitFlagArg(arg)
}

func consumeWorkerFlagVal(args []string, idx int, inline string, hasInline bool) (string, int, error) {
	return workerinstall.ConsumeFlagValue(args, idx, inline, hasInline)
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
		MasterURL:     envGet("MIHUB_MASTER_URL", ""),
		Token:         envGet("MIHUB_WORKER_TOKEN", ""),
		Mode:          envGet("MIHUB_WORKER_MODE", ""),
		ListenAddr:    envGet("MIHUB_WORKER_LISTEN", ""),
		WSPath:        envGet("MIHUB_WORKER_WS_PATH", "/ws"),
		TLSCert:       envGet("MIHUB_WORKER_TLS_CERT", ""),
		TLSKey:        envGet("MIHUB_WORKER_TLS_KEY", ""),
		TLSDomain:     envGet("MIHUB_WORKER_TLS_DOMAIN", ""),
		TLSSelfSigned: envGet("MIHUB_WORKER_TLS_SELF_SIGNED", "") == "true",
		ProxyURL:      envGet("MIHUB_PROXY", ""),
		TLSInsecure:   envGet("MIHUB_TLS_INSECURE", "") == "true",
		WorkerID:      envGet("MIHUB_WORKER_ID", ""),
		Name:          envGet("MIHUB_WORKER_NAME", defaultName),
		Region:        envGet("MIHUB_WORKER_REGION", "AUTO"),
		PublicHost:    envGet("MIHUB_PUBLIC_HOST", ""),
		DryRun:        envGet("MIHUB_WORKER_DRY_RUN", "") == "true",
		GitHubProxy:   envGet("MIHUB_GITHUB_PROXY", ""),
		Repo:          envGet("MIHUB_REPO", releaseutil.RepoMiHub),
		Version:       envGet("MIHUB_VERSION", "latest"),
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
	return workerinstall.ReadEnvValueTrimmed(filePath, key)
}

func buildDefaultWorkerID(workerName, hostName, publicHost, machineID string) string {
	return workerinstall.BuildDefaultWorkerIDWithMachineID(workerName, hostName, publicHost, machineID)
}

func (c *workerCLI) detectPublicIPv4(ctx context.Context) (string, error) {
	if c.DetectIPv4Func != nil {
		return c.DetectIPv4Func(ctx)
	}
	return netutil.DetectPublicIPv4(ctx)
}

func (c *workerCLI) detectPublicIPv6(ctx context.Context) (string, error) {
	if c.DetectIPv6Func != nil {
		return c.DetectIPv6Func(ctx)
	}
	return netutil.DetectPublicIPv6(ctx)
}

func (c *workerCLI) runInstallPreflightHints(ctx context.Context, opts workerInstallOptions) {
	if !opts.DryRun && opts.Mode != "listen" && strings.TrimSpace(opts.MasterURL) != "" {
		base := strings.TrimRight(strings.TrimSpace(opts.MasterURL), "/")
		healthURL := base + "/healthz"
		tr := &http.Transport{}
		if opts.TLSInsecure {
			tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		}
		if pRaw := strings.TrimSpace(opts.ProxyURL); pRaw != "" {
			if pURL, pErr := url.Parse(pRaw); pErr == nil {
				tr.Proxy = http.ProxyURL(pURL)
			}
		}
		client := &http.Client{Timeout: 5 * time.Second, Transport: tr}
		pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, rErr := http.NewRequestWithContext(pCtx, http.MethodGet, healthURL, nil)
		if rErr == nil {
			resp, doErr := client.Do(req)
			if doErr != nil {
				c.logInfo("警告: 安装前预检未能访问 Master (%s): %v（将继续安装，请确认网络与端口放行）", healthURL, doErr)
			} else {
				_ = resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 500 {
					c.logInfo("Master 连通性预检通过 (%s -> HTTP %d)。", healthURL, resp.StatusCode)
				} else {
					c.logInfo("警告: Master 健康检查返回异常状态码 HTTP %d (%s)。", resp.StatusCode, healthURL)
				}
			}
		}
		cancel()
		tr.CloseIdleConnections()
	}

	if rawCC, err := os.ReadFile("/proc/sys/net/ipv4/tcp_congestion_control"); err == nil {
		cc := strings.TrimSpace(string(rawCC))
		if cc != "" && cc != "bbr" {
			c.logInfo("提示: 当前 TCP 拥塞控制算法为 %q（非 bbr），开启 BBR 可提升跨境传输吞吐与稳定性。", cc)
		}
	}

	if c.Runner != nil {
		_, nftErr := c.Runner.LookPath("nft")
		_, iptErr := c.Runner.LookPath("iptables")
		if nftErr != nil && iptErr != nil {
			c.logInfo("提示: 未检测到 nftables (nft) 或 iptables，若需启用端口跳跃建议先安装 nftables。")
		}
		if outRunner, ok := c.Runner.(workerCmdOutputRunner); ok {
			if _, err := c.Runner.LookPath("timedatectl"); err == nil {
				if rawSync, err := outRunner.Output("timedatectl", "show", "-p", "NTPSynchronized", "--value"); err == nil {
					if strings.EqualFold(strings.TrimSpace(string(rawSync)), "no") {
						c.logInfo("提示: 系统 NTP 时间同步未开启（NTPSynchronized=no），TLS/Reality/VMess 对时钟敏感，建议执行 timedatectl set-ntp true。")
					}
				}
			}
			firewallHinted := false
			if _, err := c.Runner.LookPath("ufw"); err == nil {
				if rawUFW, err := outRunner.Output("ufw", "status"); err == nil {
					if strings.Contains(strings.ToLower(string(rawUFW)), "status: active") {
						firewallHinted = true
						if opts.Mode == "listen" {
							c.logInfo("提示: 检测到 UFW 防火墙处于开启状态，请确认已放行代理入站端口与 Worker 监听端口（%s）。", opts.ListenAddr)
						} else {
							c.logInfo("提示: 检测到 UFW 防火墙处于开启状态，请确认已放行节点入站对应端口（TCP/UDP）。")
						}
					}
				}
			}
			if !firewallHinted {
				if _, err := c.Runner.LookPath("firewall-cmd"); err == nil {
					if rawFW, err := outRunner.Output("firewall-cmd", "--state"); err == nil {
						if strings.EqualFold(strings.TrimSpace(string(rawFW)), "running") {
							if opts.Mode == "listen" {
								c.logInfo("提示: 检测到 firewalld 防火墙运行中，请确认已放行代理入站端口与 Worker 监听端口（%s）。", opts.ListenAddr)
							} else {
								c.logInfo("提示: 检测到 firewalld 防火墙运行中，请确认已放行节点入站对应端口（TCP/UDP）。")
							}
						}
					}
				}
			}
		}
	}
}

func (c *workerCLI) httpGetBytes(ctx context.Context, rawURL string, headers map[string]string, retries int) ([]byte, error) {
	return releaseutil.GetBytes(ctx, c.HTTPClient, rawURL, headers, retries, releaseutil.DefaultMaxGetBytes)
}

func (c *workerCLI) httpDownloadFile(ctx context.Context, rawURL, destPath string, retries int) error {
	return releaseutil.DownloadFile(ctx, c.HTTPClient, rawURL, destPath, map[string]string{"User-Agent": "mihub-worker-installer"}, retries, 0)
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

	asset, err := releaseutil.XrayZipAssetName("linux", arch)
	if err != nil {
		return fmt.Errorf("不支持的 Xray 架构: %s", arch)
	}

	tmpDir, err := os.MkdirTemp("", "mihub-xray-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	zipURL := releaseutil.ApplyGitHubProxyPrefix("https://github.com/"+releaseutil.RepoXray+"/releases/latest/download/"+asset, proxyPrefix)
	dgstURL := releaseutil.ApplyGitHubProxyPrefix("https://github.com/"+releaseutil.RepoXray+"/releases/latest/download/"+asset+".dgst", proxyPrefix)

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
	expectedSHA, err := releaseutil.ParseDgstSHA256(string(dgstBytes))
	if err != nil {
		return fmt.Errorf("%s.dgst 解析失败: %w", asset, err)
	}
	if err := releaseutil.VerifyFileSHA256(zipPath, expectedSHA); err != nil {
		return fmt.Errorf("SHA2-256 校验失败 (%s)，拒绝安装未验证的 Xray 压缩包: %w", asset, err)
	}
	c.logInfo("SHA2-256 校验通过: %s", asset)

	if err := releaseutil.ExtractXrayZip(zipPath, c.Paths.XrayBin, assetDir, !hasBin); err != nil {
		return err
	}
	if !hasBin {
		c.logInfo("已安装 %s。", c.Paths.XrayBin)
	}
	c.logInfo("已更新 geodata 资源至 %s。", assetDir)
	return nil
}

func extractSingboxTarGzAtomic(tarGzPath, binDest string) error {
	return releaseutil.ExtractFileFromTarGzAtomic(tarGzPath, "sing-box", binDest, 0o755, 0)
}

func (c *workerCLI) resolveSingboxDownloadURL(ctx context.Context, arch, proxyPrefix string) (string, error) {
	return releaseutil.ResolveLatestSingboxLinuxTarURL(ctx, c.HTTPClient, arch, proxyPrefix, "mihub-worker-installer")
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
	if err := c.httpDownloadFile(ctx, releaseutil.ApplyGitHubProxyPrefix(dlURL, proxyPrefix), tarPath, 3); err != nil {
		return fmt.Errorf("下载 sing-box 失败: %w", err)
	}
	if err := extractSingboxTarGzAtomic(tarPath, c.Paths.SingboxBin); err != nil {
		return err
	}
	c.logInfo("已安装 %s。", c.Paths.SingboxBin)
	return nil
}

func renderWorkerEnvFile(opts workerInstallOptions, workerID, publicHost string, p workerInstallPaths) string {
	return workerinstall.RenderWorkerEnv(workerinstall.EnvSpec{
		MasterURL:     opts.MasterURL,
		Token:         opts.Token,
		Mode:          opts.Mode,
		ListenAddr:    opts.ListenAddr,
		WSPath:        opts.WSPath,
		TLSCert:       opts.TLSCert,
		TLSKey:        opts.TLSKey,
		TLSDomain:     opts.TLSDomain,
		TLSSelfSigned: opts.TLSSelfSigned,
		ProxyURL:      opts.ProxyURL,
		TLSInsecure:   opts.TLSInsecure,
		WorkerID:      workerID,
		WorkerName:    opts.Name,
		Region:        opts.Region,
		PublicHost:    publicHost,
		GitHubProxy:   opts.GitHubProxy,
		Repo:          opts.Repo,
		DryRun:        opts.DryRun,
		Paths:         p,
	})
}

func writeWorkerEnvFileAtomic(workerEtcDir, content string) error {
	return workerinstall.WriteWorkerEnvAtomic(workerEtcDir, content)
}

func pathUnderHomeDir(p string) bool {
	return workerinstall.PathUnderHomeDir(p)
}

func renderWorkerUnitFile(workerEtcDir, workerBin string, readOnlyHome bool) string {
	return workerinstall.RenderWorkerServiceUnit(workerEtcDir, workerBin, readOnlyHome)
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
			c.logInfo("公网 IPv4 探测失败 (%v)，尝试探测公网 IPv6...", dErr)
			detectedV6, v6Err := c.detectPublicIPv6(ctx)
			if v6Err != nil {
				return fmt.Errorf("自动探测公网 IPv4/IPv6 均失败，请通过 --public-host 显式指定")
			}
			publicHost = detectedV6
			c.logInfo("检测到仅 IPv6 公网环境，已使用公网 IPv6: %s", publicHost)
		} else {
			publicHost = detected
			c.logInfo("探测到公网 IPv4: %s", publicHost)
		}
	}
	c.runInstallPreflightHints(ctx, opts)

	workerID := strings.TrimSpace(opts.WorkerID)
	if workerID == "" {
		if existingID := readWorkerEnvValue(filepath.Join(c.Paths.WorkerEtcDir, "worker.env"), "MIHUB_WORKER_ID"); existingID != "" {
			workerID = existingID
		} else {
			workerID = buildDefaultWorkerID(opts.Name, hostName, publicHost, workerinstall.ReadMachineID())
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
	envContent = workerinstall.MergePreservedWorkerEnv(filepath.Join(c.Paths.WorkerEtcDir, "worker.env"), envContent)
	if err := writeWorkerEnvFileAtomic(c.Paths.WorkerEtcDir, envContent); err != nil {
		return err
	}
	if err := os.MkdirAll(c.Paths.SystemdDir, 0o755); err != nil {
		return err
	}
	readOnlyHome := pathUnderHomeDir(opts.TLSCert) || pathUnderHomeDir(opts.TLSKey)
	unit := renderWorkerUnitFile(c.Paths.WorkerEtcDir, c.Paths.WorkerBin, readOnlyHome)
	if err := releaseutil.AtomicWriteFile(filepath.Join(c.Paths.SystemdDir, "mihub-worker.service"), []byte(unit), 0o644); err != nil {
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

func validateWorkerSafePurgePath(rawPath, label string) (string, error) {
	return workerinstall.ValidateSafePurgePath(rawPath, label)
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

	workerinstall.RemoveGlob(filepath.Join(c.Paths.WorkerEtcDir, "worker.env.tmp.*"))
	_ = os.Remove(c.Paths.WorkerBin)
	workerinstall.RemoveGlob(c.Paths.WorkerBin + ".new.*")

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
