package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/agent"
	"github.com/wkwbk/MiSub-Go/internal/api"
	"github.com/wkwbk/MiSub-Go/internal/auth"
	"github.com/wkwbk/MiSub-Go/internal/backup"
	"github.com/wkwbk/MiSub-Go/internal/cron"
	"github.com/wkwbk/MiSub-Go/internal/db"
	"github.com/wkwbk/MiSub-Go/internal/repo"
	"github.com/wkwbk/MiSub-Go/internal/webui"
)

// AuthMode selects admin authentication mechanisms.
type AuthMode string

const (
	AuthModeCookie AuthMode = "cookie"
	AuthModeBearer AuthMode = "bearer"
	AuthModeDual   AuthMode = "dual"
)

// Options configures an embedded or standalone MiSub Master application instance.
type Options struct {
	DataDir               string
	CertsDir              string
	ListenAddr            string
	AuthMode              AuthMode
	DesktopToken          string
	AdminToken            string
	WorkerToken           string
	AdminPassword         string
	CookieSecret          string
	CORSOrigins           []string
	PublicURL             string
	StaticFS              fs.FS
	DevProxyURL           string
	ProbeCoreBin          string
	Repo                  string
	Version               string
	TurnstileSiteKey      string
	TurnstileSecretKey    string
	DisableLoginTurnstile bool
	DisableLogin2FA       bool
	AllowPrivateFetch     bool
	CronSecret            string
	Logger                *log.Logger
}

// App defines the decoupled application lifecycle for CLI/systemd and future MyGo/WebView desktop wrappers.
type App interface {
	Start(ctx context.Context) error
	Addr() net.Addr
	BaseURL() string
	Shutdown(ctx context.Context) error
}

// MasterApp implements App using SQLite WAL storage, embedded WebUI, Auth, and MasterServer.
type MasterApp struct {
	opts Options

	mu       sync.Mutex
	started  bool
	database *db.DB
	master   *agent.MasterServer
	backup   *backup.Service
	cron     *cron.Scheduler
	authSvc  *auth.Service
	router   *api.Router
	listener net.Listener
	server   *http.Server
	serveErr chan error
	runCtx   context.Context
	cancel   context.CancelFunc
}

// New constructs a MasterApp without opening files or listening sockets until Start is called.
func New(opts Options) *MasterApp {
	if strings.TrimSpace(opts.DataDir) == "" {
		opts.DataDir = "./data/master"
	}
	if strings.TrimSpace(opts.ListenAddr) == "" {
		opts.ListenAddr = "127.0.0.1:18080"
	}
	if opts.AuthMode == "" {
		opts.AuthMode = AuthModeCookie
	}
	if strings.TrimSpace(opts.AdminToken) == "" {
		opts.AdminToken = "dev-master-token"
	}
	if strings.TrimSpace(opts.WorkerToken) == "" {
		opts.WorkerToken = opts.AdminToken
	}
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	if opts.Version != "" {
		agent.SetMasterVersion(opts.Version)
	}
	return &MasterApp{
		opts:     opts,
		serveErr: make(chan error, 1),
	}
}

