package cron_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/cron"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

func setupCronTestEnv(t *testing.T) (*cron.Scheduler, *db.DB, *repo.SettingsRepo, *repo.CacheRepo, *repo.DataRepo, *repo.AnalyticsRepo, *repo.ErrorReportRepo, *events.Bus) {
	t.Helper()
	database, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)
	analytics := repo.NewAnalyticsRepo(database)
	errs := repo.NewErrorReportRepo(database)
	bus := events.NewBus(nil, 2, 16)

	sched := cron.NewScheduler(cron.Deps{
		DB:           database,
		Settings:     settings,
		Cache:        cache,
		Data:         data,
		Analytics:    analytics,
		ErrorReports: errs,
		Events:       bus,
	})
	return sched, database, settings, cache, data, analytics, errs, bus
}

func TestShouldRunSlot(t *testing.T) {
	cases := []struct {
		t      time.Time
		subs   bool
		backup bool
		maint  bool
	}{
		{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), true, false, false},
		{time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC), true, false, false},
		{time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC), false, true, false},
		{time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC), false, false, true},
		{time.Date(2026, 12, 1, 1, 15, 0, 0, time.UTC), false, false, false},
		{time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), false, false, false},
	}
	for _, tc := range cases {
		s, b, m := cron.ShouldRunSlot(tc.t)
		if s != tc.subs || b != tc.backup || m != tc.maint {
			t.Fatalf("ShouldRunSlot(%s) = (%v,%v,%v), want (%v,%v,%v)", tc.t.Format(time.RFC3339), s, b, m, tc.subs, tc.backup, tc.maint)
		}
	}
}

func TestShouldRunSubscriptionsInterval(t *testing.T) {
	cases := []struct {
		t        time.Time
		interval int
		want     bool
	}{
		{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 0, false},
		{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), -10, false},
		{time.Date(2026, 12, 1, 0, 30, 0, 0, time.UTC), 30, true},
		{time.Date(2026, 12, 1, 0, 15, 0, 0, time.UTC), 30, false},
		{time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC), 60, true},
		{time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC), 360, true},
		{time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), 360, false},
		{time.Date(2026, 12, 1, 0, 5, 0, 0, time.UTC), 1, true},  // clamped to 5m
		{time.Date(2026, 12, 1, 0, 3, 0, 0, time.UTC), 1, false}, // clamped to 5m
	}
	for _, tc := range cases {
		if got := cron.ShouldRunSubscriptionsInterval(tc.t, tc.interval); got != tc.want {
			t.Fatalf("ShouldRunSubscriptionsInterval(%s, %d) = %v, want %v", tc.t.Format(time.RFC3339), tc.interval, got, tc.want)
		}
	}
}

func TestRunMaintenancePruneOptimizeAndThrottle(t *testing.T) {
	ctx := context.Background()
	sched, database, _, cache, _, analytics, _, _ := setupCronTestEnv(t)

	nowMs := time.Now().UnixMilli()
	expiredAt := nowMs - 60_000
	futureAt := nowMs + 3_600_000
	if err := cache.PutJSON(ctx, "exp_1", map[string]any{"x": 1}, &expiredAt); err != nil {
		t.Fatalf("PutJSON expired: %v", err)
	}
	if err := cache.PutJSON(ctx, "live_1", map[string]any{"x": 2}, &futureAt); err != nil {
		t.Fatalf("PutJSON live: %v", err)
	}

	// Seed 5 recent + 1 stale (>30d) analytics events, and 105 error reports.
	staleTS := time.Now().Add(-35 * 24 * time.Hour).UnixMilli()
	seedEvents := make([]repo.AnalyticsEvent, 0, 6)
	seedEvents = append(seedEvents, repo.AnalyticsEvent{
		ID:         "stale_ev",
		TsMs:       staleTS,
		AccessType: "profile",
		Outcome:    "allowed",
		HTTPStatus: 200,
	})
	for i := 0; i < 5; i++ {
		seedEvents = append(seedEvents, repo.AnalyticsEvent{
			ID:         fmt.Sprintf("ev_%d", i),
			TsMs:       nowMs + int64(i),
			AccessType: "profile",
			Outcome:    "allowed",
			HTTPStatus: 200,
		})
	}
	if err := analytics.InsertBatch(ctx, seedEvents); err != nil {
		t.Fatalf("seed analytics: %v", err)
	}
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for i := 0; i < 105; i++ {
			if _, err := tx.ExecContext(txCtx, `INSERT INTO error_reports (id, timestamp, data) VALUES (?, ?, '{}')`, fmt.Sprintf("err_%d", i), nowMs+int64(i)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed errors: %v", err)
	}

	res, err := sched.RunMaintenance(ctx, false)
	if err != nil {
		t.Fatalf("RunMaintenance failed: %v", err)
	}
	if res["skipped"] != false || res["optimized"] != true {
		t.Fatalf("unexpected maintenance result: %#v", res)
	}
	if _, found, _ := cache.GetEntry(ctx, "exp_1"); found {
		t.Fatalf("expected exp_1 deleted")
	}
	if _, found, _ := cache.GetEntry(ctx, "live_1"); !found {
		t.Fatalf("expected live_1 preserved")
	}

	var evCnt, errCnt int
	_ = database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM sub_access_events`).Scan(&evCnt)
	_ = database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM error_reports`).Scan(&errCnt)
	if evCnt != 5 {
		t.Fatalf("expected sub_access_events pruned stale row leaving 5, got %d", evCnt)
	}
	if errCnt != 100 {
		t.Fatalf("expected error_reports pruned to 100, got %d", errCnt)
	}

	// Second non-forced run within 6h must be throttled.
	res2, err := sched.RunMaintenance(ctx, false)
	if err != nil {
		t.Fatalf("RunMaintenance 2nd call: %v", err)
	}
	if res2["skipped"] != true || res2["reason"] != "throttled" {
		t.Fatalf("expected throttled second call, got %#v", res2)
	}

	// Forced run bypasses throttle.
	res3, err := sched.RunMaintenance(ctx, true)
	if err != nil {
		t.Fatalf("RunMaintenance forced call: %v", err)
	}
	if res3["skipped"] != false || res3["forced"] != true {
		t.Fatalf("expected forced bypass, got %#v", res3)
	}
}

