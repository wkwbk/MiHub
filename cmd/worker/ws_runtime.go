package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/netdiag"
	"github.com/wkwbk/MiHub/internal/agent/netutil"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/realityscan"
	"github.com/wkwbk/MiHub/internal/agent/snimux"
	"github.com/wkwbk/MiHub/internal/agent/stats"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

type workerRuntimeConfig struct {
	MasterURL         string
	HTTPMasterBase    string
	Token             string
	WorkerID          string
	WorkerName        string
	Region            string
	PublicHost        string
	Repo              string
	GitHubProxy       string
	ProxyURL          string
	TLSInsecure       bool
	DryRun            bool
	Mode              string // pull | listen
	ListenAddr        string
	WSPath            string
	CertsDir          string
	TLSCert           string
	TLSKey            string
	TLSDomain         string
	TLSSelfSigned     bool
	TelemetryInterval time.Duration
	StatsInterval     time.Duration
	XrayBin           string
	XrayAPI           string
}

type workerRuntime struct {
	cfg           workerRuntimeConfig
	supervisor    *XraySupervisor
	sbSupervisor  *SingboxSupervisor
	certMgr       *certmgr.Manager
	sampler       *sysmon.Sampler
	deltaBuf      *stats.DeltaBuffer
	sbTracker     *stats.SingboxTracker
	onlineTracker *stats.OnlineTracker
	muxMgr        *snimux.Manager
	ringLog       *sysmon.RingLog

	verMu             sync.Mutex
	appliedVersion    int64
	lastFailedVersion int64
	latestPush        *protocol.WorkerConfigPush
	applyMu           sync.Mutex

	onlineIPsMu     sync.Mutex
	latestOnlineIPs map[string][]string

	publicIPMu   sync.Mutex
	detectedIPv4 string
	detectedIPv6 string

	netDiagMu     sync.Mutex
	latestNetDiag *protocol.NetDiagReport

	cmdMu      sync.Mutex
	cmdResults []protocol.CommandResult
	cmdQueue   chan protocol.WorkerCommand

	wakeResultCh   chan struct{}
	wakeNetDiagCh  chan struct{}
	wakeRetryCfgCh chan struct{}

	logsReqMu        sync.Mutex
	pendingLogsLimit int
	wakeLogsCh       chan struct{}

	onUpgradeRestart func()
	listenReadyCh    chan string

	bgWG sync.WaitGroup
}

func newWorkerRuntime(
	cfg workerRuntimeConfig,
	supervisor *XraySupervisor,
	sbSupervisor *SingboxSupervisor,
	certMgr *certmgr.Manager,
	sampler *sysmon.Sampler,
	deltaBuf *stats.DeltaBuffer,
	sbTracker *stats.SingboxTracker,
	onlineTracker *stats.OnlineTracker,
	muxMgr *snimux.Manager,
	ringLog *sysmon.RingLog,
	onUpgradeRestart func(),
) *workerRuntime {
	if cfg.TelemetryInterval <= 0 {
		cfg.TelemetryInterval = 3 * time.Second
	}
	if cfg.StatsInterval < 3*time.Second {
		cfg.StatsInterval = 10 * time.Second
	}
	return &workerRuntime{
		cfg:              cfg,
		supervisor:       supervisor,
		sbSupervisor:     sbSupervisor,
		certMgr:          certMgr,
		sampler:          sampler,
		deltaBuf:         deltaBuf,
		sbTracker:        sbTracker,
		onlineTracker:    onlineTracker,
		muxMgr:           muxMgr,
		ringLog:          ringLog,
		cmdQueue:         make(chan protocol.WorkerCommand, 16),
		wakeResultCh:     make(chan struct{}, 1),
		wakeNetDiagCh:    make(chan struct{}, 1),
		wakeRetryCfgCh:   make(chan struct{}, 1),
		wakeLogsCh:       make(chan struct{}, 1),
		onUpgradeRestart: onUpgradeRestart,
	}
}

func (w *workerRuntime) startBackground(ctx context.Context) {
	w.bgWG.Add(4)
	go func() {
		defer w.bgWG.Done()
		w.runStatsLoop(ctx)
	}()
	go func() {
		defer w.bgWG.Done()
		w.runCommandLoop(ctx)
	}()
	go func() {
		defer w.bgWG.Done()
		w.runCertRenewLoop(ctx)
	}()
	go func() {
		defer w.bgWG.Done()
		w.runPublicIPDetectLoop(ctx)
	}()
}

func (w *workerRuntime) waitBackground() {
	w.bgWG.Wait()
}

func (w *workerRuntime) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if w.ringLog != nil {
		w.ringLog.AppendLine(msg)
		return
	}
	log.Print(msg)
}

func (w *workerRuntime) resolveProxy(c protocol.WorkerCommand) string {
	if c.UseMasterProxy && strings.TrimSpace(w.cfg.HTTPMasterBase) != "" {
		return strings.TrimRight(w.cfg.HTTPMasterBase, "/") + "/api/v1/worker/gh-proxy/"
	}
	if p := strings.TrimSpace(c.ProxyPrefix); p != "" {
		return p
	}
	return w.cfg.GitHubProxy
}

func (w *workerRuntime) recordResult(res protocol.CommandResult) {
	w.cmdMu.Lock()
	w.cmdResults = append(w.cmdResults, res)
	w.cmdMu.Unlock()
	select {
	case w.wakeResultCh <- struct{}{}:
	default:
	}
}

