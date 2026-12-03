package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/config"
	"github.com/wkwbk/MiHub/internal/ctl"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

type passwordPromptFunc func(prompt string) (string, error)

func isMasterSubcommand(arg string) bool {
	switch arg {
	case "init", "reset-password", "reset-path", "disable-2fa", "disable-tls", "healthcheck", "info", "ctl":
		return true
	default:
		return false
	}
}

func defaultDataDir() string {
	return config.EnvOrDefault("MIHUB_DATA_DIR", "./data/master")
}

func defaultReadPassword(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", fmt.Errorf("标准输入不是交互式终端，请通过 --password 参数传入新密码")
	}
	fmt.Fprint(os.Stderr, prompt)
	raw, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("读取终端密码失败: %w", err)
	}
	return string(raw), nil
}

func runSubcommand(subcmd string, args []string, stdout, stderr io.Writer, promptPassword passwordPromptFunc) int {
	if promptPassword == nil {
		promptPassword = defaultReadPassword
	}
	ctx := context.Background()

	switch subcmd {
	case "init":
		fs := flag.NewFlagSet("init", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "Directory for persisted master state and SQLite DB")
		force := fs.Bool("force", false, "Regenerate admin password, cookie secret, login path, and worker token even if already initialized")
		if err := fs.Parse(args); err != nil {
			return 2
		}

		database, err := db.Open(ctx, db.ResolvePath(*dataDir))
		if err != nil {
			fmt.Fprintf(stderr, "[master] init failed: %v\n", err)
			return 1
		}
		res, initErr := auth.InitDatabase(ctx, database, *dataDir, *force)
		closeErr := database.Close()
		if initErr != nil {
			fmt.Fprintf(stderr, "[master] init failed: %v\n", initErr)
			return 1
		}
		if closeErr != nil {
			fmt.Fprintf(stderr, "[master] database close failed: %v\n", closeErr)
			return 1
		}

		if res.AlreadyInitialized {
			fmt.Fprintln(stdout, "MiHub Master 已初始化，保留现有数据库凭据未改动（如需重置请使用 --force）。")
			fmt.Fprintf(stdout, "Data Dir         : %s\n", res.DataDir)
			fmt.Fprintf(stdout, "Login Path       : %s\n", res.LoginPath)
			return 0
		}

		fmt.Fprintln(stdout, "============================================================")
		fmt.Fprintln(stdout, "  MiHub Master 初始化完成（以下初始凭据仅展示一次，请妥善保存）")
		fmt.Fprintln(stdout, "============================================================")
		fmt.Fprintf(stdout, "  Data Dir           : %s\n", res.DataDir)
		fmt.Fprintf(stdout, "  Login Path         : %s\n", res.LoginPath)
		fmt.Fprintf(stdout, "  Admin Password     : %s\n", res.AdminPassword)
		fmt.Fprintf(stdout, "  Subscription Token : %s\n", res.SubToken)
		fmt.Fprintf(stdout, "  Worker Token       : %s\n", res.WorkerToken)
		fmt.Fprintln(stdout, "============================================================")
		return 0

	case "reset-password":
		fs := flag.NewFlagSet("reset-password", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "Directory for persisted master state and SQLite DB")
		password := fs.String("password", "", "New admin password (at least 8 characters; prompts interactively if omitted)")
		if err := fs.Parse(args); err != nil {
			return 2
		}

		newPass := *password
		if strings.TrimSpace(newPass) == "" {
			p1, err := promptPassword("请输入新管理员密码（至少 8 位）: ")
			if err != nil {
				fmt.Fprintf(stderr, "[master] reset-password failed: %v\n", err)
				return 1
			}
			if len(auth.NormalizeSecret(p1)) < 8 {
				fmt.Fprintln(stderr, "[master] reset-password failed: 新密码长度至少为 8 位")
				return 1
			}
			p2, err := promptPassword("请再次确认新管理员密码: ")
			if err != nil {
				fmt.Fprintf(stderr, "[master] reset-password failed: %v\n", err)
				return 1
			}
			if auth.NormalizeSecret(p1) != auth.NormalizeSecret(p2) {
				fmt.Fprintln(stderr, "[master] reset-password failed: 两次输入的新密码不一致")
				return 1
			}
			newPass = p1
		}
		if len(auth.NormalizeSecret(newPass)) < 8 {
			fmt.Fprintln(stderr, "[master] reset-password failed: 新密码长度至少为 8 位")
			return 1
		}

		database, err := db.Open(ctx, db.ResolvePath(*dataDir))
		if err != nil {
			fmt.Fprintf(stderr, "[master] reset-password failed: %v\n", err)
			return 1
		}
		resetErr := auth.ResetPassword(ctx, database, newPass)
		closeErr := database.Close()
		if resetErr != nil {
			fmt.Fprintf(stderr, "[master] reset-password failed: %v\n", resetErr)
			return 1
		}
		if closeErr != nil {
			fmt.Fprintf(stderr, "[master] database close failed: %v\n", closeErr)
			return 1
		}
		fmt.Fprintln(stdout, "管理员密码已更新，并已轮换 COOKIE_SECRET（所有旧会话已吊销）。")
		return 0

	case "reset-path":
		fs := flag.NewFlagSet("reset-path", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "Directory for persisted master state and SQLite DB")
		customPath := fs.String("path", "", "Explicit custom login path starting with '/' (generates random stealth path if omitted)")
		if err := fs.Parse(args); err != nil {
			return 2
		}

		database, err := db.Open(ctx, db.ResolvePath(*dataDir))
		if err != nil {
			fmt.Fprintf(stderr, "[master] reset-path failed: %v\n", err)
			return 1
		}
		resolved, resetErr := auth.ResetLoginPath(ctx, database, *customPath)
		closeErr := database.Close()
		if resetErr != nil {
			fmt.Fprintf(stderr, "[master] reset-path failed: %v\n", resetErr)
			return 1
		}
		if closeErr != nil {
			fmt.Fprintf(stderr, "[master] database close failed: %v\n", closeErr)
			return 1
		}
		fmt.Fprintln(stdout, "管理员登录路径已更新：")
		fmt.Fprintf(stdout, "Login Path       : %s\n", resolved)
		return 0

	case "disable-2fa":
		fs := flag.NewFlagSet("disable-2fa", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "Directory for persisted master state and SQLite DB")
		if err := fs.Parse(args); err != nil {
			return 2
		}

		database, err := db.Open(ctx, db.ResolvePath(*dataDir))
		if err != nil {
			fmt.Fprintf(stderr, "[master] disable-2fa failed: %v\n", err)
			return 1
		}
		disableErr := auth.DisableTwoFactor(ctx, database)
		closeErr := database.Close()
		if disableErr != nil {
			fmt.Fprintf(stderr, "[master] disable-2fa failed: %v\n", disableErr)
			return 1
		}
		if closeErr != nil {
			fmt.Fprintf(stderr, "[master] database close failed: %v\n", closeErr)
			return 1
		}
		fmt.Fprintln(stdout, "两步验证 (2FA) 已关闭，已清除绑定密钥与备用恢复码。")
		return 0

	case "disable-tls":
		fs := flag.NewFlagSet("disable-tls", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "Directory for persisted master state and SQLite DB")
		if err := fs.Parse(args); err != nil {
			return 2
		}

		database, err := db.Open(ctx, db.ResolvePath(*dataDir))
		if err != nil {
			fmt.Fprintf(stderr, "[master] disable-tls failed: %v\n", err)
			return 1
		}
		settingsRepo := repo.NewSettingsRepo(database)
		var cfg app.PanelTLSConfig
		_, readErr := settingsRepo.GetJSON(ctx, repo.SettingsKeyPanelTLS, &cfg)
		if readErr != nil {
			_ = database.Close()
			fmt.Fprintf(stderr, "[master] disable-tls failed: %v\n", readErr)
			return 1
		}
		cfg.Enabled = false
		writeErr := settingsRepo.PutJSON(ctx, repo.SettingsKeyPanelTLS, cfg)
		closeErr := database.Close()
		if writeErr != nil {
			fmt.Fprintf(stderr, "[master] disable-tls failed: %v\n", writeErr)
			return 1
		}
		if closeErr != nil {
			fmt.Fprintf(stderr, "[master] database close failed: %v\n", closeErr)
			return 1
		}
		fmt.Fprintln(stdout, "面板原生 HTTPS 已关闭（已保留证书路径配置），重启 Master 后将以 HTTP 启动。")
		return 0

	case "healthcheck":
		fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
		fs.SetOutput(stderr)
		listen := fs.String("listen", config.EnvOrDefault("MIHUB_LISTEN", "127.0.0.1:18080"), "Master listen address to probe")
		timeout := fs.Duration("timeout", 3*time.Second, "Healthcheck request timeout")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		if err := runHealthcheck(ctx, *listen, *timeout); err != nil {
			fmt.Fprintf(stderr, "[master] healthcheck failed: %v\n", err)
			return 1
		}
		return 0

	case "info":
		fs := flag.NewFlagSet("info", flag.ContinueOnError)
		fs.SetOutput(stderr)
		dataDir := fs.String("data-dir", defaultDataDir(), "Directory for persisted master state and SQLite DB")
		if err := fs.Parse(args); err != nil {
			return 2
		}

		info, err := auth.ReadInstanceInfo(ctx, *dataDir)
		if err != nil {
			fmt.Fprintf(stderr, "[master] info failed: %v\n", err)
			return 1
		}

		dbState := "not initialized"
		if info.DBExists {
			dbState = "initialized"
		}
		pwSet := "no"
		if info.HasPassword {
			pwSet = "yes"
		}
		twoFA := "no"
		if info.TwoFactorEnabled {
			twoFA = "yes"
		}
		tlsLabel := "disabled"
		if info.DBExists {
			if database, openErr := db.Open(ctx, info.DBPath); openErr == nil {
				var tlsCfg app.PanelTLSConfig
				if found, err := repo.NewSettingsRepo(database).GetJSON(ctx, repo.SettingsKeyPanelTLS, &tlsCfg); err == nil && found && tlsCfg.Enabled {
					tlsLabel = fmt.Sprintf("enabled (%s)", tlsCfg.CertFile)
				}
				_ = database.Close()
			}
		}

		fmt.Fprintf(stdout, "Data Dir         : %s\n", info.DataDir)
		fmt.Fprintf(stdout, "Database         : %s (%s)\n", info.DBPath, dbState)
		fmt.Fprintf(stdout, "Login Path       : %s\n", info.LoginPath)
		fmt.Fprintf(stdout, "Password Set     : %s\n", pwSet)
		fmt.Fprintf(stdout, "2FA Enabled      : %s\n", twoFA)
		fmt.Fprintf(stdout, "Panel TLS        : %s\n", tlsLabel)
		return 0

	case "ctl":
		return ctl.NewApp(ctl.Options{
			Version: masterVersion,
			In:      os.Stdin,
			Out:     stdout,
			ErrOut:  stderr,
		}).Run(args)

	default:
		fmt.Fprintf(stderr, "[master] unknown subcommand: %s\n", subcmd)
		return 2
	}
}

