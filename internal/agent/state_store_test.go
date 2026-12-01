package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/agent/notify"
	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

func TestLegacyMasterStateJSONAutoMigration(t *testing.T) {
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "master-state.json")

	legacy := persistedState{
		Workers: map[string]*protocol.WorkerInfo{
			"wk-1": {
				ID:         "wk-1",
				Name:       "JP-01",
				Region:     "JP",
				PublicHost: "jp.example.com",
				LastSeen:   time.Now().UTC(),
			},
		},
		Inbounds: map[string]*protocol.InboundSpec{
			"ib-1": {
				ID:       "ib-1",
				WorkerID: "wk-1",
				Tag:      "vless-in",
				Remark:   "JP VLESS",
				Protocol: "vless",
				Port:     443,
				Enabled:  true,
			},
		},
		Users: map[string]*protocol.UserSpec{
			"u-1": {
				ID:         "u-1",
				Email:      "alice@example.com",
				UUID:       "11111111-1111-4111-8111-111111111111",
				InboundIDs: []string{"ib-1"},
				Enable:     true,
			},
		},
		Hosts: map[string]*protocol.HostOverrideSpec{
			"h-1": {
				ID:         "h-1",
				Remark:     "CF",
				InboundIDs: []string{"ib-1"},
				Address:    "104.16.1.1",
				Enabled:    true,
			},
		},
		Versions: map[string]int64{"wk-1": 3},
		Observatory: &protocol.ObservatoryConfig{
			Enabled:       true,
			ProbeURL:      "https://www.gstatic.com/generate_204",
			ProbeInterval: "1m",
		},
		Cloudflare: &cloudflareState{APIToken: "cf-tok"},
		Notify:     &notify.Config{Enabled: true, TelegramChatID: "12345"},
		TrafficHistory: map[string][]protocol.TrafficBucket{
			"wk-1": {{Hour: "2026-11-30 15:00", Up: 100, Down: 200}},
		},
	}

	raw, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatalf("marshal legacy: %v", err)
	}
	if err := os.WriteFile(legacyPath, raw, 0o600); err != nil {
		t.Fatalf("write legacy state: %v", err)
	}

	srv1, err := NewMasterServer("adm", "wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 1 failed: %v", err)
	}
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("expected original master-state.json to be renamed")
	}
	if _, err := os.Stat(legacyPath + ".migrated"); err != nil {
		t.Fatalf("expected master-state.json.migrated to exist: %v", err)
	}
	_ = srv1.Close()

	// Reopen cleanly from SQLite only.
	srv2, err := NewMasterServer("adm", "wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 2 failed: %v", err)
	}
	defer srv2.Close()

	srv2.mu.RLock()
	defer srv2.mu.RUnlock()
	if srv2.state.Workers["wk-1"] == nil || srv2.state.Inbounds["ib-1"] == nil || srv2.state.Users["u-1"] == nil {
		t.Fatalf("expected migrated entities in SQLite, got workers=%d inbounds=%d users=%d",
			len(srv2.state.Workers), len(srv2.state.Inbounds), len(srv2.state.Users))
	}
	if srv2.state.Versions["wk-1"] != 3 {
		t.Fatalf("expected worker version 3, got %d", srv2.state.Versions["wk-1"])
	}
	if srv2.state.Cloudflare == nil || srv2.state.Cloudflare.APIToken != "cf-tok" {
		t.Fatalf("expected cloudflare token migrated")
	}
	if len(srv2.state.TrafficHistory["wk-1"]) != 1 || srv2.state.TrafficHistory["wk-1"][0].Down != 200 {
		t.Fatalf("expected traffic history migrated")
	}
}

func TestHeartbeatTelemetryThrottledAndFlushedOnClose(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("adm", "wk", "", dir)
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
	srv2, err := NewMasterServer("adm", "wk", "", dir)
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
