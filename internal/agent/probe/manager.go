package probe

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	releaseCacheTTL    = 15 * time.Minute
	maxCoreArchiveLen  = 256 << 20
	maxDisplayReleases = 10
)

var safeVersionRe = regexp.MustCompile(`^[a-zA-Z0-9._+-]{1,64}$`)

// CoreManagerConfig persists active core versions in <dataDir>/bin/cores.json.
type CoreManagerConfig struct {
	Active map[string]string `json:"active,omitempty"`
}

// RemoteRelease describes a GitHub release entry for sing-box or xray.
type RemoteRelease struct {
	Tag         string `json:"tag"`
	Name        string `json:"name,omitempty"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"publishedAt,omitempty"`
	Installed   bool   `json:"installed"`
}

// EngineStatus describes the current state of one probe engine.
type EngineStatus struct {
	Engine            string   `json:"engine"`
	Repo              string   `json:"repo"`
	Detected          CoreInfo `json:"detected"`
	ActiveVersion     string   `json:"activeVersion,omitempty"`
	InstalledVersions []string `json:"installedVersions"`
}

// CoresStatusResponse is returned by GET /api/v1/probe/cores.
type CoresStatusResponse struct {
	Engines        map[string]EngineStatus `json:"engines"`
	GitHubProxy    string                  `json:"githubProxy,omitempty"`
	HasGitHubToken bool                    `json:"hasGithubToken"`
	EnvGitHubToken bool                    `json:"envGithubToken"`
}

type cachedReleaseList struct {
	FetchedAt time.Time
	Releases  []RemoteRelease
}

// CoreManager handles multi-version installation, switching, and release discovery for sing-box and xray.
type CoreManager struct {
	dataDir      string
	mu           sync.RWMutex
	explicitBins map[string]string
	installLocks map[string]*sync.Mutex
	releaseCache map[string]cachedReleaseList
	apiBaseURL           string
	githubWebURL         string
	httpClient           *http.Client
	githubConfigProvider func() (token, proxy string)
}

// NewCoreManager creates a CoreManager rooted at dataDir.
func NewCoreManager(dataDir, explicitSingbox, explicitXray string) *CoreManager {
	return &CoreManager{
		dataDir: strings.TrimSpace(dataDir),
		explicitBins: map[string]string{
			EngineSingBox: strings.TrimSpace(explicitSingbox),
			EngineXray:    strings.TrimSpace(explicitXray),
		},
		installLocks: make(map[string]*sync.Mutex),
		releaseCache: make(map[string]cachedReleaseList),
		apiBaseURL:   "https://api.github.com",
		githubWebURL: "https://github.com",
		httpClient:   &http.Client{Timeout: 90 * time.Second},
	}
}

// SetExplicitBin updates the CLI/env explicit binary override for an engine.
func (m *CoreManager) SetExplicitBin(engine, binPath string) {
	eng := normalizeEngineName(engine)
	if eng == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.explicitBins[eng] = strings.TrimSpace(binPath)
}

func (m *CoreManager) configPath() string {
	if m.dataDir == "" {
		return ""
	}
	return filepath.Join(m.dataDir, "bin", "cores.json")
}

func readActiveVersionFromDisk(dataDir, engine string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(strings.TrimSpace(dataDir), "bin", "cores.json"))
	if err != nil {
		return ""
	}
	var cfg CoreManagerConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Active[engine])
}

