package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/repo"
)

func newPhase1TestRouter(t *testing.T) (*Router, *repo.SettingsRepo, *repo.DataRepo, *logging.Manager) {
	t.Helper()
	database, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "phase1.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = database.Close()
	})

	settingsRepo := repo.NewSettingsRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	dataRepo := repo.NewDataRepo(database)
	logMgr, err := logging.NewManager(logging.Config{
		Level:       "info",
		Format:      "json",
		DisableFile: true,
	})
	if err != nil {
		t.Fatalf("logging.NewManager: %v", err)
	}

	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo: settingsRepo,
		CacheRepo:    cacheRepo,
		AuthMode:     "dual",
		DesktopToken: "phase1-desktop-token",
	})

	rt := NewRouter(RouterOptions{
		Auth:       authSvc,
		Settings:   settingsRepo,
		Cache:      cacheRepo,
		Data:       dataRepo,
		LogManager: logMgr,
	})
	return rt, settingsRepo, dataRepo, logMgr
}

func TestPhase1ExternalAPITokenHashingAndRateLimit(t *testing.T) {
	rt, settingsRepo, _, _ := newPhase1TestRouter(t)
	ctx := context.Background()

	// Save external API token via PATCH /api/settings
	patchBody := `{"externalApi":{"enabled":true,"tokens":[{"name":"ci","token":"ext-plain-secret-123456","scopes":["*"]}]}}`
	req := httptest.NewRequest(http.MethodPatch, "/api/settings", strings.NewReader(patchBody))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Authorization", "Bearer phase1-desktop-token")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/settings failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify DB stores tokenHash and NO plaintext token
	stored, _, err := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		t.Fatalf("GetMap: %v", err)
	}
	extCfg, _ := stored["externalApi"].(map[string]any)
	tokens, _ := extCfg["tokens"].([]any)
	if len(tokens) != 1 {
		t.Fatalf("expected 1 stored token, got %d", len(tokens))
	}
	tokEntry := tokens[0].(map[string]any)
	if plain, _ := tokEntry["token"].(string); plain != "" {
		t.Fatalf("expected plaintext token stripped at rest, got %q", plain)
	}
	if hashVal, _ := tokEntry["tokenHash"].(string); len(hashVal) != 64 {
		t.Fatalf("expected 64-char sha256 tokenHash, got %q", hashVal)
	}
	if preview, _ := tokEntry["tokenPreview"].(string); preview == "" {
		t.Fatal("expected tokenPreview to be stored")
	}

	// Verify GET /api/settings redacts both token and tokenHash while keeping preview
	getReq := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
	getReq.RemoteAddr = "127.0.0.1:12345"
	getReq.Header.Set("Authorization", "Bearer phase1-desktop-token")
	getRec := httptest.NewRecorder()
	rt.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/settings failed: %d", getRec.Code)
	}
	var redacted map[string]any
	if err := json.Unmarshal(getRec.Body.Bytes(), &redacted); err != nil {
		t.Fatalf("unmarshal redacted settings: %v", err)
	}
	redTok := redacted["externalApi"].(map[string]any)["tokens"].([]any)[0].(map[string]any)
	if _, hasHash := redTok["tokenHash"]; hasHash {
		t.Fatalf("GET /api/settings must not expose tokenHash: %+v", redTok)
	}
	if redTok["token"] != "" || redTok["hasToken"] != true || redTok["tokenPreview"] == "" {
		t.Fatalf("unexpected redacted token metadata: %+v", redTok)
	}

	// Valid hashed token authenticates
	extReq := httptest.NewRequest(http.MethodGet, "/api/ext/v1/subscriptions", nil)
	extReq.Header.Set("Authorization", "Bearer ext-plain-secret-123456")
	extReq.RemoteAddr = "198.51.100.10:12345"
	extRec := httptest.NewRecorder()
	rt.ServeHTTP(extRec, extReq)
	if extRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with hashed token, got %d %s", extRec.Code, extRec.Body.String())
	}

	// Repeated invalid attempts from one IP trigger 429 rate limiting
	for i := 0; i < extAPIFailMaxAttempts; i++ {
		badReq := httptest.NewRequest(http.MethodGet, "/api/ext/v1/subscriptions", nil)
		badReq.Header.Set("Authorization", "Bearer wrong-token")
		badReq.RemoteAddr = "198.51.100.77:5555"
		badRec := httptest.NewRecorder()
		rt.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, badRec.Code)
		}
	}
	lockedReq := httptest.NewRequest(http.MethodGet, "/api/ext/v1/subscriptions", nil)
	lockedReq.Header.Set("Authorization", "Bearer ext-plain-secret-123456")
	lockedReq.RemoteAddr = "198.51.100.77:5555"
	lockedRec := httptest.NewRecorder()
	rt.ServeHTTP(lockedRec, lockedReq)
	if lockedRec.Code != http.StatusTooManyRequests || lockedRec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After after repeated failures, got %d headers=%v", lockedRec.Code, lockedRec.Header())
	}
}

