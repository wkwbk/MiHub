package api

import (
	"context"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/cron"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
	"github.com/wkwbk/MiHub/internal/telegram"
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
	PublicIcons    *repo.PublicIconRepo
	Backup         *backup.Service
	Cron           *cron.Scheduler
	Master         *agent.MasterServer
	Events         *events.Bus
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

type routerLimiters struct {
	err        *slidingFingerprintLimiter
	preview    *publicPreviewRateLimiter
	release    *publicPreviewRateLimiter
	extAPIFail *extAPIFailRateLimiter
	cronFail   *extAPIFailRateLimiter
	blockedLog *slidingFingerprintLimiter
}

type routerFlights struct {
	preview   netutil.Singleflight[map[string]any]
	release   netutil.Singleflight[releaseFetchResult]
	cnCloudIP netutil.Singleflight[bool]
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
	publicIcons           *repo.PublicIconRepo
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
	limiters              routerLimiters
	flights               routerFlights
	probe                 *probeService
	resources             *resourceService
	subSvc                *subscriptionService
	notifier              *telegram.NotificationDispatcher
	telegram              *telegram.Service
	bus                   *events.Bus
	outboundMu            sync.RWMutex
	outboundPolicy        netutil.OutboundPolicy
	analyticsBuf          *analyticsCollector
	telemetry             *telemetryFlusher
	streamStopOnce        sync.Once
	streamStopCh          chan struct{}
	extMux                *http.ServeMux
	handler               http.Handler
}

// Shutdown drains pending asynchronous tasks until completion or ctx expiry.
func (rt *Router) Shutdown(ctx context.Context) {
	if rt == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if rt.bus != nil {
		rt.bus.Shutdown(ctx)
	}
	if rt.telegram != nil {
		rt.telegram.Shutdown(ctx)
	}
	if rt.telemetry != nil {
		rt.telemetry.Stop(ctx)
	}
	rt.subSvc.Shutdown(ctx)
	subscription.DrainBackgroundRefreshes(ctx)
	rt.FlushAnalytics(ctx)
	if rt.analyticsBuf != nil {
		rt.analyticsBuf.Stop(ctx)
	}
}

// DrainSubscriptionRefreshes waits for in-flight SWR subscription refreshes on this router.
func (rt *Router) DrainSubscriptionRefreshes(ctx context.Context) {
	if rt == nil || rt.subSvc == nil {
		return
	}
	rt.subSvc.Shutdown(ctx)
}

// WaitTelegramWebhooks waits until active asynchronous Telegram webhook tasks finish or ctx expires.
func (rt *Router) WaitTelegramWebhooks(ctx context.Context) error {
	if rt == nil || rt.telegram == nil {
		return nil
	}
	return rt.telegram.WaitWebhookTasks(ctx)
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
	if rt.notifier != nil {
		rt.notifier.SetOutboundPolicy(cfg.Outbound)
		if strings.TrimSpace(cfg.TelegramBaseURL) != "" {
			rt.notifier.SetBaseURL(cfg.TelegramBaseURL)
		}
	}
	if rt.backup != nil {
		rt.backup.SetOutboundPolicy(cfg.Outbound)
	}
	if rt.master != nil {
		rt.master.SetOutboundPolicy(cfg.Outbound)
	}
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

	eventBus := opts.Events
	if eventBus == nil {
		eventBus = events.NewBus(effectiveLogger, 2, 256)
	}

	notifier := telegram.NewNotificationDispatcher(opts.Settings, opts.OutboundPolicy, "")

	rt := &Router{
		auth:         opts.Auth,
		settings:     opts.Settings,
		cache:        opts.Cache,
		data:         opts.Data,
		guestbook:    opts.Guestbook,
		analytics:    opts.Analytics,
		auditLogs:    opts.AuditLogs,
		errorReports: opts.ErrorReports,
		publicIcons:  opts.PublicIcons,
		backup:       opts.Backup,
		cron:         opts.Cron,
		master:       opts.Master,
		bus:          eventBus,
		system:       opts.System,
		webui:        opts.WebUI,
		staticFS:     opts.StaticFS,
		publicURL:    opts.PublicURL,
		cronSecret:   opts.CronSecret,
		githubToken:  strings.TrimSpace(opts.GitHubToken),
		logger:       effectiveLogger,
		logMgr:       logMgr,
		limiters: routerLimiters{
			err:        newSlidingFingerprintLimiter(),
			preview:    newPublicPreviewRateLimiter(),
			release:    newPublicPreviewRateLimiterWithLimit(60),
			extAPIFail: newExtAPIFailRateLimiter(),
			cronFail:   newExtAPIFailRateLimiter(),
			blockedLog: newSlidingFingerprintLimiter(),
		},
		probe:          newProbeService(opts.Cache, opts.OutboundPolicy),
		notifier:       notifier,
		outboundPolicy: opts.OutboundPolicy,
		analyticsBuf:   newAnalyticsCollector(opts.Analytics),
		telemetry:      newTelemetryFlusher(opts.Data),
		streamStopCh:   make(chan struct{}),
	}
	rt.resources = newResourceService(resourceServiceDeps{
		data:             opts.Data,
		cache:            opts.Cache,
		settings:         opts.Settings,
		master:           opts.Master,
		syncProfileUpd:   rt.syncSinkOnProfileUpdated,
		syncProfilesDel:  rt.syncSinkOnProfilesDeleted,
		syncAuthBindings: rt.SyncMasterProfileBindings,
	})
	rt.subSvc = newSubscriptionService(subscriptionServiceDeps{
		data:           opts.Data,
		cache:          opts.Cache,
		settings:       opts.Settings,
		master:         opts.Master,
		probe:          rt.probe,
		outboundPolicy: rt.getOutboundPolicy,
	})
	rt.registerEventSubscribers()
	rt.telegram = telegram.NewService(telegram.Deps{
		Settings:                opts.Settings,
		Data:                    opts.Data,
		Cache:                   opts.Cache,
		Backup:                  opts.Backup,
		Cron:                    opts.Cron,
		Agent:                   newAgentTelegramOps(opts.Master),
		Notifier:                notifier,
		PublicURL:               opts.PublicURL,
		Logger:                  effectiveLogger,
		LogManager:              logMgr,
		OutboundPolicy:          opts.OutboundPolicy,
		RotateSubscriptionToken: rt.RotateSubscriptionToken,
	})

	rt.extMux = rt.buildExternalAPIMux()
	mux := http.NewServeMux()
	rt.registerRoutes(mux, opts)

	allowDevOrigins := strings.TrimSpace(opts.DevProxyURL) != ""
	var h http.Handler = mux
	h = SessionRenewalMiddleware(opts.Auth, h)
	h = CSRFMiddlewareWithDev(opts.CORSOrigins, allowDevOrigins, h)
	h = CORSMiddlewareWithDev(opts.CORSOrigins, allowDevOrigins, h)
	h = SecurityHeadersMiddleware(h)
	h = recoverMiddlewareWithManager(logMgr, effectiveLogger, h)
	h = requestLogMiddlewareWithManager(logMgr, effectiveLogger, h)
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
