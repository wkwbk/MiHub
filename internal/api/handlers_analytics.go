package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/repo"
)

func parseAnalyticsQuery(r *http.Request) repo.AnalyticsQuery {
	q := r.URL.Query()
	rng := strings.ToLower(strings.TrimSpace(q.Get("range")))
	switch rng {
	case "1h", "24h", "7d", "30d", "all":
	default:
		rng = "24h"
	}
	outcome := strings.ToLower(strings.TrimSpace(q.Get("outcome")))
	switch outcome {
	case "allowed", "partial", "blocked", "error":
	default:
		outcome = ""
	}
	clientKind := strings.ToLower(strings.TrimSpace(q.Get("clientKind")))
	switch clientKind {
	case "proxy", "browser", "bot", "script", "unknown":
	default:
		clientKind = ""
	}
	return repo.AnalyticsQuery{
		ProfileID:  strings.TrimSpace(q.Get("profileId")),
		ShareID:    strings.TrimSpace(q.Get("shareId")),
		Outcome:    outcome,
		ClientKind: clientKind,
		Range:      rng,
	}
}

func (rt *Router) handleAnalyticsSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	q := parseAnalyticsQuery(r)
	summary, err := rt.analytics.QuerySummary(r.Context(), q)
	if err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "analytics.summary", err, "Failed to query analytics summary", "INTERNAL_ERROR")
		return
	}
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    summary,
	})
}

func (rt *Router) handleAnalyticsGeo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	q := parseAnalyticsQuery(r)
	geoRes, err := rt.analytics.QueryGeo(r.Context(), q)
	if err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "analytics.geo", err, "Failed to query analytics geo", "INTERNAL_ERROR")
		return
	}
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    geoRes,
	})
}

func (rt *Router) handleAnalyticsRecent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	q := parseAnalyticsQuery(r)
	limit := 50
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			limit = n
		}
	}
	events, err := rt.analytics.QueryRecent(r.Context(), q, limit)
	if err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "analytics.recent", err, "Failed to query recent analytics", "INTERNAL_ERROR")
		return
	}
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    events,
	})
}

func (rt *Router) handleAnalyticsEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	rt.FlushAnalytics(r.Context())
	q := parseAnalyticsQuery(r)
	uq := r.URL.Query()
	page := 1
	if rawPage := strings.TrimSpace(uq.Get("page")); rawPage != "" {
		if n, err := strconv.Atoi(rawPage); err == nil && n > 0 {
			page = n
		}
	}
	pageSize := 50
	if rawSize := strings.TrimSpace(uq.Get("pageSize")); rawSize != "" {
		if n, err := strconv.Atoi(rawSize); err == nil && n > 0 {
			pageSize = n
		}
	}
	if pageSize > 200 {
		pageSize = 200
	}
	opts := repo.AnalyticsEventsQueryOptions{
		ProfileName:  strings.TrimSpace(uq.Get("profileName")),
		ShareMode:    strings.ToLower(strings.TrimSpace(uq.Get("shareMode"))),
		ShareRemark:  strings.TrimSpace(uq.Get("shareRemark")),
		RejectReason: strings.TrimSpace(uq.Get("rejectReason")),
		Search:       strings.TrimSpace(uq.Get("q")),
		Page:         page,
		PageSize:     pageSize,
	}
	res, err := rt.analytics.QueryEvents(r.Context(), q, opts)
	if err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "analytics.events", err, "Failed to query analytics events", "INTERNAL_ERROR")
		return
	}
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data":    res,
	})
}

func (rt *Router) handleAnalyticsRoot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	rt.FlushAnalytics(r.Context())
	uq := r.URL.Query()
	profileID := strings.TrimSpace(uq.Get("profileId"))
	profileName := strings.TrimSpace(uq.Get("profileName"))
	rawReset := strings.ToLower(strings.TrimSpace(uq.Get("resetCounts")))
	resetCounts := rawReset != "0" && rawReset != "false"

	if err := rt.analytics.ClearScoped(r.Context(), profileID, profileName); err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "analytics.clear", err, "Failed to clear analytics", "INTERNAL_ERROR")
		return
	}
	if rt.accessLogs != nil {
		_ = rt.accessLogs.Clear(r.Context(), profileID, profileName)
	}
	if resetCounts {
		if err := rt.resetScopedDownloadCounts(r.Context(), profileID, profileName); err != nil {
			rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "analytics.reset_counts", err, "Failed to reset download counts", "INTERNAL_ERROR")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}
