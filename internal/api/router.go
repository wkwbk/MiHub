package api

import (
	"context"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/cron"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
	"github.com/wkwbk/MiHub/internal/telegram"
	"github.com/wkwbk/MiHub/internal/webui"
)

// RouterOptions configures the HTTP router.
type RouterOptions struct {
	Auth           *auth.Service
	Settings       *repo.SettingsRepo
	Cache          *repo.CacheRepo
	Data           *repo.DataRepo
	Guestbook      *repo.GuestbookRepo
	Analytics      *repo.AnalyticsRepo
	AuditLogs      *repo.AuditLogRepo
	ErrorReports   *repo.ErrorReportRepo
	Backup         *backup.Service
	Cron           *cron.Scheduler
	Master         *agent.MasterServer
	System         SystemControl
	WebUI          http.Handler
	StaticFS       fs.FS
	CORSOrigins    []string
	DevProxyURL    string
	PublicURL      string
	CronSecret     string
	GitHubToken    string
	Logger         *log.Logger
	LogManager     *logging.Manager
	OutboundPolicy netutil.OutboundPolicy
}

// NetworkTestConfig configures outbound network overrides for unit tests.
type NetworkTestConfig struct {
	Outbound           netutil.OutboundPolicy
	AllowPrivateTcping bool
	DoHEndpoint        string
	IPAPIEndpoint      string
	TelegramBaseURL    string
}

type releaseFetchResult struct {
	data         map[string]any
	cacheStatus  string
	cacheControl string
	statusCode   int
	errMsg       string
}

// Router dispatches MiHub HTTP endpoints, Worker RPC, in-process Agent APIs, and embedded WebUI.
type Router struct {
	auth                  *auth.Service
	settings              *repo.SettingsRepo
	cache                 *repo.CacheRepo
	data                  *repo.DataRepo
	guestbook             *repo.GuestbookRepo
	analytics             *repo.AnalyticsRepo
	auditLogs             *repo.AuditLogRepo
	errorReports          *repo.ErrorReportRepo
	backup                *backup.Service
	cron                  *cron.Scheduler
	master                *agent.MasterServer
	agentProbeTestHandler http.Handler
	system                SystemControl
	webui                 http.Handler
	staticFS              fs.FS
	publicURL             string
	cronSecret            string
	githubToken           string
	logger                *log.Logger
	logMgr                *logging.Manager
	errLimiter            *slidingFingerprintLimiter
	previewLimiter        *publicPreviewRateLimiter
	releaseLimiter        *publicPreviewRateLimiter
	blockedLogLimiter     *slidingFingerprintLimiter
	previewFlights        netutil.Singleflight[map[string]any]
	releaseFlights        netutil.Singleflight[releaseFetchResult]
	renderFlights         netutil.Singleflight[renderedSubEntry]
	cnCloudIPFlights      netutil.Singleflight[bool]
	probe                 *probeService
	telegram              *telegram.Service
	outboundMu            sync.RWMutex
	outboundPolicy        netutil.OutboundPolicy
	asyncMu               sync.Mutex
	asyncClosed           bool
	asyncStarted          bool
	asyncCtx              context.Context
	asyncCancel           context.CancelFunc
	asyncWG               sync.WaitGroup
	asyncTasks            chan func(context.Context)
	analyticsMu           sync.Mutex
	analyticsStarted      bool
	analyticsStopped      bool
	analyticsStopCh       chan struct{}
	analyticsDoneCh       chan struct{}
	analyticsEventsCh     chan repo.AnalyticsEvent
	analyticsFlushCh      chan chan struct{}
	telemetryMu           sync.Mutex
	telemetryStarted      bool
	telemetryStopped      bool
	telemetryStopCh       chan struct{}
	telemetryDoneCh       chan struct{}
	streamStopOnce        sync.Once
	streamStopCh          chan struct{}
	handler               http.Handler
}

