package ctl

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/workerinstall"
)

func (a *App) menuReader() (*bufio.Reader, func()) {
	if isCharDevice(a.In) {
		return bufio.NewReader(a.In), func() {}
	}
	if a.In == os.Stdin && a.GOOS == "linux" {
		if tty, err := os.Open("/dev/tty"); err == nil {
			return bufio.NewReader(tty), func() { _ = tty.Close() }
		}
	}
	return bufio.NewReader(a.In), func() {}
}

func (a *App) readLinePrompt(r *bufio.Reader, prompt string) (string, bool) {
	fmt.Fprint(a.Out, prompt)
	line, err := r.ReadString('\n')
	trimmed := strings.TrimRight(line, "\r\n")
	if err != nil && len(line) == 0 {
		return "", false
	}
	return trimmed, true
}

func (a *App) promptWithDefaultReader(r *bufio.Reader, promptText, defaultVal string) string {
	var prompt string
	if defaultVal != "" {
		prompt = fmt.Sprintf("%s [默认: %s]: ", promptText, defaultVal)
	} else {
		prompt = fmt.Sprintf("%s: ", promptText)
	}
	line, ok := a.readLinePrompt(r, prompt)
	if !ok || line == "" {
		return defaultVal
	}
	return line
}

func (a *App) promptWithDefault(promptText, defaultVal string) string {
	r, cleanup := a.menuReader()
	defer cleanup()
	return a.promptWithDefaultReader(r, promptText, defaultVal)
}

func (a *App) promptConfirmReader(r *bufio.Reader, promptText string, defaultYes bool) bool {
	hint := "[y/N]"
	if defaultYes {
		hint = "[Y/n]"
	}
	line, ok := a.readLinePrompt(r, fmt.Sprintf("%s %s: ", promptText, hint))
	if !ok || strings.TrimSpace(line) == "" {
		return defaultYes
	}
	ans := strings.TrimSpace(strings.ToLower(line))
	return ans == "y" || ans == "yes"
}

func (a *App) promptConfirm(promptText string, defaultYes bool) bool {
	r, cleanup := a.menuReader()
	defer cleanup()
	return a.promptConfirmReader(r, promptText, defaultYes)
}

func pauseMenu(r *bufio.Reader, out io.Writer) {
	fmt.Fprint(out, "\n按回车键返回主菜单...")
	_, _ = r.ReadString('\n')
}