func (w *workerRuntime) takeResults() []protocol.CommandResult {
	w.cmdMu.Lock()
	defer w.cmdMu.Unlock()
	if len(w.cmdResults) == 0 {
		return nil
	}
	out := w.cmdResults
	w.cmdResults = nil
	return out
}

func (w *workerRuntime) restoreResults(pending []protocol.CommandResult) {
	if len(pending) == 0 {
		return
	}
	w.cmdMu.Lock()
	w.cmdResults = append(pending, w.cmdResults...)
	w.cmdMu.Unlock()
}

func (w *workerRuntime) takeNetDiag() *protocol.NetDiagReport {
	w.netDiagMu.Lock()
	defer w.netDiagMu.Unlock()
	rep := w.latestNetDiag
	w.latestNetDiag = nil
	return rep
}

func (w *workerRuntime) restoreNetDiag(rep *protocol.NetDiagReport) {
	if rep == nil {
		return
	}
	w.netDiagMu.Lock()
	if w.latestNetDiag == nil {
		w.latestNetDiag = rep
	}
	w.netDiagMu.Unlock()
}

func (w *workerRuntime) requestLogs(limit int) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	w.logsReqMu.Lock()
	w.pendingLogsLimit = limit
	w.logsReqMu.Unlock()
	select {
	case w.wakeLogsCh <- struct{}{}:
	default:
	}
}

func (w *workerRuntime) takePendingLogsLimit() int {
	w.logsReqMu.Lock()
	defer w.logsReqMu.Unlock()
	lim := w.pendingLogsLimit
	w.pendingLogsLimit = 0
	return lim
}

func (w *workerRuntime) runStatsLoop(ctx context.Context) {
	stTicker := time.NewTicker(w.cfg.StatsInterval)
	defer stTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stTicker.C:
			now := time.Now()
			mergedIPs := make(map[string]map[string]struct{})
			addUserIPs := func(src map[string][]string) {
				for email, ips := range src {
					cleanEmail := strings.TrimSpace(email)
					if cleanEmail == "" || len(ips) == 0 {
						continue
					}
					set := mergedIPs[cleanEmail]
					if set == nil {
						set = make(map[string]struct{}, len(ips))
						mergedIPs[cleanEmail] = set
					}
					for _, ip := range ips {
						if cleanIP := strings.TrimSpace(ip); cleanIP != "" {
							set[cleanIP] = struct{}{}
						}
					}
				}
			}

			if w.supervisor != nil {
				running, _ := w.supervisor.Status()
				if running && !w.cfg.DryRun {
					rep, err := stats.QueryXrayStats(ctx, w.cfg.XrayBin, w.cfg.XrayAPI)
					if err != nil {
						log.Printf("[worker] statsquery warn: %v", err)
					} else if !stats.IsEmpty(rep) {
						w.deltaBuf.Add(rep)
						w.onlineTracker.RecordTrafficUsers(rep, now)
					}

					emailSet := make(map[string]struct{})
					if rep != nil {
						for email := range rep.Users {
							if e := strings.TrimSpace(email); e != "" {
								emailSet[e] = struct{}{}
							}
						}
					}
					for email := range w.onlineTracker.Snapshot(now) {
						if e := strings.TrimSpace(email); e != "" {
							emailSet[e] = struct{}{}
						}
					}
					if len(emailSet) > 0 {
						emails := make([]string, 0, len(emailSet))
						for e := range emailSet {
							emails = append(emails, e)
						}
						if xrayIPs, ipErr := stats.QueryXrayOnlineIPsGRPC(ctx, w.cfg.XrayAPI, emails); ipErr == nil && len(xrayIPs) > 0 {
							addUserIPs(xrayIPs)
						}
					}
				}
			}

			if w.sbSupervisor != nil {
				sbRunning, _ := w.sbSupervisor.Status()
				if sbRunning && !w.cfg.DryRun {
					sbRep, activeUsers, userIPs, err := w.sbTracker.PollWithIPs(ctx)
					if err != nil {
						log.Printf("[worker] sing-box stats warn: %v", err)
					} else {
						if !stats.IsEmpty(sbRep) {
							w.deltaBuf.Add(sbRep)
						}
						w.onlineTracker.SetLiveCounts(activeUsers, now)
						addUserIPs(userIPs)
					}
				} else {
					w.onlineTracker.SetLiveCounts(nil, now)
				}
			}

			var finalIPs map[string][]string
			if len(mergedIPs) > 0 {
				finalIPs = make(map[string][]string, len(mergedIPs))
				for email, set := range mergedIPs {
					if len(set) == 0 {
						continue
					}
					list := make([]string, 0, len(set))
					for ip := range set {
						list = append(list, ip)
					}
					sort.Strings(list)
					finalIPs[email] = list
				}
				if len(finalIPs) == 0 {
					finalIPs = nil
				}
			}
			w.onlineIPsMu.Lock()
			w.latestOnlineIPs = finalIPs
			w.onlineIPsMu.Unlock()
		}
	}
}

