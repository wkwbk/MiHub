package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/backup"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/telegram"
)

// SyncAgentNotifyFromSettings synchronizes MasterServer's agent notification configuration from settings.main.
func (rt *Router) SyncAgentNotifyFromSettings(ctx context.Context, settingsMain map[string]any) {
	if rt == nil || rt.master == nil {
		return
	}
	if settingsMain == nil && rt.settings != nil {
		settingsMain, _, _ = rt.settings.GetMap(ctx, repo.SettingsKeyMain)
	}
	if settingsMain == nil {
		return
	}
	syncedNotif := telegram.ResolveNotificationSettings(settingsMain)
	if err := rt.master.SyncNotifyConfig(syncedNotif.ToAgentNotifyConfig()); err != nil {
		logging.L(ctx, "backup").WarnContext(ctx, "sync agent notify config failed", "op", "backup.sync_agent_notify", "err", err.Error())
	}
}

func (rt *Router) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		if strings.Contains(err.Error(), "too large") {
			writeBodyReadFail(w, err, "")
			return
		}
		body = map[string]any{}
	}
	incAgent := true
	if b, ok := body["includeAgentState"].(bool); ok {
		incAgent = b
	}
	scope := trimmedStr(body, "scope")
	if scope == "" {
		scope = "full"
	}
	encrypted := toBoolFlag(body["encrypted"])
	password, _ := body["password"].(string)
	if encrypted && password == "" {
		writeFailMessage(w, http.StatusBadRequest, "加密备份密码不能为空")
		return
	}
	incLogs := toBoolFlag(body["includeAccessLogs"])

	payload, err := rt.backup.Export(r.Context(), backup.ExportOptions{
		Scope:             scope,
		Trigger:           "local-export",
		IncludeAgentState: &incAgent,
		IncludeAccessLogs: incLogs,
	})
	if err != nil {
		rt.writeInternalFailMessage(w, r, "backup.export", err, "导出备份失败")
		return
	}

	var exportData any = payload
	if encrypted {
		env, encErr := backup.EncryptPayload(payload, password)
		if encErr != nil {
			writeFailMessage(w, http.StatusBadRequest, encErr.Error())
			return
		}
		exportData = env
	}

	rt.recordAudit(r, "backup", "backup.export", scope, "success", map[string]any{
		"includeAgentState": incAgent,
		"includeAccessLogs": incLogs,
		"encrypted":         encrypted,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"encrypted":  encrypted,
		"exportData": exportData,
	})
}

func (rt *Router) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "无效的备份文件格式")
		return
	}
	var payload any = body
	if p, exists := body["payload"]; exists && p != nil {
		payload = p
	}
	password, _ := body["password"].(string)
	dryRun := toBoolFlag(body["dryRun"])
	res, err := rt.backup.Restore(r.Context(), payload, backup.RestoreOptions{
		Scope:    trimmedStr(body, "scope"),
		Password: password,
		DryRun:   dryRun,
	})
	if err != nil {
		rt.recordAudit(r, "backup", "backup.restore", trimmedStr(body, "scope"), "failure", map[string]any{"reason": err.Error()})
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	rt.recordAudit(r, "backup", "backup.restore", trimmedStr(body, "scope"), "success", map[string]any{"dryRun": dryRun})
	rt.finalizeBackupRestoreResponse(w, r, res, dryRun)
	writeJSON(w, http.StatusOK, res)
}

func replaceSessionCookieHeader(w http.ResponseWriter, cookie *http.Cookie) {
	existing := w.Header().Values("Set-Cookie")
	if len(existing) > 0 {
		prefix := auth.CookieName + "="
		kept := make([]string, 0, len(existing))
		for _, raw := range existing {
			if !strings.HasPrefix(strings.TrimSpace(raw), prefix) {
				kept = append(kept, raw)
			}
		}
		w.Header().Del("Set-Cookie")
		for _, raw := range kept {
			w.Header().Add("Set-Cookie", raw)
		}
	}
	http.SetCookie(w, cookie)
}

func (rt *Router) finalizeBackupRestoreResponse(w http.ResponseWriter, r *http.Request, res map[string]any, dryRun bool) {
	w.Header().Set("Cache-Control", "no-store")
	if dryRun || res == nil {
		return
	}

	var settingsMain map[string]any
	if rt.settings != nil {
		if loaded, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain); err == nil {
			settingsMain = loaded
		}
	}
	res["panelBasePath"] = auth.ResolvePanelBasePath(settingsMain)

	if rt.auth == nil {
		return
	}
	prevAuth := authenticateRequestCached(rt.auth, r)
	if prevAuth.Method != "cookie" {
		return
	}
	// Re-verify the incoming cookie against the post-restore signing key (bypassing request context cache).
	if freshAuth := rt.auth.AuthenticateRequest(r.Context(), r); freshAuth.Authenticated {
		return
	}
	signingKey, err := rt.auth.SessionSigningKey(r.Context())
	if err != nil {
		logging.L(r.Context(), "backup").WarnContext(r.Context(), "refresh session signing key after restore failed", "op", "backup.refresh_session", "err", err.Error())
		return
	}
	sessionToken, err := auth.CreateSignedToken(signingKey, strconv.FormatInt(time.Now().UnixMilli(), 10))
	if err != nil {
		logging.L(r.Context(), "backup").WarnContext(r.Context(), "sign refreshed session token after restore failed", "op", "backup.refresh_session", "err", err.Error())
		return
	}
	replaceSessionCookieHeader(w, auth.BuildSessionCookie(sessionToken, auth.IsSecureRequest(r)))
	res["sessionRefreshed"] = true
}

