package releaseutil

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultMaxGetBytes      int64 = 4 << 20
	DefaultMaxDownloadBytes int64 = 256 << 20
)

var (
	singboxReleaseRe  = regexp.MustCompile(`https://github\.com/SagerNet/sing-box/releases/download/[^"]+linux-(amd64|arm64)\.tar\.gz`)
	singboxExcludeRe  = regexp.MustCompile(`fips|musl|legacy|with-lwip`)
	releaseRedirectRe = regexp.MustCompile(`/releases/tag/([^/?#]+)`)
)

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func defaultClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return http.DefaultClient
}

// GetBytes performs an HTTP GET with retry backoff respecting ctx cancellation and reads up to maxBytes.
func GetBytes(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, retries int, maxBytes int64) ([]byte, error) {
	client = defaultClient(client)
	if retries < 1 {
		retries = 1
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxGetBytes
	}

	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt > 0 {
			if err := sleepContext(ctx, time.Duration(attempt)*time.Second); err != nil {
				return nil, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		_ = resp.Body.Close()
		if int64(len(body)) > maxBytes {
			lastErr = fmt.Errorf("response exceeds max allowed size (%d bytes)", maxBytes)
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && readErr == nil {
			return body, nil
		}
		if readErr != nil {
			lastErr = readErr
		} else {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
		}
	}
	return nil, lastErr
}

// DownloadFile downloads rawURL to destPath (mode 0600) with retry backoff respecting ctx cancellation and maxBytes limit.
func DownloadFile(ctx context.Context, client *http.Client, rawURL, destPath string, headers map[string]string, retries int, maxBytes int64) error {
	client = defaultClient(client)
	if retries < 1 {
		retries = 1
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxDownloadBytes
	}

	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt > 0 {
			if err := sleepContext(ctx, time.Duration(attempt)*time.Second); err != nil {
				return err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			_ = resp.Body.Close()
			return err
		}
		_, copyErr := copyWithLimit(f, resp.Body, maxBytes)
		closeErr := f.Close()
		_ = resp.Body.Close()
		if copyErr != nil {
			_ = os.Remove(destPath)
			lastErr = copyErr
			continue
		}
		if closeErr != nil {
			_ = os.Remove(destPath)
			lastErr = closeErr
			continue
		}
		return nil
	}
	return lastErr
}

// ResolveRedirectTag issues a HEAD request to targetURL and parses `/releases/tag/<tag>` from the final redirect URL.
func ResolveRedirectTag(ctx context.Context, client *http.Client, targetURL, userAgent string) string {
	client = defaultClient(client)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, targetURL, nil)
	if err != nil {
		return ""
	}
	if strings.TrimSpace(userAgent) != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		if m := releaseRedirectRe.FindStringSubmatch(resp.Request.URL.Path); len(m) == 2 {
			return m[1]
		}
	}
	return ""
}

// ResolveLatestSingboxLinuxTarURL resolves the latest non-musl Linux sing-box tar.gz URL via GitHub API (direct/proxied) or redirect tag fallback.
func ResolveLatestSingboxLinuxTarURL(ctx context.Context, client *http.Client, arch, proxyPrefix, userAgent string) (string, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", RepoSingBox)
	candidates := []string{apiURL}
	if proxied := ApplyGitHubProxyPrefix(apiURL, proxyPrefix); proxied != apiURL {
		candidates = append(candidates, proxied)
	}
	headers := map[string]string{
		"Accept": "application/vnd.github+json",
	}
	if strings.TrimSpace(userAgent) != "" {
		headers["User-Agent"] = userAgent
	}

	for _, candidate := range candidates {
		body, err := GetBytes(ctx, client, candidate, headers, 1, DefaultMaxGetBytes)
		if err != nil {
			continue
		}
		for _, m := range singboxReleaseRe.FindAllStringSubmatch(string(body), -1) {
			if len(m) >= 2 && m[1] == arch && !singboxExcludeRe.MatchString(m[0]) {
				return m[0], nil
			}
		}
	}

	latestURL := ApplyGitHubProxyPrefix(fmt.Sprintf("https://github.com/%s/releases/latest", RepoSingBox), proxyPrefix)
	if tag := ResolveRedirectTag(ctx, client, latestURL, userAgent); tag != "" {
		ver := NormalizeVersion(tag)
		return fmt.Sprintf("https://github.com/%s/releases/download/%s/sing-box-%s-linux-%s.tar.gz", RepoSingBox, tag, ver, arch), nil
	}
	return "", fmt.Errorf("未能解析 sing-box linux-%s.tar.gz 下载地址", arch)
}