func (w *workerRuntime) runCommandLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case c := <-w.cmdQueue:
			res := protocol.CommandResult{
				ID:         c.ID,
				Action:     c.Action,
				FinishedAt: time.Now().UTC(),
			}
			switch c.Action {
			case "restart_xray":
				if err := w.supervisor.Restart(); err != nil {
					res.OK = false
					res.Message = err.Error()
					w.logf("[worker] restart_xray failed: %v", err)
				} else {
					res.OK = true
					res.Message = "xray restarted"
					w.logf("[worker] restart_xray succeeded")
				}
			case "upgrade_xray":
				newVer, err := w.supervisor.UpgradeXray(ctx, w.resolveProxy(c))
				if err != nil {
					res.OK = false
					res.Message = err.Error()
					w.logf("[worker] upgrade_xray failed: %v", err)
				} else {
					res.OK = true
					res.Message = "upgraded to " + newVer
				}
			case "restart_singbox":
				if err := w.sbSupervisor.Restart(); err != nil {
					res.OK = false
					res.Message = err.Error()
					w.logf("[worker] restart_singbox failed: %v", err)
				} else {
					res.OK = true
					res.Message = "sing-box restarted"
					w.logf("[worker] restart_singbox succeeded")
				}
			case "upgrade_singbox":
				newVer, err := w.sbSupervisor.UpgradeSingbox(ctx, w.resolveProxy(c))
				if err != nil {
					res.OK = false
					res.Message = err.Error()
					w.logf("[worker] upgrade_singbox failed: %v", err)
				} else {
					res.OK = true
					res.Message = "upgraded sing-box to " + newVer
				}
			case "update_geodata":
				msg, err := w.supervisor.UpdateGeodata(ctx, w.resolveProxy(c))
				if err != nil {
					res.OK = false
					res.Message = err.Error()
					w.logf("[worker] update_geodata failed: %v", err)
				} else {
					res.OK = true
					res.Message = msg
				}
			case "upgrade_worker":
				newVer, upgraded, err := UpgradeWorker(ctx, w.cfg.Repo, w.resolveProxy(c), w.cfg.HTTPMasterBase, w.cfg.Token, w.ringLog)
				if err != nil {
					res.OK = false
					res.Message = err.Error()
					w.logf("[worker] upgrade_worker failed: %v", err)
				} else if !upgraded {
					res.OK = true
					res.Message = fmt.Sprintf("worker already at latest version %s", newVer)
				} else {
					res.OK = true
					res.Message = fmt.Sprintf("upgraded worker to %s; restarting...", newVer)
					res.FinishedAt = time.Now().UTC()
					w.recordResult(res)
					if !w.cfg.DryRun {
						select {
						case <-time.After(1500 * time.Millisecond):
						case <-ctx.Done():
						}
						if w.onUpgradeRestart != nil {
							w.onUpgradeRestart()
						}
						return
					}
					continue
				}
			case "run_netdiag":
				w.logf("[netdiag] running 3-carrier latency & return-route diagnostics...")
				report := netdiag.RunFullDiag(ctx, nil)
				w.netDiagMu.Lock()
				w.latestNetDiag = report
				w.netDiagMu.Unlock()
				select {
				case w.wakeNetDiagCh <- struct{}{}:
				default:
				}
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
				w.logf("[netdiag] completed: %s", res.Message)
			case "issue_cert":
				info, err := w.certMgr.Issue(ctx, c.Domain, c.Email, w.ringLog.AppendLine)
				if err != nil {
					res.OK = false
					res.Message = err.Error()
					w.logf("[worker] issue_cert failed: %v", err)
				} else {
					if err := w.supervisor.Restart(); err != nil {
						w.logf("[certmgr] issued cert; xray reload skipped/deferred: %v", err)
					} else {
						w.logf("[certmgr] reloaded xray with new cert for %s", info.Domain)
					}
					if err := w.sbSupervisor.Restart(); err != nil {
						w.logf("[certmgr] issued cert; sing-box reload note: %v", err)
					}
					res.OK = true
					res.Message = fmt.Sprintf("issued %s (%s)", info.Domain, info.CertFile)
				}
			case "sync_cert":
				var info *protocol.CertInfo
				var err error
				var needReapply bool
				func() {
					w.applyMu.Lock()
					defer w.applyMu.Unlock()
					info, err = w.certMgr.InstallMasterManagedCertPEM(c.Domain, []byte(c.CertPEM), []byte(c.KeyPEM))
					if err != nil {
						res.OK = false
						res.Message = err.Error()
						w.logf("[worker] sync_cert failed: %v", err)
						return
					}
					w.verMu.Lock()
					w.lastFailedVersion = 0
					needReapply = w.latestPush != nil && w.appliedVersion != w.latestPush.ConfigVersion
					w.verMu.Unlock()
					if !needReapply {
						if rErr := w.supervisor.Restart(); rErr != nil {
							w.logf("[certmgr] synced cert; xray reload skipped/deferred: %v", rErr)
						} else {
							w.logf("[certmgr] reloaded xray with synced cert for %s", info.Domain)
						}
						if rErr := w.sbSupervisor.Restart(); rErr != nil {
							w.logf("[certmgr] synced cert; sing-box reload note: %v", rErr)
						}
					}
					res.OK = true
					res.Message = fmt.Sprintf("synced %s (%s)", info.Domain, info.CertFile)
				}()
				if err == nil && needReapply {
					select {
					case w.wakeRetryCfgCh <- struct{}{}:
					default:
					}
				}
			case "reality_scan":
				var req protocol.RealityScanRequest
				if err := json.Unmarshal([]byte(c.Payload), &req); err != nil {
					res.OK = false
					res.Message = fmt.Sprintf("invalid reality_scan payload: %v", err)
					break
				}
				scanCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				mode := strings.ToLower(strings.TrimSpace(req.Mode))
				if mode == "" {
					if strings.TrimSpace(req.Target) != "" && len(req.Targets) == 0 {
						mode = "single"
					} else {
						mode = "discover"
					}
				}
				var outPayload map[string]any
				if mode == "single" {
					r, err := realityscan.ScanRealityTarget(scanCtx, req.Target, req.SNI, req.Xver, req.AllowPrivate)
					cancel()
					if err != nil {
						res.OK = false
						res.Message = err.Error()
						break
					}
					outPayload = map[string]any{
						"mode":    "single",
						"result":  r,
						"results": []protocol.RealityScanResult{r},
					}
				} else {
					inputs := req.Targets
					if len(inputs) == 0 && strings.TrimSpace(req.Target) != "" {
						inputs = []string{req.Target}
					}
					results, filteredCF := realityscan.ScanRealityCandidatesWithStats(scanCtx, inputs, req.AllowPrivate)
					cancel()
					outPayload = map[string]any{
						"mode":               "discover",
						"results":            results,
						"filteredCloudflare": filteredCF,
					}
				}
				if rawData, err := json.Marshal(outPayload); err != nil {
					res.OK = false
					res.Message = err.Error()
				} else {
					res.OK = true
					res.Message = "reality_scan completed"
					res.Data = string(rawData)
				}
			case "kick_user":
				targetEmail := strings.TrimSpace(c.Payload)
				if targetEmail == "" {
					targetEmail = strings.TrimSpace(c.Email)
				}
				closedCount := 0
				var kickErr error
				if targetEmail != "" && w.sbSupervisor != nil {
					sbRunning, _ := w.sbSupervisor.Status()
					if sbRunning && !w.cfg.DryRun {
						closedCount, kickErr = w.sbTracker.KickUserConnections(ctx, targetEmail)
					}
				}
				if targetEmail != "" {
					w.onlineIPsMu.Lock()
					if w.latestOnlineIPs != nil {
						delete(w.latestOnlineIPs, targetEmail)
					}
					w.onlineIPsMu.Unlock()
				}
				if kickErr != nil {
					res.OK = false
					res.Message = kickErr.Error()
				} else {
					res.OK = true
					res.Message = fmt.Sprintf("kicked user %s (closed %d sing-box connection(s))", targetEmail, closedCount)
				}
			default:
				res.OK = false
				res.Message = "unknown command action: " + c.Action
			}
			res.FinishedAt = time.Now().UTC()
			w.recordResult(res)
		}
	}
}

