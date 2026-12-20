package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

type operatorsPreviewRequest struct {
	ProfileID      string              `json:"profileId"`
	Profile        map[string]any      `json:"profile"`
	SubscriptionID string              `json:"subscriptionId"`
	Operators      []core.OperatorRule `json:"operators"`
	Target         string              `json:"target"`
}

// POST /api/operators/preview (admin) — runs draft operators on real pre-operator NodeIRs
// and returns a full before/after diff trace without mutating persisted state.
func (rt *Router) handleOperatorsPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "INTERNAL_ERROR")
		return
	}
	rawBody, err := readJSONWithLimit(w, r, maxNormalBodyBytes)
	if err != nil {
		writeBodyReadFail(w, err, "请求格式错误")
		return
	}
	encoded, err := json.Marshal(rawBody)
	if err != nil {
		writeStandardError(w, http.StatusBadRequest, "Invalid request payload", "INTERNAL_ERROR")
		return
	}
	var req operatorsPreviewRequest
	if err := json.Unmarshal(encoded, &req); err != nil {
		writeStandardError(w, http.StatusBadRequest, "Invalid request payload", "INTERNAL_ERROR")
		return
	}

	settingsMain, _, _ := rt.settings.GetMap(r.Context(), repo.SettingsKeyMain)
	if settingsMain == nil {
		settingsMain = map[string]any{}
	}
	settingsCopy := cloneMap(settingsMain)
	settingsCopy["defaultOperators"] = nil
	settingsCopy["enableTrafficNode"] = false

	var beforeIRs []*core.NodeIR
	subName := ""

	switch {
	case strings.TrimSpace(req.SubscriptionID) != "":
		subID := strings.TrimSpace(req.SubscriptionID)
		sub, table, getErr := rt.data.GetResourceByID(r.Context(), subID)
		if getErr != nil || sub == nil || table != "subscriptions" {
			writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "订阅不存在"})
			return
		}
		subName = trimmedStr(sub, "name")
		policy := rt.getOutboundPolicy()
		fetchRes := subscription.ResolveSubscriptionWithCache(r.Context(), rt.cache, rt.data, sub, subscription.FetchSubscriptionOptions{
			CacheTTL:           subscription.ShortCacheTTL,
			InsecureSkipVerify: toBoolFlag(settingsMain["skipCertVerify"]),
			ForceRefresh:       false,
			PersistRuntime:     false,
			AllowPrivate:       policy.AllowPrivate,
			Transport:          policy.Transport,
		})
		if fetchRes.Success {
			beforeIRs = fetchRes.NodeIRs
		}

	case req.Profile != nil || strings.TrimSpace(req.ProfileID) != "":
		draftProfile := map[string]any{"enabled": true}
		if pid := strings.TrimSpace(req.ProfileID); pid != "" {
			if existing, found, _ := rt.data.GetProfileByID(r.Context(), pid); found && existing != nil {
				draftProfile = cloneMap(existing)
			}
		}
		if req.Profile != nil {
			for _, field := range []string{
				"id", "name", "subscriptions", "manualNodes", "subProfiles",
				"selfHostedSource", "prefixSettings", "exclude", "include",
			} {
				if v, exists := req.Profile[field]; exists {
					draftProfile[field] = v
				}
			}
		}
		draftProfile["enabled"] = true
		draftProfile["operators"] = nil
		pipeline := rt.collectAndBuildSubscriptionWithIdentity(
			r.Context(),
			draftProfile,
			settingsCopy,
			map[string]string{},
			false,
			resolveRequestIdentity(nil),
		)
		beforeIRs = pipeline.NodeIRs

	default:
		// Global defaultOperators preview: run over all enabled resources without defaultOperators.
		pipeline := rt.collectAndBuildSubscriptionWithIdentity(
			r.Context(),
			nil,
			settingsCopy,
			map[string]string{},
			false,
			resolveRequestIdentity(nil),
		)
		beforeIRs = pipeline.NodeIRs
	}

	realIRs := make([]*core.NodeIR, 0, len(beforeIRs))
	for _, ir := range beforeIRs {
		if subscription.IsRealProxyNodeIR(ir) {
			realIRs = append(realIRs, ir)
		}
	}

	opCtx := rt.newOperatorContext(r.Context(), subName)
	if t := strings.TrimSpace(req.Target); t != "" {
		opCtx.Target = t
	}
	trace := core.RunOperatorChainTraceIR(realIRs, req.Operators, opCtx)

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"trace":   trace,
	})
}
