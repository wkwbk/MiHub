package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/cron"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/notify"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/secrets"
	"github.com/wkwbk/MiHub/internal/telegram"
	"github.com/wkwbk/MiHub/internal/webui"
)

// AppMode selects whether the Master runtime runs in standalone server mode or embedded desktop mode.
type AppMode string

const (
	AppModeServer  AppMode = "server"
	AppModeDesktop AppMode = "desktop"
)

// AuthMode selects admin authentication mechanisms.
type AuthMode string

const (
	AuthModeCookie AuthMode = "cookie"
	AuthModeDual   AuthMode = "dual"
)

// Options configures an embedded or standalone MiHub Master application instance.
type Options struct {
	Mode                  AppMode
	DataDir               string
	CertsDir              string
	TLSCertFile           string
	TLSKeyFile            string
	DisableTLS            bool
	TLSReloadInterval     time.Duration
	ListenAddr            string
	FallbackListenAddr    string
	AuthMode              AuthMode
	DesktopToken          string
	WorkerToken           string
	AdminPassword         string
	CookieSecret          string
	MasterKey             string
	CORSOrigins           []string
	PublicURL             string
	StaticFS              fs.FS
	DevProxyURL           string
	ProbeCoreBin          string
	ProbeXrayBin          string
	ProbeMihomoBin        string
	Repo                  string
	Version               string
	TurnstileSiteKey      string
	TurnstileSecretKey    string
	DisableLoginTurnstile bool
	DisableLogin2FA       bool
	AllowPrivateFetch     bool
	CronSecret            string
	GitHubToken           string
	Logger                *log.Logger
	LogManager            *logging.Manager
	LogLevel              string
	LogFormat             string
	LogDir                string
	LogHTTPAll            bool
	LogMaxSizeMB          int
	LogMaxBackups         int
	LogMaxAgeDays         int
}

// App defines the decoupled application lifecycle for CLI/systemd and MyGo/WebView desktop wrappers.
type App interface {
	Start(ctx context.Context) error
	Addr() net.Addr
	BaseURL() string
	ServeErr() <-chan error
	Shutdown(ctx context.Context) error
}

// MasterApp implements App using SQLite WAL storage, embedded WebUI, Auth, and MasterServer.
type MasterApp struct {
	opts         Options
	customLogger bool

	mu             sync.Mutex
	starting       bool
	started        bool
	shuttingDown   bool
	restarting     bool
	logMgr         *logging.Manager
	ownedLogMgr    bool
	database       *db.DB
	settingsRepo   *repo.SettingsRepo
	master         *agent.MasterServer
	backup         *backup.Service
	cron           *cron.Scheduler
	authSvc        *auth.Service
	router         *api.Router
	baseListener   net.Listener
	pump           *acceptPump
	chanLn         *channelListener
	server         *http.Server
	serverGen      uint64
	tlsActive      bool
	certReloader   *CertReloader
	activeCertFile string
	activeKeyFile  string
	serveErr       chan error
	serveErrOnce   sync.Once
	runCtx         context.Context
	cancel         context.CancelFunc
	httpBaseCtx    context.Context
	httpBaseCancel context.CancelFunc
	restartWG      sync.WaitGroup
	bgWG           sync.WaitGroup
}

// New constructs a MasterApp without opening files or listening sockets until Start is called.
func New(opts Options) *MasterApp {
	if strings.TrimSpace(opts.DataDir) == "" {
		opts.DataDir = "./data/master"
	}
	if strings.TrimSpace(opts.ListenAddr) == "" {
		opts.ListenAddr = "127.0.0.1:18080"
	}
	if opts.Mode == "" {
		opts.Mode = AppModeServer
	}
	if opts.Mode != AppModeDesktop {
		opts.DesktopToken = ""
	}
	if opts.AuthMode == "" {
		opts.AuthMode = AuthModeCookie
	}
	customLogger := opts.Logger != nil
	if opts.Version != "" {
		agent.SetMasterVersion(opts.Version)
	}
	return &MasterApp{
		opts:         opts,
		customLogger: customLogger,
		serveErr:     make(chan error, 1),
	}
}

