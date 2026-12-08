package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/config"
	"github.com/wkwbk/MiHub/internal/logging"
)

var masterVersion = "0.0.0-dev"

func main() {
	if len(os.Args) > 1 && isMasterSubcommand(os.Args[1]) {
		os.Exit(runSubcommand(os.Args[1], os.Args[2:], os.Stdout, os.Stderr, defaultReadPassword))
	}

	cfg := config.LoadFromEnv()

	listen := flag.String("listen", cfg.ListenAddr, "HTTP listen address")
	workerToken := flag.String("worker-token", cfg.WorkerToken, "Bearer token for Worker Agents (auto-loaded/generated in SQLite if empty)")
	probeCoreBin := flag.String("core-bin", cfg.ProbeCoreBin, "Optional path to sing-box binary for real multi-protocol probing")
	probeXrayBin := flag.String("xray-bin", cfg.ProbeXrayBin, "Optional path to xray binary for XHTTP/ECH/KCP multi-protocol probing")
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
		return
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
		log.Fatalf("[master] init logger failed: %v", err)
	}
	defer func() {
		_ = logMgr.Close()
	}()
	logMgr.InstallGlobal()

	wToken := strings.TrimSpace(*workerToken)

	instance := app.New(app.Options{
		DataDir:               *dataDir,
		CertsDir:              *certsDir,
		TLSCertFile:           *tlsCert,
		TLSKeyFile:            *tlsKey,
		DisableTLS:            *disableTLS,
		ListenAddr:            *listen,
		AuthMode:              app.AuthMode(strings.ToLower(strings.TrimSpace(*authMode))),
		DesktopToken:          cfg.DesktopToken,
		WorkerToken:           wToken,
		AdminPassword:         cfg.AdminPassword,
		CookieSecret:          cfg.CookieSecret,
		CORSOrigins:           cfg.CORSOrigins,
		PublicURL:             cfg.PublicURL,
		DevProxyURL:           *devProxy,
		ProbeCoreBin:          *probeCoreBin,
		ProbeXrayBin:          *probeXrayBin,
		Repo:                  *repoSlug,
		Version:               masterVersion,
		TurnstileSiteKey:      cfg.TurnstileSiteKey,
		TurnstileSecretKey:    cfg.TurnstileSecretKey,
		DisableLoginTurnstile: cfg.DisableLoginTurnstile,
		DisableLogin2FA:       cfg.DisableLogin2FA,
		AllowPrivateFetch:     *allowPrivateFetch,
		CronSecret:            cfg.CronSecret,
		Logger:                logMgr.StdLogger(),
		LogManager:            logMgr,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pprofCtx, cancelPprof := context.WithCancel(ctx)
	defer cancelPprof()
	startOptionalPprofServer(pprofCtx, *pprofListen)

	if err := instance.Start(ctx); err != nil {
		log.Fatalf("[master] init failed: %v", err)
	}
	log.Printf("[master] MiHub Master %s listening on %s (dataDir=%s)", masterVersion, instance.BaseURL(), *dataDir)

	select {
	case <-ctx.Done():
		log.Printf("[master] shutdown signal received, draining...")
	case err := <-instance.ServeErr():
		if err != nil {
			log.Printf("[master] server exited unexpectedly: %v", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := instance.Shutdown(shutdownCtx); err != nil {
		log.Printf("[master] shutdown completed with warning: %v", err)
	}
}

func startOptionalPprofServer(ctx context.Context, addr string) {
	listenAddr := strings.TrimSpace(addr)
	if listenAddr == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	go func() {
		log.Printf("[master] pprof server listening on http://%s/debug/pprof/", listenAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[master] pprof server error: %v", err)
		}
	}()
}
