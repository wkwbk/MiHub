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
	panelTopicWorkers   uint32 = 1 << 0
	panelTopicResources uint32 = 1 << 1
	panelTopicTelemetry uint32 = 1 << 2
	panelTopicTraffic   uint32 = 1 << 3
	panelTopicImmediate uint32 = panelTopicWorkers | panelTopicResources
	panelTopicAll       uint32 = panelTopicWorkers | panelTopicResources

	panelWSKeepaliveInterval      = 20 * time.Second
	panelWSCoalesceInterval       = 120 * time.Millisecond
	panelWSTelemetryFlushInterval = 3 * time.Second
)

type panelBroker struct {
	mu                sync.Mutex
	seq               atomic.Uint64
	subs              map[*panelEventSub]struct{}
	cacheSeq          uint64
	cachePayload      [4][]byte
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
	b.cachePayload = [4][]byte{}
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
	includeTraffic bool,
	snapshotFn func() (workers []protocol.WorkerInfo, workerTags []string, onlineCount, totalCount int),
	trafficFn func() (map[string]panelTrafficCounter, map[string]panelTrafficCounter),
) ([]byte, error) {
	slot := 0
	if resourcesChanged {
		slot |= 1
	}
	if includeTraffic {
		slot |= 2
	}
	gen := b.seq.Load()
	b.mu.Lock()
	if b.cacheSeq == gen && b.cachePayload[slot] != nil {
		cached := b.cachePayload[slot]
		b.mu.Unlock()
		return cached, nil
	}
	b.mu.Unlock()

	workersList, workerTags, onlineCount, totalCount := snapshotFn()
	var inboundTraffic, userTraffic map[string]panelTrafficCounter
	if includeTraffic && trafficFn != nil {
		inboundTraffic, userTraffic = trafficFn()
	}
	seq := gen
	if seq == 0 {
		seq = 1
	}
	raw, err := json.Marshal(panelEventPayload{
		Seq:              seq,
		Workers:          workersList,
		WorkerTags:       workerTags,
		WorkersOnline:    onlineCount,
		WorkersTotal:     totalCount,
		InboundTraffic:   inboundTraffic,
		UserTraffic:      userTraffic,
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
			b.cachePayload = [4][]byte{}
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

type panelTrafficCounter struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type panelEventPayload struct {
	Seq              uint64                         `json:"seq"`
	Workers          []protocol.WorkerInfo          `json:"workers"`
	WorkerTags       []string                       `json:"workerTags,omitempty"`
	WorkersOnline    int                            `json:"workersOnline"`
	WorkersTotal     int                            `json:"workersTotal"`
	InboundTraffic   map[string]panelTrafficCounter `json:"inboundTraffic,omitempty"`
	UserTraffic      map[string]panelTrafficCounter `json:"userTraffic,omitempty"`
	ResourcesChanged bool                           `json:"resourcesChanged,omitempty"`
	Timestamp        string                         `json:"timestamp"`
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
	s.resolveMissingDesiredConfigs(time.Now())

	s.mu.RLock()
	counts := make(map[string]int)
	for _, ib := range s.state.Inbounds {
		counts[ib.WorkerID]++
	}
	list = make([]protocol.WorkerInfo, 0, len(s.state.Workers))
	for _, wk := range s.state.Workers {
		online := s.isWorkerOnlineLocked(wk.ID)
		if online {
			onlineCount++
		}
		wsConn := s.hub != nil && s.hub.hasSession(wk.ID)
		desired, _ := s.getCachedDesiredConfigLocked(wk.ID)
		cp := sanitizeWorkerResponse(wk, desired.hash, desired.renderErr, counts[wk.ID], online, wsConn, s.workerOnlineUsers[wk.ID])
		list = append(list, cp)
	}
	s.mu.RUnlock()

	slices.SortFunc(list, func(a, b protocol.WorkerInfo) int { return cmp.Compare(a.Name, b.Name) })
	return list, onlineCount, len(list)
}

func (s *MasterServer) buildTrafficSnapshot() (map[string]panelTrafficCounter, map[string]panelTrafficCounter) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var inboundTraffic map[string]panelTrafficCounter
	for _, ib := range s.state.Inbounds {
		if ib == nil || (ib.Up == 0 && ib.Down == 0) {
			continue
		}
		if inboundTraffic == nil {
			inboundTraffic = make(map[string]panelTrafficCounter)
		}
		inboundTraffic[ib.ID] = panelTrafficCounter{Up: ib.Up, Down: ib.Down}
	}

	var userTraffic map[string]panelTrafficCounter
	for _, u := range s.state.Users {
		if u == nil || (u.Up == 0 && u.Down == 0) {
			continue
		}
		if userTraffic == nil {
			userTraffic = make(map[string]panelTrafficCounter)
		}
		userTraffic[u.ID] = panelTrafficCounter{Up: u.Up, Down: u.Down}
	}

	return inboundTraffic, userTraffic
}

func (s *MasterServer) buildPanelEventPayloadCached(resourcesChanged bool, includeTraffic bool) ([]byte, error) {
	return s.panel.buildPayloadCached(resourcesChanged, includeTraffic, func() ([]protocol.WorkerInfo, []string, int, int) {
		workersList, onlineCount, totalCount := s.buildWorkersSnapshot()
		workerTags := s.snapshotWorkerTags()
		return workersList, workerTags, onlineCount, totalCount
	}, s.buildTrafficSnapshot)
}

type panelWSEnvelope struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

const (
	panelWSWriteTimeout = 10 * time.Second
	panelWSReadLimit    = 4096
)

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

	writeEvent := func(eventName string, resourcesChanged bool, includeTraffic bool) bool {
		raw, payloadErr := s.buildPanelEventPayloadCached(resourcesChanged, includeTraffic)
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

	sub, unsub := s.subscribePanelEvents()
	defer unsub()

	if !writeEvent("ready", false, false) {
		return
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
		return writeEvent("update", mask&panelTopicResources != 0, mask&panelTopicTraffic != 0)
	}

	for {
		select {
		case <-connCtx.Done():
			return
		case <-serverDone:
			_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
			return
		case <-s.panel.stopChan():
			_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
			return
		case <-sub.notify:
			since := time.Since(lastEmit)
			if lastEmit.IsZero() || since >= panelWSCoalesceInterval {
				if flushTimer != nil {
					flushTimer.Stop()
					flushTimer = nil
					flushC = nil
				}
				if !emitPending() {
					return
				}
			} else if flushTimer == nil {
				flushTimer = time.NewTimer(panelWSCoalesceInterval - since)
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
			pingCtx, cancelPing := context.WithTimeout(connCtx, panelWSWriteTimeout)
			pingErr := conn.Ping(pingCtx)
			cancelPing()
			if pingErr != nil {
				return
			}
		}
	}
}
