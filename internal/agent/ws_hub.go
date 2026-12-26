package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/logging"
)

type workerSession struct {
	workerID            string
	conn                *websocket.Conn
	isDial              bool
	ctx                 context.Context
	cancel              context.CancelFunc
	writeMu             sync.Mutex
	pushCh              chan struct{}
	syncMu              sync.Mutex
	lastSentHash        string
	lastRenderFailedGen uint64
	wantLogsLimit       atomic.Int64
	wantNetDiagConfig   atomic.Bool
	closeOnce           sync.Once
}

func newWorkerSession(parentCtx context.Context, workerID string, conn *websocket.Conn, isDial bool) *workerSession {
	ctx, cancel := context.WithCancel(parentCtx)
	return &workerSession{
		workerID: workerID,
		conn:     conn,
		isDial:   isDial,
		ctx:      ctx,
		cancel:   cancel,
		pushCh:   make(chan struct{}, 1),
	}
}

func (sess *workerSession) getLastSentHash() string {
	sess.syncMu.Lock()
	defer sess.syncMu.Unlock()
	return sess.lastSentHash
}

func (sess *workerSession) setLastSentHash(hash string) {
	sess.syncMu.Lock()
	sess.lastSentHash = hash
	sess.syncMu.Unlock()
}

func (sess *workerSession) getLastRenderFailedGen() uint64 {
	sess.syncMu.Lock()
	defer sess.syncMu.Unlock()
	return sess.lastRenderFailedGen
}

func (sess *workerSession) setLastRenderFailedGen(gen uint64) {
	sess.syncMu.Lock()
	sess.lastRenderFailedGen = gen
	sess.syncMu.Unlock()
}

func (sess *workerSession) send(msgType protocol.WSMessageType, payload any) error {
	sess.writeMu.Lock()
	defer sess.writeMu.Unlock()
	return protocol.WriteWSMessage(sess.ctx, sess.conn, msgType, payload)
}

func (sess *workerSession) signalPush() {
	select {
	case sess.pushCh <- struct{}{}:
	default:
	}
}

func (sess *workerSession) requestLogs(limit int) {
	if limit <= 0 || limit > maxWorkerLogLines {
		limit = maxWorkerLogLines
	}
	sess.wantLogsLimit.Store(int64(limit))
	sess.signalPush()
}

func (sess *workerSession) closeNow() {
	sess.closeOnce.Do(func() {
		sess.cancel()
		if sess.conn != nil {
			_ = sess.conn.CloseNow()
		}
	})
}

type wsHub struct {
	mu          sync.RWMutex
	closed      bool
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	sessions    map[string]*workerSession
	dialCancels map[string]context.CancelFunc
	dialWake    map[string]chan struct{}
}

func newWSHub(parent context.Context) *wsHub {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &wsHub{
		ctx:         ctx,
		cancel:      cancel,
		sessions:    make(map[string]*workerSession),
		dialCancels: make(map[string]context.CancelFunc),
		dialWake:    make(map[string]chan struct{}),
	}
}

func (h *wsHub) context() context.Context {
	if h == nil || h.ctx == nil {
		return context.Background()
	}
	return h.ctx
}

func (h *wsHub) done() <-chan struct{} {
	if h == nil || h.ctx == nil {
		return nil
	}
	return h.ctx.Done()
}

func (h *wsHub) beginConn() (context.Context, bool) {
	if h == nil {
		return nil, false
	}
	h.mu.RLock()
	if h.closed || h.ctx == nil {
		h.mu.RUnlock()
		return nil, false
	}
	h.wg.Add(1)
	ctx := h.ctx
	h.mu.RUnlock()
	return ctx, true
}

func (h *wsHub) endConn() {
	if h != nil {
		h.wg.Done()
	}
}

func (h *wsHub) hasSession(workerID string) bool {
	if h == nil {
		return false
	}
	h.mu.RLock()
	ok := h.sessions[workerID] != nil
	h.mu.RUnlock()
	return ok
}

func (h *wsHub) getSession(workerID string) *workerSession {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	sess := h.sessions[workerID]
	h.mu.RUnlock()
	return sess
}

func (h *wsHub) snapshotSessions() map[string]*workerSession {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	out := make(map[string]*workerSession, len(h.sessions))
	for wid, sess := range h.sessions {
		if sess != nil {
			out[wid] = sess
		}
	}
	h.mu.RUnlock()
	return out
}