func (w *workerRuntime) runCertRenewLoop(ctx context.Context) {
	if w.certMgr == nil {
		return
	}
	renewTicker := time.NewTicker(12 * time.Hour)
	defer renewTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-renewTicker.C:
			renewed, errs := w.certMgr.RenewDueCerts(ctx, 30, w.ringLog.AppendLine)
			for _, e := range errs {
				w.logf("[certmgr] auto-renew error: %v", e)
			}
			if renewed > 0 {
				if err := w.supervisor.Restart(); err != nil {
					w.logf("[certmgr] renewed certs; xray reload note: %v", err)
				} else {
					w.logf("[certmgr] renewed %d cert(s) and reloaded xray", renewed)
				}
				_ = w.sbSupervisor.Restart()
			}
		}
	}
}

func (w *workerRuntime) buildRegisterPayload() protocol.WorkerRegisterRequest {
	installed, xrayVer := w.supervisor.Installed()
	sbInstalled, sbVer := w.sbSupervisor.Installed()
	w.verMu.Lock()
	applied := w.appliedVersion
	w.verMu.Unlock()
	return protocol.WorkerRegisterRequest{
		ID:               w.cfg.WorkerID,
		Name:             w.cfg.WorkerName,
		Region:           w.cfg.Region,
		PublicHost:       w.cfg.PublicHost,
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		Version:          workerVersion,
		AppliedVersion:   applied,
		XrayInstalled:    installed,
		XrayVersion:      xrayVer,
		SingboxInstalled: sbInstalled,
		SingboxVersion:   sbVer,
		DryRun:           w.cfg.DryRun,
	}
}

func (w *workerRuntime) buildTelemetryPayload() (
	req protocol.WorkerHeartbeatRequest,
	pendingTraffic *protocol.TrafficReport,
) {
	running, lastErr := w.supervisor.Status()
	installed, xrayVer := w.supervisor.Installed()
	sbRunning, sbLastErr := w.sbSupervisor.Status()
	sbInstalled, sbVer := w.sbSupervisor.Installed()
	if sbLastErr != "" {
		if lastErr == "" {
			lastErr = sbLastErr
		} else {
			lastErr = lastErr + "; " + sbLastErr
		}
	}
	metrics := w.sampler.Sample()
	if metrics != nil {
		if w.supervisor != nil {
			metrics.XrayUptimeSec = w.supervisor.UptimeSec()
		}
		if w.sbSupervisor != nil {
			metrics.SingboxUptimeSec = w.sbSupervisor.UptimeSec()
		}
	}
	pendingTraffic = w.deltaBuf.Take()
	w.onlineIPsMu.Lock()
	userIPsCopy := w.latestOnlineIPs
	w.onlineIPsMu.Unlock()

	w.verMu.Lock()
	applied := w.appliedVersion
	w.verMu.Unlock()

	var certs []protocol.CertInfo
	if w.certMgr != nil {
		certs = w.certMgr.ListCerts()
	}

	w.publicIPMu.Lock()
	pubIPv4 := w.detectedIPv4
	pubIPv6 := w.detectedIPv6
	w.publicIPMu.Unlock()

	req = protocol.WorkerHeartbeatRequest{
		ID:                 w.cfg.WorkerID,
		AppliedVersion:     applied,
		XrayInstalled:      installed,
		XrayRunning:        running,
		XrayVersion:        xrayVer,
		SingboxInstalled:   sbInstalled,
		SingboxRunning:     sbRunning,
		SingboxVersion:     sbVer,
		DryRun:             w.cfg.DryRun,
		LastError:          lastErr,
		Traffic:            pendingTraffic,
		OnlineUsers:        w.onlineTracker.Snapshot(time.Now()),
		OnlineUserIPs:      userIPsCopy,
		Metrics:            metrics,
		Certs:              certs,
		ReportedPublicIPv4: pubIPv4,
		ReportedPublicIPv6: pubIPv6,
	}
	return req, pendingTraffic
}

