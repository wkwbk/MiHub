package subscription

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

func openSubTestDB(t *testing.T) *repo.CacheRepo {
	t.Helper()
	database, err := db.Open(context.Background(), t.TempDir()+"/test.db")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return repo.NewCacheRepo(database)
}

func TestTransformPlanAndExtractList(t *testing.T) {
	settingsMain := map[string]any{
		"transformMode": "smart",
		"enableUdp":     true,
		"smartPreset":   "balanced",
	}
	profile := map[string]any{
		"transformMode":  "template",
		"templateConfig": "custom:c1",
		"skipCertVerify": true,
	}
	plan := ResolveEffectiveTransformPlan(profile, settingsMain, nil, "clash-verge/v1.7.7")
	if plan.Mode != "template" || plan.TemplateSource.Kind != "custom" || plan.TemplateSource.Value != "c1" {
		t.Fatalf("unexpected template transform plan: %+v", plan)
	}
	if !plan.Flags.SkipCertVerify || !plan.Flags.EnableUdp {
		t.Fatalf("unexpected transform flags: %+v", plan.Flags)
	}
}

func TestFetchRemoteTemplateWithCacheLifecycle(t *testing.T) {
	cacheRepo := openSubTestDB(t)
	var reqCount int32
	var statusMode atomic.Int32 // 0 = 200 v1, 1 = 304, 2 = 500
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&reqCount, 1)
		switch statusMode.Load() {
		case 1:
			if r.Header.Get("If-None-Match") == `"v1-etag"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("unexpected"))
		case 2:
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Header().Set("ETag", `"v1-etag"`)
			_, _ = w.Write([]byte("proxies:\n  - name: demo\n"))
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	r1, err := FetchRemoteTemplateWithCache(ctx, cacheRepo, srv.URL+"/tpl.yaml", netutil.OutboundPolicy{AllowPrivate: true})
	if err != nil || r1.CacheStatus != "MISS" || !strings.Contains(r1.Content, "demo") {
		t.Fatalf("expected MISS on first fetch, got status=%q err=%v content=%q", r1.CacheStatus, err, r1.Content)
	}

	r2, err := FetchRemoteTemplateWithCache(ctx, cacheRepo, srv.URL+"/tpl.yaml", netutil.OutboundPolicy{AllowPrivate: true})
	if err != nil || r2.CacheStatus != "HIT" {
		t.Fatalf("expected HIT within fresh TTL, got status=%q err=%v", r2.CacheStatus, err)
	}
	if atomic.LoadInt32(&reqCount) != 1 {
		t.Fatalf("expected 1 upstream call on cache HIT, got %d", reqCount)
	}

	// Age cached entry past 5m fresh window (still within 24h stale window)
	sum := sha256.Sum256([]byte(srv.URL + "/tpl.yaml"))
	cacheKey := "transform_template_" + hex.EncodeToString(sum[:16])
	stalePayload := cachedTemplatePayload{
		Content:    r1.Content,
		ETag:       `"v1-etag"`,
		CachedAtMs: time.Now().Add(-10 * time.Minute).UnixMilli(),
	}
	_ = cacheRepo.PutJSON(ctx, cacheKey, stalePayload, nil)

	statusMode.Store(1)
	r3, err := FetchRemoteTemplateWithCache(ctx, cacheRepo, srv.URL+"/tpl.yaml", netutil.OutboundPolicy{AllowPrivate: true})
	if err != nil || r3.CacheStatus != "REVALIDATED" || !strings.Contains(r3.Content, "demo") {
		t.Fatalf("expected REVALIDATED on 304, got status=%q err=%v", r3.CacheStatus, err)
	}

	// Age again and return 500 -> STALE fallback
	_ = cacheRepo.PutJSON(ctx, cacheKey, stalePayload, nil)
	statusMode.Store(2)
	r4, err := FetchRemoteTemplateWithCache(ctx, cacheRepo, srv.URL+"/tpl.yaml", netutil.OutboundPolicy{AllowPrivate: true})
	if err != nil || r4.CacheStatus != "STALE" || !strings.Contains(r4.Content, "demo") {
		t.Fatalf("expected STALE fallback on 500, got status=%q err=%v", r4.CacheStatus, err)
	}
}

func TestClashYamlChainProxyAndSafeDnsUnwrap(t *testing.T) {
	nodeList := strings.Join([]string{
		"ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#HK-Relay",
		"trojan://secret@5.6.7.8:443?sni=jp.example.com#JP-Direct",
	}, "\n")
	tpl := `mixed-port: 7890
dns:
  enable: true
  nameserver:
    - https://dns.google/dns-query
x-mihub-chain-proxy:
  - group: "🇯🇵 JP"
    entry: "PROXY"
    prefix: "⛓️ "
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - 🇭🇰 HK-Relay
  - name: "🇯🇵 JP"
    type: select
    proxies:
      - 🇯🇵 JP-Direct
rules:
  - MATCH,PROXY
`
	overrideYAML := `dns:
  enable: true
  nameserver:
    - https://cloudflare-dns.com/dns-query
    - http://127.0.0.1:8053/dns-query
`
	res := RenderOutput(RenderOutputOptions{
		TargetFormat:     "clash",
		CombinedNodeList: nodeList,
		SubName:          "ChainTest",
		BuiltinOptions: BuiltinGeneratorOptions{
			CustomDnsOverride: overrideYAML,
		},
		TemplateSource: TemplateSourceDescriptor{Kind: "custom", Value: "c1"},
		TemplateText:   tpl,
	})
	if !strings.Contains(res.Content, "https://cloudflare-dns.com/dns-query") {
		t.Fatalf("expected custom DNS override unwrapped from dns: key:\n%s", res.Content)
	}
	if strings.Contains(res.Content, "127.0.0.1:8053") {
		t.Fatalf("expected unsafe loopback DNS stripped from output:\n%s", res.Content)
	}
	if !strings.Contains(res.Content, "dialer-proxy") {
		t.Fatalf("expected x-mihub-chain-proxy dialer-proxy materialized:\n%s", res.Content)
	}
}

func TestMultiSocksLiteAndExtractList(t *testing.T) {
	nodeList := strings.Join([]string{
		"ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#US-Node",
		"trojan://secret@5.6.7.8:443?sni=hk.example.com#HK-Manual",
	}, "\n")

	ms := &MultiSocksConfig{
		Enabled:   true,
		Lite:      true,
		StartPort: 42001,
		MaxPorts:  300,
		Listen:    "127.0.0.1",
	}
	res := RenderOutput(RenderOutputOptions{
		TargetFormat:     "clash",
		CombinedNodeList: nodeList,
		SubName:          "LiteSocks",
		BuiltinOptions: BuiltinGeneratorOptions{
			MultiSocks: ms,
		},
	})
	if !strings.Contains(res.Content, "port: 42001") || !strings.Contains(res.Content, "MATCH,DIRECT") || (!strings.Contains(res.Content, "find-process-mode: off") && !strings.Contains(res.Content, "find-process-mode: 'off'")) {
		t.Fatalf("expected lite multi-socks Clash config with port 42001, find-process-mode: off, and MATCH,DIRECT, got:\n%s", res.Content)
	}

	// List extraction on clash & singbox
	clashList := ExtractProxySectionFromBuiltin(res.Content, "clash")
	if !strings.Contains(clashList, "US-Node") || strings.Contains(clashList, "MATCH,DIRECT") {
		t.Fatalf("expected only proxy section extracted for ?list=true, got:\n%s", clashList)
	}

	sbRes := RenderOutput(RenderOutputOptions{
		TargetFormat:     "singbox",
		CombinedNodeList: nodeList,
		SubName:          "SBList",
	})
	sbList := ExtractProxySectionFromBuiltin(sbRes.Content, "singbox")
	var arr []map[string]any
	if err := json.Unmarshal([]byte(sbList), &arr); err != nil || len(arr) < 2 {
		t.Fatalf("expected singbox proxy array extraction, err=%v out=%s", err, sbList)
	}

	// Region overrides test
	irs := ParseNodeURLLines(nodeList, false)
	if len(irs) != 2 {
		t.Fatalf("expected 2 node lines")
	}
	grouped := GroupNodeLinesByRegion([]RegionGroupNode{
		{Name: core.ExtractName(irs[0]), Tag: core.ExtractName(irs[0])},
		{Name: core.ExtractName(irs[1]), Tag: core.ExtractName(irs[1])},
	}, []RegionOverrideRule{{Pattern: "US-Node", Region: "CustomUS"}})
	foundCustom := false
	for _, g := range grouped {
		if strings.Contains(g.Name, "CustomUS") && len(g.Nodes) == 1 {
			foundCustom = true
		}
	}
	if !foundCustom {
		t.Fatalf("expected regionOverride CustomUS bucket, got %+v", grouped)
	}
}

func TestDrainBackgroundRefreshesCancelsInFlightSWR(t *testing.T) {
	cacheRepo := openSubTestDB(t)
	started := make(chan struct{})
	canceled := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-started:
		default:
			close(started)
		}
		<-r.Context().Done()
		select {
		case <-canceled:
		default:
			close(canceled)
		}
	}))
	defer srv.Close()

	sub := map[string]any{
		"id":      "sub-swr-cancel",
		"name":    "SWR Cancel",
		"url":     srv.URL,
		"enabled": true,
	}
	cacheKey := repo.BuildSubscriptionNodeCacheKey("sub-swr-cancel")
	if err := cacheRepo.PutJSON(context.Background(), cacheKey, &cachedSubNodesPayload{
		Nodes:             []string{"vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#N1"},
		NodeCount:         1,
		RealNodeCount:     1,
		FilterFingerprint: computeFilterFingerprint(sub),
		CachedAtMs:        time.Now().Add(-10 * time.Minute).UnixMilli(),
	}, nil); err != nil {
		t.Fatalf("seed cache: %v", err)
	}

	res := ResolveSubscriptionWithCache(context.Background(), cacheRepo, nil, sub, FetchSubscriptionOptions{
		CacheTTL:     5 * time.Minute,
		StaleTTL:     time.Hour,
		AllowPrivate: true,
	})
	if !res.Success || !res.FromCache {
		t.Fatalf("expected cached stale result, got %+v", res)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SWR refresh to hit upstream")
	}

	drainCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	DrainBackgroundRefreshes(drainCtx)

	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected DrainBackgroundRefreshes to cancel in-flight SWR upstream request")
	}

	// Ensure the background goroutine finishes cleanly before defer srv.Close().
	DrainBackgroundRefreshes(nil)
}
