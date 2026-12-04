package subscription

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	TemplateFreshTTL = 5 * time.Minute
	TemplateStaleTTL = 24 * time.Hour
	MaxTemplateBytes = 2 * 1024 * 1024
)

type cachedTemplatePayload struct {
	Content      string `json:"content"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	CachedAtMs   int64  `json:"cachedAtMs"`
}

// RemoteTemplateResult carries fetched remote template text and cache metadata.
type RemoteTemplateResult struct {
	Content     string
	CacheStatus string // HIT | MISS | REVALIDATED | STALE
	Warning     string
}

func buildTemplateCacheKey(rawURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawURL)))
	return "transform_template_" + hex.EncodeToString(sum[:16])
}

// FetchRemoteTemplateWithCache fetches a remote INI/YAML template with SSRF protection,
// conditional ETag/Last-Modified revalidation, and 24-hour stale fallback.
func FetchRemoteTemplateWithCache(
	ctx context.Context,
	cacheRepo *repo.CacheRepo,
	rawURL string,
	allowPrivateForTest bool,
	transport http.RoundTripper,
) (RemoteTemplateResult, error) {
	trimmedURL := strings.TrimSpace(rawURL)
	if trimmedURL == "" {
		return RemoteTemplateResult{}, fmt.Errorf("empty template URL")
	}

	var cached *cachedTemplatePayload
	cacheKey := buildTemplateCacheKey(trimmedURL)
	nowMs := time.Now().UnixMilli()
	if cacheRepo != nil {
		if entry, exists, _, err := cacheRepo.GetEntryAllowExpired(ctx, cacheKey); err == nil && exists && entry != nil {
			var parsed cachedTemplatePayload
			if json.Unmarshal([]byte(entry.RawValue), &parsed) == nil && parsed.Content != "" {
				if nowMs-parsed.CachedAtMs < TemplateStaleTTL.Milliseconds() {
					cached = &parsed
				}
			}
		}
	}

	if cached != nil && nowMs-cached.CachedAtMs < TemplateFreshTTL.Milliseconds() {
		return RemoteTemplateResult{
			Content:     cached.Content,
			CacheStatus: "HIT",
		}, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, trimmedURL, nil)
	if err != nil {
		if cached != nil {
			return RemoteTemplateResult{Content: cached.Content, CacheStatus: "STALE", Warning: err.Error()}, nil
		}
		return RemoteTemplateResult{}, err
	}
	req.Header.Set("Accept", "text/plain, text/yaml, application/x-yaml, */*")
	req.Header.Set("User-Agent", "MiHub-TemplateFetcher/1.0")
	if cached != nil {
		if cached.ETag != "" {
			req.Header.Set("If-None-Match", cached.ETag)
		}
		if cached.LastModified != "" {
			req.Header.Set("If-Modified-Since", cached.LastModified)
		}
	}

	resp, fetchErr := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             10 * time.Second,
		MaxRedirects:        3,
		AllowPrivateForTest: allowPrivateForTest,
		Transport:           transport,
	})
	if fetchErr != nil {
		if cached != nil {
			return RemoteTemplateResult{Content: cached.Content, CacheStatus: "STALE", Warning: fetchErr.Error()}, nil
		}
		return RemoteTemplateResult{}, fetchErr
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified && cached != nil {
		cached.CachedAtMs = nowMs
		if et := strings.TrimSpace(resp.Header.Get("ETag")); et != "" {
			cached.ETag = et
		}
		if lm := strings.TrimSpace(resp.Header.Get("Last-Modified")); lm != "" {
			cached.LastModified = lm
		}
		if cacheRepo != nil {
			_ = cacheRepo.PutJSON(ctx, cacheKey, cached, nil)
		}
		return RemoteTemplateResult{
			Content:     cached.Content,
			CacheStatus: "REVALIDATED",
		}, nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("remote template HTTP %d", resp.StatusCode)
		if cached != nil {
			return RemoteTemplateResult{Content: cached.Content, CacheStatus: "STALE", Warning: statusErr.Error()}, nil
		}
		return RemoteTemplateResult{}, statusErr
	}

	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, MaxTemplateBytes+1))
	if readErr != nil || len(bodyBytes) > MaxTemplateBytes {
		if readErr == nil {
			readErr = fmt.Errorf("remote template exceeds %d bytes", MaxTemplateBytes)
		}
		if cached != nil {
			return RemoteTemplateResult{Content: cached.Content, CacheStatus: "STALE", Warning: readErr.Error()}, nil
		}
		return RemoteTemplateResult{}, readErr
	}

	content := string(bodyBytes)
	if strings.TrimSpace(content) == "" {
		emptyErr := fmt.Errorf("remote template is empty")
		if cached != nil {
			return RemoteTemplateResult{Content: cached.Content, CacheStatus: "STALE", Warning: emptyErr.Error()}, nil
		}
		return RemoteTemplateResult{}, emptyErr
	}

	payload := cachedTemplatePayload{
		Content:      content,
		ETag:         strings.TrimSpace(resp.Header.Get("ETag")),
		LastModified: strings.TrimSpace(resp.Header.Get("Last-Modified")),
		CachedAtMs:   nowMs,
	}
	if cacheRepo != nil {
		_ = cacheRepo.PutJSON(ctx, cacheKey, payload, nil)
	}
	return RemoteTemplateResult{
		Content:     content,
		CacheStatus: "MISS",
	}, nil
}
