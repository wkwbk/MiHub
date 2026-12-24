package agent

import (
	"context"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/logging"
)

func jitteredBackoff(base time.Duration) time.Duration {
	if base <= 0 {
		return time.Second
	}
	// +/-20% jitter to avoid synchronized reconnect storms.
	jitter := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(base) * jitter)
}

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
	wk := s.state.Workers[cleanID]
	shouldDial := !s.closed &&
		wk != nil &&
		strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial") &&
		strings.TrimSpace(wk.DialEndpoint) != ""
	dialCtx, wakeCh, prevCancel, oldSess := s.hub.resetDial(cleanID, shouldDial)
	s.mu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}
	if oldSess != nil {
		oldSess.closeNow()
	}

	if shouldDial && dialCtx != nil {
		go func() {
			defer s.hub.endConn()
			s.runDialWorkerLoop(dialCtx, cleanID, wakeCh)
		}()
	}
}

func (s *MasterServer) stopDialWorker(workerID string) {
	cleanID := strings.TrimSpace(workerID)
	if cleanID == "" {
		return
	}
	prevCancel, oldSess := s.hub.stopDial(cleanID)
	if prevCancel != nil {
		prevCancel()
	}
	if oldSess != nil {
		oldSess.closeNow()
	}
}

func (s *MasterServer) reconcileDialWorkers() {
	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return
	}
	desired := make([]string, 0)
	workerExists := make(map[string]bool, len(s.state.Workers))
	dialDesired := make(map[string]bool)
	for id, wk := range s.state.Workers {
		workerExists[id] = wk != nil
		if wk != nil && strings.EqualFold(strings.TrimSpace(wk.ConnectionMode), "dial") && strings.TrimSpace(wk.DialEndpoint) != "" {
			desired = append(desired, id)
			dialDesired[id] = true
		}
	}
	s.mu.RUnlock()

	runningIDs, sessionIDs := s.hub.dialRunningSnapshot()
	toStop := make([]string, 0)
	for _, id := range runningIDs {
		if !dialDesired[id] {
			toStop = append(toStop, id)
		}
	}
	var orphanSessions []*workerSession
	for _, id := range sessionIDs {
		if !workerExists[id] {
			if sess := s.hub.takeSession(id); sess != nil {
				orphanSessions = append(orphanSessions, sess)
			}
		}
	}

	for _, sess := range orphanSessions {
		sess.closeNow()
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
	running, wakeCh, oldSess := s.hub.wakeDial(cleanID)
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

	var (
		cachedClient      *http.Client
		cachedProxyURL    string
		cachedInsecureTLS bool
	)
	closeCachedClient := func() {
		if cachedClient != nil {
			if tr, ok := cachedClient.Transport.(*http.Transport); ok {
				tr.CloseIdleConnections()
			}
			cachedClient = nil
		}
	}
	defer closeCachedClient()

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
			if cachedClient == nil || proxyURL != cachedProxyURL || insecureTLS != cachedInsecureTLS {
				closeCachedClient()
				hc, buildErr := protocol.BuildWSHTTPClient(proxyURL, insecureTLS)
				if buildErr != nil {
					s.setDialWorkerError(workerID, buildErr.Error())
					hc = nil
				} else {
					cachedClient = hc
					cachedProxyURL = proxyURL
					cachedInsecureTLS = insecureTLS
				}
			}
			if cachedClient != nil {
				dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
				hdr := http.Header{
					"X-MiHub-Worker-ID": {workerID},
				}
				if effectiveTok != "" {
					hdr.Set("Authorization", "Bearer "+effectiveTok)
				}
				conn, _, dialErr := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
					HTTPClient: cachedClient,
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
					if ctx.Err() != nil {
						return
					}
				} else {
					s.setDialWorkerError(workerID, dialErr.Error())
					logging.L(ctx, "worker").WarnContext(ctx, "worker dial failed", "op", "worker.dial", "worker_id", workerID, "url", wsURL, "err", dialErr.Error())
				}
			}
		}

		timer := time.NewTimer(jitteredBackoff(backoff))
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
