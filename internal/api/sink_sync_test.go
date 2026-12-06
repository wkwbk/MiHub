package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type mockSinkRecord struct {
	Slug       string `json:"slug"`
	URL        string `json:"url"`
	Comment    string `json:"comment,omitempty"`
	Expiration int64  `json:"expiration,omitempty"`
	Password   string `json:"password,omitempty"`
}

type mockSinkServer struct {
	mu           sync.Mutex
	token        string
	links        map[string]mockSinkRecord
	editedPaylds []map[string]any
	deletedSlugs []string
	failDelete   bool
	failEdit     bool
	server       *httptest.Server
}

func newMockSinkServer(t *testing.T, token string) *mockSinkServer {
	t.Helper()
	m := &mockSinkServer{
		token: token,
		links: make(map[string]mockSinkRecord),
	}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+m.token {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "unauthorized"})
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/link/list":
			list := make([]mockSinkRecord, 0, len(m.links))
			for _, rec := range m.links {
				list = append(list, rec)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"links":         list,
				"list_complete": true,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/link/query":
			slug := r.URL.Query().Get("slug")
			rec, ok := m.links[slug]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"link": rec})
		case r.Method == http.MethodPost && r.URL.Path == "/api/link/create":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			slug, _ := body["slug"].(string)
			if slug == "" {
				slug = "auto1"
			}
			urlStr, _ := body["url"].(string)
			commentStr, _ := body["comment"].(string)
			rec := mockSinkRecord{
				Slug:    slug,
				URL:     strings.TrimSpace(urlStr),
				Comment: strings.TrimSpace(commentStr),
			}
			m.links[slug] = rec
			_ = json.NewEncoder(w).Encode(map[string]any{"link": rec, "slug": slug})
		case r.Method == http.MethodPut && r.URL.Path == "/api/link/edit":
			if m.failEdit {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "sink edit failure"})
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.editedPaylds = append(m.editedPaylds, body)
			slug, _ := body["slug"].(string)
			urlStr, _ := body["url"].(string)
			commentStr, _ := body["comment"].(string)
			rec := m.links[slug]
			rec.Slug = slug
			rec.URL = strings.TrimSpace(urlStr)
			if c := strings.TrimSpace(commentStr); c != "" {
				rec.Comment = c
			}
			if exp, ok := body["expiration"].(float64); ok {
				rec.Expiration = int64(exp)
			}
			m.links[slug] = rec
			_ = json.NewEncoder(w).Encode(map[string]any{"link": rec})
		case r.Method == http.MethodPost && r.URL.Path == "/api/link/delete":
			if m.failDelete {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "sink delete failure"})
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			slug, _ := body["slug"].(string)
			m.deletedSlugs = append(m.deletedSlugs, slug)
			delete(m.links, slug)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(m.server.Close)
	return m
}

