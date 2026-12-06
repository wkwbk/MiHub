package ctl

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
)

var (
	domainRe      = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$`)
	strictPortRe  = regexp.MustCompile(`^[1-9][0-9]*$`)
	ipv4LiteralRe = regexp.MustCompile(`^([0-9]{1,3}\.){3}[0-9]{1,3}$`)
)

// ValidatePublicIP validates that raw is a public unicast IPv4 or global-unicast IPv6 (2000::/3).
func ValidatePublicIP(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "[")
	cleaned = strings.TrimSuffix(cleaned, "]")
	if cleaned == "" {
		return "", fmt.Errorf("公网 IP 不能为空")
	}

	addr, err := netip.ParseAddr(cleaned)
	if err != nil {
		return "", fmt.Errorf("无效的 IP 地址格式: %s", raw)
	}
	if addr.Is4In6() {
		return "", fmt.Errorf("请直接输入原生公网 IPv4 或 IPv6，而非 IPv4 映射地址 (%s)", raw)
	}
	if addr.Zone() != "" {
		return "", fmt.Errorf("公网 IP 不应包含区域标识: %s", raw)
	}

	ip := net.IP(addr.AsSlice())
	if netutil.IsPrivateOrReservedIP(ip) {
		return "", fmt.Errorf("地址 %s 属于私网 / NAT / 回环或保留 IP 段，无法申请 Let's Encrypt 公网 IP 证书", raw)
	}
	if addr.Is6() {
		b := addr.As16()
		if (b[0] & 0xe0) != 0x20 {
			return "", fmt.Errorf("地址 %s 不属于全球单播公网 IPv6 段 (2000::/3)，无法申请证书", raw)
		}
	}
	return addr.String(), nil
}

// ValidateDomain checks whether domain is a valid non-IP hostname with at least one dot.
func ValidateDomain(domain string) error {
	d := strings.TrimSpace(domain)
	if !domainRe.MatchString(d) {
		return fmt.Errorf("无效的域名格式: %s", domain)
	}
	return nil
}

// ValidateHTTPSPort parses and validates an HTTPS listening port (1-65535, excluding 80).
func ValidateHTTPSPort(portStr string) (int, error) {
	p := strings.TrimSpace(portStr)
	if !strictPortRe.MatchString(p) {
		return 0, fmt.Errorf("无效的端口号: %s（请输入 1-65535 整数，不能有前导零）", portStr)
	}
	port, err := strconv.Atoi(p)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("端口号超出范围 (1-65535): %s", portStr)
	}
	if port == 80 {
		return 0, fmt.Errorf("80 端口保留用于 Let's Encrypt HTTP-01 验证与自动续签，不能作为 HTTPS 监听端口")
	}
	return port, nil
}

// DetectPublicIPv4 probes external echo endpoints over IPv4 to discover the server's public IPv4.
func (a *App) DetectPublicIPv4(ctx context.Context) (string, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(dCtx context.Context, _ string, addr string) (net.Conn, error) {
			return dialer.DialContext(dCtx, "tcp4", addr)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: tr,
	}

	endpoints := []string{
		"https://api.ipify.org",
		"https://ifconfig.me",
		"https://ipv4.icanhazip.com",
	}
	for _, endpoint := range endpoints {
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
		ip := strings.TrimSpace(string(body))
		if ipv4LiteralRe.MatchString(ip) {
			if canonical, valErr := ValidatePublicIP(ip); valErr == nil {
				return canonical, nil
			}
		}
	}
	return "", fmt.Errorf("自动探测公网 IPv4 失败")
}

func isLocalPortAvailable(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// GenerateRandomHTTPSPort picks a random unprivileged high TCP port in [20000, 50000].
func GenerateRandomHTTPSPort() int {
	const minPort = 20000
	const span = 30001
	var last int
	for i := 0; i < 20; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(span))
		if err != nil {
			last = minPort + (i * 137)
		} else {
			last = minPort + int(n.Int64())
		}
		if isLocalPortAvailable(last) {
			return last
		}
	}
	if last == 0 {
		return 28443
	}
	return last
}

// ParseNonCaddyListeners parses ss/netstat/lsof output for non-Caddy listeners on port.
func ParseNonCaddyListeners(tool, output string, port int) []string {
	suffix := ":" + strconv.Itoa(port)
	var matches []string
	lines := strings.Split(output, "\n")
	for idx, raw := range lines {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		switch tool {
		case "ss":
			if idx == 0 && strings.HasPrefix(lower, "state") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 4 && strings.HasSuffix(fields[3], suffix) && !strings.Contains(lower, "caddy") {
				matches = append(matches, line)
			}
		case "netstat":
			if strings.HasPrefix(lower, "active ") || strings.HasPrefix(lower, "proto") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 4 && strings.HasSuffix(fields[3], suffix) && !strings.Contains(lower, "caddy") {
				matches = append(matches, line)
			}
		case "lsof":
			if idx == 0 && strings.HasPrefix(lower, "command") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 1 && !strings.Contains(strings.ToLower(fields[0]), "caddy") {
				matches = append(matches, line)
			}
		}
	}
	return matches
}

// FindNonCaddyPortListeners inspects listening sockets for non-Caddy processes on port.
func (a *App) FindNonCaddyPortListeners(port int) []string {
	if _, err := a.Runner.LookPath("ss"); err == nil {
		out, _ := a.Runner.Output("ss", "-tlnp")
		return ParseNonCaddyListeners("ss", out, port)
	}
	if _, err := a.Runner.LookPath("netstat"); err == nil {
		out, _ := a.Runner.Output("netstat", "-tlnp")
		return ParseNonCaddyListeners("netstat", out, port)
	}
	if _, err := a.Runner.LookPath("lsof"); err == nil {
		out, _ := a.Runner.Output("lsof", "-nP", fmt.Sprintf("-iTCP:%d", port), "-sTCP:LISTEN")
		return ParseNonCaddyListeners("lsof", out, port)
	}
	return nil
}

// PrintExternalProxyGuide prints Nginx reverse-proxy configuration instructions to ErrOut.
func (a *App) PrintExternalProxyGuide(listenAddr, loginPath string) {
	if listenAddr == "" {
		listenAddr = defaultListenAddr
	}
	if loginPath == "" {
		loginPath = "/panel/login"
	}
	cardLines := []string{
		a.styleBold("外部反向代理配置指引") + "  " + a.styleDim("反代至 "+listenAddr),
		boxDivider,
		fmt.Sprintf("MiHub Master 仅监听本机 %s，无需占用 80/443。", a.styleCyan(listenAddr)),
		fmt.Sprintf("可在已有 Nginx / Apache / 宿主反代中转发至 %s", a.styleCyan("http://"+listenAddr)),
	}
	fmt.Fprintf(a.ErrOut, "\n%s", a.box(defaultBoxWidth, cardLines))
	fmt.Fprintf(a.ErrOut, "%s\n", a.styleDim("Nginx 示例 (server 块内):"))
	fmt.Fprintf(a.ErrOut, "%s\n", a.divider(defaultBoxWidth))
	fmt.Fprintf(a.ErrOut, "  location / {\n")
	fmt.Fprintf(a.ErrOut, "      proxy_pass http://%s;\n", listenAddr)
	fmt.Fprintf(a.ErrOut, "      proxy_http_version 1.1;\n")
	fmt.Fprintf(a.ErrOut, "      proxy_set_header Host $host;\n")
	fmt.Fprintf(a.ErrOut, "      proxy_set_header X-Real-IP $remote_addr;\n")
	fmt.Fprintf(a.ErrOut, "      proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n")
	fmt.Fprintf(a.ErrOut, "      proxy_set_header X-Forwarded-Proto $scheme;\n")
	fmt.Fprintf(a.ErrOut, "      proxy_set_header Upgrade $http_upgrade;\n")
	fmt.Fprintf(a.ErrOut, "      proxy_set_header Connection \"upgrade\";\n")
	fmt.Fprintf(a.ErrOut, "      proxy_buffering off;\n")
	fmt.Fprintf(a.ErrOut, "  }\n")
	fmt.Fprintf(a.ErrOut, "%s\n", a.divider(defaultBoxWidth))
	fmt.Fprintf(a.ErrOut, "  %s 安装 Master 时可加 %s 跳过 Caddy；登录路径: %s\n\n",
		a.styleDim("提示:"), a.styleBold("--skip-caddy"), a.styleCyan(loginPath))
}

// PrintAccessHints prints local/tunnel access options when Caddy HTTPS is skipped.
func (a *App) PrintAccessHints(listenAddr, loginPath string) {
	if listenAddr == "" {
		listenAddr = defaultListenAddr
	}
	if loginPath == "" {
		loginPath = "/panel/login"
	}
	vpsIP := "<VPS_IP>"
	if detected, err := a.DetectPublicIPv4(context.Background()); err == nil && detected != "" {
		vpsIP = detected
	}

	fmt.Fprintf(a.Out, "\n%s\n", a.sectionHeader("外部安全接入方式（任选其一）"))
	fmt.Fprintf(a.Out, "%s\n", a.divider(defaultBoxWidth))
	fmt.Fprintf(a.Out, "  %s  %s\n", a.styleBold("1"), "Caddyfile 反代片段")
	fmt.Fprintf(a.Out, "     %s\n", a.styleDim("example.com {"))
	fmt.Fprintf(a.Out, "     %s\n", a.styleDim("    reverse_proxy "+listenAddr))
	fmt.Fprintf(a.Out, "     %s\n", a.styleDim("}"))
	fmt.Fprintf(a.Out, "  %s  %s\n", a.styleBold("2"), "Cloudflare Tunnel 映射目标")
	fmt.Fprintf(a.Out, "     %s\n", a.styleCyan("http://"+listenAddr))
	fmt.Fprintf(a.Out, "  %s  %s\n", a.styleBold("3"), "SSH 隧道本地直连")
	fmt.Fprintf(a.Out, "     %s\n", a.styleCyan(fmt.Sprintf("ssh -L 18080:%s root@%s", listenAddr, vpsIP)))
	fmt.Fprintf(a.Out, "     %s %s\n", a.styleDim("浏览器访问:"), a.styleCyan(fmt.Sprintf("http://%s%s", listenAddr, loginPath)))
	fmt.Fprintf(a.Out, "%s\n\n", a.divider(defaultBoxWidth))
}

// CheckCaddyPortConflicts checks port 80 and httpsPort for non-Caddy listeners.
func (a *App) CheckCaddyPortConflicts(httpsPort int, listenAddr, loginPath string, checkPort80 bool) error {
	var conflicts80, conflictsHTTPS []string
	if checkPort80 {
		conflicts80 = a.FindNonCaddyPortListeners(80)
	}
	if httpsPort != 80 {
		conflictsHTTPS = a.FindNonCaddyPortListeners(httpsPort)
	}
	if len(conflicts80) == 0 && len(conflictsHTTPS) == 0 {
		return nil
	}

	a.logWarn("检测到目标端口已被非 Caddy 进程占用（如 nginx / apache2 / httpd / docker-proxy 等）：")
	if len(conflicts80) > 0 {
		fmt.Fprintf(a.ErrOut, "  [80/tcp 占用进程]\n")
		for _, c := range conflicts80 {
			fmt.Fprintf(a.ErrOut, "    %s\n", c)
		}
	}
	if len(conflictsHTTPS) > 0 {
		fmt.Fprintf(a.ErrOut, "  [%d/tcp 占用进程]\n", httpsPort)
		for _, c := range conflictsHTTPS {
			fmt.Fprintf(a.ErrOut, "    %s\n", c)
		}
	}
	a.logWarn("为保障现有站点安全，MiHub 绝不会强行停止或覆写宿主机已有 Web 服务（Nginx/Apache 等）。")
	a.logWarn("建议跳过 Caddy 配置，并直接在现有反向代理中转发至 127.0.0.1 端口 (%s)。", listenAddr)
	a.PrintExternalProxyGuide(listenAddr, loginPath)

	if a.IsTTY() {
		if !a.promptConfirm("检测到端口被非 Caddy 进程占用，强烈建议跳过 Caddy 配置以免冲突。是否仍强制继续配置 Caddy？", false) {
			a.logInfo("已中止 Caddy 配置步骤（未修改 %s，未触动现有服务）。", a.Cfg.Caddyfile)
			return fmt.Errorf("已取消 Caddy 配置")
		}
		return nil
	}

	return fmt.Errorf("非交互模式下检测到端口占用冲突，已自动中止 Caddy 配置步骤（未修改 %s）", a.Cfg.Caddyfile)
}
