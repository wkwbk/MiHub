package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/notify"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/telegram"
	"github.com/wkwbk/MiHub/internal/webui"
)

func (rt *Router) registerRoutes(mux *http.ServeMux, opts RouterOptions) {
	rt.registerWorkerAndExternalRoutes(mux, opts)
	rt.registerPublicRoutes(mux, opts)
	rt.registerAdminAuthRoutes(mux, opts)
	rt.registerAdminResourceRoutes(mux, opts)
	rt.registerBackupRoutes(mux, opts)
	rt.registerSystemRoutes(mux, opts)
	rt.registerAgentAndFallbackRoutes(mux, opts)
}

func (rt *Router) registerWorkerAndExternalRoutes(mux *http.ServeMux, opts RouterOptions) {
	// 1. Worker-facing /api/v1/worker/* endpoints.
	if opts.Master != nil {
		opts.Master.SetEnvGitHubToken(rt.githubToken)
		opts.Master.SetGitHubConfigProvider(func() (string, string) {
			return rt.resolveSavedGitHubConfig(context.Background())
		})
		if opts.Settings != nil {
			settingsRepo := opts.Settings
			opts.Master.SetNotifyConfigProvider(func() notify.Config {
				settingsMain, _, err := settingsRepo.GetMap(context.Background(), repo.SettingsKeyMain)
				if err != nil || settingsMain == nil {
					return notify.DefaultConfig()
				}
				return telegram.ResolveNotificationSettings(settingsMain).ToAgentNotifyConfig()
			})
		}
		opts.Master.RegisterWorkerRoutes(mux)
	}

	// 1b. External Open API /api/ext/v1/* (independent Bearer token auth, exempt from admin cookie).
	mux.HandleFunc("/api/ext/v1", rt.handleExternalAPI)
	mux.HandleFunc("/api/ext/v1/", rt.handleExternalAPI)
}

func (rt *Router) registerPublicRoutes(mux *http.ServeMux, opts RouterOptions) {
	// 2. Public / mixed auth & config endpoints.
	if opts.Auth != nil && opts.Auth.HasDesktopToken() {
		mux.HandleFunc("/_desktop/bootstrap", rt.handleDesktopBootstrap)
	}
	mux.HandleFunc("/api/health", rt.handleHealth)
	mux.HandleFunc("/api/login", rt.handleLogin)
	mux.HandleFunc("/api/logout", rt.handleLogout) // POST-only enforced in handleLogout
	mux.HandleFunc("/api/public/config", rt.handlePublicConfig)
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
	mux.HandleFunc("/api/public/icons", rt.handlePublicIcons)
	mux.HandleFunc("/api/public/icons/", rt.handlePublicIcons)
}

func (rt *Router) registerAdminAuthRoutes(mux *http.ServeMux, opts RouterOptions) {
	// 4. Admin-protected auth & 2FA endpoints.
	mux.HandleFunc("/api/auth/password", RequireAdmin(opts.Auth, rt.handleChangePassword))
	mux.HandleFunc("/api/auth/2fa/status", RequireAdmin(opts.Auth, rt.handleTwoFactorStatus))
	mux.HandleFunc("/api/auth/2fa/setup", RequireAdmin(opts.Auth, rt.handleTwoFactorSetup))
	mux.HandleFunc("/api/auth/2fa/enable", RequireAdmin(opts.Auth, rt.handleTwoFactorEnable))
	mux.HandleFunc("/api/auth/2fa/disable", RequireAdmin(opts.Auth, rt.handleTwoFactorDisable))
}

