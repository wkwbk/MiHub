package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

const (
	maxGHCacheBytes   int64 = 512 * 1024 * 1024
	maxGHAssetBytes   int64 = 256 * 1024 * 1024
	mutableGHCacheTTL       = 1 * time.Hour
)

type ghProxyCacheFill struct {
	cacheFile   string
	statusCode  int
	contentType string
	errBody     []byte
}

type ghProxyCache struct {
	dir           string
	maxAssetBytes int64
	mutableTTL    time.Duration
	flights       netutil.Singleflight[ghProxyCacheFill]
}

func (c *ghProxyCache) effectiveMaxAssetBytes() int64 {
	if c != nil && c.maxAssetBytes > 0 {
		return c.maxAssetBytes
	}
	return maxGHAssetBytes
}

func (c *ghProxyCache) effectiveMutableTTL() time.Duration {
	if c != nil && c.mutableTTL > 0 {
		return c.mutableTTL
	}
	return mutableGHCacheTTL
}

func (c *ghProxyCache) openCachedAsset(cacheFile string, mutable bool) (*os.File, os.FileInfo, bool) {
	f, err := os.Open(cacheFile)
	if err != nil {
		return nil, nil, false
	}
	fi, stErr := f.Stat()
	if stErr != nil || fi.Size() <= 0 {
		_ = f.Close()
		return nil, nil, false
	}
	if mutable && time.Since(fi.ModTime()) >= c.effectiveMutableTTL() {
		_ = f.Close()
		return nil, nil, false
	}
	return f, fi, true
}

func isMutableGitHubAssetURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	return strings.Contains(strings.ToLower(u.Path), "/releases/latest/")
}

func hasPathTraversal(u *url.URL) bool {
	if u == nil {
		return true
	}
	lowerRaw := strings.ToLower(u.RawPath)
	if strings.Contains(lowerRaw, "%2e%2e") || strings.Contains(lowerRaw, "..") || strings.Contains(u.Path, "\\") {
		return true
	}
	for _, seg := range strings.Split(u.Path, "/") {
		if seg == ".." || seg == "." {
			return true
		}
	}
	return false
}

// IsAllowedGitHubProxyURL restricts Master's GitHub cache relay exclusively to official
// release/metadata URLs of Xray, sing-box, v2ray-rules-dat, and the configured MiHub repo.
func IsAllowedGitHubProxyURL(rawURL, customRepo string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || hasPathTraversal(u) {
		return false
	}
	host := strings.ToLower(u.Hostname())
	cleanRepo := strings.Trim(strings.TrimSpace(customRepo), "/")
	if cleanRepo == "" {
		cleanRepo = releaseutil.RepoMiHub
	}
	allowedRepos := []string{
		releaseutil.RepoXray,
		releaseutil.RepoSingBox,
		releaseutil.RepoV2RayRulesDat,
		cleanRepo,
	}

	pathLower := strings.ToLower(u.Path)
	switch host {
	case "github.com":
		for _, repo := range allowedRepos {
			if strings.HasPrefix(pathLower, "/"+strings.ToLower(repo)+"/releases/") {
				return true
			}
		}
		return false
	case "api.github.com":
		for _, repo := range allowedRepos {
			if strings.HasPrefix(pathLower, "/repos/"+strings.ToLower(repo)+"/releases") {
				return true
			}
		}
		return false
	case "objects.githubusercontent.com", "release-assets.githubusercontent.com":
		// Redirect targets used by GitHub Release downloads
		return strings.HasPrefix(pathLower, "/github-production-release-asset") || strings.Contains(pathLower, "/releases/") || host == "release-assets.githubusercontent.com"
	default:
		return false
	}
}

