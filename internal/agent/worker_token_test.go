package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPerWorkerTokenAuthAndFallback(t *testing.T) {
	dataDir := t.TempDir()
	const globalTok = "global-shared-worker-token"

	srv, err := NewMasterServer(globalTok, "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	workerMux := http.NewServeMux()
	srv.RegisterWorkerRoutes(workerMux)
	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)

	doWorker := func(method, path, token, body string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		workerMux.ServeHTTP(rec, req)
		return rec
	}
	doPanel := func(method, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		rec := httptest.NewRecorder()
		panelMux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Legacy worker (no per-worker token) registers and heartbeats with global token.
	regLegacy := `{"id":"wk-legacy","name":"Legacy","publicHost":"1.1.1.1","os":"linux","arch":"amd64","version":"1.0"}`
	if rec := doWorker(http.MethodPost, "/api/v1/worker/register", globalTok, regLegacy); rec.Code != http.StatusOK {
		t.Fatalf("legacy register expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	// Another worker also registers with global token.
	regDedicated := `{"id":"wk-ded","name":"Dedicated","publicHost":"2.2.2.2","os":"linux","arch":"amd64","version":"1.0"}`
	if rec := doWorker(http.MethodPost, "/api/v1/worker/register", globalTok, regDedicated); rec.Code != http.StatusOK {
		t.Fatalf("dedicated initial register expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Provision a per-worker token for wk-ded via panel API.
	tokRec := doPanel(http.MethodPost, "/api/v1/workers/wk-ded/token", nil)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/workers/wk-ded/token expected 200, got %d: %s", tokRec.Code, tokRec.Body.String())
	}
	var tokResp struct {
		Success  bool   `json:"success"`
		Token    string `json:"token"`
		HasToken bool   `json:"hasToken"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &tokResp); err != nil {
		t.Fatalf("decode token resp: %v", err)
	}
	if !tokResp.Success || !tokResp.HasToken || len(tokResp.Token) != 64 {
		t.Fatalf("unexpected token response: %+v", tokResp)
	}
	dedTok := tokResp.Token

	// 3. wk-ded must now authenticate with dedTok; global token is rejected for wk-ded!
	hbDed := `{"id":"wk-ded","appliedVersion":0}`
	if rec := doWorker(http.MethodPost, "/api/v1/worker/heartbeat", globalTok, hbDed); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected global token rejected for wk-ded once per-worker token is set, got %d", rec.Code)
	}
	if rec := doWorker(http.MethodPost, "/api/v1/worker/heartbeat", dedTok, hbDed); rec.Code != http.StatusOK {
		t.Fatalf("expected per-worker token accepted for wk-ded, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. wk-legacy still works with globalTok, and cannot use wk-ded's token!
	hbLegacy := `{"id":"wk-legacy","appliedVersion":0}`
	if rec := doWorker(http.MethodPost, "/api/v1/worker/heartbeat", globalTok, hbLegacy); rec.Code != http.StatusOK {
		t.Fatalf("expected global token still accepted for wk-legacy, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doWorker(http.MethodPost, "/api/v1/worker/heartbeat", dedTok, hbLegacy); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected wk-ded token rejected for wk-legacy, got %d", rec.Code)
	}

	// 5. gh-proxy rejects invalid tokens and respects X-MiHub-Worker-ID when provided.
	if rec := doWorker(http.MethodGet, "/api/v1/worker/gh-proxy/?url=https://example.com/bad", dedTok, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("expected dedTok authenticated on gh-proxy (reach allowlist 403), got %d", rec.Code)
	}
	if rec := doWorker(http.MethodGet, "/api/v1/worker/gh-proxy/?url=https://example.com/bad", globalTok, "", "X-MiHub-Worker-ID", "wk-ded"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected globalTok rejected for wk-ded on gh-proxy, got %d", rec.Code)
	}

	// 6. Workers list and state export redact per-worker Token while reporting hasToken.
	listRec := doPanel(http.MethodGet, "/api/v1/workers", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/workers: %d", listRec.Code)
	}
	if strings.Contains(listRec.Body.String(), dedTok) {
		t.Fatalf("expected per-worker token redacted from /api/v1/workers")
	}
	expRec := doPanel(http.MethodGet, "/api/v1/state/export", nil)
	if expRec.Code != http.StatusOK || strings.Contains(expRec.Body.String(), dedTok) {
		t.Fatalf("expected per-worker token redacted from /api/v1/state/export (code=%d)", expRec.Code)
	}

	// 7. Persistence across MasterServer restart.
	_ = srv.Close()
	srv2, err := NewMasterServer(globalTok, "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer reload: %v", err)
	}
	defer srv2.Close()

	workerMux2 := http.NewServeMux()
	srv2.RegisterWorkerRoutes(workerMux2)
	reqReload := httptest.NewRequest(http.MethodPost, "/api/v1/worker/heartbeat", strings.NewReader(hbDed))
	reqReload.Header.Set("Authorization", "Bearer "+dedTok)
	recReload := httptest.NewRecorder()
	workerMux2.ServeHTTP(recReload, reqReload)
	if recReload.Code != http.StatusOK {
		t.Fatalf("expected per-worker token persisted across restart, got %d", recReload.Code)
	}

	// 8. DELETE /api/v1/workers/wk-ded/token restores fallback to globalTok.
	panelMux2 := http.NewServeMux()
	srv2.registerPanelHandlers(panelMux2, nil)
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/workers/wk-ded/token", nil)
	delRec := httptest.NewRecorder()
	panelMux2.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE token expected 200, got %d", delRec.Code)
	}
	reqFallback := httptest.NewRequest(http.MethodPost, "/api/v1/worker/heartbeat", strings.NewReader(hbDed))
	reqFallback.Header.Set("Authorization", "Bearer "+globalTok)
	recFallback := httptest.NewRecorder()
	workerMux2.ServeHTTP(recFallback, reqFallback)
	if recFallback.Code != http.StatusOK {
		t.Fatalf("expected global token fallback after DELETE token, got %d", recFallback.Code)
	}
}
