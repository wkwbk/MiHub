package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/certmgr/acmehttp"
	"github.com/wkwbk/MiHub/internal/agent/porthop"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
	"github.com/wkwbk/MiHub/internal/agent/snimux"
	"github.com/wkwbk/MiHub/internal/agent/stats"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/certstore"
	"github.com/wkwbk/MiHub/internal/logging"
	"math/rand/v2"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

type workerRuntimeConfig struct {
	MasterURL            string
	HTTPMasterBase       string
	Token                string
	WorkerID             string
	WorkerName           string
	Region               string
	PublicHost           string
	Repo                 string
	GitHubProxy          string
	ProxyURL             string
	TLSInsecure          bool
	DryRun               bool
	ListenAddr           string
	WSPath               string
	CertsDir             string
	TLSCert              string
	TLSKey               string
	TLSDomain            string
	TLSSelfSigned        bool
	TelemetryInterval    time.Duration
	StatsInterval        time.Duration
	SyncRetryBase        time.Duration
	NetDiagInterval      time.Duration
	NetDiagRouteInterval time.Duration
	XrayAPI              string
}

type workerRuntime struct {
	cfg           workerRuntimeConfig
	supervisor    *XraySupervisor
	sbSupervisor  *SingboxSupervisor
	certStore     *certstore.Store
	certIssuer    *acmehttp.Issuer
	sampler       *sysmon.Sampler
	deltaBuf      *stats.DeltaBuffer
	sbTracker     *stats.SingboxTracker
	onlineTracker *stats.OnlineTracker
	muxMgr        *snimux.Manager
	ringLog       *sysmon.RingLog

	verMu           sync.Mutex
	appliedHash     string
	desiredPush     *protocol.WorkerConfigPush
	desiredHash     string
	syncState       protocol.ConfigSyncState
	syncTargetHash  string
	syncError       string
	syncAttempt     int
	syncNextRetryAt time.Time
	syncUpdatedAt   time.Time
	syncPermanent   bool
	applyMu         sync.Mutex

	onlineIPsMu     sync.Mutex
	latestOnlineIPs map[string][]string

	publicIPMu   sync.Mutex
	detectedIPv4 string
	detectedIPv6 string

	netDiagMu          sync.Mutex
	netDiagRunMu       sync.Mutex
	latestNetDiag      *protocol.NetDiagReport
	netDiagTargets     []protocol.NetDiagTarget
	netDiagTargetsVer  uint64
	netDiagLastRouteAt time.Time

	cmdMu      sync.Mutex
	cmdResults []protocol.CommandResult
	cmdQueue   chan protocol.WorkerCommand

	wakeResultCh     chan struct{}
	wakeNetDiagCh    chan struct{}
	wakeNetDiagCfgCh chan struct{}
	wakeRetryCfgCh   chan struct{}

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
	certStore *certstore.Store,
	certIssuer *acmehttp.Issuer,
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
	if cfg.SyncRetryBase <= 0 {
		cfg.SyncRetryBase = 5 * time.Second
	}
	if cfg.NetDiagInterval <= 0 {
		cfg.NetDiagInterval = 1 * time.Minute
	}
	if cfg.NetDiagRouteInterval <= 0 {
		cfg.NetDiagRouteInterval = 6 * time.Hour
	}
	return &workerRuntime{
		cfg:              cfg,
		supervisor:       supervisor,
		sbSupervisor:     sbSupervisor,
		certStore:        certStore,
		certIssuer:       certIssuer,
		sampler:          sampler,
		deltaBuf:         deltaBuf,
		sbTracker:        sbTracker,
		onlineTracker:    onlineTracker,
		muxMgr:           muxMgr,
		ringLog:          ringLog,
		syncState:        protocol.ConfigSyncStateSynced,
		cmdQueue:         make(chan protocol.WorkerCommand, 16),
		wakeResultCh:     make(chan struct{}, 1),
		wakeNetDiagCh:    make(chan struct{}, 1),
		wakeNetDiagCfgCh: make(chan struct{}, 1),
		wakeRetryCfgCh:   make(chan struct{}, 1),
		wakeLogsCh:       make(chan struct{}, 1),
		onUpgradeRestart: onUpgradeRestart,
	}
}