func (rt *Router) submitAsyncTask(fn func(context.Context)) {
	if rt == nil || fn == nil {
		return
	}
	rt.asyncMu.Lock()
	defer rt.asyncMu.Unlock()
	if rt.asyncClosed {
		return
	}
	if !rt.asyncStarted {
		rt.asyncStarted = true
		baseCtx, cancel := context.WithCancel(context.Background())
		rt.asyncCtx = baseCtx
		rt.asyncCancel = cancel
		ch := make(chan func(context.Context), 256)
		rt.asyncTasks = ch
		for i := 0; i < 2; i++ {
			rt.asyncWG.Add(1)
			go func() {
				defer rt.asyncWG.Done()
				for task := range ch {
					rt.runAsyncTask(baseCtx, task)
				}
			}()
		}
	}

	select {
	case rt.asyncTasks <- fn:
	default:
	}
}

func (rt *Router) runAsyncTask(baseCtx context.Context, task func(context.Context)) {
	defer func() {
		if rec := recover(); rec != nil && rt.logger != nil {
			rt.logger.Printf("[api] panic recovered in async task: %v", rec)
		}
	}()
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	taskCtx, cancel := context.WithTimeout(baseCtx, 15*time.Second)
	defer cancel()
	task(taskCtx)
}

// Shutdown drains pending asynchronous tasks until completion or ctx expiry.
func (rt *Router) Shutdown(ctx context.Context) {
	if rt == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rt.asyncMu.Lock()
	if rt.asyncClosed {
		rt.asyncMu.Unlock()
		return
	}
	rt.asyncClosed = true
	started := rt.asyncStarted
	ch := rt.asyncTasks
	cancel := rt.asyncCancel
	if started && ch != nil {
		close(ch)
	}
	rt.asyncMu.Unlock()

	if !started {
		rt.stopTelemetryFlusher(ctx)
		subscription.DrainBackgroundRefreshes(ctx)
		rt.FlushAnalytics(ctx)
		return
	}
	done := make(chan struct{})
	go func() {
		rt.asyncWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		rt.stopTelemetryFlusher(ctx)
		subscription.DrainBackgroundRefreshes(ctx)
		rt.FlushAnalytics(ctx)
		if cancel != nil {
			cancel()
		}
	case <-ctx.Done():
		if cancel != nil {
			cancel()
		}
		<-done
		rt.stopTelemetryFlusher(ctx)
		subscription.DrainBackgroundRefreshes(ctx)
	}
	rt.stopAnalyticsCollector(ctx)
}

// StopStreams closes active WebSocket stream loops so graceful HTTP server shutdown can drain immediately.
func (rt *Router) StopStreams() {
	if rt == nil {
		return
	}
	rt.streamStopOnce.Do(func() {
		if rt.streamStopCh != nil {
			close(rt.streamStopCh)
		}
	})
}

func (rt *Router) getOutboundPolicy() netutil.OutboundPolicy {
	rt.outboundMu.RLock()
	policy := rt.outboundPolicy
	rt.outboundMu.RUnlock()
	return policy
}

// ConfigureTestNetwork applies structured outbound network and endpoint overrides in unit tests.
func (rt *Router) ConfigureTestNetwork(cfg NetworkTestConfig) {
	rt.outboundMu.Lock()
	rt.outboundPolicy = cfg.Outbound
	rt.outboundMu.Unlock()
	if rt.probe != nil {
		rt.probe.ConfigureTestNetwork(cfg)
	}
	if rt.cron != nil {
		rt.cron.SetOutboundPolicy(cfg.Outbound)
	}
	if rt.telegram != nil {
		rt.telegram.SetOutboundPolicy(cfg.Outbound)
		if strings.TrimSpace(cfg.TelegramBaseURL) != "" {
			rt.telegram.SetBaseURL(cfg.TelegramBaseURL)
		}
	}
	if rt.backup != nil {
		rt.backup.SetOutboundPolicy(cfg.Outbound)
	}
	if rt.master != nil {
		rt.master.SetOutboundPolicy(cfg.Outbound)
	}
}

// DispatchPanelNotification routes a panel event to enabled outbound channels (Telegram and/or Webhook).
func (rt *Router) DispatchPanelNotification(ctx context.Context, settingsMain map[string]any, eventType, title, htmlBody, plainBody string) bool {
	if rt.telegram == nil {
		return false
	}
	return rt.telegram.DispatchPanelNotification(ctx, settingsMain, eventType, title, htmlBody, plainBody)
}

