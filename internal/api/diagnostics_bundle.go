package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/repo"
)

const maxDiagnosticFileTailBytes = 512 * 1024

func sanitizeArchiveSegment(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "._")
	if res == "" {
		return "worker"
	}
	return res
}

func readTailBytes(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size <= 0 {
		return nil, nil
	}
	offset := int64(0)
	if size > maxBytes {
		offset = size - maxBytes
	}
	if offset > 0 {
		if _, err := f.Seek(offset, 0); err != nil {
			return nil, err
		}
	}
	buf := make([]byte, size-offset)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return nil, err
	}
	return buf[:n], nil
}

func writeZipJSON(zw *zip.Writer, name string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

func writeZipBytes(zw *zip.Writer, name string, data []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func (rt *Router) handleSystemDiagnosticsBundle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}

	ctx := r.Context()
	now := time.Now().UTC()

	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	// 1. Collect redacted counts and safe settings flags.
	var subsCount, nodesCount, profilesCount int
	if rt.data != nil {
		if list, err := rt.data.ListResources(ctx); err == nil {
			for _, item := range list {
				if repo.IsManualNodeRecord(item) {
					nodesCount++
				} else if repo.IsRemoteSubscriptionRecord(item) {
					subsCount++
				}
			}
		}
		if profs, err := rt.data.ListProfiles(ctx); err == nil {
			profilesCount = len(profs)
		}
	}

	settingsFlags := map[string]any{}
	if rt.settings != nil {
		if sm, _, err := rt.settings.GetMap(ctx, repo.SettingsKeyMain); err == nil && sm != nil {
			settingsFlags["enablePublicPage"] = parseBoolOrDefault(sm, "enablePublicPage", true)
			settingsFlags["enableAccessLog"] = toBoolFlag(sm["enableAccessLog"])
			settingsFlags["recordBlockedSubAccess"] = parseBoolOrDefault(sm, "recordBlockedSubAccess", true)
			if days, ok := repo.ToInt64(sm["accessLogRetentionDays"]); ok && days > 0 {
				settingsFlags["accessLogRetentionDays"] = days
			} else {
				settingsFlags["accessLogRetentionDays"] = repo.DefaultAccessLogRetentionDays
			}
			settingsFlags["transformMode"] = strVal(sm, "transformMode")
			settingsFlags["smartPreset"] = strVal(sm, "smartPreset")
			tf := auth.ExtractTwoFactorConfig(sm)
			settingsFlags["twoFactorEnabled"] = tf.Enabled
			if ext, ok := sm["externalApi"].(map[string]any); ok && ext != nil {
				settingsFlags["externalApiEnabled"] = toBoolFlag(ext["enabled"])
			}
		}
	}

	var tlsSummary map[string]any
	if rt.system != nil {
		st := rt.system.GetPanelTLSStatus(ctx)
		tlsSummary = map[string]any{
			"enabled":         st.Enabled,
			"active":          st.Active,
			"source":          st.Source,
			"managedByEnv":    st.ManagedByEnv,
			"disabledByEnv":   st.DisabledByEnv,
			"desktopMode":     st.DesktopMode,
			"restartRequired": st.RestartRequired,
			"lastReloadAt":    st.LastReloadAt,
			"lastError":       logging.ScrubText(st.LastError, false, 300),
		}
		if st.CertInfo != nil {
			tlsSummary["certDaysLeft"] = st.CertInfo.DaysLeft
			tlsSummary["certNotAfter"] = st.CertInfo.NotAfter
		}
	}

	var workerSnaps []agent.WorkerDiagnosticSnapshot
	workersOnline := 0
	if rt.master != nil {
		workerSnaps = rt.master.SnapshotWorkerDiagnostics()
		for _, wk := range workerSnaps {
			if wk.Online {
				workersOnline++
			}
		}
	}

	var auditEntries []repo.AuditLogEntry
	var auditTotal int
	if rt.auditLogs != nil {
		auditEntries, auditTotal, _ = rt.auditLogs.List(ctx, repo.AuditLogQueryOptions{Limit: 100})
	}

	var errorReports []map[string]any
	if rt.errorReports != nil {
		rawReports, _ := rt.errorReports.ListRecent(ctx, 50)
		for _, rep := range rawReports {
			if sanitized, ok := logging.SanitizeValue("report", rep).(map[string]any); ok {
				delete(sanitized, "ip")
				errorReports = append(errorReports, sanitized)
			}
		}
	}

	logSummary := map[string]any{}
	if rt.logMgr != nil {
		q := rt.logMgr.Query(logging.QueryOptions{Limit: 1})
		logSummary["level"] = q.Level
		logSummary["format"] = q.Format
		logSummary["logHttpAll"] = q.LogHTTPAll
		logSummary["bufferSize"] = q.BufferSize
		logSummary["bufferCap"] = q.BufferCap
		logSummary["files"] = q.Files
	}

	summary := map[string]any{
		"generatedAt":   now.Format(time.RFC3339),
		"masterVersion": agent.GetMasterVersion(),
		"runtime": map[string]any{
			"goVersion":  runtime.Version(),
			"os":         runtime.GOOS,
			"arch":       runtime.GOARCH,
			"numCPU":     runtime.NumCPU(),
			"goroutines": runtime.NumGoroutine(),
			"memAllocMB": float64(memStats.Alloc) / (1024 * 1024),
		},
		"logging":       logSummary,
		"tls":           tlsSummary,
		"settingsFlags": settingsFlags,
		"counts": map[string]any{
			"subscriptions":  subsCount,
			"manualNodes":    nodesCount,
			"profiles":       profilesCount,
			"workersTotal":   len(workerSnaps),
			"workersOnline":  workersOnline,
			"auditLogsTotal": auditTotal,
			"errorReports":   len(errorReports),
		},
	}

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)

	if err := writeZipJSON(zw, "summary.json", summary); err != nil {
		_ = zw.Close()
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "diagnostics.summary", err, "Failed to build diagnostic bundle", "INTERNAL_ERROR")
		return
	}

	if rt.logMgr != nil {
		if err := writeZipBytes(zw, "logs/master-buffer.log", rt.logMgr.FormatBufferText()); err != nil {
			_ = zw.Close()
			rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "diagnostics.buffer", err, "Failed to build diagnostic bundle", "INTERNAL_ERROR")
			return
		}
		if rt.logMgr.HasFileOutput() {
			if activePath, ok := rt.logMgr.ResolveDownloadFile(""); ok {
				if tail, readErr := readTailBytes(activePath, maxDiagnosticFileTailBytes); readErr == nil && len(tail) > 0 {
					_ = writeZipBytes(zw, "logs/"+filepath.Base(activePath)+".tail", tail)
				}
			}
		}
	}

	if len(workerSnaps) > 0 {
		_ = writeZipJSON(zw, "workers-summary.json", workerSnaps)
		for _, wk := range workerSnaps {
			if len(wk.Logs) == 0 {
				continue
			}
			safeName := sanitizeArchiveSegment(wk.ID)
			_ = writeZipBytes(zw, "logs/workers/"+safeName+".log", []byte(strings.Join(wk.Logs, "\n")+"\n"))
		}
	} else {
		_ = writeZipJSON(zw, "workers-summary.json", []any{})
	}

	if auditEntries == nil {
		auditEntries = []repo.AuditLogEntry{}
	}
	_ = writeZipJSON(zw, "audit-logs-recent.json", auditEntries)

	if errorReports == nil {
		errorReports = []map[string]any{}
	}
	_ = writeZipJSON(zw, "error-reports-recent.json", errorReports)

	if err := zw.Close(); err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "diagnostics.zip_close", err, "Failed to finalize diagnostic bundle", "INTERNAL_ERROR")
		return
	}

	rt.recordAudit(r, "system", "diagnostics.export", "bundle", "success", map[string]any{
		"bytes":   zipBuf.Len(),
		"workers": len(workerSnaps),
	})

	filename := fmt.Sprintf("mihub-diagnostics-%s.zip", now.Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBuf.Bytes())
}