// Start opens SQLite, runs migrations, initializes services, binds ListenAddr, and begins serving.
func (a *MasterApp) Start(ctx context.Context) error {
	a.mu.Lock()
	if a.started || a.starting {
		a.mu.Unlock()
		return fmt.Errorf("app already started")
	}
	a.starting = true
	opts := a.opts
	customLogger := a.customLogger
	a.mu.Unlock()

	isDesktop := opts.isDesktopMode()
	envCert := strings.TrimSpace(opts.TLSCertFile)
	envKey := strings.TrimSpace(opts.TLSKeyFile)
	if !isDesktop && !opts.DisableTLS && (envCert == "") != (envKey == "") {
		a.mu.Lock()
		a.starting = false
		a.mu.Unlock()
		return fmt.Errorf("both --tls-cert (MIHUB_TLS_CERT) and --tls-key (MIHUB_TLS_KEY) must be set together")
	}

	var (
		startSucceeded bool
		logMgr         = opts.LogManager
		ownedLogMgr    bool
		database       *db.DB
		master         *agent.MasterServer
		router         *api.Router
		baseLn         net.Listener
	)
	defer func() {
		if startSucceeded {
			return
		}
		if baseLn != nil {
			_ = baseLn.Close()
		}
		if router != nil {
			drainCtx, drainCancel := context.WithTimeout(context.Background(), 3*time.Second)
			router.Shutdown(drainCtx)
			drainCancel()
		}
		if master != nil {
			_ = master.Close()
		}
		if database != nil {
			_ = database.Close()
		}
		if ownedLogMgr && logMgr != nil {
			_ = logMgr.Close()
		}
		a.mu.Lock()
		a.starting = false
		if ownedLogMgr && a.logMgr == logMgr {
			a.logMgr = nil
			a.ownedLogMgr = false
		}
		a.mu.Unlock()
	}()

	effectiveLogger := opts.Logger
	if logMgr == nil {
		logCfg := logging.Config{
			Level:         opts.LogLevel,
			Format:        opts.LogFormat,
			LogHTTPAll:    opts.LogHTTPAll,
			MaxFileSizeMB: opts.LogMaxSizeMB,
			MaxBackups:    opts.LogMaxBackups,
			MaxAgeDays:    opts.LogMaxAgeDays,
		}
		if customLogger && opts.Logger != nil {
			logCfg.Output = opts.Logger.Writer()
			logCfg.DisableFile = true
			logCfg.Format = "text"
		} else {
			logCfg.Output = os.Stderr
			resolvedLogDir := strings.TrimSpace(opts.LogDir)
			if resolvedLogDir == "" {
				resolvedLogDir = filepath.Join(opts.DataDir, "logs")
			}
			logCfg.Dir = resolvedLogDir
			if isDesktop {
				logCfg.Filename = "desktop.log"
			} else {
				logCfg.Filename = "master.log"
			}
		}
		createdMgr, logErr := logging.NewManager(logCfg)
		if logErr != nil {
			return fmt.Errorf("init log manager: %w", logErr)
		}
		logMgr = createdMgr
		ownedLogMgr = true
		effectiveLogger = logMgr.StdLogger()
	} else if effectiveLogger == nil {
		effectiveLogger = logMgr.StdLogger()
	}
	opts.Logger = effectiveLogger

	dbPath := db.ResolvePath(opts.DataDir)
	var err error
	database, err = db.Open(ctx, dbPath)
	if err != nil {
		return err
	}

	settingsRepo := repo.NewSettingsRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	dataRepo := repo.NewDataRepo(database)
	guestbookRepo := repo.NewGuestbookRepo(database)
	analyticsRepo := repo.NewAnalyticsRepo(database)
	auditLogRepo := repo.NewAuditLogRepo(database)
	errorReportRepo := repo.NewErrorReportRepo(database)
	publicIconRepo := repo.NewPublicIconRepo(database)
	authSessionRepo := repo.NewAuthSessionRepo(database)

	keyring, err := secrets.LoadOrCreateKeyring(opts.DataDir, opts.MasterKey)
	if err != nil {
		return fmt.Errorf("init secrets keyring: %w", err)
	}
	settingsRepo.SetKeyring(keyring)
	dataRepo.SetKeyring(keyring)
	if migErr := settingsRepo.MigratePlaintextSecrets(ctx); migErr != nil {
		return fmt.Errorf("migrate settings secrets: %w", migErr)
	}
	if migErr := dataRepo.MigratePlaintextSharePasscodes(ctx); migErr != nil {
		return fmt.Errorf("migrate profile share passcodes: %w", migErr)
	}

	effectiveDesktopToken := ""
	if isDesktop {
		effectiveDesktopToken = opts.DesktopToken
	}

	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo:     settingsRepo,
		CacheRepo:        cacheRepo,
		Sessions:         authSessionRepo,
		EnvAdminPassword: opts.AdminPassword,
		EnvCookieSecret:  opts.CookieSecret,
		AuthMode:         string(opts.AuthMode),
		DesktopToken:     effectiveDesktopToken,
		TurnstileEnv: auth.TurnstileEnv{
			SiteKey:               opts.TurnstileSiteKey,
			SecretKey:             opts.TurnstileSecretKey,
			DisableLoginTurnstile: opts.DisableLoginTurnstile,
		},
		DisableLogin2FA: opts.DisableLogin2FA,
	})
	if _, err := authSvc.EnsureCookieSecret(ctx); err != nil {
		return fmt.Errorf("ensure cookie secret: %w", err)
	}

	effectiveWorkerToken := strings.TrimSpace(opts.WorkerToken)
	if effectiveWorkerToken == "" {
		wt, err := authSvc.EnsureWorkerToken(ctx)
		if err != nil {
			return fmt.Errorf("ensure worker token: %w", err)
		}
		effectiveWorkerToken = wt
	}

	if !authSvc.HasDesktopToken() {
		if hasPw, err := authSvc.HasEffectivePassword(ctx); err == nil && !hasPw {
			logMgr.Module("system").Warn(`未检测到管理员密码，请先执行 "mihub-master init" 初始化，或设置 ADMIN_PASSWORD 环境变量`, "op", "auth.init_check")
		}
	}

	master, err = agent.NewMasterServerWithKeyring(
		database,
		effectiveWorkerToken,
		opts.ProbeCoreBin,
		opts.DataDir,
		keyring,
	)
	if err != nil {
		return fmt.Errorf("init master server: %w", err)
	}
	if migErr := master.MigratePlaintextSecrets(ctx); migErr != nil {
		return fmt.Errorf("migrate agent secrets: %w", migErr)
	}
	if strings.TrimSpace(opts.ProbeXrayBin) != "" {
		master.SetProbeXrayBin(opts.ProbeXrayBin)
	}
	if strings.TrimSpace(opts.ProbeMihomoBin) != "" {
		master.SetProbeMihomoBin(opts.ProbeMihomoBin)
	}
	if strings.TrimSpace(opts.Repo) != "" {
		master.SetRepoSlug(opts.Repo)
	}
	if strings.TrimSpace(opts.CertsDir) != "" {
		master.SetCertsDir(opts.CertsDir)
	}
	master.SetNotifyConfigProvider(func() notify.Config {
		settingsMain, _, getErr := settingsRepo.GetMap(context.Background(), repo.SettingsKeyMain)
		if getErr != nil || settingsMain == nil {
			return notify.DefaultConfig()
		}
		return telegram.ResolveNotificationSettings(settingsMain).ToAgentNotifyConfig()
	})

	var (
		initialReloader *CertReloader
		initialCert     string
		initialKey      string
		tlsEnabled      bool
	)
	switch {
	case isDesktop || opts.DisableTLS:
	case envCert != "" && envKey != "":
		reloader, loadErr := NewCertReloader(envCert, envKey, opts.TLSReloadInterval, opts.Logger)
		if loadErr != nil {
			return fmt.Errorf("load panel TLS certificate: %w", loadErr)
		}
		reloader.SetLogManager(logMgr)
		initialReloader = reloader
		initialCert = envCert
		initialKey = envKey
		tlsEnabled = true
	default:
		var stored PanelTLSConfig
		found, getErr := settingsRepo.GetJSON(ctx, repo.SettingsKeyPanelTLS, &stored)
		if getErr != nil {
			return fmt.Errorf("read panel TLS settings: %w", getErr)
		}
		if found && stored.Enabled {
			cFile := strings.TrimSpace(stored.CertFile)
			kFile := strings.TrimSpace(stored.KeyFile)
			if cFile == "" || kFile == "" {
				return fmt.Errorf("panel TLS is enabled in database but certificate/key paths are empty (recover with MIHUB_DISABLE_TLS=true or `mihub-master disable-tls`)")
			}
			reloader, loadErr := NewCertReloader(cFile, kFile, opts.TLSReloadInterval, opts.Logger)
			if loadErr != nil {
				return fmt.Errorf("load persisted panel TLS certificate (recover with MIHUB_DISABLE_TLS=true or `mihub-master disable-tls`): %w", loadErr)
			}
			reloader.SetLogManager(logMgr)
			initialReloader = reloader
			initialCert = cFile
			initialKey = kFile
			tlsEnabled = true
		}
	}

	outboundPolicy := netutil.OutboundPolicy{
		AllowPrivate: opts.AllowPrivateFetch,
	}
	eventBus := events.NewBus(effectiveLogger, 2, 256)
	eventBus.Subscribe(events.TopicNodesSynced, func(ctx context.Context, _ any) {
		repo.InvalidateNodeCaches(ctx, cacheRepo, dataRepo)
	})
	master.SetOutboundPolicy(outboundPolicy)
	master.SetEventBus(eventBus)
	master.SetPanelTLSUsageChecker(a.IsPanelTLSUsingPaths)
	backupSvc := backup.NewService(backup.Deps{
		DB:          database,
		Settings:    settingsRepo,
		Cache:       cacheRepo,
		Data:        dataRepo,
		Guestbook:   guestbookRepo,
		Analytics:   analyticsRepo,
		PublicIcons: publicIconRepo,
		Agent:       master,
		Events:      eventBus,
	})
	backupSvc.SetOutboundPolicy(outboundPolicy)
	backupSvc.SetKeyring(keyring)
	cronScheduler := cron.NewScheduler(cron.Deps{
		DB:             database,
		Settings:       settingsRepo,
		Cache:          cacheRepo,
		Data:           dataRepo,
		Analytics:      analyticsRepo,
		AuditLogs:      auditLogRepo,
		ErrorReports:   errorReportRepo,
		AuthSessions:   authSessionRepo,
		Backup:         backupSvc,
		Events:         eventBus,
		Logger:         opts.Logger,
		LogManager:     logMgr,
		OutboundPolicy: outboundPolicy,
	})

	webHandler := webui.NewHandler(opts.StaticFS, opts.DevProxyURL)
	router = api.NewRouter(api.RouterOptions{
		Auth:           authSvc,
		Settings:       settingsRepo,
		Cache:          cacheRepo,
		Data:           dataRepo,
		Guestbook:      guestbookRepo,
		Analytics:      analyticsRepo,
		AuditLogs:      auditLogRepo,
		ErrorReports:   errorReportRepo,
		PublicIcons:    publicIconRepo,
		Backup:         backupSvc,
		Cron:           cronScheduler,
		Master:         master,
		Events:         eventBus,
		System:         a,
		WebUI:          webHandler,
		StaticFS:       opts.StaticFS,
		CORSOrigins:    opts.CORSOrigins,
		DevProxyURL:    opts.DevProxyURL,
		PublicURL:      opts.PublicURL,
		CronSecret:     opts.CronSecret,
		GitHubToken:    opts.GitHubToken,
		Logger:         opts.Logger,
		LogManager:     logMgr,
		OutboundPolicy: outboundPolicy,
	})
	cronScheduler.AttachRuntimeCallbacks(
		func(ctx context.Context, force bool, source string) (map[string]any, int) {
			return router.RotateSubscriptionToken(ctx, opts.PublicURL, force, source)
		},
		router.RunScheduledNodeProbe,
	)

	if _, syncErr := router.SyncMasterProfileBindings(ctx); syncErr != nil {
		logMgr.Module("system").Warn("initial profile auth bindings sync failed", "op", "auth_matrix.init", "err", syncErr.Error())
	}

	baseLn, err = net.Listen("tcp", opts.ListenAddr)
	if err != nil {
		if fb := strings.TrimSpace(opts.FallbackListenAddr); fb != "" && fb != opts.ListenAddr {
			logMgr.Module("system").Warn("preferred listen addr unavailable, falling back", "op", "system.listen_fallback", "addr", opts.ListenAddr, "fallback", fb, "err", err.Error())
			baseLn, err = net.Listen("tcp", fb)
		}
		if err != nil {
			return fmt.Errorf("listen %s: %w", opts.ListenAddr, err)
		}
	}

	runCtx, cancel := context.WithCancel(context.Background())
	httpBaseCtx, httpBaseCancel := context.WithCancel(context.Background())
	pump := newAcceptPump(baseLn)

	a.mu.Lock()
	a.opts.Logger = effectiveLogger
	a.logMgr = logMgr
	a.ownedLogMgr = ownedLogMgr
	a.database = database
	a.settingsRepo = settingsRepo
	a.master = master
	a.backup = backupSvc
	a.cron = cronScheduler
	a.authSvc = authSvc
	a.router = router
	a.baseListener = baseLn
	a.pump = pump
	a.runCtx = runCtx
	a.cancel = cancel
	a.httpBaseCtx = httpBaseCtx
	a.httpBaseCancel = httpBaseCancel
	a.starting = false
	a.started = true
	a.shuttingDown = false
	a.restarting = false
	a.serverGen = 1
	a.tlsActive = tlsEnabled
	a.certReloader = initialReloader
	a.activeCertFile = initialCert
	a.activeKeyFile = initialKey

	var tlsCfg *tls.Config
	if initialReloader != nil {
		tlsCfg = initialReloader.TLSConfig()
	}
	a.startHTTPGenerationLocked(tlsCfg)
	master.StartWatchers(runCtx)
	cronScheduler.Start(runCtx)
	a.bgWG.Add(1)
	go func() {
		defer a.bgWG.Done()
		router.StartTelegramPolling(runCtx)
	}()
	startSucceeded = true
	a.mu.Unlock()

	return nil
}