func (h *wsHub) registerSession(workerID string, sess *workerSession) (oldSess *workerSession, ok bool) {
	if h == nil {
		return nil, false
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil, false
	}
	oldSess = h.sessions[workerID]
	h.sessions[workerID] = sess
	h.mu.Unlock()
	return oldSess, true
}

func (h *wsHub) unregisterSessionIfMatch(workerID string, sess *workerSession) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	matched := h.sessions[workerID] == sess
	if matched {
		delete(h.sessions, workerID)
	}
	h.mu.Unlock()
	return matched
}

func (h *wsHub) takeSession(workerID string) *workerSession {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	sess := h.sessions[workerID]
	if sess != nil {
		delete(h.sessions, workerID)
	}
	h.mu.Unlock()
	return sess
}

func (h *wsHub) resetDial(workerID string, shouldDial bool) (dialCtx context.Context, wakeCh chan struct{}, prevCancel context.CancelFunc, oldSess *workerSession) {
	if h == nil {
		return nil, nil, nil, nil
	}
	h.mu.Lock()
	prevCancel = h.dialCancels[workerID]
	delete(h.dialCancels, workerID)
	delete(h.dialWake, workerID)
	oldSess = h.sessions[workerID]
	if oldSess != nil {
		delete(h.sessions, workerID)
	}
	if shouldDial && !h.closed && h.ctx != nil {
		var cancel context.CancelFunc
		dialCtx, cancel = context.WithCancel(h.ctx)
		wakeCh = make(chan struct{}, 1)
		h.dialCancels[workerID] = cancel
		h.dialWake[workerID] = wakeCh
		h.wg.Add(1)
	}
	h.mu.Unlock()
	return dialCtx, wakeCh, prevCancel, oldSess
}

func (h *wsHub) stopDial(workerID string) (prevCancel context.CancelFunc, oldSess *workerSession) {
	return func() (context.CancelFunc, *workerSession) {
		_, _, c, s := h.resetDial(workerID, false)
		return c, s
	}()
}

func (h *wsHub) wakeDial(workerID string) (running bool, wakeCh chan struct{}, oldSess *workerSession) {
	if h == nil {
		return false, nil, nil
	}
	h.mu.Lock()
	_, running = h.dialCancels[workerID]
	wakeCh = h.dialWake[workerID]
	oldSess = h.sessions[workerID]
	if oldSess != nil {
		delete(h.sessions, workerID)
	}
	h.mu.Unlock()
	return running, wakeCh, oldSess
}

func (h *wsHub) dialRunningSnapshot() (runningIDs []string, orphanSessIDs []string) {
	if h == nil {
		return nil, nil
	}
	h.mu.RLock()
	for id := range h.dialCancels {
		runningIDs = append(runningIDs, id)
	}
	for id := range h.sessions {
		orphanSessIDs = append(orphanSessIDs, id)
	}
	h.mu.RUnlock()
	return runningIDs, orphanSessIDs
}

func (h *wsHub) pruneMissing(exists func(id string) bool) (staleCancels []context.CancelFunc, staleSessions []*workerSession) {
	if h == nil {
		return nil, nil
	}
	h.mu.Lock()
	for wid, cancel := range h.dialCancels {
		if !exists(wid) {
			if cancel != nil {
				staleCancels = append(staleCancels, cancel)
			}
			delete(h.dialCancels, wid)
			delete(h.dialWake, wid)
		}
	}
	for wid, sess := range h.sessions {
		if !exists(wid) {
			if sess != nil {
				staleSessions = append(staleSessions, sess)
			}
			delete(h.sessions, wid)
		}
	}
	h.mu.Unlock()
	return staleCancels, staleSessions
}

func (h *wsHub) closeAll() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.closed = true
	cancel := h.cancel
	h.cancel = nil
	activeSessions := make([]*workerSession, 0, len(h.sessions))
	for id, sess := range h.sessions {
		if sess != nil {
			activeSessions = append(activeSessions, sess)
		}
		delete(h.sessions, id)
	}
	cancels := make([]context.CancelFunc, 0, len(h.dialCancels))
	for id, dc := range h.dialCancels {
		if dc != nil {
			cancels = append(cancels, dc)
		}
		delete(h.dialCancels, id)
	}
	clear(h.dialWake)
	h.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, dc := range cancels {
		dc()
	}
	for _, sess := range activeSessions {
		sess.closeNow()
	}
	h.wg.Wait()
}

