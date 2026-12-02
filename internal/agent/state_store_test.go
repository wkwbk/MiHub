package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestHeartbeatTelemetryThrottledAndFlushedOnClose(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer failed: %v", err)
	}

	regBody, _ := json.Marshal(protocol.WorkerRegisterRequest{
		ID:         "wk-hb",
		Name:       "HB-Node",
		PublicHost: "hb.example.com",
	})
	recReg := httptest.NewRecorder()
	srv.handleWorkerRegister(recReg, httptest.NewRequest(http.MethodPost, "/api/v1/worker/register", bytes.NewReader(regBody)))
	if recReg.Code != http.StatusOK {
		t.Fatalf("register failed: %d", recReg.Code)
	}

	hbBody, _ := json.Marshal(protocol.WorkerHeartbeatRequest{
		ID:             "wk-hb",
		AppliedVersion: 1,
		XrayInstalled:  true,
		XrayRunning:    true,
		XrayVersion:    "25.1.1",
		Metrics: &protocol.HostMetrics{
			CPUPercent:    12.5,
			MemUsedBytes:  1024 * 1024 * 256,
			MemTotalBytes: 1024 * 1024 * 1024,
		},
	})
	recHB := httptest.NewRecorder()
	srv.handleWorkerHeartbeat(recHB, httptest.NewRequest(http.MethodPost, "/api/v1/worker/heartbeat", bytes.NewReader(hbBody)))
	if recHB.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d", recHB.Code)
	}

	srv.mu.RLock()
	dirty := srv.dirtyWorkers["wk-hb"]
	srv.mu.RUnlock()
	if !dirty {
		t.Fatalf("expected telemetry-only heartbeat to mark worker dirty instead of synchronous full DB rewrite")
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Reopen and verify telemetry was flushed on Close().
	srv2, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 2 failed: %v", err)
	}
	defer srv2.Close()

	srv2.mu.RLock()
	wk := srv2.state.Workers["wk-hb"]
	srv2.mu.RUnlock()
	if wk == nil || !wk.XrayRunning || wk.XrayVersion != "25.1.1" || wk.Metrics == nil || wk.Metrics.CPUPercent != 12.5 {
		t.Fatalf("expected flushed worker telemetry after reopen, got %+v", wk)
	}
}
