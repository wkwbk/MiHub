package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/db"
)

func TestNonCloudflareDNSProviderPersistsAfterNodesSynced(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(context.Background(), db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	srv, err := NewMasterServerWithDB(database, "test-token", "", dir)
	if err != nil {
		t.Fatalf("new master: %v", err)
	}
	defer srv.Close()

	// Force an initial save before adding a non-Cloudflare DNS provider.
	srv.mu.Lock()
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	// Add a DNSPod provider and persist via saveStateLocked (without modifying Cloudflare KV).
	srv.mu.Lock()
	srv.state.DNSProviders["dp-1"] = &dnsProviderRecord{
		ID:        "dp-1",
		Name:      "My DNSPod",
		Type:      dnsProviderTypeDNSPod,
		Config:    dnsProviderConfig{APIToken: "12345,secret-dp-token"},
		IsDefault: true,
	}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked after adding dnspod: %v", err)
	}
	srv.mu.Unlock()

	// Reload from SQLite in a fresh MasterServer and confirm dp-1 persisted.
	reloaded, err := NewMasterServerWithDB(database, "test-token", "", dir)
	if err != nil {
		t.Fatalf("reload master: %v", err)
	}
	defer reloaded.Close()

	reloaded.mu.RLock()
	rec := reloaded.state.DNSProviders["dp-1"]
	reloaded.mu.RUnlock()
	if rec == nil {
		t.Fatalf("expected DNSPod provider dp-1 to persist to SQLite after agentNodesSynced=true")
	}
	if rec.Type != dnsProviderTypeDNSPod || rec.Config.APIToken != "12345,secret-dp-token" {
		t.Fatalf("unexpected reloaded DNSPod record: %+v", rec)
	}
}

