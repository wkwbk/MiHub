package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

type parsedPanelWSEvent struct {
	Event string
	Data  panelEventPayload
}

func startPanelWSReader(ctx context.Context, conn *websocket.Conn) <-chan parsedPanelWSEvent {
	ch := make(chan parsedPanelWSEvent, 32)
	go func() {
		defer close(ch)
		for {
			msgType, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if msgType != websocket.MessageText {
				continue
			}
			var env panelWSEnvelope
			if err := json.Unmarshal(raw, &env); err != nil {
				continue
			}
			var payload panelEventPayload
			if err := json.Unmarshal(env.Data, &payload); err != nil {
				continue
			}
			ch <- parsedPanelWSEvent{
				Event: env.Event,
				Data:  payload,
			}
		}
	}()
	return ch
}

func readNextPanelWSEvent(t *testing.T, ch <-chan parsedPanelWSEvent, timeout time.Duration) parsedPanelWSEvent {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatalf("panel WS stream closed before expected event")
		}
		return ev
	case <-time.After(timeout):
		t.Fatalf("timed out after %s waiting for panel WS event", timeout)
		return parsedPanelWSEvent{}
	}
}

func TestPanelEventsWSStreamRealtimeUpdates(t *testing.T) {
	srv, err := NewMasterServer("ws-panel-master-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	mux := http.NewServeMux()
	srv.registerPanelHandlers(mux, nil)
	srv.RegisterWorkerRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// 1. Method check: POST /api/v1/events/ws must return 405.
	postResp, err := http.Post(ts.URL+"/api/v1/events/ws", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/v1/events/ws: %v", err)
	}
	_ = postResp.Body.Close()
	if postResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST /api/v1/events/ws, got %d", postResp.StatusCode)
	}

	// 2. Connect WS client and verify initial `ready` frame.
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer wsCancel()

	panelWSURL, err := protocol.HTTPToWSURL(ts.URL, "/api/v1/events/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL panel: %v", err)
	}
	panelConn, _, err := websocket.Dial(wsCtx, panelWSURL, nil)
	if err != nil {
		t.Fatalf("dial panel ws: %v", err)
	}
	defer panelConn.CloseNow()

	eventsCh := startPanelWSReader(wsCtx, panelConn)
	readyEv := readNextPanelWSEvent(t, eventsCh, 3*time.Second)
	if readyEv.Event != "ready" {
		t.Fatalf("expected ready event, got %+v", readyEv)
	}
	if readyEv.Data.WorkersTotal != 0 || readyEv.Data.WorkersOnline != 0 {
		t.Fatalf("expected empty workers in initial ready payload, got %+v", readyEv.Data)
	}

	// 3. Connect a Worker over WS -> panel WS client receives immediate `update` with worker online & WSConnected.
	workerWSURL, err := protocol.HTTPToWSURL(ts.URL, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL worker: %v", err)
	}
	workerConn, _, err := websocket.Dial(wsCtx, workerWSURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":     {"Bearer ws-panel-master-token"},
			"X-MiHub-Worker-ID": {"wk-panel-ws-1"},
		},
	})
	if err != nil {
		t.Fatalf("dial worker ws: %v", err)
	}
	defer workerConn.CloseNow()

	if err := protocol.WriteWSMessage(wsCtx, workerConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:             "wk-panel-ws-1",
		Name:           "WS-Node",
		PublicHost:     "198.51.100.89",
		Version:        "1.3.0-rc.1",
		AppliedVersion: 0,
	}); err != nil {
		t.Fatalf("write register: %v", err)
	}
	if ackEnv, err := protocol.ReadWSMessage(wsCtx, workerConn); err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}

	waitForUpdate := func(pred func(panelEventPayload) bool, desc string) panelEventPayload {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case ev, ok := <-eventsCh:
				if !ok {
					t.Fatalf("panel WS closed while waiting for %s", desc)
				}
				if ev.Event != "update" {
					continue
				}
				if pred(ev.Data) {
					return ev.Data
				}
			case <-deadline:
				t.Fatalf("timed out waiting for panel WS update: %s", desc)
			}
		}
	}

	pOnline := waitForUpdate(func(p panelEventPayload) bool {
		return p.WorkersOnline == 1 && len(p.Workers) == 1 && p.Workers[0].ID == "wk-panel-ws-1" && p.Workers[0].WSConnected
	}, "worker online via WS")
	if pOnline.Workers[0].Token != "" {
		t.Fatalf("worker token must be redacted in panel WS payload")
	}

	// 4. Worker sends telemetry -> panel WS pushes updated CPU/MEM without resourcesChanged.
	if err := protocol.WriteWSMessage(wsCtx, workerConn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID:             "wk-panel-ws-1",
		AppliedVersion: 1,
		Cores:          map[string]protocol.CoreRuntimeStatus{"xray": {Installed: true, Running: true}},
		Metrics: &protocol.HostMetrics{
			CPUPercent:    37.5,
			MemUsedBytes:  512 << 20,
			MemTotalBytes: 1024 << 20,
		},
	}); err != nil {
		t.Fatalf("write telemetry: %v", err)
	}
	waitForUpdate(func(p panelEventPayload) bool {
		return len(p.Workers) == 1 && p.Workers[0].Metrics != nil && p.Workers[0].Metrics.CPUPercent == 37.5
	}, "worker telemetry metrics")

	// 5. Panel creates an inbound -> panel WS pushes update with resourcesChanged=true and inboundsCount=1.
	ibBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "wk-panel-ws-1",
		Remark:   "WS-VLESS",
		Protocol: "vless",
		Port:     24443,
	})
	ibResp, err := http.Post(ts.URL+"/api/v1/inbounds", "application/json", bytes.NewReader(ibBody))
	if err != nil {
		t.Fatalf("POST /api/v1/inbounds: %v", err)
	}
	_ = ibResp.Body.Close()
	if ibResp.StatusCode != http.StatusCreated {
		t.Fatalf("create inbound failed: %d", ibResp.StatusCode)
	}
	waitForUpdate(func(p panelEventPayload) bool {
		return p.ResourcesChanged && len(p.Workers) == 1 && p.Workers[0].InboundsCount == 1
	}, "inbound created with resourcesChanged=true")

	// 6. Worker disconnects -> panel WS pushes worker offline immediately.
	_ = workerConn.Close(websocket.StatusNormalClosure, "bye")
	waitForUpdate(func(p panelEventPayload) bool {
		return p.WorkersOnline == 0 && len(p.Workers) == 1 && !p.Workers[0].Online && !p.Workers[0].WSConnected
	}, "worker offline on disconnect")

	// 7. StopPanelEvents() cleanly closes the panel WS connection.
	srv.StopPanelEvents()
	select {
	case _, ok := <-eventsCh:
		if ok {
			// drain remaining buffered update before closed
			for range eventsCh {
			}
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("expected panel WS reader to close after StopPanelEvents")
	}
}

