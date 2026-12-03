package ctl

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// CmdRunner abstracts external command execution for testability.
type CmdRunner interface {
	Run(name string, args ...string) error
	Output(name string, args ...string) (string, error)
	CombinedOutput(name string, args ...string) (string, error)
	RunAttached(name string, args ...string) error
	LookPath(file string) (string, error)
}

type execRunner struct {
	in  io.Reader
	out io.Writer
	err io.Writer
}

func (r *execRunner) Run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = r.out
	cmd.Stderr = r.err
	cmd.Stdin = r.in
	return cmd.Run()
}

func (r *execRunner) Output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (r *execRunner) CombinedOutput(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *execRunner) RunAttached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = r.in
	cmd.Stdout = r.out
	cmd.Stderr = r.err
	return cmd.Run()
}

func (r *execRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

// Options configures a ctl App instance.
type Options struct {
	Version      string
	Cfg          *Config
	In           io.Reader
	Out          io.Writer
	ErrOut       io.Writer
	HTTPClient   *http.Client
	Runner       CmdRunner
	IsRoot       func() bool
	GOOS         string
	GOARCH       string
	IsTTY        func() bool
	ColorEnabled *bool
}

// App implements the MiHub operations CLI (`mihub-master ctl`).
type App struct {
	Version      string
	Cfg          *Config
	In           io.Reader
	Out          io.Writer
	ErrOut       io.Writer
	HTTPClient   *http.Client
	Runner       CmdRunner
	IsRoot       func() bool
	GOOS         string
	GOARCH       string
	IsTTY        func() bool
	ColorEnabled bool
}

// NewApp constructs an App with production defaults for any unset fields.
func NewApp(opts Options) *App {
	cfg := opts.Cfg
	if cfg == nil {
		cfg = LoadConfig(os.LookupEnv)
	}
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = os.Stderr
	}
	runner := opts.Runner
	if runner == nil {
		runner = &execRunner{in: in, out: out, err: errOut}
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	isRoot := opts.IsRoot
	if isRoot == nil {
		isRoot = func() bool {
			return os.Geteuid() == 0
		}
	}
	isTTY := opts.IsTTY
	if isTTY == nil {
		isTTY = func() bool {
			return isCharDevice(in) && isCharDevice(out)
		}
	}
	color := false
	if opts.ColorEnabled != nil {
		color = *opts.ColorEnabled
	} else if isCharDevice(out) && os.Getenv("TERM") != "dumb" {
		color = true
	}
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "1.1.1-dev"
	}
	return &App{
		Version:      ver,
		Cfg:          cfg,
		In:           in,
		Out:          out,
		ErrOut:       errOut,
		HTTPClient:   httpClient,
		Runner:       runner,
		IsRoot:       isRoot,
		GOOS:         goos,
		GOARCH:       goarch,
		IsTTY:        isTTY,
		ColorEnabled: color,
	}
}

func isCharDevice(v any) bool {
	f, ok := v.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func (a *App) ansi(code string) string {
	if !a.ColorEnabled {
		return ""
	}
	return code
}

func (a *App) red() string    { return a.ansi("\033[0;31m") }
func (a *App) green() string  { return a.ansi("\033[0;32m") }
func (a *App) yellow() string { return a.ansi("\033[0;33m") }
func (a *App) cyan() string   { return a.ansi("\033[0;36m") }
func (a *App) bold() string   { return a.ansi("\033[1m") }
func (a *App) dim() string    { return a.ansi("\033[2m") }
func (a *App) nc() string     { return a.ansi("\033[0m") }

func (a *App) logInfo(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(a.Out, "%s[mihub]%s %s\n", a.cyan(), a.nc(), msg)
}

func (a *App) logOK(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(a.Out, "%s[mihub]%s %s\n", a.green(), a.nc(), msg)
}

func (a *App) logWarn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(a.Out, "%s[mihub] WARN:%s %s\n", a.yellow(), a.nc(), msg)
}

func (a *App) logErr(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(a.ErrOut, "%s[mihub] ERROR:%s %s\n", a.red(), a.nc(), msg)
}

