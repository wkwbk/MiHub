package agent

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func generateBatch2TestCertPEM(t *testing.T, domain string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2026),
		Subject:      pkix.Name{CommonName: domain},
		DNSNames:     []string{domain},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(60 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
}

func TestDNSUpsertAndWorkerPublicHostOverridePersistence(t *testing.T) {
	var createdCount, updatedCount atomic.Int32
	existingRecordID := ""
	currentContent := ""
	const cfToken = "cf-test-token-upsert-123"

	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+cfToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify":
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"tok1","status":"active"}}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/zones/z1/dns_records"):
			if existingRecordID == "" {
				_, _ = w.Write([]byte(`{"success":true,"result":[],"result_info":{"total_pages":1}}`))
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"result": []map[string]any{
						{
							"id":      existingRecordID,
							"type":    "A",
							"name":    "us1.example.com",
							"content": currentContent,
							"ttl":     1,
							"proxied": false,
						},
					},
					"result_info": map[string]any{"total_pages": 1},
				})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z1/dns_records":
			createdCount.Add(1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			existingRecordID = "rec-created-1"
			currentContent, _ = body["content"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"id":      existingRecordID,
					"type":    body["type"],
					"name":    body["name"],
					"content": currentContent,
					"ttl":     1,
					"proxied": false,
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/zones/z1/dns_records/rec-created-1":
			updatedCount.Add(1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			currentContent, _ = body["content"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"id":      existingRecordID,
					"type":    body["type"],
					"name":    body["name"],
					"content": currentContent,
					"ttl":     1,
					"proxied": false,
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer cfSrv.Close()

	srv, err := NewMasterServer("wk-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.cfBaseURL = cfSrv.URL

	cfgRec := httptest.NewRecorder()
	srv.handleDNSProviders(cfgRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Cloudflare","type":"cloudflare","apiToken":"`+cfToken+`","isDefault":true}`)))
	if cfgRec.Code != http.StatusCreated {
		t.Fatalf("save CF config failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-us1",
		Name:       "US-Edge-1",
		PublicHost: "198.51.100.10",
	})

	// 1. First upsert creates record and updates wk.PublicHost + PublicHostOverride.
	upsertBody1 := `{"type":"A","name":"us1.example.com","content":"198.51.100.10","ttl":1,"proxied":false,"workerId":"wk-us1","syncWorkerPublicHost":true}`
	rec1 := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(rec1, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z1/dns/upsert", strings.NewReader(upsertBody1)))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first upsert failed: %d %s", rec1.Code, rec1.Body.String())
	}
	var resp1 struct {
		Action        string `json:"action"`
		WorkerUpdated bool   `json:"workerUpdated"`
		PublicHost    string `json:"publicHost"`
	}
	_ = json.Unmarshal(rec1.Body.Bytes(), &resp1)
	if resp1.Action != "created" || !resp1.WorkerUpdated || resp1.PublicHost != "us1.example.com" || createdCount.Load() != 1 {
		t.Fatalf("unexpected first upsert result: %+v created=%d", resp1, createdCount.Load())
	}

	// 2. Pull worker reconnect with raw IP must NOT overwrite overridden domain publicHost, while keeping ReportedPublicHost.
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-us1",
		Name:       "US-Edge-1",
		PublicHost: "198.51.100.22",
	})
	srv.mu.RLock()
	wk := srv.state.Workers["wk-us1"]
	pubHost := wk.PublicHost
	repHost := wk.ReportedPublicHost
	ov := wk.PublicHostOverride
	srv.mu.RUnlock()
	if pubHost != "us1.example.com" || repHost != "198.51.100.22" || !ov {
		t.Fatalf("unexpected worker host override state: public=%q reported=%q override=%v", pubHost, repHost, ov)
	}

	// 3. Second upsert with new IP updates existing record instead of failing duplicate.
	upsertBody2 := `{"type":"A","name":"us1.example.com","content":"198.51.100.22","ttl":1,"proxied":false,"workerId":"wk-us1","syncWorkerPublicHost":true}`
	rec2 := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(rec2, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z1/dns/upsert", strings.NewReader(upsertBody2)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("second upsert failed: %d %s", rec2.Code, rec2.Body.String())
	}
	var resp2 struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp2)
	if resp2.Action != "updated" || updatedCount.Load() != 1 || createdCount.Load() != 1 {
		t.Fatalf("expected updated action without extra create: %+v created=%d updated=%d", resp2, createdCount.Load(), updatedCount.Load())
	}
}

func TestManagedCertAutoSyncPolicyAndDeleteGuard(t *testing.T) {
	srv, err := NewMasterServer("wk-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	certPEM, keyPEM := generateBatch2TestCertPEM(t, "*.auto.example.com")
	upBody, _ := json.Marshal(map[string]any{
		"domain":             "*.auto.example.com",
		"certPem":            certPEM,
		"keyPem":             keyPEM,
		"autoSyncNewWorkers": true,
	})
	upRec := httptest.NewRecorder()
	srv.handleMasterCertUpload(upRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs/upload", bytes.NewReader(upBody)))
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", upRec.Code, upRec.Body.String())
	}

	// New worker registers -> automatically receives queued sync_cert command.
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-fresh",
		Name:       "Fresh-Node",
		PublicHost: "203.0.113.5",
	})
	srv.mu.Lock()
	cmds, hadSync := srv.drainWorkerCommandsLocked("wk-fresh")
	srv.mu.Unlock()
	if !hadSync || len(cmds) != 1 || cmds[0].Action != "sync_cert" || cmds[0].Domain != "*.auto.example.com" {
		t.Fatalf("expected auto sync_cert queued for new worker, got hadSync=%v cmds=%+v", hadSync, cmds)
	}

	// Toggle autoSyncNewWorkers off via PATCH /api/v1/certs/:domain.
	patchRec := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(patchRec, httptest.NewRequest(http.MethodPatch, "/api/v1/certs/*.auto.example.com", strings.NewReader(`{"autoSyncNewWorkers":false}`)))
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch cert failed: %d %s", patchRec.Code, patchRec.Body.String())
	}
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-second",
		Name:       "Second-Node",
		PublicHost: "203.0.113.6",
	})
	srv.mu.Lock()
	cmds2, hadSync2 := srv.drainWorkerCommandsLocked("wk-second")
	srv.mu.Unlock()
	if hadSync2 || len(cmds2) != 0 {
		t.Fatalf("expected no auto sync after PATCH disable, got hadSync=%v cmds=%+v", hadSync2, cmds2)
	}

	// Panel TLS delete guard: blocks with 409 when active, allows once unused.
	var inUse atomic.Bool
	inUse.Store(true)
	srv.SetPanelTLSUsageChecker(func(certFile, keyFile string) (bool, string) {
		if inUse.Load() && strings.Contains(certFile, "_wildcard.auto.example.com") {
			return true, "当前运行中"
		}
		return false, ""
	})
	certsList := srv.listManagedCerts()
	if len(certsList) != 1 || !certsList[0].UsedByPanelTLS {
		t.Fatalf("expected UsedByPanelTLS=true in listManagedCerts, got %+v", certsList)
	}
	delConflict := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(delConflict, httptest.NewRequest(http.MethodDelete, "/api/v1/certs/*.auto.example.com", nil))
	if delConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict when in use by Panel TLS, got %d %s", delConflict.Code, delConflict.Body.String())
	}

	inUse.Store(false)
	delOK := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(delOK, httptest.NewRequest(http.MethodDelete, "/api/v1/certs/*.auto.example.com", nil))
	if delOK.Code != http.StatusOK {
		t.Fatalf("expected 200 after Panel TLS guard cleared, got %d %s", delOK.Code, delOK.Body.String())
	}
}

