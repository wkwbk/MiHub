package agent

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

const (
	panelTopicWorkers       uint32 = 1 << 0
	panelTopicResources     uint32 = 1 << 1
	panelTopicTelemetry     uint32 = 1 << 2
	panelTopicTraffic       uint32 = 1 << 3
	panelTopicImmediate     uint32 = panelTopicWorkers | panelTopicResources
	panelTopicResourcesMask uint32 = panelTopicResources | panelTopicTraffic
	panelTopicAll           uint32 = panelTopicWorkers | panelTopicResources

	panelSSEKeepaliveInterval      = 20 * time.Second
	panelSSECoalesceInterval       = 120 * time.Millisecond
	panelSSETelemetryFlushInterval = 3 * time.Second
)

func (s *MasterServer) panelSSETelemetryInterval() time.Duration {
	if s != nil && s.panelTelemetryInterval > 0 {
		return s.panelTelemetryInterval
	}
	return panelSSETelemetryFlushInterval
}

// StopPanelEvents closes all active panel SSE stream loops so HTTP shutdown can drain cleanly.
func (s *MasterServer) StopPanelEvents() {
	if s == nil {
		return
	}
	s.panelStopOnce.Do(func() {
		if s.panelStopCh != nil {
			close(s.panelStopCh)
		}
	})
}

type panelEventSub struct {
	dirty  atomic.Uint32
	notify chan struct{}
}

type panelEventPayload struct {
	Seq              uint64                `json:"seq"`
	Workers          []protocol.WorkerInfo `json:"workers"`
	WorkerGroups     []string              `json:"workerGroups,omitempty"`
	WorkersOnline    int                   `json:"workersOnline"`
	WorkersTotal     int                   `json:"workersTotal"`
	ResourcesChanged bool                  `json:"resourcesChanged,omitempty"`
	Timestamp        string                `json:"timestamp"`
}

func (s *MasterServer) subscribePanelEvents() (*panelEventSub, func()) {
	sub := &panelEventSub{
		notify: make(chan struct{}, 1),
	}
	s.panelEventsMu.Lock()
	if s.panelSubs == nil {
		s.panelSubs = make(map[*panelEventSub]struct{})
	}
	s.panelSubs[sub] = struct{}{}
	s.panelEventsMu.Unlock()

	var unsubOnce atomic.Bool
	return sub, func() {
		if !unsubOnce.CompareAndSwap(false, true) {
			return
		}
		s.panelEventsMu.Lock()
		delete(s.panelSubs, sub)
		s.panelEventsMu.Unlock()
	}
}

// publishPanelEvent broadcasts a coalesced state-change notification to all active panel SSE clients.
// Safe to invoke whether or not s.mu is held; it never acquires s.mu.
func (s *MasterServer) publishPanelEvent(mask uint32) {
	if s == nil || mask == 0 {
		return
	}
	s.panelEventsMu.Lock()
	gen := s.panelEventSeq.Add(1)
	s.panelCacheSeq = gen
	s.panelCachePayload = [2][]byte{}
	for sub := range s.panelSubs {
		sub.dirty.Or(mask)
		if mask&panelTopicImmediate != 0 {
			select {
			case sub.notify <- struct{}{}:
			default:
			}
		}
	}
	s.panelEventsMu.Unlock()
}

func (s *MasterServer) buildWorkersSnapshot() (list []protocol.WorkerInfo, onlineCount int, totalCount int) {
	s.mu.RLock()
	now := time.Now()
	counts := make(map[string]int)
	for _, ib := range s.state.Inbounds {
		counts[ib.WorkerID]++
	}
	list = make([]protocol.WorkerInfo, 0, len(s.state.Workers))
	for _, wk := range s.state.Workers {
		online := s.isWorkerOnlineLocked(wk.ID, wk, now)
		if online {
			onlineCount++
		}
		wsConn := s.sessions != nil && s.sessions[wk.ID] != nil
		cp := sanitizeWorkerResponse(wk, s.state.Versions[wk.ID], counts[wk.ID], online, wsConn, s.workerOnlineUsers[wk.ID])
		list = append(list, cp)
	}
	s.mu.RUnlock()

	slices.SortFunc(list, func(a, b protocol.WorkerInfo) int { return cmp.Compare(a.Name, b.Name) })
	return list, onlineCount, len(list)
}

