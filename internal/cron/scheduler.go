package cron

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

const (
	subscriptionsLockKey = "cron_lock_subscriptions"
	webdavLockKey        = "mihub_webdav_backup_lock"
	r2LockKey            = "mihub_r2_backup_lock"
	maintenanceLockKey   = "mihub_maintenance_lock"
	lastMaintenanceKey   = "mihub_last_maintenance_at"
	autoProbeLockKey     = "mihub_auto_probe_lock"
	lastAutoProbeKey     = "mihub_last_auto_probe_at"
	maintenanceThrottle  = 6 * time.Hour
	cronLockTTL          = 10 * time.Minute
)

// DBOptimizer abstracts SQLite maintenance optimization without exposing raw DB handles.
type DBOptimizer interface {
	Optimize(ctx context.Context) error
}

// BackupRunner abstracts scheduled remote backup triggers without coupling to concrete backup implementations.
type BackupRunner interface {
	RunWebdavBackupDefault(ctx context.Context, trigger string) (map[string]any, error)
	RunR2BackupDefault(ctx context.Context, trigger string) (map[string]any, error)
}

// Deps supplies repositories, services, and injected runtime hooks for scheduled tasks.
type Deps struct {
	DB             DBOptimizer
	Settings       *repo.SettingsRepo
	Cache          *repo.CacheRepo
	Data           *repo.DataRepo
	Analytics      *repo.AnalyticsRepo
	AuditLogs      *repo.AuditLogRepo
	ErrorReports   *repo.ErrorReportRepo
	AuthSessions   *repo.AuthSessionRepo
	Backup         BackupRunner
	Events         *events.Bus
	RotateToken    func(ctx context.Context, force bool, source string) (map[string]any, int)
	Probe          func(ctx context.Context) (map[string]any, error)
	Logger         *log.Logger
	LogManager     *logging.Manager
	OutboundPolicy netutil.OutboundPolicy
}