func TestInboundManagedCertDirectSelectAndWSSyncCertOrdering(t *testing.T) {
	srv, err := NewMasterServer("wk-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	certPEM, keyPEM := generateBatch2TestCertPEM(t, "*.edge.example.com")
	upBody, _ := json.Marshal(map[string]any{
		"domain":  "*.edge.example.com",
		"certPem": certPEM,
		"keyPem":  keyPEM,
	})
	upRec := httptest.NewRecorder()
	srv.handleMasterCertUpload(upRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs/upload", bytes.NewReader(upBody)))
	if upRec.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d", upRec.Code)
	}

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-ws-order",
		Name:       "WS-Order-Node",
		PublicHost: "node1.edge.example.com",
	})
	// Simulate worker already has a custom certs dir reported.
	srv.mu.Lock()
	srv.state.Workers["wk-ws-order"].Certs = []protocol.CertInfo{
		{Domain: "other.example.com", CertFile: filepath.Join("/etc/mihub-worker/certs", "other.example.com", "fullchain.pem")},
	}
	srv.mu.Unlock()

	createBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID:          "wk-ws-order",
		Core:              "xray",
		Protocol:          "vless",
		Remark:            "TLS-Direct-Select",
		Port:              24443,
		Enabled:           boolPtr(true),
		ManagedCertDomain: "*.edge.example.com",
		StreamSettings: &protocol.StreamSettings{
			Network: "ws",
		},
	})
	ibRec := httptest.NewRecorder()
	srv.handleInbounds(ibRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(createBody)))
	if ibRec.Code != http.StatusCreated {
		t.Fatalf("create inbound with managedCertDomain failed: %d %s", ibRec.Code, ibRec.Body.String())
	}
	var created struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(ibRec.Body.Bytes(), &created)
	if created.Inbound.StreamSettings.Security != "tls" ||
		created.Inbound.StreamSettings.TLSSettings == nil ||
		!strings.Contains(created.Inbound.StreamSettings.TLSSettings.CertFile, filepath.Join("_wildcard.edge.example.com", "fullchain.pem")) ||
		created.Inbound.StreamSettings.TLSSettings.ServerName != "node.edge.example.com" ||
		created.Inbound.StreamSettings.TLSSettings.AllowInsecure {
		t.Fatalf("unexpected inbound TLS config from managedCertDomain: %+v", created.Inbound.StreamSettings)
	}

	// Connect real WebSocket worker to Master WS endpoint and assert sync_cert arrives BEFORE config_push.
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.handleWorkerWS(w, r)
	}))
	defer wsSrv.Close()
	wsURL, _ := protocol.HTTPToWSURL(wsSrv.URL, "/api/v1/worker/ws", true)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer wk-tok"}},
	})
	if err != nil {
		t.Fatalf("websocket dial failed: %v", err)
	}
	defer conn.CloseNow()

	_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-ws-order",
		Name:       "WS-Order-Node",
		PublicHost: "node1.edge.example.com",
	})
	ack, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || ack.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ack, err)
	}

	msg1, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil {
		t.Fatalf("read first push msg: %v", err)
	}
	if msg1.Type != protocol.WSMsgCommand {
		t.Fatalf("expected sync_cert WSMsgCommand BEFORE config_push, got %s", msg1.Type)
	}
	var cmd protocol.WorkerCommand
	_ = json.Unmarshal(msg1.Payload, &cmd)
	if cmd.Action != "sync_cert" || cmd.Domain != "*.edge.example.com" {
		t.Fatalf("expected sync_cert for *.edge.example.com first, got %+v", cmd)
	}
	msg2, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil {
		t.Fatalf("read second push msg: %v", err)
	}
	if msg2.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected WSMsgConfigPush right after sync_cert, got %s", msg2.Type)
	}
}