// Start opens SQLite, runs migrations, initializes services, binds ListenAddr, and begins serving.
func (a *MasterApp) Start(ctx context.Context) error {
	a.mu.Lock()
	if a.started {
		a.mu.Unlock()
		return fmt.Errorf("app already started")
	}

	dbPath := filepath.Join(a.opts.DataDir, "misub.db")
	database, err := db.Open(ctx, dbPath)
	if err != nil {
		a.mu.Unlock()
		return err
	}

	settingsRepo := repo.NewSettingsRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	dataRepo := repo.NewDataRepo(database)
	guestbookRepo := repo.NewGuestbookRepo(database)
	accessLogRepo := repo.NewAccessLogRepo(database)
	errorReportRepo := repo.NewErrorReportRepo(database)

	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo:     settingsRepo,
		CacheRepo:        cacheRepo,
		EnvAdminPassword: a.opts.AdminPassword,
		EnvCookieSecret:  a.opts.CookieSecret,
		AuthMode:         string(a.opts.AuthMode),
		DesktopToken:     a.opts.DesktopToken,
		TurnstileEnv: auth.TurnstileEnv{
			SiteKey:               a.opts.TurnstileSiteKey,
			SecretKey:             a.opts.TurnstileSecretKey,
			DisableLoginTurnstile: a.opts.DisableLoginTurnstile,
		},
		DisableLogin2FA: a.opts.DisableLogin2FA,
	})
	if _, err := authSvc.EnsureCookieSecret(ctx); err != nil {
		_ = database.Close()
		a.mu.Unlock()
		return fmt.Errorf("ensure cookie secret: %w", err)
	}

	master, err := agent.NewMasterServerWithDB(
		database,
		a.opts.AdminToken,
		a.opts.WorkerToken,
		a.opts.ProbeCoreBin,
		a.opts.DataDir,
	)
	if err != nil {
		_ = database.Close()
		a.mu.Unlock()
		return fmt.Errorf("init master server: %w", err)
	}
	if strings.TrimSpace(a.opts.Repo) != "" {
		master.SetRepoSlug(a.opts.Repo)
	}
	if strings.TrimSpace(a.opts.CertsDir) != "" {
		master.SetCertsDir(a.opts.CertsDir)
	}

	backupSvc := backup.NewService(database, settingsRepo, cacheRepo, dataRepo, guestbookRepo, master)
	cronScheduler := cron.NewScheduler(cron.Deps{
		DB:           database,
		Settings:     settingsRepo,
		Cache:        cacheRepo,
		Data:         dataRepo,
		AccessLogs:   accessLogRepo,
		ErrorReports: errorReportRepo,
		Backup:       backupSvc,
		Logger:       a.opts.Logger,
	})

	webHandler := webui.NewHandler(a.opts.StaticFS, a.opts.DevProxyURL)
	router := api.NewRouter(api.RouterOptions{
		Auth:         authSvc,
		Settings:     settingsRepo,
		Cache:        cacheRepo,
		Data:         dataRepo,
		Guestbook:    guestbookRepo,
		AccessLogs:   accessLogRepo,
		ErrorReports: errorReportRepo,
		Backup:       backupSvc,
		Cron:         cronScheduler,
		Master:       master,
		WebUI:        webHandler,
		StaticFS:     a.opts.StaticFS,
		CORSOrigins:  a.opts.CORSOrigins,
		PublicURL:    a.opts.PublicURL,
		CronSecret:   a.opts.CronSecret,
		Logger:       a.opts.Logger,
	})
	cronScheduler.ConfigureHooks(
		func(ctx context.Context, force bool, source string) (map[string]any, int) {
			return router.RotateSubscriptionToken(ctx, a.opts.PublicURL, force, source)
		},
		router.SendNotificationHTML,
	)
	if a.opts.AllowPrivateFetch {
		router.ConfigureNetworkTestHooks(true, false, nil, "", "")
	}

	ln, err := net.Listen("tcp", a.opts.ListenAddr)
	if err != nil {
		_ = master.Close()
		_ = database.Close()
		a.mu.Unlock()
		return fmt.Errorf("listen %s: %w", a.opts.ListenAddr, err)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	srv := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: 15 * time.Second,
	}

	a.database = database
	a.master = master
	a.backup = backupSvc
	a.cron = cronScheduler
	a.authSvc = authSvc
	a.router = router
	a.listener = ln
	a.server = srv
	a.runCtx = runCtx
	a.cancel = cancel
	a.started = true
	a.mu.Unlock()

	master.StartWatchers(runCtx)
	cronScheduler.Start(runCtx)

	go func() {
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.serveErr <- err
		} else {
			a.serveErr <- nil
		}
	}()

	return nil
}

// Addr returns the bound TCP address (useful when ListenAddr is "127.0.0.1:0").
func (a *MasterApp) Addr() net.Addr {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.listener == nil {
		return nil
	}
	return a.listener.Addr()
}

// BaseURL returns the HTTP base URL for the bound listener.
func (a *MasterApp) BaseURL() string {
	addr := a.Addr()
	if addr == nil {
		return ""
	}
	return "http://" + addr.String()
}

// DB exposes the underlying SQLite database manager.
func (a *MasterApp) DB() *db.DB {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.database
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

// BackupService exposes the backup service (useful for test configuration).
func (a *MasterApp) BackupService() *backup.Service {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.backup
}

// CronScheduler exposes the in-process cron scheduler (useful for tests).
func (a *MasterApp) CronScheduler() *cron.Scheduler {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cron
}

// Shutdown gracefully stops HTTP serving, background watchers, flushes telemetry, and checkpoints SQLite.
func (a *MasterApp) Shutdown(ctx context.Context) error {
	a.mu.Lock()
	if !a.started {
		a.mu.Unlock()
		return nil
	}
	cancel := a.cancel
	srv := a.server
	cronSched := a.cron
	master := a.master
	database := a.database
	a.started = false
	a.mu.Unlock()

	var errs []string
	if cancel != nil {
		cancel()
	}
	if cronSched != nil {
		cronSched.Stop()
	}
	if srv != nil {
		if err := srv.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Sprintf("http shutdown: %v", err))
		}
	}
	if master != nil {
		if err := master.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("master close: %v", err))
		}
	}
	if database != nil {
		if err := database.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("db close: %v", err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}