func detectPublicIPFamily(ctx context.Context, network, endpoint string) string {
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	tr := &http.Transport{
		DialContext: func(dCtx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(dCtx, network, addr)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Timeout: 3 * time.Second, Transport: tr}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "MiHub-Worker-DDNS/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return ""
	}
	ipStr := strings.TrimSpace(string(raw))
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return ""
	}
	return ip.String()
}

func (w *workerRuntime) runPublicIPDetectLoop(ctx context.Context) {
	if w.cfg.DryRun {
		return
	}
	refresh := func() {
		qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		v4 := detectPublicIPFamily(qCtx, "tcp4", "https://api4.ipify.org")
		v6 := detectPublicIPFamily(qCtx, "tcp6", "https://api6.ipify.org")
		cancel()
		if v4 != "" || v6 != "" {
			w.publicIPMu.Lock()
			if v4 != "" {
				w.detectedIPv4 = v4
			}
			if v6 != "" {
				w.detectedIPv6 = v6
			}
			w.publicIPMu.Unlock()
		}
	}
	refresh()
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}

func (w *workerRuntime) applyConfigPush(push protocol.WorkerConfigPush) protocol.WorkerConfigAck {
	w.applyMu.Lock()
	defer w.applyMu.Unlock()

	w.verMu.Lock()
	curApplied := w.appliedVersion
	curFailed := w.lastFailedVersion
	w.verMu.Unlock()

	if push.ConfigVersion == curFailed && curFailed > 0 {
		return protocol.WorkerConfigAck{
			ID:             w.cfg.WorkerID,
			ConfigVersion:  push.ConfigVersion,
			AppliedVersion: curApplied,
			OK:             false,
			Error:          fmt.Sprintf("config v%d previously failed", push.ConfigVersion),
		}
	}

	failAck := func(err error) protocol.WorkerConfigAck {
		w.verMu.Lock()
		w.lastFailedVersion = push.ConfigVersion
		cur := w.appliedVersion
		w.verMu.Unlock()
		return protocol.WorkerConfigAck{
			ID:             w.cfg.WorkerID,
			ConfigVersion:  push.ConfigVersion,
			AppliedVersion: cur,
			OK:             false,
			Error:          err.Error(),
		}
	}

	if !w.cfg.DryRun && w.muxMgr != nil {
		w.muxMgr.ReleaseRemoved(push.SniMux)
	}
	if push.XrayConfig != "" {
		if err := w.supervisor.ApplyConfig(push.XrayConfig); err != nil {
			w.logf("[worker] apply xray config v%d failed: %v", push.ConfigVersion, err)
			return failAck(err)
		}
	}
	if err := w.sbSupervisor.ApplyConfig(push.SingboxConfig); err != nil {
		w.logf("[worker] apply sing-box config v%d failed: %v", push.ConfigVersion, err)
		return failAck(err)
	}
	if !w.cfg.DryRun {
		if w.muxMgr != nil {
			if err := w.muxMgr.Apply(push.SniMux); err != nil {
				w.logf("[worker] apply snimux v%d failed: %v", push.ConfigVersion, err)
				return failAck(err)
			}
		}
		netutil.SyncPortHopping(push.PortHopping, w.ringLog)
	}

	w.verMu.Lock()
	w.lastFailedVersion = 0
	w.appliedVersion = push.ConfigVersion
	w.verMu.Unlock()
	w.logf("[worker] synced config version v%d", push.ConfigVersion)

	return protocol.WorkerConfigAck{
		ID:             w.cfg.WorkerID,
		ConfigVersion:  push.ConfigVersion,
		AppliedVersion: push.ConfigVersion,
		OK:             true,
	}
}

func (w *workerRuntime) buildLogsUpload(limit int) protocol.WorkerLogsUploadRequest {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	allLines := w.ringLog.Lines()
	totalBuffered := len(allLines)
	truncated := false
	if len(allLines) > limit {
		allLines = allLines[len(allLines)-limit:]
		truncated = true
	}
	return protocol.WorkerLogsUploadRequest{
		ID:            w.cfg.WorkerID,
		Lines:         allLines,
		TotalBuffered: totalBuffered,
		Truncated:     truncated,
	}
}

