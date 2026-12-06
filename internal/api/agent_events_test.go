package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestAgentEventsSSEStreamAuthAndLivePush(t *testing.T) {
	inst := startTestMaster(t)
	baseURL := inst.BaseURL()

	// 1. Unauthenticated access must return 401.
	unauthResp, err := http.Get(baseURL + "/api/agent/events")
	if err != nil {
		t.Fatalf("GET /api/agent/events: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/agent/events, got %d", unauthResp.StatusCode)
	}

	// 2. Authenticated admin SSE connection receives initial ready event.
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/agent/events", nil)
	req.Header.Set("Authorization", "Bearer test-desktop-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/agent/events (auth): %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE stream, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}

	reader := bufio.NewReader(resp.Body)
	sawReady := false
	for !sawReady {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE ready: %v", err)
		}
		if strings.HasPrefix(line, "event: ready") {
			sawReady = true
		}
	}

	// 3. Connect a Worker over WS -> SSE stream receives update with worker online.
	wsURL, err := protocol.HTTPToWSURL(baseURL, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	wsHC, err := protocol.BuildWSHTTPClient("", true)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient: %v", err)
	}
	wsConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient: wsHC,
		HTTPHeader: http.Header{"Authorization": {"Bearer test-worker-token"}},
	})
	if err != nil {
		t.Fatalf("dial worker WS: %v", err)
	}
	defer wsConn.CloseNow()

	if err := protocol.WriteWSMessage(ctx, wsConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-api-sse",
		Name:       "API-SSE-Node",
		PublicHost: "198.51.100.88",
		Version:    "1.3.0-rc.1",
	}); err != nil {
		t.Fatalf("write worker register: %v", err)
	}
	ackEnv, err := protocol.ReadWSMessage(ctx, wsConn)
	if err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}

	sawWorkerUpdate := false
	for !sawWorkerUpdate {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read SSE update: %v", err)
		}
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"wk-api-sse"`) {
			var payload struct {
				WorkersOnline int                   `json:"workersOnline"`
				Workers       []protocol.WorkerInfo `json:"workers"`
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload); err != nil {
				t.Fatalf("decode SSE data: %v", err)
			}
			if payload.WorkersOnline == 1 && len(payload.Workers) == 1 && payload.Workers[0].WSConnected {
				sawWorkerUpdate = true
			}
		}
	}
}
