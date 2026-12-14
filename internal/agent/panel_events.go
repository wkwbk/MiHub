package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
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

	panelWSKeepaliveInterval      = 20 * time.Second
	panelWSCoalesceInterval       = 120 * time.Millisecond
	panelWSTelemetryFlushInterval = 3 * time.Second
)

type panelBroker struct {
	mu                sync.Mutex
	seq               atomic.Uint64
	subs              map[*panelEventSub]struct{}
	cacheSeq          uint64
	cachePayload      [2][]byte
	telemetryInterval time.Duration
	stopOnce          sync.Once
	stopCh            chan struct{}
}

func newPanelBroker() *panelBroker {
	return &panelBroker{
		subs:   make(map[*panelEventSub]struct{}),
		stopCh: make(chan struct{}),
	}
}

func (b *panelBroker) setTelemetryInterval(d time.Duration) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.telemetryInterval = d
	b.mu.Unlock()
}

func (b *panelBroker) telemetryFlushInterval() time.Duration {
	if b != nil {
		b.mu.Lock()
		d := b.telemetryInterval
		b.mu.Unlock()
		if d > 0 {
			return d
		}
	}
	return panelWSTelemetryFlushInterval
}

func (b *panelBroker) stop() {
	if b == nil {
		return
	}
	b.stopOnce.Do(func() {
		if b.stopCh != nil {
			close(b.stopCh)
		}
	})
}

func (b *panelBroker) stopChan() <-chan struct{} {
	if b == nil {
		return nil
	}
	return b.stopCh
}

func (b *panelBroker) subscribe() (*panelEventSub, func()) {
	sub := &panelEventSub{
		notify: make(chan struct{}, 1),
	}
	b.mu.Lock()
	if b.subs == nil {
		b.subs = make(map[*panelEventSub]struct{})
	}
	b.subs[sub] = struct{}{}
	b.mu.Unlock()

	var unsubOnce atomic.Bool
	return sub, func() {
		if !unsubOnce.CompareAndSwap(false, true) {
			return
		}
		b.mu.Lock()
		delete(b.subs, sub)
		b.mu.Unlock()
	}
}

func (b *panelBroker) publish(mask uint32) {
	if b == nil || mask == 0 {
		return
	}
	b.mu.Lock()
	gen := b.seq.Add(1)
	b.cacheSeq = gen
	b.cachePayload = [2][]byte{}
	for sub := range b.subs {
		sub.dirty.Or(mask)
		if mask&panelTopicImmediate != 0 {
			select {
			case sub.notify <- struct{}{}:
			default:
			}
		}
	}
	b.mu.Unlock()
}

func (b *panelBroker) buildPayloadCached(
	resourcesChanged bool,
	snapshotFn func() (workers []protocol.WorkerInfo, groups []string, onlineCount, totalCount int),
) ([]byte, error) {
	slot := 0
	if resourcesChanged {
		slot = 1
	}
	gen := b.seq.Load()
	b.mu.Lock()
	if b.cacheSeq == gen && b.cachePayload[slot] != nil {
		cached := b.cachePayload[slot]
		b.mu.Unlock()
		return cached, nil
	}
	b.mu.Unlock()

	workersList, workerGroups, onlineCount, totalCount := snapshotFn()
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

	b.mu.Lock()
	if b.seq.Load() == gen {
		if b.cacheSeq != gen {
			b.cacheSeq = gen
			b.cachePayload = [2][]byte{}
		}
		b.cachePayload[slot] = raw
	}
	b.mu.Unlock()
	return raw, nil
}

// StopPanelEvents closes all active panel WebSocket stream loops so HTTP shutdown can drain cleanly.
func (s *MasterServer) StopPanelEvents() {
	if s == nil {
		return
	}
	s.panel.stop()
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
	return s.panel.subscribe()
}