func (m *CoreManager) loadConfigLocked() CoreManagerConfig {
	cfg := CoreManagerConfig{
		Active: make(map[string]string),
	}
	p := m.configPath()
	if p == "" {
		return cfg
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	if cfg.Active == nil {
		cfg.Active = make(map[string]string)
	}
	return cfg
}

func (m *CoreManager) saveConfigLocked(cfg CoreManagerConfig) error {
	p := m.configPath()
	if p == "" {
		return fmt.Errorf("dataDir is not configured")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// SetGitHubConfigProvider registers a callback that returns the global GitHub token and proxy prefix.
func (m *CoreManager) SetGitHubConfigProvider(fn func() (token, proxy string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.githubConfigProvider = fn
}

func (m *CoreManager) resolveGitHubConfig() (savedToken, effectiveToken, proxy string) {
	m.mu.RLock()
	provider := m.githubConfigProvider
	m.mu.RUnlock()
	if provider != nil {
		tok, p := provider()
		savedToken = strings.TrimSpace(tok)
		proxy = strings.TrimSpace(p)
	}
	effectiveToken = savedToken
	if effectiveToken == "" {
		effectiveToken = strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	}
	return savedToken, effectiveToken, proxy
}

func isSafeVersionName(v string) bool {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" || strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, "/\\") {
		return false
	}
	return safeVersionRe.MatchString(trimmed)
}

func engineRepo(engine string) string {
	switch engine {
	case EngineSingBox:
		return "SagerNet/sing-box"
	case EngineXray:
		return "XTLS/Xray-core"
	default:
		return ""
	}
}

func (m *CoreManager) listInstalledVersionsLocked(engine string) []string {
	if m.dataDir == "" {
		return []string{}
	}
	baseDir := filepath.Join(m.dataDir, "bin", engine)
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return []string{}
	}
	binName := engineBinaryName(engine)
	versions := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !isSafeVersionName(entry.Name()) {
			continue
		}
		if isExistingRegularFile(filepath.Join(baseDir, entry.Name(), binName)) {
			versions = append(versions, entry.Name())
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		return versions[i] > versions[j]
	})
	return versions
}

// DetectEngine resolves the effective binary for a single engine.
func (m *CoreManager) DetectEngine(engine string) CoreInfo {
	eng := normalizeEngineName(engine)
	if eng == "" {
		return CoreInfo{}
	}
	m.mu.RLock()
	cfg := m.loadConfigLocked()
	explicitSingbox := m.explicitBins[EngineSingBox]
	explicitXray := m.explicitBins[EngineXray]
	m.mu.RUnlock()

	return DetectEngineWithOptions(eng, DetectOptions{
		ExplicitBin:     explicitSingbox,
		ExplicitXrayBin: explicitXray,
		DataDir:         m.dataDir,
		ActiveVersion:   cfg.Active[eng],
	})
}

// Status returns current status for sing-box and xray without exposing the raw GitHub token.
func (m *CoreManager) Status() CoresStatusResponse {
	m.mu.RLock()
	cfg := m.loadConfigLocked()
	explicitSingbox := m.explicitBins[EngineSingBox]
	explicitXray := m.explicitBins[EngineXray]
	m.mu.RUnlock()

	engines := make(map[string]EngineStatus, 2)
	for _, eng := range []string{EngineSingBox, EngineXray} {
		detected := DetectEngineWithOptions(eng, DetectOptions{
			ExplicitBin:     explicitSingbox,
			ExplicitXrayBin: explicitXray,
			DataDir:         m.dataDir,
			ActiveVersion:   cfg.Active[eng],
		})
		if detected.Path != "" && detected.Version == "" {
			detected.Version = readBinaryVersion(detected.Path, eng)
		}
		m.mu.RLock()
		installed := m.listInstalledVersionsLocked(eng)
		m.mu.RUnlock()
		engines[eng] = EngineStatus{
			Engine:            eng,
			Repo:              engineRepo(eng),
			Detected:          detected,
			ActiveVersion:     strings.TrimSpace(cfg.Active[eng]),
			InstalledVersions: installed,
		}
	}

	savedToken, _, githubProxy := m.resolveGitHubConfig()
	return CoresStatusResponse{
		Engines:        engines,
		GitHubProxy:    githubProxy,
		HasGitHubToken: savedToken != "",
		EnvGitHubToken: strings.TrimSpace(os.Getenv("GITHUB_TOKEN")) != "",
	}
}

func readBinaryVersion(binPath, engine string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "version")
	applySysProcAttr(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 {
		return ""
	}
	first := strings.TrimSpace(lines[0])
	fields := strings.Fields(first)
	if engine == EngineSingBox {
		for i, f := range fields {
			if strings.EqualFold(f, "version") && i+1 < len(fields) {
				return fields[i+1]
			}
		}
	}
	if engine == EngineXray {
		if len(fields) >= 2 && strings.EqualFold(fields[0], "Xray") {
			return fields[1]
		}
	}
	return first
}

func isPrereleaseTag(tag string) bool {
	return strings.Contains(tag, "-")
}

func (m *CoreManager) fetchReleasesGraphQL(ctx context.Context, repo, token string) ([]RemoteRelease, error) {
	parts := strings.SplitN(repo, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("invalid repo %q", repo)
	}
	reqPayload, err := json.Marshal(map[string]any{
		"query": `query($owner: String!, $name: String!, $first: Int!) {
			repository(owner: $owner, name: $name) {
				releases(first: $first, orderBy: {field: CREATED_AT, direction: DESC}) {
					nodes {
						tagName
						name
						isPrerelease
						isDraft
						publishedAt
					}
				}
			}
		}`,
		"variables": map[string]any{
			"owner": parts[0],
			"name":  parts[1],
			"first": 30,
		},
	})
	if err != nil {
		return nil, err
	}
	apiURL := strings.TrimRight(m.apiBaseURL, "/") + "/graphql"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, strings.NewReader(string(reqPayload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MiHub-CoreMgr/1.0")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("GitHub API rate limit reached (HTTP %d); configure GitHub Token or retry later", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub GraphQL API returned HTTP %d", resp.StatusCode)
	}
	var gqlResp struct {
		Data struct {
			Repository struct {
				Releases struct {
					Nodes []struct {
						TagName      string `json:"tagName"`
						Name         string `json:"name"`
						IsPrerelease bool   `json:"isPrerelease"`
						IsDraft      bool   `json:"isDraft"`
						PublishedAt  string `json:"publishedAt"`
					} `json:"nodes"`
				} `json:"releases"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&gqlResp); err != nil {
		return nil, fmt.Errorf("decode GitHub GraphQL releases failed: %w", err)
	}
	if len(gqlResp.Errors) > 0 {
		return nil, fmt.Errorf("GitHub GraphQL error: %s", gqlResp.Errors[0].Message)
	}
	nodes := gqlResp.Data.Repository.Releases.Nodes
	releases := make([]RemoteRelease, 0, len(nodes))
	for _, item := range nodes {
		tag := strings.TrimSpace(item.TagName)
		if item.IsDraft || !isSafeVersionName(tag) {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = tag
		}
		releases = append(releases, RemoteRelease{
			Tag:         tag,
			Name:        name,
			Prerelease:  item.IsPrerelease,
			PublishedAt: strings.TrimSpace(item.PublishedAt),
		})
	}
	return releases, nil
}

func (m *CoreManager) fetchReleasesFromTags(ctx context.Context, repo, token string) ([]RemoteRelease, error) {
	apiURL := fmt.Sprintf("%s/repos/%s/tags?per_page=30", strings.TrimRight(m.apiBaseURL, "/"), repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MiHub-CoreMgr/1.0")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("GitHub API rate limit reached (HTTP %d); configure GitHub Token or retry later", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}
	var raw []struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode GitHub tags failed: %w", err)
	}
	releases := make([]RemoteRelease, 0, len(raw))
	for _, item := range raw {
		tag := strings.TrimSpace(item.Name)
		if !isSafeVersionName(tag) {
			continue
		}
		releases = append(releases, RemoteRelease{
			Tag:        tag,
			Name:       tag,
			Prerelease: isPrereleaseTag(tag),
		})
	}
	return releases, nil
}

// ListRemoteReleases queries GitHub Releases (GraphQL when token is set, /tags fallback otherwise) with 15m cache.
func (m *CoreManager) ListRemoteReleases(ctx context.Context, engine string, includePrerelease, forceRefresh bool) ([]RemoteRelease, error) {
	eng := normalizeEngineName(engine)
	if eng == "" {
		return nil, fmt.Errorf("unsupported engine %q", engine)
	}
	repo := engineRepo(eng)

	_, token, _ := m.resolveGitHubConfig()

	m.mu.RLock()
	cached, ok := m.releaseCache[eng]
	installedList := m.listInstalledVersionsLocked(eng)
	m.mu.RUnlock()

	var allReleases []RemoteRelease
	if !forceRefresh && ok && time.Since(cached.FetchedAt) < releaseCacheTTL {
		allReleases = cached.Releases
	} else {
		var (
			fetched []RemoteRelease
			err     error
		)
		if token != "" {
			fetched, err = m.fetchReleasesGraphQL(ctx, repo, token)
		}
		if token == "" || err != nil {
			tagFetched, tagErr := m.fetchReleasesFromTags(ctx, repo, token)
			if tagErr == nil {
				fetched = tagFetched
				err = nil
			} else if err == nil {
				err = tagErr
			}
		}
		if err != nil {
			if ok {
				allReleases = cached.Releases
			} else {
				return nil, fmt.Errorf("fetch %s releases failed: %w", eng, err)
			}
		} else {
			allReleases = fetched
			m.mu.Lock()
			m.releaseCache[eng] = cachedReleaseList{
				FetchedAt: time.Now(),
				Releases:  allReleases,
			}
			m.mu.Unlock()
		}
	}

	installedSet := make(map[string]bool, len(installedList))
	for _, v := range installedList {
		installedSet[v] = true
	}

	filtered := make([]RemoteRelease, 0, maxDisplayReleases)
	for _, rel := range allReleases {
		if rel.Prerelease && !includePrerelease {
			continue
		}
		rel.Installed = installedSet[rel.Tag]
		filtered = append(filtered, rel)
		if len(filtered) >= maxDisplayReleases {
			break
		}
	}
	return filtered, nil
}

func (m *CoreManager) acquireInstallLock(key string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lk, ok := m.installLocks[key]
	if !ok {
		lk = &sync.Mutex{}
		m.installLocks[key] = lk
	}
	return lk
}

// InstallVersion downloads, verifies, and installs a specific version of sing-box or xray into <dataDir>/bin/<engine>/<version>/.
func (m *CoreManager) InstallVersion(ctx context.Context, engine, version string, activate bool) (string, error) {
	eng := normalizeEngineName(engine)
	if eng == "" {
		return "", fmt.Errorf("unsupported engine %q", engine)
	}
	tag := strings.TrimSpace(version)
	if !isSafeVersionName(tag) {
		return "", fmt.Errorf("invalid version %q", version)
	}
	if m.dataDir == "" {
		return "", fmt.Errorf("dataDir is not configured")
	}

	lk := m.acquireInstallLock(eng + ":" + tag)
	lk.Lock()
	defer lk.Unlock()

	_, token, githubProxy := m.resolveGitHubConfig()

	assetName, isZip, err := coreReleaseAsset(eng, tag, targetGOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	repo := engineRepo(eng)
	rawURL := fmt.Sprintf("%s/%s/releases/download/%s/%s", strings.TrimRight(m.githubWebURL, "/"), repo, url.PathEscape(tag), assetName)
	dlURL := applyGHProxyPrefix(rawURL, githubProxy)

	tmpDir, err := os.MkdirTemp("", "mihub-core-dl-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, assetName)
	archiveSize, err := m.downloadFile(ctx, dlURL, archivePath, token, githubProxy == "")
	if err != nil {
		return "", fmt.Errorf("download %s %s failed: %w", eng, tag, err)
	}

	if eng == EngineXray {
		dgstURL := applyGHProxyPrefix(rawURL+".dgst", githubProxy)
		if err := m.verifyXrayDigestIfAvailable(ctx, dgstURL, archivePath, token, githubProxy == ""); err != nil {
			return "", err
		}
	}

	wantBin := engineBinaryName(eng)
	tmpBin := filepath.Join(tmpDir, wantBin)
	if isZip {
		if err := extractCoreFromZip(archivePath, archiveSize, wantBin, tmpBin); err != nil {
			return "", err
		}
	} else {
		if err := extractCoreFromTarGz(archivePath, wantBin, tmpBin); err != nil {
			return "", err
		}
	}

	if engId := identifyEngine(tmpBin); engId != eng {
		return "", fmt.Errorf("downloaded binary failed engine verification (%s)", eng)
	}
	verOut := readBinaryVersion(tmpBin, eng)
	if verOut == "" {
		return "", fmt.Errorf("downloaded %s binary failed `version` smoke check", eng)
	}

	dstDir := filepath.Join(m.dataDir, "bin", eng, tag)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", err
	}
	dstBin := filepath.Join(dstDir, wantBin)
	if err := moveOrCopyFile(tmpBin, dstBin); err != nil {
		return "", err
	}

	if activate {
		if err := m.ActivateVersion(eng, tag); err != nil {
			return "", err
		}
	}
	return tag, nil
}

// ActivateVersion selects a managed version (or ""/"auto" to reset to bundled/PATH default).
func (m *CoreManager) ActivateVersion(engine, version string) error {
	eng := normalizeEngineName(engine)
	if eng == "" {
		return fmt.Errorf("unsupported engine %q", engine)
	}
	ver := strings.TrimSpace(version)
	if strings.EqualFold(ver, "auto") {
		ver = ""
	}
	if ver != "" {
		if !isSafeVersionName(ver) {
			return fmt.Errorf("invalid version %q", version)
		}
		target := filepath.Join(m.dataDir, "bin", eng, ver, engineBinaryName(eng))
		if !isExistingRegularFile(target) {
			return fmt.Errorf("%s version %s is not installed", eng, ver)
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.loadConfigLocked()
	if ver == "" {
		delete(cfg.Active, eng)
	} else {
		cfg.Active[eng] = ver
	}
	return m.saveConfigLocked(cfg)
}

// UninstallVersion deletes an installed managed version and clears active selection if it matched.
func (m *CoreManager) UninstallVersion(engine, version string) error {
	eng := normalizeEngineName(engine)
	if eng == "" {
		return fmt.Errorf("unsupported engine %q", engine)
	}
	ver := strings.TrimSpace(version)
	if !isSafeVersionName(ver) {
		return fmt.Errorf("invalid version %q", version)
	}
	if m.dataDir == "" {
		return fmt.Errorf("dataDir is not configured")
	}

	targetDir := filepath.Join(m.dataDir, "bin", eng, ver)
	if err := os.RemoveAll(targetDir); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.loadConfigLocked()
	if cfg.Active[eng] == ver {
		delete(cfg.Active, eng)
		return m.saveConfigLocked(cfg)
	}
	return nil
}

func (m *CoreManager) downloadFile(ctx context.Context, targetURL, dstPath, token string, sendToken bool) (int64, error) {
	const maxAttempts = 4
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	defer out.Close()

	var written int64
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", "MiHub-CoreMgr/1.0")
		if sendToken && token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if written > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", written))
		}

		resp, err := m.httpClient.Do(req)
		if err != nil {
			lastErr = err
		} else {
			var copyErr error
			switch {
			case resp.StatusCode == http.StatusPartialContent && written > 0:
				remaining := maxCoreArchiveLen - written
				if remaining <= 0 {
					_ = resp.Body.Close()
					return 0, fmt.Errorf("download exceeds max allowed archive size")
				}
				n, cErr := io.Copy(out, io.LimitReader(resp.Body, remaining))
				written += n
				copyErr = cErr
			case resp.StatusCode >= 200 && resp.StatusCode < 300:
				if written > 0 {
					if _, seekErr := out.Seek(0, io.SeekStart); seekErr != nil {
						_ = resp.Body.Close()
						return 0, seekErr
					}
					if truncErr := out.Truncate(0); truncErr != nil {
						_ = resp.Body.Close()
						return 0, truncErr
					}
					written = 0
				}
				n, cErr := io.Copy(out, io.LimitReader(resp.Body, maxCoreArchiveLen))
				written += n
				copyErr = cErr
			default:
				_ = resp.Body.Close()
				return 0, fmt.Errorf("HTTP %d from %s", resp.StatusCode, targetURL)
			}
			_ = resp.Body.Close()
			if copyErr == nil {
				if err := out.Close(); err != nil {
					return 0, err
				}
				return written, nil
			}
			lastErr = copyErr
		}

		if attempt < maxAttempts {
			backoff := time.Duration(attempt) * 500 * time.Millisecond
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(backoff):
			}
		}
	}
	return 0, lastErr
}

func (m *CoreManager) verifyXrayDigestIfAvailable(ctx context.Context, dgstURL, archivePath, token string, sendToken bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dgstURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "MiHub-CoreMgr/1.0")
	if sendToken && token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return nil
	}
	expected := ""
	for _, line := range strings.Split(string(raw), "\n") {
		lower := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(lower, "sha256=") || strings.HasPrefix(lower, "sha2-256=") {
			parts := strings.SplitN(lower, "=", 2)
			if len(parts) == 2 {
				cand := strings.TrimSpace(parts[1])
				if len(cand) == 64 {
					expected = cand
					break
				}
			}
		}
	}
	if expected == "" {
		return nil
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if actual != expected {
		return fmt.Errorf("xray archive sha256 mismatch (expected %s, got %s)", expected, actual)
	}
	return nil
}

func applyGHProxyPrefix(rawURL, proxyPrefix string) string {
	prefix := strings.TrimSpace(proxyPrefix)
	if prefix == "" {
		return rawURL
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix + rawURL
}

func coreReleaseAsset(engine, version, goos, goarch string) (asset string, isZip bool, err error) {
	switch engine {
	case EngineSingBox:
		ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
		switch goos {
		case "linux":
			if goarch != "amd64" && goarch != "arm64" {
				return "", false, fmt.Errorf("unsupported sing-box arch %s/%s", goos, goarch)
			}
			if _, statErr := os.Stat("/etc/alpine-release"); statErr == nil {
				return fmt.Sprintf("sing-box-%s-linux-%s-musl.tar.gz", ver, goarch), false, nil
			}
			return fmt.Sprintf("sing-box-%s-linux-%s.tar.gz", ver, goarch), false, nil
		case "windows":
			if goarch != "amd64" && goarch != "arm64" {
				return "", false, fmt.Errorf("unsupported sing-box arch %s/%s", goos, goarch)
			}
			return fmt.Sprintf("sing-box-%s-windows-%s.zip", ver, goarch), true, nil
		case "darwin":
			if goarch != "amd64" && goarch != "arm64" {
				return "", false, fmt.Errorf("unsupported sing-box arch %s/%s", goos, goarch)
			}
			return fmt.Sprintf("sing-box-%s-darwin-%s.tar.gz", ver, goarch), false, nil
		}
	case EngineXray:
		switch goos {
		case "linux":
			switch goarch {
			case "amd64":
				return "Xray-linux-64.zip", true, nil
			case "arm64":
				return "Xray-linux-arm64-v8a.zip", true, nil
			}
		case "windows":
			switch goarch {
			case "amd64":
				return "Xray-windows-64.zip", true, nil
			case "arm64":
				return "Xray-windows-arm64-v8a.zip", true, nil
			}
		case "darwin":
			switch goarch {
			case "amd64":
				return "Xray-macos-64.zip", true, nil
			case "arm64":
				return "Xray-macos-arm64-v8a.zip", true, nil
			}
		}
	}
	return "", false, fmt.Errorf("unsupported platform %s/%s for %s", goos, goarch, engine)
}

func extractCoreFromZip(archivePath string, size int64, wantBin, dstPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip (%d bytes): %w", size, err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Base(f.Name), wantBin) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, maxCoreArchiveLen))
		_ = rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return fmt.Errorf("%s not found in zip archive", wantBin)
}

func extractCoreFromTarGz(archivePath, wantBin, dstPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg || !strings.EqualFold(filepath.Base(hdr.Name), wantBin) {
			continue
		}
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(tr, maxCoreArchiveLen))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return fmt.Errorf("%s not found in tar.gz archive", wantBin)
}

func moveOrCopyFile(srcPath, dstPath string) error {
	_ = os.Remove(dstPath)
	if err := os.Rename(srcPath, dstPath); err == nil {
		_ = os.Chmod(dstPath, 0o755)
		return nil
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
