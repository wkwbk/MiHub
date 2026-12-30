package api_test

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

func TestSubscriptionModernHeadersETag304AndDryRunSimulate(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// Create 2 manual nodes: 1 SS (universal) + 1 Hysteria2 (unsupported in Quantumult X).
	code, n1Res := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "HK-SS",
		"url":  "ss://YWVzLTI1Ni1nY206cGFzc3dvcmQ=@198.51.100.10:8388#HK-SS",
	})
	if code != http.StatusCreated {
		t.Fatalf("create ss node failed: %d %+v", code, n1Res)
	}
	n1ID := n1Res["data"].(map[string]any)["id"].(string)

	code, n2Res := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "JP-Hy2",
		"url":  "hysteria2://secret@198.51.100.11:443?sni=hy2.example.com#JP-Hy2",
	})
	if code != http.StatusCreated {
		t.Fatalf("create hy2 node failed: %d %+v", code, n2Res)
	}
	n2ID := n2Res["data"].(map[string]any)["id"].(string)

	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":        "VIP Modern Headers",
		"manualNodes": []string{n1ID, n2ID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	prof := profRes["data"].(map[string]any)
	profID := prof["id"].(string)

	// Create a public user outlet for testing ETag / 304 / Profile-Title.
	code, pubRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "PubMod",
		"kind":   "public",
		"planId": profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create public user failed: %d %+v", code, pubRes)
	}
	linkID := pubRes["data"].(map[string]any)["subscription"].(map[string]any)["token"].(string)

	// Create a burn-after-read temporary user with allowedClients=["clash", "quanx"].
	code, shRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":          "Burn Once Share",
		"kind":           "temporary",
		"burnAfterRead":  true,
		"graceSeconds":   0,
		"failAction":     "notice_node",
		"allowedClients": []string{"clash", "quanx"},
		"planId":         profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create temporary user failed: %d %+v", code, shRes)
	}
	shData := shRes["data"].(map[string]any)
	shID := shData["member"].(map[string]any)["id"].(string)
	shToken := shData["subscription"].(map[string]any)["token"].(string)

	// 1. Dry-run simulate BEFORE any real pull: check Quantumult X compat drop report & OpenClash Meta support
	simCode, simQX := doAdminJSON(t, base, http.MethodPost, "/api/tools/subscription-simulate", map[string]any{
		"profileId": profID,
		"userId":    shID,
		"userAgent": "Quantumult%20X/1.4.2",
	})
	if simCode != http.StatusOK || simQX["success"] != true {
		t.Fatalf("simulate quanx failed: %d %+v", simCode, simQX)
	}
	if simQX["detectedTarget"] != "quanx" {
		t.Fatalf("expected detectedTarget=quanx, got %v", simQX["detectedTarget"])
	}
	compatQX := simQX["compatibility"].(map[string]any)
	if compatQX["totalNodes"] != float64(2) || compatQX["supportedNodes"] != float64(1) || compatQX["droppedNodes"] != float64(1) {
		t.Fatalf("unexpected quanx compat report: %+v", compatQX)
	}
	simHdrs := simQX["headers"].(map[string]any)
	wantTitle := "base64:" + base64.StdEncoding.EncodeToString([]byte("VIP Modern Headers"))
	if simHdrs["Profile-Title"] != wantTitle || simHdrs["Cache-Control"] != "private, no-cache" || !strings.HasPrefix(simHdrs["ETag"].(string), `W/"`) {
		t.Fatalf("unexpected simulated modern headers: %+v", simHdrs)
	}

	// OpenClash UA detected as Clash Meta and allowed by sharePolicy.
	simCode2, simOC := doAdminJSON(t, base, http.MethodPost, "/api/tools/subscription-simulate", map[string]any{
		"profileId": profID,
		"userId":    shID,
		"userAgent": "OpenClash/0.46.0",
	})
	if simCode2 != http.StatusOK || simOC["detectedTarget"] != "clash" || simOC["isMetaCore"] != true {
		t.Fatalf("expected OpenClash simulation clash + meta=true, got %d %+v", simCode2, simOC)
	}
	spOC := simOC["sharePolicy"].(map[string]any)
	if spOC["allowed"] != true {
		t.Fatalf("expected sharePolicy.allowed=true for OpenClash, got %+v", spOC)
	}

	// Verify dry-run simulations NEVER consumed the burn-after-read temporary user's usedCount!
	_, usersAfterSim := doAdminJSON(t, base, http.MethodGet, "/api/members", nil)
	for _, rawU := range usersAfterSim["data"].([]any) {
		um := rawU.(map[string]any)
		if um["member"].(map[string]any)["id"] == shID {
			if um["subscription"].(map[string]any)["usedCount"] != float64(0) {
				t.Fatalf("expected simulate NOT to consume usedCount, got %+v", um["subscription"])
			}
		}
	}

	// 2. Real profile subscription fetch returns Profile-Title, Profile-Web-Page-Url, Cache-Control: private, no-cache, ETag, and honors If-None-Match -> 304
	resp1, body1 := doShareHTTP(t, http.MethodGet, base+"/sub/"+linkID+"?foo=bar", "198.51.100.40", "OpenClash/0.46.0", "", nil)
	if resp1.StatusCode != http.StatusOK || body1 == "" {
		t.Fatalf("expected 200 subscription body, got %d", resp1.StatusCode)
	}
	if resp1.Header.Get("Profile-Title") != wantTitle {
		t.Fatalf("expected Profile-Title=%q, got %q", wantTitle, resp1.Header.Get("Profile-Title"))
	}
	if webPage := resp1.Header.Get("Profile-Web-Page-Url"); webPage != base+"/sub/"+linkID {
		t.Fatalf("expected Profile-Web-Page-Url without query string=%q, got %q", base+"/sub/"+linkID, webPage)
	}
	if cc := resp1.Header.Get("Cache-Control"); cc != "private, no-cache" {
		t.Fatalf("expected Cache-Control=private, no-cache, got %q", cc)
	}
	etag := resp1.Header.Get("ETag")
	if !strings.HasPrefix(etag, `W/"`) {
		t.Fatalf("expected weak ETag, got %q", etag)
	}

	// If-None-Match returns 304 with empty body on regular profile
	resp304, body304 := doShareHTTP(t, http.MethodGet, base+"/sub/"+linkID+"?foo=bar", "198.51.100.40", "OpenClash/0.46.0", "", map[string]string{
		"If-None-Match": etag,
	})
	if resp304.StatusCode != http.StatusNotModified || body304 != "" {
		t.Fatalf("expected 304 Not Modified with empty body, got %d bodyLen=%d", resp304.StatusCode, len(body304))
	}

	// 3. Burn-after-read share must NOT bypass consumption using ETag/If-None-Match:
	// First real request consumes share (200), second request is denied (burned) even with matching If-None-Match.
	burnResp1, _ := doShareHTTP(t, http.MethodGet, base+"/sub/"+shToken, "198.51.100.41", "OpenClash/0.46.0", "", map[string]string{
		"If-None-Match": etag,
	})
	if burnResp1.StatusCode != http.StatusOK {
		t.Fatalf("expected first burn-after-read share pull 200 even with If-None-Match, got %d", burnResp1.StatusCode)
	}
	burnResp2, _ := doShareHTTP(t, http.MethodGet, base+"/sub/"+shToken, "198.51.100.41", "OpenClash/0.46.0", "", map[string]string{
		"If-None-Match": burnResp1.Header.Get("ETag"),
	})
	if burnResp2.Header.Get("X-MiHub-Share-Denied") != "burned" {
		t.Fatalf("expected second burn-after-read request to be denied as burned, got header=%q", burnResp2.Header.Get("X-MiHub-Share-Denied"))
	}
}
