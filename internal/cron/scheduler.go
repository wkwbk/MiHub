package cron

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

const (
	subscriptionsLockKey = "cron_lock_subscriptions"
	webdavLockKey        = "mihub_webdav_backup_lock"
	r2LockKey            = "mihub_r2_backup_lock"
	maintenanceLockKey   = "mihub_maintenance_lock"
	lastMaintenanceKey   = "mihub_last_maintenance_at"
	maintenanceThrottle  = 6 * time.Hour
	cronLockTTL          = 10 * time.Minute
)

// Deps supplies repositories, services, and injected runtime hooks for scheduled tasks.
type Deps struct {
	DB                       *db.DB
	Settings                 *repo.SettingsRepo
	Cache                    *repo.CacheRepo
	Data                     *repo.DataRepo
	AccessLogs               *repo.AccessLogRepo
	ErrorReports             *repo.ErrorReportRepo
	Backup                   *backup.Service
	RotateToken              func(ctx context.Context, force bool, source string) (map[string]any, int)
	PanelNotify              func(ctx context.Context, settingsMain map[string]any, eventType, title, htmlBody, plainBody string) bool
	Logger                   *log.Logger
	AllowPrivateFetchForTest bool
	TestHTTPTransport        http.RoundTripper
}

// Scheduler executes periodic subscription refreshes, WebDAV backups, and SQLite maintenance.
type Scheduler struct {
	mu     sync.Mutex
	deps   Deps
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewScheduler constructs a Scheduler from explicit dependencies (without importing internal/api).
func NewScheduler(deps Deps) *Scheduler {
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	return &Scheduler{deps: deps}
}

// ConfigureHooks attaches post-construction router hooks (such as token rotation and unified panel notifications).
func (s *Scheduler) ConfigureHooks(
	rotateToken func(ctx context.Context, force bool, source string) (map[string]any, int),
	panelNotify func(ctx context.Context, settingsMain map[string]any, eventType, title, htmlBody, plainBody string) bool,
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rotateToken != nil {
		s.deps.RotateToken = rotateToken
	}
	if panelNotify != nil {
		s.deps.PanelNotify = panelNotify
	}
}

// ConfigureNetworkTestHooks overrides outbound HTTP settings for unit tests.
func (s *Scheduler) ConfigureNetworkTestHooks(allowPrivate bool, tr http.RoundTripper) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deps.AllowPrivateFetchForTest = allowPrivate
	s.deps.TestHTTPTransport = tr
}

// ShouldRunSlot returns which cron schedules match the UTC timestamp t:
//   - subscriptions: 0 */6 * * *
//   - backup:        0 2 * * *
//   - maintenance:   30 3 * * *
func ShouldRunSlot(t time.Time) (subs, backupDue, maint bool) {
	u := t.UTC()
	m := u.Minute()
	h := u.Hour()
	subs = m == 0 && h%6 == 0
	backupDue = m == 0 && h == 2
	maint = m == 30 && h == 3
	return subs, backupDue, maint
}

// Start launches the minute-aligned cron ticker loop until ctx is canceled or Stop is called.
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		var lastKey string
		runSlot := func(tickTime time.Time) {
			defer func() {
				if rec := recover(); rec != nil && s.deps.Logger != nil {
					s.deps.Logger.Printf("[cron] panic recovered in scheduler tick: %v", rec)
				}
			}()
			subs, bkp, maint := ShouldRunSlot(tickTime)
			if subs {
				if _, err := s.RunSubscriptions(runCtx, false); err != nil && runCtx.Err() == nil && s.deps.Logger != nil {
					s.deps.Logger.Printf("[cron] subscriptions slot error: %v", err)
				}
			}
			if bkp || (tickTime.UTC().Minute() == 0 && s.isHourlyBackupEnabled(runCtx)) {
				if _, err := s.RunBackup(runCtx, false); err != nil && runCtx.Err() == nil && s.deps.Logger != nil {
					s.deps.Logger.Printf("[cron] backup slot error: %v", err)
				}
			}
			if maint {
				if _, err := s.RunMaintenance(runCtx, false); err != nil && runCtx.Err() == nil && s.deps.Logger != nil {
					s.deps.Logger.Printf("[cron] maintenance slot error: %v", err)
				}
			}
		}
		for {
			now := time.Now().UTC()
			nextTick := now.Truncate(time.Minute).Add(time.Minute)
			wait := time.Until(nextTick)
			if wait < 50*time.Millisecond {
				wait = 50 * time.Millisecond
			}
			timer := time.NewTimer(wait)
			select {
			case <-runCtx.Done():
				timer.Stop()
				return
			case tickTime := <-timer.C:
				slotKey := tickTime.UTC().Format("2006-01-02T15:04")
				if slotKey == lastKey {
					continue
				}
				lastKey = slotKey
				runSlot(tickTime)
			}
		}
	}()
}

