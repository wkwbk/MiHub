package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestP2MasterInboundProtocolsScanAndAutoReset(t *testing.T) {
	srv, err := NewMasterServer("wk-tk", "", t.TempDir())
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
	testSetWorkerOnline(t, srv, "wk-1", true)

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

	// 6. REALITY scan discover mode excludes Cloudflare and Cloudflare-hosted targets
	scanCFBody := bytes.NewBufferString(`{"mode":"discover","targets":["www.cloudflare.com:443","104.16.132.229:443"]}`)
	recScanCF := httptest.NewRecorder()
	srv.handleRealityScan(recScanCF, httptest.NewRequest(http.MethodPost, "/api/v1/xray/reality-scan", scanCFBody))
	if recScanCF.Code != http.StatusOK {
		t.Fatalf("expected 200 for discover scan, got %d (%s)", recScanCF.Code, recScanCF.Body.String())
	}
	var scanCFResp struct {
		Success            bool                         `json:"success"`
		Results            []protocol.RealityScanResult `json:"results"`
		FilteredCloudflare int                          `json:"filteredCloudflare"`
	}
	if err := json.Unmarshal(recScanCF.Body.Bytes(), &scanCFResp); err != nil {
		t.Fatalf("unmarshal reality scan response: %v", err)
	}
	if !scanCFResp.Success || len(scanCFResp.Results) != 0 || scanCFResp.FilteredCloudflare != 2 {
		t.Fatalf("expected 0 results and filteredCloudflare=2, got %+v", scanCFResp)
	}

	// 7. REALITY scan ignores client-supplied allowPrivate and still blocks loopback targets
	scanPrivBody := bytes.NewBufferString(`{"mode":"single","target":"127.0.0.1:443","allowPrivate":true}`)
	recScanPriv := httptest.NewRecorder()
	srv.handleRealityScan(recScanPriv, httptest.NewRequest(http.MethodPost, "/api/v1/xray/reality-scan", scanPrivBody))
	if recScanPriv.Code != http.StatusOK {
		t.Fatalf("expected 200 with blocked result for loopback reality scan, got %d (%s)", recScanPriv.Code, recScanPriv.Body.String())
	}
	var scanPrivResp struct {
		Result protocol.RealityScanResult `json:"result"`
	}
	if err := json.Unmarshal(recScanPriv.Body.Bytes(), &scanPrivResp); err != nil {
		t.Fatalf("unmarshal private scan resp: %v", err)
	}
	if !scanPrivResp.Result.PrivateTarget || scanPrivResp.Result.Feasible {
		t.Fatalf("expected client allowPrivate=true to be ignored and target blocked as private, got %+v", scanPrivResp.Result)
	}
}

func TestImportStatePreservesAliyunCredentialsAndSanitizesPortHopping(t *testing.T) {
	srv, err := NewMasterServer("wk-tk", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	srv.mu.Lock()
	srv.state.DNSProviders["ali-1"] = &dnsProviderRecord{
		ID:   "ali-1",
		Name: "Aliyun Prod",
		Type: dnsProviderTypeAliyun,
		Config: dnsProviderConfig{
			AccessKeyID:     "LTAI5tSecretKeyID",
			AccessKeySecret: "AliyunSuperSecret",
		},
	}
	srv.mu.Unlock()

	if _, err := srv.ImportStateSnapshot(map[string]any{
		"state": map[string]any{
			"workers": map[string]any{
				"wk-1": map[string]any{
					"id":         "wk-1",
					"name":       "Edge-1",
					"publicHost": "198.51.100.1",
				},
			},
			"inbounds": map[string]any{
				"ib-hy2": map[string]any{
					"id":       "ib-hy2",
					"workerId": "wk-1",
					"protocol": "hysteria2",
					"port":     8443,
					"enabled":  true,
					"hysteria2Settings": map[string]any{
						"portHopping": "20000-30000\nflush ruleset",
					},
				},
			},
			"dnsProviders": map[string]any{
				"ali-1": map[string]any{
					"id":     "ali-1",
					"name":   "Aliyun Prod Renamed",
					"type":   "aliyun",
					"config": map[string]any{},
				},
			},
		},
	}); err != nil {
		t.Fatalf("ImportStateSnapshot: %v", err)
	}

	srv.mu.RLock()
	ali := srv.state.DNSProviders["ali-1"]
	ib := srv.state.Inbounds["ib-hy2"]
	srv.mu.RUnlock()

	if ali == nil || ali.Config.AccessKeyID != "LTAI5tSecretKeyID" || ali.Config.AccessKeySecret != "AliyunSuperSecret" {
		t.Fatalf("expected Aliyun credentials preserved on sanitized import, got %+v", ali)
	}
	if ib == nil || ib.Hysteria2Settings == nil || ib.Hysteria2Settings.PortHopping != "" {
		t.Fatalf("expected malformed/injected portHopping cleared on import, got %+v", ib)
	}
}
