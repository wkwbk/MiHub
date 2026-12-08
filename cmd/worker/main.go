package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/netutil"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/snimux"
	"github.com/wkwbk/MiHub/internal/agent/stats"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

var workerVersion = "0.0.0-dev"

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envDurationSecondsOrDefault(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n > 0 {
			return n
		}
		return fallback
	}
	if d, err := time.ParseDuration(v); err == nil && d >= time.Second {
		return int(d / time.Second)
	}
	return fallback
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
		log.Printf("[worker] pprof server listening on http://%s/debug/pprof/", listenAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[worker] pprof server error: %v", err)
		}
	}()
}

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "install" || os.Args[1] == "uninstall") {
		os.Exit(runWorkerCLI(os.Args[1], os.Args[2:]))
	}

	hostname, _ := os.Hostname()
	masterURL := flag.String("master", envOrDefault("MIHUB_MASTER_URL", "http://127.0.0.1:18080"), "Master Agent base URL (http/https/ws/wss)")
	token := flag.String("token", envOrDefault("MIHUB_WORKER_TOKEN", ""), "Worker authentication token")
	modeFlag := flag.String("mode", envOrDefault("MIHUB_WORKER_MODE", ""), "Connection mode: pull (Worker->Master) or listen (Master->Worker)")
	listenAddr := flag.String("listen", envOrDefault("MIHUB_WORKER_LISTEN", ""), "WebSocket listen address for listen mode (e.g. 127.0.0.1:18443)")
	wsPath := flag.String("ws-path", envOrDefault("MIHUB_WORKER_WS_PATH", "/ws"), "WebSocket path for listen mode (default /ws)")
	tlsCert := flag.String("tls-cert", envOrDefault("MIHUB_WORKER_TLS_CERT", ""), "Optional TLS certificate PEM file for listen mode")
	tlsKey := flag.String("tls-key", envOrDefault("MIHUB_WORKER_TLS_KEY", ""), "Optional TLS private key PEM file for listen mode")
	tlsDomain := flag.String("tls-domain", envOrDefault("MIHUB_WORKER_TLS_DOMAIN", ""), "Optional domain for automatic Let's Encrypt ACME TLS in listen mode")
	tlsSelfSigned := flag.Bool("tls-self-signed", envOrDefault("MIHUB_WORKER_TLS_SELF_SIGNED", "") == "true", "Auto-generate a self-signed TLS certificate for listen mode (zero-config wss://)")
	proxyURL := flag.String("proxy", envOrDefault("MIHUB_PROXY", ""), "Optional HTTP/SOCKS5 outbound proxy URL for pull-mode WS")
	tlsInsecure := flag.Bool("tls-insecure", envOrDefault("MIHUB_TLS_INSECURE", "") == "true", "Skip TLS verification for pull-mode WS (use with caution)")
	workerID := flag.String("id", envOrDefault("MIHUB_WORKER_ID", "worker-"+hostname), "Unique Worker ID")
	workerName := flag.String("name", envOrDefault("MIHUB_WORKER_NAME", hostname), "Display name for this Worker")
	region := flag.String("region", envOrDefault("MIHUB_WORKER_REGION", "LOCAL"), "Optional region tag (e.g. JP, SG, US)")
	publicHost := flag.String("public-host", envOrDefault("MIHUB_PUBLIC_HOST", "127.0.0.1"), "Public IP or domain used in generated share links")
	configPath := flag.String("config-path", envOrDefault("MIHUB_XRAY_CONFIG", "./data/worker/xray-config.json"), "Path to write rendered Xray config.json")
	xrayBin := flag.String("xray-bin", envOrDefault("MIHUB_XRAY_BIN", "xray"), "Path or name of xray-core binary")
	singboxConfigPath := flag.String("singbox-config-path", envOrDefault("MIHUB_SINGBOX_CONFIG", "./data/worker/singbox-config.json"), "Path to write rendered sing-box config.json")
	singboxBin := flag.String("singbox-bin", envOrDefault("MIHUB_SINGBOX_BIN", "sing-box"), "Path or name of sing-box binary (started on demand for HY2/TUIC)")
	xrayAPI := flag.String("xray-api", envOrDefault("MIHUB_XRAY_API", "127.0.0.1:10085"), "Local Xray API address for statsquery")
	singboxAPI := flag.String("singbox-api", envOrDefault("MIHUB_SINGBOX_API", "127.0.0.1:10086"), "Local sing-box Clash API address for connections/traffic stats")
	repo := flag.String("repo", envOrDefault("MIHUB_REPO", releaseutil.RepoMiHub), "GitHub owner/repo for agent self-upgrade")
	dryRun := flag.Bool("dry-run", envOrDefault("MIHUB_WORKER_DRY_RUN", "") == "true", "Write config.json without starting xray-core")
	githubProxy := flag.String("github-proxy", envOrDefault("MIHUB_GITHUB_PROXY", ""), "Optional GitHub proxy URL prefix for Xray auto-upgrade")
	certsDir := flag.String("certs-dir", envOrDefault("MIHUB_CERTS_DIR", "./certs"), "Directory to store ACME TLS certificates")
	acmeHTTPAddr := flag.String("acme-http-addr", envOrDefault("MIHUB_ACME_HTTP_ADDR", ":80"), "Listen address for standalone ACME HTTP-01 challenges")
	intervalSec := flag.Int("interval", envDurationSecondsOrDefault("MIHUB_TELEMETRY_INTERVAL", 3), "Telemetry reporting interval in seconds over WebSocket (supports e.g. 3 or 3s)")
	statsIntervalSec := flag.Int("stats-interval", envDurationSecondsOrDefault("MIHUB_STATS_INTERVAL", 10), "Traffic & online user stats collection interval in seconds (supports e.g. 10 or 10s)")
	logLevel := flag.String("log-level", envOrDefault("MIHUB_LOG_LEVEL", "info"), "Minimum log level: debug, info, warn, error")
	logFormat := flag.String("log-format", envOrDefault("MIHUB_LOG_FORMAT", "text"), "Log format: text or json")
	logDir := flag.String("log-dir", envOrDefault("MIHUB_LOG_DIR", ""), "Optional directory for rotating worker log files")
	pprofListen := flag.String("pprof-listen", envOrDefault("MIHUB_PPROF_LISTEN", ""), "Optional pprof HTTP listen address (e.g. 127.0.0.1:6061; disabled when empty)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(workerVersion)
		return
	}

	masterFlagSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "master" {
			masterFlagSet = true
		}
	})

	mode := strings.ToLower(strings.TrimSpace(*modeFlag))
	if mode == "" {
		if strings.TrimSpace(*listenAddr) != "" && !masterFlagSet && strings.TrimSpace(os.Getenv("MIHUB_MASTER_URL")) == "" {
			mode = "listen"
		} else {
			mode = "pull"
		}
	}
	if mode != "pull" && mode != "listen" {
		log.Fatalf("[worker] invalid --mode %q (expected pull or listen)", mode)
	}
	if mode == "listen" && strings.TrimSpace(*listenAddr) == "" {
		log.Fatalf("[worker] --listen is required in listen mode")
	}

	httpMasterBase := ""
	if mode == "pull" {
		httpMasterBase = protocol.WSToHTTPBaseURL(*masterURL)
	}

	const workerRingCapacity = 500
	ringLog := sysmon.NewRingLog(workerRingCapacity)
	workerLogMgr, logErr := logging.NewManager(logging.Config{
		Level:             *logLevel,
		Format:            *logFormat,
		Dir:               strings.TrimSpace(*logDir),
		Filename:          "worker.log",
		DisableRingBuffer: true,
		DisableFile:       strings.TrimSpace(*logDir) == "",
		Output:            io.MultiWriter(os.Stderr, ringLog),
	})
	if logErr == nil {
		workerLogMgr.InstallGlobal()
		defer func() {
			_ = workerLogMgr.Close()
		}()
		ringLog.SetForwardFunc(func(line string) {
			workerLogMgr.StdLogger().Print(line)
		})
	}

	certMgr := certmgr.NewManager(*certsDir, *acmeHTTPAddr)
	supervisor := &XraySupervisor{
		xrayBin:     *xrayBin,
		configPath:  *configPath,
		xrayAPI:     *xrayAPI,
		masterBase:  httpMasterBase,
		workerToken: *token,
		dryRun:      *dryRun,
		logs:        ringLog,
	}
	sbSupervisor := &SingboxSupervisor{
		bin:         *singboxBin,
		configPath:  *singboxConfigPath,
		certsDir:    *certsDir,
		masterBase:  httpMasterBase,
		workerToken: *token,
		dryRun:      *dryRun,
		logs:        ringLog,
	}
	sampler := sysmon.NewSampler()
	deltaBuf := stats.NewDeltaBuffer()
	sbTracker := stats.NewSingboxTracker(*singboxAPI)
	onlineTracker := stats.NewOnlineTracker(60 * time.Second)
	muxMgr := snimux.NewManager(ringLog)

	sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, cancelRoot := context.WithCancel(sigCtx)
	startOptionalPprofServer(ctx, *pprofListen)

	telemetryInterval := time.Duration(*intervalSec) * time.Second
	if telemetryInterval <= 0 {
		telemetryInterval = 3 * time.Second
	}
	statsInterval := time.Duration(*statsIntervalSec) * time.Second
	if statsInterval < 3*time.Second {
		statsInterval = 10 * time.Second
	}

	rt := newWorkerRuntime(
		workerRuntimeConfig{
			MasterURL:         strings.TrimSpace(*masterURL),
			HTTPMasterBase:    httpMasterBase,
			Token:             *token,
			WorkerID:          *workerID,
			WorkerName:        *workerName,
			Region:            *region,
			PublicHost:        *publicHost,
			Repo:              *repo,
			GitHubProxy:       *githubProxy,
			ProxyURL:          strings.TrimSpace(*proxyURL),
			TLSInsecure:       *tlsInsecure,
			DryRun:            *dryRun,
			Mode:              mode,
			ListenAddr:        strings.TrimSpace(*listenAddr),
			WSPath:            strings.TrimSpace(*wsPath),
			CertsDir:          strings.TrimSpace(*certsDir),
			TLSCert:           strings.TrimSpace(*tlsCert),
			TLSKey:            strings.TrimSpace(*tlsKey),
			TLSDomain:         strings.TrimSpace(*tlsDomain),
			TLSSelfSigned:     *tlsSelfSigned,
			TelemetryInterval: telemetryInterval,
			StatsInterval:     statsInterval,
			XrayBin:           *xrayBin,
			XrayAPI:           *xrayAPI,
		},
		supervisor,
		sbSupervisor,
		certMgr,
		sampler,
		deltaBuf,
		sbTracker,
		onlineTracker,
		muxMgr,
		ringLog,
		cancelRoot,
	)

	defer func() {
		cancelRoot()
		stopSig()
		rt.waitBackground()
		muxMgr.Stop()
		netutil.CleanupPortHopping()
		supervisor.Stop()
		sbSupervisor.Stop()
	}()

	installed, _ := supervisor.Installed()
	sbInstalled, _ := sbSupervisor.Installed()
	ringLog.AppendLine(fmt.Sprintf("[worker] agent %s starting (mode=%s os=%s arch=%s xrayInstalled=%v singboxInstalled=%v dryRun=%v)",
		workerVersion, mode, runtime.GOOS, runtime.GOARCH, installed, sbInstalled, *dryRun))

	rt.startBackground(ctx)

	var runErr error
	if mode == "listen" {
		runErr = rt.runListenServer(ctx)
	} else {
		runErr = rt.runPullLoop(ctx)
	}
	if runErr != nil {
		log.Fatalf("[worker] fatal: %v", runErr)
	}
	log.Printf("[worker] shutting down...")
}
