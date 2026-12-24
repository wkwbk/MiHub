package agent

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestGHProxyMutableTTLOversizeRejectionAndSingleflight(t *testing.T) {
	srv, err := NewMasterServer("tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	srv.ghProxy.maxAssetBytes = 32
	srv.ghProxy.mutableTTL = 10 * time.Minute

	var upstreamHits atomic.Int32
	var bodySeq atomic.Int32
	coalStarted := make(chan struct{}, 1)
	gate := make(chan struct{})
	var closeGateOnce sync.Once
	openGate := func() {
		closeGateOnce.Do(func() { close(gate) })
	}
	t.Cleanup(openGate)

	srv.SetOutboundPolicy(netutil.OutboundPolicy{
		AllowPrivate: true,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			upstreamHits.Add(1)
			switch r.URL.Path {
			case "/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat":
				seq := bodySeq.Add(1)
				payload := "geoip-v1"
				if seq > 1 {
					payload = "geoip-v2"
				}
				return &http.Response{
					StatusCode:    http.StatusOK,
					Header:        http.Header{"Content-Type": []string{"application/octet-stream"}},
					Body:          io.NopCloser(strings.NewReader(payload)),
					ContentLength: int64(len(payload)),
				}, nil
			case "/XTLS/Xray-core/releases/download/v1.0.0/oversize.zip":
				big := strings.Repeat("x", 64)
				return &http.Response{
					StatusCode:    http.StatusOK,
					Header:        http.Header{"Content-Type": []string{"application/zip"}},
					Body:          io.NopCloser(strings.NewReader(big)),
					ContentLength: -1, // chunked / unknown length to exercise LimitReader+1 overflow
				}, nil
			case "/XTLS/Xray-core/releases/download/v1.0.0/coalesce.zip":
				select {
				case coalStarted <- struct{}{}:
				default:
				}
				<-gate
				payload := "coalesced-ok"
				return &http.Response{
					StatusCode:    http.StatusOK,
					Header:        http.Header{"Content-Type": []string{"application/zip"}},
					Body:          io.NopCloser(strings.NewReader(payload)),
					ContentLength: int64(len(payload)),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("not found")),
				}, nil
			}
		}),
	})

	// 1. Mutable /releases/latest/* caches within TTL, then refreshes after TTL expiry.
	latestTarget := "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat"
	latestURL := "/api/v1/worker/gh-proxy/" + latestTarget
	rec1 := httptest.NewRecorder()
	srv.handleWorkerGitHubProxy(rec1, httptest.NewRequest(http.MethodGet, latestURL, nil))
	if rec1.Code != http.StatusOK || rec1.Body.String() != "geoip-v1" || rec1.Header().Get("X-MiHub-Cache") != "MISS" {
		t.Fatalf("expected MISS geoip-v1, got code=%d cache=%q body=%q", rec1.Code, rec1.Header().Get("X-MiHub-Cache"), rec1.Body.String())
	}

	rec2 := httptest.NewRecorder()
	srv.handleWorkerGitHubProxy(rec2, httptest.NewRequest(http.MethodGet, latestURL, nil))
	if rec2.Code != http.StatusOK || rec2.Body.String() != "geoip-v1" || rec2.Header().Get("X-MiHub-Cache") != "HIT" {
		t.Fatalf("expected HIT geoip-v1 within TTL, got code=%d cache=%q body=%q", rec2.Code, rec2.Header().Get("X-MiHub-Cache"), rec2.Body.String())
	}

	// Backdate cached file mtime past mutable TTL instead of sleeping for wall-clock expiry.
	latestCacheFile := filepath.Join(srv.ghProxy.dir, sha256Hex(latestTarget))
	expiredAt := time.Now().Add(-srv.ghProxy.mutableTTL - time.Second)
	if err := os.Chtimes(latestCacheFile, expiredAt, expiredAt); err != nil {
		t.Fatalf("os.Chtimes: %v", err)
	}
	rec3 := httptest.NewRecorder()
	srv.handleWorkerGitHubProxy(rec3, httptest.NewRequest(http.MethodGet, latestURL, nil))
	if rec3.Code != http.StatusOK || rec3.Body.String() != "geoip-v2" || rec3.Header().Get("X-MiHub-Cache") != "MISS" {
		t.Fatalf("expected MISS geoip-v2 after TTL, got code=%d cache=%q body=%q", rec3.Code, rec3.Header().Get("X-MiHub-Cache"), rec3.Body.String())
	}

	// 2. Oversized chunked response must fail with 502 and leave no cached file.
	overURL := "/api/v1/worker/gh-proxy/https://github.com/XTLS/Xray-core/releases/download/v1.0.0/oversize.zip"
	overRec := httptest.NewRecorder()
	srv.handleWorkerGitHubProxy(overRec, httptest.NewRequest(http.MethodGet, overURL, nil))
	if overRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for oversized asset, got %d", overRec.Code)
	}
	overCacheFile := filepath.Join(srv.ghProxy.dir, sha256Hex("https://github.com/XTLS/Xray-core/releases/download/v1.0.0/oversize.zip"))
	if _, statErr := os.Stat(overCacheFile); !os.IsNotExist(statErr) {
		t.Fatalf("oversized asset must not be committed to cache, statErr=%v", statErr)
	}

	// 3. Concurrent cold requests coalesce via singleflight.
	hitsBefore := upstreamHits.Load()
	coalURL := "/api/v1/worker/gh-proxy/https://github.com/XTLS/Xray-core/releases/download/v1.0.0/coalesce.zip"
	const workers = 5
	var wg sync.WaitGroup
	codes := make([]int, workers)
	bodies := make([]string, workers)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			rec := httptest.NewRecorder()
			srv.handleWorkerGitHubProxy(rec, httptest.NewRequest(http.MethodGet, coalURL, nil))
			codes[idx] = rec.Code
			bodies[idx] = rec.Body.String()
		}(i)
	}
	select {
	case <-coalStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for singleflight leader to start upstream fetch")
	}
	openGate()
	wg.Wait()

	if gotDelta := upstreamHits.Load() - hitsBefore; gotDelta != 1 {
		t.Fatalf("expected singleflight to coalesce 5 cold requests into 1 upstream hit, got %d", gotDelta)
	}
	for i := 0; i < workers; i++ {
		if codes[i] != http.StatusOK || bodies[i] != "coalesced-ok" {
			t.Fatalf("worker %d got code=%d body=%q", i, codes[i], bodies[i])
		}
	}
}