func TestPhase1RecoverMiddlewareInsideRequestLogger(t *testing.T) {
	_, _, _, logMgr := newPhase1TestRouter(t)

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/panic-after-header" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("partial"))
			panic("boom-after-header")
		}
		panic("boom-before-header")
	})

	h := requestLogMiddlewareWithManager(logMgr, nil, recoverMiddlewareWithManager(logMgr, nil, inner))

	// 1. Panic before headers: recovers 500, logs panic with req_id, and logs 500 HTTP access
	req1 := httptest.NewRequest(http.MethodGet, "/panic-before", nil)
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on panic before header, got %d", rec1.Code)
	}
	reqID := rec1.Header().Get("X-Request-Id")
	if reqID == "" {
		t.Fatal("expected X-Request-Id header")
	}

	res := logMgr.Query(logging.QueryOptions{Limit: 20})
	foundPanicWithReqID := false
	foundHTTP500 := false
	for _, e := range res.Entries {
		if e.Module == "system" && e.Message == "panic recovered" && e.ReqID == reqID {
			foundPanicWithReqID = true
		}
		if e.Module == "http" && e.ReqID == reqID {
			if status, ok := e.Attrs["status"].(int64); ok && status == http.StatusInternalServerError {
				foundHTTP500 = true
			} else if statusInt, ok := e.Attrs["status"].(int); ok && statusInt == http.StatusInternalServerError {
				foundHTTP500 = true
			} else if statusF, ok := e.Attrs["status"].(float64); ok && int(statusF) == http.StatusInternalServerError {
				foundHTTP500 = true
			}
		}
	}
	if !foundPanicWithReqID || !foundHTTP500 {
		t.Fatalf("expected both panic log with req_id and 500 http log; panic=%v http=%v entries=%+v", foundPanicWithReqID, foundHTTP500, res.Entries)
	}

	// 2. Panic after WriteHeader(200): status stays 200 without duplicate WriteHeader panic/overwrite
	req2 := httptest.NewRequest(http.MethodGet, "/panic-after-header", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || rec2.Body.String() != "partial" {
		t.Fatalf("expected status 200 and partial body without overwrite, got %d %q", rec2.Code, rec2.Body.String())
	}
}