func TestPanelEventPayloadCacheHitAndInvalidation(t *testing.T) {
	srv, err := NewMasterServer("cache-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	b1, err := srv.buildPanelEventPayloadCached(false, false)
	if err != nil {
		t.Fatalf("first buildPanelEventPayloadCached: %v", err)
	}
	b2, err := srv.buildPanelEventPayloadCached(false, false)
	if err != nil {
		t.Fatalf("second buildPanelEventPayloadCached: %v", err)
	}
	if !bytes.Equal(b1, b2) || &b1[0] != &b2[0] {
		t.Fatalf("expected cache hit returning shared slice for same event seq")
	}

	srv.mu.Lock()
	srv.state.Workers["w-cache"] = &protocol.WorkerInfo{ID: "w-cache", Name: "CachedNode"}
	srv.mu.Unlock()
	srv.publishPanelEvent(panelTopicWorkers)

	b3, err := srv.buildPanelEventPayloadCached(false, false)
	if err != nil {
		t.Fatalf("post-publish buildPanelEventPayloadCached: %v", err)
	}
	if bytes.Equal(b1, b3) {
		t.Fatalf("expected cache invalidation after publishPanelEvent")
	}
	var decoded panelEventPayload
	if err := json.Unmarshal(b3, &decoded); err != nil {
		t.Fatalf("unmarshal invalidated payload: %v", err)
	}
	if decoded.WorkersTotal != 1 || decoded.Workers[0].ID != "w-cache" {
		t.Fatalf("unexpected decoded workers after invalidation: %+v", decoded)
	}
}

func TestPanelEventsWSBatchesSteadyStateTelemetry(t *testing.T) {
	connectBaselineWorker := func(
		t *testing.T,
		srv *MasterServer,
		wsURL string,
		token string,
		workerID string,
		name string,
	) *websocket.Conn {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
			HTTPHeader: http.Header{
				"Authorization":     {"Bearer " + token},
				"X-MiHub-Worker-ID": {workerID},
			},
		})
		if err != nil {
			t.Fatalf("dial worker %s: %v", workerID, err)
		}
		if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
			ID:             workerID,
			Name:           name,
			PublicHost:     "198.51.100.10",
			Version:        "1.3.0-rc.1",
			AppliedVersion: 1,
		}); err != nil {
			_ = conn.CloseNow()
			t.Fatalf("register %s: %v", workerID, err)
		}
		ackEnv, err := protocol.ReadWSMessage(ctx, conn)
		if err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
			_ = conn.CloseNow()
			t.Fatalf("register_ack %s: env=%+v err=%v", workerID, ackEnv, err)
		}
		if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
			ID:             workerID,
			AppliedVersion: 1,
			Cores:          map[string]protocol.CoreRuntimeStatus{"xray": {Installed: true, Running: true}},
			Metrics: &protocol.HostMetrics{
				CPUPercent:    1.0,
				MemUsedBytes:  256 << 20,
				MemTotalBytes: 1024 << 20,
			},
		}); err != nil {
			_ = conn.CloseNow()
			t.Fatalf("baseline telemetry %s: %v", workerID, err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			srv.mu.RLock()
			wk := srv.state.Workers[workerID]
			ready := wk != nil && wk.Metrics != nil
			srv.mu.RUnlock()
			if ready {
				return conn
			}
			time.Sleep(10 * time.Millisecond)
		}
		_ = conn.CloseNow()
		t.Fatalf("timed out waiting for baseline telemetry on %s", workerID)
		return nil
	}

	assertNoUpdateFor := func(t *testing.T, ch <-chan parsedPanelWSEvent, wait time.Duration, desc string) {
		t.Helper()
		timer := time.NewTimer(wait)
		defer timer.Stop()
		for {
			select {
			case ev, ok := <-ch:
				if !ok {
					t.Fatalf("panel WS closed unexpectedly while asserting no update (%s)", desc)
				}
				if ev.Event == "update" {
					t.Fatalf("expected no immediate panel WS update (%s), got: %+v", desc, ev.Data)
				}
			case <-timer.C:
				return
			}
		}
	}

	t.Run("batches multi-worker metrics and traffic onto telemetry tick", func(t *testing.T) {
		srv, err := NewMasterServer("batch-master-token", "", t.TempDir())
		if err != nil {
			t.Fatalf("NewMasterServer: %v", err)
		}
		defer srv.Close()
		srv.panel.setTelemetryInterval(600 * time.Millisecond)

		mux := http.NewServeMux()
		srv.registerPanelHandlers(mux, nil)
		srv.RegisterWorkerRoutes(mux)
		ts := httptest.NewServer(mux)
		defer ts.Close()

		wsURL, err := protocol.HTTPToWSURL(ts.URL, "/api/v1/worker/ws", true)
		if err != nil {
			t.Fatalf("HTTPToWSURL: %v", err)
		}

		c1 := connectBaselineWorker(t, srv, wsURL, "batch-master-token", "wk-batch-1", "Batch-1")
		defer c1.CloseNow()
		c2 := connectBaselineWorker(t, srv, wsURL, "batch-master-token", "wk-batch-2", "Batch-2")
		defer c2.CloseNow()

		panelCtx, panelCancel := context.WithCancel(context.Background())
		defer panelCancel()
		panelWSURL, err := protocol.HTTPToWSURL(ts.URL, "/api/v1/events/ws", true)
		if err != nil {
			t.Fatalf("HTTPToWSURL panel: %v", err)
		}
		panelConn, _, err := websocket.Dial(panelCtx, panelWSURL, nil)
		if err != nil {
			t.Fatalf("dial /api/v1/events/ws: %v", err)
		}
		defer panelConn.CloseNow()

		eventsCh := startPanelWSReader(panelCtx, panelConn)
		readyEv := readNextPanelWSEvent(t, eventsCh, 3*time.Second)
		if readyEv.Event != "ready" {
			t.Fatalf("expected ready event, got %+v", readyEv)
		}

		sendCtx, sendCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer sendCancel()

		// 1. Steady-state telemetry from worker 1 should not push within 180ms (> 120ms coalesce interval).
		if err := protocol.WriteWSMessage(sendCtx, c1, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
			ID:             "wk-batch-1",
			AppliedVersion: 1,
			Cores:          map[string]protocol.CoreRuntimeStatus{"xray": {Installed: true, Running: true}},
			Metrics: &protocol.HostMetrics{
				CPUPercent:    11.5,
				MemUsedBytes:  300 << 20,
				MemTotalBytes: 1024 << 20,
			},
		}); err != nil {
			t.Fatalf("write wk-batch-1 telemetry: %v", err)
		}
		assertNoUpdateFor(t, eventsCh, 180*time.Millisecond, "steady-state worker 1 metrics")

		// 2. Steady-state telemetry from worker 2 arrives before tick -> both flushed in one update frame.
		if err := protocol.WriteWSMessage(sendCtx, c2, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
			ID:             "wk-batch-2",
			AppliedVersion: 1,
			Cores:          map[string]protocol.CoreRuntimeStatus{"xray": {Installed: true, Running: true}},
			Metrics: &protocol.HostMetrics{
				CPUPercent:    22.5,
				MemUsedBytes:  400 << 20,
				MemTotalBytes: 1024 << 20,
			},
		}); err != nil {
			t.Fatalf("write wk-batch-2 telemetry: %v", err)
		}

		ev := readNextPanelWSEvent(t, eventsCh, 3*time.Second)
		if ev.Event != "update" {
			t.Fatalf("expected batched update event, got %+v", ev)
		}
		if ev.Data.ResourcesChanged {
			t.Fatalf("expected ResourcesChanged=false for pure metrics update")
		}
		gotCPU := make(map[string]float64, len(ev.Data.Workers))
		for _, wk := range ev.Data.Workers {
			if wk.Metrics != nil {
				gotCPU[wk.ID] = wk.Metrics.CPUPercent
			}
		}
		if gotCPU["wk-batch-1"] != 11.5 || gotCPU["wk-batch-2"] != 22.5 {
			t.Fatalf("expected both workers updated in single batched frame, got %+v", gotCPU)
		}

		// 3. Routine traffic delta batches onto telemetry tick, emits traffic counters with ResourcesChanged=false.
		srv.mu.Lock()
		srv.state.Inbounds["ib-batch-1"] = &protocol.InboundSpec{
			ID:       "ib-batch-1",
			WorkerID: "wk-batch-1",
			Tag:      "vless-1",
			Enabled:  true,
		}
		srv.mu.Unlock()

		if err := protocol.WriteWSMessage(sendCtx, c1, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
			ID:             "wk-batch-1",
			AppliedVersion: 1,
			Cores:          map[string]protocol.CoreRuntimeStatus{"xray": {Installed: true, Running: true}},
			Traffic: &protocol.TrafficReport{
				Inbounds: map[string]protocol.TrafficCounter{
					"vless-1": {Up: 1024, Down: 2048},
				},
			},
			Metrics: &protocol.HostMetrics{
				CPUPercent:    15.0,
				MemUsedBytes:  320 << 20,
				MemTotalBytes: 1024 << 20,
			},
		}); err != nil {
			t.Fatalf("write wk-batch-1 traffic telemetry: %v", err)
		}
		assertNoUpdateFor(t, eventsCh, 180*time.Millisecond, "steady-state traffic delta")

		trafficEv := readNextPanelWSEvent(t, eventsCh, 3*time.Second)
		if trafficEv.Event != "update" {
			t.Fatalf("expected batched traffic update event, got %+v", trafficEv)
		}
		if trafficEv.Data.ResourcesChanged {
			t.Fatalf("expected ResourcesChanged=false when only routine traffic delta was included")
		}
		gotTraffic, ok := trafficEv.Data.InboundTraffic["ib-batch-1"]
		if !ok || gotTraffic != (panelTrafficCounter{Up: 1024, Down: 2048}) {
			t.Fatalf("expected InboundTraffic[ib-batch-1]={1024, 2048}, got %+v", trafficEv.Data.InboundTraffic)
		}
	})

	t.Run("critical status transition bypasses telemetry tick", func(t *testing.T) {
		srv, err := NewMasterServer("imm-master-token", "", t.TempDir())
		if err != nil {
			t.Fatalf("NewMasterServer: %v", err)
		}
		defer srv.Close()
		srv.panel.setTelemetryInterval(5 * time.Second)

		mux := http.NewServeMux()
		srv.registerPanelHandlers(mux, nil)
		srv.RegisterWorkerRoutes(mux)
		ts := httptest.NewServer(mux)
		defer ts.Close()

		wsURL, err := protocol.HTTPToWSURL(ts.URL, "/api/v1/worker/ws", true)
		if err != nil {
			t.Fatalf("HTTPToWSURL: %v", err)
		}

		c1 := connectBaselineWorker(t, srv, wsURL, "imm-master-token", "wk-imm-1", "Immediate-1")
		defer c1.CloseNow()

		panelCtx, panelCancel := context.WithCancel(context.Background())
		defer panelCancel()
		panelWSURL, err := protocol.HTTPToWSURL(ts.URL, "/api/v1/events/ws", true)
		if err != nil {
			t.Fatalf("HTTPToWSURL panel: %v", err)
		}
		panelConn, _, err := websocket.Dial(panelCtx, panelWSURL, nil)
		if err != nil {
			t.Fatalf("dial /api/v1/events/ws: %v", err)
		}
		defer panelConn.CloseNow()

		eventsCh := startPanelWSReader(panelCtx, panelConn)
		readyEv := readNextPanelWSEvent(t, eventsCh, 3*time.Second)
		if readyEv.Event != "ready" {
			t.Fatalf("expected ready event, got %+v", readyEv)
		}

		sendCtx, sendCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer sendCancel()
		if err := protocol.WriteWSMessage(sendCtx, c1, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
			ID:             "wk-imm-1",
			AppliedVersion: 1,
			Cores:          map[string]protocol.CoreRuntimeStatus{"xray": {Installed: true, Running: false}},
			LastError:      "core crashed",
			Metrics: &protocol.HostMetrics{
				CPUPercent:    2.0,
				MemUsedBytes:  256 << 20,
				MemTotalBytes: 1024 << 20,
			},
		}); err != nil {
			t.Fatalf("write status-change telemetry: %v", err)
		}

		ev := readNextPanelWSEvent(t, eventsCh, 1*time.Second)
		if ev.Event != "update" {
			t.Fatalf("expected immediate update event, got %+v", ev)
		}
		if len(ev.Data.Workers) != 1 || ev.Data.Workers[0].CoreStatus("xray").Running || ev.Data.Workers[0].LastError != "core crashed" {
			t.Fatalf("unexpected worker state in immediate update: %+v", ev.Data.Workers)
		}
	})
}
