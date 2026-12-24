package api

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

// 6. POST /api/fetch-external-url (admin, GitHub allowlist + SSRF + max 10MB)
func (rt *Router) handleFetchExternalURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}
	externalURL := trimmedStr(body, "url")
	if externalURL == "" {
		writeStandardError(w, http.StatusBadRequest, "Invalid or missing URL parameter. Must be a valid HTTP/HTTPS URL.", "INTERNAL_ERROR")
		return
	}
	if len(externalURL) > 2048 {
		writeStandardError(w, http.StatusBadRequest, "URL too long (max 2048 characters)", "INTERNAL_ERROR")
		return
	}
	validator := netutil.ValidatePublicFetchURL
	policy := rt.getOutboundPolicy()
	if !policy.AllowPrivate {
		if _, err := validator(externalURL); err != nil {
			writeStandardError(w, http.StatusBadRequest, err.Error(), "INTERNAL_ERROR")
			return
		}
	}
	timeoutMs := 15000
	if n, ok := repo.ToInt64(body["timeout"]); ok {
		timeoutMs = int(n)
	}
	if timeoutMs < 1000 {
		timeoutMs = 1000
	} else if timeoutMs > 30000 {
		timeoutMs = 30000
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, externalURL, nil)
	if err != nil {
		writeStandardError(w, http.StatusBadRequest, "Invalid URL", "INTERNAL_ERROR")
		return
	}
	req.Header.Set("User-Agent", "v2rayN/7.23")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := netutil.SafeFetch(r.Context(), req, policy.ApplyToFetch(netutil.FetchOptions{
		Validator:    validator,
		MaxRedirects: 3,
		Timeout:      time.Duration(timeoutMs) * time.Millisecond,
	}))
	if err != nil {
		rt.writeInternalStandardError(w, r, http.StatusBadGateway, "tools.fetch_external_url", err, "Failed to fetch external URL", "INTERNAL_ERROR")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeJSON(w, resp.StatusCode, map[string]any{
			"error":      fmt.Sprintf("Failed to fetch external URL: HTTP %d %s", resp.StatusCode, resp.Status),
			"status":     resp.StatusCode,
			"statusText": resp.Status,
		})
		return
	}
	const maxExtBytes = 10 * 1024 * 1024
	buf, err := io.ReadAll(io.LimitReader(resp.Body, maxExtBytes+1))
	if err != nil {
		rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "tools.fetch_external_url.read", err, "Failed to read external response", "INTERNAL_ERROR")
		return
	}
	if len(buf) > maxExtBytes {
		writeStandardError(w, http.StatusRequestEntityTooLarge, "Response content too large (max 10MB limit)", "INTERNAL_ERROR")
		return
	}
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"content":       string(buf),
		"contentBase64": base64.StdEncoding.EncodeToString(buf),
		"contentType":   resp.Header.Get("Content-Type"),
		"size":          len(buf),
		"url":           externalURL,
	})
}

// 9. POST /api/parse-subscription (admin, 5MB limit)
func (rt *Router) handleParseSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请提供有效的订阅内容")
		return
	}
	content := strVal(body, "content")
	if strings.TrimSpace(content) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请提供有效的订阅内容"})
		return
	}
	irs, detectedFormat := core.ExtractNodesWithFormat(content)
	nodes := buildPreviewNodesListFromIRs(irs)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"nodes":          nodes,
			"totalCount":     len(nodes),
			"detectedFormat": detectedFormat,
			"stats":          buildPreviewStats(nodes),
		},
	})
}

func ensureUniqueExportProxyName(baseName string, used map[string]struct{}) string {
	trimmed := strings.TrimSpace(baseName)
	if trimmed == "" {
		trimmed = "Node"
	}
	if _, exists := used[trimmed]; !exists {
		used[trimmed] = struct{}{}
		return trimmed
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s %d", trimmed, suffix)
		if _, exists := used[candidate]; !exists {
			used[candidate] = struct{}{}
			return candidate
		}
	}
}

