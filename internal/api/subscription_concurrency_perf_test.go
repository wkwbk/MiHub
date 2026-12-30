package api_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestConcurrentProfileUpdatesSWRRenderCacheGzipETagAndTelemetry(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	var upstreamHits atomic.Int32
	// Build enough nodes so Clash YAML output easily exceeds minGzipBytes (2048).
	var nodeLines []string
	for i := 0; i < 20; i++ {
		nodeLines = append(nodeLines, fmt.Sprintf("trojan://pass-%d@198.51.100.%d:443#HK-Perf-%02d", i, i+1, i))
	}
	rawBody := base64.StdEncoding.EncodeToString([]byte(strings.Join(nodeLines, "\n")))

	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=100000000; expire=4102444800")
		_, _ = w.Write([]byte(rawBody))
	}))
	defer upstreamSrv.Close()

	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})

	if code, _ := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken": "sub",
	}); code != http.StatusOK {
		t.Fatalf("settings patch failed: %d", code)
	}

	const numProfiles = 8
	subIDs := make([]string, numProfiles)
	profileIDs := make([]string, numProfiles)
	linkIDs := make([]string, numProfiles)
	for i := 0; i < numProfiles; i++ {
		code, subRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
			"name": fmt.Sprintf("Airport-%d", i),
			"url":  fmt.Sprintf("%s/sub/%d", upstreamSrv.URL, i),
		})
		if code != http.StatusCreated {
			t.Fatalf("create sub %d: %d %+v", i, code, subRes)
		}
		subIDs[i] = subRes["data"].(map[string]any)["id"].(string)

		linkID := fmt.Sprintf("perfprof-%d", i)
		code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
			"name":          fmt.Sprintf("PerfProfile-%d", i),
			"enabled":       true,
			"subscriptions": []string{subIDs[i]},
		})
		if code != http.StatusCreated {
			t.Fatalf("create profile %d: %d %+v", i, code, profRes)
		}
		profileIDs[i] = profRes["data"].(map[string]any)["id"].(string)
		code, uRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
			"email":  fmt.Sprintf("PerfUser-%d", i),
			"kind":   "public",
			"token":  linkID,
			"planId": profileIDs[i],
		})
		if code != http.StatusCreated {
			t.Fatalf("create user %d: %d %+v", i, code, uRes)
		}
		linkIDs[i] = linkID
	}

	// Prime all 8 profiles once.
	for i := 0; i < numProfiles; i++ {
		req, _ := http.NewRequest(http.MethodGet, base+"/sub/"+linkIDs[i]+"?target=clash", nil)
		req.Header.Set("User-Agent", "mihomo/1.19.0")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("prime profile %d: %v", i, err)
		}
		_, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("prime profile %d status=%d", i, resp.StatusCode)
		}
	}
	if upstreamHits.Load() != numProfiles {
		t.Fatalf("expected %d prime upstream hits, got %d", numProfiles, upstreamHits.Load())
	}

	// 1. Repeat concurrent burst hits always-on L1 render cache (even with subFetchMinInterval=0!).
	var wg sync.WaitGroup
	statuses := make([]string, numProfiles)
	etags := make([]string, numProfiles)
	for i := 0; i < numProfiles; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req, _ := http.NewRequest(http.MethodGet, base+"/sub/"+linkIDs[idx]+"?target=clash", nil)
			req.Header.Set("User-Agent", "mihomo/1.19.0")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Errorf("burst %d: %v", idx, err)
				return
			}
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("burst %d status=%d", idx, resp.StatusCode)
			}
			statuses[idx] = resp.Header.Get("X-Cache-Status")
			etags[idx] = resp.Header.Get("ETag")
		}(i)
	}
	wg.Wait()
	for i := 0; i < numProfiles; i++ {
		if statuses[i] != "HIT" {
			t.Fatalf("expected L1 render cache HIT for profile %d, got %q", i, statuses[i])
		}
	}
	if upstreamHits.Load() != numProfiles {
		t.Fatalf("expected 0 extra upstream hits on L1 HIT burst, got %d", upstreamHits.Load())
	}

	// 2. Verify gzip content negotiation + Vary: Accept-Encoding + ETag 304.
	reqGzip, _ := http.NewRequest(http.MethodGet, base+"/sub/"+linkIDs[0]+"?target=clash", nil)
	reqGzip.Header.Set("User-Agent", "mihomo/1.19.0")
	reqGzip.Header.Set("Accept-Encoding", "gzip")
	tr := &http.Transport{DisableCompression: true}
	defer tr.CloseIdleConnections()
	clientNoAutoGz := &http.Client{Transport: tr}
	respGz, err := clientNoAutoGz.Do(reqGzip)
	if err != nil {
		t.Fatalf("gzip GET: %v", err)
	}
	gzBytes, _ := io.ReadAll(respGz.Body)
	respGz.Body.Close()
	if respGz.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(respGz.Header.Get("Vary"), "Accept-Encoding") {
		t.Fatalf("expected gzip + Vary: Accept-Encoding, got ce=%q vary=%q",
			respGz.Header.Get("Content-Encoding"), respGz.Header.Get("Vary"))
	}
	gr, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	decompressed, _ := io.ReadAll(gr)
	_ = gr.Close()
	if !strings.Contains(string(decompressed), "HK-Perf-00") {
		t.Fatalf("decompressed gzip payload missing expected nodes")
	}

	req304, _ := http.NewRequest(http.MethodGet, base+"/sub/"+linkIDs[0]+"?target=clash", nil)
	req304.Header.Set("User-Agent", "mihomo/1.19.0")
	req304.Header.Set("If-None-Match", etags[0])
	resp304, err := http.DefaultClient.Do(req304)
	if err != nil {
		t.Fatalf("304 GET: %v", err)
	}
	resp304.Body.Close()
	if resp304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", resp304.StatusCode)
	}

	// 3. Linearizable read of write-behind usedCount before background flush (PerfUser-0 pulled 4 times: prime + burst + gzip + 304).
	_, membersRes := doAdminJSON(t, base, http.MethodGet, "/api/members?kind=public", nil)
	foundDC := int64(-1)
	for _, raw := range membersRes["data"].([]any) {
		it := raw.(map[string]any)
		subMap, _ := it["subscription"].(map[string]any)
		if subMap != nil && subMap["token"] == linkIDs[0] {
			if dc, ok := repo.ToInt64(subMap["usedCount"]); ok {
				foundDC = dc
			}
		}
	}
	if foundDC != 4 {
		t.Fatalf("expected linearizable usedCount=4 before flush, got %d", foundDC)
	}

	// 4. Verify concurrent unlimited temporary user write-behind vs limited maxUses=1 strict atomicity.

	// Unlimited temporary user (graceSeconds=0 so every pull counts): 6 concurrent pulls all succeed and overlay usedCount == 6 immediately.
	code, shUnlimRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":        "PerfUnlim",
		"kind":         "temporary",
		"token":        "perf-unlim",
		"graceSeconds": 0,
		"planId":       profileIDs[1],
	})
	if code != http.StatusCreated {
		t.Fatalf("create unlimited user: %d %+v", code, shUnlimRes)
	}
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest(http.MethodGet, base+"/sub/perf-unlim?target=nodes", nil)
			req.Header.Set("User-Agent", "v2rayN/7.23")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Errorf("unlim pull: %v", err)
				return
			}
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("unlim pull status=%d", resp.StatusCode)
			}
		}()
	}
	wg.Wait()
	_, shListRes := doAdminJSON(t, base, http.MethodGet, "/api/members?kind=temporary", nil)
	var unlimUsed int64 = -1
	for _, raw := range shListRes["data"].([]any) {
		sm := raw.(map[string]any)["subscription"].(map[string]any)
		if sm["token"] == "perf-unlim" {
			unlimUsed, _ = repo.ToInt64(sm["usedCount"])
		}
	}
	if unlimUsed != 6 {
		t.Fatalf("expected linearizable unlimited user usedCount=6, got %d", unlimUsed)
	}

	// Limited temporary user (maxUses=1, graceSeconds=0) even after priming L1 render cache: under 6 concurrent pulls, EXACTLY 1 succeeds!
	code, shLimRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":        "PerfLim1",
		"kind":         "temporary",
		"token":        "perf-lim1",
		"maxUses":      1,
		"graceSeconds": 0,
		"failAction":   "disguise",
		"planId":       profileIDs[2],
	})
	if code != http.StatusCreated {
		t.Fatalf("create limited share: %d %+v", code, shLimRes)
	}
	var limOK atomic.Int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest(http.MethodGet, base+"/sub/perf-lim1?target=nodes", nil)
			req.Header.Set("User-Agent", "v2rayN/7.23")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Errorf("lim pull: %v", err)
				return
			}
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				limOK.Add(1)
			}
		}()
	}
	wg.Wait()
	if limOK.Load() != 1 {
		t.Fatalf("expected strictly 1 allowed request on maxUses=1 share under burst, got %d", limOK.Load())
	}

	// Ensure background SWR refreshes drain cleanly before server close.
	inst.Router().DrainSubscriptionRefreshes(context.Background())
}
