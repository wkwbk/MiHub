package subscription

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func openTestCacheAndData(t *testing.T) (*repo.CacheRepo, *repo.DataRepo) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return repo.NewCacheRepo(database), repo.NewDataRepo(database)
}

func TestSWRFreshStaleBackgroundSingleflightAndForceRefresh(t *testing.T) {
	ctx := context.Background()
	cacheRepo, dataRepo := openTestCacheAndData(t)

	var hits atomic.Int32
	var version atomic.Int32
	version.Store(1)

	var blockV2 atomic.Bool
	v2Started := make(chan struct{}, 1)
	releaseV2 := make(chan struct{})
	var closeV2Once sync.Once
	unblockV2 := func() {
		closeV2Once.Do(func() { close(releaseV2) })
	}
	t.Cleanup(unblockV2)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		v := version.Load()
		if v == 2 && blockV2.Load() {
			select {
			case v2Started <- struct{}{}:
			default:
			}
			<-releaseV2
		}
		raw := "trojan://pass@1.1.1.1:443#Node-V1"
		if v == 2 {
			raw = "trojan://pass@2.2.2.2:443#Node-V2"
		} else if v == 3 {
			raw = "trojan://pass@3.3.3.3:443#Node-V3"
		}
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(raw))))
	}))
	defer srv.Close()

	sub := map[string]any{
		"id":   "sub-swr-1",
		"name": "SWR Airport",
		"url":  srv.URL + "/sub",
	}
	if err := dataRepo.PutSubscription(ctx, sub); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}
	opts := FetchSubscriptionOptions{
		CacheTTL:       5 * time.Minute,
		StaleTTL:       1 * time.Hour,
		AllowPrivate:   true,
		PersistRuntime: true,
	}

	// 1. Cold miss: fetches v1 synchronously.
	r1 := ResolveSubscriptionWithCache(ctx, cacheRepo, dataRepo, sub, opts)
	if !r1.Success || r1.FromCache || r1.StaleRevalidating || hits.Load() != 1 {
		t.Fatalf("expected cold MISS v1 (hits=1), got success=%v fromCache=%v stale=%v hits=%d err=%s",
			r1.Success, r1.FromCache, r1.StaleRevalidating, hits.Load(), r1.Error)
	}

	// 2. Fresh HIT: 0 additional upstream calls.
	r2 := ResolveSubscriptionWithCache(ctx, cacheRepo, dataRepo, sub, opts)
	if !r2.Success || !r2.FromCache || r2.StaleRevalidating || hits.Load() != 1 {
		t.Fatalf("expected fresh HIT (hits=1), got fromCache=%v stale=%v hits=%d",
			r2.FromCache, r2.StaleRevalidating, hits.Load())
	}

	// 3. Age cache past 5m FreshTTL (still within 1h StaleTTL) in SQLite & L1.
	version.Store(2)
	cacheKey := repo.BuildSubscriptionNodeCacheKey("sub-swr-1")
	aged := cachedSubNodesPayload{
		Nodes:         r1.Nodes,
		NodeIRs:       r1.NodeIRs,
		NodeCount:     len(r1.NodeIRs),
		RealNodeCount: r1.RealNodeCount,
		UpdatedAt:     time.Now().Add(-10 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z"),
		CachedAtMs:    time.Now().Add(-10 * time.Minute).UnixMilli(),
	}
	expMs := time.Now().Add(1 * time.Hour).UnixMilli()
	if err := cacheRepo.PutJSON(ctx, cacheKey, aged, &expMs); err != nil {
		t.Fatalf("PutJSON aged: %v", err)
	}
	cacheRepo.RuntimeSet(repo.RuntimePrefixSubNodes+"sub-swr-1", &aged, time.Hour)

	// 10 concurrent stale reads must return immediately with Node-V1 while the single background v2 fetch is still blocked.
	blockV2.Store(true)
	var wg sync.WaitGroup
	results := make([]FetchSubscriptionResult, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = ResolveSubscriptionWithCache(ctx, cacheRepo, dataRepo, sub, opts)
		}(i)
	}
	wg.Wait()
	for i, rr := range results {
		if !rr.Success || !rr.FromCache || !rr.StaleRevalidating {
			t.Fatalf("caller %d expected stale HIT, got success=%v fromCache=%v stale=%v",
				i, rr.Success, rr.FromCache, rr.StaleRevalidating)
		}
		if len(rr.NodeIRs) == 0 || rr.NodeIRs[0].Name != "Node-V1" {
			t.Fatalf("caller %d expected Node-V1 stale data, got %+v", i, rr.NodeIRs)
		}
	}

	select {
	case <-v2Started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for background SWR refresh to hit upstream")
	}
	unblockV2()

	drainCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	DrainBackgroundRefreshes(drainCtx)

	if gotHits := hits.Load(); gotHits != 2 {
		t.Fatalf("expected exactly 1 coalesced background SWR refresh (total hits=2), got %d", gotHits)
	}

	// Next read sees fresh Node-V2 from L1 cache.
	r3 := ResolveSubscriptionWithCache(ctx, cacheRepo, dataRepo, sub, opts)
	if !r3.Success || !r3.FromCache || r3.StaleRevalidating || len(r3.NodeIRs) == 0 || r3.NodeIRs[0].Name != "Node-V2" {
		t.Fatalf("expected fresh HIT Node-V2 after SWR, got fromCache=%v stale=%v nodes=%+v",
			r3.FromCache, r3.StaleRevalidating, r3.NodeIRs)
	}

	// 4. ForceRefresh bypasses SWR and fetches v3 synchronously.
	version.Store(3)
	forceOpts := opts
	forceOpts.ForceRefresh = true
	r4 := ResolveSubscriptionWithCache(ctx, cacheRepo, dataRepo, sub, forceOpts)
	if !r4.Success || r4.FromCache || len(r4.NodeIRs) == 0 || r4.NodeIRs[0].Name != "Node-V3" || hits.Load() != 3 {
		t.Fatalf("expected synchronous ForceRefresh Node-V3 (hits=3), got fromCache=%v hits=%d nodes=%+v",
			r4.FromCache, hits.Load(), r4.NodeIRs)
	}
}