func isHourlyTargetEnabled(cfg map[string]any) bool {
	enabled, _ := cfg["enabled"].(bool)
	autoBackup, _ := cfg["autoBackup"].(bool)
	return enabled && autoBackup && strings.EqualFold(strVal(cfg, "interval"), "hourly")
}

func (s *Scheduler) isHourlyBackupEnabled(ctx context.Context) bool {
	if s.deps.Settings == nil {
		return false
	}
	settingsMain, _, err := s.deps.Settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return false
	}
	wd, _ := settingsMain["webdavBackup"].(map[string]any)
	r2, _ := settingsMain["r2Backup"].(map[string]any)
	return isHourlyTargetEnabled(wd) || isHourlyTargetEnabled(r2)
}

// Stop cancels the scheduler loop and waits cleanly for in-flight cron work to exit.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

func (s *Scheduler) snapshotHooks() (
	func(context.Context, bool, string) (map[string]any, int),
	func(context.Context, map[string]any, string, string, string, string) bool,
	bool,
	http.RoundTripper,
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deps.RotateToken, s.deps.PanelNotify, s.deps.AllowPrivateFetchForTest, s.deps.TestHTTPTransport
}

// RunSubscriptions refreshes enabled remote subscriptions with autoUpdate != false and checks tokenAutoRotate.
func (s *Scheduler) RunSubscriptions(ctx context.Context, _ bool) (map[string]any, error) {
	if s.deps.Data == nil || s.deps.Settings == nil {
		return nil, fmt.Errorf("cron dependencies not configured")
	}
	if s.deps.Cache != nil {
		acquired, err := s.deps.Cache.AcquireLock(ctx, subscriptionsLockKey, cronLockTTL)
		if err != nil {
			return nil, err
		}
		if !acquired {
			return map[string]any{
				"success": true,
				"task":    "subscriptions",
				"skipped": true,
				"reason":  "lock_held",
			}, nil
		}
		defer func() { _ = s.deps.Cache.Delete(context.Background(), subscriptionsLockKey) }()
	}
	settingsMain, _, err := s.deps.Settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}
	resources, err := s.deps.Data.ListResources(ctx)
	if err != nil {
		return nil, err
	}

	var targets []map[string]any
	skipped := 0
	for _, it := range resources {
		if !repo.IsRemoteSubscriptionRecord(it) {
			continue
		}
		if b, ok := it["enabled"].(bool); ok && !b {
			skipped++
			continue
		}
		if b, ok := it["autoUpdate"].(bool); ok && !b {
			skipped++
			continue
		}
		targets = append(targets, it)
	}

	_, panelNotifyFn, allowPrivate, tr := s.snapshotHooks()
	skipCert, _ := settingsMain["skipCertVerify"].(bool)
	results := subscription.FetchSubscriptionsConcurrent(ctx, s.deps.Cache, s.deps.Data, targets, subscription.FetchSubscriptionOptions{
		InsecureSkipVerify:  skipCert,
		ForceRefresh:        true,
		PersistRuntime:      true,
		AllowPrivateForTest: allowPrivate,
		Transport:           tr,
	})

	refreshed, failed := 0, 0
	var itemResults []map[string]any
	for _, r := range results {
		if r.Success {
			refreshed++
		} else {
			failed++
		}
		itemResults = append(itemResults, map[string]any{
			"id":        r.ID,
			"name":      r.Name,
			"success":   r.Success,
			"nodeCount": r.RealNodeCount,
			"error":     r.Error,
		})
	}

	tokenRotated := false
	if isTokenRotationDue(settingsMain) {
		rotRes, status := s.RunRotateToken(ctx, false)
		if status < 400 {
			if dataMap, ok := rotRes["data"].(map[string]any); ok {
				if rotated, _ := dataMap["rotated"].(bool); rotated {
					tokenRotated = true
				}
			}
		}
	}

	if failed > 0 && s.deps.Logger != nil {
		s.deps.Logger.Printf("[cron] subscriptions refresh finished with failures: total=%d refreshed=%d failed=%d skipped=%d", len(targets), refreshed, failed, skipped)
	}

	if panelNotifyFn != nil && len(targets) > 0 {
		htmlMsg := fmt.Sprintf("⏱️ <b>定时订阅同步完成</b>\n成功: <b>%d</b> / 失败: <b>%d</b> / 跳过: <b>%d</b>", refreshed, failed, skipped)
		plainMsg := fmt.Sprintf("成功: %d / 失败: %d / 跳过: %d", refreshed, failed, skipped)
		if failed > 0 {
			htmlMsg += fmt.Sprintf("\n⚠️ 有 %d 个订阅刷新失败", failed)
			plainMsg += fmt.Sprintf("\n有 %d 个订阅刷新失败", failed)
		}
		_ = panelNotifyFn(ctx, settingsMain, "subscription_sync", "定时订阅同步完成", htmlMsg, plainMsg)
	}

	return map[string]any{
		"success":      true,
		"task":         "subscriptions",
		"total":        len(targets),
		"refreshed":    refreshed,
		"failed":       failed,
		"skipped":      skipped,
		"tokenRotated": tokenRotated,
		"results":      itemResults,
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// RunBackup executes all enabled scheduled backups (WebDAV and R2) when due (or forced via force=true).
func (s *Scheduler) RunBackup(ctx context.Context, force bool) (map[string]any, error) {
	return s.RunBackupForTarget(ctx, force, "all")
}

// RunBackupForTarget executes scheduled backup for target ("all", "webdav", or "r2").
func (s *Scheduler) RunBackupForTarget(ctx context.Context, force bool, target string) (map[string]any, error) {
	if s.deps.Settings == nil || s.deps.Backup == nil {
		return nil, fmt.Errorf("backup service not configured")
	}
	normTarget := strings.ToLower(strings.TrimSpace(target))
	if normTarget == "" {
		normTarget = "all"
	}
	var wantWebdav, wantR2 bool
	switch normTarget {
	case "all":
		wantWebdav, wantR2 = true, true
	case "webdav":
		wantWebdav = true
	case "r2":
		wantR2 = true
	default:
		return nil, fmt.Errorf("unknown backup target: %s", target)
	}

	settingsMain, _, err := s.deps.Settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}

	type targetSpec struct {
		name           string
		cfg            map[string]any
		lockKey        string
		disabledReason string
		run            func(context.Context) (map[string]any, error)
	}
	var specs []targetSpec
	if wantWebdav {
		wd, _ := settingsMain["webdavBackup"].(map[string]any)
		specs = append(specs, targetSpec{
			name:           "webdav",
			cfg:            wd,
			lockKey:        webdavLockKey,
			disabledReason: "webdav_disabled",
			run: func(c context.Context) (map[string]any, error) {
				return s.deps.Backup.RunWebdavBackup(c, "cron", "")
			},
		})
	}
	if wantR2 {
		r2, _ := settingsMain["r2Backup"].(map[string]any)
		specs = append(specs, targetSpec{
			name:           "r2",
			cfg:            r2,
			lockKey:        r2LockKey,
			disabledReason: "r2_disabled",
			run: func(c context.Context) (map[string]any, error) {
				return s.deps.Backup.RunR2Backup(c, "cron", "")
			},
		})
	}

	now := time.Now().UTC()
	targets := make(map[string]any, len(specs))
	var (
		executedTargets []map[string]any
		skipReasons     []string
		errList         []error
		attempted       int
	)

	for _, sp := range specs {
		enabled, _ := sp.cfg["enabled"].(bool)
		autoBackup, _ := sp.cfg["autoBackup"].(bool)
		if !enabled {
			targets[sp.name] = map[string]any{"success": true, "skipped": true, "reason": sp.disabledReason}
			skipReasons = append(skipReasons, sp.disabledReason)
			continue
		}
		if !force && !autoBackup {
			targets[sp.name] = map[string]any{"success": true, "skipped": true, "reason": "auto_backup_disabled"}
			skipReasons = append(skipReasons, "auto_backup_disabled")
			continue
		}
		if !force && !isBackupTargetDue(sp.cfg, now) {
			targets[sp.name] = map[string]any{"success": true, "skipped": true, "reason": "interval_not_elapsed"}
			skipReasons = append(skipReasons, "interval_not_elapsed")
			continue
		}

		if s.deps.Cache != nil {
			acquired, lockErr := s.deps.Cache.AcquireLock(ctx, sp.lockKey, cronLockTTL)
			if lockErr != nil {
				targets[sp.name] = map[string]any{"success": false, "skipped": false, "error": lockErr.Error()}
				errList = append(errList, lockErr)
				attempted++
				continue
			}
			if !acquired {
				targets[sp.name] = map[string]any{"success": true, "skipped": true, "reason": "lock_held"}
				skipReasons = append(skipReasons, "lock_held")
				continue
			}
		}

		attempted++
		res, runErr := sp.run(ctx)
		if s.deps.Cache != nil {
			_ = s.deps.Cache.Delete(context.Background(), sp.lockKey)
		}
		if runErr != nil {
			if s.deps.Logger != nil {
				s.deps.Logger.Printf("[cron] %s backup failed: %v", sp.name, runErr)
			}
			targets[sp.name] = map[string]any{"success": false, "skipped": false, "error": runErr.Error()}
			errList = append(errList, runErr)
			continue
		}

		targetOut := map[string]any{"success": true, "skipped": false}
		for k, v := range res {
			if _, exists := targetOut[k]; !exists {
				targetOut[k] = v
			}
		}
		targets[sp.name] = targetOut
		executedTargets = append(executedTargets, targetOut)
	}

	if attempted > 0 && len(errList) == attempted {
		return nil, errList[0]
	}

	if len(executedTargets) == 0 {
		reason := "backup_disabled"
		if len(skipReasons) > 0 {
			reason = skipReasons[0]
		}
		return map[string]any{
			"success": true,
			"task":    "backup",
			"skipped": true,
			"reason":  reason,
			"targets": targets,
		}, nil
	}

	out := map[string]any{
		"success":   len(errList) == 0,
		"task":      "backup",
		"skipped":   false,
		"forced":    force,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"targets":   targets,
	}
	if len(executedTargets) == 1 {
		for k, v := range executedTargets[0] {
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
	}
	if len(errList) > 0 {
		out["partialFailure"] = true
	}
	return out, nil
}

// RunMaintenance cleans expired cache entries, prunes access logs & error reports, and optimizes SQLite.
func (s *Scheduler) RunMaintenance(ctx context.Context, force bool) (map[string]any, error) {
	if s.deps.Cache == nil || s.deps.DB == nil {
		return nil, fmt.Errorf("maintenance dependencies not configured")
	}

	if !force {
		if entry, found, err := s.deps.Cache.GetEntry(ctx, lastMaintenanceKey); err == nil && found && entry != nil {
			var tsStr string
			if err := jsonUnmarshalString(entry.RawValue, &tsStr); err != nil {
				tsStr = strings.Trim(entry.RawValue, `"`)
			}
			if lastT, parseErr := time.Parse(time.RFC3339Nano, strings.TrimSpace(tsStr)); parseErr == nil {
				if time.Since(lastT) < maintenanceThrottle {
					return map[string]any{
						"success":       true,
						"task":          "maintenance",
						"skipped":       true,
						"reason":        "throttled",
						"lastRunAt":     lastT.UTC().Format(time.RFC3339),
					}, nil
				}
			}
		}
	}

	acquired, err := s.deps.Cache.AcquireLock(ctx, maintenanceLockKey, cronLockTTL)
	if err != nil {
		return nil, err
	}
	if !acquired {
		return map[string]any{
			"success": true,
			"task":    "maintenance",
			"skipped": true,
			"reason":  "lock_held",
		}, nil
	}
	defer func() { _ = s.deps.Cache.Delete(context.Background(), maintenanceLockKey) }()

	expiredDeleted, err := s.deps.Cache.DeleteExpired(ctx)
	if err != nil {
		return nil, err
	}

	var logsPruned int64
	if s.deps.AccessLogs != nil {
		logsPruned, err = s.deps.AccessLogs.Prune(ctx, repo.DefaultMaxAccessLogs, repo.DefaultAccessLogMaxAge)
		if err != nil {
			return nil, err
		}
	}

	var reportsPruned int64
	if s.deps.ErrorReports != nil {
		reportsPruned, err = s.deps.ErrorReports.Prune(ctx, repo.DefaultMaxErrorReports)
		if err != nil {
			return nil, err
		}
	}

	if _, err := s.deps.DB.Writer.ExecContext(ctx, `PRAGMA optimize`); err != nil {
		return nil, fmt.Errorf("pragma optimize: %w", err)
	}

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	_ = s.deps.Cache.PutJSON(ctx, lastMaintenanceKey, nowStr, nil)

	return map[string]any{
		"success":           true,
		"task":              "maintenance",
		"skipped":           false,
		"forced":            force,
		"expiredCachePurge": expiredDeleted,
		"accessLogsPruned":  logsPruned,
		"errorReportsPrune": reportsPruned,
		"optimized":         true,
		"timestamp":         nowStr,
	}, nil
}

// RunRotateToken invokes subscription token rotation when enabled/due or forced.
func (s *Scheduler) RunRotateToken(ctx context.Context, force bool) (map[string]any, int) {
	rotateFn, _, _, _ := s.snapshotHooks()
	if rotateFn == nil {
		return map[string]any{
			"success": false,
			"error":   "token rotation hook not configured",
		}, http.StatusServiceUnavailable
	}
	if !force {
		settingsMain, _, err := s.deps.Settings.GetMap(ctx, repo.SettingsKeyMain)
		if err != nil {
			return map[string]any{"success": false, "error": err.Error()}, http.StatusInternalServerError
		}
		if !isTokenRotationDue(settingsMain) {
			return map[string]any{
				"success": true,
				"task":    "rotate-token",
				"data":    map[string]any{"rotated": false, "skipped": true, "reason": "not_due"},
			}, http.StatusOK
		}
	}
	res, status := rotateFn(ctx, force, "cron")
	if res != nil {
		if _, hasTask := res["task"]; !hasTask {
			res["task"] = "rotate-token"
		}
	}
	return res, status
}

func isTokenRotationDue(settingsMain map[string]any) bool {
	autoCfg, _ := settingsMain["tokenAutoRotate"].(map[string]any)
	if autoCfg == nil {
		return false
	}
	enabled, _ := autoCfg["enabled"].(bool)
	if !enabled {
		return false
	}
	intervalDays := int64(2)
	if d, ok := repo.ToInt64(autoCfg["intervalDays"]); ok && d > 0 {
		intervalDays = d
	}
	lastStr := strVal(autoCfg, "lastRotatedAt")
	if lastStr == "" {
		return true
	}
	lastT, err := parseFlexibleTime(lastStr)
	if err != nil {
		return true
	}
	return time.Since(lastT) >= time.Duration(intervalDays)*24*time.Hour
}

func isBackupTargetDue(cfg map[string]any, now time.Time) bool {
	lastStr := strVal(cfg, "lastBackupAt")
	if lastStr == "" {
		return true
	}
	lastT, err := parseFlexibleTime(lastStr)
	if err != nil {
		return true
	}
	interval := strings.ToLower(strVal(cfg, "interval"))
	var minGap time.Duration
	switch interval {
	case "hourly":
		minGap = 55 * time.Minute
	case "weekly":
		minGap = 7*24*time.Hour - time.Hour
	case "monthly":
		minGap = 30*24*time.Hour - time.Hour
	default: // "daily"
		minGap = 23 * time.Hour
	}
	return now.Sub(lastT) >= minGap
}

func parseFlexibleTime(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid timestamp %q", raw)
}

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func jsonUnmarshalString(raw string, out *string) error {
	return json.Unmarshal([]byte(raw), out)
}
