package api_test

import (
	"bytes"
	"encoding/json"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type releaseMockTransport struct {
	mu     sync.Mutex
	counts map[string]int
}

func (m *releaseMockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL.String()
	m.mu.Lock()
	m.counts[u]++
	m.mu.Unlock()

	var status = http.StatusOK
	var payload string

	switch {
	case strings.Contains(u, "/repos/SagerNet/sing-box/releases/latest"):
		payload = `{"tag_name":"v1.11.0","html_url":"https://github.com/SagerNet/sing-box/releases/tag/v1.11.0","published_at":"2026-01-01T00:00:00Z","name":"sing-box v1.11.0","body":"short notes"}`
	case strings.Contains(u, "/repos/hiddify/hiddify-next/releases/latest"):
		hugeBody := strings.Repeat("A", 25*1024)
		b, _ := json.Marshal(map[string]any{
			"tag_name":     "v2.5.7",
			"html_url":     "https://github.com/hiddify/hiddify-next/releases/tag/v2.5.7",
			"published_at": "2026-01-02T00:00:00Z",
			"name":         "Hiddify v2.5.7",
			"body":         hugeBody,
		})
		payload = string(b)
	case strings.Contains(u, "/repos/broken/repo/releases/latest"):
		status = http.StatusInternalServerError
		payload = `{"message":"boom"}`
	case strings.Contains(u, "itunes.apple.com/lookup?id=932747118&country=us"):
		payload = `{"results":[{"version":"2.2.58","trackViewUrl":"https://apps.apple.com/us/app/shadowrocket/id932747118","currentVersionReleaseDate":"2026-01-03T00:00:00Z","trackName":"Shadowrocket"}]}`
	case strings.Contains(u, "itunes.apple.com/lookup?id=1442620678&country=us"):
		payload = `{"results":[{"version":"6.0.0","trackViewUrl":"https://apps.apple.com/us/app/surge-6/id1442620678","currentVersionReleaseDate":"2026-01-04T00:00:00Z","trackName":"Surge"}]}`
	default:
		status = http.StatusNotFound
		payload = `{"message":"Not Found"}`
	}

	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(payload)),
		Request:    req,
	}, nil
}

func (m *releaseMockTransport) count(substr string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for k, v := range m.counts {
		if strings.Contains(k, substr) {
			total += v
		}
	}
	return total
}

