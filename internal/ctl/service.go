package ctl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	nonSlugRe   = regexp.MustCompile(`[^a-z0-9-]+`)
	multiDashRe = regexp.MustCompile(`-+`)
	pwSetRe     = regexp.MustCompile(`(?m)^Password Set\s*:\s*yes$`)
	loginPathRe = regexp.MustCompile(`(?m)^Login Path\s*:\s*(\S+)`)
)

// WorkerEnvConfig describes fields written to /etc/mihub-worker/worker.env.
type WorkerEnvConfig struct {
	MasterURL   string
	Token       string
	WorkerID    string
	WorkerName  string
	Region      string
	PublicHost  string
	GitHubProxy string
	DryRun      bool
}

// RenderMasterServiceUnit renders the systemd unit file for mihub-master.
func RenderMasterServiceUnit(listenAddr, dataDir, cliDir, masterBin string) string {
	return fmt.Sprintf(`[Unit]
Description=MiHub Master Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=mihub
Group=mihub
WorkingDirectory=%s
Environment=MIHUB_LISTEN=%s
Environment=MIHUB_DATA_DIR=%s
EnvironmentFile=-%s/master.env
ExecStart=%s
Restart=on-failure
RestartSec=3s
TimeoutStopSec=15s
LimitNOFILE=65536

NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=%s

[Install]
WantedBy=multi-user.target
`, dataDir, listenAddr, dataDir, cliDir, masterBin, dataDir)
}

