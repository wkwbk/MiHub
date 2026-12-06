package agent

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func (s *MasterServer) effectiveWorkerTokenLocked(wk *protocol.WorkerInfo) string {
	if wk != nil {
		if tok := strings.TrimSpace(wk.Token); tok != "" {
			return tok
		}
	}
	return strings.TrimSpace(s.workerToken)
}

func (s *MasterServer) syncDialWorker(workerID string) {
	cleanID := strings.TrimSpace(workerID)
	if cleanID == "" {
		return
	}

	s.mu.Lock()
	if prevCancel := s.dialCancels[cleanID]; prevCancel != nil {
		prevCancel()
		delete(s.dialCancels, cleanID)
	}
	delete(s.dialWake, cleanID)
	oldSess := s.closeWorkerSessionLocked(cleanID)

	wk := s.state.Workers[cleanID]
	shouldDial := !s.closed &&
		wk != nil &&
		strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial") &&
		strings.TrimSpace(wk.DialEndpoint) != ""

	var dialCtx context.Context
	var wakeCh chan struct{}
	if shouldDial && s.sessionCtx != nil {
		var cancel context.CancelFunc
		dialCtx, cancel = context.WithCancel(s.sessionCtx)
		wakeCh = make(chan struct{}, 1)
		s.dialCancels[cleanID] = cancel
		s.dialWake[cleanID] = wakeCh
		s.sessionWG.Add(1)
	}
	s.mu.Unlock()

	if oldSess != nil {
		oldSess.closeNow()
	}

	if shouldDial && dialCtx != nil {
		go func() {
			defer s.sessionWG.Done()
			s.runDialWorkerLoop(dialCtx, cleanID, wakeCh)
		}()
	}
}

func (s *MasterServer) stopDialWorker(workerID string) {
	cleanID := strings.TrimSpace(workerID)
	if cleanID == "" {
		return
	}
	s.mu.Lock()
	if prevCancel := s.dialCancels[cleanID]; prevCancel != nil {
		prevCancel()
		delete(s.dialCancels, cleanID)
	}
	delete(s.dialWake, cleanID)
	oldSess := s.closeWorkerSessionLocked(cleanID)
	s.mu.Unlock()

	if oldSess != nil {
		oldSess.closeNow()
	}
}

func (s *MasterServer) reconcileDialWorkers() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	desired := make([]string, 0)
	toStop := make([]string, 0)
	var orphanSessions []*workerSession
	for id, wk := range s.state.Workers {
		if wk != nil && strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial") && strings.TrimSpace(wk.DialEndpoint) != "" {
			desired = append(desired, id)
		} else if _, running := s.dialCancels[id]; running {
			toStop = append(toStop, id)
		}
	}
	for id := range s.dialCancels {
		if wk := s.state.Workers[id]; wk == nil {
			toStop = append(toStop, id)
		}
	}
	for id, sess := range s.sessions {
		if s.state.Workers[id] == nil {
			orphanSessions = append(orphanSessions, sess)
			delete(s.sessions, id)
		}
	}
	s.mu.Unlock()

	for _, sess := range orphanSessions {
		if sess != nil {
			sess.closeNow()
		}
	}
	for _, id := range toStop {
		s.stopDialWorker(id)
	}
	for _, id := range desired {
		s.syncDialWorker(id)
	}
}

func (s *MasterServer) triggerDialReconnect(workerID string) bool {
	cleanID := strings.TrimSpace(workerID)
	s.mu.Lock()
	wk := s.state.Workers[cleanID]
	if wk == nil || !strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial") {
		s.mu.Unlock()
		return false
	}
	_, running := s.dialCancels[cleanID]
	wakeCh := s.dialWake[cleanID]
	oldSess := s.closeWorkerSessionLocked(cleanID)
	s.mu.Unlock()

	if oldSess != nil {
		oldSess.closeNow()
	}
	if !running {
		s.syncDialWorker(cleanID)
		return true
	}
	if wakeCh != nil {
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	}
	return true
}

func (s *MasterServer) setDialWorkerError(workerID, errMsg string) {
	changed := false
	s.mu.Lock()
	if wk := s.state.Workers[workerID]; wk != nil {
		if wk.DialLastError != errMsg {
			wk.DialLastError = errMsg
			s.dirtyWorkers[workerID] = true
			changed = true
		}
	}
	s.mu.Unlock()
	if changed {
		s.publishPanelEvent(panelTopicWorkers)
	}
}

func (s *MasterServer) runDialWorkerLoop(ctx context.Context, workerID string, wakeCh <-chan struct{}) {
	backoff := time.Second
	const maxBackoff = 15 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}

		s.mu.RLock()
		wk := s.state.Workers[workerID]
		if wk == nil || !strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial") {
			s.mu.RUnlock()
			return
		}
		endpoint := strings.TrimSpace(wk.DialEndpoint)
		proxyURL := strings.TrimSpace(wk.DialProxy)
		insecureTLS := wk.DialInsecureTLS
		effectiveTok := s.effectiveWorkerTokenLocked(wk)
		s.mu.RUnlock()

		wsURL, err := protocol.HTTPToWSURL(endpoint, "/ws", false)
		if err != nil {
			s.setDialWorkerError(workerID, err.Error())
		} else {
			hc, err := protocol.BuildWSHTTPClient(proxyURL, insecureTLS)
			if err != nil {
				s.setDialWorkerError(workerID, err.Error())
			} else {
				dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				hdr := http.Header{
					"X-MiHub-Worker-ID": {workerID},
				}
				if effectiveTok != "" {
					hdr.Set("Authorization", "Bearer "+effectiveTok)
				}
				conn, _, dialErr := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
					HTTPClient: hc,
					HTTPHeader: hdr,
				})
				cancel()
				if dialErr == nil {
					conn.SetReadLimit(protocol.WSReadLimit)
					connectedAt := time.Now()
					s.serveWorkerWSConn(ctx, conn, workerID, effectiveTok, true)
					if time.Since(connectedAt) > 5*time.Second {
						backoff = time.Second
					}
					if tr, ok := hc.Transport.(*http.Transport); ok {
						tr.CloseIdleConnections()
					}
					if ctx.Err() != nil {
						return
					}
				} else {
					if tr, ok := hc.Transport.(*http.Transport); ok {
						tr.CloseIdleConnections()
					}
					s.setDialWorkerError(workerID, dialErr.Error())
					log.Printf("[master] dial worker %s (%s) failed: %v", workerID, wsURL, dialErr)
				}
			}
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wakeCh:
			timer.Stop()
			backoff = time.Second
		case <-timer.C:
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}
