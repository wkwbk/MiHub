package subscription_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

func TestFetcherInstancesIsolateSWRCancellationAndSingleflight(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "fetcher_test.db")
	database, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	cacheRepo := repo.NewCacheRepo(database)
	dataRepo := repo.NewDataRepo(database)

	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var reqCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
			_, _ = w.Write([]byte("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#Node1\n"))
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	sub := map[string]any{
		"id":      "sub-iso-1",
		"name":    "IsoSub",
		"url":     srv.URL + "/sub",
		"enabled": true,
	}

	// Seed a stale cached entry (older than CacheTTL=1ms, within StaleTTL=1h).

	seedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#SeedNode\n"))
	}))
	defer seedSrv.Close()
	subSeed := map[string]any{
		"id":      "sub-iso-1",
		"name":    "IsoSub",
		"url":     seedSrv.URL + "/sub",
		"enabled": true,
	}
	resSeed := subscription.NewFetcher(2).ResolveWithCache(ctx, cacheRepo, dataRepo, subSeed, subscription.FetchSubscriptionOptions{
		CacheTTL:     1 * time.Millisecond,
		StaleTTL:     time.Hour,
		AllowPrivate: true,
	})
	if !resSeed.Success {
		t.Fatalf("seed fetch failed: %s", resSeed.Error)
	}
	time.Sleep(15 * time.Millisecond)

	// f1 triggers an SWR background refresh that blocks on release; cancelling f1's Drain must not affect f2!
	f1 := subscription.NewFetcher(2)
	defer f1.DrainBackgroundRefreshes(nil)
	f2 := subscription.NewFetcher(2)

	r1 := f1.ResolveWithCache(ctx, cacheRepo, dataRepo, sub, subscription.FetchSubscriptionOptions{
		CacheTTL:     1 * time.Millisecond,
		StaleTTL:     time.Hour,
		AllowPrivate: true,
	})
	if !r1.Success || !r1.StaleRevalidating {
		t.Fatalf("expected stale cache hit with SWR revalidation on f1, got %+v", r1)
	}
	<-started

	// Trigger f2 singleflight on a different subscription ID synchronously against a second slow server.
	var f2Called atomic.Int32
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f2Called.Add(1)
		time.Sleep(40 * time.Millisecond)
		_, _ = w.Write([]byte("vless://22222222-2222-2222-2222-222222222222@5.6.7.8:443#F2Node\n"))
	}))
	defer srv2.Close()

	// Drain & cancel f1 immediately.
	drain1Ctx, drain1Cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer drain1Cancel()
	f1.DrainBackgroundRefreshes(drain1Ctx)

	// Meanwhile f2 must fetch cleanly without being cancelled by f1's drain!
	r2 := f2.ResolveWithCache(ctx, cacheRepo, dataRepo, map[string]any{
		"id":      "sub-iso-2",
		"name":    "IsoSub2",
		"url":     srv2.URL + "/sub2",
		"enabled": true,
	}, subscription.FetchSubscriptionOptions{
		AllowPrivate: true,
	})
	if !r2.Success || len(r2.Nodes) != 1 || f2Called.Load() != 1 {
		t.Fatalf("expected f2 isolated fetch to succeed cleanly, got %+v called=%d", r2, f2Called.Load())
	}

	// Verify template fetcher also honors 304 revalidation per Fetcher instance.
	var tplHits atomic.Int32
	tplSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := tplHits.Add(1)
		if n == 1 {
			w.Header().Set("ETag", `"tpl-v1"`)
			_, _ = w.Write([]byte("[custom]\nruleset=DIRECT,[]FINAL\n"))
			return
		}
		if r.Header.Get("If-None-Match") == `"tpl-v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer tplSrv.Close()

	tplRes, err := f2.FetchRemoteTemplateWithCache(ctx, cacheRepo, tplSrv.URL+"/tpl.ini", netutil.OutboundPolicy{AllowPrivate: true})
	if err != nil || tplRes.CacheStatus != "MISS" {
		t.Fatalf("expected MISS on first template fetch, got %+v err=%v", tplRes, err)
	}
	tplRes2, err := f2.FetchRemoteTemplateWithCache(ctx, cacheRepo, tplSrv.URL+"/tpl.ini", netutil.OutboundPolicy{AllowPrivate: true})
	if err != nil || tplRes2.CacheStatus != "HIT" {
		t.Fatalf("expected HIT on fresh template fetch, got %+v err=%v", tplRes2, err)
	}
}
