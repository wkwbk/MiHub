package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/repo"
)

func (rt *Router) handleSystemLogs(w http.ResponseWriter, r *http.Request) {
	if rt.logMgr == nil {
		writeStandardError(w, http.StatusServiceUnavailable, "Log manager unavailable", "INTERNAL_ERROR")
		return
	}

	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))
		var beforeSeq uint64
		if rawSeq := strings.TrimSpace(q.Get("beforeSeq")); rawSeq != "" {
			if parsed, err := strconv.ParseUint(rawSeq, 10, 64); err == nil {
				beforeSeq = parsed
			}
		}
		res := rt.logMgr.Query(logging.QueryOptions{
			Level:     q.Get("level"),
			Module:    q.Get("module"),
			Search:    q.Get("q"),
			ReqID:     q.Get("reqId"),
			Limit:     limit,
			BeforeSeq: beforeSeq,
		})
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    res,
		})

	case http.MethodDelete:
		rt.logMgr.ClearBuffer()
		rt.logMgr.Module("logging").InfoContext(r.Context(), "in-memory log buffer cleared")
		writeJSON(w, http.StatusOK, map[string]any{"success": true})

	default:
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
	}
}

func (rt *Router) handleSystemLogsStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	if rt.logMgr == nil {
		writeStandardError(w, http.StatusServiceUnavailable, "Log manager unavailable", "INTERNAL_ERROR")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeStandardError(w, http.StatusInternalServerError, "Streaming unsupported", "INTERNAL_ERROR")
		return
	}

	q := r.URL.Query()
	filterLevel := q.Get("level")
	filterModule := q.Get("module")
	filterSearch := q.Get("q")
	filterReqID := q.Get("reqId")

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-store, must-revalidate")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_, ch, unsub := rt.logMgr.Subscribe()
	defer unsub()

	readyPayload, _ := json.Marshal(map[string]any{
		"level":      rt.logMgr.Level(),
		"format":     rt.logMgr.Format(),
		"logHttpAll": rt.logMgr.LogHTTPAll(),
	})
	_, _ = fmt.Fprintf(w, "event: ready\ndata: %s\n\n", readyPayload)
	flusher.Flush()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-rt.streamStopCh:
			return
		case entry, open := <-ch:
			if !open {
				return
			}
			if !logging.MatchesFilter(entry, filterLevel, filterModule, filterReqID, filterSearch) {
				continue
			}
			payload, err := json.Marshal(entry)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: log\ndata: %s\n\n", payload); err != nil {
				return
			}
			flusher.Flush()
		case <-keepalive.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (rt *Router) handleSystemLogsLevel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	if rt.logMgr == nil {
		writeStandardError(w, http.StatusServiceUnavailable, "Log manager unavailable", "INTERNAL_ERROR")
		return
	}

	var req struct {
		Level      *string `json:"level"`
		LogHTTPAll *bool   `json:"logHttpAll"`
	}
	if !decodeSystemJSON(w, r, &req) {
		return
	}

	if req.Level != nil {
		if _, err := rt.logMgr.SetLevel(*req.Level); err != nil {
			writeFailMessage(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.LogHTTPAll != nil {
		rt.logMgr.SetLogHTTPAll(*req.LogHTTPAll)
	}

	rt.logMgr.Module("logging").InfoContext(
		r.Context(),
		"runtime log settings updated",
		"level", rt.logMgr.Level(),
		"log_http_all", rt.logMgr.LogHTTPAll(),
	)
	rt.recordAudit(r, "system", "logs.level_update", "logging", "success", map[string]any{
		"level":      rt.logMgr.Level(),
		"logHttpAll": rt.logMgr.LogHTTPAll(),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"level":      rt.logMgr.Level(),
			"logHttpAll": rt.logMgr.LogHTTPAll(),
			"format":     rt.logMgr.Format(),
		},
	})
}

func (rt *Router) handleSystemLogsDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	if rt.logMgr == nil {
		writeStandardError(w, http.StatusServiceUnavailable, "Log manager unavailable", "INTERNAL_ERROR")
		return
	}

	requested := strings.TrimSpace(r.URL.Query().Get("file"))
	if rt.logMgr.HasFileOutput() {
		fullPath, ok := rt.logMgr.ResolveDownloadFile(requested)
		if !ok {
			writeFailMessage(w, http.StatusBadRequest, "Invalid log file name")
			return
		}
		f, err := os.Open(fullPath)
		if err != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "logs.download", err, "Failed to read log file", "INTERNAL_ERROR")
			return
		}
		defer f.Close()
		info, statErr := f.Stat()
		base := filepath.Base(fullPath)
		contentType := "text/plain; charset=utf-8"
		if strings.HasSuffix(strings.ToLower(base), ".gz") {
			contentType = "application/gzip"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="mihub-%s"`, base))
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
		if statErr == nil && info.Size() >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, f)
		return
	}

	if requested != "" {
		writeFailMessage(w, http.StatusBadRequest, "Log file not found")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="mihub-system-logs.log"`)
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(rt.logMgr.FormatBufferText())
}

func (rt *Router) handleSystemErrorReports(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		reports, err := rt.errorReports.ListRecent(r.Context(), repo.DefaultMaxErrorReports)
		if err != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "error_reports.list", err, "Failed to load error reports", "INTERNAL_ERROR")
			return
		}
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data":    reports,
		})

	case http.MethodDelete:
		if err := rt.errorReports.Clear(r.Context()); err != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "error_reports.clear", err, "Failed to clear error reports", "INTERNAL_ERROR")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true})

	default:
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
	}
}

func (rt *Router) handleSystemAuditLogs(w http.ResponseWriter, r *http.Request) {
	if rt.auditLogs == nil {
		writeStandardError(w, http.StatusServiceUnavailable, "Audit log storage unavailable", "INTERNAL_ERROR")
		return
	}

	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))
		offset, _ := strconv.Atoi(strings.TrimSpace(q.Get("offset")))
		entries, total, err := rt.auditLogs.List(r.Context(), repo.AuditLogQueryOptions{
			Category: q.Get("category"),
			Action:   q.Get("action"),
			Status:   q.Get("status"),
			Search:   q.Get("q"),
			Limit:    limit,
			Offset:   offset,
		})
		if err != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "audit_logs.list", err, "Failed to load audit logs", "INTERNAL_ERROR")
			return
		}
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data": map[string]any{
				"entries": entries,
				"total":   total,
			},
		})

	case http.MethodDelete:
		if err := rt.auditLogs.Clear(r.Context()); err != nil {
			rt.writeInternalStandardError(w, http.StatusInternalServerError, "audit_logs.clear", err, "Failed to clear audit logs", "INTERNAL_ERROR")
			return
		}
		rt.recordAudit(r, "system", "audit.clear", "audit_logs", "success", nil)
		writeJSON(w, http.StatusOK, map[string]any{"success": true})

	default:
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
	}
}
