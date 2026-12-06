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

func TestPerWorkerTokenAuthAndFallbackOverWS(t *testing.T) {
	dataDir := t.TempDir()
	const globalTok = "global-shared-worker-token"

	srv, err := NewMasterServer(globalTok, "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	workerMux := http.NewServeMux()
	srv.RegisterWorkerRoutes(workerMux)
	workerHTTP := httptest.NewServer(workerMux)
	defer workerHTTP.Close()

	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)

	doWorkerHTTP := func(method, path, token string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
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
	connectWS := func(baseURL, token, headerID string, reg protocol.WorkerRegisterRequest) (*httptest.ResponseRecorder, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		conn, resp, err := dialTestWorkerWS(ctx, baseURL, token, headerID)
		if err != nil {
			if resp != nil {
				rec := httptest.NewRecorder()
				rec.Code = resp.StatusCode
				return rec, err
			}
			return nil, err
		}
		defer conn.CloseNow()
		if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, reg); err != nil {
			return nil, err
		}
		for {
			env, err := protocol.ReadWSMessage(ctx, conn)
			if err != nil {
				return nil, err
			}
			if env.Type == protocol.WSMsgRegisterAck {
				var ack protocol.WorkerRegisterAck
				if err := json.Unmarshal(env.Payload, &ack); err != nil || !ack.OK {
					return nil, context.Canceled
				}
				return &httptest.ResponseRecorder{Code: http.StatusOK}, nil
			}
		}
	}

	// 1. Legacy worker and dedicated-to-be worker register over WS with global token.
	if _, err := connectWS(workerHTTP.URL, globalTok, "", protocol.WorkerRegisterRequest{
		ID: "wk-legacy", Name: "Legacy", PublicHost: "1.1.1.1", OS: "linux", Arch: "amd64", Version: "1.0",
	}); err != nil {
		t.Fatalf("legacy WS register failed: %v", err)
	}
	if _, err := connectWS(workerHTTP.URL, globalTok, "", protocol.WorkerRegisterRequest{
		ID: "wk-ded", Name: "Dedicated", PublicHost: "2.2.2.2", OS: "linux", Arch: "amd64", Version: "1.0",
	}); err != nil {
		t.Fatalf("dedicated initial WS register failed: %v", err)
	}

	// 2. Keep an active WS connection open on wk-ded with globalTok BEFORE token provisioning.
	liveCtx, liveCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer liveCancel()
	liveConn, _, err := dialTestWorkerWS(liveCtx, workerHTTP.URL, globalTok, "wk-ded")
	if err != nil {
		t.Fatalf("dial liveConn failed: %v", err)
	}
	defer liveConn.CloseNow()
	if err := protocol.WriteWSMessage(liveCtx, liveConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID: "wk-ded", Name: "Dedicated", PublicHost: "2.2.2.2", OS: "linux", Arch: "amd64", Version: "1.0",
	}); err != nil {
		t.Fatalf("send live register: %v", err)
	}
	if env, err := protocol.ReadWSMessage(liveCtx, liveConn); err != nil || env.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected live register_ack, got %+v err=%v", env, err)
	}

	// 3. Provision a per-worker token for wk-ded via panel API -> kicks existing WS session immediately.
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

	// Old live session must be closed after token rotation (drain any queued config_push frame first).
	kicked := false
	for !kicked {
		env, err := protocol.ReadWSMessage(liveCtx, liveConn)
		if err != nil {
			kicked = true
			break
		}
		if env.Type != protocol.WSMsgConfigPush {
			t.Fatalf("unexpected non-config_push frame before kick: %+v", env)
		}
	}

	// 4. wk-ded rejects globalTok (with X-MiHub-Worker-ID header AND even if header omitted to prevent impersonation!).
	if rec, err := connectWS(workerHTTP.URL, globalTok, "wk-ded", protocol.WorkerRegisterRequest{ID: "wk-ded"}); err == nil || (rec != nil && rec.Code != http.StatusUnauthorized) {
		t.Fatalf("expected 401 when dialing wk-ded with global token, got rec=%v err=%v", rec, err)
	}
	if _, err := connectWS(workerHTTP.URL, globalTok, "", protocol.WorkerRegisterRequest{ID: "wk-ded"}); err == nil {
		t.Fatalf("expected global token without X-MiHub-Worker-ID rejected when registering as wk-ded")
	}
	if _, err := connectWS(workerHTTP.URL, dedTok, "wk-ded", protocol.WorkerRegisterRequest{ID: "wk-ded"}); err != nil {
		t.Fatalf("expected per-worker token accepted for wk-ded over WS: %v", err)
	}

	// 5. wk-legacy still works with globalTok, and cannot use wk-ded's token!
	if _, err := connectWS(workerHTTP.URL, globalTok, "wk-legacy", protocol.WorkerRegisterRequest{ID: "wk-legacy"}); err != nil {
		t.Fatalf("expected global token still accepted for wk-legacy: %v", err)
	}
	if _, err := connectWS(workerHTTP.URL, dedTok, "wk-legacy", protocol.WorkerRegisterRequest{ID: "wk-legacy"}); err == nil {
		t.Fatalf("expected wk-ded token rejected for wk-legacy")
	}

	// 6. gh-proxy rejects invalid tokens and respects X-MiHub-Worker-ID when provided.
	if rec := doWorkerHTTP(http.MethodGet, "/api/v1/worker/gh-proxy/?url=https://example.com/bad", dedTok); rec.Code != http.StatusForbidden {
		t.Fatalf("expected dedTok authenticated on gh-proxy (reach allowlist 403), got %d", rec.Code)
	}
	if rec := doWorkerHTTP(http.MethodGet, "/api/v1/worker/gh-proxy/?url=https://example.com/bad", globalTok, "X-MiHub-Worker-ID", "wk-ded"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected globalTok rejected for wk-ded on gh-proxy, got %d", rec.Code)
	}

	// 7. Workers list and state export redact per-worker Token while reporting hasToken.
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

	// 8. Persistence across MasterServer restart.
	workerHTTP.Close()
	_ = srv.Close()
	srv2, err := NewMasterServer(globalTok, "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer reload: %v", err)
	}
	defer srv2.Close()

	workerMux2 := http.NewServeMux()
	srv2.RegisterWorkerRoutes(workerMux2)
	workerHTTP2 := httptest.NewServer(workerMux2)
	defer workerHTTP2.Close()

	if _, err := connectWS(workerHTTP2.URL, dedTok, "wk-ded", protocol.WorkerRegisterRequest{ID: "wk-ded"}); err != nil {
		t.Fatalf("expected per-worker token persisted across restart over WS: %v", err)
	}

	// 9. DELETE /api/v1/workers/wk-ded/token restores fallback to globalTok.
	panelMux2 := http.NewServeMux()
	srv2.registerPanelHandlers(panelMux2, nil)
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/workers/wk-ded/token", nil)
	delRec := httptest.NewRecorder()
	panelMux2.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE token expected 200, got %d", delRec.Code)
	}
	if _, err := connectWS(workerHTTP2.URL, globalTok, "wk-ded", protocol.WorkerRegisterRequest{ID: "wk-ded"}); err != nil {
		t.Fatalf("expected global token fallback over WS after DELETE token: %v", err)
	}
}
