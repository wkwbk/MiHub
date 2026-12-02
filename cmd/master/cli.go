package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/config"
	"github.com/wkwbk/MiHub/internal/db"
)

type passwordPromptFunc func(prompt string) (string, error)

func isMasterSubcommand(arg string) bool {
	switch arg {
	case "init", "reset-password", "reset-path", "disable-2fa", "info":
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

		fmt.Fprintf(stdout, "Data Dir         : %s\n", info.DataDir)
		fmt.Fprintf(stdout, "Database         : %s (%s)\n", info.DBPath, dbState)
		fmt.Fprintf(stdout, "Login Path       : %s\n", info.LoginPath)
		fmt.Fprintf(stdout, "Password Set     : %s\n", pwSet)
		fmt.Fprintf(stdout, "2FA Enabled      : %s\n", twoFA)
		return 0

	default:
		fmt.Fprintf(stderr, "[master] unknown subcommand: %s\n", subcmd)
		return 2
	}
}
