package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
)

type mockSinkRecord struct {
	Slug       string   `json:"slug"`
	URL        string   `json:"url"`
	Comment    string   `json:"comment,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Expiration int64    `json:"expiration,omitempty"`
	Password   string   `json:"password,omitempty"`
}

type mockSinkServer struct {
	mu            sync.Mutex
	token         string
	links         map[string]mockSinkRecord
	createdPaylds []map[string]any
	editedPaylds  []map[string]any
	deletedSlugs  []string
	searchCalls   int
	listCalls     int
	failDelete    bool
	failEdit      bool
	server        *httptest.Server
}

func mockEscapedKeywordBytes(q string) int {
	n := 0
	for _, r := range strings.TrimSpace(q) {
		lr := unicode.ToLower(r)
		n += utf8.RuneLen(lr)
		if lr == '!' || lr == '%' || lr == '_' {
			n++
		}
	}
	return n
}

func mockStripQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.RawQuery = ""
	u.ForceQuery = false
	return u.String()
}

func mockExtractStringSlice(v any) []string {
	var out []string
	switch list := v.(type) {
	case []string:
		for _, item := range list {
			if t := strings.TrimSpace(item); t != "" {
				out = append(out, t)
			}
		}
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok {
				if t := strings.TrimSpace(s); t != "" {
					out = append(out, t)
				}
			}
		}
	}
	return out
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
			m.listCalls++
			list := make([]mockSinkRecord, 0, len(m.links))
			for _, rec := range m.links {
				list = append(list, rec)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"links":         list,
				"list_complete": true,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/link/search":
			m.searchCalls++
			q := strings.TrimSpace(r.URL.Query().Get("q"))
			if q == "" {
				_ = json.NewEncoder(w).Encode([]any{})
				return
			}
			if mockEscapedKeywordBytes(q) > 48 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "Search query must not exceed 48 UTF-8 bytes"})
				return
			}
			qLower := strings.ToLower(q)
			results := make([]map[string]any, 0)
			for _, rec := range m.links {
				matched := strings.Contains(strings.ToLower(rec.Slug), qLower) ||
					strings.Contains(strings.ToLower(rec.URL), qLower) ||
					strings.Contains(strings.ToLower(rec.Comment), qLower)
				if !matched {
					for _, tag := range rec.Tags {
						if strings.Contains(strings.ToLower(tag), qLower) {
							matched = true
							break
						}
					}
				}
				if matched {
					// Match Sink 0.4.1 d1SearchLinks shape: normalizedUrl (no query), no expiration/password.
					item := map[string]any{
						"slug": rec.Slug,
						"url":  mockStripQuery(rec.URL),
						"tags": rec.Tags,
					}
					if rec.Comment != "" {
						item["comment"] = rec.Comment
					}
					results = append(results, item)
				}
			}
			_ = json.NewEncoder(w).Encode(results)
		case r.Method == http.MethodGet && r.URL.Path == "/api/link/query":
			slug := r.URL.Query().Get("slug")
			rec, ok := m.links[slug]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			// Match Sink 0.4.1 query.get.ts flat link JSON response.
			_ = json.NewEncoder(w).Encode(rec)
		case r.Method == http.MethodPost && r.URL.Path == "/api/link/create":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			m.createdPaylds = append(m.createdPaylds, body)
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
				Tags:    mockExtractStringSlice(body["tags"]),
			}
			m.links[slug] = rec
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"link":      rec,
				"shortLink": "https://sink.example.com/" + slug,
			})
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
			rec := m.links[slug]
			rec.Slug = slug
			rec.URL = strings.TrimSpace(urlStr)
			// Match Sink 0.4.1 mergeEditableLink: omitting comment clears it.
			if rawComment, has := body["comment"]; has {
				if c, ok := rawComment.(string); ok {
					rec.Comment = strings.TrimSpace(c)
				} else {
					rec.Comment = ""
				}
			} else {
				rec.Comment = ""
			}
			rec.Tags = mockExtractStringSlice(body["tags"])
			if exp, ok := body["expiration"].(float64); ok {
				rec.Expiration = int64(exp)
			} else {
				rec.Expiration = 0
			}
			// Omitting password keeps stored password.
			if rawPwd, has := body["password"]; has {
				if p, ok := rawPwd.(string); ok {
					rec.Password = p
				}
			}
			m.links[slug] = rec
			w.WriteHeader(http.StatusCreated)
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
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(m.server.Close)
	return m
}

func TestSinkSync_ProfileUpdateAndDelete(t *testing.T) {
	inst := startTestMaster(t)
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})
	baseURL := inst.BaseURL()
	sink := newMockSinkServer(t, "sink-secret-token")

	// Enable Sink shortLink in settings.
	code, resp := doAdminJSON(t, baseURL, http.MethodPost, "/api/settings", map[string]any{
		"profileToken": "sub",
		"shortLink": map[string]any{
			"enabled":  true,
			"apiUrl":   sink.server.URL,
			"apiToken": "sink-secret-token",
		},
	})
	if code != http.StatusOK || resp["success"] != true {
		t.Fatalf("save sink settings failed: %d %+v", code, resp)
	}

	// Create two route plans + two users ("vip01" and "vip02").
	code, p1Resp := doAdminJSON(t, baseURL, http.MethodPost, "/api/profiles", map[string]any{"name": "VIP Profile"})
	if code != http.StatusCreated {
		t.Fatalf("create profile 1 failed: %d %+v", code, p1Resp)
	}
	p1ID := p1Resp["data"].(map[string]any)["id"].(string)

	code, p2Resp := doAdminJSON(t, baseURL, http.MethodPost, "/api/profiles", map[string]any{"name": "VIP2 Profile"})
	if code != http.StatusCreated {
		t.Fatalf("create profile 2 failed: %d %+v", code, p2Resp)
	}
	p2ID := p2Resp["data"].(map[string]any)["id"].(string)

	code, u1Resp := doAdminJSON(t, baseURL, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "VIP User",
		"kind":   "standard",
		"token":  "vip01",
		"planId": p1ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create user 1 failed: %d %+v", code, u1Resp)
	}
	u1ID := u1Resp["data"].(map[string]any)["user"].(map[string]any)["id"].(string)

	code, u2Resp := doAdminJSON(t, baseURL, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "VIP2 User",
		"kind":   "standard",
		"token":  "vip02",
		"planId": p2ID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create user 2 failed: %d %+v", code, u2Resp)
	}
	u2ID := u2Resp["data"].(map[string]any)["user"].(map[string]any)["id"].(string)

	// 1. Create universal short link saved to user 1.
	code, sl1 := doAdminJSON(t, baseURL, http.MethodPost, "/api/shortlink/create", map[string]any{
		"url":        "https://mihub.example.com/sub/vip01",
		"slug":       "vip-univ",
		"userId":     u1ID,
		"saveToUser": true,
	})
	if code != http.StatusOK || sl1["success"] != true {
		t.Fatalf("create sl1 failed: %d %+v", code, sl1)
	}

	// 2. Create Clash format short link for user 1 (saveToUser=false, still tracked!).
	code, sl2 := doAdminJSON(t, baseURL, http.MethodPost, "/api/shortlink/create", map[string]any{
		"url":        "https://mihub.example.com/sub/vip01?clash",
		"slug":       "vip-clash",
		"userId":     u1ID,
		"saveToUser": false,
	})
	if code != http.StatusOK || sl2["success"] != true {
		t.Fatalf("create sl2 failed: %d %+v", code, sl2)
	}

	// Verify creation contract: no comment sent, native tags=["mihub"].
	sink.mu.Lock()
	if len(sink.createdPaylds) != 2 {
		t.Fatalf("expected 2 create payloads, got %d", len(sink.createdPaylds))
	}
	for i, payload := range sink.createdPaylds {
		if _, hasComment := payload["comment"]; hasComment {
			t.Fatalf("create payload %d must not include comment: %+v", i, payload)
		}
		tags := mockExtractStringSlice(payload["tags"])
		if !slices.Equal(tags, []string{"mihub"}) {
			t.Fatalf("create payload %d expected tags=[mihub], got %+v", i, tags)
		}
	}
	if sink.links["vip-univ"].Comment != "" {
		t.Fatalf("expected empty comment on vip-univ, got %q", sink.links["vip-univ"].Comment)
	}

	// Simulate admin writing a human note & extra tag in Sink UI on vip-univ.
	u1Univ := sink.links["vip-univ"]
	u1Univ.Comment = "主力自用订阅"
	u1Univ.Tags = []string{"personal", "mihub"}
	sink.links["vip-univ"] = u1Univ

	// 3. Seed an untracked Sink link pointing to user 1 (with future expiration & masked password)
	// and an unrelated Sink link pointing to user 2 ("vip02").
	sink.links["vip-untracked"] = mockSinkRecord{
		Slug:       "vip-untracked",
		URL:        "https://mihub.example.com/sub/vip01/surge.conf?singbox=1",
		Comment:    "手动创建的订阅短链",
		Expiration: 1893456000,
		Password:   "***masked***",
	}
	sink.links["vip2-keep"] = mockSinkRecord{
		Slug:    "vip2-keep",
		URL:     "https://mihub.example.com/sub/vip02",
		Comment: "用户2备注",
		Tags:    []string{"mihub"},
	}
	sink.mu.Unlock()

	// === Test A: Update user 1 token from "vip01" -> >48-char token with underscores ===
	longTok := "vip_long_token_exceeding_forty_eight_bytes_0123456789_abcd"
	code, patchResp := doAdminJSON(t, baseURL, http.MethodPatch, "/api/sub-users/"+u1ID, map[string]any{
		"token": longTok,
	})
	if code != http.StatusOK || patchResp["success"] != true {
		t.Fatalf("patch user token failed: %d %+v", code, patchResp)
	}
	if syncMap, _ := patchResp["shortLinkSync"].(map[string]any); syncMap == nil || syncMap["updated"] != float64(3) {
		t.Fatalf("expected shortLinkSync.updated=3 in patch member response, got %+v", patchResp["shortLinkSync"])
	}

	sink.mu.Lock()
	if got := sink.links["vip-univ"].URL; got != "https://mihub.example.com/sub/"+longTok {
		t.Fatalf("vip-univ url mismatch: %q", got)
	}
	if got := sink.links["vip-univ"].Comment; got != "主力自用订阅" {
		t.Fatalf("human comment on vip-univ must be preserved, got %q", got)
	}
	if !slices.Contains(sink.links["vip-univ"].Tags, "personal") || !slices.Contains(sink.links["vip-univ"].Tags, "mihub") {
		t.Fatalf("custom tags on vip-univ must be preserved, got %+v", sink.links["vip-univ"].Tags)
	}
	if got := sink.links["vip-clash"].URL; got != "https://mihub.example.com/sub/"+longTok+"?clash" {
		t.Fatalf("vip-clash url mismatch (query must be preserved): %q", got)
	}
	if got := sink.links["vip-untracked"].URL; got != "https://mihub.example.com/sub/"+longTok+"/surge.conf?singbox=1" {
		t.Fatalf("vip-untracked url mismatch: %q", got)
	}
	if sink.links["vip-untracked"].Comment != "手动创建的订阅短链" {
		t.Fatalf("human comment on vip-untracked must be preserved, got %q", sink.links["vip-untracked"].Comment)
	}
	if !slices.Contains(sink.links["vip-untracked"].Tags, "mihub") {
		t.Fatalf("untracked link should gain mihub tag on edit, got %+v", sink.links["vip-untracked"].Tags)
	}
	if sink.links["vip-untracked"].Expiration != 1893456000 {
		t.Fatalf("expected vip-untracked expiration preserved, got %d", sink.links["vip-untracked"].Expiration)
	}
	if sink.links["vip-untracked"].Password != "***masked***" {
		t.Fatalf("expected stored password preserved on vip-untracked, got %q", sink.links["vip-untracked"].Password)
	}
	for _, p := range sink.editedPaylds {
		if _, hasPwd := p["password"]; hasPwd {
			t.Fatalf("edit payload must not echo masked password: %+v", p)
		}
	}
	if got := sink.links["vip2-keep"].URL; got != "https://mihub.example.com/sub/vip02" {
		t.Fatalf("vip2-keep should not be modified: %q", got)
	}
	if sink.searchCalls == 0 {
		t.Fatalf("expected Sink 0.4.1 /api/link/search to be called")
	}
	if sink.listCalls != 0 {
		t.Fatalf("expected zero /api/link/list calls during sync, got %d", sink.listCalls)
	}
	sink.mu.Unlock()

	// === Test B: Rotate user 1 token (from >48-char token) -> updates Sink short links without HTTP 400 ===
	code, rotResp := doAdminJSON(t, baseURL, http.MethodPost, "/api/sub-users/"+u1ID+"/rotate-token", nil)
	if code != http.StatusOK || rotResp["success"] != true {
		t.Fatalf("rotate-token failed: %d %+v", code, rotResp)
	}
	if syncMap, _ := rotResp["shortLinkSync"].(map[string]any); syncMap == nil || syncMap["updated"] != float64(3) {
		t.Fatalf("expected shortLinkSync.updated=3 in rotate-token response, got %+v", rotResp["shortLinkSync"])
	}
	rotatedTok := rotResp["data"].(map[string]any)["user"].(map[string]any)["token"].(string)
	if rotatedTok == "" || rotatedTok == longTok {
		t.Fatalf("expected rotated token distinct from %q, got %q", longTok, rotatedTok)
	}
	u1Tok := rotatedTok
	sink.mu.Lock()
	if got := sink.links["vip-univ"].URL; got != "https://mihub.example.com/sub/"+u1Tok {
		t.Fatalf("expected rotated token %q on vip-univ, got %q", u1Tok, got)
	}
	if got := sink.links["vip-univ"].Comment; got != "主力自用订阅" {
		t.Fatalf("human comment on vip-univ must survive rotate-token, got %q", got)
	}
	if got := sink.links["vip-untracked"].URL; got != "https://mihub.example.com/sub/"+u1Tok+"/surge.conf?singbox=1" {
		t.Fatalf("expected rotated token %q on vip-untracked, got %q", u1Tok, got)
	}
	sink.mu.Unlock()

	// === Test C: Update global profileToken ("sub" -> "feed") ===
	code, setResp := doAdminJSON(t, baseURL, http.MethodPost, "/api/settings", map[string]any{
		"profileToken": "feed",
	})
	if code != http.StatusOK || setResp["success"] != true {
		t.Fatalf("update settings failed: %d %+v", code, setResp)
	}
	sink.mu.Lock()
	if got := sink.links["vip-univ"].URL; got != "https://mihub.example.com/feed/"+u1Tok {
		t.Fatalf("expected profileToken updated on vip-univ, got %q", got)
	}
	if got := sink.links["vip-univ"].Comment; got != "主力自用订阅" {
		t.Fatalf("human comment on vip-univ must survive profileToken update, got %q", got)
	}
	if got := sink.links["vip2-keep"].URL; got != "https://mihub.example.com/feed/vip02" {
		t.Fatalf("expected profileToken updated on vip2-keep, got %q", got)
	}
	if got := sink.links["vip2-keep"].Comment; got != "用户2备注" {
		t.Fatalf("human comment on vip2-keep must be preserved, got %q", got)
	}
	sink.mu.Unlock()

	// === Test C2: Delete single tracked short link via POST /api/shortlink/delete ===
	code, delSingleResp := doAdminJSON(t, baseURL, http.MethodPost, "/api/shortlink/delete", map[string]any{
		"slug":   "vip-univ",
		"userId": u1ID,
	})
	if code != http.StatusOK || delSingleResp["success"] != true {
		t.Fatalf("delete single shortlink failed: %d %+v", code, delSingleResp)
	}
	if gotPrimary, _ := delSingleResp["shortLink"].(string); gotPrimary != sink.server.URL+"/vip-clash" {
		t.Fatalf("expected primary shortLink fallback to vip-clash, got %q", gotPrimary)
	}
	sink.mu.Lock()
	if _, exists := sink.links["vip-univ"]; exists {
		t.Fatalf("expected vip-univ deleted from Sink")
	}
	sink.mu.Unlock()

	// === Test D: Delete user 1 -> deletes remaining 2 short links, keeps user 2 ===
	code, delResp := doAdminJSON(t, baseURL, http.MethodDelete, "/api/sub-users/"+u1ID, nil)
	if code != http.StatusOK || delResp["success"] != true {
		t.Fatalf("delete user 1 failed: %d %+v", code, delResp)
	}
	if syncMap, _ := delResp["shortLinkSync"].(map[string]any); syncMap == nil || syncMap["deleted"] != float64(2) {
		t.Fatalf("expected shortLinkSync.deleted=2 in delete sub-user response, got %+v", delResp["shortLinkSync"])
	}
	sink.mu.Lock()
	for _, gone := range []string{"vip-univ", "vip-clash", "vip-untracked"} {
		if _, exists := sink.links[gone]; exists {
			t.Fatalf("expected slug %q deleted from Sink", gone)
		}
	}
	if _, exists := sink.links["vip2-keep"]; !exists {
		t.Fatalf("vip2-keep must remain in Sink")
	}
	if sink.listCalls != 0 {
		t.Fatalf("expected zero /api/link/list calls across all sync operations, got %d", sink.listCalls)
	}
	sink.mu.Unlock()

	// === Test E: Delete user 2 with Sink failure does not block local deletion ===
	sink.mu.Lock()
	sink.failDelete = true
	sink.mu.Unlock()

	code, del2Resp := doAdminJSON(t, baseURL, http.MethodDelete, "/api/sub-users/"+u2ID, nil)
	if code != http.StatusOK || del2Resp["success"] != true {
		t.Fatalf("delete user 2 should succeed even if Sink fails: %d %+v", code, del2Resp)
	}
	code, getU2Resp := doAdminJSON(t, baseURL, http.MethodGet, "/api/sub-users", nil)
	if code != http.StatusOK {
		t.Fatalf("list sub-users after delete failed: %d %+v", code, getU2Resp)
	}
	for _, raw := range getU2Resp["data"].([]any) {
		if raw.(map[string]any)["user"].(map[string]any)["id"] == u2ID {
			t.Fatalf("expected u2 deleted locally despite Sink failure")
		}
	}
}
