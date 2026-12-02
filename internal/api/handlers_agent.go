package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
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

func (rt *Router) resolveAgentEndpoint(r *http.Request) string {
	if strings.TrimSpace(rt.publicURL) != "" {
		return strings.TrimRight(strings.TrimSpace(rt.publicURL), "/")
	}
	if orig := requestOrigin(r); orig != "" {
		return orig
	}
	return "http://127.0.0.1:18080"
}

func (rt *Router) handleAgentConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	workerToken := ""
	if rt.master != nil {
		workerToken = strings.TrimSpace(rt.master.WorkerToken())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"config": map[string]any{
			"enabled":     true,
			"endpoint":    rt.resolveAgentEndpoint(r),
			"hasToken":    workerToken != "",
			"workerToken": workerToken,
		},
	})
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
	syncRes := rt.master.ServeInProcessPanelWithSync(capW, cloned)

	for k, vals := range capW.header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}

	raw := capW.body.Bytes()
	if capW.status >= 200 && capW.status < 300 {
		synced, removed := syncRes.Synced, syncRes.Removed
		if synced > 0 || removed > 0 {
			invalidateNodeCaches(r.Context(), rt.cache, rt.data)
		}
		var payload map[string]any
		if json.Unmarshal(raw, &payload) == nil && payload != nil {
			payload["syncedCount"] = synced
			payload["removedCount"] = removed
			if isInboundCreate {
				payload["syncedToMiHub"] = synced > 0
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