func (w *workerRuntime) startBackground(ctx context.Context) {
	w.bgWG.Add(6)
	go func() {
		defer w.bgWG.Done()
		w.runStatsLoop(ctx)
	}()
	go func() {
		defer w.bgWG.Done()
		if w.cfg.DryRun || w.sbTracker == nil {
			return
		}
		w.sbTracker.RunStream(ctx, func() bool {
			if w.sbSupervisor == nil {
				return false
			}
			running, _ := w.sbSupervisor.Status()
			return running
		})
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
	go func() {
		defer w.bgWG.Done()
		w.runNetDiagLoop(ctx)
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
	logging.Module("worker").Info(msg)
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

const maxPendingCommandResults = 64

func (w *workerRuntime) recordResult(res protocol.CommandResult) {
	w.cmdMu.Lock()
	w.cmdResults = append(w.cmdResults, res)
	if len(w.cmdResults) > maxPendingCommandResults {
		w.cmdResults = append([]protocol.CommandResult(nil), w.cmdResults[len(w.cmdResults)-maxPendingCommandResults:]...)
	}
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
	if len(w.cmdResults) > maxPendingCommandResults {
		w.cmdResults = append([]protocol.CommandResult(nil), w.cmdResults[len(w.cmdResults)-maxPendingCommandResults:]...)
	}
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

func netDiagTargetsEqual(a, b []protocol.NetDiagTarget) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (w *workerRuntime) getNetDiagTargets() ([]protocol.NetDiagTarget, uint64) {
	w.netDiagMu.Lock()
	defer w.netDiagMu.Unlock()
	if len(w.netDiagTargets) == 0 {
		return nil, w.netDiagTargetsVer
	}
	cp := append([]protocol.NetDiagTarget(nil), w.netDiagTargets...)
	return cp, w.netDiagTargetsVer
}

func (w *workerRuntime) applyNetDiagTargets(targets []protocol.NetDiagTarget) bool {
	w.netDiagMu.Lock()
	changed := !netDiagTargetsEqual(w.netDiagTargets, targets)
	if changed {
		w.netDiagTargets = append([]protocol.NetDiagTarget(nil), targets...)
		w.netDiagTargetsVer++
	}
	w.netDiagMu.Unlock()
	select {
	case w.wakeNetDiagCfgCh <- struct{}{}:
	default:
	}
	return changed
}

func (w *workerRuntime) publishNetDiag(rep *protocol.NetDiagReport) {
	if rep == nil {
		return
	}
	w.netDiagMu.Lock()
	w.latestNetDiag = rep
	w.netDiagMu.Unlock()
	select {
	case w.wakeNetDiagCh <- struct{}{}:
	default:
	}
}

func (w *workerRuntime) recordNetDiagRouteRun(at time.Time) {
	w.netDiagMu.Lock()
	w.netDiagLastRouteAt = at
	w.netDiagMu.Unlock()
}

func (w *workerRuntime) lastNetDiagRouteAt() time.Time {
	w.netDiagMu.Lock()
	defer w.netDiagMu.Unlock()
	return w.netDiagLastRouteAt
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

func (w *workerRuntime) configSyncSnapshot() *protocol.ConfigSyncStatus {
	w.verMu.Lock()
	defer w.verMu.Unlock()
	state := w.syncState
	if state == "" {
		state = protocol.ConfigSyncStateSynced
	}
	out := &protocol.ConfigSyncStatus{
		State:      state,
		TargetHash: w.syncTargetHash,
		Error:      w.syncError,
		Attempt:    w.syncAttempt,
	}
	if !w.syncNextRetryAt.IsZero() {
		t := w.syncNextRetryAt.UTC()
		out.NextRetryAt = &t
	}
	if !w.syncUpdatedAt.IsZero() {
		t := w.syncUpdatedAt.UTC()
		out.UpdatedAt = &t
	}
	return out
}

func (w *workerRuntime) computeSyncRetryDelay(attempt int) time.Duration {
	const maxSyncBackoff = 5 * time.Minute
	base := w.cfg.SyncRetryBase
	if base <= 0 {
		base = 5 * time.Second
	}
	delay := base
	for i := 1; i < attempt; i++ {
		if delay >= maxSyncBackoff/2 {
			return maxSyncBackoff
		}
		delay *= 2
	}
	if delay > maxSyncBackoff {
		return maxSyncBackoff
	}
	return delay
}

func (w *workerRuntime) requestConfigRetry() bool {
	w.verMu.Lock()
	hasPending := w.desiredPush != nil && (w.appliedHash != w.desiredHash || w.syncPermanent || w.syncState != protocol.ConfigSyncStateSynced)
	if hasPending {
		w.syncPermanent = false
		w.syncNextRetryAt = time.Time{}
		w.syncAttempt = 0
		w.syncState = protocol.ConfigSyncStateSyncing
		w.syncUpdatedAt = time.Now().UTC()
	}
	w.verMu.Unlock()
	if !hasPending {
		return false
	}
	select {
	case w.wakeRetryCfgCh <- struct{}{}:
	default:
	}
	return true
}

func (w *workerRuntime) restorePersistedState() {
	if w.cfg.DryRun || w.supervisor == nil || w.sbSupervisor == nil {
		return
	}
	st, err := loadPersistedAppliedState(appliedStatePath(w.supervisor.configPath))
	if err != nil || st == nil || st.ConfigHash == "" {
		return
	}
	if st.XrayHash == "" && st.SingboxHash == "" {
		return
	}
	shortHash := protocol.ShortConfigHash(st.ConfigHash)
	if st.XrayHash != "" {
		curHash, hErr := sha256File(w.supervisor.configPath)
		if hErr != nil || curHash != st.XrayHash {
			w.logf("[worker] persisted config state xray hash mismatch; ignoring saved %s", shortHash)
			return
		}
	}
	if st.SingboxHash != "" {
		curHash, hErr := sha256File(w.sbSupervisor.configPath)
		if hErr != nil || curHash != st.SingboxHash {
			w.logf("[worker] persisted config state sing-box hash mismatch; ignoring saved %s", shortHash)
			return
		}
	}

	if len(st.SelfSignedDomains) > 0 {
		if _, err := selfsigned.ProvisionDomains(w.cfg.CertsDir, st.SelfSignedDomains); err != nil {
			w.logf("[worker] persisted self-signed cert restore failed for %s: %v", shortHash, err)
			return
		}
	}

	if w.muxMgr != nil {
		if err := w.muxMgr.Apply(st.SniMux); err != nil {
			w.logf("[worker] persisted snimux restore failed for %s: %v", shortHash, err)
			return
		}
	}
	if st.XrayHash != "" {
		if err := w.supervisor.Restart(); err != nil {
			w.logf("[worker] persisted xray restore failed for %s: %v", shortHash, err)
			if w.muxMgr != nil {
				w.muxMgr.Stop()
			}
			return
		}
	}
	if st.SingboxHash != "" {
		if err := w.sbSupervisor.Restart(); err != nil {
			w.logf("[worker] persisted sing-box restore failed for %s: %v", shortHash, err)
			w.supervisor.Stop()
			if w.muxMgr != nil {
				w.muxMgr.Stop()
			}
			return
		}
	}
	if err := porthop.SyncPortHopping(st.PortHopping, w.ringLog); err != nil {
		logging.L(context.Background(), "worker").Warn("port hopping sync failed", "op", "worker.porthop", "err", err.Error())
	}

	w.verMu.Lock()
	w.appliedHash = st.ConfigHash
	w.syncState = protocol.ConfigSyncStateSynced
	w.syncTargetHash = st.ConfigHash
	w.syncError = ""
	w.syncAttempt = 0
	w.syncNextRetryAt = time.Time{}
	w.syncUpdatedAt = time.Now().UTC()
	w.syncPermanent = false
	w.verMu.Unlock()
	w.logf("[worker] restored persisted config %s", shortHash)
}

func (w *workerRuntime) buildRegisterPayload() protocol.WorkerRegisterRequest {
	installed, xrayVer := w.supervisor.Installed()
	sbInstalled, sbVer := w.sbSupervisor.Installed()
	w.verMu.Lock()
	appliedHash := w.appliedHash
	w.verMu.Unlock()
	return protocol.WorkerRegisterRequest{
		ID:          w.cfg.WorkerID,
		Name:        w.cfg.WorkerName,
		Region:      w.cfg.Region,
		PublicHost:  w.cfg.PublicHost,
		OS:          runtime.GOOS,
		OSDistro:    sysmon.DetectOSDistro(),
		Arch:        runtime.GOARCH,
		Version:     workerVersion,
		AppliedHash: appliedHash,
		ConfigSync:  w.configSyncSnapshot(),
		Cores: map[string]protocol.CoreRuntimeStatus{
			"xray":     {Installed: installed, Version: xrayVer},
			"sing-box": {Installed: sbInstalled, Version: sbVer},
		},
		DryRun: w.cfg.DryRun,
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
	appliedHash := w.appliedHash
	w.verMu.Unlock()

	var certs []protocol.CertInfo
	if w.certStore != nil {
		certs = w.certStore.ListCerts()
	}

	w.publicIPMu.Lock()
	pubIPv4 := w.detectedIPv4
	pubIPv6 := w.detectedIPv6
	w.publicIPMu.Unlock()

	req = protocol.WorkerHeartbeatRequest{
		ID:          w.cfg.WorkerID,
		AppliedHash: appliedHash,
		ConfigSync:  w.configSyncSnapshot(),
		Cores: map[string]protocol.CoreRuntimeStatus{
			"xray":     {Installed: installed, Running: running, Version: xrayVer},
			"sing-box": {Installed: sbInstalled, Running: sbRunning, Version: sbVer},
		},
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

func (w *workerRuntime) persistCurrentAppliedState(push protocol.WorkerConfigPush, hash string) {
	if w.cfg.DryRun || w.supervisor == nil || w.sbSupervisor == nil {
		return
	}
	var xrayHash, sbHash string
	if push.XrayConfig != "" {
		xrayHash, _ = sha256File(w.supervisor.configPath)
	}
	if strings.TrimSpace(push.SingboxConfig) != "" {
		sbHash, _ = sha256File(w.sbSupervisor.configPath)
	}
	st := persistedAppliedState{
		ConfigHash:        hash,
		XrayHash:          xrayHash,
		SingboxHash:       sbHash,
		PortHopping:       push.PortHopping,
		SniMux:            push.SniMux,
		SelfSignedDomains: push.SelfSignedDomains,
		AppliedAt:         time.Now().UTC(),
	}
	if err := savePersistedAppliedState(appliedStatePath(w.supervisor.configPath), st); err != nil {
		w.logf("[worker] warn: persist applied state %s failed: %v", protocol.ShortConfigHash(hash), err)
	}
}

func (w *workerRuntime) applyConfigPush(push protocol.WorkerConfigPush) protocol.WorkerConfigAck {
	w.applyMu.Lock()
	defer w.applyMu.Unlock()

	hash := protocol.HashConfigPush(push)
	shortHash := protocol.ShortConfigHash(hash)

	w.verMu.Lock()
	appliedHash := w.appliedHash
	desiredHash := w.desiredHash
	isPermanent := w.syncPermanent
	prevErr := w.syncError
	w.verMu.Unlock()

	if isPermanent && desiredHash == hash {
		return protocol.WorkerConfigAck{
			ID:          w.cfg.WorkerID,
			ConfigHash:  hash,
			AppliedHash: appliedHash,
			ConfigSync:  w.configSyncSnapshot(),
			OK:          false,
			Error:       prevErr,
		}
	}

	failAck := func(err error) protocol.WorkerConfigAck {
		now := time.Now().UTC()
		transient := isTransientConfigError(err)
		w.verMu.Lock()
		w.syncAttempt++
		attempt := w.syncAttempt
		w.syncTargetHash = hash
		w.syncError = err.Error()
		w.syncUpdatedAt = now
		var delay time.Duration
		if transient {
			delay = w.computeSyncRetryDelay(attempt)
			w.syncState = protocol.ConfigSyncStateRetrying
			w.syncNextRetryAt = now.Add(delay)
			w.syncPermanent = false
		} else {
			w.syncState = protocol.ConfigSyncStateFailed
			w.syncNextRetryAt = time.Time{}
			w.syncPermanent = true
		}
		cur := w.appliedHash
		w.verMu.Unlock()
		if transient {
			w.logf("[worker] config %s failed transiently (attempt %d, retry in %s): %v", shortHash, attempt, delay.Round(time.Second), err)
		}
		return protocol.WorkerConfigAck{
			ID:          w.cfg.WorkerID,
			ConfigHash:  hash,
			AppliedHash: cur,
			ConfigSync:  w.configSyncSnapshot(),
			OK:          false,
			Error:       err.Error(),
		}
	}

	if appliedHash != "" && appliedHash == hash {
		coresHealthy := w.cfg.DryRun
		if !coresHealthy {
			xrayOK := push.XrayConfig == ""
			if !xrayOK && w.supervisor != nil {
				xrayOK, _ = w.supervisor.Status()
			}
			sbOK := strings.TrimSpace(push.SingboxConfig) == ""
			if !sbOK && w.sbSupervisor != nil {
				sbOK, _ = w.sbSupervisor.Status()
			}
			coresHealthy = xrayOK && sbOK
		}
		if coresHealthy {
			w.persistCurrentAppliedState(push, hash)
			now := time.Now().UTC()
			w.verMu.Lock()
			w.appliedHash = hash
			w.syncState = protocol.ConfigSyncStateSynced
			w.syncTargetHash = hash
			w.syncError = ""
			w.syncAttempt = 0
			w.syncNextRetryAt = time.Time{}
			w.syncUpdatedAt = now
			w.syncPermanent = false
			w.verMu.Unlock()
			w.logf("[worker] synced config %s (content unchanged)", shortHash)
			return protocol.WorkerConfigAck{
				ID:          w.cfg.WorkerID,
				ConfigHash:  hash,
				AppliedHash: hash,
				ConfigSync:  w.configSyncSnapshot(),
				OK:          true,
			}
		}
	}

	w.verMu.Lock()
	if w.syncState != protocol.ConfigSyncStateSyncing || w.syncTargetHash != hash {
		w.syncState = protocol.ConfigSyncStateSyncing
		w.syncTargetHash = hash
		w.syncUpdatedAt = time.Now().UTC()
	}
	w.verMu.Unlock()

	var xrayStaged *stagedConfig
	if push.XrayConfig != "" {
		var err error
		xrayStaged, err = w.supervisor.PrepareConfigWithSelfSigned(push.XrayConfig, push.SelfSignedDomains)
		defer xrayStaged.Cleanup()
		if err != nil {
			w.logf("[worker] preflight xray config %s failed: %v", shortHash, err)
			return failAck(err)
		}
	}

	sbStaged, err := w.sbSupervisor.PrepareConfigWithSelfSigned(push.SingboxConfig, push.SelfSignedDomains)
	defer sbStaged.Cleanup()
	if err != nil {
		w.logf("[worker] preflight sing-box config %s failed: %v", shortHash, err)
		return failAck(err)
	}

	var prevXrayBytes []byte
	var prevXrayErr error
	var prevSingboxBytes []byte
	var prevSingboxErr error
	if !w.cfg.DryRun {
		if push.XrayConfig != "" && xrayStaged != nil && !xrayStaged.unchanged && w.supervisor.configPath != "" {
			prevXrayBytes, prevXrayErr = os.ReadFile(w.supervisor.configPath)
		}
		if sbStaged != nil && !sbStaged.unchanged && w.sbSupervisor.configPath != "" {
			prevSingboxBytes, prevSingboxErr = os.ReadFile(w.sbSupervisor.configPath)
		}
	}

	xrayCommitted := false
	if !w.cfg.DryRun && w.muxMgr != nil {
		w.muxMgr.ReleaseRemoved(push.SniMux)
	}
	if push.XrayConfig != "" {
		if err := w.supervisor.CommitPreparedConfig(xrayStaged); err != nil {
			w.logf("[worker] apply xray config %s failed: %v", shortHash, err)
			return failAck(err)
		}
		xrayCommitted = !w.cfg.DryRun && xrayStaged != nil && !xrayStaged.unchanged
	}
	if err := w.sbSupervisor.CommitPreparedConfig(sbStaged); err != nil {
		if xrayCommitted && prevXrayErr == nil && len(prevXrayBytes) > 0 {
			if rbErr := w.supervisor.ApplyConfig(string(prevXrayBytes)); rbErr != nil {
				w.logf("[worker] rollback xray config after sing-box failure failed: %v", rbErr)
			} else {
				w.logf("[worker] rolled back xray config after sing-box apply failure")
			}
		}
		w.logf("[worker] apply sing-box config %s failed: %v", shortHash, err)
		return failAck(err)
	}
	if !w.cfg.DryRun {
		if w.muxMgr != nil {
			if err := w.muxMgr.Apply(push.SniMux); err != nil {
				if prevSingboxErr == nil && len(prevSingboxBytes) > 0 {
					_ = w.sbSupervisor.ApplyConfig(string(prevSingboxBytes))
				}
				if xrayCommitted && prevXrayErr == nil && len(prevXrayBytes) > 0 {
					_ = w.supervisor.ApplyConfig(string(prevXrayBytes))
				}
				w.logf("[worker] apply snimux %s failed: %v", shortHash, err)
				return failAck(err)
			}
		}
		if err := porthop.SyncPortHopping(push.PortHopping, w.ringLog); err != nil {
			logging.L(context.Background(), "worker").Warn("port hopping sync failed", "op", "worker.porthop", "err", err.Error())
		}
	}

	w.persistCurrentAppliedState(push, hash)

	now := time.Now().UTC()
	w.verMu.Lock()
	w.appliedHash = hash
	w.syncState = protocol.ConfigSyncStateSynced
	w.syncTargetHash = hash
	w.syncError = ""
	w.syncAttempt = 0
	w.syncNextRetryAt = time.Time{}
	w.syncUpdatedAt = now
	w.syncPermanent = false
	w.verMu.Unlock()
	w.logf("[worker] synced config %s", shortHash)

	return protocol.WorkerConfigAck{
		ID:          w.cfg.WorkerID,
		ConfigHash:  hash,
		AppliedHash: hash,
		ConfigSync:  w.configSyncSnapshot(),
		OK:          true,
	}
}

func (w *workerRuntime) logCallback() func(string) {
	return func(line string) {
		if w != nil && w.ringLog != nil {
			w.ringLog.AppendLine(line)
		}
	}
}

func (w *workerRuntime) buildLogsUpload(limit int) protocol.WorkerLogsUploadRequest {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	if w.ringLog == nil {
		return protocol.WorkerLogsUploadRequest{ID: w.cfg.WorkerID}
	}
	allLines := w.ringLog.Lines()
	if len(allLines) > limit {
		allLines = allLines[len(allLines)-limit:]
	}
	return protocol.WorkerLogsUploadRequest{
		ID:    w.cfg.WorkerID,
		Lines: allLines,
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
	w.applyNetDiagTargets(ack.NetDiagTargets)
	if onRegistered != nil {
		onRegistered()
	}
	w.logf("[worker] WS session established with master (workerId=%s masterConfig=%s)", ack.WorkerID, protocol.ShortConfigHash(ack.ConfigHash))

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

	// Async coalesced config reconciler loop so slow core validation/restarts never stall WS Read/Pong.
	go func() {
		defer loopsWG.Done()
		var retryTimer *time.Timer
		var retryC <-chan time.Time
		stopRetryTimer := func() {
			if retryTimer != nil {
				retryTimer.Stop()
				retryTimer = nil
			}
			retryC = nil
		}
		defer stopRetryTimer()

		armRetryTimer := func() {
			stopRetryTimer()
			w.verMu.Lock()
			shouldRetry := w.desiredPush != nil && !w.syncPermanent && w.syncState == protocol.ConfigSyncStateRetrying
			nextAt := w.syncNextRetryAt
			w.verMu.Unlock()
			if !shouldRetry {
				return
			}
			delay := time.Until(nextAt)
			if delay < 0 {
				delay = 0
			}
			retryTimer = time.NewTimer(delay)
			retryC = retryTimer.C
		}

		enqueueDesired := func() {
			cfgMu.Lock()
			if pendingPush == nil {
				w.verMu.Lock()
				if w.desiredPush != nil && !w.syncPermanent && w.appliedHash != w.desiredHash {
					lp := *w.desiredPush
					pendingPush = &lp
				}
				w.verMu.Unlock()
			}
			cfgMu.Unlock()
		}

		armRetryTimer()

		for {
			select {
			case <-sessCtx.Done():
				return
			case <-cfgWake:
				stopRetryTimer()
			case <-w.wakeRetryCfgCh:
				stopRetryTimer()
				enqueueDesired()
			case <-retryC:
				retryTimer = nil
				retryC = nil
				enqueueDesired()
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
			armRetryTimer()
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
			newHash := protocol.HashConfigPush(pushCopy)
			w.verMu.Lock()
			hashChanged := w.desiredHash != newHash
			w.desiredPush = &pushCopy
			w.desiredHash = newHash
			w.syncTargetHash = newHash
			if hashChanged {
				w.syncPermanent = false
				w.syncNextRetryAt = time.Time{}
				w.syncAttempt = 0
				w.syncError = ""
				if w.appliedHash != newHash {
					w.syncState = protocol.ConfigSyncStateSyncing
					w.syncUpdatedAt = time.Now().UTC()
				}
			}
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
		case protocol.WSMsgNetDiagConfig:
			var cfg protocol.NetDiagConfig
			if err := json.Unmarshal(env.Payload, &cfg); err != nil {
				w.logf("[worker] invalid netdiag_config payload: %v", err)
				continue
			}
			if w.applyNetDiagTargets(cfg.Targets) {
				w.logf("[netdiag] updated probe targets (%d entries)", len(cfg.Targets))
			}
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
			logging.L(ctx, "worker").WarnContext(ctx, "worker ws connect failed", "op", "worker.ws_connect", "url", wsURL, "retry_in", backoff.String(), "err", dialErr.Error())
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
				logging.L(ctx, "worker").WarnContext(ctx, "worker ws session ended", "op", "worker.ws_session", "retry_in", backoff.String(), "err", sessErr.Error())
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