func (a *App) wizardConfigureHTTPS(listenAddr, loginPath string) error {
	if listenAddr == "" {
		listenAddr = defaultListenAddr
	}
	if loginPath == "" {
		loginPath = "/panel"
	}

	r, cleanup := a.menuReader()
	defer cleanup()

	currentOrigin := a.ReadManagedCaddyOrigin()
	cardLines := []string{
		a.styleBold("配置外部 HTTPS 反代") + "  " + a.styleDim("Master 仍仅监听 "+listenAddr),
		boxDivider,
	}
	if currentOrigin != "" {
		cardLines = append(cardLines,
			fmt.Sprintf("%s  %s", a.styleDim("当前反代"), a.styleCyan(currentOrigin)),
			a.styleDim(fmt.Sprintf("仅更新 Caddyfile，不会改动 %s/mihub.db", a.Cfg.ResolveMasterDataDir())),
			boxDivider,
		)
	}
	cardLines = append(cardLines,
		fmt.Sprintf("%s  %s", a.styleBold("1"), "绑定域名自动 HTTPS（Caddy 标准 443 签发）"),
		fmt.Sprintf("%s  %s", a.styleBold("2"), "公网 IP 自动证书（Let's Encrypt shortlived 6.6 天续期）"),
		fmt.Sprintf("%s  %s", a.styleBold("3"), "使用已有自定义证书（指定 fullchain / privkey PEM 文件）"),
		fmt.Sprintf("%s  %s", a.styleDim("4"), a.styleDim("跳过，保持纯本地 "+listenAddr+" 并查看隧道接入方式")),
	)
	fmt.Fprintf(a.Out, "\n%s", a.box(defaultBoxWidth, cardLines))

	choice, _ := a.readLinePrompt(r, fmt.Sprintf("请选择 HTTPS 配置方式 [1-4, 默认 4] %s ", a.promptArrow()))
	choice = strings.TrimSpace(choice)
	if choice == "" {
		choice = "4"
	}

	switch choice {
	case "1":
		domain, _ := a.readLinePrompt(r, "请输入已解析至本机公网 IP 的域名（例如 panel.example.com，留空取消）: ")
		domain = strings.TrimSpace(domain)
		if domain == "" {
			a.logWarn("未输入域名，已跳过 Caddy 配置。")
			return fmt.Errorf("已跳过")
		}
		return a.ConfigureCaddySite(domain, listenAddr, loginPath)

	case "2":
		a.logInfo("说明：仅真实公网 IPv4 / IPv6 可向 Let's Encrypt 申请证书，NAT / 内网 IP 不适用。")
		detectedIP, _ := netutil.DetectPublicIPv4(context.Background())
		if detectedIP != "" {
			if _, err := ValidatePublicIP(detectedIP); err != nil {
				detectedIP = ""
			}
		}

		var ip string
		for {
			rawIP := strings.TrimSpace(a.promptWithDefaultReader(r, "请输入服务器公网 IPv4 或 IPv6（输入 q 取消）", detectedIP))
			if rawIP == "" || strings.EqualFold(rawIP, "q") {
				a.logInfo("已取消公网 IP HTTPS 配置。")
				return fmt.Errorf("已取消")
			}
			clean, err := ValidatePublicIP(rawIP)
			if err != nil {
				a.logErr("%v", err)
				continue
			}
			ip = clean
			break
		}

		defaultPort := strconv.Itoa(GenerateRandomHTTPSPort())
		a.logInfo("默认生成高位随机 HTTPS 端口 %s（避开同机 Xray/Reality 的 443 端口冲突；也可手动输入 443 或其他端口）。", defaultPort)
		var portStr string
		for {
			rawPort := strings.TrimSpace(a.promptWithDefaultReader(r, "请输入 HTTPS 监听端口（输入 q 取消）", defaultPort))
			if strings.EqualFold(rawPort, "q") {
				a.logInfo("已取消公网 IP HTTPS 配置。")
				return fmt.Errorf("已取消")
			}
			if _, err := ValidateHTTPSPort(rawPort); err != nil {
				a.logErr("%v", err)
				continue
			}
			portStr = rawPort
			break
		}
		return a.ConfigureCaddyIPHTTPS(ip, portStr, listenAddr, loginPath)

	case "3":
		detectedHost, _ := netutil.DetectPublicIPv4(context.Background())
		customHost := strings.TrimSpace(a.promptWithDefaultReader(r, "请输入证书绑定的域名或公网 IP（输入 q 取消）", detectedHost))
		if customHost == "" || strings.EqualFold(customHost, "q") {
			a.logInfo("已取消自定义证书配置。")
			return fmt.Errorf("已取消")
		}
		customPort := strings.TrimSpace(a.promptWithDefaultReader(r, "请输入 HTTPS 监听端口", "443"))
		customCert, _ := a.readLinePrompt(r, "请输入证书文件路径 (如 /etc/ssl/certs/fullchain.pem): ")
		customKey, _ := a.readLinePrompt(r, "请输入私钥文件路径 (如 /etc/ssl/private/privkey.pem): ")
		if strings.TrimSpace(customCert) == "" || strings.TrimSpace(customKey) == "" {
			a.logWarn("证书或私钥路径为空，已取消配置。")
			return fmt.Errorf("已取消")
		}
		return a.ConfigureCaddyCustomCert(customHost, customPort, customCert, customKey, listenAddr, loginPath)

	case "4":
		a.PrintAccessHints(listenAddr, loginPath)
		return nil

	default:
		a.logWarn("无效选择 (%s)，保持纯本地监听 %s。", choice, listenAddr)
		a.PrintAccessHints(listenAddr, loginPath)
		return nil
	}
}

