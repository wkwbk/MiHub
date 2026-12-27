package probe

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

const (
	releaseCacheTTL              = 15 * time.Minute
	maxCoreArchiveLen            = 256 << 20
	maxDisplayReleases           = 10
	statusVersionCheckTimeout    = 5 * time.Second
	installSmokeCheckTimeout     = 15 * time.Second
	installSmokeCheckMaxAttempts = 3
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

// CoreManager handles multi-version installation, switching, and release discovery for sing-box, xray, and mihomo.
type CoreManager struct {
	dataDir              string
	mu                   sync.RWMutex
	explicitBins         map[string]string
	installLocks         map[string]*sync.Mutex
	releaseCache         map[string]cachedReleaseList
	apiBaseURL           string
	githubWebURL         string
	httpClient           *http.Client
	githubConfigProvider func() (token, proxy string)
	envGitHubToken       string
	detectOpts           DetectOptions
}

// NewCoreManager creates a CoreManager rooted at dataDir.
func NewCoreManager(dataDir, explicitSingbox, explicitXray string) *CoreManager {
	return &CoreManager{
		dataDir: strings.TrimSpace(dataDir),
		explicitBins: map[string]string{
			EngineSingBox: strings.TrimSpace(explicitSingbox),
			EngineXray:    strings.TrimSpace(explicitXray),
			EngineMihomo:  "",
		},
		installLocks: make(map[string]*sync.Mutex),
		releaseCache: make(map[string]cachedReleaseList),
		apiBaseURL:   "https://api.github.com",
		githubWebURL: "https://github.com",
		httpClient:   netutil.NewPooledHTTPClient(90 * time.Second),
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
	return releaseutil.AtomicWriteFile(p, data, 0o600)
}

// SetGitHubConfigProvider registers a callback that returns the global GitHub token and proxy prefix.
func (m *CoreManager) SetGitHubConfigProvider(fn func() (token, proxy string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.githubConfigProvider = fn
}

// SetEnvGitHubToken sets the process-level GitHub token fallback injected from startup config.
func (m *CoreManager) SetEnvGitHubToken(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.envGitHubToken = strings.TrimSpace(token)
}

func (m *CoreManager) resolveEnvGitHubToken() string {
	m.mu.RLock()
	tok := strings.TrimSpace(m.envGitHubToken)
	m.mu.RUnlock()
	if tok != "" {
		return tok
	}
	return strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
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
		effectiveToken = m.resolveEnvGitHubToken()
	}
	return savedToken, effectiveToken, proxy
}

func isSafeVersionName(v string) bool {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" || strings.HasPrefix(trimmed, ".") || strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, "/\\") {
		return false
	}
	return safeVersionRe.MatchString(trimmed)
}

func engineRepo(engine string) string {
	switch engine {
	case EngineSingBox:
		return releaseutil.RepoSingBox
	case EngineXray:
		return releaseutil.RepoXray
	case EngineMihomo:
		return releaseutil.RepoMihomo
	default:
		return ""
	}
}

func (m *CoreManager) targetGOOSLocked() string {
	if m != nil && strings.TrimSpace(m.detectOpts.TargetGOOS) != "" {
		return strings.TrimSpace(m.detectOpts.TargetGOOS)
	}
	return runtime.GOOS
}

func (m *CoreManager) effectiveTargetGOOS() string {
	if m == nil {
		return runtime.GOOS
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.targetGOOSLocked()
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
	binName := engineBinaryName(engine, m.targetGOOSLocked())
	versions := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || !isSafeVersionName(entry.Name()) {
			continue
		}
		if isExistingRegularFile(filepath.Join(baseDir, entry.Name(), binName)) {
			versions = append(versions, entry.Name())
		}
	}
	slices.SortFunc(versions, func(a, b string) int {
		return cmp.Compare(b, a)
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
	explicitMihomo := m.explicitBins[EngineMihomo]
	detectEnv := m.detectOpts
	m.mu.RUnlock()

	return DetectEngineWithOptions(eng, DetectOptions{
		ExplicitBin:       explicitSingbox,
		ExplicitXrayBin:   explicitXray,
		ExplicitMihomoBin: explicitMihomo,
		DataDir:           m.dataDir,
		ActiveVersion:     cfg.Active[eng],
		ExecutablePath:    detectEnv.ExecutablePath,
		LookPath:          detectEnv.LookPath,
		TargetGOOS:        detectEnv.TargetGOOS,
	})
}

// Status returns current status for sing-box, xray, and mihomo without exposing the raw GitHub token.
func (m *CoreManager) Status() CoresStatusResponse {
	m.mu.RLock()
	cfg := m.loadConfigLocked()
	explicitSingbox := m.explicitBins[EngineSingBox]
	explicitXray := m.explicitBins[EngineXray]
	explicitMihomo := m.explicitBins[EngineMihomo]
	detectEnv := m.detectOpts
	m.mu.RUnlock()

	engines := make(map[string]EngineStatus, 3)
	for _, eng := range []string{EngineSingBox, EngineXray, EngineMihomo} {
		detected := DetectEngineWithOptions(eng, DetectOptions{
			ExplicitBin:       explicitSingbox,
			ExplicitXrayBin:   explicitXray,
			ExplicitMihomoBin: explicitMihomo,
			DataDir:           m.dataDir,
			ActiveVersion:     cfg.Active[eng],
			ExecutablePath:    detectEnv.ExecutablePath,
			LookPath:          detectEnv.LookPath,
			TargetGOOS:        detectEnv.TargetGOOS,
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
		EnvGitHubToken: m.resolveEnvGitHubToken() != "",
	}
}

func parseBinaryVersionOutput(raw, engine string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(strings.TrimSpace(normalized), "\n")
	if len(lines) == 0 {
		return ""
	}
	first := strings.TrimSpace(lines[0])
	if first == "" {
		return ""
	}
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
	if engine == EngineMihomo {
		for _, f := range fields {
			if strings.HasPrefix(f, "v") && len(f) > 1 && f[1] >= '0' && f[1] <= '9' {
				return f
			}
		}
		for i, f := range fields {
			if strings.EqualFold(f, "Meta") && i+1 < len(fields) {
				return fields[i+1]
			}
		}
	}
	return first
}

func compactOutputSnippet(raw string, maxLen int) string {
	s := strings.Join(strings.Fields(raw), " ")
	if maxLen > 0 && len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

func readBinaryVersionOnce(ctx context.Context, binPath, engine string, timeout time.Duration) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	versionArg := "version"
	if engine == EngineMihomo {
		versionArg = "-v"
	}
	cmd := exec.CommandContext(runCtx, binPath, versionArg)
	applySysProcAttr(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if runCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
			return "", fmt.Errorf("timed out after %s: %w", timeout, err)
		}
		if snippet := compactOutputSnippet(string(out), 200); snippet != "" {
			return "", fmt.Errorf("%w (%s)", err, snippet)
		}
		return "", err
	}
	ver := parseBinaryVersionOutput(string(out), engine)
	if ver == "" {
		return "", fmt.Errorf("empty version output")
	}
	return ver, nil
}

func readBinaryVersion(binPath, engine string) string {
	ver, err := readBinaryVersionOnce(context.Background(), binPath, engine, statusVersionCheckTimeout)
	if err != nil {
		return ""
	}
	return ver
}

func isRetryableSmokeCheckError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrPermission) || isTransientExecOSError(err) {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, needle := range []string{
		"being used by another process",
		"sharing violation",
		"lock violation",
		"access is denied",
		"text file busy",
		"timed out",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isLikelyAntivirusInterference(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrPermission) || isAntivirusOSError(err) {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, needle := range []string{
		"being used by another process",
		"sharing violation",
		"access is denied",
		"virus",
		"timed out",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func formatSmokeCheckError(eng, binDir, goos string, err error) error {
	if err == nil {
		return fmt.Errorf("downloaded %s binary failed `version` smoke check", eng)
	}
	if goos == "windows" && isLikelyAntivirusInterference(err) {
		return fmt.Errorf("downloaded %s binary failed `version` smoke check: %w（可能被 Windows Defender 或安全软件扫描/拦截，请稍后重试或将 %s 加入白名单）", eng, err, binDir)
	}
	return fmt.Errorf("downloaded %s binary failed `version` smoke check: %w", eng, err)
}

func smokeCheckBinaryVersionWith(
	ctx context.Context,
	binPath, engine string,
	attempts int,
	attemptTimeout time.Duration,
	backoffs []time.Duration,
	runOnce func(context.Context, string, string, time.Duration) (string, error),
) (string, error) {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		ver, err := runOnce(ctx, binPath, engine, attemptTimeout)
		if err == nil && ver != "" {
			return ver, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("empty version output")
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if !isRetryableSmokeCheckError(lastErr) {
			return "", lastErr
		}
		if attempt < attempts {
			var delay time.Duration
			if len(backoffs) > 0 {
				idx := attempt - 1
				if idx >= len(backoffs) {
					idx = len(backoffs) - 1
				}
				delay = backoffs[idx]
			}
			if delay > 0 {
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(delay):
				}
			}
		}
	}
	return "", lastErr
}

func smokeCheckBinaryVersion(ctx context.Context, binPath, engine string) (string, error) {
	return smokeCheckBinaryVersionWith(
		ctx,
		binPath,
		engine,
		installSmokeCheckMaxAttempts,
		installSmokeCheckTimeout,
		[]time.Duration{300 * time.Millisecond, 800 * time.Millisecond},
		readBinaryVersionOnce,
	)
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

	goos := m.effectiveTargetGOOS()
	assetName, archiveKind, err := coreReleaseAsset(eng, tag, goos, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	repo := engineRepo(eng)
	rawURL := fmt.Sprintf("%s/%s/releases/download/%s/%s", strings.TrimRight(m.githubWebURL, "/"), repo, url.PathEscape(tag), assetName)
	dlURL := releaseutil.ApplyGitHubProxyPrefix(rawURL, githubProxy)

	engineBaseDir := filepath.Join(m.dataDir, "bin", eng)
	if err := os.MkdirAll(engineBaseDir, 0o755); err != nil {
		return "", err
	}
	tmpDir, err := os.MkdirTemp(engineBaseDir, ".staging-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, assetName)
	archiveSize, err := m.downloadFile(ctx, dlURL, archivePath, token, githubProxy == "")
	if err != nil {
		return "", fmt.Errorf("download %s %s failed: %w", eng, tag, err)
	}

	switch eng {
	case EngineXray:
		dgstURL := releaseutil.ApplyGitHubProxyPrefix(rawURL+".dgst", githubProxy)
		if err := m.verifyXrayDigest(ctx, dgstURL, archivePath, token, githubProxy == ""); err != nil {
			return "", err
		}
	case EngineSingBox, EngineMihomo:
		if err := m.verifyReleaseAssetDigest(ctx, repo, tag, assetName, archivePath, token); err != nil {
			return "", err
		}
	}

	wantBin := engineBinaryName(eng, goos)
	tmpBin := filepath.Join(tmpDir, wantBin)
	switch archiveKind {
	case "gz":
		if err := releaseutil.ExtractSingleGzipFile(archivePath, tmpBin, 0o755, maxCoreArchiveLen); err != nil {
			return "", fmt.Errorf("extract gz (%d bytes): %w", archiveSize, err)
		}
	case "zip":
		if eng == EngineMihomo {
			err = releaseutil.ExtractMatchingFileFromZip(archivePath, tmpBin, 0o755, maxCoreArchiveLen, func(base string) bool {
				lower := strings.ToLower(base)
				return strings.EqualFold(base, wantBin) ||
					(strings.HasPrefix(lower, "mihomo") && strings.HasSuffix(lower, ".exe"))
			})
		} else {
			err = releaseutil.ExtractFileFromZip(archivePath, wantBin, tmpBin, 0o755, maxCoreArchiveLen)
		}
		if err != nil {
			return "", fmt.Errorf("extract zip (%d bytes): %w", archiveSize, err)
		}
	default:
		if err := releaseutil.ExtractFileFromTarGz(archivePath, wantBin, tmpBin, 0o755, maxCoreArchiveLen); err != nil {
			return "", err
		}
	}

	if engId := identifyEngine(tmpBin); engId != eng {
		return "", fmt.Errorf("downloaded binary failed engine verification (%s)", eng)
	}
	verOut, smokeErr := smokeCheckBinaryVersion(ctx, tmpBin, eng)
	if smokeErr != nil || verOut == "" {
		return "", formatSmokeCheckError(eng, filepath.Join(m.dataDir, "bin"), goos, smokeErr)
	}

	dstDir := filepath.Join(engineBaseDir, tag)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", err
	}
	dstBin := filepath.Join(dstDir, wantBin)
	if err := installStagedBinary(tmpBin, dstBin, goos); err != nil {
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
		target := filepath.Join(m.dataDir, "bin", eng, ver, engineBinaryName(eng, m.effectiveTargetGOOS()))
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

func (m *CoreManager) verifyXrayDigest(ctx context.Context, dgstURL, archivePath, token string, sendToken bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dgstURL, nil)
	if err != nil {
		return fmt.Errorf("build xray digest request: %w", err)
	}
	req.Header.Set("User-Agent", "MiHub-CoreMgr/1.0")
	if sendToken && token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("download xray digest failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download xray digest HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return fmt.Errorf("read xray digest failed: %w", err)
	}
	expected, parseErr := releaseutil.ParseDgstSHA256(string(raw))
	if parseErr != nil {
		return fmt.Errorf("parse xray digest failed: %w", parseErr)
	}
	if err := releaseutil.VerifyFileSHA256(archivePath, expected); err != nil {
		return err
	}
	return nil
}

func (m *CoreManager) verifySingboxDigest(ctx context.Context, repo, tag, assetName, archivePath, token string) error {
	return m.verifyReleaseAssetDigest(ctx, repo, tag, assetName, archivePath, token)
}

func (m *CoreManager) verifyReleaseAssetDigest(ctx context.Context, repo, tag, assetName, archivePath, token string) error {
	apiURL := fmt.Sprintf("%s/repos/%s/releases/tags/%s", strings.TrimRight(m.apiBaseURL, "/"), repo, url.PathEscape(tag))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return fmt.Errorf("build release metadata request for %s@%s: %w", repo, tag, err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MiHub-CoreMgr/1.0")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rel, err := releaseutil.FetchGitHubRelease(ctx, m.httpClient, req)
	if err != nil {
		return fmt.Errorf("fetch release metadata for %s@%s: %w", repo, tag, err)
	}
	var expected string
	for _, a := range rel.Assets {
		if strings.EqualFold(strings.TrimSpace(a.Name), assetName) {
			expected = releaseutil.ParseGitHubAssetDigest(a.Digest)
			break
		}
	}
	if expected == "" {
		return fmt.Errorf("missing SHA2-256 digest metadata for %s (%s@%s)", assetName, repo, tag)
	}
	if err := releaseutil.VerifyFileSHA256(archivePath, expected); err != nil {
		return fmt.Errorf("verify %s SHA2-256 failed: %w", assetName, err)
	}
	return nil
}

func installStagedBinary(srcPath, dstPath, goos string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	_ = os.Chmod(srcPath, 0o755)
	if err := os.Rename(srcPath, dstPath); err == nil {
		return nil
	}
	if goos == "windows" && isExistingRegularFile(dstPath) {
		if err := releaseutil.ReplaceExecutableFile(srcPath, dstPath, goos); err == nil {
			return nil
		}
	}
	return releaseutil.AtomicInstallFile(srcPath, dstPath, 0o755)
}

func coreReleaseAsset(engine, version, goos, goarch string) (asset string, archiveKind string, err error) {
	switch engine {
	case EngineSingBox:
		useMusl := false
		if goos == "linux" {
			if _, statErr := os.Stat("/etc/alpine-release"); statErr == nil {
				useMusl = true
			}
		}
		var isZip bool
		asset, isZip, err = releaseutil.SingboxReleaseAssetName(version, goos, goarch, releaseutil.SingboxAssetOptions{UseMusl: useMusl})
		if err != nil {
			return "", "", fmt.Errorf("unsupported sing-box arch %s/%s", goos, goarch)
		}
		if isZip {
			return asset, "zip", nil
		}
		return asset, "tar.gz", nil
	case EngineXray:
		if goarch != "amd64" && goarch != "arm64" {
			return "", "", fmt.Errorf("unsupported platform %s/%s for %s", goos, goarch, engine)
		}
		asset, err = releaseutil.XrayZipAssetName(goos, goarch)
		if err != nil {
			return "", "", fmt.Errorf("unsupported platform %s/%s for %s", goos, goarch, engine)
		}
		return asset, "zip", nil
	case EngineMihomo:
		asset, archiveKind, err = releaseutil.MihomoReleaseAssetName(version, goos, goarch)
		if err != nil {
			return "", "", fmt.Errorf("unsupported platform %s/%s for %s", goos, goarch, engine)
		}
		return asset, archiveKind, nil
	}
	return "", "", fmt.Errorf("unsupported platform %s/%s for %s", goos, goarch, engine)
}