func (a *MasterApp) emitServeErr(err error) {
	a.serveErrOnce.Do(func() {
		a.serveErr <- err
	})
}

func (a *MasterApp) startHTTPGenerationLocked(tlsCfg *tls.Config) {
	gen := a.serverGen
	baseCtx := a.httpBaseCtx
	if baseCtx == nil {
		baseCtx = a.runCtx
	}
	chanLn := a.pump.newListener(tlsCfg)
	srv := &http.Server{
		Handler:           a.router,
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	a.chanLn = chanLn
	a.server = srv

	go func(myGen uint64, s *http.Server, ln net.Listener) {
		err := s.Serve(ln)
		a.mu.Lock()
		isCurrent := a.serverGen == myGen
		shuttingDown := a.shuttingDown
		a.mu.Unlock()
		if !isCurrent {
			return
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !shuttingDown {
			a.emitServeErr(err)
			return
		}
		a.emitServeErr(nil)
	}(gen, srv, chanLn)
}

// Addr returns the bound TCP address (useful when ListenAddr is "127.0.0.1:0").
func (a *MasterApp) Addr() net.Addr {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.baseListener == nil {
		return nil
	}
	return a.baseListener.Addr()
}

// BaseURL returns the HTTP or HTTPS base URL for the bound listener.
func (a *MasterApp) BaseURL() string {
	a.mu.Lock()
	var addr net.Addr
	if a.baseListener != nil {
		addr = a.baseListener.Addr()
	}
	tlsActive := a.tlsActive
	a.mu.Unlock()
	if addr == nil {
		return ""
	}
	scheme := "http"
	if tlsActive {
		scheme = "https"
	}
	return scheme + "://" + addr.String()
}

// AuthService exposes the auth service (useful for tests or desktop initialization).
func (a *MasterApp) AuthService() *auth.Service {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.authSvc
}

// Router exposes the underlying HTTP router (useful for test configuration).
func (a *MasterApp) Router() *api.Router {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.router
}

// Master exposes the underlying MasterServer (useful for tests).
func (a *MasterApp) Master() *agent.MasterServer {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.master
}

// LogManager exposes the unified logging manager (if initialized).
func (a *MasterApp) LogManager() *logging.Manager {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.logMgr
}

// ServeErr exposes a buffered channel receiving the HTTP server exit error (or nil on clean shutdown).
func (a *MasterApp) ServeErr() <-chan error {
	return a.serveErr
}

// Shutdown gracefully stops HTTP serving, background watchers, flushes telemetry, and checkpoints SQLite.
func (a *MasterApp) Shutdown(ctx context.Context) error {
	a.mu.Lock()
	if !a.started {
		a.mu.Unlock()
		return nil
	}
	a.shuttingDown = true
	a.started = false
	cancel := a.cancel
	httpBaseCancel := a.httpBaseCancel
	pump := a.pump
	srv := a.server
	cronSched := a.cron
	master := a.master
	router := a.router
	database := a.database
	a.mu.Unlock()

	var errs []string
	if cancel != nil {
		cancel()
	}
	a.restartWG.Wait()
	if router != nil {
		router.StopStreams()
	}
	if master != nil {
		master.StopPanelEvents()
	}
	if pump != nil {
		pump.Stop()
	}
	if srv != nil {
		srv.SetKeepAlivesEnabled(false)
		httpCtx := ctx
		var httpCancel context.CancelFunc
		if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
			rem := time.Until(deadline)
			if rem > 2*time.Second {
				budget := min((rem*3)/5, 5*time.Second)
				httpCtx, httpCancel = context.WithTimeout(ctx, budget)
			}
		}
		if err := srv.Shutdown(httpCtx); err != nil {
			errs = append(errs, fmt.Sprintf("http shutdown: %v", err))
			_ = srv.Close()
		}
		if httpCancel != nil {
			httpCancel()
		}
	}
	if httpBaseCancel != nil {
		httpBaseCancel()
	}
	a.emitServeErr(nil)
	if cronSched != nil {
		cronDone := make(chan struct{})
		go func() {
			cronSched.Stop()
			close(cronDone)
		}()
		select {
		case <-cronDone:
		case <-ctx.Done():
			errs = append(errs, fmt.Sprintf("cron stop: %v", ctx.Err()))
		}
	}
	if router != nil {
		router.Shutdown(ctx)
	}
	bgDone := make(chan struct{})
	go func() {
		a.bgWG.Wait()
		close(bgDone)
	}()
	select {
	case <-bgDone:
	case <-ctx.Done():
		errs = append(errs, fmt.Sprintf("background wait: %v", ctx.Err()))
	}
	if master != nil {
		masterDone := make(chan error, 1)
		go func() {
			masterDone <- master.Close()
		}()
		masterTimer := time.NewTimer(5 * time.Second)
		select {
		case err := <-masterDone:
			if err != nil {
				errs = append(errs, fmt.Sprintf("master close: %v", err))
			}
		case <-masterTimer.C:
			errs = append(errs, "master close: timed out")
		}
		masterTimer.Stop()
	}
	if database != nil {
		if err := database.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("db close: %v", err))
		}
	}
	a.mu.Lock()
	var logMgrToClose *logging.Manager
	if a.ownedLogMgr && a.logMgr != nil {
		logMgrToClose = a.logMgr
		a.logMgr = nil
		a.ownedLogMgr = false
	}
	a.mu.Unlock()
	if logMgrToClose != nil {
		if err := logMgrToClose.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("log manager close: %v", err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}