func (rt *Router) registerAdminResourceRoutes(mux *http.ServeMux, opts RouterOptions) {
	// 5. Admin-protected CRUD, Probes, Tools, Settings & Analytics endpoints.
	rt.registerResourceCRUDRoutes(mux, opts.Auth, subscriptionCfg)
	mux.HandleFunc("/api/nodes/tcping", RequireAdmin(opts.Auth, rt.handleNodesTcping))
	mux.HandleFunc("/api/nodes/inspect", RequireAdmin(opts.Auth, rt.handleNodesInspect))
	rt.registerResourceCRUDRoutes(mux, opts.Auth, nodeCfg)
	rt.registerProfileRoutes(mux, opts.Auth)
	rt.registerMemberRoutes(mux, opts.Auth)
	mux.HandleFunc("/api/tools/subscription-simulate", RequireAdmin(opts.Auth, rt.handleSubscriptionSimulate))
	mux.HandleFunc("/api/tools/parse-node", rt.handleToolsParseNode)
	mux.HandleFunc("/api/tools/export-clash", RequireAdmin(opts.Auth, rt.handleToolsExportClash))
	mux.HandleFunc("/api/settings/reset", RequireAdmin(opts.Auth, rt.handleSettingsReset))
	mux.HandleFunc("/api/settings/rotate-token", RequireAdmin(opts.Auth, rt.handleSettingsRotateToken))
	mux.HandleFunc("/api/settings", RequireAdmin(opts.Auth, rt.handleSettings))
	mux.HandleFunc("/api/rule-templates", RequireAdmin(opts.Auth, rt.handleRuleTemplates))
	mux.HandleFunc("/api/guestbook/manage", RequireAdmin(opts.Auth, rt.handleGuestbookManage))
	mux.HandleFunc("/api/sub-access/summary", RequireAdmin(opts.Auth, rt.handleAnalyticsSummary))
	mux.HandleFunc("/api/sub-access/geo", RequireAdmin(opts.Auth, rt.handleAnalyticsGeo))
	mux.HandleFunc("/api/sub-access/records", RequireAdmin(opts.Auth, rt.handleAnalyticsEvents))
	mux.HandleFunc("/api/sub-access", RequireAdmin(opts.Auth, rt.handleAnalyticsRoot))
	mux.HandleFunc("/api/node-count", RequireAdmin(opts.Auth, rt.handleNodeCount))
	mux.HandleFunc("/api/fetch-external-url", RequireAdmin(opts.Auth, rt.handleFetchExternalURL))
	mux.HandleFunc("/api/batch-update-nodes", RequireAdmin(opts.Auth, rt.handleBatchUpdateNodes))
	mux.HandleFunc("/api/subscription-nodes", RequireAdmin(opts.Auth, rt.handleSubscriptionNodes))
	mux.HandleFunc("/api/operators/preview", RequireAdmin(opts.Auth, rt.handleOperatorsPreview))
	mux.HandleFunc("/api/parse-subscription", RequireAdmin(opts.Auth, rt.handleParseSubscription))
	mux.HandleFunc("/api/shortlink/test", RequireAdmin(opts.Auth, rt.handleShortlinkTest))
	mux.HandleFunc("/api/shortlink/create", RequireAdmin(opts.Auth, rt.handleShortlinkCreate))
	mux.HandleFunc("/api/test-notification", RequireAdmin(opts.Auth, rt.notifier.HandleTestNotification))
	mux.HandleFunc("/api/telegram/setup", RequireAdmin(opts.Auth, rt.telegram.HandleTelegramSetup))
}

func (rt *Router) registerBackupRoutes(mux *http.ServeMux, opts RouterOptions) {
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
}

func (rt *Router) registerSystemRoutes(mux *http.ServeMux, opts RouterOptions) {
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
}

func (rt *Router) registerAgentAndFallbackRoutes(mux *http.ServeMux, opts RouterOptions) {
	// 6. Admin-protected Agent control-plane (in-process direct calls + atomic node sync).
	mux.HandleFunc("/api/agent/config", RequireAdmin(opts.Auth, rt.handleAgentConfig))
	mux.HandleFunc("/api/agent/", RequireAdmin(opts.Auth, rt.requireMaster(rt.handleAgentControlPlane)))

	// 7. Fallback for unmatched /api/* routes.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "API route not found"})
	})

	// 8. Root dispatcher: static assets -> dynamic subscriptions -> L7 page access + embedded Vue SPA fallback.
	mux.HandleFunc("/", rt.handleRootDispatch)
}

func (rt *Router) handleRootDispatch(w http.ResponseWriter, r *http.Request) {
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
		cleanPath := normalizeRequestPathname(r.URL.Path)
		if cleanPath == "/" {
			if publicProfiles, profErr := rt.buildPublicProfilesPayload(r.Context(), settingsMain); profErr == nil {
				bootstrap := map[string]any{
					"pathname":       "/",
					"authenticated":  authenticated,
					"publicConfig":   rt.buildPublicConfigPayload(r, settingsMain, "/"),
					"publicProfiles": publicProfiles,
					"clients": map[string]any{
						"success": true,
						"data":    rt.buildPublicCollectionData(r.Context(), clientsCollectionSpec),
					},
					"cores": map[string]any{
						"success": true,
						"data":    rt.buildPublicCollectionData(r.Context(), publicCoresCollectionSpec),
					},
					"links": map[string]any{
						"success": true,
						"data":    rt.buildPublicCollectionData(r.Context(), publicLinksCollectionSpec),
					},
				}
				if rawJSON, marshalErr := json.Marshal(bootstrap); marshalErr == nil {
					ctxWithCfg = webui.WithPublicBootstrapJSON(ctxWithCfg, rawJSON)
				}
			}
		} else if cleanPath == panelBase {
			bootstrap := map[string]any{
				"pathname":      panelBase,
				"authenticated": false,
				"publicConfig":  rt.buildPublicConfigPayload(r, settingsMain, panelBase),
			}
			if rawJSON, marshalErr := json.Marshal(bootstrap); marshalErr == nil {
				ctxWithCfg = webui.WithPublicBootstrapJSON(ctxWithCfg, rawJSON)
			}
		}
		rt.webui.ServeHTTP(w, r.WithContext(ctxWithCfg))
		return
	}
	http.NotFound(w, r)
}
