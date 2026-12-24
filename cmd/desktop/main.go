package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"image/color"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/config"
	"github.com/wkwbk/MiHub/internal/logging"
)

var desktopVersion = "0.0.0-dev"

//go:embed resources/tray.png
var trayIconPNG []byte

//go:embed resources/app-icon.png
var appIconPNG []byte

func main() {
	os.Exit(run())
}

func run() int {
	dataDirFlag := flag.String("data-dir", "", "Directory for persisted desktop state and SQLite DB")
	devProxyFlag := flag.String("dev-proxy", config.EnvOrDefault("MIHUB_DEV_PROXY_URL", ""), "Optional Vite dev server URL for WebUI reverse proxy")
	probeCoreBinFlag := flag.String("core-bin", config.EnvOrDefault("MIHUB_PROBE_CORE_BIN", ""), "Optional path to sing-box binary for real multi-protocol probing")
	probeXrayBinFlag := flag.String("xray-bin", config.EnvOrDefault("MIHUB_PROBE_XRAY_BIN", ""), "Optional path to xray binary for XHTTP/ECH/KCP multi-protocol probing")
	probeMihomoBinFlag := flag.String("mihomo-bin", config.EnvOrDefault("MIHUB_PROBE_MIHOMO_BIN", ""), "Optional path to mihomo binary for Clash/AmneziaWG/MASQUE/OpenVPN multi-protocol probing")
	flag.Parse()

	mygo.App.SetName("MiHub")
	mygo.App.SetVersion(desktopVersion)

	if !mygo.App.RequestSingleInstanceLock() {
		return 0
	}

	dataDir := resolveDataDir(*dataDirFlag, os.Getenv("MIHUB_DATA_DIR"), os.UserConfigDir)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		reportFatalError(dataDir, "创建数据目录失败", err)
		return 1
	}

	envCfg := config.LoadFromEnv()
	desktopLogDir := strings.TrimSpace(envCfg.LogDir)
	if desktopLogDir == "" {
		desktopLogDir = filepath.Join(dataDir, "logs")
	}
	logMgr, err := logging.NewManager(logging.Config{
		Level:         envCfg.LogLevel,
		Format:        envCfg.LogFormat,
		LogHTTPAll:    envCfg.LogHTTPAll,
		Dir:           desktopLogDir,
		Filename:      "desktop.log",
		MaxFileSizeMB: envCfg.LogMaxSizeMB,
		MaxBackups:    envCfg.LogMaxBackups,
		MaxAgeDays:    envCfg.LogMaxAgeDays,
		Output:        os.Stderr,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[desktop] init logger failed: %v\n", err)
	} else {
		logMgr.InstallGlobal()
		defer func() {
			_ = logMgr.Close()
		}()
	}

	desktopToken, err := generateDesktopToken()
	if err != nil {
		reportFatalError(dataDir, "生成桌面安全令牌失败", err)
		return 1
	}

	desktopOpts := newDesktopAppOptions(dataDir, *devProxyFlag, desktopToken, *probeCoreBinFlag, *probeXrayBinFlag, desktopVersion)
	desktopOpts.ProbeMihomoBin = strings.TrimSpace(*probeMihomoBinFlag)
	if logMgr != nil {
		desktopOpts.LogManager = logMgr
		desktopOpts.Logger = logMgr.StdLogger()
	}
	application := app.New(desktopOpts)
	if err := application.Start(context.Background()); err != nil {
		reportFatalError(dataDir, "初始化后端服务或数据库失败", err)
		return 1
	}

	var shutdownOnce sync.Once
	shutdownApp := func() {
		shutdownOnce.Do(func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := application.Shutdown(shutdownCtx); err != nil {
				logging.Module("system").Warn("desktop shutdown completed with warning", "op", "desktop.shutdown", "err", err.Error())
			}
		})
	}
	defer shutdownApp()

	issueBootstrapURL := func() (string, error) {
		nonce, err := application.AuthService().IssueDesktopBootstrapNonce()
		if err != nil {
			return "", err
		}
		return buildBootstrapURL(application.BaseURL(), nonce), nil
	}
	logging.Module("system").Info("desktop started", "op", "desktop.start", "version", desktopVersion, "url", application.BaseURL(), "data_dir", dataDir)

	var (
		mainWin  *mygo.Window
		tray     *mygo.Tray
		quitting atomic.Bool
	)

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		<-sigCh
		quitting.Store(true)
		mygo.App.Quit()
		<-sigCh
		shutdownApp()
		os.Exit(1)
	}()

	go func() {
		err, ok := <-application.ServeErr()
		if !ok || err == nil || quitting.Load() {
			return
		}
		logging.Module("system").Error("desktop backend exited unexpectedly", "op", "desktop.serve", "err", err.Error())
		if quitting.CompareAndSwap(false, true) {
			reportFatalError(dataDir, "后台服务异常退出", err)
			mygo.App.Quit()
		}
	}()

	openOrFocusMainWindow := func() {
		if mainWin == nil || mainWin.IsDestroyed() {
			bootURL, err := issueBootstrapURL()
			if err != nil {
				logging.Module("system").Warn("desktop bootstrap nonce failed", "op", "desktop.bootstrap", "err", err.Error())
				return
			}
			appBaseURL := application.BaseURL()
			mainWin = mygo.NewWindow(mygo.WindowOptions{
				Title:           "MiHub",
				URL:             bootURL,
				Width:           1280,
				Height:          820,
				MinWidth:        960,
				MinHeight:       640,
				StateKey:        "main",
				Hidden:          true,
				TitleBarStyle:   mygo.TitleBarHiddenInset,
				TitleBarHeight:  desktopTitleBarHeight,
				AutoHideMenuBar: true,
				BackgroundColor: "light-dark(#f4f4f4, #0a0a0a)",
				Page: mygo.PageOptions{
					PreloadScript: desktopPreloadScript,
				},
			})
			if err := mainWin.SetIcon(appIconPNG); err != nil {
				logging.Module("system").Warn("desktop window icon failed", "op", "desktop.window_icon", "err", err.Error())
			}
			win := mainWin
			win.OnReadyToShow(func() {
				win.Show()
				win.Focus()
			})
			win.OnClose(func(e *mygo.CloseEvent) {
				if !quitting.Load() && tray != nil {
					e.PreventDefault()
					win.Hide()
				}
			})
			if page := win.Page(); page != nil {
				page.OnThemeColorChanged(func(c color.NRGBA, ok bool) {
					if !ok {
						win.SetWindowButtonsTheme(mygo.ThemeSystem)
						return
					}
					win.SetWindowButtonsTheme(themeSourceForColor(c))
				})
				page.OnContextMenu(func(e *mygo.ContextMenuEvent) {
					// Suppress browser default menu (Inspect / View Source / Print) on non-editable chrome.
					if !e.Editable && strings.TrimSpace(e.SelectionText) == "" {
						e.PreventDefault()
					}
				})
				page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
					if isExternalWebURL(req.URL, appBaseURL) {
						if err := mygo.Shell.OpenExternal(req.URL); err != nil {
							logging.Module("system").Warn("desktop open external url failed", "op", "desktop.open_external", "err", err.Error())
						}
					}
					return nil
				})
				page.OnWillNavigate(func(e *mygo.NavigateEvent) {
					if e.UserInitiated && isExternalWebURL(e.URL, appBaseURL) {
						e.PreventDefault()
						if err := mygo.Shell.OpenExternal(e.URL); err != nil {
							logging.Module("system").Warn("desktop open external url failed", "op", "desktop.open_external", "err", err.Error())
						}
					}
				})
			}
			return
		}
		if mainWin.IsMinimized() {
			mainWin.Restore()
		}
		mainWin.Show()
		mainWin.Focus()
	}

	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		openOrFocusMainWindow()
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openOrFocusMainWindow()
		}
	})
	mygo.App.OnQuit(func() {
		quitting.Store(true)
		if tray != nil {
			tray.Destroy()
			tray = nil
		}
		shutdownApp()
	})

	mygo.App.WhenReady(func() {
		if err := mygo.App.Dock.SetIcon(appIconPNG); err != nil {
			logging.Module("system").Warn("desktop dock icon failed", "op", "desktop.dock_icon", "err", err.Error())
		}
		openOrFocusMainWindow()

		trayMenu := mygo.NewMenu([]*mygo.MenuItem{
			{
				Label: "显示主窗口",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					openOrFocusMainWindow()
				},
			},
			{
				Label: "在浏览器中打开",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					bootURL, err := issueBootstrapURL()
					if err != nil {
						logging.Module("system").Warn("desktop bootstrap nonce failed", "op", "desktop.bootstrap", "err", err.Error())
						return
					}
					if err := mygo.Shell.OpenExternal(bootURL); err != nil {
						logging.Module("system").Warn("desktop open external browser failed", "op", "desktop.open_browser", "err", err.Error())
					}
				},
			},
			mygo.Separator(),
			{
				Label: "退出 MiHub",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					quitting.Store(true)
					mygo.App.Quit()
				},
			},
		})

		createdTray, err := mygo.NewTray(mygo.TrayOptions{
			ID:      "mihub-tray",
			Icon:    trayIconPNG,
			ToolTip: "MiHub",
			Menu:    trayMenu,
		})
		if err != nil {
			logging.Module("system").Warn("desktop tray unavailable", "op", "desktop.tray", "err", err.Error())
			return
		}
		tray = createdTray
	})

	if err := mygo.App.Run(); err != nil {
		shutdownApp()
		reportFatalError(dataDir, "启动桌面窗口失败", err)
		return 1
	}
	return 0
}
