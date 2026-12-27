package repo_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/repo"
)

func TestAnalyticsRepoInsertQueryPruneAndClear(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	ar := repo.NewAnalyticsRepo(database)

	now := time.Now().UnixMilli()
	events := []repo.AnalyticsEvent{
		{
			ID:           "ev-1",
			TsMs:         now - 2*60*1000, // 2m ago (inside 5m & 1h)
			ProfileID:    "prof-1",
			ProfileName:  "AirportOne",
			AccessType:   "profile",
			Outcome:      "allowed",
			HTTPStatus:   200,
			VisitorHash:  "v1",
			ClientIP:     "1.2.3.4",
			CountryCode:  "CN",
			Country:      "China",
			City:         "Shanghai",
			Lat:          31.2304,
			Lon:          121.4737,
			Timezone:     "Asia/Shanghai",
			ClientKind:   "proxy",
			ClientName:   "Clash Verge",
			BrowserType:  "Proxy Client",
			OS:           "Windows",
			Device:       "Windows PC",
			DeviceType:   "Desktop",
			RefererHost:  "",
			Language:     "",
			TargetFormat: "clash",
			DurationMs:   45,
			NodeCount:    20,
		},
		{
			ID:           "ev-2",
			TsMs:         now - 30*60*1000, // 30m ago (inside 1h, outside 5m)
			ProfileID:    "prof-1",
			ProfileName:  "AirportOne",
			AccessType:   "portal",
			Outcome:      "allowed",
			HTTPStatus:   200,
			VisitorHash:  "v2",
			ClientIP:     "8.8.8.8",
			CountryCode:  "US",
			Country:      "United States",
			City:         "Los Angeles",
			Lat:          34.0522,
			Lon:          -118.2437,
			Timezone:     "America/Los_Angeles",
			ClientKind:   "browser",
			ClientName:   "Chrome",
			Browser:      "Chrome",
			BrowserType:  "Desktop Browser",
			OS:           "macOS",
			Device:       "Mac",
			DeviceType:   "Desktop",
			RefererHost:  "t.me",
			Language:     "en-US",
			TargetFormat: "portal",
			DurationMs:   15,
			NodeCount:    20,
		},
		{
			ID:           "ev-3",
			TsMs:         now - 3*60*60*1000, // 3h ago
			ProfileID:    "prof-2",
			ProfileName:  "AirportTwo",
			AccessType:   "profile",
			Outcome:      "blocked",
			RejectReason: "crawler_blocked",
			HTTPStatus:   404,
			VisitorHash:  "v3",
			ClientIP:     "1.2.3.5",
			CountryCode:  "CN",
			Country:      "China",
			City:         "Beijing",
			Lat:          39.9042,
			Lon:          116.4074,
			Timezone:     "Asia/Shanghai",
			ClientKind:   "bot",
			ClientName:   "Baiduspider",
			Browser:      "Baiduspider",
			BrowserType:  "Crawler / Bot",
			OS:           "Unknown",
			Device:       "Bot",
			DeviceType:   "Bot",
			DurationMs:   0,
		},
	}

	if err := ar.InsertBatch(ctx, events); err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}

	// Global 24h summary
	summary, err := ar.QuerySummary(ctx, repo.AnalyticsQuery{Range: "24h", NowMs: now})
	if err != nil {
		t.Fatalf("QuerySummary global: %v", err)
	}
	if summary.Overview.TotalVisits != 3 || summary.Overview.UniqueVisitors != 3 {
		t.Fatalf("unexpected total/uv: %+v", summary.Overview)
	}
	if summary.Overview.RealtimeVisits5m != 1 || summary.Overview.RealtimeVisits1h != 2 {
		t.Fatalf("unexpected realtime 5m/1h: %+v", summary.Overview)
	}
	if summary.Overview.AllowedVisits != 2 || summary.Overview.BlockedVisits != 1 {
		t.Fatalf("unexpected allowed/blocked: %+v", summary.Overview)
	}
	if summary.Overview.TopCountryCode != "CN" || summary.Overview.TopCountryVisits != 2 {
		t.Fatalf("unexpected top country: %+v", summary.Overview)
	}
	if len(summary.Timeseries) < 24 {
		t.Fatalf("expected >= 24 hourly buckets in 24h range, got %d", len(summary.Timeseries))
	}
	if len(summary.Breakdowns.RejectReasons) != 1 || summary.Breakdowns.RejectReasons[0].Key != "crawler_blocked" {
		t.Fatalf("unexpected rejectReasons breakdown: %+v", summary.Breakdowns.RejectReasons)
	}
	if len(summary.Breakdowns.Referers) == 0 || len(summary.Breakdowns.Languages) == 0 || len(summary.Breakdowns.Timezones) == 0 {
		t.Fatalf("expected referers/languages/timezones populated: %+v", summary.Breakdowns)
	}
	if len(summary.Breakdowns.Clients) != 1 || summary.Breakdowns.Clients[0].Key != "Clash Verge" {
		t.Fatalf("expected Clients breakdown to include only proxy clients (Clash Verge), got %+v", summary.Breakdowns.Clients)
	}
	if len(summary.Breakdowns.Browsers) != 1 || summary.Breakdowns.Browsers[0].Key != "Chrome" {
		t.Fatalf("expected Browsers breakdown to include only real browsers (Chrome), got %+v", summary.Breakdowns.Browsers)
	}

	// Profile-scoped summary
	p1Sum, err := ar.QuerySummary(ctx, repo.AnalyticsQuery{ProfileID: "prof-1", Range: "24h", NowMs: now})
	if err != nil {
		t.Fatalf("QuerySummary prof-1: %v", err)
	}
	if p1Sum.Overview.TotalVisits != 2 || p1Sum.Overview.BlockedVisits != 0 {
		t.Fatalf("unexpected prof-1 summary: %+v", p1Sum.Overview)
	}

	// Geo aggregation
	geoRes, err := ar.QueryGeo(ctx, repo.AnalyticsQuery{Range: "24h", NowMs: now})
	if err != nil {
		t.Fatalf("QueryGeo: %v", err)
	}
	if len(geoRes.Countries) != 2 || len(geoRes.Cities) != 3 {
		t.Fatalf("unexpected geo result: %+v", geoRes)
	}

	// Recent events
	recentPage, err := ar.QueryEvents(ctx, repo.AnalyticsQuery{Outcome: "blocked", Range: "24h", NowMs: now}, repo.AnalyticsEventsQueryOptions{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("QueryEvents blocked: %v", err)
	}
	if len(recentPage.Items) != 1 || recentPage.Items[0].ID != "ev-3" {
		t.Fatalf("unexpected blocked events: %+v", recentPage)
	}

	// Scoped clear
	if err := ar.Clear(ctx, "prof-2"); err != nil {
		t.Fatalf("Clear prof-2: %v", err)
	}
	afterClear, err := ar.QueryEvents(ctx, repo.AnalyticsQuery{Range: "24h", NowMs: now}, repo.AnalyticsEventsQueryOptions{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("QueryEvents after clear: %v", err)
	}
	if len(afterClear.Items) != 2 {
		t.Fatalf("expected 2 events after clearing prof-2, got %d", len(afterClear.Items))
	}

	// Prune maxRows=1
	if _, err := ar.Prune(ctx, 1, 30*24*time.Hour); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	afterPrune, _ := ar.QueryEvents(ctx, repo.AnalyticsQuery{Range: "24h", NowMs: now}, repo.AnalyticsEventsQueryOptions{Page: 1, PageSize: 10})
	if len(afterPrune.Items) != 1 || afterPrune.Items[0].ID != "ev-1" {
		t.Fatalf("expected newest ev-1 retained after prune(1), got %+v", afterPrune)
	}
}

func TestAnalyticsRepoQueryEventsRetentionClearScopedAndBackup(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	ar := repo.NewAnalyticsRepo(database)

	maxRows, maxAge := repo.ResolveAnalyticsRetention(map[string]any{
		"accessLogMaxEntries":    5000,
		"accessLogRetentionDays": 15,
	})
	if maxRows != repo.DefaultMaxAnalyticsEvents {
		t.Fatalf("expected maxRows=%d ignoring legacy accessLogMaxEntries, got %d", repo.DefaultMaxAnalyticsEvents, maxRows)
	}
	if maxAge != 15*24*time.Hour {
		t.Fatalf("expected maxAge=15d, got %v", maxAge)
	}

	now := time.Now().UnixMilli()
	events := []repo.AnalyticsEvent{
		{
			ID:           "qe-1",
			TsMs:         now - 45*24*time.Hour.Milliseconds(), // older than 30d
			ProfileID:    "p1",
			ProfileName:  "Alpha",
			ShareID:      "sh-1",
			ShareRemark:  "VIP-Alice",
			AccessType:   "share",
			Outcome:      "allowed",
			HTTPStatus:   200,
			ClientIP:     "10.0.0.1",
			ClientKind:   "proxy",
			ClientName:   "Clash",
			TargetFormat: "clash",
			SourceCount:  3,
			SuccessCount: 2,
			FailCount:    1,
		},
		{
			ID:           "qe-2",
			TsMs:         now - 1000,
			ProfileID:    "p1",
			ProfileName:  "Alpha",
			AccessType:   "profile",
			Outcome:      "blocked",
			RejectReason: "rate_limited",
			HTTPStatus:   429,
			ClientIP:     "10.0.0.2",
			ClientKind:   "proxy",
			ClientName:   "Shadowrocket",
		},
		{
			ID:           "qe-3",
			TsMs:         now - 500,
			ProfileID:    "p2",
			ProfileName:  "Beta",
			AccessType:   "profile",
			Outcome:      "allowed",
			HTTPStatus:   200,
			ClientIP:     "10.0.0.3",
			ClientKind:   "proxy",
			ClientName:   "Mihomo",
			SourceCount:  1,
			SuccessCount: 1,
			FailCount:    0,
		},
	}
	if err := ar.InsertBatch(ctx, events); err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}

	// Range="all" + partial outcome filter finds qe-1 even though > 30d old
	partialPage, err := ar.QueryEvents(ctx, repo.AnalyticsQuery{Range: "all", Outcome: "partial", NowMs: now}, repo.AnalyticsEventsQueryOptions{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("QueryEvents partial: %v", err)
	}
	if partialPage.Total != 1 || len(partialPage.Items) != 1 || partialPage.Items[0].ID != "qe-1" {
		t.Fatalf("expected qe-1 for partial outcome, got %+v", partialPage)
	}
	if partialPage.Items[0].SourceCount != 3 || partialPage.Items[0].SuccessCount != 2 || partialPage.Items[0].FailCount != 1 {
		t.Fatalf("expected source counts preserved, got %+v", partialPage.Items[0])
	}

	// ShareMode + RejectReason + Search
	shPage, err := ar.QueryEvents(ctx, repo.AnalyticsQuery{Range: "all", NowMs: now}, repo.AnalyticsEventsQueryOptions{ShareMode: "shares", Search: "vip-alice", Page: 1, PageSize: 10})
	if err != nil || shPage.Total != 1 || shPage.Items[0].ID != "qe-1" {
		t.Fatalf("expected qe-1 for shareMode+search, got %+v err=%v", shPage, err)
	}
	blkPage, err := ar.QueryEvents(ctx, repo.AnalyticsQuery{Range: "all", Outcome: "blocked", NowMs: now}, repo.AnalyticsEventsQueryOptions{RejectReason: "rate_limited", Page: 1, PageSize: 10})
	if err != nil || blkPage.Total != 1 || blkPage.Items[0].ID != "qe-2" {
		t.Fatalf("expected qe-2 for rejectReason, got %+v err=%v", blkPage, err)
	}

	// Pagination check
	paged, err := ar.QueryEvents(ctx, repo.AnalyticsQuery{Range: "all", NowMs: now}, repo.AnalyticsEventsQueryOptions{Page: 2, PageSize: 2})
	if err != nil || paged.Total != 3 || paged.TotalPages != 2 || len(paged.Items) != 1 || paged.Items[0].ID != "qe-1" {
		t.Fatalf("unexpected page 2 result: %+v err=%v", paged, err)
	}

	// ListAll + ReplaceAllInTx + ClearScoped by profileName
	allEvents, err := ar.ListAll(ctx)
	if err != nil || len(allEvents) != 3 {
		t.Fatalf("ListAll: len=%d err=%v", len(allEvents), err)
	}
	if err := ar.ClearScoped(ctx, "", "Beta"); err != nil {
		t.Fatalf("ClearScoped Beta: %v", err)
	}
	afterBeta, _ := ar.ListAll(ctx)
	if len(afterBeta) != 2 {
		t.Fatalf("expected 2 events after ClearScoped(Beta), got %d", len(afterBeta))
	}
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return ar.ReplaceAllInTx(txCtx, tx, allEvents)
	}); err != nil {
		t.Fatalf("ReplaceAllInTx: %v", err)
	}
	restored, err := ar.ListAll(ctx)
	if err != nil || len(restored) != 3 {
		t.Fatalf("expected 3 events after ReplaceAllInTx, got len=%d err=%v", len(restored), err)
	}
}

