package repo_test

import (
	"context"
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
	recent, err := ar.QueryRecent(ctx, repo.AnalyticsQuery{Outcome: "blocked", Range: "24h", NowMs: now}, 10)
	if err != nil {
		t.Fatalf("QueryRecent blocked: %v", err)
	}
	if len(recent) != 1 || recent[0].ID != "ev-3" {
		t.Fatalf("unexpected blocked recent events: %+v", recent)
	}

	// Scoped clear
	if err := ar.Clear(ctx, "prof-2"); err != nil {
		t.Fatalf("Clear prof-2: %v", err)
	}
	afterClear, err := ar.QueryRecent(ctx, repo.AnalyticsQuery{Range: "24h", NowMs: now}, 10)
	if err != nil {
		t.Fatalf("QueryRecent after clear: %v", err)
	}
	if len(afterClear) != 2 {
		t.Fatalf("expected 2 events after clearing prof-2, got %d", len(afterClear))
	}

	// Prune maxRows=1
	if _, err := ar.Prune(ctx, 1, 30*24*time.Hour); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	afterPrune, _ := ar.QueryRecent(ctx, repo.AnalyticsQuery{Range: "24h", NowMs: now}, 10)
	if len(afterPrune) != 1 || afterPrune[0].ID != "ev-1" {
		t.Fatalf("expected newest ev-1 retained after prune(1), got %+v", afterPrune)
	}
}