// WillDispatchPanelNotification reports whether a panel event would be delivered to any channel.
func (rt *Router) WillDispatchPanelNotification(settingsMain map[string]any, eventType string) bool {
	if rt.telegram == nil {
		return false
	}
	return rt.telegram.WillDispatchPanelNotification(settingsMain, eventType)
}

// NewRouter constructs the root HTTP handler with full security and routing middleware stack.
func NewRouter(opts RouterOptions) *Router {
	logMgr := opts.LogManager
	if logMgr == nil {
		fallbackOut := io.Discard
		if opts.Logger != nil {
			fallbackOut = opts.Logger.Writer()
		}
		if created, err := logging.NewManager(logging.Config{
			DisableFile: true,
			Output:      fallbackOut,
		}); err == nil {
			logMgr = created
		}
	}
	effectiveLogger := opts.Logger
	if effectiveLogger == nil && logMgr != nil {
		effectiveLogger = logMgr.StdLogger()
	}

	rt := &Router{
		auth:              opts.Auth,
		settings:          opts.Settings,
		cache:             opts.Cache,
		data:              opts.Data,
		guestbook:         opts.Guestbook,
		analytics:         opts.Analytics,
		auditLogs:         opts.AuditLogs,
		errorReports:      opts.ErrorReports,
		backup:            opts.Backup,
		cron:              opts.Cron,
		master:            opts.Master,
		system:            opts.System,
		webui:             opts.WebUI,
		staticFS:          opts.StaticFS,
		publicURL:         opts.PublicURL,
		cronSecret:        opts.CronSecret,
		githubToken:       strings.TrimSpace(opts.GitHubToken),
		logger:            effectiveLogger,
		logMgr:            logMgr,
		errLimiter:        newSlidingFingerprintLimiter(),
		previewLimiter:    newPublicPreviewRateLimiter(),
		releaseLimiter:    newPublicPreviewRateLimiterWithLimit(60),
		blockedLogLimiter: newSlidingFingerprintLimiter(),
		probe:             newProbeService(opts.Cache, opts.OutboundPolicy),
		outboundPolicy:    opts.OutboundPolicy,
		streamStopCh:      make(chan struct{}),
	}
	rt.telegram = telegram.NewService(telegram.Deps{
		Settings:                opts.Settings,
		Data:                    opts.Data,
		Cache:                   opts.Cache,
		Backup:                  opts.Backup,
		Cron:                    opts.Cron,
		Agent:                   newAgentTelegramOps(opts.Master),
		PublicURL:               opts.PublicURL,
		Logger:                  effectiveLogger,
		LogManager:              logMgr,
		OutboundPolicy:          opts.OutboundPolicy,
		RotateSubscriptionToken: rt.RotateSubscriptionToken,
	})
	if opts.Backup != nil {
		opts.Backup.SetAfterRestoreHook(func(ctx context.Context, settings map[string]any) {
			if rt.auth != nil {
				rt.auth.InvalidateAuthCache()
				if rt.master != nil {
					wt := ""
					if rt.settings != nil {
						if authMap, ok, _ := rt.settings.GetMap(ctx, repo.SettingsKeyAuth); ok {
							wt, _ = authMap["workerToken"].(string)
						}
					}
					if strings.TrimSpace(wt) != "" {
						rt.master.SetGlobalWorkerToken(strings.TrimSpace(wt))
					} else if strings.TrimSpace(rt.master.WorkerToken()) == "" {
						if tok, err := rt.auth.EnsureWorkerToken(ctx); err == nil {
							rt.master.SetGlobalWorkerToken(tok)
						}
					}
				}
			}
			if rt.master != nil {
				rt.SyncAgentNotifyFromSettings(ctx, settings)
				_, _ = rt.SyncMasterProfileBindings(ctx)
			}
		})
	}

	mux := http.NewServeMux()

	// 1. Worker-facing /api/v1/worker/* endpoints.
	if opts.Master != nil {
		opts.Master.SetEnvGitHubToken(rt.githubToken)
		opts.Master.SetGitHubConfigProvider(func() (string, string) {
			return rt.resolveSavedGitHubConfig(context.Background())
		})
		opts.Master.RegisterWorkerRoutes(mux)
	}

	// 1b. External Open API /api/ext/v1/* (independent Bearer token auth, exempt from admin cookie).
	mux.HandleFunc("/api/ext/v1", rt.handleExternalAPI)
	mux.HandleFunc("/api/ext/v1/", rt.handleExternalAPI)

	// 2. Public / mixed auth & config endpoints.
	if opts.Auth != nil && opts.Auth.HasDesktopToken() {
		mux.HandleFunc("/_desktop/bootstrap", rt.handleDesktopBootstrap)
	}
	mux.HandleFunc("/api/health", rt.handleHealth)
	mux.HandleFunc("/api/login", rt.handleLogin)
	mux.HandleFunc("/api/logout", rt.handleLogout) // POST-only enforced in handleLogout
	mux.HandleFunc("/api/public/config", rt.handlePublicConfig)
	mux.HandleFunc("/api/subconverter-config", rt.handleSubconverterConfig)
	mux.HandleFunc("/api/data", rt.handleData)
	mux.HandleFunc("/api/public/profiles", rt.handlePublicProfiles)
	mux.HandleFunc("/api/public/preview", rt.handlePublicPreview)
	mux.HandleFunc("/api/public/guestbook", rt.handlePublicGuestbook)
	mux.HandleFunc("/api/system/error-report", rt.handleSystemErrorReport)
	mux.HandleFunc("/api/github/release", rt.handleGithubRelease)
	mux.HandleFunc("/api/releases/batch", rt.handleReleasesBatch)
	mux.HandleFunc("/api/telegram/webhook", rt.telegram.HandleTelegramWebhook)
	mux.HandleFunc("/cron", rt.handleCronEndpoint)
	mux.HandleFunc("/cron/", rt.handleCronEndpoint)

	// 3. Public GET + Admin Write collections.
	mux.HandleFunc("/api/clients", rt.handleClients)
	mux.HandleFunc("/api/clients/", rt.handleClients)
	mux.HandleFunc("/api/public/cores", rt.handlePublicCores)
	mux.HandleFunc("/api/public/cores/", rt.handlePublicCores)
	mux.HandleFunc("/api/public/links", rt.handlePublicLinks)
	mux.HandleFunc("/api/public/links/", rt.handlePublicLinks)

	// 4. Admin-protected auth & 2FA endpoints.
	mux.HandleFunc("/api/auth/password", RequireAdmin(opts.Auth, rt.handleChangePassword))
	mux.HandleFunc("/api/auth/2fa/status", RequireAdmin(opts.Auth, rt.handleTwoFactorStatus))
	mux.HandleFunc("/api/auth/2fa/setup", RequireAdmin(opts.Auth, rt.handleTwoFactorSetup))
	mux.HandleFunc("/api/auth/2fa/enable", RequireAdmin(opts.Auth, rt.handleTwoFactorEnable))
	mux.HandleFunc("/api/auth/2fa/disable", RequireAdmin(opts.Auth, rt.handleTwoFactorDisable))

	// 5. Admin-protected CRUD, Probes, Tools & Settings endpoints.
	mux.HandleFunc("/api/subscriptions", RequireAdmin(opts.Auth, rt.handleSubscriptionsRouter))
	mux.HandleFunc("/api/subscriptions/", RequireAdmin(opts.Auth, rt.handleSubscriptionsRouter))
	mux.HandleFunc("/api/nodes/tcping", RequireAdmin(opts.Auth, rt.handleNodesTcping))
	mux.HandleFunc("/api/nodes/inspect", RequireAdmin(opts.Auth, rt.handleNodesInspect))
	mux.HandleFunc("/api/nodes", RequireAdmin(opts.Auth, rt.handleNodesRouter))
	mux.HandleFunc("/api/nodes/", RequireAdmin(opts.Auth, rt.handleNodesRouter))
	mux.HandleFunc("/api/profiles", RequireAdmin(opts.Auth, rt.handleProfilesRouter))
	mux.HandleFunc("/api/profiles/", RequireAdmin(opts.Auth, rt.handleProfilesRouter))
	mux.HandleFunc("/api/members", RequireAdmin(opts.Auth, rt.handleMembersRouter))
	mux.HandleFunc("/api/members/", RequireAdmin(opts.Auth, rt.handleMembersRouter))
	mux.HandleFunc("/api/tools/subscription-simulate", RequireAdmin(opts.Auth, rt.handleSubscriptionSimulate))
	mux.HandleFunc("/api/tools/parse-node", rt.handleToolsParseNode)
	mux.HandleFunc("/api/tools/export-clash", RequireAdmin(opts.Auth, rt.handleToolsExportClash))
	mux.HandleFunc("/api/settings/reset", RequireAdmin(opts.Auth, rt.handleSettingsReset))
	mux.HandleFunc("/api/settings/rotate-token", RequireAdmin(opts.Auth, rt.handleSettingsRotateToken))
	mux.HandleFunc("/api/settings", RequireAdmin(opts.Auth, rt.handleSettings))
	mux.HandleFunc("/api/backup/export", RequireAdmin(opts.Auth, rt.handleBackupExport))
	mux.HandleFunc("/api/backup/restore", RequireAdmin(opts.Auth, rt.handleBackupRestore))
	mux.HandleFunc("/api/backup/webdav/test", RequireAdmin(opts.Auth, rt.handleBackupWebdavTest))
	mux.HandleFunc("/api/backup/webdav/run", RequireAdmin(opts.Auth, rt.handleBackupWebdavRun))
	mux.HandleFunc("/api/backup/webdav/sqlite", RequireAdmin(opts.Auth, rt.handleBackupWebdavSQLiteRun))
	mux.HandleFunc("/api/backup/webdav/list", RequireAdmin(opts.Auth, rt.handleBackupWebdavList))
	mux.HandleFunc("/api/backup/webdav/download", RequireAdmin(opts.Auth, rt.handleBackupWebdavDownload))
	mux.HandleFunc("/api/backup/webdav/restore", RequireAdmin(opts.Auth, rt.handleBackupWebdavRestore))
	mux.HandleFunc("/api/backup/webdav/delete", RequireAdmin(opts.Auth, rt.handleBackupWebdavDelete))
	mux.HandleFunc("/api/backup/r2/test", RequireAdmin(opts.Auth, rt.handleBackupR2Test))
	mux.HandleFunc("/api/backup/r2/run", RequireAdmin(opts.Auth, rt.handleBackupR2Run))
	mux.HandleFunc("/api/backup/r2/sqlite", RequireAdmin(opts.Auth, rt.handleBackupR2SQLiteRun))
	mux.HandleFunc("/api/backup/r2/list", RequireAdmin(opts.Auth, rt.handleBackupR2List))
	mux.HandleFunc("/api/backup/r2/download", RequireAdmin(opts.Auth, rt.handleBackupR2Download))
	mux.HandleFunc("/api/backup/r2/restore", RequireAdmin(opts.Auth, rt.handleBackupR2Restore))
	mux.HandleFunc("/api/backup/r2/delete", RequireAdmin(opts.Auth, rt.handleBackupR2Delete))
	mux.HandleFunc("/api/backup/sqlite", RequireAdmin(opts.Auth, rt.handleBackupSQLite))
	mux.HandleFunc("/api/rule-templates", RequireAdmin(opts.Auth, rt.handleRuleTemplates))
	mux.HandleFunc("/api/guestbook/manage", RequireAdmin(opts.Auth, rt.handleGuestbookManage))
	mux.HandleFunc("/api/sub-access/summary", RequireAdmin(opts.Auth, rt.handleAnalyticsSummary))
	mux.HandleFunc("/api/sub-access/geo", RequireAdmin(opts.Auth, rt.handleAnalyticsGeo))
	mux.HandleFunc("/api/sub-access/records", RequireAdmin(opts.Auth, rt.handleAnalyticsEvents))
	mux.HandleFunc("/api/sub-access", RequireAdmin(opts.Auth, rt.handleAnalyticsRoot))
	mux.HandleFunc("/api/node-count", RequireAdmin(opts.Auth, rt.handleNodeCount))
	mux.HandleFunc("/api/detect-airport-name", RequireAdmin(opts.Auth, rt.handleDetectAirportName))
	mux.HandleFunc("/api/fetch-external-url", RequireAdmin(opts.Auth, rt.handleFetchExternalURL))
	mux.HandleFunc("/api/batch-update-nodes", RequireAdmin(opts.Auth, rt.handleBatchUpdateNodes))
	mux.HandleFunc("/api/subscription-nodes", RequireAdmin(opts.Auth, rt.handleSubscriptionNodes))
	mux.HandleFunc("/api/operators/preview", RequireAdmin(opts.Auth, rt.handleOperatorsPreview))
	mux.HandleFunc("/api/parse-subscription", RequireAdmin(opts.Auth, rt.handleParseSubscription))
	mux.HandleFunc("/api/subconverter/test", RequireAdmin(opts.Auth, rt.handleSubconverterTest))
	mux.HandleFunc("/api/shortlink/test", RequireAdmin(opts.Auth, rt.handleShortlinkTest))
	mux.HandleFunc("/api/shortlink/create", RequireAdmin(opts.Auth, rt.handleShortlinkCreate))
	mux.HandleFunc("/api/test-notification", RequireAdmin(opts.Auth, rt.telegram.HandleTestNotification))
	mux.HandleFunc("/api/telegram/setup", RequireAdmin(opts.Auth, rt.telegram.HandleTelegramSetup))
	mux.HandleFunc("/api/system/tls", RequireAdmin(opts.Auth, rt.handleSystemTLS))
	mux.HandleFunc("/api/system/tls/test", RequireAdmin(opts.Auth, rt.handleSystemTLSTest))
	mux.HandleFunc("/api/system/tls/reload", RequireAdmin(opts.Auth, rt.handleSystemTLSReload))
	mux.HandleFunc("/api/system/restart", RequireAdmin(opts.Auth, rt.handleSystemRestart))
	mux.HandleFunc("/api/system/logs", RequireAdmin(opts.Auth, rt.handleSystemLogs))
	mux.HandleFunc("/api/system/logs/ws", RequireAdmin(opts.Auth, rt.handleSystemLogsWS))
	mux.HandleFunc("/api/system/logs/level", RequireAdmin(opts.Auth, rt.handleSystemLogsLevel))
	mux.HandleFunc("/api/system/logs/download", RequireAdmin(opts.Auth, rt.handleSystemLogsDownload))
	mux.HandleFunc("/api/system/audit-logs", RequireAdmin(opts.Auth, rt.handleSystemAuditLogs))
	mux.HandleFunc("/api/system/diagnostics/bundle", RequireAdmin(opts.Auth, rt.handleSystemDiagnosticsBundle))
	mux.HandleFunc("/api/system/error-reports", RequireAdmin(opts.Auth, rt.handleSystemErrorReports))

	// 6. Admin-protected Agent control-plane (in-process direct calls + atomic node sync).
	mux.HandleFunc("/api/agent/config", RequireAdmin(opts.Auth, rt.handleAgentConfig))
	mux.HandleFunc("/api/agent/", RequireAdmin(opts.Auth, rt.handleAgentControlPlane))

	// 7. Fallback for unmatched /api/* routes.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "API route not found"})
	})

	// 8. Root dispatcher: static assets -> dynamic subscriptions -> L7 page access + embedded Vue SPA fallback.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		if rt.webui != nil && webui.IsPublicStaticAssetRequest(r.Method, r.URL.Path) {
			rt.webui.ServeHTTP(w, r)
			return
		}
		if rt.tryHandleSubscriptionRequest(w, r) {
			return
		}

		settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
		if err != nil {
			settingsMain = map[string]any{}
		}
		authenticated := authenticateRequestCached(rt.auth, r).Authenticated
		panelBase := auth.ResolvePanelBasePath(settingsMain)
		if !EvaluatePageAccess(r, settingsMain, authenticated) {
			disguise, _ := settingsMain["disguise"].(map[string]any)
			WriteDisguiseBlockedResponse(w, r, disguise)
			return
		}
		if authenticated && normalizeRequestPathname(r.URL.Path) == panelBase {
			target := auth.PanelDashboardPath(panelBase)
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
			w.Header().Set("Pragma", "no-cache")
			w.Header().Set("Expires", "0")
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if rt.webui != nil {
			hasCustom := auth.IsCustomPanelBasePath(panelBase)
			exposedPanelBase := ""
			if authenticated || !hasCustom || isWithinPanelBasePath(r.URL.Path, panelBase) {
				exposedPanelBase = panelBase
			}
			ctxWithCfg := webui.WithAppBootstrapConfig(r.Context(), webui.AppBootstrapConfig{
				PanelBasePath:      exposedPanelBase,
				HasCustomPanelPath: hasCustom,
			})
			rt.webui.ServeHTTP(w, r.WithContext(ctxWithCfg))
			return
		}
		http.NotFound(w, r)
	})

	allowDevOrigins := strings.TrimSpace(opts.DevProxyURL) != ""
	var h http.Handler = mux
	h = SessionRenewalMiddleware(opts.Auth, h)
	h = CSRFMiddlewareWithDev(opts.CORSOrigins, allowDevOrigins, h)
	h = CORSMiddlewareWithDev(opts.CORSOrigins, allowDevOrigins, h)
	h = SecurityHeadersMiddleware(h)
	h = requestLogMiddlewareWithManager(logMgr, effectiveLogger, h)
	h = recoverMiddlewareWithManager(logMgr, effectiveLogger, h)
	rt.handler = h
	return rt
}