func (s *MasterServer) notifyAllPendingConfigPushesLocked() {
	for wid, sess := range s.hub.snapshotSessions() {
		cached, ok := s.getCachedDesiredConfigLocked(wid)
		wk := s.state.Workers[wid]
		needsPush := !ok || (cached.renderErr == "" && (sess.getLastSentHash() != cached.hash || (wk != nil && wk.AppliedHash != cached.hash)))
		if needsPush || len(s.pendingCommands[wid]) > 0 || len(s.pendingCertSyncDomains[wid]) > 0 {
			sess.signalPush()
		}
	}
}

func (s *MasterServer) signalWorkerSessionLocked(workerID string) {
	if sess := s.hub.getSession(workerID); sess != nil {
		sess.signalPush()
	}
}

func (s *MasterServer) closeWorkerSessionLocked(workerID string) *workerSession {
	return s.hub.takeSession(workerID)
}

func (s *MasterServer) isWorkerRevoked(workerID string) bool {
	cleanID := strings.TrimSpace(workerID)
	if cleanID == "" {
		return false
	}
	s.mu.RLock()
	_, revoked := s.state.RevokedWorkers[cleanID]
	s.mu.RUnlock()
	return revoked
}

func (s *MasterServer) handleWorkerWS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	token := auth.ExtractBearer(r)
	headerWorkerID := strings.TrimSpace(r.Header.Get("X-MiHub-Worker-ID"))
	var authed bool
	if headerWorkerID != "" {
		authed = s.verifyWorkerToken(headerWorkerID, token)
	} else {
		authed = s.verifyAnyWorkerToken(r)
	}
	if !authed {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if headerWorkerID != "" && s.isWorkerRevoked(headerWorkerID) {
		writeError(w, http.StatusForbidden, "worker id has been revoked")
		return
	}

	// Clear http.Server ReadTimeout/WriteTimeout before hijacking so idle long-lived WS frames never time out.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(protocol.WSReadLimit)

	baseCtx, ok := s.hub.beginConn()
	if !ok {
		_ = conn.CloseNow()
		return
	}
	defer s.hub.endConn()
	s.serveWorkerWSConn(baseCtx, conn, headerWorkerID, token, false)
}