func TestRunSubscriptionsAndStartStop(t *testing.T) {
	ctx := context.Background()
	sched, _, settings, _, data, _, _, bus := setupCronTestEnv(t)
	sched.SetOutboundPolicy(netutil.OutboundPolicy{AllowPrivate: true})

	var rotateCalled atomic.Int32
	var notifyCalled atomic.Int32
	bus.Subscribe(events.TopicPanelNotify, func(_ context.Context, _ any) {
		notifyCalled.Add(1)
	})
	sched.AttachRuntimeCallbacks(
		func(ctx context.Context, force bool, source string) (map[string]any, int) {
			rotateCalled.Add(1)
			return map[string]any{"success": true, "data": map[string]any{"rotated": true}}, http.StatusOK
		},
		nil,
	)

	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, base64.StdEncoding.EncodeToString([]byte("trojan://p@1.1.1.1:443#CronNode")))
	}))
	defer upSrv.Close()

	// Configure settings with due tokenAutoRotate + unified notification config.
	oldRotated := time.Now().Add(-72 * time.Hour).UTC().Format(time.RFC3339)
	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"notifications": map[string]any{
			"telegram": map[string]any{
				"enabled":  true,
				"botToken": "123:abc",
				"chatId":   "999",
			},
			"panelEvents": map[string]any{
				"enabled":          true,
				"subscriptionSync": true,
			},
		},
		"tokenAutoRotate": map[string]any{
			"enabled":       true,
			"intervalDays":  2,
			"lastRotatedAt": oldRotated,
		},
	}); err != nil {
		t.Fatalf("PutJSON settings: %v", err)
	}

	if err := data.PutResource(ctx, map[string]any{
		"id":      "sub-auto",
		"name":    "AutoSub",
		"url":     upSrv.URL + "/s1",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutResource auto: %v", err)
	}
	if err := data.PutResource(ctx, map[string]any{
		"id":         "sub-noauto",
		"name":       "NoAutoSub",
		"url":        upSrv.URL + "/s2",
		"enabled":    true,
		"autoUpdate": false,
	}); err != nil {
		t.Fatalf("PutResource noauto: %v", err)
	}

	sched.Start(ctx)
	res, err := sched.RunSubscriptions(ctx, false)
	if err != nil {
		t.Fatalf("RunSubscriptions: %v", err)
	}
	if res["total"] != 1 || res["refreshed"] != 1 || res["skipped"] != 1 || res["tokenRotated"] != true {
		t.Fatalf("unexpected RunSubscriptions summary: %#v", res)
	}
	if rotateCalled.Load() != 1 || notifyCalled.Load() != 1 {
		t.Fatalf("expected rotate=1 & notify=1, got rotate=%d notify=%d", rotateCalled.Load(), notifyCalled.Load())
	}

	// Verify configVersion remained untouched (1).
	sub, table, err := data.GetResourceByID(ctx, "sub-auto")
	if err != nil || table == "" {
		t.Fatalf("GetResourceByID: table=%q err=%v", table, err)
	}
	if ver, _ := repo.ToInt64(sub["configVersion"]); ver > 1 {
		t.Fatalf("expected configVersion preserved (<=1), got %d", ver)
	}

	done := make(chan struct{})
	go func() {
		sched.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Scheduler.Stop timed out")
	}
}

