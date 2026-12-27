package releaseutil

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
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

var (
	defaultGetHTTPClient      = &http.Client{Timeout: 30 * time.Second}
	defaultDownloadHTTPClient = &http.Client{Timeout: 5 * time.Minute}
)

func defaultClient(c *http.Client, fallback *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return fallback
}

func isNonRetryableHTTPStatus(status int) bool {
	return status >= http.StatusBadRequest &&
		status < http.StatusInternalServerError &&
		status != http.StatusRequestTimeout &&
		status != http.StatusTooManyRequests
}

// GetBytes performs an HTTP GET with retry backoff respecting ctx cancellation and reads up to maxBytes.
func GetBytes(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, retries int, maxBytes int64) ([]byte, error) {
	client = defaultClient(client, defaultGetHTTPClient)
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
			return nil, fmt.Errorf("response exceeds max allowed size (%d bytes)", maxBytes)
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && readErr == nil {
			return body, nil
		}
		if readErr != nil {
			lastErr = readErr
		} else {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			if isNonRetryableHTTPStatus(resp.StatusCode) {
				return nil, lastErr
			}
		}
	}
	return nil, lastErr
}

// DownloadFile downloads rawURL to destPath (mode 0600) with retry backoff respecting ctx cancellation and maxBytes limit.
func DownloadFile(ctx context.Context, client *http.Client, rawURL, destPath string, headers map[string]string, retries int, maxBytes int64) error {
	client = defaultClient(client, defaultDownloadHTTPClient)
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
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			if isNonRetryableHTTPStatus(resp.StatusCode) {
				return lastErr
			}
			continue
		}
		destDir := filepath.Dir(destPath)
		tmpFile, err := os.CreateTemp(destDir, ".download-*.tmp")
		if err != nil {
			_ = resp.Body.Close()
			return err
		}
		tmpPath := tmpFile.Name()
		cleanupTmp := func() {
			_ = os.Remove(tmpPath)
		}
		_, copyErr := copyWithLimit(tmpFile, resp.Body, maxBytes)
		_ = resp.Body.Close()
		var syncErr, closeErr, chmodErr error
		if copyErr == nil {
			syncErr = tmpFile.Sync()
		}
		closeErr = tmpFile.Close()
		if copyErr == nil && syncErr == nil && closeErr == nil {
			chmodErr = os.Chmod(tmpPath, 0o600)
		}
		if copyErr != nil {
			cleanupTmp()
			if strings.Contains(copyErr.Error(), "exceeds max allowed size") {
				return copyErr
			}
			lastErr = copyErr
			continue
		}
		if syncErr != nil {
			cleanupTmp()
			lastErr = syncErr
			continue
		}
		if closeErr != nil {
			cleanupTmp()
			lastErr = closeErr
			continue
		}
		if chmodErr != nil {
			cleanupTmp()
			lastErr = chmodErr
			continue
		}
		if err := os.Rename(tmpPath, destPath); err != nil {
			cleanupTmp()
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

// ResolveRedirectTag issues a HEAD request to targetURL and parses `/releases/tag/<tag>` from the final redirect URL.
func ResolveRedirectTag(ctx context.Context, client *http.Client, targetURL, userAgent string) string {
	client = defaultClient(client, defaultGetHTTPClient)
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

func resolveSingboxReleaseFromAPIs(ctx context.Context, client *http.Client, baseAPIURLs []string, suffix, proxyPrefix, userAgent string) (assetName, downloadURL, sha256Hex string, err error) {
	var lastErr error
	for _, baseURL := range baseAPIURLs {
		candidates := []string{baseURL}
		if proxied := ApplyGitHubProxyPrefix(baseURL, proxyPrefix); proxied != baseURL {
			candidates = append(candidates, proxied)
		}
		for _, candidate := range candidates {
			if ctx.Err() != nil {
				return "", "", "", ctx.Err()
			}
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, candidate, nil)
			if reqErr != nil {
				lastErr = reqErr
				continue
			}
			req.Header.Set("Accept", "application/vnd.github+json")
			if strings.TrimSpace(userAgent) != "" {
				req.Header.Set("User-Agent", userAgent)
			}
			rel, fetchErr := FetchGitHubRelease(ctx, client, req)
			if fetchErr != nil {
				lastErr = fetchErr
				continue
			}
			if name, dlURL, sha, ok := SelectSingboxReleaseAsset(rel, suffix); ok {
				return name, dlURL, sha, nil
			}
			lastErr = fmt.Errorf("未找到匹配的 sing-box 资源 (%s, tag=%s)", suffix, strings.TrimSpace(rel.TagName))
		}
	}
	if lastErr != nil {
		return "", "", "", fmt.Errorf("未能解析 sing-box %s 下载信息: %w", suffix, lastErr)
	}
	return "", "", "", fmt.Errorf("未能解析 sing-box %s 下载信息", suffix)
}

// ResolveLatestSingboxLinuxTar resolves the latest non-musl Linux sing-box tar.gz asset, download URL, and SHA-256 digest via GitHub Releases API.
func ResolveLatestSingboxLinuxTar(ctx context.Context, client *http.Client, arch, proxyPrefix, userAgent string) (assetName, downloadURL, sha256Hex string, err error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", RepoSingBox)
	return resolveSingboxReleaseFromAPIs(ctx, client, []string{apiURL}, "linux-"+arch+".tar.gz", proxyPrefix, userAgent)
}

// ResolveSingboxReleaseByTag resolves a specific sing-box release tag asset, download URL, SHA-256 digest, and zip flag via GitHub Releases API.
func ResolveSingboxReleaseByTag(ctx context.Context, client *http.Client, version, goos, goarch, proxyPrefix, userAgent string) (assetName, downloadURL, sha256Hex string, isZip bool, err error) {
	suffix, isZip, err := SingboxAssetSuffix(goos, goarch, SingboxAssetOptions{})
	if err != nil {
		return "", "", "", false, err
	}
	tag := "v" + NormalizeVersion(version)
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/tags/%s", RepoSingBox, tag)
	assetName, downloadURL, sha256Hex, err = resolveSingboxReleaseFromAPIs(ctx, client, []string{apiURL}, suffix, proxyPrefix, userAgent)
	if err != nil {
		return "", "", "", false, err
	}
	return assetName, downloadURL, sha256Hex, isZip, nil
}

// GitHubReleaseAsset describes one downloadable asset from a GitHub Release API payload.
type GitHubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest,omitempty"`
}

