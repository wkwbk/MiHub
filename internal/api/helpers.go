package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/repo"
)

const (
	maxSmallBodyBytes  = 128 * 1024
	maxNormalBodyBytes = 1024 * 1024
	maxLargeBodyBytes  = 5 * 1024 * 1024
)

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func randomHex(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func readJSONAnyWithLimit(w http.ResponseWriter, r *http.Request, maxBytes int64) (any, error) {
	reader := http.MaxBytesReader(w, r.Body, maxBytes)
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, fmt.Errorf("Request JSON body too large (max %d bytes): %w", maxBytes, bodyTooLargeError{})
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func writeBodyReadFail(w http.ResponseWriter, err error, badMsg string) {
	if errors.Is(err, bodyTooLargeError{}) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
			"success": false,
			"message": err.Error(),
			"error":   err.Error(),
		})
		return
	}
	if badMsg == "" {
		badMsg = "请求数据格式错误"
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{
		"success": false,
		"message": badMsg,
		"error":   badMsg,
	})
}

func writeFailMessage(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"success": false,
		"message": msg,
	})
}

func writeStandardError(w http.ResponseWriter, status int, msg string, code string) {
	if code == "" {
		code = "INTERNAL_ERROR"
	}
	writeJSON(w, status, map[string]any{
		"success": false,
		"error":   msg,
		"code":    code,
		"details": nil,
	})
}

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

func trimmedStr(m map[string]any, key string) string {
	return strings.TrimSpace(strVal(m, key))
}

func cloneMap(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	cp := make(map[string]any, len(src))
	for k, v := range src {
		cp[k] = v
	}
	return cp
}

func invalidateNodeCaches(ctx context.Context, cache *repo.CacheRepo, data *repo.DataRepo, excludeSubIDs ...string) {
	if cache == nil {
		return
	}
	excluded := make(map[string]struct{}, len(excludeSubIDs))
	for _, id := range excludeSubIDs {
		if t := strings.TrimSpace(id); t != "" {
			excluded[t] = struct{}{}
		}
	}
	preserve := make(map[string]struct{})
	if data != nil {
		if subs, err := data.ListRemoteSubscriptions(ctx); err == nil {
			for _, sub := range subs {
				enc, _ := sub["enableNodeCache"].(bool)
				if !enc {
					continue
				}
				id := trimmedStr(sub, "id")
				if id == "" {
					continue
				}
				if _, skip := excluded[id]; skip {
					continue
				}
				preserve[repo.BuildSubscriptionNodeCacheKey(id)] = struct{}{}
			}
		}
	}
	_, _ = cache.DeleteNodeCaches(ctx, preserve)
}

func attachProtectiveCacheMeta(ctx context.Context, cache *repo.CacheRepo, items []map[string]any) []map[string]any {
	if len(items) == 0 {
		return items
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		cp := cloneMap(item)
		enc, _ := cp["enableNodeCache"].(bool)
		if enc && repo.IsValidHTTPURL(strVal(cp, "url")) && !repo.IsManualNodeRecord(cp) {
			var updatedAt any
			var nodeCount any
			if cache != nil {
				key := repo.BuildSubscriptionNodeCacheKey(strVal(cp, "id"))
				if entry, found, err := cache.GetEntry(ctx, key); err == nil && found && entry != nil {
					var cached struct {
						UpdatedAt string `json:"updatedAt"`
						Nodes     []any  `json:"nodes"`
						NodeCount *int   `json:"nodeCount"`
					}
					if json.Unmarshal([]byte(entry.RawValue), &cached) == nil {
						if cached.UpdatedAt != "" {
							updatedAt = cached.UpdatedAt
						} else if entry.UpdatedAt != "" {
							updatedAt = entry.UpdatedAt
						}
						if cached.NodeCount != nil {
							nodeCount = *cached.NodeCount
						} else if cached.Nodes != nil {
							nodeCount = len(cached.Nodes)
						}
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
