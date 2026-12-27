package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/config"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/logging/pprofutil"
)

var masterVersion = "0.0.0-dev"

func main() {
	os.Exit(run())
}

func run() int {
	if len(os.Args) > 1 && isMasterSubcommand(os.Args[1]) {
		return runSubcommand(os.Args[1], os.Args[2:], os.Stdout, os.Stderr, defaultReadPassword)
	}

	cfg := config.LoadFromEnv()

	listen := flag.String("listen", cfg.ListenAddr, "HTTP listen address")
	workerToken := flag.String("worker-token", cfg.WorkerToken, "Bearer token for Worker Agents (auto-loaded/generated in SQLite if empty)")
	probeCoreBin := flag.String("core-bin", cfg.ProbeCoreBin, "Optional path to sing-box binary for real multi-protocol probing")
	probeXrayBin := flag.String("xray-bin", cfg.ProbeXrayBin, "Optional path to xray binary for XHTTP/ECH/KCP multi-protocol probing")
	probeMihomoBin := flag.String("mihomo-bin", cfg.ProbeMihomoBin, "Optional path to mihomo binary for Clash/AmneziaWG/MASQUE/OpenVPN multi-protocol probing")
	dataDir := flag.String("data-dir", cfg.DataDir, "Directory for persisted master state and SQLite DB")
	certsDir := flag.String("certs-dir", cfg.CertsDir, "Directory for centrally managed ACME DNS-01 certificates")
	tlsCert := flag.String("tls-cert", cfg.TLSCertFile, "Optional TLS certificate PEM file path to serve panel over HTTPS")
	tlsKey := flag.String("tls-key", cfg.TLSKeyFile, "Optional TLS private key PEM file path to serve panel over HTTPS")
	disableTLS := flag.Bool("disable-tls", cfg.DisableTLS, "Force disable native panel HTTPS even if configured in SQLite")
	repoSlug := flag.String("repo", cfg.RepoSlug, "GitHub owner/repo allowed in Master proxy relay")
	devProxy := flag.String("dev-proxy", cfg.DevProxyURL, "Optional Vite dev server URL for WebUI reverse proxy")
	authMode := flag.String("auth-mode", cfg.AuthMode, "Admin auth mode: cookie, bearer, or dual")
	allowPrivateFetch := flag.Bool("allow-private-fetch", cfg.AllowPrivateFetch, "Allow fetching private/loopback upstream subscription URLs (local dev/E2E only)")
	logLevel := flag.String("log-level", cfg.LogLevel, "Minimum log level: debug, info, warn, error")
	logFormat := flag.String("log-format", cfg.LogFormat, "Log output format: text or json")
	logDir := flag.String("log-dir", cfg.LogDir, "Directory for rotating master log files (default <data-dir>/logs)")
	logHTTPAll := flag.Bool("log-http-all", cfg.LogHTTPAll, "Log all HTTP requests including 2xx/3xx responses")
	pprofListen := flag.String("pprof-listen", cfg.PprofListen, "Optional pprof HTTP listen address (e.g. 127.0.0.1:6060; disabled when empty)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(masterVersion)
		return 0
	}

	effectiveLogDir := strings.TrimSpace(*logDir)
	if effectiveLogDir == "" {
		effectiveLogDir = filepath.Join(*dataDir, "logs")
	}
	logMgr, err := logging.NewManager(logging.Config{
		Level:         *logLevel,
		Format:        *logFormat,
		LogHTTPAll:    *logHTTPAll,
		Dir:           effectiveLogDir,
		Filename:      "master.log",
		MaxFileSizeMB: cfg.LogMaxSizeMB,
		MaxBackups:    cfg.LogMaxBackups,
		MaxAgeDays:    cfg.LogMaxAgeDays,
		Output:        os.Stderr,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[master] init logger failed: %v\n", err)
		return 1
	}
	defer func() {
		_ = logMgr.Close()
	}()
	logMgr.InstallGlobal()

	wToken := strings.TrimSpace(*workerToken)

	instance := app.New(app.Options{
		Mode:                  app.AppModeServer,
		DataDir:               *dataDir,
		CertsDir:              *certsDir,
		TLSCertFile:           *tlsCert,
		TLSKeyFile:            *tlsKey,
		DisableTLS:            *disableTLS,
		ListenAddr:            *listen,
		AuthMode:              app.AuthMode(strings.ToLower(strings.TrimSpace(*authMode))),
		WorkerToken:           wToken,
		AdminPassword:         cfg.AdminPassword,
		CookieSecret:          cfg.CookieSecret,
		MasterKey:             cfg.MasterKey,
		CORSOrigins:           cfg.CORSOrigins,
		PublicURL:             cfg.PublicURL,
		DevProxyURL:           *devProxy,
		ProbeCoreBin:          *probeCoreBin,
		ProbeXrayBin:          *probeXrayBin,
		ProbeMihomoBin:        *probeMihomoBin,
		Repo:                  *repoSlug,
		Version:               masterVersion,
		TurnstileSiteKey:      cfg.TurnstileSiteKey,
		TurnstileSecretKey:    cfg.TurnstileSecretKey,
		DisableLoginTurnstile: cfg.DisableLoginTurnstile,
		DisableLogin2FA:       cfg.DisableLogin2FA,
		AllowPrivateFetch:     *allowPrivateFetch,
		CronSecret:            cfg.CronSecret,
		GitHubToken:           cfg.GitHubToken,
		Logger:                logMgr.StdLogger(),
		LogManager:            logMgr,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pprofCtx, cancelPprof := context.WithCancel(ctx)
	defer cancelPprof()
	pprofutil.StartOptionalPprofServer(pprofCtx, *pprofListen, "master")

	sysLog := logMgr.Module("system")
	if err := instance.Start(ctx); err != nil {
		sysLog.Error("master start failed", "op", "system.start", "err", err.Error())
		return 1
	}
	sysLog.Info("master started", "op", "system.start", "version", masterVersion, "listen", instance.BaseURL(), "data_dir", *dataDir)

	exitCode := 0
	select {
	case <-ctx.Done():
		sysLog.Info("shutdown signal received", "op", "system.shutdown")
	case err := <-instance.ServeErr():
		if err != nil {
			exitCode = 1
			sysLog.Error("http server exited unexpectedly", "op", "system.serve", "err", err.Error())
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := instance.Shutdown(shutdownCtx); err != nil {
		sysLog.Warn("master shutdown completed with warning", "op", "system.shutdown", "err", err.Error())
	}
	return exitCode
}