func TestReleasesBatchDeduplicationCacheAndSlimPayload(t *testing.T) {
	inst := startBatch4App(t, "")
	mockTr := &releaseMockTransport{counts: make(map[string]int)}
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true, Transport: mockTr}})
	base := inst.BaseURL()

	// 1. Non-POST rejected with 405
	getResp, err := http.Get(base + "/api/releases/batch")
	if err != nil {
		t.Fatalf("GET /api/releases/batch: %v", err)
	}
	_ = getResp.Body.Close()
	if getResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/releases/batch status = %d, want 405", getResp.StatusCode)
	}

	// 2. Batch POST with duplicate repos, invalid inputs, broken repo, and mixed appStoreIds
	reqBody := map[string]any{
		"repos": []any{
			"SagerNet/sing-box",
			"SagerNet/sing-box",
			"hiddify/hiddify-next",
			"broken/repo",
			"invalid-repo-no-slash",
		},
		"appStoreIds": []any{
			map[string]any{"id": "932747118", "country": "US"},
			map[string]any{"id": "932747118", "country": "us"},
			"1442620678",
			"not-numeric",
		},
	}
	rawReq, _ := json.Marshal(reqBody)
	resp, err := http.Post(base+"/api/releases/batch", "application/json", bytes.NewReader(rawReq))
	if err != nil {
		t.Fatalf("POST /api/releases/batch: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/releases/batch status = %d, want 200", resp.StatusCode)
	}
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read batch response: %v", err)
	}
	if len(respBytes) > 4096 {
		t.Fatalf("expected slim batch response (<4KB, body stripped), got %d bytes", len(respBytes))
	}

	var parsed struct {
		Github   map[string]map[string]any `json:"github"`
		Appstore map[string]map[string]any `json:"appstore"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		t.Fatalf("unmarshal batch response: %v", err)
	}

	if got := parsed.Github["SagerNet/sing-box"]["tag_name"]; got != "v1.11.0" {
		t.Fatalf("sing-box tag_name = %v, want v1.11.0", got)
	}
	hiddifyEntry := parsed.Github["hiddify/hiddify-next"]
	if hiddifyEntry["tag_name"] != "v2.5.7" {
		t.Fatalf("hiddify tag_name = %v, want v2.5.7", hiddifyEntry["tag_name"])
	}
	if _, hasBody := hiddifyEntry["body"]; hasBody {
		t.Fatalf("expected batch response to omit 'body' field")
	}
	if _, hasBroken := parsed.Github["broken/repo"]; hasBroken {
		t.Fatalf("expected failing upstream repo to be omitted without failing batch")
	}
	if got := parsed.Appstore["us:932747118"]["tag_name"]; got != "2.2.58" {
		t.Fatalf("appstore us:932747118 tag_name = %v, want 2.2.58", got)
	}
	if got := parsed.Appstore["us:1442620678"]["tag_name"]; got != "6.0.0" {
		t.Fatalf("appstore us:1442620678 tag_name = %v, want 6.0.0", got)
	}

	if c := mockTr.count("SagerNet/sing-box"); c != 1 {
		t.Fatalf("expected 1 upstream call for SagerNet/sing-box, got %d", c)
	}
	if c := mockTr.count("id=932747118"); c != 1 {
		t.Fatalf("expected 1 upstream call for 932747118, got %d", c)
	}

	// 3. Second batch call should hit cache with 0 additional upstream requests for cached items
	reqBody2, _ := json.Marshal(map[string]any{
		"repos":       []string{"SagerNet/sing-box", "hiddify/hiddify-next"},
		"appStoreIds": []map[string]string{{"id": "932747118", "country": "us"}},
	})
	resp2, err := http.Post(base+"/api/releases/batch", "application/json", bytes.NewReader(reqBody2))
	if err != nil {
		t.Fatalf("second POST /api/releases/batch: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("second POST status = %d, want 200", resp2.StatusCode)
	}
	if c := mockTr.count("SagerNet/sing-box"); c != 1 {
		t.Fatalf("expected cached SagerNet/sing-box (still 1 call), got %d", c)
	}
	if c := mockTr.count("hiddify/hiddify-next"); c != 1 {
		t.Fatalf("expected cached hiddify-next (still 1 call), got %d", c)
	}

	// 4. Single GET /api/github/release still returns full 'body' from shared cache
	singleResp, err := http.Get(base + "/api/github/release?repo=hiddify/hiddify-next")
	if err != nil {
		t.Fatalf("GET /api/github/release: %v", err)
	}
	defer singleResp.Body.Close()
	if singleResp.Header.Get("X-Cache-Status") != "HIT" {
		t.Fatalf("expected X-Cache-Status=HIT on single endpoint, got %q", singleResp.Header.Get("X-Cache-Status"))
	}
	if singleResp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("expected Cache-Control=no-cache on single endpoint, got %q", singleResp.Header.Get("Cache-Control"))
	}
	var singleData map[string]any
	if err := json.NewDecoder(singleResp.Body).Decode(&singleData); err != nil {
		t.Fatalf("decode single release: %v", err)
	}
	if bodyStr, _ := singleData["body"].(string); len(bodyStr) != 25*1024 {
		t.Fatalf("expected single endpoint to preserve full body (%d bytes), got %d", 25*1024, len(bodyStr))
	}

	// 5. Unauthenticated ?refresh=1 cannot bypass backend cache
	pubRefreshResp, err := http.Get(base + "/api/github/release?repo=hiddify/hiddify-next&refresh=1")
	if err != nil {
		t.Fatalf("GET /api/github/release?refresh=1: %v", err)
	}
	_ = pubRefreshResp.Body.Close()
	if pubRefreshResp.Header.Get("X-Cache-Status") != "HIT" {
		t.Fatalf("expected unauthenticated refresh to stay HIT, got %q", pubRefreshResp.Header.Get("X-Cache-Status"))
	}
	if c := mockTr.count("hiddify/hiddify-next"); c != 1 {
		t.Fatalf("expected unauthenticated refresh to make 0 upstream calls (still 1), got %d", c)
	}

	// 6. Authenticated admin ?refresh=1 bypasses backend cache
	adminReq, err := http.NewRequest(http.MethodGet, base+"/api/github/release?repo=hiddify/hiddify-next&refresh=1", nil)
	if err != nil {
		t.Fatalf("build admin refresh req: %v", err)
	}
	adminReq.Header.Set("Authorization", "Bearer test-desktop-token")
	adminResp, err := http.DefaultClient.Do(adminReq)
	if err != nil {
		t.Fatalf("admin GET /api/github/release?refresh=1: %v", err)
	}
	_ = adminResp.Body.Close()
	if adminResp.StatusCode != http.StatusOK {
		t.Fatalf("admin refresh status = %d, want 200", adminResp.StatusCode)
	}
	if adminResp.Header.Get("X-Cache-Status") != "MISS" {
		t.Fatalf("expected admin refresh X-Cache-Status=MISS, got %q", adminResp.Header.Get("X-Cache-Status"))
	}
	if adminResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("expected admin refresh Cache-Control=no-store, got %q", adminResp.Header.Get("Cache-Control"))
	}
	if c := mockTr.count("hiddify/hiddify-next"); c != 2 {
		t.Fatalf("expected admin refresh to trigger upstream fetch (count=2), got %d", c)
	}
}