func (w *workerRuntime) runSession(ctx context.Context, conn *websocket.Conn, onRegistered func()) error {
	defer func() {
		_ = conn.CloseNow()
	}()
	conn.SetReadLimit(protocol.WSReadLimit)

	// 1. Send initial register frame.
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, w.buildRegisterPayload()); err != nil {
		return fmt.Errorf("send register: %w", err)
	}

	// 2. Wait for register_ack within 15s.
	ackCtx, ackCancel := context.WithTimeout(ctx, 15*time.Second)
	ackEnv, err := protocol.ReadWSMessage(ackCtx, conn)
	ackCancel()
	if err != nil {
		return fmt.Errorf("read register_ack: %w", err)
	}
	if ackEnv.Type != protocol.WSMsgRegisterAck {
		return fmt.Errorf("expected register_ack, got %s", ackEnv.Type)
	}
	var ack protocol.WorkerRegisterAck
	if err := json.Unmarshal(ackEnv.Payload, &ack); err != nil {
		return fmt.Errorf("decode register_ack: %w", err)
	}
	if !ack.OK {
		return fmt.Errorf("master rejected registration: %s", ack.Error)
	}
	if onRegistered != nil {
		onRegistered()
	}
	w.logf("[worker] WS session established with master (workerId=%s masterConfigVer=v%d)", ack.WorkerID, ack.ConfigVersion)

	sessCtx, sessCancel := context.WithCancel(ctx)
	defer sessCancel()

	var writeMu sync.Mutex
	sendMsg := func(msgType protocol.WSMessageType, payload any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return protocol.WriteWSMessage(sessCtx, conn, msgType, payload)
	}

	sendTelemetry := func() error {
		req, pendingTraffic := w.buildTelemetryPayload()
		if err := sendMsg(protocol.WSMsgTelemetry, req); err != nil {
			if pendingTraffic != nil {
				w.deltaBuf.Add(pendingTraffic)
			}
			return err
		}
		return nil
	}

	flushResults := func() error {
		pending := w.takeResults()
		for i, r := range pending {
			if err := sendMsg(protocol.WSMsgCommandResult, r); err != nil {
				w.restoreResults(pending[i:])
				return err
			}
		}
		return nil
	}
	flushNetDiag := func() error {
		if rep := w.takeNetDiag(); rep != nil {
			if err := sendMsg(protocol.WSMsgNetDiag, rep); err != nil {
				w.restoreNetDiag(rep)
				return err
			}
		}
		return nil
	}
	flushLogs := func() error {
		if lim := w.takePendingLogsLimit(); lim > 0 {
			return sendMsg(protocol.WSMsgLogs, w.buildLogsUpload(lim))
		}
		return nil
	}

	var cfgMu sync.Mutex
	var pendingPush *protocol.WorkerConfigPush
	cfgWake := make(chan struct{}, 1)

	var loopsWG sync.WaitGroup
	loopsWG.Add(3)

	// Async coalesced config push loop so slow core validation/restarts never stall WS Read/Pong.
	go func() {
		defer loopsWG.Done()
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-cfgWake:
			case <-w.wakeRetryCfgCh:
				cfgMu.Lock()
				if pendingPush == nil {
					w.verMu.Lock()
					if w.latestPush != nil && w.appliedVersion != w.latestPush.ConfigVersion {
						lp := *w.latestPush
						pendingPush = &lp
					}
					w.verMu.Unlock()
				}
				cfgMu.Unlock()
			}
			for {
				cfgMu.Lock()
				next := pendingPush
				pendingPush = nil
				cfgMu.Unlock()
				if next == nil {
					break
				}
				cfgAck := w.applyConfigPush(*next)
				if err := sendMsg(protocol.WSMsgConfigAck, cfgAck); err != nil {
					sessCancel()
					return
				}
			}
		}
	}()

	// Keepalive Ping loop
	go func() {
		defer loopsWG.Done()
		ticker := time.NewTicker(protocol.WSPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-ticker.C:
				pCtx, pCancel := context.WithTimeout(sessCtx, protocol.WSPingTimeout)
				err := conn.Ping(pCtx)
				pCancel()
				if err != nil {
					sessCancel()
					return
				}
			}
		}
	}()

	// Telemetry + async event push loop
	go func() {
		defer loopsWG.Done()
		if err := sendTelemetry(); err != nil {
			sessCancel()
			return
		}
		if err := flushResults(); err != nil {
			sessCancel()
			return
		}
		if err := flushNetDiag(); err != nil {
			sessCancel()
			return
		}
		if err := flushLogs(); err != nil {
			sessCancel()
			return
		}

		ticker := time.NewTicker(w.cfg.TelemetryInterval)
		defer ticker.Stop()
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-ticker.C:
				if err := sendTelemetry(); err != nil {
					sessCancel()
					return
				}
			case <-w.wakeResultCh:
				if err := flushResults(); err != nil {
					sessCancel()
					return
				}
			case <-w.wakeNetDiagCh:
				if err := flushNetDiag(); err != nil {
					sessCancel()
					return
				}
			case <-w.wakeLogsCh:
				if err := flushLogs(); err != nil {
					sessCancel()
					return
				}
			}
		}
	}()

	// Read loop for Master -> Worker pushes
	var readErr error
	for {
		env, err := protocol.ReadWSMessage(sessCtx, conn)
		if err != nil {
			readErr = err
			break
		}
		switch env.Type {
		case protocol.WSMsgConfigPush:
			var push protocol.WorkerConfigPush
			if err := json.Unmarshal(env.Payload, &push); err != nil {
				w.logf("[worker] invalid config_push payload: %v", err)
				continue
			}
			pushCopy := push
			w.verMu.Lock()
			w.latestPush = &pushCopy
			w.verMu.Unlock()
			cfgMu.Lock()
			pendingPush = &pushCopy
			cfgMu.Unlock()
			select {
			case cfgWake <- struct{}{}:
			default:
			}
		case protocol.WSMsgCommand:
			var cmd protocol.WorkerCommand
			if err := json.Unmarshal(env.Payload, &cmd); err != nil {
				w.logf("[worker] invalid command payload: %v", err)
				continue
			}
			select {
			case w.cmdQueue <- cmd:
				w.logf("[worker] queued remote command: %s (%s)", cmd.Action, cmd.ID)
			default:
				w.logf("[worker] dropped command %s: queue full", cmd.Action)
				w.recordResult(protocol.CommandResult{
					ID:         cmd.ID,
					Action:     cmd.Action,
					OK:         false,
					Message:    "command queue full",
					FinishedAt: time.Now().UTC(),
				})
			}
		case protocol.WSMsgRequestLogs:
			var req protocol.WorkerLogsRequest
			_ = json.Unmarshal(env.Payload, &req)
			w.requestLogs(req.Limit)
		case protocol.WSMsgRegisterAck:
			// Ignore duplicate register_ack
		default:
			w.logf("[worker] unknown ws message type: %s", env.Type)
		}
	}

	sessCancel()
	_ = conn.CloseNow()
	loopsWG.Wait()
	return readErr
}