func TestCloudflareConfigDoesNotLeakOrCorruptNonCloudflareDefaultProvider(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(context.Background(), db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	cfMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"result":{"id":"tok-1","status":"active"}}`))
	}))
	defer cfMock.Close()

	srv, err := NewMasterServerWithDB(database, "test-token", "", dir)
	if err != nil {
		t.Fatalf("new master: %v", err)
	}
	defer srv.Close()
	srv.cfBaseURL = cfMock.URL

	// Seed a default DNSPod provider only.
	srv.mu.Lock()
	srv.state.DNSProviders["dp-default"] = &dnsProviderRecord{
		ID:        "dp-default",
		Name:      "Default DNSPod",
		Type:      dnsProviderTypeDNSPod,
		Config:    dnsProviderConfig{APIToken: "999,dnspod-secret"},
		IsDefault: true,
	}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	// 1. resolveCloudflareTokenLocked must NOT return DNSPod token.
	if _, _, tok, _, rErr := srv.resolveCloudflareTokenLocked("", true); rErr == nil || tok != "" {
		srv.mu.Unlock()
		t.Fatalf("expected no Cloudflare token when only DNSPod exists, got tok=%q err=%v", tok, rErr)
	}
	srv.mu.Unlock()

	// 2. Saving a Cloudflare provider via /api/v1/dns-providers must create a separate record without overwriting DNSPod.
	saveReq := httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", bytes.NewBufferString(`{"name":"Cloudflare","type":"cloudflare","apiToken":"cf-real-token"}`))
	saveRec := httptest.NewRecorder()
	srv.handleDNSProviders(saveRec, saveReq)
	if saveRec.Code != http.StatusCreated {
		t.Fatalf("save cloudflare status=%d body=%s", saveRec.Code, saveRec.Body.String())
	}
	var resp struct {
		Provider struct {
			ID       string `json:"id"`
			HasToken bool   `json:"hasToken"`
		} `json:"provider"`
	}
	_ = json.Unmarshal(saveRec.Body.Bytes(), &resp)
	if !resp.Provider.HasToken || resp.Provider.ID == "" {
		t.Fatalf("expected provider id and hasToken=true, got %+v (%s)", resp, saveRec.Body.String())
	}

	srv.mu.RLock()
	dpAfter := srv.state.DNSProviders["dp-default"]
	cfAfter := srv.state.DNSProviders[resp.Provider.ID]
	srv.mu.RUnlock()
	if dpAfter == nil || dpAfter.Type != dnsProviderTypeDNSPod || dpAfter.Config.APIToken != "999,dnspod-secret" {
		t.Fatalf("DNSPod provider was corrupted by cloudflare save: %+v", dpAfter)
	}
	if cfAfter == nil || cfAfter.Type != dnsProviderTypeCloudflare || cfAfter.Config.APIToken != "cf-real-token" {
		t.Fatalf("expected separate Cloudflare provider record, got %+v", cfAfter)
	}

	// 3. Deleting the Cloudflare provider must NOT affect the default DNSPod provider.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/dns-providers/"+resp.Provider.ID, nil)
	delRec := httptest.NewRecorder()
	srv.handleDNSProviderSubroutes(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete cloudflare status=%d body=%s", delRec.Code, delRec.Body.String())
	}

	srv.mu.RLock()
	dpFinal := srv.state.DNSProviders["dp-default"]
	cfDeleted := srv.state.DNSProviders[resp.Provider.ID]
	srv.mu.RUnlock()
	if dpFinal == nil || dpFinal.Config.APIToken != "999,dnspod-secret" {
		t.Fatalf("expected default DNSPod provider to remain intact after cloudflare delete, got %+v", dpFinal)
	}
	if cfDeleted != nil {
		t.Fatalf("expected Cloudflare provider to be deleted, still present: %+v", cfDeleted)
	}
}

func TestDNSProviderUpdatePersistsWhenOtherTableDirtyAndDeleteDetachesDDNS(t *testing.T) {
	dpMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":{"code":"1","message":"ok"},"domains":[]}`))
	}))
	defer dpMock.Close()

	dir := t.TempDir()
	database, err := db.Open(context.Background(), db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	srv, err := NewMasterServerWithDB(database, "test-token", "", dir)
	if err != nil {
		t.Fatalf("new master: %v", err)
	}
	defer srv.Close()
	srv.dnspodBaseURL = dpMock.URL

	srv.mu.Lock()
	srv.state.DNSProviders["dp-1"] = &dnsProviderRecord{
		ID:        "dp-1",
		Name:      "Initial DP",
		Type:      dnsProviderTypeDNSPod,
		Config:    dnsProviderConfig{APIToken: "100,init-secret"},
		IsDefault: true,
	}
	srv.state.DNSProviders["cf-2"] = &dnsProviderRecord{
		ID:        "cf-2",
		Name:      "Secondary CF",
		Type:      dnsProviderTypeCloudflare,
		Config:    dnsProviderConfig{APIToken: "cf-secondary"},
		IsDefault: false,
	}
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:         "wk-1",
		Name:       "Node1",
		PublicHost: "1.2.3.4",
		DDNS: &protocol.WorkerDDNSConfig{
			Enabled:    true,
			ProviderID: "dp-1",
			ZoneID:     "example.org",
			RecordName: "n1.example.org",
			TTL:        600,
		},
	}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}
	// Mark an unrelated table dirty to verify PUT marks tableDNSProviders explicitly.
	srv.markDirtyTablesLocked(tableManagedCerts)
	// Also verify resolveCloudflareTokenLocked rejects when default provider is non-Cloudflare.
	if _, _, tok, status, rErr := srv.resolveCloudflareTokenLocked("", true); rErr == nil || status != http.StatusBadRequest || tok != "" {
		srv.mu.Unlock()
		t.Fatalf("expected 400 when default provider is DNSPod even with secondary CF, got status=%d tok=%q err=%v", status, tok, rErr)
	}
	srv.mu.Unlock()

	updReq := httptest.NewRequest(http.MethodPut, "/api/v1/dns-providers/dp-1", strings.NewReader(`{"name":"Updated DP","apiToken":"100,updated-secret"}`))
	updRec := httptest.NewRecorder()
	srv.handleDNSProviderSubroutes(updRec, updReq)
	if updRec.Code != http.StatusOK {
		t.Fatalf("PUT dns provider failed: %d %s", updRec.Code, updRec.Body.String())
	}

	reloaded1, err := NewMasterServerWithDB(database, "test-token", "", dir)
	if err != nil {
		t.Fatalf("reload after PUT: %v", err)
	}
	reloaded1.mu.RLock()
	dpReloaded := reloaded1.state.DNSProviders["dp-1"]
	reloaded1.mu.RUnlock()
	if dpReloaded == nil || dpReloaded.Name != "Updated DP" || dpReloaded.Config.APIToken != "100,updated-secret" {
		_ = reloaded1.Close()
		t.Fatalf("expected PUT update to persist to SQLite despite other dirty table, got %+v", dpReloaded)
	}

	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/dns-providers/dp-1", nil)
	delRec := httptest.NewRecorder()
	reloaded1.handleDNSProviderSubroutes(delRec, delReq)
	if delRec.Code != http.StatusOK || !strings.Contains(delRec.Body.String(), `"detachedDdnsWorkers":1`) {
		_ = reloaded1.Close()
		t.Fatalf("expected detachedDdnsWorkers=1 on delete, got %d %s", delRec.Code, delRec.Body.String())
	}
	_ = reloaded1.Close()

	reloaded2, err := NewMasterServerWithDB(database, "test-token", "", dir)
	if err != nil {
		t.Fatalf("reload after DELETE: %v", err)
	}
	defer reloaded2.Close()
	reloaded2.mu.RLock()
	wkAfter := reloaded2.state.Workers["wk-1"]
	reloaded2.mu.RUnlock()
	if wkAfter == nil || wkAfter.DDNS == nil || wkAfter.DDNS.Enabled || wkAfter.DDNS.ProviderID != "" || wkAfter.DDNS.ZoneID != "" || wkAfter.DDNS.LastError == "" {
		t.Fatalf("expected DDNS to be disabled and detached after provider deletion, got %+v", wkAfter)
	}
}