// Scheduler executes periodic subscription refreshes, WebDAV backups, and SQLite maintenance.
type Scheduler struct {
	mu     sync.Mutex
	deps   Deps
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func (s *Scheduler) cronLog(ctx context.Context) *slog.Logger {
	if s != nil && s.deps.LogManager != nil {
		return s.deps.LogManager.Module("cron")
	}
	return logging.L(ctx, "cron")
}

// NewScheduler constructs a Scheduler from explicit dependencies (without importing internal/api).
func NewScheduler(deps Deps) *Scheduler {
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	return &Scheduler{deps: deps}
}

// AttachRuntimeCallbacks registers post-construction router callbacks for token rotation and scheduled probes.
func (s *Scheduler) AttachRuntimeCallbacks(
	rotateToken func(ctx context.Context, force bool, source string) (map[string]any, int),
	probe func(ctx context.Context) (map[string]any, error),
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rotateToken != nil {
		s.deps.RotateToken = rotateToken
	}
	if probe != nil {
		s.deps.Probe = probe
	}
}

// SetOutboundPolicy updates the outbound HTTP policy (private-network allowance and custom transport).
func (s *Scheduler) SetOutboundPolicy(policy netutil.OutboundPolicy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deps.OutboundPolicy = policy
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

// ShouldRunSubscriptionsInterval reports whether the UTC minute tick t aligns with
// the configured subscription auto-update interval in minutes (<=0 disables auto-update).
func ShouldRunSubscriptionsInterval(t time.Time, intervalMinutes int) bool {
	if intervalMinutes <= 0 {
		return false
	}
	if intervalMinutes < 5 {
		intervalMinutes = 5
	}
	return (t.UTC().Unix()/60)%int64(intervalMinutes) == 0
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
				if rec := recover(); rec != nil {
					s.cronLog(runCtx).ErrorContext(runCtx, "cron tick panic recovered", "op", "cron.tick_panic", "panic", fmt.Sprint(rec))
				}
			}()
			subs, bkp, maint := ShouldRunSlot(tickTime)
			var settingsMain map[string]any
			var settingsLoaded bool
			loadSettingsMain := func() (map[string]any, bool) {
				if settingsLoaded {
					return settingsMain, settingsMain != nil
				}
				settingsLoaded = true
				if s.deps.Settings == nil {
					return nil, false
				}
				m, _, err := s.deps.Settings.GetMap(runCtx, repo.SettingsKeyMain)
				if err != nil {
					return nil, false
				}
				settingsMain = m
				return settingsMain, true
			}
			dispatch := func(fn func()) {
				s.wg.Add(1)
				go func() {
					defer s.wg.Done()
					defer func() {
						if rec := recover(); rec != nil {
							s.cronLog(runCtx).ErrorContext(runCtx, "cron task panic recovered", "op", "cron.task_panic", "panic", fmt.Sprint(rec))
						}
					}()
					fn()
				}()
			}

			runSubs := shouldRunSubscriptionsWithLoader(tickTime, subs, loadSettingsMain)
			runBkp := bkp || (tickTime.UTC().Minute() == 0 && isHourlyBackupEnabledWithLoader(loadSettingsMain))
			runMaint := maint
			runProbe := tickTime.UTC().Minute() == 0 && s.shouldRunAutoProbe(runCtx, tickTime, loadSettingsMain)

			if runSubs {
				dispatch(func() {
					if _, err := s.RunSubscriptions(runCtx, false); err != nil && runCtx.Err() == nil {
						s.cronLog(runCtx).ErrorContext(runCtx, "cron subscriptions failed", "op", "cron.subscriptions", "err", err.Error())
					}
				})
			}
			if runBkp {
				dispatch(func() {
					if _, err := s.RunBackup(runCtx, false); err != nil && runCtx.Err() == nil {
						s.cronLog(runCtx).ErrorContext(runCtx, "cron backup failed", "op", "cron.backup", "err", err.Error())
					}
				})
			}
			if runMaint {
				dispatch(func() {
					if _, err := s.RunMaintenance(runCtx, false); err != nil && runCtx.Err() == nil {
						s.cronLog(runCtx).ErrorContext(runCtx, "cron maintenance failed", "op", "cron.maintenance", "err", err.Error())
					}
				})
			}
			if runProbe {
				dispatch(func() {
					if _, err := s.RunProbe(runCtx, false); err != nil && runCtx.Err() == nil {
						s.cronLog(runCtx).ErrorContext(runCtx, "cron probe failed", "op", "cron.probe", "err", err.Error())
					}
				})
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

func shouldRunSubscriptionsWithLoader(tickTime time.Time, defaultSlot bool, loadSettings func() (map[string]any, bool)) bool {
	settingsMain, ok := loadSettings()
	if !ok {
		return defaultSlot
	}
	raw, exists := settingsMain["autoUpdateInterval"]
	if !exists || raw == nil {
		return defaultSlot
	}
	switch v := raw.(type) {
	case float64:
		return ShouldRunSubscriptionsInterval(tickTime, int(v))
	case int:
		return ShouldRunSubscriptionsInterval(tickTime, v)
	case int64:
		return ShouldRunSubscriptionsInterval(tickTime, int(v))
	default:
		return defaultSlot
	}
}

func isHourlyTargetEnabled(cfg map[string]any) bool {
	enabled, _ := cfg["enabled"].(bool)
	autoBackup, _ := cfg["autoBackup"].(bool)
	return enabled && autoBackup && strings.EqualFold(httpx.TrimmedStr(cfg, "interval"), "hourly")
}

func isHourlyBackupEnabledWithLoader(loadSettings func() (map[string]any, bool)) bool {
	settingsMain, ok := loadSettings()
	if !ok {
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
	bool,
	http.RoundTripper,
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deps.RotateToken, s.deps.OutboundPolicy.AllowPrivate, s.deps.OutboundPolicy.Transport
}

// RunSubscriptions refreshes enabled remote subscriptions with autoUpdate != false (unless force) and checks alerts/tokenAutoRotate.
func (s *Scheduler) RunSubscriptions(ctx context.Context, force bool) (map[string]any, error) {
	return s.runSubscriptions(ctx, force, true)
}

// RunSubscriptionsSilent refreshes subscriptions like RunSubscriptions without dispatching panel notifications
// (used by interactive callers such as Telegram /refresh that already reply directly to the user).
func (s *Scheduler) RunSubscriptionsSilent(ctx context.Context, force bool) (map[string]any, error) {
	return s.runSubscriptions(ctx, force, false)
}

func (s *Scheduler) runSubscriptions(ctx context.Context, force bool, notify bool) (map[string]any, error) {
	syncStart := time.Now()
	if s.deps.Data == nil || s.deps.Settings == nil {
		return nil, fmt.Errorf("cron dependencies not configured")
	}
	if s.deps.Cache != nil && !force {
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
	} else if s.deps.Cache != nil && force {
		if acquired, lockErr := s.deps.Cache.AcquireLock(ctx, subscriptionsLockKey, cronLockTTL); lockErr == nil && acquired {
			defer func() { _ = s.deps.Cache.Delete(context.Background(), subscriptionsLockKey) }()
		}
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
	targetByID := make(map[string]map[string]any)
	prevCountByID := make(map[string]int)
	skipped := 0
	for _, it := range resources {
		if !repo.IsRemoteSubscriptionRecord(it) {
			continue
		}
		if b, ok := it["enabled"].(bool); ok && !b {
			skipped++
			continue
		}
		if !force {
			if b, ok := it["autoUpdate"].(bool); ok && !b {
				skipped++
				continue
			}
		}
		id, _ := it["id"].(string)
		targets = append(targets, it)
		if id != "" {
			targetByID[id] = it
			if nc, ok := repo.ToInt64(it["nodeCount"]); ok {
				prevCountByID[id] = int(nc)
			}
		}
	}

	_, allowPrivate, tr := s.snapshotHooks()
	skipCert, _ := settingsMain["skipCertVerify"].(bool)
	fetchOpts := subscription.FetchSubscriptionOptions{
		InsecureSkipVerify: skipCert,
		ForceRefresh:       true,
		PersistRuntime:     true,
		AllowPrivate:       allowPrivate,
		Transport:          tr,
	}
	results := subscription.FetchSubscriptionsConcurrent(ctx, s.deps.Cache, s.deps.Data, targets, fetchOpts)

	// Dual-UA traffic probe for succeeded subscriptions missing UserInfo
	for i := range results {
		r := &results[i]
		if !r.Success || len(r.UserInfo) > 0 {
			continue
		}
		sub := targetByID[r.ID]
		if sub == nil || repo.SanitizeCustomUserAgent(sub["customUserAgent"]) != "" {
			continue
		}
		probeOpts := fetchOpts
		probeOpts.UserAgent = "clash-verge/v2.4.3"
		probeOpts.Timeout = 8 * time.Second
		if probe := subscription.FetchSubscription(ctx, sub, probeOpts); probe.Success && len(probe.UserInfo) > 0 {
			r.UserInfo = probe.UserInfo
			_ = s.deps.Data.UpdateResourceRuntimeFields(ctx, r.ID, map[string]any{
				"userInfo": probe.UserInfo,
			})
		}
	}

	thresholdDays := 3
	if n, ok := repo.ToInt64(settingsMain["notifyThresholdDays"]); ok && n > 0 {
		thresholdDays = int(n)
	}
	thresholdPercent := 90
	if n, ok := repo.ToInt64(settingsMain["notifyThresholdPercent"]); ok && n > 0 && n <= 100 {
		thresholdPercent = int(n)
	}

	type nodeCountDiff struct {
		Name string
		Prev int
		Next int
		Diff int
	}
	var nodeChanges []nodeCountDiff
	var expiryAlerts []string
	var trafficAlerts []string
	var failedDetails []string

	refreshed, failed := 0, 0
	var itemResults []map[string]any
	nowMs := time.Now().UnixMilli()
	const alertCooldownMs = int64(24 * 60 * 60 * 1000)

	for _, r := range results {
		if r.Success {
			refreshed++
			if prev, hasPrev := prevCountByID[r.ID]; hasPrev && prev > 0 {
				diff := r.RealNodeCount - prev
				absDiff := diff
				if absDiff < 0 {
					absDiff = -absDiff
				}
				if absDiff >= 10 || (absDiff*100 >= prev*20) {
					nodeChanges = append(nodeChanges, nodeCountDiff{
						Name: r.Name,
						Prev: prev,
						Next: r.RealNodeCount,
						Diff: diff,
					})
				}
			}
			sub := targetByID[r.ID]
			if sub != nil && len(r.UserInfo) > 0 {
				if expSec := r.UserInfo["expire"]; expSec > 0 {
					remDays := float64(expSec-time.Now().Unix()) / 86400.0
					if remDays > 0 && remDays <= float64(thresholdDays) {
						lastNotified, _ := repo.ToInt64(sub["lastNotifiedExpire"])
						if nowMs-lastNotified >= alertCooldownMs {
							expiryAlerts = append(expiryAlerts, fmt.Sprintf("%s (剩余 %.1f 天)", r.Name, remDays))
							_ = s.deps.Data.UpdateResourceRuntimeFields(ctx, r.ID, map[string]any{"lastNotifiedExpire": nowMs})
						}
					}
				}
				if total := r.UserInfo["total"]; total > 0 {
					used := r.UserInfo["upload"] + r.UserInfo["download"]
					pct := int((used * 100) / total)
					if pct >= thresholdPercent {
						lastNotified, _ := repo.ToInt64(sub["lastNotifiedTraffic"])
						if nowMs-lastNotified >= alertCooldownMs {
							trafficAlerts = append(trafficAlerts, fmt.Sprintf("%s (已用 %d%%)", r.Name, pct))
							_ = s.deps.Data.UpdateResourceRuntimeFields(ctx, r.ID, map[string]any{"lastNotifiedTraffic": nowMs})
						}
					}
				}
			}
		} else {
			failed++
			if len(failedDetails) < 5 {
				name := r.Name
				if name == "" {
					name = r.ID
				}
				errText := r.Error
				if len(errText) > 120 {
					errText = errText[:120] + "..."
				}
				failedDetails = append(failedDetails, fmt.Sprintf("• %s: %s", name, errText))
			}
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

	if failed > 0 {
		s.cronLog(ctx).WarnContext(ctx, "cron subscriptions finished with failures", "op", "cron.subscriptions", "total", len(targets), "refreshed", refreshed, "failed", failed, "skipped", skipped)
	}

	elapsed := time.Since(syncStart).Round(time.Millisecond)
	if notify && s.deps.Events != nil && len(targets) > 0 {
		htmlMsg := fmt.Sprintf("⏱️ <b>定时订阅同步完成</b>\n成功: <b>%d</b> / 失败: <b>%d</b> / 跳过: <b>%d</b>\n耗时: <code>%s</code>", refreshed, failed, skipped, elapsed.String())
		plainMsg := fmt.Sprintf("成功: %d / 失败: %d / 跳过: %d\n耗时: %s", refreshed, failed, skipped, elapsed.String())
		if len(nodeChanges) > 0 {
			htmlMsg += fmt.Sprintf("\n📉 节点数显著变动: <b>%d</b> 个订阅", len(nodeChanges))
			plainMsg += fmt.Sprintf("\n节点数显著变动: %d 个订阅", len(nodeChanges))
			limit := len(nodeChanges)
			if limit > 10 {
				limit = 10
			}
			for _, nc := range nodeChanges[:limit] {
				htmlMsg += fmt.Sprintf("\n  • %s: %d → %d (%+d)", html.EscapeString(nc.Name), nc.Prev, nc.Next, nc.Diff)
				plainMsg += fmt.Sprintf("\n  • %s: %d -> %d (%+d)", nc.Name, nc.Prev, nc.Next, nc.Diff)
			}
		}
		if len(expiryAlerts) > 0 {
			htmlMsg += "\n🗓️ <b>临期提醒:</b> " + html.EscapeString(strings.Join(expiryAlerts, "、"))
			plainMsg += "\n临期提醒: " + strings.Join(expiryAlerts, "、")
		}
		if len(trafficAlerts) > 0 {
			htmlMsg += "\n📈 <b>流量预警:</b> " + html.EscapeString(strings.Join(trafficAlerts, "、"))
			plainMsg += "\n流量预警: " + strings.Join(trafficAlerts, "、")
		}
		if failed > 0 {
			htmlMsg += fmt.Sprintf("\n⚠️ 有 %d 个订阅刷新失败", failed)
			plainMsg += fmt.Sprintf("\n有 %d 个订阅刷新失败", failed)
			for _, fd := range failedDetails {
				htmlMsg += "\n" + html.EscapeString(fd)
				plainMsg += "\n" + fd
			}
		}
		s.deps.Events.Publish(ctx, events.TopicPanelNotify, events.PanelNotificationEvent{
			SettingsMain: settingsMain,
			EventType:    "subscription_sync",
			Title:        "定时订阅同步完成",
			HTMLBody:     htmlMsg,
			PlainBody:    plainMsg,
		})
	}

	return map[string]any{
		"success":      true,
		"task":         "subscriptions",
		"total":        len(targets),
		"refreshed":    refreshed,
		"failed":       failed,
		"skipped":      skipped,
		"tokenRotated": tokenRotated,
		"durationMs":   elapsed.Milliseconds(),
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
				return s.deps.Backup.RunWebdavBackupDefault(c, "cron")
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
				return s.deps.Backup.RunR2BackupDefault(c, "cron")
			},
		})
	}

	now := time.Now().UTC()
	targets := make(map[string]any, len(specs))
	var (
		executedTargets []map[string]any
		skipReasons     []string
		errList         []error
		failedDetails   []string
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
				failedDetails = append(failedDetails, fmt.Sprintf("• %s: %s", strings.ToUpper(sp.name), lockErr.Error()))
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
		res, runErr := func() (map[string]any, error) {
			if s.deps.Cache != nil {
				defer func() {
					_ = s.deps.Cache.Delete(context.Background(), sp.lockKey)
				}()
			}
			return sp.run(ctx)
		}()
		if runErr != nil {
			s.cronLog(ctx).ErrorContext(ctx, "cron remote backup failed", "op", "cron.backup", "target", sp.name, "err", runErr.Error())
			targets[sp.name] = map[string]any{"success": false, "skipped": false, "error": runErr.Error()}
			errList = append(errList, runErr)
			failedDetails = append(failedDetails, fmt.Sprintf("• %s: %s", strings.ToUpper(sp.name), runErr.Error()))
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

	if len(errList) > 0 && s.deps.Events != nil {
		plainMsg := "云端定时备份失败：\n" + strings.Join(failedDetails, "\n")
		htmlLines := make([]string, 0, len(failedDetails))
		for _, d := range failedDetails {
			htmlLines = append(htmlLines, html.EscapeString(d))
		}
		htmlMsg := "⚠️ <b>定时云端备份失败</b>\n" + strings.Join(htmlLines, "\n")
		s.deps.Events.Publish(ctx, events.TopicPanelNotify, events.PanelNotificationEvent{
			SettingsMain: settingsMain,
			EventType:    "backup_failed",
			Title:        "定时云端备份失败",
			HTMLBody:     htmlMsg,
			PlainBody:    plainMsg,
		})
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
						"success":   true,
						"task":      "maintenance",
						"skipped":   true,
						"reason":    "throttled",
						"lastRunAt": lastT.UTC().Format(time.RFC3339),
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

	var orphanDeleted int64
	if s.deps.Data != nil {
		resList, resErr := s.deps.Data.ListResources(ctx)
		profList, profErr := s.deps.Data.ListProfiles(ctx)
		if resErr != nil || profErr != nil {
			logging.L(ctx, "cron").WarnContext(ctx, "skipping orphan node cache cleanup after catalog read failure", "op", "cron.maintenance", "res_err", resErr, "prof_err", profErr)
		} else {
			validIDs := make(map[string]struct{}, len(resList)+len(profList))
			for _, it := range resList {
				if id, _ := it["id"].(string); id != "" {
					validIDs[id] = struct{}{}
				}
			}
			for _, p := range profList {
				if id, _ := p["id"].(string); id != "" {
					validIDs[id] = struct{}{}
				}
			}
			orphanDeleted, _ = s.deps.Cache.DeleteOrphanNodeCaches(ctx, validIDs)
		}
	}

	var settingsMain map[string]any
	if s.deps.Settings != nil && s.deps.Analytics != nil {
		settingsMain, _, _ = s.deps.Settings.GetMap(ctx, repo.SettingsKeyMain)
	}

	var analyticsPruned int64
	if s.deps.Analytics != nil {
		aMaxRows, aMaxAge := repo.ResolveAnalyticsRetention(settingsMain)
		analyticsPruned, err = s.deps.Analytics.Prune(ctx, aMaxRows, aMaxAge)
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

	var auditPruned int64
	if s.deps.AuditLogs != nil {
		auditPruned, err = s.deps.AuditLogs.Prune(ctx, repo.DefaultMaxAuditLogs, repo.DefaultAuditLogMaxAge)
		if err != nil {
			return nil, err
		}
	}

	var sessionsPruned int64
	if s.deps.AuthSessions != nil {
		sessionsPruned, err = s.deps.AuthSessions.PruneExpired(ctx, time.Now().UnixMilli())
		if err != nil {
			return nil, err
		}
	}

	if err := s.deps.DB.Optimize(ctx); err != nil {
		return nil, fmt.Errorf("pragma optimize: %w", err)
	}

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	_ = s.deps.Cache.PutJSON(ctx, lastMaintenanceKey, nowStr, nil)

	return map[string]any{
		"success":              true,
		"task":                 "maintenance",
		"skipped":              false,
		"forced":               force,
		"expiredCachePurge":    expiredDeleted,
		"orphanCachePurge":     orphanDeleted,
		"analyticsPruned":      analyticsPruned,
		"errorReportsPrune":    reportsPruned,
		"auditLogsPruned":      auditPruned,
		"expiredSessionsPurge": sessionsPruned,
		"optimized":            true,
		"timestamp":            nowStr,
	}, nil
}

func (s *Scheduler) shouldRunAutoProbe(ctx context.Context, now time.Time, loadSettings func() (map[string]any, bool)) bool {
	settingsMain, ok := loadSettings()
	if !ok {
		return false
	}
	enabled, _ := settingsMain["autoProbeEnabled"].(bool)
	if !enabled {
		return false
	}
	intervalHours := int64(6)
	if h, ok := repo.ToInt64(settingsMain["autoProbeIntervalHours"]); ok && h >= 1 {
		intervalHours = h
	}
	if s.deps.Cache != nil {
		var tsStr string
		if found, err := s.deps.Cache.GetJSON(ctx, lastAutoProbeKey, &tsStr); err == nil && found && tsStr != "" {
			if lastT, pErr := parseFlexibleTime(tsStr); pErr == nil {
				if now.Sub(lastT) < time.Duration(intervalHours)*time.Hour-time.Minute {
					return false
				}
			}
		}
	}
	return true
}

// RunProbe executes the configured light node probe when enabled (or when force=true).
func (s *Scheduler) RunProbe(ctx context.Context, force bool) (map[string]any, error) {
	s.mu.Lock()
	probeFn := s.deps.Probe
	s.mu.Unlock()
	if probeFn == nil {
		return map[string]any{"success": true, "task": "probe", "skipped": true, "reason": "probe_not_configured"}, nil
	}
	if !force && s.deps.Settings != nil {
		settingsMain, _, err := s.deps.Settings.GetMap(ctx, repo.SettingsKeyMain)
		if err == nil {
			if en, _ := settingsMain["autoProbeEnabled"].(bool); !en {
				return map[string]any{"success": true, "task": "probe", "skipped": true, "reason": "disabled"}, nil
			}
		}
	}
	if s.deps.Cache != nil {
		acquired, lockErr := s.deps.Cache.AcquireLock(ctx, autoProbeLockKey, cronLockTTL)
		if lockErr != nil {
			return nil, lockErr
		}
		if !acquired {
			return map[string]any{"success": true, "task": "probe", "skipped": true, "reason": "lock_held"}, nil
		}
		defer func() { _ = s.deps.Cache.Delete(context.Background(), autoProbeLockKey) }()
	}
	res, err := probeFn(ctx)
	if err != nil {
		return nil, err
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	if s.deps.Cache != nil {
		_ = s.deps.Cache.PutJSON(ctx, lastAutoProbeKey, nowStr, nil)
	}
	out := map[string]any{
		"success":   true,
		"task":      "probe",
		"skipped":   false,
		"forced":    force,
		"timestamp": nowStr,
	}
	for k, v := range res {
		out[k] = v
	}
	return out, nil
}

// RunRotateToken invokes subscription token rotation when enabled/due or forced.
func (s *Scheduler) RunRotateToken(ctx context.Context, force bool) (map[string]any, int) {
	rotateFn, _, _ := s.snapshotHooks()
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
	lastStr := httpx.TrimmedStr(autoCfg, "lastRotatedAt")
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
	lastStr := httpx.TrimmedStr(cfg, "lastBackupAt")
	if lastStr == "" {
		return true
	}
	lastT, err := parseFlexibleTime(lastStr)
	if err != nil {
		return true
	}
	interval := strings.ToLower(httpx.TrimmedStr(cfg, "interval"))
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

func jsonUnmarshalString(raw string, out *string) error {
	return json.Unmarshal([]byte(raw), out)
}