func (s *MasterServer) serveWorkerWSConn(
	parentCtx context.Context,
	conn *websocket.Conn,
	expectedWorkerID, authToken string,
	isDial bool,
) {
	defer func() {
		_ = conn.CloseNow()
	}()

	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return
	}

	// 1. Expect initial "register" frame within 15s.
	regCtx, regCancel := context.WithTimeout(parentCtx, 15*time.Second)
	firstEnv, err := protocol.ReadWSMessage(regCtx, conn)
	regCancel()
	if err != nil || firstEnv.Type != protocol.WSMsgRegister {
		_ = conn.CloseNow()
		return
	}
	var reg protocol.WorkerRegisterRequest
	if err := json.Unmarshal(firstEnv.Payload, &reg); err != nil {
		_ = conn.CloseNow()
		return
	}
	reg.ID = strings.TrimSpace(reg.ID)
	if isDial {
		// Dial connections pin directly to Master's configured worker record.
		reg.ID = strings.TrimSpace(expectedWorkerID)
	} else {
		if reg.ID == "" {
			_ = protocol.WriteWSMessage(parentCtx, conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
				OK:    false,
				Error: "worker id is required",
			})
			_ = conn.Close(websocket.StatusPolicyViolation, "worker id is required")
			return
		}
		if expectedWorkerID != "" && reg.ID != expectedWorkerID {
			_ = protocol.WriteWSMessage(parentCtx, conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
				OK:    false,
				Error: "worker id mismatch",
			})
			_ = conn.Close(websocket.StatusPolicyViolation, "worker id mismatch")
			return
		}
		if !s.verifyWorkerToken(reg.ID, authToken) {
			_ = protocol.WriteWSMessage(parentCtx, conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
				OK:    false,
				Error: "unauthorized",
			})
			_ = conn.Close(websocket.StatusPolicyViolation, "unauthorized")
			return
		}
		if s.isWorkerRevoked(reg.ID) {
			_ = protocol.WriteWSMessage(parentCtx, conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
				OK:    false,
				Error: "worker id has been revoked",
			})
			_ = conn.Close(websocket.StatusPolicyViolation, "worker id has been revoked")
			return
		}
	}

	desiredHash, err := s.processWorkerRegister(&reg, isDial)
	if err != nil {
		_ = protocol.WriteWSMessage(parentCtx, conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
			OK:    false,
			Error: err.Error(),
		})
		_ = conn.Close(websocket.StatusPolicyViolation, err.Error())
		return
	}

	workerID := reg.ID
	sess := newWorkerSession(parentCtx, workerID, conn, isDial)
	sess.setLastSentHash(strings.TrimSpace(reg.AppliedHash))

	var oldSess *workerSession
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		sess.closeNow()
		return
	}
	var regOK bool
	oldSess, regOK = s.hub.registerSession(workerID, sess)
	if !regOK {
		s.mu.Unlock()
		sess.closeNow()
		return
	}
	if wk := s.state.Workers[workerID]; wk != nil {
		wk.WSConnected = true
		wk.Online = true
		wk.DialLastError = ""
		wk.LastSeen = time.Now()
	}
	s.mu.Unlock()
	s.publishPanelEvent(panelTopicWorkers)

	if oldSess != nil && oldSess != sess {
		oldSess.closeNow()
	}

	defer func() {
		sess.closeNow()
		s.mu.Lock()
		if s.hub.unregisterSessionIfMatch(workerID, sess) {
			delete(s.workerOnlineUsers, workerID)
			delete(s.workerOnlineUserIPs, workerID)
			if wk := s.state.Workers[workerID]; wk != nil {
				wk.Online = false
				wk.WSConnected = false
				s.dirtyWorkers[workerID] = true
			}
		}
		s.mu.Unlock()
		s.publishPanelEvent(panelTopicWorkers)
		logging.Module("worker").Info("worker ws disconnected", "op", "worker.ws_disconnect", "worker_id", workerID, "dial", isDial)
	}()

	s.mu.RLock()
	ackTargets, _ := s.effectiveNetDiagTargetsLocked()
	s.mu.RUnlock()

	if err := sess.send(protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
		OK:             true,
		WorkerID:       workerID,
		ConfigHash:     desiredHash,
		NetDiagTargets: ackTargets,
	}); err != nil {
		return
	}

	var loopsWG sync.WaitGroup
	loopsWG.Add(2)

	// Keepalive ping loop
	go func() {
		defer loopsWG.Done()
		ticker := time.NewTicker(protocol.WSPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-sess.ctx.Done():
				return
			case <-ticker.C:
				pCtx, pCancel := context.WithTimeout(sess.ctx, protocol.WSPingTimeout)
				err := conn.Ping(pCtx)
				pCancel()
				if err != nil {
					sess.cancel()
					return
				}
				s.mu.Lock()
				if wk := s.state.Workers[workerID]; wk != nil {
					wk.LastSeen = time.Now()
					wk.WSConnected = true
					s.dirtyWorkers[workerID] = true
				}
				s.mu.Unlock()
			}
		}
	}()

	// Real-time push loop (runs initial sync immediately upon entry, then on pushCh wakeups)
	go func() {
		defer loopsWG.Done()
		if err := s.pushPendingConfigAndCommands(sess, workerID); err != nil {
			sess.cancel()
			return
		}
		for {
			select {
			case <-sess.ctx.Done():
				return
			case <-sess.pushCh:
				if err := s.pushPendingConfigAndCommands(sess, workerID); err != nil {
					sess.cancel()
					return
				}
			}
		}
	}()

	for {
		env, err := protocol.ReadWSMessage(sess.ctx, conn)
		if err != nil {
			break
		}
		if err := s.handleWorkerWSEnvelope(workerID, sess, env); err != nil {
			logging.Module("worker").Warn("worker ws message error", "op", "worker.ws_message", "worker_id", workerID, "msg_type", env.Type, "err", err.Error())
		}
	}

	sess.cancel()
	loopsWG.Wait()
}