func (a *App) wizardInstallOrUpgradeWorker(r *bufio.Reader) error {
	if a.IsWorkerInstalled() {
		cardLines := []string{
			a.styleBold("检测到已安装 MiHub Worker"),
			boxDivider,
			fmt.Sprintf("%s  %s", a.styleBold("1"), "原地升级 Worker 二进制（保留现有配置）"),
			fmt.Sprintf("%s  %s", a.styleBold("2"), "重新配置并安装 Worker"),
		}
		fmt.Fprintf(a.Out, "\n%s", a.box(defaultBoxWidth, cardLines))
		wmode, _ := a.readLinePrompt(r, fmt.Sprintf("请选择 [1-2, 默认 1] %s ", a.promptArrow()))
		wmode = strings.TrimSpace(wmode)
		if wmode == "" || wmode == "1" {
			return a.cmdUpgrade([]string{"worker"})
		}
	}

	envPath := a.Cfg.WorkerEnvPath()
	defMaster := strings.TrimSpace(workerinstall.ReadEnvValue(envPath, "MIHUB_MASTER_URL"))
	defToken := strings.TrimSpace(workerinstall.ReadEnvValue(envPath, "MIHUB_WORKER_TOKEN"))
	defID := strings.TrimSpace(workerinstall.ReadEnvValue(envPath, "MIHUB_WORKER_ID"))
	defName := strings.TrimSpace(workerinstall.ReadEnvValue(envPath, "MIHUB_WORKER_NAME"))
	defRegion := strings.TrimSpace(workerinstall.ReadEnvValue(envPath, "MIHUB_WORKER_REGION"))
	defHost := strings.TrimSpace(workerinstall.ReadEnvValue(envPath, "MIHUB_PUBLIC_HOST"))

	hostName, _ := os.Hostname()
	if defName == "" {
		defName = hostName
	}
	if defRegion == "" {
		defRegion = "AUTO"
	}

	fmt.Fprintf(a.Out, "\n%s\n%s\n", a.sectionHeader("安装 / 重配 Worker"), a.divider(defaultBoxWidth))
	masterVal := strings.TrimSpace(a.promptWithDefaultReader(r, "Master 访问地址 (如 https://panel.example.com)", defMaster))
	tokenVal := strings.TrimSpace(a.promptWithDefaultReader(r, "Worker 通信 Token", defToken))
	if masterVal == "" || tokenVal == "" {
		return fmt.Errorf("Master 地址与 Token 不能为空")
	}
	nameVal := strings.TrimSpace(a.promptWithDefaultReader(r, "节点显示名称", defName))
	regionVal := strings.TrimSpace(a.promptWithDefaultReader(r, "地区标签 (如 JP / SG / US)", defRegion))
	idVal := strings.TrimSpace(a.promptWithDefaultReader(r, "Worker ID（留空自动生成稳定 ID）", defID))
	hostVal := strings.TrimSpace(a.promptWithDefaultReader(r, "公网 IP / 域名（留空自动探测 IPv4）", defHost))

	args := []string{
		"--master", masterVal,
		"--token", tokenVal,
		"--name", nameVal,
		"--region", regionVal,
	}
	if idVal != "" {
		args = append(args, "--id", idVal)
	}
	if hostVal != "" {
		args = append(args, "--public-host", hostVal)
	}
	if a.promptConfirmReader(r, "是否同步安装 sing-box 双内核（支持 Hysteria2 / TUIC v5）？", true) {
		args = append(args, "--with-singbox")
	}
	return a.cmdWorker(args)
}

