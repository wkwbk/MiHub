package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maxGHCacheBytes int64 = 512 * 1024 * 1024

// IsAllowedGitHubProxyURL restricts Master's GitHub cache relay exclusively to official
// release/metadata URLs of Xray, sing-box, v2ray-rules-dat, and the configured MiSub repo.
func IsAllowedGitHubProxyURL(rawURL, customRepo string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	cleanRepo := strings.Trim(strings.TrimSpace(customRepo), "/")
	if cleanRepo == "" {
		cleanRepo = "wkwbk/MiSub-Go"
	}
	allowedRepos := []string{
		"XTLS/Xray-core",
		"SagerNet/sing-box",
		"Loyalsoldier/v2ray-rules-dat",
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

	if !IsAllowedGitHubProxyURL(target, s.repoSlug) {
		writeError(w, http.StatusForbidden, "target URL is not in Master GitHub proxy allowlist")
		return
	}

	u, _ := url.Parse(target)
	isMetadataAPI := strings.EqualFold(u.Hostname(), "api.github.com")
	if !isMetadataAPI && r.Method == http.MethodGet {
		cacheFile := filepath.Join(s.ghCacheDir, sha256Hex(target))
		if f, err := os.Open(cacheFile); err == nil {
			defer f.Close()
			if fi, stErr := f.Stat(); stErr == nil && fi.Size() > 0 {
				log.Printf("[master] gh-proxy cache hit: %s (%d bytes)", filepath.Base(u.Path), fi.Size())
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("X-MiSub-Cache", "HIT")
				http.ServeContent(w, r, filepath.Base(u.Path), fi.ModTime(), f)
				return
			}
		}
	}

	client := &http.Client{Timeout: 90 * time.Second}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	upReq.Header.Set("User-Agent", "misub-master-agent")
	if accept := r.Header.Get("Accept"); accept != "" {
		upReq.Header.Set("Accept", accept)
	}
	upResp, err := client.Do(upReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream github fetch failed: "+err.Error())
		return
	}
	defer upResp.Body.Close()

	if ct := upResp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if upResp.StatusCode < 200 || upResp.StatusCode >= 300 || isMetadataAPI || r.Method != http.MethodGet || s.ghCacheDir == "" {
		w.Header().Set("X-MiSub-Cache", "BYPASS")
		w.WriteHeader(upResp.StatusCode)
		_, _ = io.Copy(w, upResp.Body)
		return
	}

	if err := os.MkdirAll(s.ghCacheDir, 0o755); err != nil {
		w.WriteHeader(upResp.StatusCode)
		_, _ = io.Copy(w, upResp.Body)
		return
	}

	cacheFile := filepath.Join(s.ghCacheDir, sha256Hex(target))
	tmpFile := cacheFile + ".tmp"
	fOut, err := os.OpenFile(tmpFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		w.WriteHeader(upResp.StatusCode)
		_, _ = io.Copy(w, upResp.Body)
		return
	}

	w.Header().Set("X-MiSub-Cache", "MISS")
	w.WriteHeader(upResp.StatusCode)
	written, copyErr := io.Copy(io.MultiWriter(w, fOut), upResp.Body)
	closeErr := fOut.Close()
	if copyErr == nil && closeErr == nil && written > 0 {
		_ = os.Rename(tmpFile, cacheFile)
		pruneDirBudget(s.ghCacheDir, maxGHCacheBytes)
	} else {
		_ = os.Remove(tmpFile)
	}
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
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files {
		if total <= maxBytes {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}