// ServeHTTP implements http.Handler.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rt.handler.ServeHTTP(w, r)
}

// StartTelegramPolling starts the optional Telegram Bot Long Polling loop in the background.
func (rt *Router) StartTelegramPolling(ctx context.Context) {
	if rt == nil || rt.telegram == nil {
		return
	}
	rt.telegram.StartPolling(ctx)
}

type agentTelegramOps struct {
	master *agent.MasterServer
}

func newAgentTelegramOps(master *agent.MasterServer) telegram.AgentOps {
	if master == nil {
		return nil
	}
	return &agentTelegramOps{master: master}
}

func (a *agentTelegramOps) ListWorkerSummaries() []telegram.WorkerSummary {
	if a == nil || a.master == nil {
		return nil
	}
	raw := a.master.ListWorkerSummaries()
	out := make([]telegram.WorkerSummary, 0, len(raw))
	for _, item := range raw {
		coresCopy := make(map[string]telegram.CoreStatus, len(item.Cores))
		for k, st := range item.Cores {
			coresCopy[k] = telegram.CoreStatus{Installed: st.Installed, Running: st.Running}
		}
		out = append(out, telegram.WorkerSummary{
			ID:         item.ID,
			Name:       item.Name,
			Region:     item.Region,
			PublicHost: item.PublicHost,
			Online:     item.Online,
			Cores:      coresCopy,
			LastError:  item.LastError,
		})
	}
	return out
}

func (a *agentTelegramOps) ListCertSummaries() []telegram.CertSummary {
	if a == nil || a.master == nil {
		return nil
	}
	raw := a.master.ListCertSummaries()
	out := make([]telegram.CertSummary, 0, len(raw))
	for _, item := range raw {
		out = append(out, telegram.CertSummary{
			Domain:     item.Domain,
			Source:     item.Source,
			WorkerName: item.WorkerName,
			DaysLeft:   item.DaysLeft,
			Method:     item.Method,
		})
	}
	return out
}

func (a *agentTelegramOps) DispatchRestartCommand(workerQuery, core string) (string, string, error) {
	if a == nil || a.master == nil {
		return "", "", nil
	}
	return a.master.DispatchRestartCommand(workerQuery, core)
}