func (a *App) requireLinux() error {
	if a.GOOS != "linux" {
		return fmt.Errorf("MiHub systemd 运维管理仅支持 Linux 系统（当前平台: %s/%s）", a.GOOS, a.GOARCH)
	}
	return nil
}

func (a *App) requireRoot() error {
	if err := a.requireLinux(); err != nil {
		return err
	}
	if !a.IsRoot() {
		return fmt.Errorf("请使用 root 权限运行此命令（例如加上 sudo）")
	}
	return nil
}

func (a *App) requireSystemd() error {
	if err := a.requireLinux(); err != nil {
		return err
	}
	if _, err := a.Runner.LookPath("systemctl"); err != nil {
		return fmt.Errorf("当前 Linux 环境未检测到 systemctl（systemd），无法托管守护进程")
	}
	return nil
}

func (a *App) detectArch() (string, error) {
	switch a.GOARCH {
	case "amd64", "x86_64":
		return "amd64", nil
	case "arm64", "aarch64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("不支持的 CPU 架构: %s（仅支持 amd64 / arm64）", a.GOARCH)
	}
}

// Run dispatches `mihub-master ctl ...` subcommands and returns an exit code.
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		if a.IsTTY() {
			if err := a.cmdMenu(); err != nil {
				a.logErr("%v", err)
				return 1
			}
			return 0
		}
		a.printUsage()
		return 1
	}

	sub := args[0]
	rest := args[1:]

	var err error
	switch sub {
	case "menu":
		err = a.cmdMenu()
	case "master":
		err = a.cmdMaster(rest)
	case "worker":
		err = a.cmdWorker(rest)
	case "https":
		err = a.cmdHTTPS(rest)
	case "upgrade":
		err = a.cmdUpgrade(rest)
	case "status":
		err = a.cmdStatus(rest)
	case "logs":
		err = a.cmdLogs(rest)
	case "reset-password":
		err = a.cmdMasterDBAction("reset-password", rest)
	case "reset-path":
		err = a.cmdMasterDBAction("reset-path", rest)
	case "disable-2fa":
		err = a.cmdMasterDBAction("disable-2fa", rest)
	case "disable-tls":
		err = a.cmdDisableTLS(rest)
	case "start", "stop", "restart":
		err = a.cmdServiceAction(sub, rest)
	case "uninstall":
		err = a.cmdUninstall(rest)
	case "version", "-v", "--version":
		a.cmdVersion()
		return 0
	case "-h", "--help", "help":
		a.printUsage()
		return 0
	default:
		a.logErr("Unknown subcommand: %s", sub)
		a.printUsage()
		return 1
	}

	if err != nil {
		if err == errHelpRequested {
			a.printUsage()
			return 0
		}
		a.logErr("%v", err)
		return 1
	}
	return 0
}

var errHelpRequested = fmt.Errorf("help requested")

func (a *App) cmdVersion() {
	fmt.Fprintf(a.Out, "mihub CLI v%s (repo=%s)\n", a.Version, a.Cfg.Repo)
}

func (a *App) printUsage() {
	fmt.Fprintf(a.Out, `MiHub Management CLI (v%s)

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
  mihub uninstall [target] [--purge]     Uninstall master|worker|all
  mihub version                          Show CLI version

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
  --repo <owner/repo>      GitHub repository (default: %s)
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
  --repo <owner/repo>      GitHub repository (default: %s)
  --version <latest|tag>   Release tag (default: latest)
  --github-proxy <prefix>  Optional GitHub proxy URL prefix
`, a.Version, a.Cfg.Repo, a.Cfg.Repo)
}

// HTTPSOptions holds parsed flags for `mihub https` and Master's HTTPS fields.
type HTTPSOptions struct {
	ListenAddr      string
	Domain          string
	IPHTTPS         bool
	IPHTTPSExplicit bool
	PublicIP        string
	HTTPSPort       string
	TLSCert         string
	TLSKey          string
}

// MasterOptions holds parsed flags for `mihub master`.
type MasterOptions struct {
	HTTPS       HTTPSOptions
	DataDir     string
	SkipCaddy   bool
	Repo        string
	Version     string
	GitHubProxy string
	HasProxy    bool
}

