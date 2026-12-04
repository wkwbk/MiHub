package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/netdiag"
	"github.com/wkwbk/MiHub/internal/agent/netutil"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/snimux"
	"github.com/wkwbk/MiHub/internal/agent/stats"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/logging"
)

var workerVersion = "0.0.0-dev"

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "install" || os.Args[1] == "uninstall") {
		os.Exit(runWorkerCLI(os.Args[1], os.Args[2:]))
	}

	hostname, _ := os.Hostname()
	masterURL := flag.String("master", envOrDefault("MIHUB_MASTER_URL", "http://127.0.0.1:18080"), "Master Agent base URL")
	token := flag.String("token", envOrDefault("MIHUB_WORKER_TOKEN", ""), "Worker authentication token")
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
	repo := flag.String("repo", envOrDefault("MIHUB_REPO", "wkwbk/MiHub"), "GitHub owner/repo for agent self-upgrade")
	dryRun := flag.Bool("dry-run", envOrDefault("MIHUB_WORKER_DRY_RUN", "") == "true", "Write config.json without starting xray-core")
	githubProxy := flag.String("github-proxy", envOrDefault("MIHUB_GITHUB_PROXY", ""), "Optional GitHub proxy URL prefix for Xray auto-upgrade")
	certsDir := flag.String("certs-dir", envOrDefault("MIHUB_CERTS_DIR", "./certs"), "Directory to store ACME TLS certificates")
	acmeHTTPAddr := flag.String("acme-http-addr", envOrDefault("MIHUB_ACME_HTTP_ADDR", ":80"), "Listen address for standalone ACME HTTP-01 challenges")
	intervalSec := flag.Int("interval", 5, "Heartbeat interval in seconds")
	statsIntervalSec := flag.Int("stats-interval", 10, "Traffic & online user stats collection interval in seconds")
	logLevel := flag.String("log-level", envOrDefault("MIHUB_LOG_LEVEL", "info"), "Minimum log level: debug, info, warn, error")
	logFormat := flag.String("log-format", envOrDefault("MIHUB_LOG_FORMAT", "text"), "Log format: text or json")
	logDir := flag.String("log-dir", envOrDefault("MIHUB_LOG_DIR", ""), "Optional directory for rotating worker log files")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(workerVersion)
		return
	}

	base := strings.TrimRight(strings.TrimSpace(*masterURL), "/")
	const workerRingCapacity = 500
	ringLog := sysmon.NewRingLog(workerRingCapacity)
	workerLogMgr, logErr := logging.NewManager(logging.Config{
		Level:       *logLevel,
		Format:      *logFormat,
		Dir:         strings.TrimSpace(*logDir),
		Filename:    "worker.log",
		DisableFile: strings.TrimSpace(*logDir) == "",
		Output:      io.MultiWriter(os.Stderr, ringLog),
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
		masterBase:  base,
		workerToken: *token,
		dryRun:      *dryRun,
		logs:        ringLog,
	}
	sbSupervisor := &SingboxSupervisor{
		bin:         *singboxBin,
		configPath:  *singboxConfigPath,
		certsDir:    *certsDir,
		masterBase:  base,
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
	var bgWG sync.WaitGroup
	defer func() {
		cancelRoot()
		stopSig()
		bgWG.Wait()
		muxMgr.Stop()
		netutil.CleanupPortHopping()
		supervisor.Stop()
		sbSupervisor.Stop()
	}()

	client := &http.Client{Timeout: 10 * time.Second}
	installed, xrayVer := supervisor.Installed()
	sbInstalled, sbVer := sbSupervisor.Installed()
	ringLog.AppendLine(fmt.Sprintf("[worker] agent %s starting (os=%s arch=%s xrayInstalled=%v singboxInstalled=%v dryRun=%v)", workerVersion, runtime.GOOS, runtime.GOARCH, installed, sbInstalled, *dryRun))

	register := func() error {
		return protocol.PostJSON(ctx, client, base+"/api/v1/worker/register", *token, protocol.WorkerRegisterRequest{
			ID:               *workerID,
			Name:             *workerName,
			Region:           *region,
			PublicHost:       *publicHost,
			OS:               runtime.GOOS,
			Arch:             runtime.GOARCH,
			Version:          workerVersion,
			XrayInstalled:    installed,
			XrayVersion:      xrayVer,
			SingboxInstalled: sbInstalled,
			SingboxVersion:   sbVer,
			DryRun:           *dryRun,
		}, nil)
	}

	for {
		if err := register(); err != nil {
			log.Printf("[worker] register failed (%v), retrying in 3s...", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
				continue
			}
		}
		log.Printf("[worker] registered with master %s as id=%s name=%s (xrayInstalled=%v dryRun=%v)", base, *workerID, *workerName, installed, *dryRun)
		break
	}

	var onlineIPsMu sync.Mutex
	var latestOnlineIPs map[string][]string
	var netDiagMu sync.Mutex
	var latestNetDiag *protocol.NetDiagReport

	// Background traffic & online collector: queries Xray StatsService and sing-box Clash API
	if *statsIntervalSec < 3 {
		*statsIntervalSec = 10
	}
	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		stTicker := time.NewTicker(time.Duration(*statsIntervalSec) * time.Second)
		defer stTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stTicker.C:
				now := time.Now()
				running, _ := supervisor.Status()
				if running && !*dryRun {
					rep, err := stats.QueryXrayStats(ctx, *xrayBin, *xrayAPI)
					if err != nil {
						log.Printf("[worker] statsquery warn: %v", err)
					} else if !stats.IsEmpty(rep) {
						deltaBuf.Add(rep)
						onlineTracker.RecordTrafficUsers(rep, now)
					}
				}

				sbRunning, _ := sbSupervisor.Status()
				if sbRunning && !*dryRun {
					sbRep, activeUsers, userIPs, err := sbTracker.PollWithIPs(ctx)
					if err != nil {
						log.Printf("[worker] sing-box stats warn: %v", err)
					} else {
						if !stats.IsEmpty(sbRep) {
							deltaBuf.Add(sbRep)
						}
						onlineTracker.SetLiveCounts(activeUsers, now)
						onlineIPsMu.Lock()
						latestOnlineIPs = userIPs
						onlineIPsMu.Unlock()
					}
				} else {
					onlineTracker.SetLiveCounts(nil, now)
					onlineIPsMu.Lock()
					latestOnlineIPs = nil
					onlineIPsMu.Unlock()
				}
			}
		}
	}()

	resolveProxy := func(c protocol.WorkerCommand) string {
		if c.UseMasterProxy {
			return base + "/api/v1/worker/gh-proxy/"
		}
		if p := strings.TrimSpace(c.ProxyPrefix); p != "" {
			return p
		}
		return *githubProxy
	}

	var cmdMu sync.Mutex
	var cmdResults []protocol.CommandResult
	cmdQueue := make(chan protocol.WorkerCommand, 16)
	wakeHeartbeat := make(chan struct{}, 1)

	recordResult := func(res protocol.CommandResult) {
		cmdMu.Lock()
		cmdResults = append(cmdResults, res)
		cmdMu.Unlock()
		select {
		case wakeHeartbeat <- struct{}{}:
		default:
		}
	}

	// Sequential command worker so downloads/cert issuance/restarts never overlap or block heartbeats
	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case c := <-cmdQueue:
				res := protocol.CommandResult{
					ID:         c.ID,
					Action:     c.Action,
					FinishedAt: time.Now().UTC(),
				}
				switch c.Action {
				case "restart_xray":
					if err := supervisor.Restart(); err != nil {
						res.OK = false
						res.Message = err.Error()
						ringLog.AppendLine("[worker] restart_xray failed: " + err.Error())
					} else {
						res.OK = true
						res.Message = "xray restarted"
						ringLog.AppendLine("[worker] restart_xray succeeded")
					}
				case "upgrade_xray":
					newVer, err := supervisor.UpgradeXray(ctx, resolveProxy(c))
					if err != nil {
						res.OK = false
						res.Message = err.Error()
						ringLog.AppendLine("[worker] upgrade_xray failed: " + err.Error())
					} else {
						res.OK = true
						res.Message = "upgraded to " + newVer
					}
				case "restart_singbox":
					if err := sbSupervisor.Restart(); err != nil {
						res.OK = false
						res.Message = err.Error()
						ringLog.AppendLine("[worker] restart_singbox failed: " + err.Error())
					} else {
						res.OK = true
						res.Message = "sing-box restarted"
						ringLog.AppendLine("[worker] restart_singbox succeeded")
					}
				case "upgrade_singbox":
					newVer, err := sbSupervisor.UpgradeSingbox(ctx, resolveProxy(c))
					if err != nil {
						res.OK = false
						res.Message = err.Error()
						ringLog.AppendLine("[worker] upgrade_singbox failed: " + err.Error())
					} else {
						res.OK = true
						res.Message = "upgraded sing-box to " + newVer
					}
				case "update_geodata":
					msg, err := supervisor.UpdateGeodata(ctx, resolveProxy(c))
					if err != nil {
						res.OK = false
						res.Message = err.Error()
						ringLog.AppendLine("[worker] update_geodata failed: " + err.Error())
					} else {
						res.OK = true
						res.Message = msg
					}
				case "upgrade_worker":
					newVer, upgraded, err := UpgradeWorker(ctx, *repo, resolveProxy(c), base, *token, ringLog)
					if err != nil {
						res.OK = false
						res.Message = err.Error()
						ringLog.AppendLine("[worker] upgrade_worker failed: " + err.Error())
					} else if !upgraded {
						res.OK = true
						res.Message = fmt.Sprintf("worker already at latest version %s", newVer)
					} else {
						res.OK = true
						res.Message = fmt.Sprintf("upgraded worker to %s; restarting...", newVer)
						res.FinishedAt = time.Now().UTC()
						recordResult(res)
						if !*dryRun {
							select {
							case <-time.After(1500 * time.Millisecond):
							case <-ctx.Done():
							}
							cancelRoot()
							return
						}
						continue
					}
				case "run_netdiag":
					ringLog.AppendLine("[netdiag] running 3-carrier latency & return-route diagnostics...")
					report := netdiag.RunFullDiag(ctx, nil)
					netDiagMu.Lock()
					latestNetDiag = report
					netDiagMu.Unlock()
					var parts []string
					for _, item := range report.Results {
						if item.Error != "" {
							parts = append(parts, fmt.Sprintf("%s:失败", item.Carrier))
						} else {
							parts = append(parts, fmt.Sprintf("%s:%dms(%s)", item.Carrier, item.AvgMs, item.Route))
						}
					}
					res.OK = true
					res.Message = strings.Join(parts, " | ")
					ringLog.AppendLine("[netdiag] completed: " + res.Message)
				case "issue_cert":
					info, err := certMgr.Issue(ctx, c.Domain, c.Email, ringLog.AppendLine)
					if err != nil {
						res.OK = false
						res.Message = err.Error()
						ringLog.AppendLine("[worker] issue_cert failed: " + err.Error())
					} else {
						if err := supervisor.Restart(); err != nil {
							ringLog.AppendLine("[certmgr] issued cert; xray reload skipped/deferred: " + err.Error())
						} else {
							ringLog.AppendLine("[certmgr] reloaded xray with new cert for " + info.Domain)
						}
						if err := sbSupervisor.Restart(); err != nil {
							ringLog.AppendLine("[certmgr] issued cert; sing-box reload note: " + err.Error())
						}
						res.OK = true
						res.Message = fmt.Sprintf("issued %s (%s)", info.Domain, info.CertFile)
					}
				case "sync_cert":
					info, err := certMgr.InstallCertPEM(c.Domain, []byte(c.CertPEM), []byte(c.KeyPEM))
					if err != nil {
						res.OK = false
						res.Message = err.Error()
						ringLog.AppendLine("[worker] sync_cert failed: " + err.Error())
					} else {
						if err := supervisor.Restart(); err != nil {
							ringLog.AppendLine("[certmgr] synced cert; xray reload skipped/deferred: " + err.Error())
						} else {
							ringLog.AppendLine("[certmgr] reloaded xray with synced cert for " + info.Domain)
						}
						if err := sbSupervisor.Restart(); err != nil {
							ringLog.AppendLine("[certmgr] synced cert; sing-box reload note: " + err.Error())
						}
						res.OK = true
						res.Message = fmt.Sprintf("synced %s (%s)", info.Domain, info.CertFile)
					}
				default:
					res.OK = false
					res.Message = "unknown command action: " + c.Action
				}
				res.FinishedAt = time.Now().UTC()
				recordResult(res)
			}
		}
	}()

	// Background certificate renewal check (every 12 hours, renews certs with <= 30 days left)
	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		renewTicker := time.NewTicker(12 * time.Hour)
		defer renewTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-renewTicker.C:
				renewed, errs := certMgr.RenewDueCerts(ctx, 30, ringLog.AppendLine)
				for _, e := range errs {
					ringLog.AppendLine("[certmgr] auto-renew error: " + e.Error())
				}
				if renewed > 0 {
					if err := supervisor.Restart(); err != nil {
						ringLog.AppendLine("[certmgr] renewed certs; xray reload note: " + err.Error())
					} else {
						ringLog.AppendLine(fmt.Sprintf("[certmgr] renewed %d cert(s) and reloaded xray", renewed))
					}
					_ = sbSupervisor.Restart()
				}
			}
		}
	}()

	var appliedVersion int64 = 0
	var lastFailedVersion int64 = 0
	var logPushMu sync.Mutex
	var lastLogPushAt time.Time
	var logPushInFlight bool
	ticker := time.NewTicker(time.Duration(*intervalSec) * time.Second)
	defer ticker.Stop()

	pushLogsOnDemand := func(limit int) {
		if limit <= 0 || limit > 500 {
			limit = 500
		}
		now := time.Now()
		logPushMu.Lock()
		if logPushInFlight || (!lastLogPushAt.IsZero() && now.Sub(lastLogPushAt) < 1500*time.Millisecond) {
			logPushMu.Unlock()
			return
		}
		logPushInFlight = true
		logPushMu.Unlock()

		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			defer func() {
				logPushMu.Lock()
				logPushInFlight = false
				lastLogPushAt = time.Now()
				logPushMu.Unlock()
			}()
			allLines := ringLog.Lines()
			totalBuffered := len(allLines)
			truncated := false
			if len(allLines) > limit {
				allLines = allLines[len(allLines)-limit:]
				truncated = true
			}
			pushCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if err := protocol.PostJSON(pushCtx, client, base+"/api/v1/worker/logs", *token, protocol.WorkerLogsUploadRequest{
				ID:            *workerID,
				Lines:         allLines,
				TotalBuffered: totalBuffered,
				Truncated:     truncated,
			}, nil); err != nil {
				log.Printf("[worker] push on-demand logs failed: %v", err)
			}
		}()
	}

	sendHeartbeat := func() {
		running, lastErr := supervisor.Status()
		installed, xrayVer = supervisor.Installed()
		sbRunning, sbLastErr := sbSupervisor.Status()
		sbInstalled, sbVer = sbSupervisor.Installed()
		if sbLastErr != "" {
			if lastErr == "" {
				lastErr = sbLastErr
			} else {
				lastErr = lastErr + "; " + sbLastErr
			}
		}
		metrics := sampler.Sample()
		pendingTraffic := deltaBuf.Take()
		cmdMu.Lock()
		pendingResults := cmdResults
		cmdResults = nil
		cmdMu.Unlock()
		onlineIPsMu.Lock()
		userIPsCopy := latestOnlineIPs
		onlineIPsMu.Unlock()
		netDiagMu.Lock()
		pendingDiag := latestNetDiag
		latestNetDiag = nil
		netDiagMu.Unlock()

		var resp protocol.WorkerHeartbeatResponse
		err := protocol.PostJSON(ctx, client, base+"/api/v1/worker/heartbeat", *token, protocol.WorkerHeartbeatRequest{
			ID:               *workerID,
			AppliedVersion:   appliedVersion,
			XrayInstalled:    installed,
			XrayRunning:      running,
			XrayVersion:      xrayVer,
			SingboxInstalled: sbInstalled,
			SingboxRunning:   sbRunning,
			SingboxVersion:   sbVer,
			DryRun:           *dryRun,
			LastError:        lastErr,
			Traffic:          pendingTraffic,
			OnlineUsers:      onlineTracker.Snapshot(time.Now()),
			OnlineUserIPs:    userIPsCopy,
			Metrics:          metrics,
			CommandResults:   pendingResults,
			Certs:            certMgr.ListCerts(),
			NetDiag:          pendingDiag,
		}, &resp)
		if err != nil {
			if pendingTraffic != nil {
				deltaBuf.Add(pendingTraffic)
			}
			if pendingDiag != nil {
				netDiagMu.Lock()
				if latestNetDiag == nil {
					latestNetDiag = pendingDiag
				}
				netDiagMu.Unlock()
			}
			if len(pendingResults) > 0 {
				cmdMu.Lock()
				cmdResults = append(pendingResults, cmdResults...)
				cmdMu.Unlock()
			}
			log.Printf("[worker] heartbeat error: %v", err)
			return
		}
		if resp.NeedsUpdate && resp.ConfigVersion != lastFailedVersion {
			if !*dryRun {
				muxMgr.ReleaseRemoved(resp.SniMux)
			}
			if resp.XrayConfig != "" {
				if err := supervisor.ApplyConfig(resp.XrayConfig); err != nil {
					lastFailedVersion = resp.ConfigVersion
					log.Printf("[worker] apply xray config v%d failed: %v", resp.ConfigVersion, err)
					return
				}
			}
			if err := sbSupervisor.ApplyConfig(resp.SingboxConfig); err != nil {
				lastFailedVersion = resp.ConfigVersion
				log.Printf("[worker] apply sing-box config v%d failed: %v", resp.ConfigVersion, err)
				return
			}
			if !*dryRun {
				if err := muxMgr.Apply(resp.SniMux); err != nil {
					lastFailedVersion = resp.ConfigVersion
					log.Printf("[worker] apply snimux v%d failed: %v", resp.ConfigVersion, err)
					return
				}
				netutil.SyncPortHopping(resp.PortHopping, ringLog)
			}
			lastFailedVersion = 0
			appliedVersion = resp.ConfigVersion
			log.Printf("[worker] synced config version v%d", appliedVersion)
		}
		for _, c := range resp.Commands {
			select {
			case cmdQueue <- c:
				ringLog.AppendLine(fmt.Sprintf("[worker] queued remote command: %s (%s)", c.Action, c.ID))
			default:
				ringLog.AppendLine(fmt.Sprintf("[worker] dropped command %s: queue full", c.Action))
			}
		}
		if resp.WantLogs {
			pushLogsOnDemand(resp.LogsLimit)
		}
	}

	sendHeartbeat()

	for {
		select {
		case <-ctx.Done():
			log.Printf("[worker] shutting down...")
			return
		case <-ticker.C:
			sendHeartbeat()
		case <-wakeHeartbeat:
			sendHeartbeat()
		}
	}
}
