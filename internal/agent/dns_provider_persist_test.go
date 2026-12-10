package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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

	// Force an initial save so s.agentNodesSynced becomes true (reproducing the silent-drop condition).
	srv.mu.Lock()
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}
	if !srv.agentNodesSynced {
		srv.mu.Unlock()
		t.Fatalf("expected agentNodesSynced=true after initial save")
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

	// 2. Clearing Cloudflare config must NOT delete the default DNSPod provider.
	clearReq := httptest.NewRequest(http.MethodPost, "/api/v1/cloudflare/config", bytes.NewBufferString(`{"clear":true}`))
	clearRec := httptest.NewRecorder()
	srv.handleCloudflareConfig(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear cloudflare status=%d body=%s", clearRec.Code, clearRec.Body.String())
	}

	srv.mu.RLock()
	dp := srv.state.DNSProviders["dp-default"]
	srv.mu.RUnlock()
	if dp == nil || dp.Config.APIToken != "999,dnspod-secret" {
		t.Fatalf("expected default DNSPod provider to remain intact after cloudflare clear, got %+v", dp)
	}

	// 3. Saving a Cloudflare token must create a Cloudflare provider without overwriting DNSPod.
	saveReq := httptest.NewRequest(http.MethodPost, "/api/v1/cloudflare/config", bytes.NewBufferString(`{"token":"cf-real-token"}`))
	saveRec := httptest.NewRecorder()
	srv.handleCloudflareConfig(saveRec, saveReq)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save cloudflare status=%d body=%s", saveRec.Code, saveRec.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(saveRec.Body.Bytes(), &resp)
	if resp["hasToken"] != true {
		t.Fatalf("expected hasToken=true, got %+v", resp)
	}

	srv.mu.RLock()
	dpAfter := srv.state.DNSProviders["dp-default"]
	cfAfter := srv.state.DNSProviders[legacyCloudflareProviderID]
	srv.mu.RUnlock()
	if dpAfter == nil || dpAfter.Type != dnsProviderTypeDNSPod || dpAfter.Config.APIToken != "999,dnspod-secret" {
		t.Fatalf("DNSPod provider was corrupted by cloudflare save: %+v", dpAfter)
	}
	if cfAfter == nil || cfAfter.Type != dnsProviderTypeCloudflare || cfAfter.Config.APIToken != "cf-real-token" {
		t.Fatalf("expected separate Cloudflare provider record, got %+v", cfAfter)
	}
}