func TestSWRInFlightKeyDeduplicationDoesNotStarveSemaphore(t *testing.T) {
	ctx := context.Background()
	cacheRepo, dataRepo := openTestCacheAndData(t)

	fetcher := NewFetcher(2)
	t.Cleanup(func() { fetcher.DrainBackgroundRefreshes(nil) })

	var hitsA, hitsB atomic.Int32
	aStarted := make(chan struct{}, 1)
	releaseA := make(chan struct{})
	var closeAOnce sync.Once
	unblockA := func() { closeAOnce.Do(func() { close(releaseA) }) }
	t.Cleanup(unblockA)

	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsA.Add(1)
		select {
		case aStarted <- struct{}{}:
		default:
		}
		<-releaseA
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte("trojan://pass@1.1.1.1:443#SubA-V2"))))
	}))
	defer srvA.Close()

	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsB.Add(1)
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte("trojan://pass@2.2.2.2:443#SubB-V2"))))
	}))
	defer srvB.Close()

	seedStale := func(id, nodeName string) {
		t.Helper()
		ir := core.ParseURLToNodeIR("trojan://pass@9.9.9.9:443#"+nodeName, core.ParseNodeIROptions{})
		aged := cachedSubNodesPayload{
			Nodes:         []string{ir.SourceURL},
			NodeIRs:       []*core.NodeIR{ir},
			NodeCount:     1,
			RealNodeCount: 1,
			UpdatedAt:     time.Now().Add(-10 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z"),
			CachedAtMs:    time.Now().Add(-10 * time.Minute).UnixMilli(),
		}
		expMs := time.Now().Add(1 * time.Hour).UnixMilli()
		if err := cacheRepo.PutJSON(ctx, repo.BuildSubscriptionNodeCacheKey(id), aged, &expMs); err != nil {
			t.Fatalf("PutJSON aged %s: %v", id, err)
		}
		cacheRepo.RuntimeSet(repo.RuntimePrefixSubNodes+id, &aged, time.Hour)
	}

	subA := map[string]any{"id": "sub-sem-a", "name": "SubA", "url": srvA.URL + "/sub"}
	subB := map[string]any{"id": "sub-sem-b", "name": "SubB", "url": srvB.URL + "/sub"}
	seedStale("sub-sem-a", "SubA-V1")
	seedStale("sub-sem-b", "SubB-V1")

	opts := FetchSubscriptionOptions{
		CacheTTL:     5 * time.Minute,
		StaleTTL:     1 * time.Hour,
		AllowPrivate: true,
	}

	// 10 concurrent stale reads on subA must consume only 1 of the 2 swrSem slots.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := fetcher.ResolveWithCache(ctx, cacheRepo, dataRepo, subA, opts)
			if !res.Success || !res.StaleRevalidating {
				t.Errorf("expected stale HIT for subA, got %+v", res)
			}
		}()
	}
	wg.Wait()

	select {
	case <-aStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for subA SWR refresh to start")
	}

	// While subA is still blocked, subB must still acquire the remaining swrSem slot immediately.
	resB := fetcher.ResolveWithCache(ctx, cacheRepo, dataRepo, subB, opts)
	if !resB.Success || !resB.StaleRevalidating {
		t.Fatalf("expected stale HIT for subB, got %+v", resB)
	}

	deadline := time.Now().Add(5 * time.Second)
	for hitsB.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hitsB.Load() != 1 {
		t.Fatalf("expected subB SWR refresh not to be starved by subA burst (hitsB=1), got %d", hitsB.Load())
	}

	unblockA()
	drainCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	fetcher.DrainBackgroundRefreshes(drainCtx)

	if got := hitsA.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream SWR hit for subA, got %d", got)
	}
}

