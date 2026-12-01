package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wkwbk/MiSub-Go/internal/repo"
)

type captureResponseWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newCaptureResponseWriter() *captureResponseWriter {
	return &captureResponseWriter{
		header: make(http.Header),
		status: http.StatusOK,
	}
}

func (c *captureResponseWriter) Header() http.Header { return c.header }
func (c *captureResponseWriter) WriteHeader(code int) {
	c.status = code
}
func (c *captureResponseWriter) Write(p []byte) (int, error) {
	return c.body.Write(p)
}

func isAgentWriteSyncRoute(method, subPath string) (isSync bool, isInboundCreate bool, isWorkerDelete bool) {
	if subPath == "/inbounds" && method == http.MethodPost {
		return true, true, false
	}
	if strings.HasPrefix(subPath, "/workers/") && method == http.MethodDelete {
		return true, false, true
	}
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodDelete {
		if strings.HasPrefix(subPath, "/inbounds") ||
			strings.HasPrefix(subPath, "/users") ||
			strings.HasPrefix(subPath, "/hosts") {
			return true, false, false
		}
	}
	return false, false, false
}

func (rt *Router) resolveAgentEndpoint(r *http.Request, settingsMain map[string]any) string {
	if hub, ok := settingsMain["agentHub"].(map[string]any); ok && hub != nil {
		if ep, ok := hub["endpoint"].(string); ok && strings.TrimSpace(ep) != "" {
			return strings.TrimRight(strings.TrimSpace(ep), "/")
		}
	}
	if strings.TrimSpace(rt.publicURL) != "" {
		return strings.TrimRight(strings.TrimSpace(rt.publicURL), "/")
	}
	if orig := requestOrigin(r); orig != "" {
		return orig
	}
	return "http://127.0.0.1:18080"
}

func (rt *Router) handleAgentConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"config": map[string]any{
				"enabled":  true,
				"endpoint": rt.resolveAgentEndpoint(r, settingsMain),
				"hasToken": true,
			},
		})
	case http.MethodPost:
		body, err := readJSONWithLimit(w, r, 1024*1024)
		if err != nil {
			writeError(w, http.StatusBadRequest, "请求格式无效")
			return
		}
		settingsMain, _, err := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		hub, _ := settingsMain["agentHub"].(map[string]any)
		if hub == nil {
			hub = map[string]any{}
		}
		hub["enabled"] = true
		if ep, ok := body["endpoint"].(string); ok && strings.TrimSpace(ep) != "" {
			hub["endpoint"] = strings.TrimRight(strings.TrimSpace(ep), "/")
		}
		settingsMain["agentHub"] = hub
		if err := rt.settings.PutJSON(r.Context(), repo.SettingsKeyMain, settingsMain); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"config": map[string]any{
				"enabled":  true,
				"endpoint": rt.resolveAgentEndpoint(r, settingsMain),
				"hasToken": true,
			},
		})
	default:
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

func (rt *Router) handleAgentControlPlane(w http.ResponseWriter, r *http.Request) {
	// Rewrite /api/agent/* -> /api/v1/* for direct in-process dispatch on MasterServer.
	cloned := r.Clone(r.Context())
	subPath := "/"
	if cloned.URL != nil {
		urlCopy := *cloned.URL
		suffix := strings.TrimPrefix(urlCopy.Path, "/api/agent")
		if suffix == "" {
			suffix = "/"
		}
		subPath = suffix
		urlCopy.Path = "/api/v1" + suffix
		cloned.URL = &urlCopy
	}

	isSync, isInboundCreate, isWorkerDelete := isAgentWriteSyncRoute(r.Method, subPath)
	if !isSync {
		rt.master.ServeInProcessPanel(w, cloned)
		return
	}

	capW := newCaptureResponseWriter()
	rt.master.ServeInProcessPanel(capW, cloned)

	for k, vals := range capW.header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}

	raw := capW.body.Bytes()
	if capW.status >= 200 && capW.status < 300 {
		synced, removed := rt.master.LastNodeSyncResult()
		if synced > 0 || removed > 0 {
			invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		}
		var payload map[string]any
		if json.Unmarshal(raw, &payload) == nil && payload != nil {
			payload["syncedCount"] = synced
			payload["removedCount"] = removed
			if isInboundCreate {
				payload["syncedToMiSub"] = synced > 0
			}
			if isWorkerDelete {
				payload["removedNodesCount"] = removed
			}
			writeJSON(w, capW.status, payload)
			return
		}
	}

	w.WriteHeader(capW.status)
	_, _ = w.Write(raw)
}
