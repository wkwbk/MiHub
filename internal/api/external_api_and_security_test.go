package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestPhase1RoutingAccessControlAndDisguiseHardening(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// Create manual nodes using modern protocols (anytls, hy)
	var mainNodeIDs []string
	for _, tc := range []struct {
		name string
		url  string
	}{
		{"AnyTLSNode", "anytls://secret@1.1.1.1:443?sni=a.example#AnyTLSNode"},
		{"HyNode", "hy://1.1.1.1:443?auth=pw#HyNode"},
	} {
		code, res := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
			"name": tc.name,
			"url":  tc.url,
		})
		if code != http.StatusCreated {
			t.Fatalf("expected %s to be accepted, got %d %+v", tc.name, code, res)
		}
		mainNodeIDs = append(mainNodeIDs, res["data"].(map[string]any)["id"].(string))
	}

	// Configure custom profileToken + disable browser access + default disguise with stale redirectUrl
	code, res := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken":          "secretpath",
		"allowBrowserSubAccess": false,
		"disguise": map[string]any{
			"pageType":    "default",
			"redirectUrl": "https://leaked-target.example/home",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("patch settings failed: %d %+v", code, res)
	}

	code, mainPlanRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":        "MainPlan",
		"enabled":     true,
		"manualNodes": mainNodeIDs,
	})
	if code != http.StatusCreated {
		t.Fatalf("create main plan failed: %d %+v", code, mainPlanRes)
	}
	mainPlanID := mainPlanRes["data"].(map[string]any)["id"].(string)

	// Create standard user with subscription token "maintok".
	code, patchDefRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "main-user@example.com",
		"token":  "maintok",
		"planId": mainPlanID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create user failed: %d %+v", code, patchDefRes)
	}

	// Create pure route plan + public user outlet bound to it
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name": "VIP",
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)

	code, pubUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "VIP Public",
		"kind":   "public",
		"token":  "vip1",
		"planId": profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create public user failed: %d %+v", code, pubUserRes)
	}
	pubUserData := pubUserRes["data"].(map[string]any)
	pubUserID := pubUserData["member"].(map[string]any)["id"].(string)
	origToken := pubUserData["subscription"].(map[string]any)["token"].(string)

	// 1. Canonical /{subPath}/{defaultUserToken} works
	reqCanon, _ := http.NewRequest(http.MethodGet, base+"/secretpath/maintok?target=nodes", nil)
	reqCanon.Header.Set("User-Agent", "v2rayN/7.23")
	respCanon, err := http.DefaultClient.Do(reqCanon)
	if err != nil {
		t.Fatalf("GET canonical token: %v", err)
	}
	canonBody, _ := io.ReadAll(respCanon.Body)
	respCanon.Body.Close()
	if respCanon.StatusCode != http.StatusOK || !strings.Contains(string(canonBody), "AnyTLSNode") {
		t.Fatalf("expected 200 & AnyTLSNode on /{subPath}/{defaultToken}, got %d %s", respCanon.StatusCode, canonBody)
	}

	// 2. Old /sub/{token} must NOT leak when profileToken != "sub", and UUID must NEVER resolve /{subPath}/{profID}
	reqLeak, _ := http.NewRequest(http.MethodGet, base+"/sub/vip1?target=nodes", nil)
	reqLeak.Header.Set("User-Agent", "v2rayN/7.23")
	respLeak, err := http.DefaultClient.Do(reqLeak)
	if err != nil {
		t.Fatalf("GET /sub/vip1: %v", err)
	}
	leakBody, _ := io.ReadAll(respLeak.Body)
	respLeak.Body.Close()
	if respLeak.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when /sub is overridden by custom profileToken, got %d", respLeak.StatusCode)
	}
	// Default 404 disguise page must NOT leak redirectUrl
	if strings.Contains(string(leakBody), "leaked-target.example") {
		t.Fatalf("default 404 disguise leaked redirectUrl: %s", leakBody)
	}
	if respLeak.Header.Get("CDN-Cache-Control") != "no-store" {
		t.Fatalf("expected CDN-Cache-Control: no-store on disguise response")
	}

	reqUUID, _ := http.NewRequest(http.MethodGet, base+"/secretpath/"+profID+"?target=nodes", nil)
	reqUUID.Header.Set("User-Agent", "v2rayN/7.23")
	respUUID, err := http.DefaultClient.Do(reqUUID)
	if err != nil {
		t.Fatalf("GET /{subPath}/{uuid}: %v", err)
	}
	respUUID.Body.Close()
	if respUUID.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when requesting profile via internal UUID, got %d", respUUID.StatusCode)
	}

	// /api/public/profiles must NOT leak internal UUID and must NOT return customId/shareId
	_, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{"enablePublicPage": true})
	respPub, err := http.Get(base + "/api/public/profiles")
	if err != nil {
		t.Fatalf("GET /api/public/profiles: %v", err)
	}
	var pubRes map[string]any
	_ = json.NewDecoder(respPub.Body).Decode(&pubRes)
	respPub.Body.Close()
	pubItems, _ := pubRes["data"].([]any)
	if len(pubItems) != 1 {
		t.Fatalf("expected 1 public profile, got %d", len(pubItems))
	}
	pubItem := pubItems[0].(map[string]any)
	if pubItem["id"] != origToken {
		t.Fatalf("expected public item id=%q, got %+v", origToken, pubItem)
	}
	if _, hasLinkID := pubItem["linkId"]; hasLinkID {
		t.Fatalf("did not expect deprecated linkId in /api/public/profiles: %+v", pubItem)
	}
	if pubItem["id"] == profID || pubItem["id"] == pubUserID {
		t.Fatalf("public profiles leaked internal UUID (%q / %q)", profID, pubUserID)
	}
	if _, hasCustom := pubItem["customId"]; hasCustom {
		t.Fatalf("did not expect customId in /api/public/profiles: %+v", pubItem)
	}
	if _, hasShare := pubItem["shareId"]; hasShare {
		t.Fatalf("did not expect shareId in /api/public/profiles: %+v", pubItem)
	}

	// 3. allowBrowserSubAccess: false cannot be bypassed via ?target=clash or ?raw=1
	reqBypass, _ := http.NewRequest(http.MethodGet, base+"/secretpath/vip1?target=clash&raw=1", nil)
	reqBypass.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0.0.0 Safari/537.36")
	respBypass, err := http.DefaultClient.Do(reqBypass)
	if err != nil {
		t.Fatalf("GET browser bypass check: %v", err)
	}
	respBypass.Body.Close()
	if respBypass.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when allowBrowserSubAccess=false even with ?target=clash&raw=1, got %d", respBypass.StatusCode)
	}

	// 4. PATCH /api/members/:id without token preserves original token
	code, patchUser := doAdminJSON(t, base, http.MethodPatch, "/api/members/"+pubUserID, map[string]any{
		"displayName": "VIP-Updated",
	})
	if code != http.StatusOK {
		t.Fatalf("patch public user failed: %d %+v", code, patchUser)
	}
	if gotTok := patchUser["data"].(map[string]any)["subscription"].(map[string]any)["token"]; gotTok != origToken {
		t.Fatalf("expected token preserved (%q), got %q", origToken, gotTok)
	}

	// 5. panelBasePath rejects /_desktop, /panel/sub, query chars, double slash, and collision with profileToken ("secretpath")
	for _, badPB := range []string{"/_desktop", "/panel/sub", "/bad?foo=1", "//double", "/secretpath"} {
		code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
			"panelBasePath": badPB,
		})
		if code != http.StatusBadRequest {
			t.Fatalf("expected 400 for panelBasePath %q, got %d", badPB, code)
		}
	}

	// 6. External API token rename preserves secret instead of wiping it
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []map[string]any{
				{"name": "first-name", "token": "super-secret-ext-token", "scopes": []string{"*"}},
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("save ext token failed: %d", code)
	}
	code, gotSet := doAdminJSON(t, base, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("get settings failed: %d", code)
	}
	toks := gotSet["externalApi"].(map[string]any)["tokens"].([]any)
	tokID := toks[0].(map[string]any)["id"].(string)
	// Rename token while sending redacted empty token
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []map[string]any{
				{"id": tokID, "name": "renamed-token", "token": "", "scopes": []string{"*"}},
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("rename ext token failed: %d", code)
	}
	reqExt, _ := http.NewRequest(http.MethodGet, base+"/api/ext/v1/subscriptions", nil)
	reqExt.Header.Set("Authorization", "Bearer super-secret-ext-token")
	respExt, err := http.DefaultClient.Do(reqExt)
	if err != nil {
		t.Fatalf("GET ext subscriptions: %v", err)
	}
	respExt.Body.Close()
	if respExt.StatusCode != http.StatusOK {
		t.Fatalf("expected preserved ext token to authenticate after rename, got %d", respExt.StatusCode)
	}

	// 6a. Strict ID matching: an entry with blank token and missing/mismatched id must NOT inherit hash by name or single-element position.
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []map[string]any{
				{"id": "tok_mismatch", "name": "renamed-token", "token": "", "scopes": []string{"*"}},
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("save mismatched ext token failed: %d", code)
	}
	code, gotMismatchSet := doAdminJSON(t, base, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("get settings after mismatch failed: %d", code)
	}
	if mismatchToks, _ := gotMismatchSet["externalApi"].(map[string]any)["tokens"].([]any); len(mismatchToks) != 0 {
		t.Fatalf("expected strict ID matching to drop blank token with mismatched id, got %#v", mismatchToks)
	}

	// 6b. Saving an unnamed token works, redacts with empty name, and clearToken removes it cleanly
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []map[string]any{
				{"name": "", "token": "unnamed-ext-token-123"},
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("save unnamed ext token failed: %d", code)
	}
	reqExtUnnamed, _ := http.NewRequest(http.MethodGet, base+"/api/ext/v1/subscriptions", nil)
	reqExtUnnamed.Header.Set("Authorization", "Bearer unnamed-ext-token-123")
	respExtUnnamed, err := http.DefaultClient.Do(reqExtUnnamed)
	if err != nil {
		t.Fatalf("GET ext subscriptions with unnamed token: %v", err)
	}
	respExtUnnamed.Body.Close()
	if respExtUnnamed.StatusCode != http.StatusOK {
		t.Fatalf("expected unnamed ext token to authenticate, got %d", respExtUnnamed.StatusCode)
	}
	code, gotUnnamedSet := doAdminJSON(t, base, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("get settings after unnamed token failed: %d", code)
	}
	unnamedToks := gotUnnamedSet["externalApi"].(map[string]any)["tokens"].([]any)
	if len(unnamedToks) != 1 || unnamedToks[0].(map[string]any)["name"] != "" {
		t.Fatalf("expected 1 redacted unnamed token, got %#v", unnamedToks)
	}
	unnamedID := unnamedToks[0].(map[string]any)["id"].(string)
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"externalApi": map[string]any{
			"enabled": true,
			"tokens": []map[string]any{
				{"id": unnamedID, "name": "", "token": "", "clearToken": true},
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("clear ext token failed: %d", code)
	}
	code, gotClearedSet := doAdminJSON(t, base, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("get settings after clear failed: %d", code)
	}
	clearedToks := gotClearedSet["externalApi"].(map[string]any)["tokens"].([]any)
	if len(clearedToks) != 0 {
		t.Fatalf("expected cleared tokens to be empty, got %#v", clearedToks)
	}

	// 7. SanitizeCustomHeaders accepts array form [{name, value}]
	hdrs := repo.SanitizeCustomHeaders([]any{
		map[string]any{"name": "X-Hwid", "value": "abc123"},
		map[string]any{"name": "Host", "value": "evil.com"},
	})
	if hdrs["X-Hwid"] != "abc123" || hdrs["Host"] != "" {
		t.Fatalf("unexpected SanitizeCustomHeaders result: %+v", hdrs)
	}

	// 8. Disguise redirect auto-prepends https:// for scheme-less domain and detects self-redirect loop
	recSchemeless := httptest.NewRecorder()
	reqSchemeless := httptest.NewRequest(http.MethodGet, "http://panel.example/unknown", nil)
	api.WriteDisguiseBlockedResponse(recSchemeless, reqSchemeless, map[string]any{
		"pageType":    "redirect",
		"redirectUrl": "example.org",
	})
	if recSchemeless.Code != http.StatusFound || recSchemeless.Header().Get("Location") != "https://example.org" {
		t.Fatalf("expected 302 to https://example.org, got %d %q", recSchemeless.Code, recSchemeless.Header().Get("Location"))
	}

	recLoop := httptest.NewRecorder()
	reqLoop := httptest.NewRequest(http.MethodGet, "https://example.org/unknown", nil)
	reqLoop.Host = "example.org"
	api.WriteDisguiseBlockedResponse(recLoop, reqLoop, map[string]any{
		"pageType":    "redirect",
		"redirectUrl": "http://example.org/unknown",
	})
	// Check scheme-exact self-redirect
	recLoop2 := httptest.NewRecorder()
	api.WriteDisguiseBlockedResponse(recLoop2, reqLoop, map[string]any{
		"pageType":    "redirect",
		"redirectUrl": "https://example.org/unknown",
	})
	if recLoop2.Code != http.StatusNotFound {
		t.Fatalf("expected self-redirect loop to fall back to 404, got %d", recLoop2.Code)
	}
	_ = json.Marshal
}