// GitHubRelease represents the subset of GitHub Release API metadata needed for binary downloads.
type GitHubRelease struct {
	TagName string               `json:"tag_name"`
	Assets  []GitHubReleaseAsset `json:"assets"`
}

// ParseGitHubAssetDigest extracts a lowercase 64-char SHA-256 hex digest from GitHub's "sha256:<hex>" asset digest field.
func ParseGitHubAssetDigest(digest string) string {
	trimmed := strings.TrimSpace(digest)
	if !strings.HasPrefix(strings.ToLower(trimmed), "sha256:") {
		return ""
	}
	hexPart := strings.ToLower(strings.TrimSpace(trimmed[len("sha256:"):]))
	if !IsValidSHA256Hex(hexPart) {
		return ""
	}
	return hexPart
}

// FetchGitHubRelease executes a prepared GitHub Release API request and decodes its JSON payload.
func FetchGitHubRelease(ctx context.Context, client *http.Client, req *http.Request) (*GitHubRelease, error) {
	if req == nil {
		return nil, fmt.Errorf("nil release request")
	}
	client = defaultClient(client, defaultGetHTTPClient)
	resp, err := client.Do(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var rel GitHubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, DefaultMaxGetBytes)).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

// SelectSingboxReleaseAsset selects the preferred non-musl/non-legacy sing-box asset matching suffix.
func SelectSingboxReleaseAsset(rel *GitHubRelease, suffix string) (assetName, downloadURL, sha256Hex string, ok bool) {
	if rel == nil {
		return "", "", "", false
	}
	tagName := strings.TrimSpace(rel.TagName)
	verNoV := strings.TrimPrefix(tagName, "v")
	exactName := ""
	if verNoV != "" {
		exactName = "sing-box-" + verNoV + "-" + suffix
	}
	for _, a := range rel.Assets {
		if exactName != "" && a.Name == exactName && a.BrowserDownloadURL != "" {
			return a.Name, a.BrowserDownloadURL, ParseGitHubAssetDigest(a.Digest), true
		}
	}
	for _, a := range rel.Assets {
		lowerName := strings.ToLower(a.Name)
		if strings.HasSuffix(lowerName, "-"+suffix) &&
			!strings.Contains(lowerName, "musl") &&
			!strings.Contains(lowerName, "legacy") &&
			!strings.Contains(lowerName, "fips") &&
			a.BrowserDownloadURL != "" {
			return a.Name, a.BrowserDownloadURL, ParseGitHubAssetDigest(a.Digest), true
		}
	}
	return "", "", "", false
}

// SelectXrayReleaseAssets resolves the Xray zip asset URL, optional .dgst URL, and optional GitHub SHA-256 digest.
func SelectXrayReleaseAssets(rel *GitHubRelease, assetName string) (downloadURL, dgstURL, sha256Hex string) {
	if rel == nil {
		return "", "", ""
	}
	for _, a := range rel.Assets {
		if a.Name == assetName && a.BrowserDownloadURL != "" {
			downloadURL = a.BrowserDownloadURL
			sha256Hex = ParseGitHubAssetDigest(a.Digest)
		} else if a.Name == assetName+".dgst" && a.BrowserDownloadURL != "" {
			dgstURL = a.BrowserDownloadURL
		}
	}
	if downloadURL != "" && dgstURL == "" {
		dgstURL = downloadURL + ".dgst"
	}
	return downloadURL, dgstURL, sha256Hex
}

// DownloadRequestToTemp executes req and streams the response body into a temporary file capped at maxBytes.
func DownloadRequestToTemp(ctx context.Context, client *http.Client, req *http.Request, tempPattern string, maxBytes int64) (string, int64, error) {
	if req == nil {
		return "", 0, fmt.Errorf("nil download request")
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxDownloadBytes
	}
	client = defaultClient(client, defaultDownloadHTTPClient)
	resp, err := client.Do(req.WithContext(ctx))
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", 0, fmt.Errorf("HTTP %d from %s", resp.StatusCode, req.URL.String())
	}
	tmp, err := os.CreateTemp("", tempPattern)
	if err != nil {
		return "", 0, err
	}
	tmpPath := tmp.Name()
	size, copyErr := copyWithLimit(tmp, resp.Body, maxBytes)
	closeErr := tmp.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", size, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", size, closeErr
	}
	return tmpPath, size, nil
}
