package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestAgentEventsWSStreamAuthOriginAndLivePush(t *testing.T) {
	inst := startTestMaster(t)
	baseURL := inst.BaseURL()

	panelWSURL, err := protocol.HTTPToWSURL(baseURL, "/api/agent/events/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL panel: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Unauthenticated WS dial must be rejected with 401.
	unauthConn, unauthResp, unauthErr := websocket.Dial(ctx, panelWSURL, nil)
	if unauthErr == nil {
		unauthConn.CloseNow()
		t.Fatalf("expected unauthenticated /api/agent/events/ws to fail")
	}
	if unauthResp == nil || unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/agent/events/ws, got resp=%v err=%v", unauthResp, unauthErr)
	}
	_ = unauthResp.Body.Close()

	// 2. Cookie-authenticated WS dial with cross-site Origin must be rejected with 403 (CSWSH guard).
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	cookieClient := &http.Client{Jar: jar}
	loginResp, _ := postJSONWithClient(t, cookieClient, baseURL, "/api/login", map[string]string{
		"password": "test-admin-password",
	})
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/login expected 200, got %d", loginResp.StatusCode)
	}

	evilConn, evilResp, evilErr := websocket.Dial(ctx, panelWSURL, &websocket.DialOptions{
		HTTPClient: cookieClient,
		HTTPHeader: http.Header{"Origin": {"https://evil.example"}},
	})
	if evilErr == nil {
		evilConn.CloseNow()
		t.Fatalf("expected cross-origin cookie WS dial to fail")
	}
	if evilResp == nil || evilResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin /api/agent/events/ws, got resp=%v err=%v", evilResp, evilErr)
	}
	_ = evilResp.Body.Close()

	// 3. Same-origin Cookie-authenticated WS dial succeeds and receives ready + live worker update.
	panelConn, panelResp, err := websocket.Dial(ctx, panelWSURL, &websocket.DialOptions{
		HTTPClient: cookieClient,
		HTTPHeader: http.Header{"Origin": {baseURL}},
	})
	if err != nil {
		t.Fatalf("same-origin WS dial failed: %v (resp=%v)", err, panelResp)
	}
	defer panelConn.CloseNow()

	readFrame := func() (string, struct {
		WorkersOnline int                   `json:"workersOnline"`
		Workers       []protocol.WorkerInfo `json:"workers"`
	}) {
		t.Helper()
		_, raw, readErr := panelConn.Read(ctx)
		if readErr != nil {
			t.Fatalf("read panel WS frame: %v", readErr)
		}
		var env struct {
			Event string `json:"event"`
			Data  struct {
				WorkersOnline int                   `json:"workersOnline"`
				Workers       []protocol.WorkerInfo `json:"workers"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("unmarshal panel WS frame: %v", err)
		}
		return env.Event, env.Data
	}

	ev, _ := readFrame()
	if ev != "ready" {
		t.Fatalf("expected initial ready frame, got %q", ev)
	}

	// 4. Connect a Worker over /api/v1/worker/ws -> panel WS stream receives live update.
	wsURL, err := protocol.HTTPToWSURL(baseURL, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL worker: %v", err)
	}
	wsHC, err := protocol.BuildWSHTTPClient("", true)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient: %v", err)
	}
	workerConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient: wsHC,
		HTTPHeader: http.Header{"Authorization": {"Bearer test-worker-token"}},
	})
	if err != nil {
		t.Fatalf("dial worker WS: %v", err)
	}
	defer workerConn.CloseNow()

	if err := protocol.WriteWSMessage(ctx, workerConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-api-ws",
		Name:       "API-WS-Node",
		PublicHost: "198.51.100.90",
		Version:    "1.3.0-rc.1",
	}); err != nil {
		t.Fatalf("write worker register: %v", err)
	}
	ackEnv, err := protocol.ReadWSMessage(ctx, workerConn)
	if err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}

	for {
		evName, payload := readFrame()
		if evName == "update" && payload.WorkersOnline == 1 && len(payload.Workers) == 1 && payload.Workers[0].ID == "wk-api-ws" && payload.Workers[0].WSConnected {
			break
		}
	}
}