func (rt *Router) handleBackupWebdavTest(w http.ResponseWriter, r *http.Request) {
	serveRemoteBackupTest(w, r, func(body map[string]any) error {
		return rt.backup.TestWebdav(r.Context(), body)
	}, "WebDAV 连接测试成功")
}

func (rt *Router) handleBackupWebdavRun(w http.ResponseWriter, r *http.Request) {
	rt.serveRemoteBackupRun(w, r, func(opts backup.RemoteRunOptions) (map[string]any, error) {
		return rt.backup.RunWebdavBackupWithOptions(r.Context(), "manual", opts)
	}, "backup.webdav_run", "WebDAV 备份执行失败")
}

func (rt *Router) handleBackupWebdavSQLiteRun(w http.ResponseWriter, r *http.Request) {
	rt.serveRemoteBackupSQLiteRun(w, r, func() (map[string]any, error) {
		return rt.backup.RunWebdavSQLiteBackup(r.Context(), "manual")
	}, "backup.webdav_sqlite", "WebDAV SQLite 热备份上传失败")
}

func serveRemoteBackupTest(w http.ResponseWriter, r *http.Request, testFn func(map[string]any) error, successMsg string) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	if err := testFn(body); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": successMsg,
	})
}

func (rt *Router) serveRemoteBackupRun(
	w http.ResponseWriter,
	r *http.Request,
	runFn func(backup.RemoteRunOptions) (map[string]any, error),
	logKey, failMsg string,
) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		if strings.Contains(err.Error(), "too large") {
			writeBodyReadFail(w, err, "")
			return
		}
		body = map[string]any{}
	}
	res, err := runFn(backup.RemoteRunOptions{
		Scope:               trimmedStr(body, "scope"),
		IncludeAgentState:   optionalBoolFlag(body, "includeAgentState"),
		IncludeSQLiteBackup: optionalBoolFlag(body, "includeSqliteBackup"),
	})
	if err != nil {
		rt.writeInternalFailMessage(w, r, logKey, err, failMsg)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) serveRemoteBackupSQLiteRun(
	w http.ResponseWriter,
	r *http.Request,
	runFn func() (map[string]any, error),
	logKey, failMsg string,
) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	res, err := runFn()
	if err != nil {
		rt.writeInternalFailMessage(w, r, logKey, err, failMsg)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func serveRemoteBackupDelete(w http.ResponseWriter, r *http.Request, deleteFn func(string) error, successMsg string) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	filePath := trimmedStr(body, "file")
	if filePath == "" {
		writeFailMessage(w, http.StatusBadRequest, "缺少要删除的备份文件路径")
		return
	}
	if err := deleteFn(filePath); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": successMsg,
		"file":    filePath,
	})
}

func serveRemoteBackupList(w http.ResponseWriter, r *http.Request, listFn func() (any, error)) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	files, err := listFn()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   err.Error(),
			"data":    []any{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    files,
	})
}

func (rt *Router) serveRemoteBackupRestore(
	w http.ResponseWriter,
	r *http.Request,
	provider string,
	downloadFn func(string) (any, error),
) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	filePath := trimmedStr(body, "file")
	var rawPayload any
	if p, exists := body["payload"]; exists && p != nil {
		rawPayload = p
	} else if filePath != "" {
		rawPayload, err = downloadFn(filePath)
		if err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		writeFailMessage(w, http.StatusBadRequest, "缺少备份文件路径或备份载荷")
		return
	}
	password, _ := body["password"].(string)
	dryRun := toBoolFlag(body["dryRun"])
	res, err := rt.backup.Restore(r.Context(), rawPayload, backup.RestoreOptions{
		Scope:    trimmedStr(body, "scope"),
		Password: password,
		DryRun:   dryRun,
	})
	if err != nil {
		rt.recordAudit(r, "backup", "backup."+provider+"_restore", filePath, "failure", map[string]any{"reason": err.Error()})
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	rt.recordAudit(r, "backup", "backup."+provider+"_restore", filePath, "success", map[string]any{"dryRun": dryRun})
	rt.finalizeBackupRestoreResponse(w, r, res, dryRun)
	writeJSON(w, http.StatusOK, res)
}

