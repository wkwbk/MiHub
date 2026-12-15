package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestWorkerDDNSAutoSyncAndManualEndpoints(t *testing.T) {
	var createdRecords []map[string]any
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":     true,
				"result":      []any{},
				"result_info": map[string]any{"page": 1, "per_page": 100, "total_pages": 1},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z1/dns_records":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			createdRecords = append(createdRecords, body)
			body["id"] = "rec-ddns-1"
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  body,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer cfSrv.Close()

	srv, err := NewMasterServer("wk-tk", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.cfBaseURL = cfSrv.URL

	srv.mu.Lock()
	srv.state.Workers["wk-ddns"] = &protocol.WorkerInfo{
		ID:                 "wk-ddns",
		Name:               "Home-NAS",
		PublicHost:         "198.51.100.1",
		ReportedPublicIPv4: "198.51.100.1",
		LastSeen:           time.Now(),
	}
	srv.state.DNSProviders["cf-1"] = &dnsProviderRecord{
		ID:        "cf-1",
		Name:      "Primary CF",
		Type:      dnsProviderTypeCloudflare,
		Config:    dnsProviderConfig{APIToken: "tok-123"},
		IsDefault: true,
	}
	srv.mu.Unlock()
	testSetWorkerOnline(t, srv, "wk-ddns", true)

	// Configure DDNS via PUT /api/v1/workers/wk-ddns/ddns
	cfgBody := bytes.NewBufferString(`{"enabled":true,"providerId":"cf-1","zoneId":"z1","recordName":"home.example.com","ttl":60}`)
	recPut := httptest.NewRecorder()
	srv.handleWorkerSubroutes(recPut, httptest.NewRequest(http.MethodPut, "/api/v1/workers/wk-ddns/ddns", cfgBody))
	if recPut.Code != http.StatusOK {
		t.Fatalf("PUT ddns status=%d body=%s", recPut.Code, recPut.Body.String())
	}

	// Telemetry heartbeat reports a new public IPv4 -> triggers async DDNS sync
	if err := srv.processWorkerTelemetry(&protocol.WorkerHeartbeatRequest{
		ID:                 "wk-ddns",
		ReportedPublicIPv4: "203.0.113.55",
	}); err != nil {
		t.Fatalf("processWorkerTelemetry: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	synced := false
	for time.Now().Before(deadline) {
		srv.mu.RLock()
		cur := srv.state.Workers["wk-ddns"]
		if cur != nil && cur.DDNS != nil && cur.DDNS.LastSyncedIP == "203.0.113.55" {
			synced = true
		}
		srv.mu.RUnlock()
		if synced {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !synced || len(createdRecords) == 0 || createdRecords[0]["content"] != "203.0.113.55" {
		t.Fatalf("expected DDNS auto-sync to 203.0.113.55, synced=%v records=%+v", synced, createdRecords)
	}

	// Manual sync endpoint POST /api/v1/workers/wk-ddns/ddns/sync also returns 200
	recSync := httptest.NewRecorder()
	srv.handleWorkerSubroutes(recSync, httptest.NewRequest(http.MethodPost, "/api/v1/workers/wk-ddns/ddns/sync", nil))
	if recSync.Code != http.StatusOK {
		t.Fatalf("POST ddns/sync status=%d body=%s", recSync.Code, recSync.Body.String())
	}
	if err := context.Background().Err(); err != nil {
		t.Fatal(err)
	}
}

func TestUpsertDNSRejectsCNAMEDDNSAndSupportsDisableAndEffectiveTTL(t *testing.T) {
	upstreamCalled := false
	dpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalled = true
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/Record.List":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{"code": "10", "message": "No records"},
			})
		case "/Record.Create":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": map[string]any{"code": "1", "message": "ok"},
				"record": map[string]any{"id": "dp-rec-1"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer dpSrv.Close()

	srv, err := NewMasterServer("wk-tk", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.dnspodBaseURL = dpSrv.URL

	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:         "wk-1",
		Name:       "Edge1",
		PublicHost: "198.51.100.10",
	}
	srv.state.DNSProviders["dp-1"] = &dnsProviderRecord{
		ID:        "dp-1",
		Name:      "DNSPod",
		Type:      dnsProviderTypeDNSPod,
		Config:    dnsProviderConfig{APIToken: "123,tok"},
		IsDefault: true,
	}
	srv.mu.Unlock()

	// 1. CNAME + enableDdns=true must be rejected before calling DNS provider.
	cnameRec := httptest.NewRecorder()
	cnameReq := httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/example.org/dns/upsert?providerId=dp-1",
		strings.NewReader(`{"type":"CNAME","name":"alias.example.org","content":"edge.example.net","ttl":1,"workerId":"wk-1","enableDdns":true}`))
	srv.handleCloudflareZoneSubroutes(cnameRec, cnameReq)
	if cnameRec.Code != http.StatusBadRequest || upstreamCalled {
		t.Fatalf("expected 400 without upstream call for CNAME+DDNS, got code=%d upstreamCalled=%v body=%s", cnameRec.Code, upstreamCalled, cnameRec.Body.String())
	}

	// 2. A + enableDdns=true on DNSPod stores effective rec.TTL (600) instead of req.TTL (1).
	upRec := httptest.NewRecorder()
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/example.org/dns/upsert?providerId=dp-1",
		strings.NewReader(`{"type":"A","name":"edge.example.org","content":"198.51.100.10","ttl":1,"workerId":"wk-1","syncWorkerPublicHost":true,"enableDdns":true}`))
	srv.handleCloudflareZoneSubroutes(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upsert A+DDNS failed: %d %s", upRec.Code, upRec.Body.String())
	}
	srv.mu.RLock()
	ddnsAfterEnable := *srv.state.Workers["wk-1"].DDNS
	srv.mu.RUnlock()
	if !ddnsAfterEnable.Enabled || ddnsAfterEnable.TTL != 600 || ddnsAfterEnable.LastSyncedIP != "198.51.100.10" {
		t.Fatalf("expected DDNS enabled with clamped TTL=600, got %+v", ddnsAfterEnable)
	}

	// 3. A + enableDdns=false disables existing DDNS.
	disRec := httptest.NewRecorder()
	disReq := httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/example.org/dns/upsert?providerId=dp-1",
		strings.NewReader(`{"type":"A","name":"edge.example.org","content":"198.51.100.10","ttl":600,"workerId":"wk-1","enableDdns":false}`))
	srv.handleCloudflareZoneSubroutes(disRec, disReq)
	if disRec.Code != http.StatusOK {
		t.Fatalf("upsert enableDdns=false failed: %d %s", disRec.Code, disRec.Body.String())
	}
	srv.mu.RLock()
	ddnsAfterDisable := *srv.state.Workers["wk-1"].DDNS
	srv.mu.RUnlock()
	if ddnsAfterDisable.Enabled {
		t.Fatalf("expected DDNS to be disabled when enableDdns=false, got %+v", ddnsAfterDisable)
	}
}