func TestCertKeyTypeValidationAndWorkerCommandQueueing(t *testing.T) {
	srv, err := NewMasterServer("wk-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-kt-1",
		Name:       "KeyType-Worker",
		PublicHost: "203.0.113.20",
	})

	// 1. POST /api/v1/certs rejects unsupported keyType with 400.
	badMasterBody, _ := json.Marshal(map[string]any{
		"domain":  "bad.example.com",
		"keyType": "rsa4096",
	})
	badMasterRec := httptest.NewRecorder()
	srv.handleMasterCerts(badMasterRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs", bytes.NewReader(badMasterBody)))
	if badMasterRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported master cert keyType, got %d %s", badMasterRec.Code, badMasterRec.Body.String())
	}

	// 2. POST /api/v1/workers/:id/certs/issue rejects unsupported keyType with 400.
	badWorkerBody, _ := json.Marshal(map[string]any{
		"domain":  "bad.example.com",
		"keyType": "ed25519",
	})
	badWorkerRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(badWorkerRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/wk-kt-1/certs/issue", bytes.NewReader(badWorkerBody)))
	if badWorkerRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported worker cert keyType, got %d %s", badWorkerRec.Code, badWorkerRec.Body.String())
	}

	// 3. POST /api/v1/workers/:id/certs/issue defaults empty keyType to ecdsa256 and forwards ecdsa384.
	defaultBody, _ := json.Marshal(map[string]any{
		"domain": "default.example.com",
	})
	defaultRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(defaultRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/wk-kt-1/certs/issue", bytes.NewReader(defaultBody)))
	if defaultRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for default worker cert issue, got %d %s", defaultRec.Code, defaultRec.Body.String())
	}

	ec384Body, _ := json.Marshal(map[string]any{
		"domain":  "p384.example.com",
		"email":   "ops@example.com",
		"keyType": "ecdsa384",
	})
	ec384Rec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(ec384Rec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/wk-kt-1/certs/issue", bytes.NewReader(ec384Body)))
	if ec384Rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for ecdsa384 worker cert issue, got %d %s", ec384Rec.Code, ec384Rec.Body.String())
	}

	srv.mu.Lock()
	cmds, hadSync := srv.drainWorkerCommandsLocked("wk-kt-1")
	srv.mu.Unlock()
	if hadSync || len(cmds) != 2 {
		t.Fatalf("expected 2 queued issue_cert commands without sync_cert, got hadSync=%v cmds=%+v", hadSync, cmds)
	}
	if cmds[0].Action != "issue_cert" || cmds[0].Domain != "default.example.com" || cmds[0].KeyType != "ecdsa256" {
		t.Fatalf("unexpected first queued command: %+v", cmds[0])
	}
	if cmds[1].Action != "issue_cert" || cmds[1].Domain != "p384.example.com" || cmds[1].KeyType != "ecdsa384" {
		t.Fatalf("unexpected second queued command: %+v", cmds[1])
	}
}
