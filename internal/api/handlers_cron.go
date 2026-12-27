package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
)

var availableCronTasks = []string{"subscriptions", "backup", "maintenance", "rotate-token"}

func (rt *Router) handleCronEndpoint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
			"success": false,
			"error":   "Method Not Allowed",
		})
		return
	}

	clientIP := auth.ClientIP(r)
	now := time.Now()
	if locked, retryAfter := rt.limiters.cronFail.Check(clientIP, now); locked {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"success":           false,
			"error":             "Too Many Requests",
			"retryAfterSeconds": retryAfter,
		})
		return
	}

	settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if err != nil {
		settingsMain = map[string]any{}
	}
	expectedSecret := strings.TrimSpace(strVal(settingsMain, "cronSecret"))
	if expectedSecret == "" {
		expectedSecret = strings.TrimSpace(rt.cronSecret)
	}
	if expectedSecret == "" {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false,
			"error":   "CRON_SECRET is not configured",
		})
		return
	}

	qSecret := strings.TrimSpace(r.URL.Query().Get("secret"))
	bearerTok := auth.ExtractBearer(r)
	authorized := (bearerTok != "" && auth.TimingSafeStringEqual(bearerTok, expectedSecret)) ||
		(qSecret != "" && auth.TimingSafeStringEqual(qSecret, expectedSecret))
	if !authorized {
		rt.limiters.cronFail.RecordFailure(clientIP, now)
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"success": false,
			"error":   "Unauthorized",
		})
		return
	}
	rt.limiters.cronFail.Reset(clientIP)

	task := strings.TrimPrefix(r.URL.Path, "/cron/")
	task = strings.Trim(strings.TrimSpace(task), "/")
	forceVal := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("force")))
	force := forceVal == "1" || forceVal == "true"

	if rt.cron == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"success": false,
			"error":   "Cron scheduler not initialized",
		})
		return
	}

	switch task {
	case "subscriptions":
		res, err := rt.cron.RunSubscriptions(r.Context(), force)
		if err != nil {
			rt.logInternalErrorCtx(r.Context(), "cron.subscriptions", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "Cron task execution failed"})
			return
		}
		writeJSON(w, http.StatusOK, res)
	case "backup":
		target := strings.TrimSpace(r.URL.Query().Get("target"))
		res, err := rt.cron.RunBackupForTarget(r.Context(), force, target)
		if err != nil {
			if strings.HasPrefix(err.Error(), "unknown backup target:") {
				writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
				return
			}
			rt.logInternalErrorCtx(r.Context(), "cron.backup", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "Cron task execution failed"})
			return
		}
		writeJSON(w, http.StatusOK, res)
	case "maintenance":
		res, err := rt.cron.RunMaintenance(r.Context(), force)
		if err != nil {
			rt.logInternalErrorCtx(r.Context(), "cron.maintenance", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "Cron task execution failed"})
			return
		}
		writeJSON(w, http.StatusOK, res)
	case "rotate-token":
		res, status := rt.cron.RunRotateToken(r.Context(), force)
		writeJSON(w, status, res)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"success":        false,
			"error":          "Unknown cron task",
			"availableTasks": availableCronTasks,
		})
	}
}