func (w *workerRuntime) runPullLoop(ctx context.Context) error {
	wsURL, err := protocol.HTTPToWSURL(w.cfg.MasterURL, "/api/v1/worker/ws", true)
	if err != nil {
		return fmt.Errorf("invalid master URL %q: %w", w.cfg.MasterURL, err)
	}
	if _, err := protocol.ValidateProxyURL(w.cfg.ProxyURL); err != nil {
		return fmt.Errorf("invalid proxy URL %q: %w", w.cfg.ProxyURL, err)
	}

	hc, err := protocol.BuildWSHTTPClient(w.cfg.ProxyURL, w.cfg.TLSInsecure)
	if err != nil {
		return err
	}
	if tr, ok := hc.Transport.(*http.Transport); ok {
		defer tr.CloseIdleConnections()
	}

	backoff := time.Second
	const maxBackoff = 60 * time.Second

	for {
		if ctx.Err() != nil {
			return nil
		}

		hdr := http.Header{
			"X-MiHub-Worker-ID": {w.cfg.WorkerID},
		}
		if strings.TrimSpace(w.cfg.Token) != "" {
			hdr.Set("Authorization", "Bearer "+strings.TrimSpace(w.cfg.Token))
		}

		dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		conn, _, dialErr := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
			HTTPClient: hc,
			HTTPHeader: hdr,
		})
		cancel()
		if dialErr != nil {
			if tr, ok := hc.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
			log.Printf("[worker] WS connect to %s failed (%v), retrying in %s...", wsURL, dialErr, backoff)
		} else {
			sessErr := w.runSession(ctx, conn, func() {
				backoff = time.Second
			})
			if tr, ok := hc.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
			if ctx.Err() != nil {
				return nil
			}
			if sessErr != nil && !errors.Is(sessErr, context.Canceled) {
				log.Printf("[worker] WS session ended (%v), reconnecting in %s...", sessErr, backoff)
			}
		}

		wait := backoff + time.Duration(float64(backoff)*(rand.Float64()*0.4-0.2))
		if wait < 500*time.Millisecond {
			wait = 500 * time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

func extractBearerHeader(authHeader string) string {
	parts := strings.Fields(strings.TrimSpace(authHeader))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return strings.TrimSpace(parts[1])
	}
	return ""
}

func (w *workerRuntime) buildListenHandler(rootCtx context.Context) (http.Handler, func()) {
	wsPath := strings.TrimSpace(w.cfg.WSPath)
	if wsPath == "" {
		wsPath = "/ws"
	}
	if !strings.HasPrefix(wsPath, "/") {
		wsPath = "/" + wsPath
	}
	expectedToken := strings.TrimSpace(w.cfg.Token)

	var (
		sessionMu    sync.Mutex
		activeCancel context.CancelFunc
		activeDone   chan struct{}
	)

	stopActiveSession := func() {
		sessionMu.Lock()
		prevCancel := activeCancel
		prevDone := activeDone
		sessionMu.Unlock()
		if prevCancel != nil {
			prevCancel()
		}
		if prevDone != nil {
			select {
			case <-prevDone:
			case <-time.After(3 * time.Second):
			}
		}
	}

	handler := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		// Anti-probing: return plain 404 for wrong path, non-GET, missing Upgrade, or bad token.
		if r.Method != http.MethodGet ||
			r.URL.Path != wsPath ||
			!strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
			http.NotFound(rw, r)
			return
		}
		if expectedToken != "" {
			got := extractBearerHeader(r.Header.Get("Authorization"))
			if len(got) != len(expectedToken) || subtle.ConstantTimeCompare([]byte(got), []byte(expectedToken)) != 1 {
				http.NotFound(rw, r)
				return
			}
		}

		rc := http.NewResponseController(rw)
		_ = rc.SetReadDeadline(time.Time{})
		_ = rc.SetWriteDeadline(time.Time{})

		conn, err := websocket.Accept(rw, r, &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		})
		if err != nil {
			return
		}

		sessCtx, sessCancel := context.WithCancel(rootCtx)
		done := make(chan struct{})

		sessionMu.Lock()
		prevCancel := activeCancel
		prevDone := activeDone
		activeCancel = sessCancel
		activeDone = done
		sessionMu.Unlock()

		defer func() {
			sessCancel()
			close(done)
			sessionMu.Lock()
			if activeDone == done {
				activeCancel = nil
				activeDone = nil
			}
			sessionMu.Unlock()
		}()

		if prevCancel != nil {
			prevCancel()
		}
		if prevDone != nil {
			prevWaitTimer := time.NewTimer(3 * time.Second)
			select {
			case <-prevDone:
			case <-sessCtx.Done():
				prevWaitTimer.Stop()
				_ = conn.CloseNow()
				return
			case <-prevWaitTimer.C:
			}
			prevWaitTimer.Stop()
		}
		if sessCtx.Err() != nil {
			_ = conn.CloseNow()
			return
		}

		if err := w.runSession(sessCtx, conn, nil); err != nil && !errors.Is(err, context.Canceled) && rootCtx.Err() == nil {
			log.Printf("[worker] listen WS session closed: %v", err)
		}
	})

	return handler, stopActiveSession
}