func TestAnalyticsRepoMergesCountryAndProfileLabelVariants(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	ar := repo.NewAnalyticsRepo(database)

	now := time.Now().UnixMilli()
	events := []repo.AnalyticsEvent{
		{
			ID:          "m-1",
			TsMs:        now - 10_000,
			ProfileID:   "prof-1",
			ProfileName: "Alpha",
			AccessType:  "profile",
			Outcome:     "allowed",
			HTTPStatus:  200,
			VisitorHash: "v1",
			CountryCode: "CN",
			Country:     "",
		},
		{
			ID:          "m-2",
			TsMs:        now - 5_000,
			ProfileID:   "prof-1",
			ProfileName: "Alpha Renamed",
			AccessType:  "profile",
			Outcome:     "allowed",
			HTTPStatus:  200,
			VisitorHash: "v2",
			CountryCode: "CN",
			Country:     "China",
		},
		{
			ID:          "m-3",
			TsMs:        now - 2_000,
			ProfileID:   "prof-1",
			ProfileName: "Alpha",
			AccessType:  "profile",
			Outcome:     "blocked",
			HTTPStatus:  403,
			VisitorHash: "v1",
			CountryCode: "cn",
			Country:     "",
		},
	}

	if err := ar.InsertBatch(ctx, events); err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}

	summary, err := ar.QuerySummary(ctx, repo.AnalyticsQuery{Range: "24h", NowMs: now})
	if err != nil {
		t.Fatalf("QuerySummary: %v", err)
	}

	if len(summary.Breakdowns.Countries) != 1 {
		t.Fatalf("expected 1 merged country row, got %+v", summary.Breakdowns.Countries)
	}
	cn := summary.Breakdowns.Countries[0]
	if cn.Key != "CN" || cn.Label != "China" || cn.Count != 3 || cn.Visitors != 2 {
		t.Fatalf("unexpected merged country row: %+v", cn)
	}

	if len(summary.Breakdowns.Profiles) != 1 {
		t.Fatalf("expected 1 merged profile row, got %+v", summary.Breakdowns.Profiles)
	}
	if summary.Breakdowns.Profiles[0].Key != "prof-1" || summary.Breakdowns.Profiles[0].Count != 3 {
		t.Fatalf("unexpected merged profile row: %+v", summary.Breakdowns.Profiles[0])
	}

	geoRes, err := ar.QueryGeo(ctx, repo.AnalyticsQuery{Range: "24h", NowMs: now})
	if err != nil {
		t.Fatalf("QueryGeo: %v", err)
	}
	if len(geoRes.Countries) != 1 {
		t.Fatalf("expected 1 geo country row, got %+v", geoRes.Countries)
	}
	gc := geoRes.Countries[0]
	if gc.Code != "CN" || gc.Name != "China" || gc.Visits != 3 || gc.Visitors != 2 {
		t.Fatalf("unexpected geo country row: %+v", gc)
	}
}
