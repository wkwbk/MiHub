package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestWorkerOnDemandLogPullProtocol(t *testing.T) {
	srv, err := NewMasterServer("worker-secret", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	regBody, _ := json.Marshal(protocol.WorkerRegisterRequest{
		ID:         "wk-log-1",
		Name:       "LogNode",
		PublicHost: "1.2.3.4",
		OS:         "linux",
		Arch:       "amd64",
		Version:    "1.0.0",
	})
	regRec := httptest.NewRecorder()
	srv.handleWorkerRegister(regRec, httptest.NewRequest(http.MethodPost, "/api/v1/worker/register", bytes.NewReader(regBody)))
	if regRec.Code != http.StatusOK {
		t.Fatalf("register failed: %d %s", regRec.Code, regRec.Body.String())
	}

	// 1. Idle heartbeat must NOT request logs.
	hbBody, _ := json.Marshal(protocol.WorkerHeartbeatRequest{ID: "wk-log-1", XrayRunning: true})
	hbRec := httptest.NewRecorder()
	srv.handleWorkerHeartbeat(hbRec, httptest.NewRequest(http.MethodPost, "/api/v1/worker/heartbeat", bytes.NewReader(hbBody)))
	if hbRec.Code != http.StatusOK {
		t.Fatalf("idle heartbeat failed: %d", hbRec.Code)
	}
	var idleResp protocol.WorkerHeartbeatResponse
	_ = json.Unmarshal(hbRec.Body.Bytes(), &idleResp)
	if idleResp.WantLogs {
		t.Fatalf("expected WantLogs=false when panel has not requested logs")
	}

	// 2. Panel requests worker logs (?refresh=1), which activates WantLogs and waits for upload.
	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)
	workerMux := http.NewServeMux()
	srv.RegisterWorkerRoutes(workerMux)

	doneCh := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/workers/wk-log-1/logs?refresh=1", nil)
		panelMux.ServeHTTP(rec, req)
		doneCh <- rec
	}()

	// Poll heartbeat briefly until WantLogs=true is observed.
	var wantObserved bool
	for i := 0; i < 20; i++ {
		hbRec2 := httptest.NewRecorder()
		srv.handleWorkerHeartbeat(hbRec2, httptest.NewRequest(http.MethodPost, "/api/v1/worker/heartbeat", bytes.NewReader(hbBody)))
		var resp2 protocol.WorkerHeartbeatResponse
		_ = json.Unmarshal(hbRec2.Body.Bytes(), &resp2)
		if resp2.WantLogs && resp2.LogsLimit == maxWorkerLogLines {
			wantObserved = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !wantObserved {
		t.Fatalf("expected WantLogs=true in heartbeat after panel requested logs")
	}

	// 3. Worker uploads 520 lines (including a secret token) via /api/v1/worker/logs.
	uploadLines := make([]string, 0, 520)
	for i := 0; i < 519; i++ {
		uploadLines = append(uploadLines, fmt.Sprintf("line-%03d", i))
	}
	uploadLines = append(uploadLines, "auth Authorization: Bearer very-secret-worker-jwt")
	upBody, _ := json.Marshal(protocol.WorkerLogsUploadRequest{
		ID:            "wk-log-1",
		Lines:         uploadLines,
		TotalBuffered: len(uploadLines),
		Truncated:     false,
	})
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/worker/logs", bytes.NewReader(upBody))
	upReq.Header.Set("Authorization", "Bearer worker-secret")
	upRec := httptest.NewRecorder()
	workerMux.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("worker logs upload failed: %d %s", upRec.Code, upRec.Body.String())
	}

	// 4. Waiting panel request unblocks immediately with <= 500 scrubbed lines.
	var panelRec *httptest.ResponseRecorder
	select {
	case panelRec = <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("panel GET logs timed out waiting for worker upload")
	}
	if panelRec.Code != http.StatusOK {
		t.Fatalf("panel GET logs failed: %d %s", panelRec.Code, panelRec.Body.String())
	}
	var logsPayload map[string]any
	_ = json.Unmarshal(panelRec.Body.Bytes(), &logsPayload)
	linesRaw, _ := logsPayload["lines"].([]any)
	if len(linesRaw) != maxWorkerLogLines {
		t.Fatalf("expected %d retained lines, got %d", maxWorkerLogLines, len(linesRaw))
	}
	lastLine, _ := linesRaw[len(linesRaw)-1].(string)
	if strings.Contains(lastLine, "very-secret-worker-jwt") || !strings.Contains(lastLine, "[REDACTED]") {
		t.Fatalf("expected uploaded log line to redact Bearer token, got %q", lastLine)
	}
}
