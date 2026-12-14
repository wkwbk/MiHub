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
	case "1h", "24h", "7d", "30d":
	default:
		rng = "24h"
	}
	outcome := strings.ToLower(strings.TrimSpace(q.Get("outcome")))
	switch outcome {
	case "allowed", "blocked", "error":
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

func (rt *Router) handleAnalyticsRoot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	profileID := strings.TrimSpace(r.URL.Query().Get("profileId"))
	if err := rt.analytics.Clear(r.Context(), profileID); err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "analytics.clear", err, "Failed to clear analytics", "INTERNAL_ERROR")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}