func TestSmartRetryClassification(t *testing.T) {
	ctx := context.Background()

	// 404 is deterministic and must NOT retry.
	var hits404 atomic.Int32
	srv404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits404.Add(1)
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv404.Close()

	r404 := FetchSubscription(ctx, map[string]any{"id": "s404", "url": srv404.URL}, FetchSubscriptionOptions{
		AllowPrivate: true,
		Timeout:      5 * time.Second,
	})
	if r404.Success || hits404.Load() != 1 {
		t.Fatalf("expected 404 fast-fail on attempt 1, got success=%v hits=%d", r404.Success, hits404.Load())
	}

	// 503 is transient and MUST retry and succeed.
	var hits503 atomic.Int32
	srv503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits503.Add(1) == 1 {
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte("trojan://pass@1.1.1.1:443#Recovered"))))
	}))
	defer srv503.Close()

	r503 := FetchSubscription(ctx, map[string]any{"id": "s503", "url": srv503.URL}, FetchSubscriptionOptions{
		AllowPrivate: true,
		Timeout:      5 * time.Second,
	})
	if !r503.Success || hits503.Load() != 2 {
		t.Fatalf("expected 503 to retry once and succeed (hits=2), got success=%v hits=%d err=%s",
			r503.Success, hits503.Load(), r503.Error)
	}
}

func TestL1CacheReturnsDeepClonedNodesAndNodeIRs(t *testing.T) {
	ctx := context.Background()
	cacheRepo, dataRepo := openTestCacheAndData(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte("vless://11111111-1111-1111-1111-111111111111@1.1.1.1:443#OrigNode"))))
	}))
	defer srv.Close()

	sub := map[string]any{
		"id":      "sub-clone-1",
		"name":    "CloneSub",
		"url":     srv.URL,
		"enabled": true,
	}
	opts := FetchSubscriptionOptions{
		AllowPrivate: true,
		Timeout:      5 * time.Second,
		CacheTTL:     5 * time.Minute,
	}

	_ = ResolveSubscriptionWithCache(ctx, cacheRepo, dataRepo, sub, opts)

	hit1 := ResolveSubscriptionWithCache(ctx, cacheRepo, dataRepo, sub, opts)
	if !hit1.FromCache || len(hit1.Nodes) != 1 || len(hit1.NodeIRs) != 1 {
		t.Fatalf("expected cached hit with 1 node, got %+v", hit1)
	}
	hit1.Nodes[0] = "mutated://url"
	hit1.NodeIRs[0].Name = "MutatedName"
	if hit1.UserInfo != nil {
		hit1.UserInfo["total"] = int64(999)
	}

	hit2 := ResolveSubscriptionWithCache(ctx, cacheRepo, dataRepo, sub, opts)
	if hit2.Nodes[0] == "mutated://url" {
		t.Fatalf("mutating hit1.Nodes corrupted L1 cache: %+v", hit2.Nodes)
	}
	if hit2.NodeIRs[0].Name != "OrigNode" {
		t.Fatalf("mutating hit1.NodeIRs corrupted L1 cache: got %q", hit2.NodeIRs[0].Name)
	}
}

func TestSingboxExtractProxyAndRenderOutputNodeIRFallback(t *testing.T) {
	ir := core.ParseURLToNodeIR("vless://11111111-1111-1111-1111-111111111111@1.1.1.1:443#IRNode", core.ParseNodeIROptions{})
	if ir == nil {
		t.Fatal("failed to parse test NodeIR")
	}

	// 1. RenderOutput with unknown target falls back to effectiveNodeList derived from NodeIRs.
	resUnknown := RenderOutput(RenderOutputOptions{
		TargetFormat: "unknown-client",
		NodeIRs:      []*core.NodeIR{ir},
	})
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(resUnknown.Content))
	if err != nil || !strings.Contains(string(decoded), "IRNode") {
		t.Fatalf("expected base64 effectiveNodeList fallback with IRNode, got %q (err=%v)", resUnknown.Content, err)
	}

	// 2. RenderOutput with singbox and only NodeIRs produces valid config, and ExtractProxySectionFromBuiltin excludes selector/urltest.
	resSB := RenderOutput(RenderOutputOptions{
		TargetFormat: "singbox",
		NodeIRs:      []*core.NodeIR{ir},
	})
	extracted := ExtractProxySectionFromBuiltin(resSB.Content, "singbox")
	if extracted == "" {
		t.Fatalf("expected non-empty extracted singbox proxies from:\n%s", resSB.Content)
	}
	var outbounds []map[string]any
	if err := json.Unmarshal([]byte(extracted), &outbounds); err != nil {
		t.Fatalf("unmarshal extracted proxies: %v\n%s", err, extracted)
	}
	for _, ob := range outbounds {
		typ, _ := ob["type"].(string)
		if typ == "selector" || typ == "urltest" || typ == "direct" || typ == "block" || typ == "dns" || typ == "reject" {
			t.Fatalf("ExtractProxySectionFromBuiltin should not include %q outbound: %+v", typ, ob)
		}
	}
}