// WorkerOptions holds parsed flags for `mihub worker`.
type WorkerOptions struct {
	MasterURL   string
	Token       string
	WorkerID    string
	Name        string
	Region      string
	PublicHost  string
	WithSingbox bool
	SkipXray    bool
	DryRun      bool
	Repo        string
	Version     string
	GitHubProxy string
	HasProxy    bool
}

// UpgradeOptions holds parsed flags for `mihub upgrade`.
type UpgradeOptions struct {
	Target      string
	Repo        string
	Version     string
	GitHubProxy string
	HasProxy    bool
}

// LogsOptions holds parsed flags for `mihub logs`.
type LogsOptions struct {
	Target string
	Lines  int
}

// UninstallOptions holds parsed flags for `mihub uninstall`.
type UninstallOptions struct {
	Target string
	Purge  bool
}

func splitFlagArg(arg string) (flagName string, inlineVal string, hasInline bool) {
	if idx := strings.IndexByte(arg, '='); idx > 0 {
		return arg[:idx], arg[idx+1:], true
	}
	return arg, "", false
}

func consumeFlagValue(args []string, idx int, inlineVal string, hasInline bool) (string, int, error) {
	if hasInline {
		return inlineVal, idx, nil
	}
	if idx+1 >= len(args) {
		return "", idx, fmt.Errorf("参数 %s 缺少取值", args[idx])
	}
	return args[idx+1], idx + 1, nil
}

func validateHTTPSFlags(h *HTTPSOptions) error {
	if (h.TLSCert != "" && h.TLSKey == "") || (h.TLSCert == "" && h.TLSKey != "") {
		return fmt.Errorf("--tls-cert 与 --tls-key 必须同时提供")
	}
	if h.TLSCert != "" && h.IPHTTPSExplicit {
		return fmt.Errorf("--tls-cert / --tls-key 不能与 --ip-https 同时指定")
	}
	if h.Domain != "" && h.IPHTTPSExplicit {
		return fmt.Errorf("--domain 与 --ip-https 不能同时指定")
	}
	if h.Domain != "" && h.PublicIP != "" {
		return fmt.Errorf("--domain 与 --public-ip 不能同时指定")
	}
	if h.TLSCert == "" && h.PublicIP != "" {
		h.IPHTTPS = true
	}
	return nil
}

// ParseHTTPSOptions parses and validates arguments for `mihub https`.
func ParseHTTPSOptions(args []string) (HTTPSOptions, error) {
	var opts HTTPSOptions
	for i := 0; i < len(args); i++ {
		name, inlineVal, hasInline := splitFlagArg(args[i])
		switch name {
		case "-h", "--help":
			return opts, errHelpRequested
		case "--domain":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Domain = v
			i = next
		case "--ip-https":
			opts.IPHTTPS = true
			opts.IPHTTPSExplicit = true
		case "--public-ip":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.PublicIP = v
			i = next
		case "--https-port":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.HTTPSPort = v
			i = next
		case "--tls-cert":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.TLSCert = v
			i = next
		case "--tls-key":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.TLSKey = v
			i = next
		case "--listen":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.ListenAddr = v
			i = next
		default:
			return opts, fmt.Errorf("Unknown https option: %s", args[i])
		}
	}
	if err := validateHTTPSFlags(&opts); err != nil {
		return opts, err
	}
	return opts, nil
}