func serveBackupDownload(
	w http.ResponseWriter,
	r *http.Request,
	fetchFn func(filePath string) ([]byte, string, string, error),
) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	filePath := strings.TrimSpace(r.URL.Query().Get("file"))
	if filePath == "" {
		writeFailMessage(w, http.StatusBadRequest, "缺少要下载的备份文件路径")
		return
	}
	rawBytes, filename, contentType, err := fetchFn(filePath)
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	safeName := strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(filename)
	if safeName == "" {
		safeName = "mihub-backup"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(rawBytes)
}

func (rt *Router) handleBackupWebdavDownload(w http.ResponseWriter, r *http.Request) {
	serveBackupDownload(w, r, func(filePath string) ([]byte, string, string, error) {
		return rt.backup.DownloadWebdavRaw(r.Context(), filePath)
	})
}

func (rt *Router) handleBackupWebdavDelete(w http.ResponseWriter, r *http.Request) {
	serveRemoteBackupDelete(w, r, func(filePath string) error {
		return rt.backup.DeleteWebdavBackup(r.Context(), filePath)
	}, "远端 WebDAV 备份已删除")
}

func (rt *Router) handleBackupWebdavList(w http.ResponseWriter, r *http.Request) {
	serveRemoteBackupList(w, r, func() (any, error) {
		return rt.backup.ListWebdavBackups(r.Context())
	})
}

func (rt *Router) handleBackupWebdavRestore(w http.ResponseWriter, r *http.Request) {
	rt.serveRemoteBackupRestore(w, r, "webdav", func(filePath string) (any, error) {
		return rt.backup.DownloadWebdavBackup(r.Context(), filePath)
	})
}

func (rt *Router) handleBackupSQLite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	f, cleanup, err := rt.backup.CreateHotBackupFile(r.Context())
	if err != nil {
		logging.L(r.Context(), "backup").ErrorContext(r.Context(), "sqlite hot backup failed", "op", "backup.sqlite_hot", "err", err.Error())
		writeFailMessage(w, http.StatusInternalServerError, "SQLite 热备份生成失败")
		return
	}
	defer cleanup()

	ts := time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02-15-04-05")
	filename := fmt.Sprintf("mihub-backup-%s.db.gz", ts)
	rt.recordAudit(r, "backup", "backup.sqlite_export", filename, "success", nil)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	if err := backup.WriteGzipStream(f, w); err != nil {
		logging.L(r.Context(), "backup").ErrorContext(r.Context(), "sqlite hot backup stream failed", "op", "backup.sqlite_stream", "err", err.Error())
	}
}

func (rt *Router) handleBackupR2Test(w http.ResponseWriter, r *http.Request) {
	serveRemoteBackupTest(w, r, func(body map[string]any) error {
		return rt.backup.TestR2(r.Context(), body)
	}, "Cloudflare R2 连接测试成功")
}

func (rt *Router) handleBackupR2Run(w http.ResponseWriter, r *http.Request) {
	rt.serveRemoteBackupRun(w, r, func(opts backup.RemoteRunOptions) (map[string]any, error) {
		return rt.backup.RunR2BackupWithOptions(r.Context(), "manual", opts)
	}, "backup.r2_run", "Cloudflare R2 备份执行失败")
}

func (rt *Router) handleBackupR2SQLiteRun(w http.ResponseWriter, r *http.Request) {
	rt.serveRemoteBackupSQLiteRun(w, r, func() (map[string]any, error) {
		return rt.backup.RunR2SQLiteBackup(r.Context(), "manual")
	}, "backup.r2_sqlite", "Cloudflare R2 SQLite 热备份上传失败")
}

func (rt *Router) handleBackupR2Download(w http.ResponseWriter, r *http.Request) {
	serveBackupDownload(w, r, func(filePath string) ([]byte, string, string, error) {
		return rt.backup.DownloadR2Raw(r.Context(), filePath)
	})
}

func (rt *Router) handleBackupR2List(w http.ResponseWriter, r *http.Request) {
	serveRemoteBackupList(w, r, func() (any, error) {
		return rt.backup.ListR2Backups(r.Context())
	})
}

func (rt *Router) handleBackupR2Restore(w http.ResponseWriter, r *http.Request) {
	rt.serveRemoteBackupRestore(w, r, "r2", func(filePath string) (any, error) {
		return rt.backup.DownloadR2Backup(r.Context(), filePath)
	})
}

func (rt *Router) handleBackupR2Delete(w http.ResponseWriter, r *http.Request) {
	serveRemoteBackupDelete(w, r, func(filePath string) error {
		return rt.backup.DeleteR2Backup(r.Context(), filePath)
	}, "远端 R2 备份已删除")
}
