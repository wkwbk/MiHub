package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/config"
)

var masterVersion = "0.3.0-beta.7"

func main() {
	cfg := config.LoadFromEnv()

	listen := flag.String("listen", cfg.ListenAddr, "HTTP listen address")
	adminToken := flag.String("token", cfg.AdminToken, "Bearer token for MiHub Panel")
	workerToken := flag.String("worker-token", config.EnvOrDefault("MIHUB_WORKER_TOKEN", ""), "Bearer token for Worker Agents (defaults to --token)")
	probeCoreBin := flag.String("core-bin", cfg.ProbeCoreBin, "Optional path to sing-box or mihomo binary for real multi-protocol probing")
	dataDir := flag.String("data-dir", cfg.DataDir, "Directory for persisted master state and SQLite DB")
	certsDir := flag.String("certs-dir", cfg.CertsDir, "Directory for centrally managed ACME DNS-01 certificates")
	repoSlug := flag.String("repo", cfg.RepoSlug, "GitHub owner/repo allowed in Master proxy relay")
	devProxy := flag.String("dev-proxy", cfg.DevProxyURL, "Optional Vite dev server URL for WebUI reverse proxy")
	authMode := flag.String("auth-mode", cfg.AuthMode, "Admin auth mode: cookie, bearer, or dual")
	allowPrivateFetch := flag.Bool("allow-private-fetch", cfg.AllowPrivateFetch, "Allow fetching private/loopback upstream subscription URLs (local dev/E2E only)")
	flag.Parse()

	wToken := strings.TrimSpace(*workerToken)
	if wToken == "" {
		wToken = *adminToken
	}

	instance := app.New(app.Options{
		DataDir:               *dataDir,
		CertsDir:              *certsDir,
		ListenAddr:            *listen,
		AuthMode:              app.AuthMode(strings.ToLower(strings.TrimSpace(*authMode))),
		DesktopToken:          cfg.DesktopToken,
		AdminToken:            *adminToken,
		WorkerToken:           wToken,
		AdminPassword:         cfg.AdminPassword,
		CookieSecret:          cfg.CookieSecret,
		CORSOrigins:           cfg.CORSOrigins,
		PublicURL:             cfg.PublicURL,
		DevProxyURL:           *devProxy,
		ProbeCoreBin:          *probeCoreBin,
		Repo:                  *repoSlug,
		Version:               masterVersion,
		TurnstileSiteKey:      cfg.TurnstileSiteKey,
		TurnstileSecretKey:    cfg.TurnstileSecretKey,
		DisableLoginTurnstile: cfg.DisableLoginTurnstile,
		DisableLogin2FA:       cfg.DisableLogin2FA,
		AllowPrivateFetch:     *allowPrivateFetch,
		CronSecret:            cfg.CronSecret,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := instance.Start(ctx); err != nil {
		log.Fatalf("[master] init failed: %v", err)
	}
	log.Printf("[master] MiHub Master %s listening on %s (dataDir=%s)", masterVersion, instance.BaseURL(), *dataDir)

	<-ctx.Done()
	log.Printf("[master] shutdown signal received, draining...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := instance.Shutdown(shutdownCtx); err != nil {
		log.Printf("[master] shutdown completed with warning: %v", err)
	}
}
