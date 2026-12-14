package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/certmgr/acmehttp"
	certstore "github.com/wkwbk/MiHub/internal/agent/certmgr/store"
	"github.com/wkwbk/MiHub/internal/agent/netutil"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/snimux"
	"github.com/wkwbk/MiHub/internal/agent/stats"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/logging"
	"math/rand/v2"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"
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
	ListenAddr        string
	WSPath            string
	CertsDir          string
	TLSCert           string
	TLSKey            string
	TLSDomain         string
	TLSSelfSigned     bool
	TelemetryInterval time.Duration
	StatsInterval     time.Duration
	XrayAPI           string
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
		OSDistro:         sysmon.DetectOSDistro(),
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
	if w.certStore != nil {
		certs = w.certStore.ListCerts()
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

	if push.XrayConfig != "" {
		if err := w.supervisor.PreflightConfig(push.XrayConfig); err != nil {
			w.logf("[worker] preflight xray config v%d failed: %v", push.ConfigVersion, err)
			return failAck(err)
		}
	}
	if strings.TrimSpace(push.SingboxConfig) != "" {
		if err := w.sbSupervisor.PreflightConfig(push.SingboxConfig); err != nil {
			w.logf("[worker] preflight sing-box config v%d failed: %v", push.ConfigVersion, err)
			return failAck(err)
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