func (s *MasterServer) handleWorkerGitHubProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	target := strings.TrimPrefix(r.URL.Path, "/api/v1/worker/gh-proxy/")
	if target == "" {
		target = r.URL.Query().Get("url")
	}
	if r.URL.RawQuery != "" && strings.Contains(target, "://") && !strings.Contains(target, "?") && r.URL.Query().Get("url") == "" {
		target = target + "?" + r.URL.RawQuery
	}
	// Go net/http ServeMux cleans double slashes in URL.Path (`https://` -> `https:/`), restore cleanly
	target = strings.Replace(target, "https:/github.com/", "https://github.com/", 1)
	target = strings.Replace(target, "https:/api.github.com/", "https://api.github.com/", 1)
	target = strings.TrimSpace(target)

	s.mu.RLock()
	repoSlug := s.repoSlug
	s.mu.RUnlock()

	if !IsAllowedGitHubProxyURL(target, repoSlug) {
		writeError(w, http.StatusForbidden, "target URL is not in Master GitHub proxy allowlist")
		return
	}

	u, _ := url.Parse(target)
	isMetadataAPI := strings.EqualFold(u.Hostname(), "api.github.com")
	isMutableAsset := isMutableGitHubAssetURL(u)
	maxAsset := s.ghProxy.effectiveMaxAssetBytes()
	cacheKey := sha256Hex(target)
	cacheable := !isMetadataAPI && r.Method == http.MethodGet && s.ghProxy.dir != ""

	if cacheable {
		cacheFile := filepath.Join(s.ghProxy.dir, cacheKey)
		if f, fi, ok := s.ghProxy.openCachedAsset(cacheFile, isMutableAsset); ok {
			defer f.Close()
			logging.L(r.Context(), "system").DebugContext(r.Context(), "gh-proxy cache hit", "op", "gh_proxy.cache_hit", "file", filepath.Base(u.Path), "size_bytes", fi.Size())
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("X-MiHub-Cache", "HIT")
			http.ServeContent(w, r, filepath.Base(u.Path), fi.ModTime(), f)
			return
		}
	}

	buildUpstreamReq := func(reqCtx context.Context) (*http.Request, error) {
		upReq, reqErr := http.NewRequestWithContext(reqCtx, r.Method, target, nil)
		if reqErr != nil {
			return nil, reqErr
		}
		upReq.Header.Set("User-Agent", "mihub-master-agent")
		if accept := r.Header.Get("Accept"); accept != "" {
			upReq.Header.Set("Accept", accept)
		}
		if isMetadataAPI {
			if tok := s.resolveGitHubToken(); tok != "" {
				upReq.Header.Set("Authorization", "Bearer "+tok)
			}
		}
		return upReq, nil
	}

	fetchOpts := s.getOutboundPolicy().ApplyToFetch(netutil.FetchOptions{
		Timeout: 90 * time.Second,
		Validator: func(raw string) (*url.URL, error) {
			if !IsAllowedGitHubProxyURL(raw, repoSlug) {
				return nil, fmt.Errorf("redirect URL is not in Master GitHub proxy allowlist")
			}
			return netutil.ValidatePublicNetworkURL(raw)
		},
	})

	if cacheable {
		cacheFile := filepath.Join(s.ghProxy.dir, cacheKey)
		fillRes, shared, err := s.ghProxy.flights.Do(r.Context(), cacheKey, 95*time.Second, func(flightCtx context.Context) (ghProxyCacheFill, error) {
			if f, _, ok := s.ghProxy.openCachedAsset(cacheFile, isMutableAsset); ok {
				_ = f.Close()
				return ghProxyCacheFill{
					cacheFile:   cacheFile,
					statusCode:  http.StatusOK,
					contentType: "application/octet-stream",
				}, nil
			}
			upReq, reqErr := buildUpstreamReq(flightCtx)
			if reqErr != nil {
				return ghProxyCacheFill{statusCode: http.StatusBadRequest}, reqErr
			}
			upResp, fetchErr := netutil.SafeFetch(flightCtx, upReq, fetchOpts)
			if fetchErr != nil {
				return ghProxyCacheFill{statusCode: http.StatusBadGateway}, fetchErr
			}
			defer upResp.Body.Close()

			ct := upResp.Header.Get("Content-Type")
			if upResp.StatusCode < 200 || upResp.StatusCode >= 300 {
				errBody, _ := io.ReadAll(io.LimitReader(upResp.Body, 1<<20))
				return ghProxyCacheFill{
					statusCode:  upResp.StatusCode,
					contentType: ct,
					errBody:     errBody,
				}, nil
			}
			if upResp.ContentLength > maxAsset {
				return ghProxyCacheFill{statusCode: http.StatusBadGateway}, fmt.Errorf("upstream github asset exceeds max size (%d > %d)", upResp.ContentLength, maxAsset)
			}
			if mkErr := os.MkdirAll(s.ghProxy.dir, 0o755); mkErr != nil {
				return ghProxyCacheFill{statusCode: http.StatusBadGateway}, mkErr
			}
			fOut, tmpErr := os.CreateTemp(s.ghProxy.dir, cacheKey+"-*.tmp")
			if tmpErr != nil {
				return ghProxyCacheFill{statusCode: http.StatusBadGateway}, tmpErr
			}
			tmpFile := fOut.Name()

			written, copyErr := io.Copy(fOut, io.LimitReader(upResp.Body, maxAsset+1))
			if copyErr != nil || written <= 0 || written > maxAsset {
				_ = fOut.Close()
				_ = os.Remove(tmpFile)
				if written > maxAsset {
					return ghProxyCacheFill{statusCode: http.StatusBadGateway}, fmt.Errorf("upstream github asset exceeds max size (%d)", maxAsset)
				}
				if copyErr == nil {
					copyErr = fmt.Errorf("upstream github asset empty")
				}
				return ghProxyCacheFill{statusCode: http.StatusBadGateway}, copyErr
			}
			if syncErr := fOut.Sync(); syncErr != nil {
				_ = fOut.Close()
				_ = os.Remove(tmpFile)
				return ghProxyCacheFill{statusCode: http.StatusBadGateway}, syncErr
			}
			if closeErr := fOut.Close(); closeErr != nil {
				_ = os.Remove(tmpFile)
				return ghProxyCacheFill{statusCode: http.StatusBadGateway}, closeErr
			}
			_ = os.Chmod(tmpFile, 0o644)
			if renameErr := os.Rename(tmpFile, cacheFile); renameErr != nil {
				_ = os.Remove(tmpFile)
				return ghProxyCacheFill{statusCode: http.StatusBadGateway}, renameErr
			}
			pruneDirBudget(s.ghProxy.dir, maxGHCacheBytes)
			return ghProxyCacheFill{
				cacheFile:   cacheFile,
				statusCode:  upResp.StatusCode,
				contentType: ct,
			}, nil
		})
		if err != nil {
			status := fillRes.statusCode
			if status == 0 {
				status = http.StatusBadGateway
			}
			msg := "upstream github fetch failed"
			if status == http.StatusBadRequest {
				msg = "invalid proxy target URL"
			}
			writeError(w, status, msg)
			return
		}
		if fillRes.cacheFile == "" {
			if fillRes.contentType != "" {
				w.Header().Set("Content-Type", fillRes.contentType)
			}
			w.Header().Set("X-MiHub-Cache", "BYPASS")
			w.WriteHeader(fillRes.statusCode)
			_, _ = w.Write(fillRes.errBody)
			return
		}
		f, openErr := os.Open(fillRes.cacheFile)
		if openErr != nil {
			writeError(w, http.StatusBadGateway, "failed to open cached github asset")
			return
		}
		defer f.Close()
		fi, stErr := f.Stat()
		if stErr != nil || fi.Size() <= 0 {
			writeError(w, http.StatusBadGateway, "cached github asset unavailable")
			return
		}
		if fillRes.contentType != "" {
			w.Header().Set("Content-Type", fillRes.contentType)
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
		}
		if shared {
			w.Header().Set("X-MiHub-Cache", "HIT")
		} else {
			w.Header().Set("X-MiHub-Cache", "MISS")
		}
		http.ServeContent(w, r, filepath.Base(u.Path), fi.ModTime(), f)
		return
	}

	upReq, err := buildUpstreamReq(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid proxy target URL")
		return
	}
	upResp, err := netutil.SafeFetch(r.Context(), upReq, fetchOpts)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream github fetch failed")
		return
	}
	defer upResp.Body.Close()

	if upResp.ContentLength > maxAsset {
		writeError(w, http.StatusBadGateway, "upstream github asset exceeds max size")
		return
	}
	limitedBody := io.LimitReader(upResp.Body, maxAsset+1)
	if ct := upResp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-MiHub-Cache", "BYPASS")
	w.WriteHeader(upResp.StatusCode)
	_, _ = io.Copy(w, limitedBody)
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func pruneDirBudget(dir string, maxBytes int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fileEntry struct {
		path string
		size int64
		mod  time.Time
	}
	var total int64
	var files []fileEntry
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, fileEntry{
			path: filepath.Join(dir, e.Name()),
			size: info.Size(),
			mod:  info.ModTime(),
		})
	}
	if total <= maxBytes {
		return
	}
	slices.SortFunc(files, func(a, b fileEntry) int { return a.mod.Compare(b.mod) })
	for _, f := range files {
		if total <= maxBytes {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}