func TestPhase1CrudNoBogusProfileEnrichmentAndAtomicBatchDelete(t *testing.T) {
	rt, _, dataRepo, _ := newPhase1TestRouter(t)
	ctx := context.Background()

	// Seed subscriptions and a profile referencing sub-1
	if err := dataRepo.PutManySubscriptions(ctx, []map[string]any{
		{"id": "sub-1", "type": "subscription", "name": "Sub1", "url": "https://a.example/sub", "enabled": true, "sortIndex": 0},
		{"id": "sub-2", "type": "subscription", "name": "Sub2", "url": "https://b.example/sub", "enabled": true, "sortIndex": 1},
	}); err != nil {
		t.Fatalf("PutManySubscriptions: %v", err)
	}
	if err := dataRepo.PutManyProfiles(ctx, []map[string]any{
		{"id": "prof-1", "name": "P1", "linkId": "p_one", "subscriptions": []string{"sub-1", "sub-2"}, "manualNodes": []string{}},
	}); err != nil {
		t.Fatalf("PutManyProfiles: %v", err)
	}

	// 1. Batch toggle must not inject shareCount / memberCount
	batchReq := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch", strings.NewReader(`{"action":"disable","ids":["sub-1"]}`))
	batchReq.RemoteAddr = "127.0.0.1:12345"
	batchReq.Header.Set("Authorization", "Bearer phase1-desktop-token")
	batchReq.Header.Set("Content-Type", "application/json")
	batchRec := httptest.NewRecorder()
	rt.ServeHTTP(batchRec, batchReq)
	if batchRec.Code != http.StatusOK {
		t.Fatalf("batch toggle failed: %d %s", batchRec.Code, batchRec.Body.String())
	}
	var batchOut map[string]any
	_ = json.Unmarshal(batchRec.Body.Bytes(), &batchOut)
	batchItem := batchOut["data"].([]any)[0].(map[string]any)
	if _, hasShareCount := batchItem["shareCount"]; hasShareCount {
		t.Fatalf("subscription batch response must not contain shareCount: %+v", batchItem)
	}
	if _, hasMemberCount := batchItem["memberCount"]; hasMemberCount {
		t.Fatalf("subscription batch response must not contain memberCount: %+v", batchItem)
	}

	// 2. Reorder must not inject shareCount / memberCount
	reorderReq := httptest.NewRequest(http.MethodPost, "/api/subscriptions/reorder", strings.NewReader(`{"orderedIds":["sub-2","sub-1"]}`))
	reorderReq.RemoteAddr = "127.0.0.1:12345"
	reorderReq.Header.Set("Authorization", "Bearer phase1-desktop-token")
	reorderReq.Header.Set("Content-Type", "application/json")
	reorderRec := httptest.NewRecorder()
	rt.ServeHTTP(reorderRec, reorderReq)
	if reorderRec.Code != http.StatusOK {
		t.Fatalf("reorder failed: %d %s", reorderRec.Code, reorderRec.Body.String())
	}
	var reorderOut map[string]any
	_ = json.Unmarshal(reorderRec.Body.Bytes(), &reorderOut)
	reorderItem := reorderOut["data"].([]any)[0].(map[string]any)
	if _, hasShareCount := reorderItem["shareCount"]; hasShareCount {
		t.Fatalf("subscription reorder response must not contain shareCount: %+v", reorderItem)
	}

	// 3. Atomic batch delete removes sub-1 and prunes profile reference
	delReq := httptest.NewRequest(http.MethodPost, "/api/subscriptions/batch-delete", strings.NewReader(`{"ids":["sub-1"]}`))
	delReq.RemoteAddr = "127.0.0.1:12345"
	delReq.Header.Set("Authorization", "Bearer phase1-desktop-token")
	delReq.Header.Set("Content-Type", "application/json")
	delRec := httptest.NewRecorder()
	rt.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("batch delete failed: %d %s", delRec.Code, delRec.Body.String())
	}
	profs, err := dataRepo.ListProfiles(ctx)
	if err != nil || len(profs) != 1 {
		t.Fatalf("ListProfiles: %v %+v", err, profs)
	}
	subsRef, _ := profs[0]["subscriptions"].([]any)
	if len(subsRef) != 1 || subsRef[0] != "sub-2" {
		t.Fatalf("expected sub-1 pruned from profile, got %+v", subsRef)
	}
}

func TestPhase2MiddlewareCORSExposeHeadersAndCronCSRF(t *testing.T) {
	rt, _, _, _ := newPhase1TestRouter(t)

	// 1. CORS exposes response headers rather than request headers.
	reqCORS := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	recCORS := httptest.NewRecorder()
	rt.ServeHTTP(recCORS, reqCORS)
	expose := recCORS.Header().Get("Access-Control-Expose-Headers")
	if !strings.Contains(expose, "X-Request-Id") || strings.Contains(expose, "Authorization") {
		t.Fatalf("unexpected Access-Control-Expose-Headers: %q", expose)
	}

	// 2. CSRF exempts /cron (exact path without trailing slash) even with a session cookie.
	reqCron := httptest.NewRequest(http.MethodPost, "/cron", nil)
	reqCron.Header.Set("Cookie", "auth_session=dummy")
	recCron := httptest.NewRecorder()
	rt.ServeHTTP(recCron, reqCron)
	if recCron.Code == http.StatusForbidden {
		t.Fatalf("expected /cron POST not to be rejected by CSRF middleware, got 403 %s", recCron.Body.String())
	}

	// 3. /api/public/preview 405 returns JSON error object, not bare string.
	reqPrev := httptest.NewRequest(http.MethodGet, "/api/public/preview", nil)
	recPrev := httptest.NewRecorder()
	rt.ServeHTTP(recPrev, reqPrev)
	if recPrev.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", recPrev.Code)
	}
	var errObj map[string]any
	if err := json.Unmarshal(recPrev.Body.Bytes(), &errObj); err != nil || errObj["error"] == "" {
		t.Fatalf("expected JSON error object on 405, got %s", recPrev.Body.String())
	}
}
