package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/backup"
)

func optionalBoolFlag(body map[string]any, key string) *bool {
	if body == nil {
		return nil
	}
	v, exists := body[key]
	if !exists || v == nil {
		return nil
	}
	b := toBoolFlag(v)
	return &b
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
	payload, err := rt.backup.Export(r.Context(), backup.ExportOptions{
		Scope:             trimmedStr(body, "scope"),
		Trigger:           "local-export",
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		rt.writeInternalFailMessage(w, "backup.export", err, "导出备份失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"exportData": payload,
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
	res, err := rt.backup.Restore(r.Context(), payload, backup.RestoreOptions{
		Scope:  trimmedStr(body, "scope"),
		DryRun: toBoolFlag(body["dryRun"]),
	})
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleBackupWebdavTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	if err := rt.backup.TestWebdav(r.Context(), body); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "WebDAV 连接测试成功",
	})
}

func (rt *Router) handleBackupWebdavRun(w http.ResponseWriter, r *http.Request) {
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
	res, err := rt.backup.RunWebdavBackupWithOptions(r.Context(), "manual", backup.WebdavRunOptions{
		Scope:               trimmedStr(body, "scope"),
		IncludeAgentState:   optionalBoolFlag(body, "includeAgentState"),
		IncludeSQLiteBackup: optionalBoolFlag(body, "includeSqliteBackup"),
	})
	if err != nil {
		rt.writeInternalFailMessage(w, "backup.webdav_run", err, "WebDAV 备份执行失败")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleBackupWebdavSQLiteRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	res, err := rt.backup.RunWebdavSQLiteBackup(r.Context(), "manual")
	if err != nil {
		rt.writeInternalFailMessage(w, "backup.webdav_sqlite", err, "WebDAV SQLite 热备份上传失败")
		return
	}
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
	if err := rt.backup.DeleteWebdavBackup(r.Context(), filePath); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "远端 WebDAV 备份已删除",
		"file":    filePath,
	})
}

func (rt *Router) handleBackupWebdavList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	files, err := rt.backup.ListWebdavBackups(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": err.Error(),
			"data":    []any{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    files,
	})
}

func (rt *Router) handleBackupWebdavRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	var rawPayload any
	if p, exists := body["payload"]; exists && p != nil {
		rawPayload = p
	} else if filePath := trimmedStr(body, "file"); filePath != "" {
		rawPayload, err = rt.backup.DownloadWebdavBackup(r.Context(), filePath)
		if err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		writeFailMessage(w, http.StatusBadRequest, "缺少备份文件路径或备份载荷")
		return
	}
	res, err := rt.backup.Restore(r.Context(), rawPayload, backup.RestoreOptions{
		Scope:  trimmedStr(body, "scope"),
		DryRun: toBoolFlag(body["dryRun"]),
	})
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleBackupSQLite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	f, cleanup, err := rt.backup.CreateHotBackupFile(r.Context())
	if err != nil {
		if rt.logger != nil {
			rt.logger.Printf("[backup] sqlite hot backup failed: %v", err)
		}
		writeFailMessage(w, http.StatusInternalServerError, "SQLite 热备份生成失败")
		return
	}
	defer cleanup()

	ts := time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02-15-04-05")
	filename := fmt.Sprintf("mihub-backup-%s.db.gz", ts)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	if err := backup.WriteGzipStream(f, w); err != nil {
		if rt.logger != nil {
			rt.logger.Printf("[backup] sqlite hot backup stream failed: %v", err)
		}
	}
}

func (rt *Router) handleBackupR2Test(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	if err := rt.backup.TestR2(r.Context(), body); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "Cloudflare R2 连接测试成功",
	})
}

func (rt *Router) handleBackupR2Run(w http.ResponseWriter, r *http.Request) {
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
	res, err := rt.backup.RunR2BackupWithOptions(r.Context(), "manual", backup.R2RunOptions{
		Scope:               trimmedStr(body, "scope"),
		IncludeAgentState:   optionalBoolFlag(body, "includeAgentState"),
		IncludeSQLiteBackup: optionalBoolFlag(body, "includeSqliteBackup"),
	})
	if err != nil {
		rt.writeInternalFailMessage(w, "backup.r2_run", err, "Cloudflare R2 备份执行失败")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleBackupR2SQLiteRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	res, err := rt.backup.RunR2SQLiteBackup(r.Context(), "manual")
	if err != nil {
		rt.writeInternalFailMessage(w, "backup.r2_sqlite", err, "Cloudflare R2 SQLite 热备份上传失败")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleBackupR2Download(w http.ResponseWriter, r *http.Request) {
	serveBackupDownload(w, r, func(filePath string) ([]byte, string, string, error) {
		return rt.backup.DownloadR2Raw(r.Context(), filePath)
	})
}

func (rt *Router) handleBackupR2List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	files, err := rt.backup.ListR2Backups(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": err.Error(),
			"data":    []any{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    files,
	})
}

func (rt *Router) handleBackupR2Restore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	var rawPayload any
	if p, exists := body["payload"]; exists && p != nil {
		rawPayload = p
	} else if filePath := trimmedStr(body, "file"); filePath != "" {
		rawPayload, err = rt.backup.DownloadR2Backup(r.Context(), filePath)
		if err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		writeFailMessage(w, http.StatusBadRequest, "缺少备份文件路径或备份载荷")
		return
	}
	res, err := rt.backup.Restore(r.Context(), rawPayload, backup.RestoreOptions{
		Scope:  trimmedStr(body, "scope"),
		DryRun: toBoolFlag(body["dryRun"]),
	})
	if err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleBackupR2Delete(w http.ResponseWriter, r *http.Request) {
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
	if err := rt.backup.DeleteR2Backup(r.Context(), filePath); err != nil {
		writeFailMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "远端 R2 备份已删除",
		"file":    filePath,
	})
}