func runHealthcheck(ctx context.Context, listenAddr string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(listenAddr))
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", listenAddr, err)
	}
	switch strings.TrimSpace(host) {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	target := net.JoinHostPort(host, port)

	probe := func(scheme string) (int, error) {
		probeCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		tr := &http.Transport{}
		if scheme == "https" {
			tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		}
		defer tr.CloseIdleConnections()

		client := &http.Client{
			Timeout:   timeout,
			Transport: tr,
		}
		req, reqErr := http.NewRequestWithContext(probeCtx, http.MethodGet, scheme+"://"+target+"/api/health", nil)
		if reqErr != nil {
			return 0, reqErr
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			return 0, doErr
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}

	status, httpErr := probe("http")
	if httpErr == nil && status == http.StatusOK {
		return nil
	}
	if httpErr != nil || status == http.StatusBadRequest {
		tlsStatus, tlsErr := probe("https")
		if tlsErr == nil && tlsStatus == http.StatusOK {
			return nil
		}
		if tlsErr != nil {
			if httpErr != nil {
				return fmt.Errorf("http=%v; https=%v", httpErr, tlsErr)
			}
			return fmt.Errorf("http status=%d; https=%v", status, tlsErr)
		}
		return fmt.Errorf("unexpected HTTPS health status %d", tlsStatus)
	}
	return fmt.Errorf("unexpected HTTP health status %d", status)
}