func (s *MasterServer) buildPanelEventPayloadCached(resourcesChanged bool) ([]byte, error) {
	slot := 0
	if resourcesChanged {
		slot = 1
	}
	gen := s.panelEventSeq.Load()
	s.panelEventsMu.Lock()
	if s.panelCacheSeq == gen && s.panelCachePayload[slot] != nil {
		cached := s.panelCachePayload[slot]
		s.panelEventsMu.Unlock()
		return cached, nil
	}
	s.panelEventsMu.Unlock()

	workersList, onlineCount, totalCount := s.buildWorkersSnapshot()
	workerGroups := s.snapshotWorkerGroups()
	seq := gen
	if seq == 0 {
		seq = 1
	}
	raw, err := json.Marshal(panelEventPayload{
		Seq:              seq,
		Workers:          workersList,
		WorkerGroups:     workerGroups,
		WorkersOnline:    onlineCount,
		WorkersTotal:     totalCount,
		ResourcesChanged: resourcesChanged,
		Timestamp:        time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return nil, err
	}

	s.panelEventsMu.Lock()
	if s.panelEventSeq.Load() == gen {
		if s.panelCacheSeq != gen {
			s.panelCacheSeq = gen
			s.panelCachePayload = [2][]byte{}
		}
		s.panelCachePayload[slot] = raw
	}
	s.panelEventsMu.Unlock()
	return raw, nil
}

func (s *MasterServer) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	// Best-effort clear write deadline so long-lived SSE streams are not terminated by http.Server.WriteTimeout.
	if rc := http.NewResponseController(w); rc != nil {
		_ = rc.SetWriteDeadline(time.Time{})
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-store, must-revalidate")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sub, unsub := s.subscribePanelEvents()
	defer unsub()

	writeEvent := func(eventName string, resourcesChanged bool) bool {
		raw, err := s.buildPanelEventPayloadCached(resourcesChanged)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventName, raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !writeEvent("ready", false) {
		return
	}

	var serverDone <-chan struct{}
	if s.sessionCtx != nil {
		serverDone = s.sessionCtx.Done()
	}

	keepalive := time.NewTicker(panelSSEKeepaliveInterval)
	defer keepalive.Stop()
	telemetryTicker := time.NewTicker(s.panelSSETelemetryInterval())
	defer telemetryTicker.Stop()

	var (
		lastEmit   time.Time
		flushTimer *time.Timer
		flushC     <-chan time.Time
	)
	defer func() {
		if flushTimer != nil {
			flushTimer.Stop()
		}
	}()

	emitPending := func() bool {
		mask := sub.dirty.Swap(0)
		if mask == 0 {
			return true
		}
		lastEmit = time.Now()
		return writeEvent("update", mask&panelTopicResourcesMask != 0)
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-serverDone:
			return
		case <-s.panelStopCh:
			return
		case <-sub.notify:
			since := time.Since(lastEmit)
			if lastEmit.IsZero() || since >= panelSSECoalesceInterval {
				if flushTimer != nil {
					flushTimer.Stop()
					flushTimer = nil
					flushC = nil
				}
				if !emitPending() {
					return
				}
			} else if flushTimer == nil {
				flushTimer = time.NewTimer(panelSSECoalesceInterval - since)
				flushC = flushTimer.C
			}
		case <-flushC:
			flushTimer = nil
			flushC = nil
			if !emitPending() {
				return
			}
		case <-telemetryTicker.C:
			if flushTimer != nil {
				flushTimer.Stop()
				flushTimer = nil
				flushC = nil
			}
			if !emitPending() {
				return
			}
		case <-keepalive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
