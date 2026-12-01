package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

func TestP2MasterInboundProtocolsScanAndAutoReset(t *testing.T) {
	srv, err := NewMasterServer("admin-tk", "wk-tk", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	// Register worker
	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:         "wk-1",
		Name:       "Tokyo-1",
		PublicHost: "198.51.100.10",
		LastSeen:   time.Now(),
	}
	srv.mu.Unlock()

	// 1. Generate WireGuard keypair
	reqWG := httptest.NewRequest(http.MethodPost, "/api/v1/xray/wireguard-keypair", nil)
	recWG := httptest.NewRecorder()
	srv.handleWireguardKeyPair(recWG, reqWG)
	if recWG.Code != http.StatusOK {
		t.Fatalf("wireguard-keypair status=%d body=%s", recWG.Code, recWG.Body.String())
	}
	var wgResp struct {
		Success    bool   `json:"success"`
		PrivateKey string `json:"privateKey"`
		PublicKey  string `json:"publicKey"`
	}
	if err := json.Unmarshal(recWG.Body.Bytes(), &wgResp); err != nil || !wgResp.Success || wgResp.PrivateKey == "" || wgResp.PublicKey == "" {
		t.Fatalf("unexpected wireguard keypair response: %s", recWG.Body.String())
	}

	// 2. Create WireGuard inbound without keys -> Master auto-generates keys and default peer + shareLink
	createBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID:     "wk-1",
		Tag:          "wg-custom",
		Remark:       "WG Main",
		Protocol:     "wireguard",
		Port:         51820,
		TrafficReset: "daily",
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(createBody))
	recCreate := httptest.NewRecorder()
	srv.handleInbounds(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create wireguard status=%d body=%s", recCreate.Code, recCreate.Body.String())
	}
	var created struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(recCreate.Body.Bytes(), &created)
	if created.Inbound.Tag != "wg-custom" || created.Inbound.TrafficReset != "daily" {
		t.Fatalf("unexpected inbound tag/reset: %+v", created.Inbound)
	}
	if created.Inbound.WireguardSettings == nil || created.Inbound.WireguardSettings.SecretKey == "" || len(created.Inbound.WireguardSettings.Peers) == 0 {
		t.Fatalf("expected auto-populated wireguard keys & peer, got %+v", created.Inbound.WireguardSettings)
	}
	if created.Inbound.ShareLink == "" {
		t.Fatalf("expected convenience wireguard shareLink")
	}

	// 3. Reject duplicate tag on same worker
	dupBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "wk-1",
		Tag:      "wg-custom",
		Remark:   "Mixed Dup Tag",
		Protocol: "mixed",
		Port:     1080,
	})
	recDup := httptest.NewRecorder()
	srv.handleInbounds(recDup, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(dupBody)))
	if recDup.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict on duplicate tag, got %d (%s)", recDup.Code, recDup.Body.String())
	}

	// 4. Inbound traffic auto-reset boundary check
	srv.mu.Lock()
	ib := srv.state.Inbounds[created.Inbound.ID]
	ib.Up = 1024
	ib.Down = 2048
	ib.LastTrafficResetAt = time.Now().Add(-48 * time.Hour).UnixMilli()
	srv.runLifecycleTickLocked(time.Now())
	upAfter, downAfter := ib.Up, ib.Down
	srv.mu.Unlock()
	if upAfter != 0 || downAfter != 0 {
		t.Fatalf("expected daily inbound reset to clear up/down, got up=%d down=%d", upAfter, downAfter)
	}

	// 5. REALITY scan invalid target returns 400
	scanBadBody := bytes.NewBufferString(`{"mode":"single","target":""}`)
	recScan := httptest.NewRecorder()
	srv.handleRealityScan(recScan, httptest.NewRequest(http.MethodPost, "/api/v1/xray/reality-scan", scanBadBody))
	if recScan.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty single target, got %d", recScan.Code)
	}
}