func (s *MasterServer) pushPendingConfigAndCommands(sess *workerSession, workerID string) error {
	now := time.Now()

	s.mu.Lock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.Unlock()
		return fmt.Errorf("worker deleted")
	}
	appliedHash := strings.TrimSpace(wk.AppliedHash)
	cmds, pendingCertDomains, certMgr, hadSyncCert := s.takeWorkerCommandsAndPendingCertsLocked(workerID)
	sendNetDiagCfg := sess.wantNetDiagConfig.Swap(false)
	var netDiagTargetsPush []protocol.NetDiagTarget
	if sendNetDiagCfg {
		netDiagTargetsPush, _ = s.effectiveNetDiagTargetsLocked()
	}
	s.mu.Unlock()

	if sess.wantLogsLimit.Load() == 0 && s.workerLogBuf.ShouldRequestOnHeartbeat(workerID, now) {
		sess.wantLogsLimit.CompareAndSwap(0, maxWorkerLogLines)
	}

	cmds = hydratePendingCertCommands(workerID, certMgr, cmds, pendingCertDomains)

	syncCertCmds := make([]protocol.WorkerCommand, 0, len(cmds))
	otherCmds := make([]protocol.WorkerCommand, 0, len(cmds))
	for _, cmd := range cmds {
		if cmd.Action == "sync_cert" {
			syncCertCmds = append(syncCertCmds, cmd)
		} else {
			otherCmds = append(otherCmds, cmd)
		}
	}

	for i, cmd := range syncCertCmds {
		if err := sess.send(protocol.WSMsgCommand, cmd); err != nil {
			unsent := make([]protocol.WorkerCommand, 0, len(syncCertCmds)-i+len(otherCmds))
			unsent = append(unsent, syncCertCmds[i:]...)
			unsent = append(unsent, otherCmds...)
			s.requeueWorkerCommands(workerID, unsent)
			return err
		}
	}

	push, desiredHash, gen, renderErr := s.resolveWorkerDesiredConfig(workerID, now)
	if renderErr != nil {
		if sess.getLastRenderFailedGen() != gen {
			sess.setLastRenderFailedGen(gen)
			errMsg := renderErr.Error()
			tNow := now.UTC()
			s.mu.Lock()
			if wk := s.state.Workers[workerID]; wk != nil {
				wk.ConfigSync = &protocol.ConfigSyncStatus{
					State:      protocol.ConfigSyncStateFailed,
					TargetHash: desiredHash,
					Error:      errMsg,
					UpdatedAt:  &tNow,
				}
				s.dirtyWorkers[workerID] = true
			}
			s.mu.Unlock()
			s.publishPanelEvent(panelTopicWorkers)
			logging.Module("worker").Error("worker ws config render failed", "op", "worker.ws_render_config", "worker_id", workerID, "err", errMsg)
		}
	} else if desiredHash != "" && (appliedHash != desiredHash || sess.getLastSentHash() != desiredHash) {
		if appliedHash != desiredHash && sess.getLastSentHash() != desiredHash {
			if err := sess.send(protocol.WSMsgConfigPush, push); err != nil {
				s.requeueWorkerCommands(workerID, otherCmds)
				return err
			}
			sess.setLastRenderFailedGen(0)
			sess.setLastSentHash(desiredHash)
		} else if appliedHash == desiredHash && sess.getLastSentHash() != desiredHash {
			sess.setLastSentHash(desiredHash)
		}
	}

	for i, cmd := range otherCmds {
		if err := sess.send(protocol.WSMsgCommand, cmd); err != nil {
			s.requeueWorkerCommands(workerID, otherCmds[i:])
			return err
		}
	}
	if hadSyncCert {
		s.mu.Lock()
		s.markDirtyTablesLocked(tableKVConfig)
		if err := s.saveStateLocked(); err != nil {
			logging.Module("cert").Warn("pending cert sync persist failed", "op", "cert.clear_pending_sync", "worker_id", workerID, "err", err.Error())
		}
		s.mu.Unlock()
	}

	if logsLim := int(sess.wantLogsLimit.Swap(0)); logsLim > 0 {
		if err := sess.send(protocol.WSMsgRequestLogs, protocol.WorkerLogsRequest{Limit: logsLim}); err != nil {
			return err
		}
	}

	if sendNetDiagCfg {
		if err := sess.send(protocol.WSMsgNetDiagConfig, protocol.NetDiagConfig{Targets: netDiagTargetsPush}); err != nil {
			return err
		}
	}

	return nil
}

