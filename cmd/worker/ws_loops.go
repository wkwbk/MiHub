package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/wkwbk/MiHub/internal/agent/netdiag"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/realityscan"
	"github.com/wkwbk/MiHub/internal/agent/stats"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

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
					rep, err := stats.QueryXrayStats(ctx, w.cfg.XrayAPI)
					if err != nil {
						logging.L(ctx, "worker").WarnContext(ctx, "xray stats query failed", "op", "worker.stats_xray", "err", err.Error())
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
						logging.L(ctx, "worker").WarnContext(ctx, "sing-box stats query failed", "op", "worker.stats_singbox", "err", err.Error())
					} else {
						if !stats.IsEmpty(sbRep) {
							w.deltaBuf.Add(sbRep)
							w.onlineTracker.RecordTrafficUsers(sbRep, now)
						}
						w.onlineTracker.SetLiveCounts(activeUsers, now)
						addUserIPs(userIPs)
					}
				} else {
					if w.sbTracker != nil {
						w.sbTracker.Reset()
					}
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
					slices.Sort(list)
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

func isSlowWorkerCommand(action string) bool {
	switch action {
	case "upgrade_xray", "upgrade_singbox", "upgrade_worker", "update_geodata", "run_netdiag", "issue_cert", "reality_scan":
		return true
	default:
		return false
	}
}

func (w *workerRuntime) runCommandLoop(ctx context.Context) {
	loopCtx, cancelLoop := context.WithCancel(ctx)
	defer cancelLoop()

	slowCh := make(chan protocol.WorkerCommand, 16)
	var slowWG sync.WaitGroup
	slowWG.Add(1)
	go func() {
		defer slowWG.Done()
		for {
			select {
			case <-loopCtx.Done():
				return
			case c := <-slowCh:
				res, shouldStop := w.executeCommand(loopCtx, c)
				if shouldStop {
					cancelLoop()
					return
				}
				res.FinishedAt = time.Now().UTC()
				w.recordResult(res)
			}
		}
	}()
	defer slowWG.Wait()

	for {
		select {
		case <-loopCtx.Done():
			return
		case c := <-w.cmdQueue:
			if isSlowWorkerCommand(c.Action) {
				select {
				case slowCh <- c:
				default:
					w.recordResult(protocol.CommandResult{
						ID:         c.ID,
						Action:     c.Action,
						OK:         false,
						Message:    "slow command queue full",
						FinishedAt: time.Now().UTC(),
					})
				}
				continue
			}
			res, shouldStop := w.executeCommand(loopCtx, c)
			if shouldStop {
				return
			}
			res.FinishedAt = time.Now().UTC()
			w.recordResult(res)
		}
	}
}

func (w *workerRuntime) executeCommand(ctx context.Context, c protocol.WorkerCommand) (protocol.CommandResult, bool) {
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
				return res, true
			}
			return res, false
		}
	case "run_netdiag":
		if strings.TrimSpace(c.Payload) != "" {
			var cfg protocol.NetDiagConfig
			if err := json.Unmarshal([]byte(c.Payload), &cfg); err == nil {
				w.applyNetDiagTargets(cfg.Targets)
			}
		}
		w.logf("[netdiag] running 3-carrier latency & return-route diagnostics...")
		w.netDiagRunMu.Lock()
		targets, _ := w.getNetDiagTargets()
		report := netdiag.RunFullDiag(ctx, targets)
		w.recordNetDiagRouteRun(time.Now())
		w.netDiagRunMu.Unlock()
		w.publishNetDiag(report)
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
		if w.certIssuer == nil {
			res.OK = false
			res.Message = "certificate issuer unavailable"
			break
		}
		info, err := w.certIssuer.IssueWithKeyType(ctx, c.Domain, c.Email, c.KeyType, w.logCallback())
		if err != nil {
			res.OK = false
			res.Message = err.Error()
			logging.L(ctx, "cert").WarnContext(ctx, "worker cert issue failed", "op", "cert.issue_http", "domain", c.Domain, "err", err.Error())
		} else {
			if err := w.supervisor.Restart(); err != nil {
				logging.L(ctx, "cert").WarnContext(ctx, "xray reload after cert issue failed", "op", "cert.reload_xray", "domain", info.Domain, "err", err.Error())
			} else {
				logging.L(ctx, "cert").InfoContext(ctx, "xray reloaded with new cert", "op", "cert.reload_xray", "domain", info.Domain)
			}
			if err := w.sbSupervisor.Restart(); err != nil {
				logging.L(ctx, "cert").WarnContext(ctx, "sing-box reload after cert issue failed", "op", "cert.reload_singbox", "domain", info.Domain, "err", err.Error())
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
			if w.certStore == nil {
				err = fmt.Errorf("certificate store unavailable")
			} else {
				info, err = w.certStore.InstallMasterManagedCertPEM(c.Domain, []byte(c.CertPEM), []byte(c.KeyPEM))
			}
			if err != nil {
				res.OK = false
				res.Message = err.Error()
				w.logf("[worker] sync_cert failed: %v", err)
				return
			}
			w.verMu.Lock()
			needReapply = w.desiredPush != nil && w.appliedHash != w.desiredHash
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
			w.requestConfigRetry()
		}
	case "retry_config_sync":
		if w.requestConfigRetry() {
			res.OK = true
			res.Message = "config sync retry scheduled"
			w.logf("[worker] manual config sync retry scheduled")
		} else {
			res.OK = true
			res.Message = "config already synced"
		}
	case "reality_scan":
		var req protocol.RealityScanRequest
		if err := json.Unmarshal([]byte(c.Payload), &req); err != nil {
			res.OK = false
			res.Message = fmt.Sprintf("invalid reality_scan payload: %v", err)
			break
		}
		scanCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		outPayload, scanErr := realityscan.ExecuteScan(scanCtx, req, false)
		cancel()
		if scanErr != nil {
			res.OK = false
			res.Message = scanErr.Error()
			break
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
				if _, exists := w.latestOnlineIPs[targetEmail]; exists {
					next := maps.Clone(w.latestOnlineIPs)
					delete(next, targetEmail)
					w.latestOnlineIPs = next
				}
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
	return res, false
}

func (w *workerRuntime) runCertRenewLoop(ctx context.Context) {
	if w.certIssuer == nil {
		return
	}
	renewTicker := time.NewTicker(12 * time.Hour)
	defer renewTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-renewTicker.C:
			renewed, errs := w.certIssuer.RenewDueCerts(ctx, 30, w.logCallback())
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

func (w *workerRuntime) runPublicIPDetectLoop(ctx context.Context) {
	if w.cfg.DryRun {
		return
	}
	refresh := func() {
		qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		v4, _ := netutil.DetectPublicIPv4(qCtx)
		v6, _ := netutil.DetectPublicIPv6(qCtx)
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

func (w *workerRuntime) runNetDiagLoop(ctx context.Context) {
	if w.cfg.DryRun {
		return
	}
	// Give the initial WS register_ack up to 10s to deliver custom targets before the first probe.
	initWait := 10 * time.Second
	if w.cfg.NetDiagInterval > 0 && w.cfg.NetDiagInterval < initWait {
		initWait = w.cfg.NetDiagInterval
	}
	waitTimer := time.NewTimer(initWait)
	select {
	case <-ctx.Done():
		waitTimer.Stop()
		return
	case <-w.wakeNetDiagCfgCh:
		waitTimer.Stop()
	case <-waitTimer.C:
	}

	var lastTargetsVer uint64
	hasRunInitial := false
	runOnce := func(forceFull bool) {
		if ctx.Err() != nil {
			return
		}
		if !w.netDiagRunMu.TryLock() {
			return
		}
		defer w.netDiagRunMu.Unlock()

		targets, curVer := w.getNetDiagTargets()
		lastRouteAt := w.lastNetDiagRouteAt()
		needFull := forceFull ||
			!hasRunInitial ||
			lastRouteAt.IsZero() ||
			time.Since(lastRouteAt) >= w.cfg.NetDiagRouteInterval ||
			curVer != lastTargetsVer

		var report *protocol.NetDiagReport
		if needFull {
			probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			report = netdiag.RunFullDiag(probeCtx, targets)
			cancel()
			w.recordNetDiagRouteRun(time.Now())
		} else {
			probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			report = netdiag.RunLatencyDiag(probeCtx, targets)
			cancel()
		}
		if ctx.Err() != nil {
			return
		}
		hasRunInitial = true
		lastTargetsVer = curVer
		w.publishNetDiag(report)
	}

	runOnce(true)

	ticker := time.NewTicker(w.cfg.NetDiagInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce(false)
		case <-w.wakeNetDiagCfgCh:
			_, curVer := w.getNetDiagTargets()
			if !hasRunInitial || curVer != lastTargetsVer {
				runOnce(true)
			}
		}
	}
}
