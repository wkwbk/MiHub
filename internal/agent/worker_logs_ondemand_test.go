package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestWorkerOnDemandLogPullProtocolOverWS(t *testing.T) {
	srv, err := NewMasterServer("worker-secret", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)
	workerMux := http.NewServeMux()
	srv.RegisterWorkerRoutes(workerMux)
	workerHTTP := httptest.NewServer(workerMux)
	defer workerHTTP.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := dialTestWorkerWS(ctx, workerHTTP.URL, "worker-secret", "wk-log-1")
	if err != nil {
		t.Fatalf("dial worker WS: %v", err)
	}
	defer conn.CloseNow()

	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:             "wk-log-1",
		Name:           "LogNode",
		PublicHost:     "1.2.3.4",
		OS:             "linux",
		Arch:           "amd64",
		Version:        "1.0.0",
		AppliedVersion: 1,
	}); err != nil {
		t.Fatalf("send register: %v", err)
	}

	env, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || env.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", env, err)
	}

	// 1. Panel requests worker logs (?refresh=1), which pushes request_logs immediately over WS and waits.
	doneCh := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/workers/wk-log-1/logs?refresh=1", nil)
		panelMux.ServeHTTP(rec, req)
		doneCh <- rec
	}()

	// 2. Worker receives WSMsgRequestLogs over WS without polling.
	var logsReq protocol.WorkerLogsRequest
	for {
		pushEnv, err := protocol.ReadWSMessage(ctx, conn)
		if err != nil {
			t.Fatalf("expected request_logs push over WS: %v", err)
		}
		if pushEnv.Type == protocol.WSMsgRequestLogs {
			if err := json.Unmarshal(pushEnv.Payload, &logsReq); err != nil {
				t.Fatalf("decode request_logs: %v", err)
			}
			break
		}
	}
	if logsReq.Limit != maxWorkerLogLines {
		t.Fatalf("expected LogsLimit=%d, got %d", maxWorkerLogLines, logsReq.Limit)
	}

	// 3. Worker replies with 520 lines (including a secret token) via WSMsgLogs over WS.
	uploadLines := make([]string, 0, 520)
	for i := 0; i < 519; i++ {
		uploadLines = append(uploadLines, fmt.Sprintf("line-%03d", i))
	}
	uploadLines = append(uploadLines, "auth Authorization: Bearer very-secret-worker-jwt")
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgLogs, protocol.WorkerLogsUploadRequest{
		ID:            "wk-log-1",
		Lines:         uploadLines,
		TotalBuffered: len(uploadLines),
		Truncated:     false,
	}); err != nil {
		t.Fatalf("send WSMsgLogs: %v", err)
	}

	// 4. Waiting panel request unblocks immediately with <= 500 scrubbed lines.
	var panelRec *httptest.ResponseRecorder
	select {
	case panelRec = <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("panel GET logs timed out waiting for worker WS logs")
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