func (w *workerRuntime) runListenServer(ctx context.Context) error {
	listenAddr := strings.TrimSpace(w.cfg.ListenAddr)
	if listenAddr == "" {
		return fmt.Errorf("listen address is required in listen mode")
	}
	certFile := strings.TrimSpace(w.cfg.TLSCert)
	keyFile := strings.TrimSpace(w.cfg.TLSKey)
	if (certFile == "") != (keyFile == "") {
		return fmt.Errorf("both --tls-cert and --tls-key must be provided together")
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", listenAddr, err)
	}
	return w.runListenOnListener(ctx, ln)
}

func (w *workerRuntime) resolveListenTLS(ctx context.Context) (tlsCfg *tls.Config, tlsMode string, fingerprint string, err error) {
	certFile := strings.TrimSpace(w.cfg.TLSCert)
	keyFile := strings.TrimSpace(w.cfg.TLSKey)
	if (certFile == "") != (keyFile == "") {
		return nil, "", "", fmt.Errorf("both --tls-cert and --tls-key must be provided together")
	}
	if certFile != "" {
		cfg, fp, loadErr := newReloadingTLSConfig(certFile, keyFile)
		if loadErr != nil {
			return nil, "", "", loadErr
		}
		return cfg, "file", fp, nil
	}

	if domain := strings.TrimSpace(w.cfg.TLSDomain); domain != "" {
		if w.certMgr == nil {
			return nil, "", "", fmt.Errorf("--tls-domain requires certificate manager")
		}
		info, readErr := w.certMgr.ReadCertInfo(domain)
		if readErr != nil || info == nil || info.DaysLeft <= 30 {
			w.logf("[worker] issuing/renewing ACME TLS certificate for %s...", domain)
			issueCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			_, issueErr := w.certMgr.Issue(issueCtx, domain, "", w.ringLog.AppendLine)
			cancel()
			if issueErr != nil {
				return nil, "", "", fmt.Errorf("auto-issue TLS cert for %s: %w", domain, issueErr)
			}
		}
		cPath, kPath := w.certMgr.CertPaths(domain)
		cfg, fp, loadErr := newReloadingTLSConfig(cPath, kPath)
		if loadErr != nil {
			return nil, "", "", fmt.Errorf("load ACME cert for %s: %w", domain, loadErr)
		}
		return cfg, "acme(" + domain + ")", fp, nil
	}

	if w.cfg.TLSSelfSigned {
		cPath, kPath, _, genErr := ensureSelfSignedWSCert(w.cfg.CertsDir, w.cfg.PublicHost)
		if genErr != nil {
			return nil, "", "", genErr
		}
		cfg, fp, loadErr := newReloadingTLSConfig(cPath, kPath)
		if loadErr != nil {
			return nil, "", "", loadErr
		}
		return cfg, "self-signed", fp, nil
	}

	return nil, "none", "", nil
}

func (w *workerRuntime) runListenOnListener(ctx context.Context, ln net.Listener) error {
	tlsCfg, tlsMode, fp, err := w.resolveListenTLS(ctx)
	if err != nil {
		_ = ln.Close()
		return err
	}

	handler, stopActiveSession := w.buildListenHandler(ctx)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       0,
		WriteTimeout:      0,
		TLSConfig:         tlsCfg,
	}

	if w.listenReadyCh != nil {
		select {
		case w.listenReadyCh <- ln.Addr().String():
		default:
		}
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if tlsCfg != nil {
			serveErrCh <- srv.Serve(tls.NewListener(ln, tlsCfg))
		} else {
			serveErrCh <- srv.Serve(ln)
		}
	}()

	wsPath := strings.TrimSpace(w.cfg.WSPath)
	if wsPath == "" {
		wsPath = "/ws"
	}
	if !strings.HasPrefix(wsPath, "/") {
		wsPath = "/" + wsPath
	}
	if fp != "" {
		log.Printf("[worker] listen mode serving WS on %s path=%s tls=%s sha256=%s", ln.Addr().String(), wsPath, tlsMode, fp)
	} else {
		log.Printf("[worker] listen mode serving WS on %s path=%s tls=%s", ln.Addr().String(), wsPath, tlsMode)
	}

	select {
	case <-ctx.Done():
		stopActiveSession()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(shutCtx)
		cancel()
		_ = srv.Close()
		<-serveErrCh
		return nil
	case err := <-serveErrCh:
		stopActiveSession()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