// publishPanelEvent broadcasts a coalesced state-change notification to all active panel WebSocket clients.
// Safe to invoke whether or not s.mu is held; it never acquires s.mu.
func (s *MasterServer) publishPanelEvent(mask uint32) {
	if s == nil || s.panel == nil {
		return
	}
	s.panel.publish(mask)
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
		wsConn := s.hub != nil && s.hub.hasSession(wk.ID)
		cp := sanitizeWorkerResponse(wk, s.state.Versions[wk.ID], counts[wk.ID], online, wsConn, s.workerOnlineUsers[wk.ID])
		list = append(list, cp)
	}
	s.mu.RUnlock()

	slices.SortFunc(list, func(a, b protocol.WorkerInfo) int { return cmp.Compare(a.Name, b.Name) })
	return list, onlineCount, len(list)
}

func (s *MasterServer) buildPanelEventPayloadCached(resourcesChanged bool) ([]byte, error) {
	return s.panel.buildPayloadCached(resourcesChanged, func() ([]protocol.WorkerInfo, []string, int, int) {
		workersList, onlineCount, totalCount := s.buildWorkersSnapshot()
		workerGroups := s.snapshotWorkerGroups()
		return workersList, workerGroups, onlineCount, totalCount
	})
}

type panelWSEnvelope struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

const (
	panelWSWriteTimeout = 10 * time.Second
	panelWSReadLimit    = 4096
)

func (s *MasterServer) runPanelEventLoop(
	ctx context.Context,
	writeEvent func(eventName string, resourcesChanged bool) bool,
	onKeepalive func() bool,
) (serverStopped bool) {
	sub, unsub := s.subscribePanelEvents()
	defer unsub()

	if !writeEvent("ready", false) {
		return false
	}

	var serverDone <-chan struct{}
	if s.hub != nil {
		serverDone = s.hub.done()
	}

	keepalive := time.NewTicker(panelWSKeepaliveInterval)
	defer keepalive.Stop()
	telemetryTicker := time.NewTicker(s.panel.telemetryFlushInterval())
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
		case <-ctx.Done():
			return false
		case <-serverDone:
			return true
		case <-s.panel.stopChan():
			return true
		case <-sub.notify:
			since := time.Since(lastEmit)
			if lastEmit.IsZero() || since >= panelWSCoalesceInterval {
				if flushTimer != nil {
					flushTimer.Stop()
					flushTimer = nil
					flushC = nil
				}
				if !emitPending() {
					return false
				}
			} else if flushTimer == nil {
				flushTimer = time.NewTimer(panelWSCoalesceInterval - since)
				flushC = flushTimer.C
			}
		case <-flushC:
			flushTimer = nil
			flushC = nil
			if !emitPending() {
				return false
			}
		case <-telemetryTicker.C:
			if flushTimer != nil {
				flushTimer.Stop()
				flushTimer = nil
				flushC = nil
			}
			if !emitPending() {
				return false
			}
		case <-keepalive.C:
			if !onKeepalive() {
				return false
			}
		}
	}
}

func (s *MasterServer) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// Browser Origin validation (CSWSH) is enforced at the internal/api middleware boundary.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(panelWSReadLimit)

	connCtx, cancelConn := context.WithCancel(r.Context())
	defer cancelConn()

	// Drain incoming frames / pong responses and surface client disconnects immediately.
	go func() {
		defer cancelConn()
		for {
			if _, _, readErr := conn.Read(connCtx); readErr != nil {
				return
			}
		}
	}()

	writeEvent := func(eventName string, resourcesChanged bool) bool {
		raw, payloadErr := s.buildPanelEventPayloadCached(resourcesChanged)
		if payloadErr != nil {
			return true
		}
		frame, marshalErr := json.Marshal(panelWSEnvelope{
			Event: eventName,
			Data:  json.RawMessage(raw),
		})
		if marshalErr != nil {
			return true
		}
		writeCtx, cancelWrite := context.WithTimeout(connCtx, panelWSWriteTimeout)
		writeErr := conn.Write(writeCtx, websocket.MessageText, frame)
		cancelWrite()
		return writeErr == nil
	}

	onKeepalive := func() bool {
		pingCtx, cancelPing := context.WithTimeout(connCtx, panelWSWriteTimeout)
		pingErr := conn.Ping(pingCtx)
		cancelPing()
		return pingErr == nil
	}

	if s.runPanelEventLoop(connCtx, writeEvent, onKeepalive) {
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
	}
}