// ParseMasterOptions parses and validates arguments for `mihub master`.
func ParseMasterOptions(args []string, defaultData string) (MasterOptions, error) {
	opts := MasterOptions{DataDir: defaultData}
	for i := 0; i < len(args); i++ {
		name, inlineVal, hasInline := splitFlagArg(args[i])
		switch name {
		case "-h", "--help":
			return opts, errHelpRequested
		case "--listen":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.HTTPS.ListenAddr = v
			i = next
		case "--data-dir":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.DataDir = v
			i = next
		case "--domain":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.HTTPS.Domain = v
			i = next
		case "--ip-https":
			opts.HTTPS.IPHTTPS = true
			opts.HTTPS.IPHTTPSExplicit = true
		case "--public-ip":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.HTTPS.PublicIP = v
			i = next
		case "--https-port":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.HTTPS.HTTPSPort = v
			i = next
		case "--tls-cert":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.HTTPS.TLSCert = v
			i = next
		case "--tls-key":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.HTTPS.TLSKey = v
			i = next
		case "--skip-caddy":
			opts.SkipCaddy = true
		case "--repo":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Repo = v
			i = next
		case "--version":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Version = v
			i = next
		case "--github-proxy":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.GitHubProxy = v
			opts.HasProxy = true
			i = next
		default:
			return opts, fmt.Errorf("Unknown master option: %s", args[i])
		}
	}
	if err := validateHTTPSFlags(&opts.HTTPS); err != nil {
		return opts, err
	}
	return opts, nil
}

// ParseWorkerOptions parses arguments for `mihub worker`.
func ParseWorkerOptions(args []string, defaultName string) (WorkerOptions, error) {
	opts := WorkerOptions{
		Name:   defaultName,
		Region: "AUTO",
	}
	for i := 0; i < len(args); i++ {
		name, inlineVal, hasInline := splitFlagArg(args[i])
		switch name {
		case "-h", "--help":
			return opts, errHelpRequested
		case "--master":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.MasterURL = v
			i = next
		case "--token":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Token = v
			i = next
		case "--id":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.WorkerID = v
			i = next
		case "--name":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Name = v
			i = next
		case "--region":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Region = v
			i = next
		case "--public-host":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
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
		case "--repo":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Repo = v
			i = next
		case "--version":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Version = v
			i = next
		case "--github-proxy":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.GitHubProxy = v
			opts.HasProxy = true
			i = next
		default:
			return opts, fmt.Errorf("Unknown worker option: %s", args[i])
		}
	}
	return opts, nil
}

// ParseUpgradeOptions parses arguments for `mihub upgrade`.
func ParseUpgradeOptions(args []string) (UpgradeOptions, error) {
	opts := UpgradeOptions{Target: "all"}
	for i := 0; i < len(args); i++ {
		name, inlineVal, hasInline := splitFlagArg(args[i])
		switch name {
		case "-h", "--help":
			return opts, errHelpRequested
		case "worker", "master", "all":
			opts.Target = name
		case "--repo":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Repo = v
			i = next
		case "--version":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.Version = v
			i = next
		case "--github-proxy":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			opts.GitHubProxy = v
			opts.HasProxy = true
			i = next
		default:
			return opts, fmt.Errorf("Unknown upgrade option: %s", args[i])
		}
	}
	return opts, nil
}

// ParseLogsOptions parses arguments for `mihub logs`.
func ParseLogsOptions(args []string) (LogsOptions, error) {
	opts := LogsOptions{Lines: 80}
	for i := 0; i < len(args); i++ {
		name, inlineVal, hasInline := splitFlagArg(args[i])
		switch name {
		case "-h", "--help":
			return opts, errHelpRequested
		case "worker", "master":
			opts.Target = name
		case "-n", "--lines":
			v, next, err := consumeFlagValue(args, i, inlineVal, hasInline)
			if err != nil {
				return opts, err
			}
			n, convErr := strconv.Atoi(strings.TrimSpace(v))
			if convErr != nil || n <= 0 {
				return opts, fmt.Errorf("无效的行数参数: %s", v)
			}
			opts.Lines = n
			i = next
		default:
			return opts, fmt.Errorf("Unknown logs option: %s", args[i])
		}
	}
	return opts, nil
}

// ParseUninstallOptions parses arguments for `mihub uninstall`.
func ParseUninstallOptions(args []string) (UninstallOptions, error) {
	opts := UninstallOptions{Target: "all"}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-h", "--help":
			return opts, errHelpRequested
		case "worker", "master", "all":
			opts.Target = args[i]
		case "--purge":
			opts.Purge = true
		default:
			return opts, fmt.Errorf("Unknown uninstall argument: %s", args[i])
		}
	}
	return opts, nil
}
