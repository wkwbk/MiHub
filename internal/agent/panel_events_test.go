package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

type parsedSSEEvent struct {
	Event string
	Data  string
}

func readNextSSEEvent(t *testing.T, ch <-chan parsedSSEEvent, timeout time.Duration) parsedSSEEvent {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatalf("SSE stream closed before expected event")
		}
		return ev
	case <-time.After(timeout):
		t.Fatalf("timed out after %s waiting for SSE event", timeout)
		return parsedSSEEvent{}
	}
}

func startSSEReader(resp *http.Response) <-chan parsedSSEEvent {
	ch := make(chan parsedSSEEvent, 32)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		var eventName string
		var dataLines []string
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				if len(dataLines) > 0 || eventName != "" {
					ch <- parsedSSEEvent{
						Event: eventName,
						Data:  strings.Join(dataLines, "\n"),
					}
					eventName = ""
					dataLines = nil
				}
				continue
			}
			if strings.HasPrefix(line, ":") {
				continue
			}
			if strings.HasPrefix(line, "event:") {
				eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			}
		}
	}()
	return ch
}

func TestPanelEventsSSEStreamRealtimeUpdates(t *testing.T) {
	srv, err := NewMasterServer("sse-master-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	mux := http.NewServeMux()
	srv.registerPanelHandlers(mux, nil)
	srv.RegisterWorkerRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// 1. Method check: POST /api/v1/events must return 405.
	postResp, err := http.Post(ts.URL+"/api/v1/events", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/v1/events: %v", err)
	}
	_ = postResp.Body.Close()
	if postResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST /api/v1/events, got %d", postResp.StatusCode)
	}

	// 2. Connect SSE client and verify initial `ready` frame.
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()
	req, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /api/v1/events: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for GET /api/v1/events, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	if resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("expected X-Accel-Buffering: no, got %q", resp.Header.Get("X-Accel-Buffering"))
	}

	eventsCh := startSSEReader(resp)
	readyEv := readNextSSEEvent(t, eventsCh, 3*time.Second)
	if readyEv.Event != "ready" {
		t.Fatalf("expected ready event, got %+v", readyEv)
	}
	var readyPayload panelEventPayload
	if err := json.Unmarshal([]byte(readyEv.Data), &readyPayload); err != nil {
		t.Fatalf("unmarshal ready payload: %v", err)
	}
	if readyPayload.WorkersTotal != 0 || readyPayload.WorkersOnline != 0 {
		t.Fatalf("expected empty workers in initial ready payload, got %+v", readyPayload)
	}

	// 3. Connect a Worker over WS -> SSE client receives immediate `update` with worker online & WSConnected.
	wsURL, err := protocol.HTTPToWSURL(ts.URL, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer wsCancel()
	conn, _, err := websocket.Dial(wsCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":     {"Bearer sse-master-token"},
			"X-MiHub-Worker-ID": {"wk-sse-1"},
		},
	})
	if err != nil {
		t.Fatalf("dial worker ws: %v", err)
	}
	defer conn.CloseNow()

	if err := protocol.WriteWSMessage(wsCtx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:             "wk-sse-1",
		Name:           "SSE-Node",
		PublicHost:     "198.51.100.77",
		Version:        "1.3.0-rc.1",
		AppliedVersion: 0,
	}); err != nil {
		t.Fatalf("write register: %v", err)
	}
	ackEnv, err := protocol.ReadWSMessage(wsCtx, conn)
	if err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}

	waitForUpdate := func(pred func(panelEventPayload) bool, desc string) panelEventPayload {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case ev, ok := <-eventsCh:
				if !ok {
					t.Fatalf("SSE closed while waiting for %s", desc)
				}
				if ev.Event != "update" {
					continue
				}
				var p panelEventPayload
				if err := json.Unmarshal([]byte(ev.Data), &p); err != nil {
					t.Fatalf("unmarshal update payload: %v", err)
				}
				if pred(p) {
					return p
				}
			case <-deadline:
				t.Fatalf("timed out waiting for SSE update: %s", desc)
			}
		}
	}

	pOnline := waitForUpdate(func(p panelEventPayload) bool {
		return p.WorkersOnline == 1 && len(p.Workers) == 1 && p.Workers[0].ID == "wk-sse-1" && p.Workers[0].WSConnected
	}, "worker online via WS")
	if pOnline.Workers[0].Token != "" {
		t.Fatalf("worker token must be redacted in SSE payload")
	}

	// 4. Worker sends telemetry -> SSE pushes updated CPU/MEM without resourcesChanged.
	if err := protocol.WriteWSMessage(wsCtx, conn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID:             "wk-sse-1",
		AppliedVersion: 1,
		XrayInstalled:  true,
		XrayRunning:    true,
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

	// 5. Panel creates an inbound -> SSE pushes update with resourcesChanged=true and inboundsCount=1.
	ibBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "wk-sse-1",
		Remark:   "SSE-VLESS",
		Protocol: "vless",
		Port:     18443,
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

	// 6. Worker disconnects -> SSE pushes worker offline immediately.
	_ = conn.Close(websocket.StatusNormalClosure, "bye")
	waitForUpdate(func(p panelEventPayload) bool {
		return p.WorkersOnline == 0 && len(p.Workers) == 1 && !p.Workers[0].Online && !p.Workers[0].WSConnected
	}, "worker offline on disconnect")

	sseCancel()
}

func TestPanelEventPayloadCacheHitAndInvalidation(t *testing.T) {
	srv, err := NewMasterServer("cache-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	b1, err := srv.buildPanelEventPayloadCached(false)
	if err != nil {
		t.Fatalf("first buildPanelEventPayloadCached: %v", err)
	}
	b2, err := srv.buildPanelEventPayloadCached(false)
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

	b3, err := srv.buildPanelEventPayloadCached(false)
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