func TestRunBackupDualTargetsAndPartialFailureIsolation(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)
	gb := repo.NewGuestbookRepo(database)
	bkpSvc := backup.NewService(backup.Deps{
		DB:        database,
		Settings:  settings,
		Cache:     cache,
		Data:      data,
		Guestbook: gb,
	})
	bkpSvc.SetOutboundPolicy(netutil.OutboundPolicy{AllowPrivate: true})

	bus := events.NewBus(nil, 2, 16)
	sched := cron.NewScheduler(cron.Deps{
		DB:       database,
		Settings: settings,
		Cache:    cache,
		Data:     data,
		Backup:   bkpSvc,
		Events:   bus,
	})
	var notifyEvents []string
	bus.Subscribe(events.TopicPanelNotify, func(_ context.Context, payload any) {
		ev, ok := payload.(events.PanelNotificationEvent)
		if !ok {
			return
		}
		notifyEvents = append(notifyEvents, ev.EventType+"|"+ev.Title+"|"+ev.PlainBody)
	})

	var r2PutCount atomic.Int32
	r2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, `<ListBucketResult></ListBucketResult>`)
		case http.MethodPut:
			r2PutCount.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer r2Srv.Close()

	// Failing WebDAV server + working R2 server -> R2 must still succeed!
	badDavSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer badDavSrv.Close()

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"webdavBackup": map[string]any{
			"enabled":    true,
			"autoBackup": true,
			"endpoint":   badDavSrv.URL,
			"username":   "u",
			"password":   "p",
			"interval":   "hourly",
		},
		"r2Backup": map[string]any{
			"enabled":         true,
			"autoBackup":      true,
			"endpoint":        r2Srv.URL,
			"bucket":          "bkt-cron",
			"accessKeyId":     "ak",
			"secretAccessKey": "sk",
			"interval":        "daily",
		},
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}

	res, err := sched.RunBackup(ctx, true)
	if err != nil {
		t.Fatalf("expected partial success when one target succeeds, got err: %v", err)
	}
	if r2PutCount.Load() != 1 {
		t.Fatalf("expected R2 PUT count = 1, got %d", r2PutCount.Load())
	}
	if res["partialFailure"] != true || res["skipped"] != false {
		t.Fatalf("unexpected RunBackup result: %#v", res)
	}
	targets, _ := res["targets"].(map[string]any)
	r2Res, _ := targets["r2"].(map[string]any)
	wdRes, _ := targets["webdav"].(map[string]any)
	if r2Res["success"] != true || wdRes["success"] != false {
		t.Fatalf("unexpected target breakdown: r2=%#v webdav=%#v", r2Res, wdRes)
	}
	if len(notifyEvents) != 1 || !strings.Contains(notifyEvents[0], "backup_failed|") || !strings.Contains(notifyEvents[0], "WEBDAV") {
		t.Fatalf("expected backup_failed notification for failed WebDAV backup, got %+v", notifyEvents)
	}

	// Verify target=r2 runs R2 without touching WebDAV, and respects interval_not_elapsed when not forced.
	resSkip, err := sched.RunBackupForTarget(ctx, false, "r2")
	if err != nil {
		t.Fatalf("RunBackupForTarget r2 non-forced: %v", err)
	}
	if resSkip["skipped"] != true || !strings.Contains(fmt.Sprint(resSkip["reason"]), "interval_not_elapsed") {
		t.Fatalf("expected interval_not_elapsed, got %#v", resSkip)
	}
}

func TestRunMaintenanceUsesConfiguredAccessLogRetention(t *testing.T) {
	ctx := context.Background()
	sched, database, settings, _, _, analytics, _, _ := setupCronTestEnv(t)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"accessLogRetentionDays": 7,
	}); err != nil {
		t.Fatalf("PutJSON settings: %v", err)
	}

	recentBase := time.Now().UnixMilli()
	staleTS := time.Now().Add(-10 * 24 * time.Hour).UnixMilli()
	events := make([]repo.AnalyticsEvent, 0, 11)
	for i := 0; i < 10; i++ {
		events = append(events, repo.AnalyticsEvent{
			ID:         fmt.Sprintf("cfg_ev_%d", i),
			TsMs:       recentBase + int64(i),
			AccessType: "profile",
			Outcome:    "allowed",
			HTTPStatus: 200,
		})
	}
	events = append(events, repo.AnalyticsEvent{
		ID:         "stale_ev_1",
		TsMs:       staleTS,
		AccessType: "profile",
		Outcome:    "allowed",
		HTTPStatus: 200,
	})
	if err := analytics.InsertBatch(ctx, events); err != nil {
		t.Fatalf("seed sub_access_events: %v", err)
	}

	if _, err := sched.RunMaintenance(ctx, true); err != nil {
		t.Fatalf("RunMaintenance: %v", err)
	}

	var evCnt int
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM sub_access_events`).Scan(&evCnt); err != nil {
		t.Fatalf("count sub_access_events: %v", err)
	}
	if evCnt != 10 {
		t.Fatalf("expected all 10 recent events retained (with stale pruned), got %d", evCnt)
	}
}