func TestSinkSync_ProfileUpdateAndDelete(t *testing.T) {
	inst := startTestMaster(t)
	inst.Router().ConfigureNetworkTestHooks(true, false, nil, "", "")
	baseURL := inst.BaseURL()
	sink := newMockSinkServer(t, "sink-secret-token")

	// Enable Sink shortLink in settings.
	code, resp := doAdminJSON(t, baseURL, http.MethodPost, "/api/settings", map[string]any{
		"profileToken": "sub",
		"myToken":      "global-tok",
		"shortLink": map[string]any{
			"enabled":  true,
			"apiUrl":   sink.server.URL,
			"apiToken": "sink-secret-token",
		},
	})
	if code != http.StatusOK || resp["success"] != true {
		t.Fatalf("save sink settings failed: %d %+v", code, resp)
	}

	// Create two profiles: "vip" and "vip2" (prefix-similar to verify no false match).
	code, p1Resp := doAdminJSON(t, baseURL, http.MethodPost, "/api/profiles", map[string]any{
		"name":     "VIP Profile",
		"customId": "vip",
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile 1 failed: %d %+v", code, p1Resp)
	}
	p1Data := p1Resp["data"].(map[string]any)
	p1ID := p1Data["id"].(string)

	code, p2Resp := doAdminJSON(t, baseURL, http.MethodPost, "/api/profiles", map[string]any{
		"name":     "VIP2 Profile",
		"customId": "vip2",
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile 2 failed: %d %+v", code, p2Resp)
	}
	p2ID := p2Resp["data"].(map[string]any)["id"].(string)

	// 1. Create universal short link saved to profile 1.
	code, sl1 := doAdminJSON(t, baseURL, http.MethodPost, "/api/shortlink/create", map[string]any{
		"url":           "https://mihub.example.com/sub/vip",
		"slug":          "vip-univ",
		"profileId":     p1ID,
		"saveToProfile": true,
	})
	if code != http.StatusOK || sl1["success"] != true {
		t.Fatalf("create sl1 failed: %d %+v", code, sl1)
	}

	// 2. Create Clash format short link for profile 1 (saveToProfile=false, still tracked!).
	code, sl2 := doAdminJSON(t, baseURL, http.MethodPost, "/api/shortlink/create", map[string]any{
		"url":           "https://mihub.example.com/sub/vip?clash",
		"slug":          "vip-clash",
		"profileId":     p1ID,
		"saveToProfile": false,
	})
	if code != http.StatusOK || sl2["success"] != true {
		t.Fatalf("create sl2 failed: %d %+v", code, sl2)
	}

	// 3. Seed a legacy untracked Sink link pointing to profile 1 (with expiration & masked password)
	// and an unrelated Sink link pointing to profile 2 ("vip2").
	sink.mu.Lock()
	sink.links["vip-legacy"] = mockSinkRecord{
		Slug:       "vip-legacy",
		URL:        "https://mihub.example.com/sub/vip/surge.conf?singbox=1",
		Expiration: 1893456000,
		Password:   "***masked***",
	}
	sink.links["vip2-keep"] = mockSinkRecord{
		Slug:    "vip2-keep",
		URL:     "https://mihub.example.com/sub/vip2",
		Comment: "mihub:profile:" + p2ID,
	}
	sink.mu.Unlock()

	// === Test A: Update customId from "vip" -> "vip-new" ===
	code, patchResp := doAdminJSON(t, baseURL, http.MethodPatch, "/api/profiles/"+p1ID, map[string]any{
		"customId": "vip-new",
	})
	if code != http.StatusOK || patchResp["success"] != true {
		t.Fatalf("patch profile customId failed: %d %+v", code, patchResp)
	}
	syncMap, _ := patchResp["shortLinkSync"].(map[string]any)
	if syncMap == nil || int(syncMap["updated"].(float64)) != 3 {
		t.Fatalf("expected 3 updated short links, got %+v", syncMap)
	}

	sink.mu.Lock()
	if got := sink.links["vip-univ"].URL; got != "https://mihub.example.com/sub/vip-new" {
		t.Fatalf("vip-univ url mismatch: %q", got)
	}
	if got := sink.links["vip-clash"].URL; got != "https://mihub.example.com/sub/vip-new?clash" {
		t.Fatalf("vip-clash url mismatch: %q", got)
	}
	if got := sink.links["vip-legacy"].URL; got != "https://mihub.example.com/sub/vip-new/surge.conf?singbox=1" {
		t.Fatalf("vip-legacy url mismatch: %q", got)
	}
	if sink.links["vip-legacy"].Expiration != 1893456000 {
		t.Fatalf("expected vip-legacy expiration preserved, got %d", sink.links["vip-legacy"].Expiration)
	}
	for _, p := range sink.editedPaylds {
		if _, hasPwd := p["password"]; hasPwd {
			t.Fatalf("edit payload must not echo masked password: %+v", p)
		}
	}
	if got := sink.links["vip2-keep"].URL; got != "https://mihub.example.com/sub/vip2" {
		t.Fatalf("vip2-keep should not be modified: %q", got)
	}
	sink.mu.Unlock()

	// === Test B: Clear customId -> falls back to linkId ===
	code, clearResp := doAdminJSON(t, baseURL, http.MethodPatch, "/api/profiles/"+p1ID, map[string]any{
		"customId": "",
	})
	if code != http.StatusOK || clearResp["success"] != true {
		t.Fatalf("clear customId failed: %d %+v", code, clearResp)
	}
	p1LinkID := clearResp["data"].(map[string]any)["linkId"].(string)
	if p1LinkID == "" {
		t.Fatalf("expected linkId on profile 1")
	}
	sink.mu.Lock()
	if got := sink.links["vip-univ"].URL; got != "https://mihub.example.com/sub/"+p1LinkID {
		t.Fatalf("expected fallback to linkId %q, got %q", p1LinkID, got)
	}
	sink.mu.Unlock()

	// === Test B2: Rotate linkId -> updates Sink short links to new linkId ===
	code, rotResp := doAdminJSON(t, baseURL, http.MethodPatch, "/api/profiles/"+p1ID, map[string]any{
		"rotateLinkId": true,
	})
	if code != http.StatusOK || rotResp["success"] != true {
		t.Fatalf("rotateLinkId failed: %d %+v", code, rotResp)
	}
	rotatedLinkID := rotResp["data"].(map[string]any)["linkId"].(string)
	if rotatedLinkID == "" || rotatedLinkID == p1LinkID {
		t.Fatalf("expected rotated linkId distinct from %q, got %q", p1LinkID, rotatedLinkID)
	}
	p1LinkID = rotatedLinkID
	sink.mu.Lock()
	if got := sink.links["vip-univ"].URL; got != "https://mihub.example.com/sub/"+p1LinkID {
		t.Fatalf("expected rotated linkId %q on vip-univ, got %q", p1LinkID, got)
	}
	sink.mu.Unlock()

	// === Test C: Update global profileToken ("sub" -> "feed") & myToken ===
	sink.mu.Lock()
	sink.links["global-sl"] = mockSinkRecord{
		Slug: "global-sl",
		URL:  "https://mihub.example.com/sub/global-tok?clash",
	}
	sink.mu.Unlock()

	code, setResp := doAdminJSON(t, baseURL, http.MethodPost, "/api/settings", map[string]any{
		"profileToken": "feed",
		"myToken":      "global-tok-2",
	})
	if code != http.StatusOK || setResp["success"] != true {
		t.Fatalf("update settings failed: %d %+v", code, setResp)
	}
	sink.mu.Lock()
	if got := sink.links["vip-univ"].URL; got != "https://mihub.example.com/feed/"+p1LinkID {
		t.Fatalf("expected profileToken updated on vip-univ, got %q", got)
	}
	if got := sink.links["vip2-keep"].URL; got != "https://mihub.example.com/feed/vip2" {
		t.Fatalf("expected profileToken updated on vip2-keep, got %q", got)
	}
	if got := sink.links["global-sl"].URL; got != "https://mihub.example.com/feed/global-tok-2?clash" {
		t.Fatalf("expected global-sl updated, got %q", got)
	}
	sink.mu.Unlock()

	// === Test D: Delete profile 1 -> deletes all 3 short links, keeps profile 2 & global ===
	code, delResp := doAdminJSON(t, baseURL, http.MethodDelete, "/api/profiles/"+p1ID, nil)
	if code != http.StatusOK || delResp["success"] != true {
		t.Fatalf("delete profile 1 failed: %d %+v", code, delResp)
	}
	delSync, _ := delResp["shortLinkSync"].(map[string]any)
	if delSync == nil || int(delSync["deleted"].(float64)) != 3 {
		t.Fatalf("expected 3 deleted short links, got %+v", delSync)
	}
	sink.mu.Lock()
	for _, gone := range []string{"vip-univ", "vip-clash", "vip-legacy"} {
		if _, exists := sink.links[gone]; exists {
			t.Fatalf("expected slug %q deleted from Sink", gone)
		}
	}
	if _, exists := sink.links["vip2-keep"]; !exists {
		t.Fatalf("vip2-keep must remain in Sink")
	}
	if _, exists := sink.links["global-sl"]; !exists {
		t.Fatalf("global-sl must remain in Sink")
	}
	sink.mu.Unlock()

	// === Test E: Batch delete with Sink failure does not block local deletion ===
	sink.mu.Lock()
	sink.failDelete = true
	sink.mu.Unlock()

	code, batchDelResp := doAdminJSON(t, baseURL, http.MethodPost, "/api/profiles/batch-delete", map[string]any{
		"ids": []string{p2ID},
	})
	if code != http.StatusOK || batchDelResp["success"] != true {
		t.Fatalf("batch delete should succeed even if Sink fails: %d %+v", code, batchDelResp)
	}
	batchSync, _ := batchDelResp["shortLinkSync"].(map[string]any)
	if batchSync == nil || int(batchSync["failed"].(float64)) != 1 {
		t.Fatalf("expected failed=1 in batch shortLinkSync, got %+v", batchSync)
	}
	if errs, _ := batchSync["errors"].([]any); len(errs) == 0 || !strings.Contains(errs[0].(string), "sink delete failure") {
		t.Fatalf("expected sink error detail, got %+v", batchSync["errors"])
	}
}