func (s *MasterServer) broadcastNetDiagConfig() {
	if s == nil || s.hub == nil {
		return
	}
	for _, sess := range s.hub.snapshotSessions() {
		if sess != nil {
			sess.wantNetDiagConfig.Store(true)
			sess.signalPush()
		}
	}
}

func (s *MasterServer) requeueWorkerCommands(workerID string, cmds []protocol.WorkerCommand) {
	if len(cmds) == 0 {
		return
	}
	s.mu.Lock()
	if _, exists := s.state.Workers[workerID]; exists {
		existing := s.pendingCommands[workerID]
		newerSync := make(map[string]struct{})
		for _, c := range existing {
			if c.Action == "sync_cert" {
				if d := strings.ToLower(strings.TrimSpace(c.Domain)); d != "" {
					newerSync[d] = struct{}{}
				}
			}
		}
		merged := make([]protocol.WorkerCommand, 0, len(cmds)+len(existing))
		for _, c := range cmds {
			if c.Action == "sync_cert" {
				if d := strings.ToLower(strings.TrimSpace(c.Domain)); d != "" {
					if _, overridden := newerSync[d]; overridden {
						continue
					}
					s.addPendingCertSyncDomainLocked(workerID, d)
				}
			}
			merged = append(merged, c)
		}
		merged = append(merged, existing...)
		s.pendingCommands[workerID] = merged
	}
	s.mu.Unlock()
}

func (s *MasterServer) handleWorkerWSEnvelope(workerID string, sess *workerSession, env protocol.WSEnvelope) error {
	switch env.Type {
	case protocol.WSMsgTelemetry:
		var req protocol.WorkerHeartbeatRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return err
		}
		req.ID = workerID
		if err := s.processWorkerTelemetry(&req); err != nil {
			return err
		}
		_, desiredHash, gen, renderErr := s.resolveWorkerDesiredConfig(workerID, time.Now())
		if renderErr == nil && desiredHash != "" && strings.TrimSpace(req.AppliedHash) != desiredHash && sess.getLastSentHash() != desiredHash && sess.getLastRenderFailedGen() != gen {
			sess.signalPush()
		}
		return nil

	case protocol.WSMsgConfigAck:
		var ack protocol.WorkerConfigAck
		if err := json.Unmarshal(env.Payload, &ack); err != nil {
			return err
		}
		now := time.Now().UTC()
		s.mu.Lock()
		if wk := s.state.Workers[workerID]; wk != nil {
			wk.LastSeen = time.Now()
			wk.AppliedHash = strings.TrimSpace(ack.AppliedHash)
			if ack.ConfigSync != nil {
				wk.ConfigSync = protocol.CloneConfigSyncStatus(ack.ConfigSync)
			} else if ack.OK {
				wk.ConfigSync = &protocol.ConfigSyncStatus{
					State:      protocol.ConfigSyncStateSynced,
					TargetHash: strings.TrimSpace(ack.ConfigHash),
					UpdatedAt:  &now,
				}
			} else {
				wk.ConfigSync = &protocol.ConfigSyncStatus{
					State:      protocol.ConfigSyncStateFailed,
					TargetHash: strings.TrimSpace(ack.ConfigHash),
					Error:      strings.TrimSpace(ack.Error),
					UpdatedAt:  &now,
				}
			}
			s.dirtyWorkers[workerID] = true
		}
		s.mu.Unlock()
		s.publishPanelEvent(panelTopicWorkers)
		return nil

	case protocol.WSMsgCommandResult:
		var res protocol.CommandResult
		if err := json.Unmarshal(env.Payload, &res); err != nil {
			return err
		}
		s.processWorkerCommandResult(workerID, res)
		return nil

	case protocol.WSMsgLogs:
		var req protocol.WorkerLogsUploadRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return err
		}
		req.ID = workerID
		return s.processWorkerLogsUpload(&req)

	case protocol.WSMsgNetDiag:
		var rep protocol.NetDiagReport
		if err := json.Unmarshal(env.Payload, &rep); err != nil {
			return err
		}
		s.mu.Lock()
		if wk := s.state.Workers[workerID]; wk != nil {
			wk.LastSeen = time.Now()
			s.recordWorkerNetDiagLocked(wk, &rep)
			s.dirtyWorkers[workerID] = true
		}
		s.mu.Unlock()
		s.publishPanelEvent(panelTopicWorkers)
		return nil

	default:
		return fmt.Errorf("unknown ws message type %q", env.Type)
	}
}