func (a *App) chooseTargetInteractive(r *bufio.Reader, actionLabel string) string {
	hasM := a.IsMasterInstalled()
	hasW := a.IsWorkerInstalled()
	switch {
	case hasM && hasW:
		fmt.Fprintf(a.Out, "\n%s\n", a.sectionHeader("请选择要"+actionLabel+"的组件"))
		fmt.Fprintf(a.Out, "  %s  Master\n", a.styleBold("1"))
		fmt.Fprintf(a.Out, "  %s  Worker\n", a.styleBold("2"))
		fmt.Fprintf(a.Out, "  %s  全部 (Master + Worker)\n", a.styleBold("3"))
		ch, _ := a.readLinePrompt(r, fmt.Sprintf("输入选项 [1-3, 默认 3] %s ", a.promptArrow()))
		switch strings.TrimSpace(ch) {
		case "1":
			return "master"
		case "2":
			return "worker"
		default:
			return "all"
		}
	case hasM:
		return "master"
	case hasW:
		return "worker"
	default:
		return "none"
	}
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (a *App) formatMenuRow(num, label, desc string, danger bool) string {
	numStyled := a.styleBold(num)
	labelStyled := label
	if danger {
		numStyled = a.styleRed(num)
		labelStyled = a.styleRed(label)
	}
	return fmt.Sprintf("  %s  %s  %s", numStyled, padRight(labelStyled, 22), a.styleDim(desc))
}

func (a *App) renderMainMenu() string {
	httpsOrigin := a.ReadManagedCaddyOrigin()
	ver := strings.TrimPrefix(strings.TrimSpace(a.Version), "v")
	if ver == "" {
		ver = "0.0.0-dev"
	}

	masterBadge := a.ServiceStateLabel("mihub-master", a.Cfg.MasterServicePath(), a.Cfg.MasterBin)
	workerBadge := a.ServiceStateLabel("mihub-worker", a.Cfg.WorkerServicePath(), a.Cfg.WorkerBin)

	cardLines := []string{
		fmt.Sprintf("%s  %s", a.styleBold("MiHub"), a.styleDim("v"+ver)),
		boxDivider,
		fmt.Sprintf("%s  %s    %s  %s", a.styleDim("Master"), masterBadge, a.styleDim("Worker"), workerBadge),
	}
	if httpsOrigin != "" {
		if a.IsMasterInstalled() {
			cardLines = append(cardLines, fmt.Sprintf("%s  %s", a.styleDim("HTTPS "), a.styleCyan(httpsOrigin)))
		} else {
			cardLines = append(cardLines, fmt.Sprintf("%s  %s  %s", a.styleDim("HTTPS "), a.styleYellow(httpsOrigin), a.styleYellow("残留反代配置，Master 未安装")))
		}
	}

	var b strings.Builder
	b.WriteString(a.box(defaultBoxWidth, cardLines))
	b.WriteByte('\n')
	b.WriteString(a.styleDim("  部署与反代"))
	b.WriteByte('\n')
	b.WriteString(a.formatMenuRow("1", "安装 / 升级 Master", "下载最新版本并配置 systemd 服务", false))
	b.WriteByte('\n')
	b.WriteString(a.formatMenuRow("2", "安装 / 升级 Worker", "接入本机为代理节点（Xray / sing-box）", false))
	b.WriteByte('\n')
	b.WriteString(a.formatMenuRow("3", "配置 HTTPS 反代", "域名 / 公网 IP 自动证书或自定义证书", false))
	b.WriteString("\n\n")
	b.WriteString(a.styleDim("  观测与运维"))
	b.WriteByte('\n')
	b.WriteString(a.formatMenuRow("4", "查看状态与登录路径", "运行状态、监听端口与面板访问地址", false))
	b.WriteByte('\n')
	b.WriteString(a.formatMenuRow("5", "查看实时日志", "实时跟踪 Master / Worker 日志", false))
	b.WriteByte('\n')
	b.WriteString(a.formatMenuRow("6", "安全与应急恢复", "重置密码、登录路径、关闭 2FA / 原生 TLS", false))
	b.WriteString("\n\n")
	b.WriteString(a.styleDim("  清理"))
	b.WriteByte('\n')
	b.WriteString(a.formatMenuRow("7", "卸载组件", "安全移除服务、反代片段与快捷命令", true))
	b.WriteByte('\n')
	return b.String()
}

func (a *App) renderSecurityMenu() string {
	lines := []string{
		fmt.Sprintf("%s  %s", a.styleBold("安全与应急恢复"), a.styleDim("应急运维与凭据重置")),
		boxDivider,
		fmt.Sprintf("%s  %s  %s", a.styleBold("1"), padRight("重置管理员密码", 18), a.styleDim("生成新密码并使现有会话失效")),
		fmt.Sprintf("%s  %s  %s", a.styleBold("2"), padRight("重置登录路径", 18), a.styleDim("自定义或随机生成面板登录入口")),
		fmt.Sprintf("%s  %s  %s", a.styleBold("3"), padRight("关闭 2FA", 18), a.styleDim("紧急关闭管理员两步验证")),
		fmt.Sprintf("%s  %s  %s", a.styleBold("4"), padRight("关闭原生 TLS", 18), a.styleDim("切回纯 HTTP 模式并重启 Master")),
		boxDivider,
		fmt.Sprintf("%s  %s", a.styleDim("0"), a.styleDim("返回主菜单")),
	}
	return a.box(defaultBoxWidth, lines)
}

func (a *App) handleSecurityMenu(r *bufio.Reader) {
	for {
		fmt.Fprintf(a.Out, "\n%s\n", a.renderSecurityMenu())
		choice, ok := a.readLinePrompt(r, fmt.Sprintf("输入选项 [1-4, 0/q 返回] %s ", a.promptArrow()))
		if !ok {
			fmt.Fprintln(a.Out)
			return
		}
		choice = strings.TrimSpace(choice)
		switch strings.ToLower(choice) {
		case "1":
			if err := a.cmdMasterDBAction("reset-password", nil); err != nil {
				a.logErr("%v", err)
			}
			pauseMenu(r, a.Out)
		case "2":
			customLP, _ := a.readLinePrompt(r, "输入新的自定义登录路径（以 / 开头，直接回车则自动生成随机路径）: ")
			customLP = strings.TrimSpace(customLP)
			var err error
			if customLP != "" {
				err = a.cmdMasterDBAction("reset-path", []string{"--path", customLP})
			} else {
				err = a.cmdMasterDBAction("reset-path", nil)
			}
			if err != nil {
				a.logErr("%v", err)
			}
			pauseMenu(r, a.Out)
		case "3":
			if a.promptConfirmReader(r, "确认紧急关闭管理员两步验证 (2FA)？", false) {
				if err := a.cmdMasterDBAction("disable-2fa", nil); err != nil {
					a.logErr("%v", err)
				}
			} else {
				a.logInfo("已取消关闭 2FA。")
			}
			pauseMenu(r, a.Out)
		case "4":
			if a.promptConfirmReader(r, "确认紧急关闭面板原生 TLS 并切回纯 HTTP 模式？", false) {
				if err := a.cmdDisableTLS(nil); err != nil {
					a.logErr("%v", err)
				}
			} else {
				a.logInfo("已取消关闭原生 TLS。")
			}
			pauseMenu(r, a.Out)
		case "0", "q", "exit":
			return
		default:
			a.logWarn("无效选项: %s", choice)
		}
	}
}

func (a *App) cmdMenu() error {
	if err := a.requireRoot(); err != nil {
		return err
	}

	var r *bufio.Reader
	var cleanup func()
	if isCharDevice(a.In) {
		r = bufio.NewReader(a.In)
		cleanup = func() {}
	} else if a.In == os.Stdin && a.GOOS == "linux" {
		tty, err := os.Open("/dev/tty")
		if err != nil {
			a.printUsage()
			return fmt.Errorf("未检测到交互式终端 (/dev/tty)，请通过子命令参数运行（例如 mihub status）")
		}
		r = bufio.NewReader(tty)
		cleanup = func() { _ = tty.Close() }
	} else {
		r = bufio.NewReader(a.In)
		cleanup = func() {}
	}
	defer cleanup()

	if err := a.EnsureCLIWrapper(); err != nil {
		a.logWarn("初始化全局命令 %s 失败: %v", a.Cfg.CLIBin, err)
	}

	return a.runMenuLoop(r)
}

func (a *App) runMenuLoop(r *bufio.Reader) error {
	for {
		fmt.Fprintf(a.Out, "\n%s\n", a.renderMainMenu())

		choice, ok := a.readLinePrompt(r, fmt.Sprintf("输入选项 [1-7, 0/q 退出] %s ", a.promptArrow()))
		if !ok {
			fmt.Fprintln(a.Out)
			return nil
		}
		choice = strings.TrimSpace(choice)

		switch strings.ToLower(choice) {
		case "1":
			if err := a.cmdMaster(nil); err != nil {
				a.logErr("%v", err)
			}
			pauseMenu(r, a.Out)
		case "2":
			if err := a.wizardInstallOrUpgradeWorker(r); err != nil {
				a.logErr("%v", err)
			}
			pauseMenu(r, a.Out)
		case "3":
			if err := a.cmdHTTPS(nil); err != nil {
				a.logErr("%v", err)
			}
			pauseMenu(r, a.Out)
		case "4":
			fmt.Fprintln(a.Out)
			if err := a.cmdStatus(nil); err != nil {
				a.logErr("%v", err)
			}
			pauseMenu(r, a.Out)
		case "5":
			var lgTarget string
			hasM := a.IsMasterInstalled()
			hasW := a.IsWorkerInstalled()
			switch {
			case hasM && hasW:
				fmt.Fprintf(a.Out, "\n%s\n", a.sectionHeader("选择日志来源"))
				fmt.Fprintf(a.Out, "  %s  Master 日志\n", a.styleBold("1"))
				fmt.Fprintf(a.Out, "  %s  Worker 日志\n", a.styleBold("2"))
				lch, _ := a.readLinePrompt(r, fmt.Sprintf("请选择 [1-2, 默认 1] %s ", a.promptArrow()))
				if strings.TrimSpace(lch) == "2" {
					lgTarget = "worker"
				} else {
					lgTarget = "master"
				}
			case hasM:
				lgTarget = "master"
			case hasW:
				lgTarget = "worker"
			}
			if lgTarget == "" {
				a.logWarn("未安装任何组件。")
			} else if err := a.cmdLogs([]string{lgTarget}); err != nil {
				a.logErr("%v", err)
			}
			pauseMenu(r, a.Out)
		case "6":
			a.handleSecurityMenu(r)
		case "7":
			if a.handleMenuUninstall(r) {
				return nil
			}
			pauseMenu(r, a.Out)
		case "0", "q", "exit":
			return nil
		default:
			a.logWarn("无效选项: %s", choice)
		}
	}
}

func (a *App) handleMenuUninstall(r *bufio.Reader) bool {
	unTarget := a.chooseTargetInteractive(r, "卸载")
	if unTarget == "none" {
		hasResidual := a.HasMihubCaddyConfig() ||
			pathExists(a.Cfg.CLIBin) ||
			pathExists(a.Cfg.MasterBin) ||
			dirExists(a.Cfg.CLIDir) ||
			dirExists(a.Cfg.WorkerEtcDir)
		if !hasResidual {
			a.logWarn("未检测到已安装的服务或残留配置。")
			return false
		}
		a.logWarn("未检测到运行中的 Master/Worker 服务，但发现残留配置或快捷命令：")
		if a.HasMihubCaddyConfig() {
			fmt.Fprintf(a.Out, "  - Caddy 托管配置 (%s)\n", a.Cfg.Caddyfile)
		}
		if pathExists(a.Cfg.CLIBin) {
			fmt.Fprintf(a.Out, "  - 快捷管理命令 (%s)\n", a.Cfg.CLIBin)
		}
		if pathExists(a.Cfg.MasterBin) {
			fmt.Fprintf(a.Out, "  - CLI 主程序 (%s)\n", a.Cfg.MasterBin)
		}
		if dirExists(a.Cfg.CLIDir) {
			fmt.Fprintf(a.Out, "  - CLI/Master 配置目录 (%s)\n", a.Cfg.CLIDir)
		}
		if dirExists(a.Cfg.WorkerEtcDir) {
			fmt.Fprintf(a.Out, "  - Worker 配置目录 (%s)\n", a.Cfg.WorkerEtcDir)
		}

		rargs := []string{"all"}
		currentDataDir := a.Cfg.ResolveMasterDataDir()
		if dirExists(currentDataDir) || dirExists(a.Cfg.CLIDir) || dirExists(a.Cfg.WorkerEtcDir) {
			if a.promptConfirmReader(r, fmt.Sprintf("是否同时删除残留数据库 (%s) 与配置目录 (%s* / %s)？", currentDataDir, a.Cfg.CLIDir, a.Cfg.WorkerEtcDir), false) {
				rargs = append(rargs, "--purge")
			}
		}
		if a.promptConfirmReader(r, fmt.Sprintf("确认清理上述残留项并自删除 %s？", a.Cfg.CLIBin), false) {
			if err := a.cmdUninstall(rargs); err != nil {
				a.logErr("%v", err)
			}
			if !pathExists(a.Cfg.CLIBin) {
				fmt.Fprintln(a.Out)
				a.logOK("已清理完成并退出菜单。")
				return true
			}
		} else {
			a.logInfo("已取消清理。")
		}
		return false
	}

	uargs := []string{unTarget}
	currentDataDir := a.Cfg.ResolveMasterDataDir()
	if a.promptConfirmReader(r, fmt.Sprintf("是否同时删除数据库 (%s) 与配置目录 (%s* / %s)？", currentDataDir, a.Cfg.CLIDir, a.Cfg.WorkerEtcDir), false) {
		uargs = append(uargs, "--purge")
	}
	if a.promptConfirmReader(r, fmt.Sprintf("确认执行卸载 (%s)？", strings.Join(uargs, " ")), false) {
		if err := a.cmdUninstall(uargs); err != nil {
			a.logErr("%v", err)
		}
		if !pathExists(a.Cfg.CLIBin) {
			fmt.Fprintln(a.Out)
			a.logOK("已卸载完成并退出菜单。")
			return true
		}
	} else {
		a.logInfo("已取消卸载。")
	}
	return false
}