// POST /api/tools/parse-node (admin session or public when public page is enabled)
func (rt *Router) handleToolsParseNode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	isAdmin := rt.auth != nil && rt.auth.AuthenticateRequest(r.Context(), r).Authenticated
	if !isAdmin {
		if _, allowed := rt.checkPublicAPIAccess(w, r); !allowed {
			return
		}
		if ok, retry := rt.limiters.preview.Allow(clientIPSimple(r), time.Now()); !ok {
			w.Header().Set("Cache-Control", "no-store, no-cache")
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			w.Header().Set("X-MiHub-Rate-Limit", "public-preview")
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":      "Too many preview requests. Please try again later.",
				"retryAfter": retry,
			})
			return
		}
	}

	body, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}
	rawURL := trimmedStr(body, "url")
	rawFormat := strings.ToLower(trimmedStr(body, "rawFormat"))
	rawCfg, _ := body["rawConfig"].(map[string]any)
	fallbackName := trimmedStr(body, "name")

	var ir *core.NodeIR
	if rawFormat != "" && len(rawCfg) > 0 {
		ir = parseRawConfigNodeIR(rawFormat, rawCfg, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		if ir == nil {
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"parsed": false}})
			return
		}
		if fallbackName != "" {
			ir = core.SetNodeIRName(ir, fallbackName)
		}
	} else {
		if rawURL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "URL or rawConfig is required"})
			return
		}
		if subscription.IsClashUnsupportedURL(rawURL) {
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"parsed": false}})
			return
		}
		ir = core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		if ir == nil {
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"parsed": false}})
			return
		}
	}

	proxyMap := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{StripMetadata: true})
	if proxyMap == nil && len(ir.RawConfig) > 0 {
		// Fall back to displaying the native rawConfig (e.g., sing-box-only endpoint like tailscale).
		rawMap := core.CloneRawMap(ir.RawConfig)
		if fallbackName != "" {
			if strings.HasPrefix(ir.RawFormat, "singbox-") {
				rawMap["tag"] = fallbackName
			} else {
				rawMap["name"] = fallbackName
			}
		}
		om := subscription.ClashProxyToOrderedMap(rawMap)
		yamlStr, _ := subscription.MarshalYAML(om, subscription.YAMLMarshalOpts{})
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data": map[string]any{
				"parsed":    true,
				"name":      ir.Name,
				"protocol":  strings.ToUpper(ir.Protocol),
				"server":    ir.Server,
				"port":      ir.Port,
				"rawFormat": ir.RawFormat,
				"proxy":     om,
				"yaml":      strings.TrimSpace(subscription.CleanControlChars(yamlStr)),
			},
		})
		return
	}
	if proxyMap == nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"parsed": false}})
		return
	}
	if fallbackName != "" {
		proxyMap["name"] = fallbackName
	}
	om := subscription.ClashProxyToOrderedMap(proxyMap)
	yamlStr, _ := subscription.MarshalYAML(om, subscription.YAMLMarshalOpts{})

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"parsed":    true,
			"name":      strVal(proxyMap, "name"),
			"protocol":  strings.ToUpper(strVal(proxyMap, "type")),
			"server":    strVal(proxyMap, "server"),
			"port":      proxyMap["port"],
			"rawFormat": ir.RawFormat,
			"proxy":     om,
			"yaml":      strings.TrimSpace(subscription.CleanControlChars(yamlStr)),
		},
	})
}

// POST /api/tools/export-clash (admin, 5MB limit)
func (rt *Router) handleToolsExportClash(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	body, err := readJSONWithLimit(w, r, maxLargeBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "Invalid JSON format")
		return
	}

	syncNodeName := true
	if rawSync, exists := body["syncNodeName"]; exists {
		syncNodeName = toBoolFlag(rawSync)
	}
	rawNodes, _ := body["nodes"].([]any)

	proxies := make([]*subscription.OrderedMap, 0, len(rawNodes))
	usedNames := make(map[string]struct{}, len(rawNodes))
	skippedNames := make([]string, 0)

	for _, el := range rawNodes {
		item, ok := el.(map[string]any)
		if !ok {
			continue
		}
		rawURL := trimmedStr(item, "url")
		rawFmt := trimmedStr(item, "rawFormat")
		rawCfg, _ := item["rawConfig"].(map[string]any)
		nodeName := trimmedStr(item, "name")
		skipLabel := nodeName
		if skipLabel == "" {
			if len(rawURL) > 32 {
				skipLabel = rawURL[:32]
			} else if rawURL != "" {
				skipLabel = rawURL
			} else {
				skipLabel = rawFmt
			}
		}

		var ir *core.NodeIR
		if rawFmt != "" && len(rawCfg) > 0 {
			ir = parseRawConfigNodeIR(rawFmt, rawCfg, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		} else {
			if rawURL == "" {
				continue
			}
			if subscription.IsClashUnsupportedURL(rawURL) {
				skippedNames = append(skippedNames, skipLabel)
				continue
			}
			ir = core.ParseURLToNodeIR(rawURL, core.ParseNodeIROptions{Validate: core.BoolPtr(false)})
		}
		if ir == nil {
			skippedNames = append(skippedNames, skipLabel)
			continue
		}
		proxyMap := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{StripMetadata: true})
		if proxyMap == nil {
			skippedNames = append(skippedNames, skipLabel)
			continue
		}
		desiredName := strVal(proxyMap, "name")
		if syncNodeName && nodeName != "" {
			desiredName = nodeName
		}
		proxyMap["name"] = ensureUniqueExportProxyName(desiredName, usedNames)
		proxies = append(proxies, subscription.ClashProxyToOrderedMap(proxyMap))
	}

	yamlStr := ""
	if len(proxies) > 0 {
		cfg := subscription.NewOrderedMap(subscription.OrderedKV{Key: "proxies", Value: proxies})
		rendered, _ := subscription.MarshalYAML(cfg, subscription.YAMLMarshalOpts{})
		yamlStr = strings.TrimSpace(subscription.CleanControlChars(rendered))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"data": map[string]any{
			"yaml":          yamlStr,
			"exportedCount": len(proxies),
			"skippedCount":  len(skippedNames),
			"skippedNames":  skippedNames,
		},
	})
}
