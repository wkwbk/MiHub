package api

import (
	"context"
	"log"
	"net/http"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	maxSmallBodyBytes  = httpx.MaxSmallBodyBytes
	maxNormalBodyBytes = httpx.MaxNormalBodyBytes
	maxLargeBodyBytes  = httpx.MaxLargeBodyBytes
)

func nowISO() string {
	return httpx.NowISO()
}

func randomUUID() string {
	return httpx.RandomUUID()
}

func randomHex(numBytes int) string {
	s, _ := auth.GenerateRandomHex(numBytes)
	return s
}

func readJSONAnyWithLimit(w http.ResponseWriter, r *http.Request, maxBytes int64) (any, error) {
	return httpx.ReadJSONAnyWithLimit(w, r, maxBytes)
}

func writeBodyReadFail(w http.ResponseWriter, err error, badMsg string) {
	httpx.WriteBodyReadFail(w, err, badMsg)
}

func writeFailMessage(w http.ResponseWriter, status int, msg string) {
	httpx.WriteFailMessage(w, status, msg)
}

func writeStandardError(w http.ResponseWriter, status int, msg string, code string) {
	httpx.WriteStandardError(w, status, msg, code)
}

func (rt *Router) logInternalError(op string, err error) {
	rt.logInternalErrorCtx(context.Background(), op, err)
}

func (rt *Router) logInternalErrorCtx(ctx context.Context, op string, err error) {
	if err == nil {
		return
	}
	if rt != nil && rt.logMgr != nil {
		rt.logMgr.Module("api").ErrorContext(ctx, "internal error", "op", op, "err", err.Error())
		return
	}
	if rt != nil && rt.logger != nil {
		rt.logger.Printf("[api] %s failed: %v", op, err)
		return
	}
	log.Printf("[api] %s failed: %v", op, err)
}

func (rt *Router) writeInternalError(w http.ResponseWriter, op string, err error, clientMsg string) {
	rt.logInternalError(op, err)
	if strings.TrimSpace(clientMsg) == "" {
		clientMsg = "服务器内部错误，请稍后重试"
	}
	writeError(w, http.StatusInternalServerError, clientMsg)
}

func (rt *Router) writeInternalFailMessage(w http.ResponseWriter, op string, err error, clientMsg string) {
	rt.logInternalError(op, err)
	if strings.TrimSpace(clientMsg) == "" {
		clientMsg = "服务器内部错误，请稍后重试"
	}
	writeFailMessage(w, http.StatusInternalServerError, clientMsg)
}

func (rt *Router) writeInternalStandardError(w http.ResponseWriter, status int, op string, err error, clientMsg string, code string) {
	rt.logInternalError(op, err)
	if strings.TrimSpace(clientMsg) == "" {
		clientMsg = "Internal server error"
	}
	if strings.TrimSpace(code) == "" {
		code = "INTERNAL_ERROR"
	}
	writeStandardError(w, status, clientMsg, code)
}

func (rt *Router) writeInternalExtError(w http.ResponseWriter, op string, err error, clientMsg string) {
	rt.logInternalError(op, err)
	if strings.TrimSpace(clientMsg) == "" {
		clientMsg = "Internal server error"
	}
	writeExtError(w, http.StatusInternalServerError, "internal_error", clientMsg, nil)
}

func strVal(m map[string]any, key string) string {
	return httpx.StrVal(m, key)
}

func trimmedStr(m map[string]any, key string) string {
	return httpx.TrimmedStr(m, key)
}

func cloneMap(src map[string]any) map[string]any {
	return httpx.CloneMap(src)
}

func parseOptionalBoolStr(s string) (bool, bool) {
	return httpx.ParseOptionalBoolStr(s)
}

func toBoolFlag(v any) bool {
	return httpx.ToBoolFlag(v)
}

func parseBoolOrDefault(m map[string]any, key string, fallback bool) bool {
	return httpx.ParseBoolOrDefault(m, key, fallback)
}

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

func dedupStringSlice(items []string, trim bool) []string {
	return httpx.DedupStringSlice(items, trim)
}

func invalidateNodeCaches(ctx context.Context, cache *repo.CacheRepo, data *repo.DataRepo, excludeSubIDs ...string) {
	repo.InvalidateNodeCaches(ctx, cache, data, excludeSubIDs...)
}

func attachProtectiveCacheMeta(ctx context.Context, cache *repo.CacheRepo, items []map[string]any) []map[string]any {
	if len(items) == 0 {
		return items
	}
	var cacheKeys []string
	if cache != nil {
		for _, item := range items {
			enc, _ := item["enableNodeCache"].(bool)
			if enc && repo.IsValidHTTPURL(strVal(item, "url")) && !repo.IsManualNodeRecord(item) {
				cacheKeys = append(cacheKeys, repo.BuildSubscriptionNodeCacheKey(strVal(item, "id")))
			}
		}
	}
	var metaByKey map[string]repo.ProtectiveCacheMeta
	if cache != nil && len(cacheKeys) > 0 {
		if m, err := cache.GetProtectiveCacheMetaBatch(ctx, cacheKeys); err == nil {
			metaByKey = m
		}
	}

	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		cp := cloneMap(item)
		enc, _ := cp["enableNodeCache"].(bool)
		if enc && repo.IsValidHTTPURL(strVal(cp, "url")) && !repo.IsManualNodeRecord(cp) {
			var updatedAt any
			var nodeCount any
			if metaByKey != nil {
				key := repo.BuildSubscriptionNodeCacheKey(strVal(cp, "id"))
				if meta, found := metaByKey[key]; found {
					if meta.UpdatedAt != "" {
						updatedAt = meta.UpdatedAt
					}
					if meta.NodeCount != nil {
						nodeCount = *meta.NodeCount
					}
				}
			}
			cp["nodeCacheUpdatedAt"] = updatedAt
			cp["nodeCacheCount"] = nodeCount
		}
		out = append(out, cp)
	}
	return out
}