// RenderWorkerServiceUnit renders the systemd unit file for mihub-worker.
func RenderWorkerServiceUnit(workerEtcDir, workerBin string) string {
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
ProtectHome=true
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
`, workerEtcDir, workerEtcDir, workerBin)
}

// RenderWorkerEnv renders /etc/mihub-worker/worker.env contents.
func RenderWorkerEnv(cfg WorkerEnvConfig) string {
	return fmt.Sprintf(`MIHUB_MASTER_URL=%s
MIHUB_WORKER_TOKEN=%s
MIHUB_WORKER_ID=%s
MIHUB_WORKER_NAME=%s
MIHUB_WORKER_REGION=%s
MIHUB_PUBLIC_HOST=%s
MIHUB_XRAY_CONFIG=/etc/mihub-worker/xray-config.json
MIHUB_XRAY_BIN=/usr/local/bin/xray
XRAY_LOCATION_ASSET=/usr/local/share/xray
MIHUB_SINGBOX_CONFIG=/etc/mihub-worker/singbox-config.json
MIHUB_SINGBOX_BIN=/usr/local/bin/sing-box
MIHUB_CERTS_DIR=/etc/mihub-worker/certs
MIHUB_GITHUB_PROXY=%s
MIHUB_WORKER_DRY_RUN=%t
`, cfg.MasterURL, cfg.Token, cfg.WorkerID, cfg.WorkerName, cfg.Region, cfg.PublicHost, cfg.GitHubProxy, cfg.DryRun)
}

// WriteWorkerEnvAtomic creates worker config directories (0700) and atomically writes worker.env (0600).
func WriteWorkerEnvAtomic(workerEtcDir, content string) error {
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

// SanitizeIDSlug normalizes raw into a lowercase hyphenated slug up to 24 bytes.
func SanitizeIDSlug(raw string) string {
	s := strings.ToLower(raw)
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 24 {
		s = s[:24]
	}
	return s
}

func readMachineID() string {
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if b, err := os.ReadFile(p); err == nil {
			if id := strings.TrimSpace(string(b)); id != "" {
				return id
			}
		}
	}
	return ""
}

// BuildDefaultWorkerID generates a stable worker-<slug>-<hash6> identifier.
func BuildDefaultWorkerID(workerName, hostName, publicHost string) string {
	return buildDefaultWorkerIDWithMachineID(workerName, hostName, publicHost, readMachineID())
}

func buildDefaultWorkerIDWithMachineID(workerName, hostName, publicHost, machineID string) string {
	slug := SanitizeIDSlug(workerName)
	if slug == "" {
		slug = SanitizeIDSlug(hostName)
	}
	if slug == "" {
		slug = "node"
	}
	seed := machineID + "|" + publicHost + "|" + workerName
	sum := sha256.Sum256([]byte(seed))
	suffix := hex.EncodeToString(sum[:])[:6]
	return fmt.Sprintf("worker-%s-%s", slug, suffix)
}

func (a *App) hasMihubUser() bool {
	_, err := a.Runner.CombinedOutput("id", "-u", "mihub")
	return err == nil
}

func (a *App) ensureMihubUser() error {
	if a.hasMihubUser() {
		return nil
	}
	nologinShell := "/bin/false"
	for _, candidate := range []string{"/usr/sbin/nologin", "/sbin/nologin"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			nologinShell = candidate
			break
		}
	}

	if _, err := a.Runner.LookPath("useradd"); err == nil {
		if err := a.Runner.Run("useradd", "--system", "--no-create-home", "--home-dir", "/nonexistent", "--shell", nologinShell, "mihub"); err != nil {
			return fmt.Errorf("创建系统用户 mihub 失败: %w", err)
		}
	} else if _, err := a.Runner.LookPath("adduser"); err == nil {
		if err := a.Runner.Run("adduser", "--system", "--no-create-home", "--disabled-login", "--shell", nologinShell, "mihub"); err != nil {
			return fmt.Errorf("创建系统用户 mihub 失败: %w", err)
		}
	} else {
		return fmt.Errorf("无法创建系统用户 mihub：未找到 useradd 或 adduser")
	}

	a.logOK("已创建低权限系统用户: mihub (%s)", nologinShell)
	return nil
}

func (a *App) runAsMihub(args ...string) error {
	if _, err := a.Runner.LookPath("sudo"); err == nil {
		return a.Runner.RunAttached("sudo", append([]string{"-u", "mihub"}, args...)...)
	}
	if _, err := a.Runner.LookPath("runuser"); err == nil {
		return a.Runner.RunAttached("runuser", append([]string{"-u", "mihub", "--"}, args...)...)
	}
	suArgs := append([]string{"-s", "/bin/sh", "mihub", "-c", `exec "$@"`, "--", "sh"}, args...)
	return a.Runner.RunAttached("su", suArgs...)
}

func (a *App) outputAsMihub(args ...string) (string, error) {
	if _, err := a.Runner.LookPath("sudo"); err == nil {
		return a.Runner.Output("sudo", append([]string{"-u", "mihub"}, args...)...)
	}
	if _, err := a.Runner.LookPath("runuser"); err == nil {
		return a.Runner.Output("runuser", append([]string{"-u", "mihub", "--"}, args...)...)
	}
	suArgs := append([]string{"-s", "/bin/sh", "mihub", "-c", `exec "$@"`, "--", "sh"}, args...)
	return a.Runner.Output("su", suArgs...)
}

// IsMasterInstalled reports whether the Master systemd unit exists or service is active.
// MasterBin alone does not indicate Master service installation because `mihub.sh` downloads it to run `ctl menu`.
func (a *App) IsMasterInstalled() bool {
	if a.isServiceActive("mihub-master") {
		return true
	}
	if _, err := os.Stat(a.Cfg.MasterServicePath()); err == nil {
		return true
	}
	return false
}

// IsWorkerInstalled reports whether the Worker systemd unit or binary exists.
func (a *App) IsWorkerInstalled() bool {
	if _, err := os.Stat(a.Cfg.WorkerServicePath()); err == nil {
		return true
	}
	if _, err := os.Stat(a.Cfg.WorkerBin); err == nil {
		return true
	}
	return false
}

func (a *App) isServiceActive(svc string) bool {
	if _, err := a.Runner.LookPath("systemctl"); err != nil {
		return false
	}
	return a.Runner.Run("systemctl", "is-active", "--quiet", svc+".service") == nil
}

func (a *App) serviceState(svc, unitPath, binPath string) serviceState {
	if a.isServiceActive(svc) {
		return stateRunning
	}
	if _, err := os.Stat(unitPath); err == nil {
		return stateStopped
	}
	if binPath != "" && binPath != a.Cfg.MasterBin {
		if _, err := os.Stat(binPath); err == nil {
			return stateStopped
		}
	}
	return stateNotInstalled
}

// ServiceStateLabel returns a localized colored status label for svc.
func (a *App) ServiceStateLabel(svc, unitPath, binPath string) string {
	return a.statusBadge(a.serviceState(svc, unitPath, binPath))
}

// ReadMasterLoginPath queries mihub-master info for the configured login path, defaulting to /panel/login.
func (a *App) ReadMasterLoginPath(dataDir string) string {
	if _, err := os.Stat(a.Cfg.MasterBin); err != nil {
		return "/panel/login"
	}
	if _, err := os.Stat(filepath.Join(dataDir, "mihub.db")); err != nil {
		return "/panel/login"
	}
	var out string
	var err error
	if a.hasMihubUser() {
		out, err = a.outputAsMihub(a.Cfg.MasterBin, "info", "--data-dir", dataDir)
	} else {
		out, err = a.Runner.Output(a.Cfg.MasterBin, "info", "--data-dir", dataDir)
	}
	if err != nil {
		return "/panel/login"
	}
	if m := loginPathRe.FindStringSubmatch(out); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return "/panel/login"
}

func (a *App) cmdMaster(args []string) error {
	if err := a.requireRoot(); err != nil {
		return err
	}
	if err := a.requireSystemd(); err != nil {
		return err
	}

	opts, err := ParseMasterOptions(args, a.Cfg.MasterDataDir)
	if err != nil {
		return err
	}
	if opts.Repo != "" {
		a.Cfg.Repo = opts.Repo
	}
	if opts.Version != "" {
		a.Cfg.Version = opts.Version
	}
	if opts.HasProxy {
		a.Cfg.GitHubProxy = opts.GitHubProxy
	}
	listenAddr := opts.HTTPS.ListenAddr
	if listenAddr == "" {
		listenAddr = a.Cfg.ResolveMasterListenAddr()
		opts.HTTPS.ListenAddr = listenAddr
	}
	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir = a.Cfg.DefaultDataDir
	}
	a.Cfg.MasterDataDir = dataDir

	masterWasActive := a.isServiceActive("mihub-master")
	arch, err := a.detectArch()
	if err != nil {
		return err
	}
	ctx := context.Background()
	tag, err := a.ResolveReleaseTag(ctx)
	if err != nil {
		return err
	}

	if err := a.ensureMihubUser(); err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	if err := a.Runner.Run("chown", "-R", "mihub:mihub", dataDir); err != nil {
		return fmt.Errorf("设置数据目录属主失败: %w", err)
	}
	if err := os.Chmod(dataDir, 0o700); err != nil {
		return err
	}

	if VersionsMatch(a.installedBinaryVersion(a.Cfg.MasterBin), tag) {
		a.logInfo("检测到 %s 已为目标版本 (%s)，跳过重复下载。", a.Cfg.MasterBin, tag)
	} else {
		if err := a.DownloadAndVerify(ctx, tag, "mihub-master-linux-"+arch, a.Cfg.MasterBin); err != nil {
			return err
		}
	}

	alreadyInitialized := false
	if _, err := os.Stat(filepath.Join(dataDir, "mihub.db")); err == nil {
		if infoOut, iErr := a.outputAsMihub(a.Cfg.MasterBin, "info", "--data-dir", dataDir); iErr == nil && pwSetRe.MatchString(infoOut) {
			alreadyInitialized = true
		}
	}
	if !alreadyInitialized {
		a.logInfo("首次安装：正在以 mihub 用户初始化数据库并生成随机安全凭据...")
		if err := a.runAsMihub(a.Cfg.MasterBin, "init", "--data-dir", dataDir); err != nil {
			return err
		}
	} else {
		a.logInfo("检测到已有数据库 %s/mihub.db，跳过 init 并完整保留原凭据与数据（无损升级）。", dataDir)
	}

	if err := os.MkdirAll(a.Cfg.SystemdDir, 0o755); err != nil {
		return err
	}
	unit := RenderMasterServiceUnit(listenAddr, dataDir, a.Cfg.CLIDir, a.Cfg.MasterBin)
	if err := os.WriteFile(a.Cfg.MasterServicePath(), []byte(unit), 0o644); err != nil {
		return err
	}
	if err := a.Runner.Run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	if err := a.Runner.Run("systemctl", "enable", "--quiet", "mihub-master.service"); err != nil {
		return err
	}
	if err := a.Runner.Run("systemctl", "restart", "mihub-master.service"); err != nil {
		return err
	}
	if err := a.EnsureCLIWrapper(); err != nil {
		a.logWarn("写入全局命令 %s 失败: %v", a.Cfg.CLIBin, err)
	}

	loginPath := a.ReadMasterLoginPath(dataDir)
	okIcon := "+"
	if a.UnicodeEnabled {
		okIcon = "✓"
	}
	masterCard := []string{
		a.styleGreen(okIcon+" MiHub Master 已启动") + "  " + a.styleDim(tag),
		boxDivider,
		fmt.Sprintf("%s  %s", padRight(a.styleDim("本机监听"), 10), a.styleCyan("http://"+listenAddr)),
		fmt.Sprintf("%s  %s %s", padRight(a.styleDim("数据目录"), 10), dataDir, a.styleDim("(owner=mihub, mode=0700)")),
		fmt.Sprintf("%s  %s", padRight(a.styleDim("登录路径"), 10), a.styleCyan(loginPath)),
		fmt.Sprintf("%s  %s", padRight(a.styleDim("常用命令"), 10), a.styleDim("mihub | mihub https | mihub status | mihub logs master")),
	}
	fmt.Fprintf(a.Out, "\n%s", a.box(defaultBoxWidth, masterCard))

	existingOrigin := a.ReadManagedCaddyOrigin()
	switch {
	case opts.HTTPS.TLSCert != "" || strings.TrimSpace(opts.HTTPS.Domain) != "" || opts.HTTPS.IPHTTPS:
		if err := a.applyHTTPSOptions(opts.HTTPS, loginPath); err != nil {
			return err
		}
	case opts.SkipCaddy:
		a.PrintAccessHints(listenAddr, loginPath)
	case existingOrigin != "":
		a.logInfo("  已保留现有 Caddy HTTPS 配置: %s%s", existingOrigin, loginPath)
		a.logInfo("  如需切换域名或公网 IP 证书，可运行 mihub https 或进入菜单调整。")
	case a.IsTTY():
		if err := a.wizardConfigureHTTPS(listenAddr, loginPath); err != nil {
			a.PrintAccessHints(listenAddr, loginPath)
		}
	default:
		a.PrintAccessHints(listenAddr, loginPath)
	}

	if masterWasActive {
		a.logOK("Master 升级完成。")
	}
	return nil
}

func (a *App) cmdWorker(args []string) error {
	if err := a.requireRoot(); err != nil {
		return err
	}
	if err := a.requireSystemd(); err != nil {
		return err
	}

	hostName, _ := os.Hostname()
	opts, err := ParseWorkerOptions(args, hostName)
	if err != nil {
		return err
	}
	if opts.Repo != "" {
		a.Cfg.Repo = opts.Repo
	}
	if opts.Version != "" {
		a.Cfg.Version = opts.Version
	}
	if opts.HasProxy {
		a.Cfg.GitHubProxy = opts.GitHubProxy
	}
	if strings.TrimSpace(opts.MasterURL) == "" || strings.TrimSpace(opts.Token) == "" {
		return fmt.Errorf("Worker 安装必须提供 --master 与 --token 参数")
	}

	ctx := context.Background()
	publicHost := strings.TrimSpace(opts.PublicHost)
	if publicHost == "" {
		a.logInfo("正在自动探测公网 IPv4...")
		detected, dErr := a.DetectPublicIPv4(ctx)
		if dErr != nil {
			return fmt.Errorf("自动探测公网 IPv4 失败，请通过 --public-host <ip-or-domain> 显式指定")
		}
		publicHost = detected
		a.logInfo("探测到公网 IPv4: %s", publicHost)
	}

	workerID := strings.TrimSpace(opts.WorkerID)
	if workerID == "" {
		existingID := strings.TrimSpace(ReadEnvValue(a.Cfg.WorkerEnvPath(), "MIHUB_WORKER_ID"))
		if existingID != "" {
			workerID = existingID
		} else {
			workerID = BuildDefaultWorkerID(opts.Name, hostName, publicHost)
		}
	}

	arch, err := a.detectArch()
	if err != nil {
		return err
	}
	tag, err := a.ResolveReleaseTag(ctx)
	if err != nil {
		return err
	}

	if err := a.DownloadAndVerify(ctx, tag, "mihub-worker-linux-"+arch, a.Cfg.WorkerBin); err != nil {
		return err
	}
	if !opts.SkipXray && !opts.DryRun {
		if err := a.InstallXray(ctx, arch); err != nil {
			return err
		}
	}
	if opts.WithSingbox && !opts.DryRun {
		if err := a.InstallSingbox(ctx, arch); err != nil {
			return err
		}
	}

	envContent := RenderWorkerEnv(WorkerEnvConfig{
		MasterURL:   opts.MasterURL,
		Token:       opts.Token,
		WorkerID:    workerID,
		WorkerName:  opts.Name,
		Region:      opts.Region,
		PublicHost:  publicHost,
		GitHubProxy: a.Cfg.GitHubProxy,
		DryRun:      opts.DryRun,
	})
	if err := WriteWorkerEnvAtomic(a.Cfg.WorkerEtcDir, envContent); err != nil {
		return err
	}
	if err := os.MkdirAll(a.Cfg.SystemdDir, 0o755); err != nil {
		return err
	}
	unit := RenderWorkerServiceUnit(a.Cfg.WorkerEtcDir, a.Cfg.WorkerBin)
	if err := os.WriteFile(a.Cfg.WorkerServicePath(), []byte(unit), 0o644); err != nil {
		return err
	}
	if err := a.Runner.Run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	if err := a.Runner.Run("systemctl", "enable", "--quiet", "mihub-worker.service"); err != nil {
		return err
	}
	if err := a.Runner.Run("systemctl", "restart", "mihub-worker.service"); err != nil {
		return err
	}
	if err := a.EnsureCLIWrapper(); err != nil {
		a.logWarn("写入全局命令 %s 失败: %v", a.Cfg.CLIBin, err)
	}

	okIcon := "+"
	if a.UnicodeEnabled {
		okIcon = "✓"
	}
	workerCard := []string{
		a.styleGreen(okIcon+" MiHub Worker 已安装并启动"),
		boxDivider,
		fmt.Sprintf("%s  %s", padRight(a.styleDim("Worker ID"), 10), workerID),
		fmt.Sprintf("%s  %s %s", padRight(a.styleDim("名称/地区"), 10), opts.Name, a.styleDim("("+opts.Region+")")),
		fmt.Sprintf("%s  %s", padRight(a.styleDim("公网地址"), 10), a.styleCyan(publicHost)),
		fmt.Sprintf("%s  %s", padRight(a.styleDim("常用命令"), 10), a.styleDim("mihub | mihub logs worker | mihub upgrade worker")),
	}
	fmt.Fprintf(a.Out, "\n%s", a.box(defaultBoxWidth, workerCard))
	return nil
}

func (a *App) cmdUpgrade(args []string) error {
	if err := a.requireRoot(); err != nil {
		return err
	}
	if err := a.requireSystemd(); err != nil {
		return err
	}
	opts, err := ParseUpgradeOptions(args)
	if err != nil {
		return err
	}
	if opts.Repo != "" {
		a.Cfg.Repo = opts.Repo
	}
	if opts.Version != "" {
		a.Cfg.Version = opts.Version
	}
	if opts.HasProxy {
		a.Cfg.GitHubProxy = opts.GitHubProxy
	}
	a.Cfg.LoadSavedWorkerProxyIfEmpty()

	upgradeMaster := (opts.Target == "master" || opts.Target == "all") && a.IsMasterInstalled()
	upgradeWorker := (opts.Target == "worker" || opts.Target == "all") && a.IsWorkerInstalled()
	if !upgradeMaster && !upgradeWorker {
		a.logWarn("当前主机未检测到已安装的 Master 或 Worker（目标: %s）。", opts.Target)
		a.logInfo("如需全新安装，请使用 mihub master / mihub worker 或进入菜单安装。")
		return fmt.Errorf("未找到可升级组件")
	}

	arch, err := a.detectArch()
	if err != nil {
		return err
	}
	ctx := context.Background()
	tag, err := a.ResolveReleaseTag(ctx)
	if err != nil {
		return err
	}

	if upgradeMaster {
		a.logInfo("正在原地升级 MiHub Master 至 %s（保留原有数据库）...", tag)
		if err := a.DownloadAndVerify(ctx, tag, "mihub-master-linux-"+arch, a.Cfg.MasterBin); err != nil {
			return err
		}
		if _, err := os.Stat(a.Cfg.MasterServicePath()); err == nil {
			if err := a.Runner.Run("systemctl", "restart", "mihub-master.service"); err != nil {
				if err2 := a.Runner.Run("systemctl", "start", "mihub-master.service"); err2 != nil {
					return err2
				}
			}
			a.logOK("Master 已升级至 %s 并恢复运行。", tag)
		}
	}

	if upgradeWorker {
		a.logInfo("正在原地升级 MiHub Worker 至 %s（保留原有配置）...", tag)
		if err := a.DownloadAndVerify(ctx, tag, "mihub-worker-linux-"+arch, a.Cfg.WorkerBin); err != nil {
			return err
		}
		if _, err := os.Stat(a.Cfg.WorkerServicePath()); err == nil {
			if err := a.Runner.Run("systemctl", "restart", "mihub-worker.service"); err != nil {
				if err2 := a.Runner.Run("systemctl", "start", "mihub-worker.service"); err2 != nil {
					return err2
				}
			}
			a.logOK("Worker 已升级至 %s 并恢复运行。", tag)
		}
	}

	if err := a.EnsureCLIWrapper(); err != nil {
		a.logWarn("刷新 %s 失败: %v", a.Cfg.CLIBin, err)
	}
	return nil
}

func (a *App) cmdServiceAction(action string, args []string) error {
	if err := a.requireRoot(); err != nil {
		return err
	}
	if err := a.requireSystemd(); err != nil {
		return err
	}
	target := "all"
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help":
			return errHelpRequested
		case "worker", "master", "all":
			target = args[0]
		default:
			return fmt.Errorf("Unknown service target: %s (expected worker|master|all)", args[0])
		}
	}

	acted := false
	if (target == "master" || target == "all") && a.IsMasterInstalled() {
		if err := a.Runner.Run("systemctl", action, "mihub-master.service"); err != nil {
			return err
		}
		a.logOK("mihub-master: %s 完成（当前状态: %s）", action, a.ServiceStateLabel("mihub-master", a.Cfg.MasterServicePath(), a.Cfg.MasterBin))
		acted = true
	}
	if (target == "worker" || target == "all") && a.IsWorkerInstalled() {
		if err := a.Runner.Run("systemctl", action, "mihub-worker.service"); err != nil {
			return err
		}
		a.logOK("mihub-worker: %s 完成（当前状态: %s）", action, a.ServiceStateLabel("mihub-worker", a.Cfg.WorkerServicePath(), a.Cfg.WorkerBin))
		acted = true
	}
	if !acted {
		a.logWarn("未找到可操作的目标服务 (%s)。", target)
	}
	return nil
}

func (a *App) cmdStatus(args []string) error {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		return errHelpRequested
	}
	dataDir := a.Cfg.ResolveMasterDataDir()
	httpsOrigin := a.ReadManagedCaddyOrigin()

	cliLabel := a.styleDim("未全局安装")
	if _, err := os.Stat(a.Cfg.CLIBin); err == nil {
		cliLabel = a.styleCyan(a.Cfg.CLIBin)
	}

	verLabel := "v" + strings.TrimPrefix(a.Version, "v")
	lines := []string{
		a.styleBold("MiHub 服务状态") + "  " + a.styleDim(verLabel),
		boxDivider,
		fmt.Sprintf("%s  %s", padRight(a.styleDim("CLI 命令"), 10), cliLabel),
		fmt.Sprintf("%s  %s", padRight(a.styleDim("Master"), 10), a.ServiceStateLabel("mihub-master", a.Cfg.MasterServicePath(), a.Cfg.MasterBin)),
		fmt.Sprintf("%s  %s", padRight(a.styleDim("Worker"), 10), a.ServiceStateLabel("mihub-worker", a.Cfg.WorkerServicePath(), a.Cfg.WorkerBin)),
	}
	if httpsOrigin != "" {
		if a.IsMasterInstalled() {
			loginPath := a.ReadMasterLoginPath(dataDir)
			lines = append(lines,
				fmt.Sprintf("%s  %s", padRight(a.styleDim("HTTPS 反代"), 10), a.styleCyan(httpsOrigin)),
				fmt.Sprintf("%s  %s", padRight(a.styleDim("访问地址"), 10), a.styleCyan(httpsOrigin+loginPath)),
			)
		} else {
			lines = append(lines,
				fmt.Sprintf("%s  %s  %s", padRight(a.styleDim("HTTPS 反代"), 10), a.styleYellow(httpsOrigin), a.styleYellow("残留配置，Master 未安装")),
				fmt.Sprintf("%s  %s", padRight(a.styleDim("清理提示"), 10), a.styleDim("可执行 mihub uninstall 清理")),
			)
		}
	}
	fmt.Fprintln(a.Out, a.box(defaultBoxWidth, lines))

	if a.IsMasterInstalled() {
		if _, err := os.Stat(a.Cfg.MasterBin); err == nil {
			fmt.Fprintln(a.Out, a.sectionHeader("Master 运行信息"))
			if a.hasMihubUser() {
				_ = a.runAsMihub(a.Cfg.MasterBin, "info", "--data-dir", dataDir)
			} else {
				_ = a.Runner.RunAttached(a.Cfg.MasterBin, "info", "--data-dir", dataDir)
			}
			fmt.Fprintln(a.Out)
		}
	}

	if _, err := a.Runner.LookPath("systemctl"); err == nil {
		if a.IsMasterInstalled() {
			fmt.Fprintln(a.Out, a.sectionHeader("systemd · mihub-master"))
			_ = a.Runner.RunAttached("systemctl", "status", "mihub-master.service", "--no-pager", "-l")
			fmt.Fprintln(a.Out)
		}
		if a.IsWorkerInstalled() {
			fmt.Fprintln(a.Out, a.sectionHeader("systemd · mihub-worker"))
			_ = a.Runner.RunAttached("systemctl", "status", "mihub-worker.service", "--no-pager", "-l")
			fmt.Fprintln(a.Out)
		}
	}
	return nil
}

func (a *App) cmdLogs(args []string) error {
	if err := a.requireSystemd(); err != nil {
		return err
	}
	if _, err := a.Runner.LookPath("journalctl"); err != nil {
		return fmt.Errorf("当前系统未安装 journalctl")
	}
	opts, err := ParseLogsOptions(args)
	if err != nil {
		return err
	}
	target := opts.Target
	if target == "" {
		if a.IsMasterInstalled() {
			target = "master"
		} else if a.IsWorkerInstalled() {
			target = "worker"
		} else {
			return fmt.Errorf("尚未安装 Master 或 Worker 服务")
		}
	}
	a.logInfo("正在实时跟踪 mihub-%s.service 日志（按 Ctrl+C 退出查看）...", target)
	return a.Runner.RunAttached("journalctl", "-u", "mihub-"+target+".service", "-n", strconv.Itoa(opts.Lines), "-f")
}

func (a *App) cmdMasterDBAction(subcmd string, args []string) error {
	if err := a.requireRoot(); err != nil {
		return err
	}
	if _, err := os.Stat(a.Cfg.MasterBin); err != nil {
		return fmt.Errorf("未检测到 %s，请先安装 Master", a.Cfg.MasterBin)
	}
	if err := a.ensureMihubUser(); err != nil {
		return err
	}
	dataDir := a.Cfg.ResolveMasterDataDir()
	cmdArgs := append([]string{a.Cfg.MasterBin, subcmd, "--data-dir", dataDir}, args...)
	return a.runAsMihub(cmdArgs...)
}

func (a *App) cmdDisableTLS(args []string) error {
	if err := a.cmdMasterDBAction("disable-tls", args); err != nil {
		return err
	}
	if a.isServiceActive("mihub-master") {
		if err := a.Runner.Run("systemctl", "restart", "mihub-master.service"); err != nil {
			return err
		}
		a.logOK("已重启 mihub-master.service 并切回纯 HTTP 模式。")
	}
	return nil
}
