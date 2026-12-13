package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/auth"
)

type workerSession struct {
	workerID            string
	conn                *websocket.Conn
	isDial              bool
	ctx                 context.Context
	cancel              context.CancelFunc
	writeMu             sync.Mutex
	pushCh              chan struct{}
	lastSentVersion     atomic.Int64
	lastRenderFailedVer atomic.Int64
	wantLogsLimit       atomic.Int64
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

func (s *MasterServer) notifyAllPendingConfigPushesLocked() {
	for wid, sess := range s.sessions {
		if sess == nil {
			continue
		}
		if s.state.Versions[wid] > sess.lastSentVersion.Load() || len(s.pendingCommands[wid]) > 0 || len(s.pendingCertSyncDomains[wid]) > 0 {
			sess.signalPush()
		}
	}
}

func (s *MasterServer) signalWorkerSessionLocked(workerID string) {
	if sess := s.sessions[workerID]; sess != nil {
		sess.signalPush()
	}
}

func (s *MasterServer) closeWorkerSessionLocked(workerID string) *workerSession {
	sess := s.sessions[workerID]
	if sess != nil {
		delete(s.sessions, workerID)
	}
	return sess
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

	s.mu.RLock()
	baseCtx := s.sessionCtx
	closed := s.closed
	s.mu.RUnlock()
	if closed || baseCtx == nil {
		_ = conn.CloseNow()
		return
	}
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

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.sessionWG.Add(1)
	s.mu.Unlock()
	defer s.sessionWG.Done()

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

	ver, err := s.processWorkerRegister(&reg, isDial)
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
	sess.lastSentVersion.Store(reg.AppliedVersion)

	var oldSess *workerSession
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		sess.closeNow()
		return
	}
	oldSess = s.sessions[workerID]
	s.sessions[workerID] = sess
	s.workerEverWS[workerID] = true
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
		if s.sessions[workerID] == sess {
			delete(s.sessions, workerID)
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
		log.Printf("[master] worker WS disconnected: id=%s dial=%v", workerID, isDial)
	}()

	if err := sess.send(protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
		OK:            true,
		WorkerID:      workerID,
		ConfigVersion: ver,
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
			log.Printf("[master] ws message warn (%s/%s): %v", workerID, env.Type, err)
		}
	}

	sess.cancel()
	loopsWG.Wait()
}

func (s *MasterServer) pushPendingConfigAndCommands(sess *workerSession, workerID string) error {
	now := time.Now()
	nowMs := now.UnixMilli()

	s.mu.Lock()
	if _, exists := s.state.Workers[workerID]; !exists {
		s.mu.Unlock()
		return fmt.Errorf("worker deleted")
	}
	desiredVer := s.state.Versions[workerID]
	lastSent := sess.lastSentVersion.Load()
	needConfig := desiredVer > lastSent && desiredVer != sess.lastRenderFailedVer.Load()

	var snap workerHeartbeatConfigSnapshot
	if needConfig {
		snap, _, _, _ = s.buildWorkerHeartbeatSnapshotNoCertIOLocked(workerID, lastSent, now)
	}
	cmds, pendingCertDomains, certMgr, hadSyncCert := s.takeWorkerCommandsAndPendingCertsLocked(workerID)
	if s.workerLogsWantedUntil != nil && now.Before(s.workerLogsWantedUntil[workerID]) && sess.wantLogsLimit.Load() == 0 {
		updatedAt := s.workerLogsUpdatedAt[workerID]
		if updatedAt.IsZero() || now.Sub(updatedAt) > workerLogFreshThreshold {
			sess.wantLogsLimit.CompareAndSwap(0, maxWorkerLogLines)
		}
	}
	s.mu.Unlock()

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

	if needConfig && snap.needsUpdate {
		renderedConfig, renderedSingboxConfig, portHoppingRules, sniMuxConfigs, err := renderWorkerHeartbeatConfigs(&snap, nowMs)
		if err != nil {
			sess.lastRenderFailedVer.Store(snap.desiredVer)
			log.Printf("[master] ws config render failed for %s (v%d): %v", workerID, snap.desiredVer, err)
		} else {
			err = sess.send(protocol.WSMsgConfigPush, protocol.WorkerConfigPush{
				ConfigVersion: snap.desiredVer,
				XrayConfig:    renderedConfig,
				SingboxConfig: renderedSingboxConfig,
				PortHopping:   portHoppingRules,
				SniMux:        sniMuxConfigs,
			})
			if err != nil {
				s.requeueWorkerCommands(workerID, otherCmds)
				return err
			}
			sess.lastRenderFailedVer.Store(0)
			sess.lastSentVersion.Store(snap.desiredVer)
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
		if err := s.saveStateLocked(); err != nil {
			log.Printf("[master] warn: failed to persist cleared pending cert syncs for %s: %v", workerID, err)
		}
		s.mu.Unlock()
	}

	if logsLim := int(sess.wantLogsLimit.Swap(0)); logsLim > 0 {
		if err := sess.send(protocol.WSMsgRequestLogs, protocol.WorkerLogsRequest{Limit: logsLim}); err != nil {
			return err
		}
	}

	return nil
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
		s.mu.RLock()
		desiredVer := s.state.Versions[workerID]
		s.mu.RUnlock()
		if req.AppliedVersion < desiredVer && desiredVer != sess.lastRenderFailedVer.Load() && sess.lastSentVersion.Load() < desiredVer {
			sess.signalPush()
		}
		return nil

	case protocol.WSMsgConfigAck:
		var ack protocol.WorkerConfigAck
		if err := json.Unmarshal(env.Payload, &ack); err != nil {
			return err
		}
		s.mu.Lock()
		if wk := s.state.Workers[workerID]; wk != nil {
			wk.LastSeen = time.Now()
			wk.AppliedVersion = ack.AppliedVersion
			if !ack.OK && strings.TrimSpace(ack.Error) != "" {
				wk.LastError = strings.TrimSpace(ack.Error)
			} else if ack.OK {
				wk.LastError = ""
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
		var waiter chan protocol.CommandResult
		s.mu.Lock()
		if wk := s.state.Workers[workerID]; wk != nil {
			wk.LastSeen = time.Now()
			resCopy := res
			wk.LastCommandResult = &resCopy
			s.dirtyWorkers[workerID] = true
			log.Printf("[master] worker %s command %s (%s): ok=%v msg=%s", workerID, res.Action, res.ID, res.OK, res.Message)
		}
		if s.cmdWaiters != nil && res.ID != "" {
			waiter = s.cmdWaiters[res.ID]
			delete(s.cmdWaiters, res.ID)
		}
		s.mu.Unlock()
		if waiter != nil {
			select {
			case waiter <- res:
			default:
			}
		}
		s.publishPanelEvent(panelTopicWorkers)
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
			s.recordWorkerNetDiagLocked(wk, &protocol.WorkerHeartbeatRequest{
				ID:      workerID,
				NetDiag: &rep,
			})
			s.dirtyWorkers[workerID] = true
		}
		s.mu.Unlock()
		s.publishPanelEvent(panelTopicWorkers)
		return nil

	default:
		return fmt.Errorf("unknown ws message type %q", env.Type)
	}
}
