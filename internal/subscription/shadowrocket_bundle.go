package subscription

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	shadowrocketRuleBundleURL       = "https://raw.githubusercontent.com/SparkTech-2049/Shadowrocket-Rule-Sets/refs/heads/main/dist/shadowrocket.rules"
	shadowrocketBundleHeader        = "# Shadowrocket-Rule-Sets v1"
	shadowrocketBundleCacheKey      = "sr_rule_bundle_v1"
	shadowrocketBundleRefreshWindow = time.Hour
	shadowrocketBundleRetryBackoff  = 5 * time.Minute
	shadowrocketBundleMaxBytes      = 3_000_000
)

type srBundleFlight struct {
	done    chan struct{}
	entries []ShadowrocketRuleBundleEntry
}

var (
	srBundleDirectiveRe = regexp.MustCompile(`^shadowrocket-rule-bundle\s*=\s*true$`)
	srBundleDomainRe    = regexp.MustCompile(`^(DOMAIN(?:-SUFFIX)?,[a-z0-9-]+(?:\.[a-z0-9-]+)+),(DIRECT|PROXY,force-remote-dns)$`)
	srBundleIPRe        = regexp.MustCompile(`^(IP-CIDR,\d{1,3}(?:\.\d{1,3}){3}\/(?:[1-9]|[12]\d|3[0-2])),(DIRECT|PROXY),no-resolve$`)

	srBundleMu         sync.Mutex
	srBundleLastGood   []ShadowrocketRuleBundleEntry
	srBundleRetryAfter int64
	srBundleInflight   *srBundleFlight
)

type cachedShadowrocketBundle struct {
	Text      string `json:"text"`
	Timestamp int64  `json:"timestamp"`
}

// ResetShadowrocketRuleBundleState clears in-memory Shadowrocket rule bundle state (used in tests).
func ResetShadowrocketRuleBundleState() {
	srBundleMu.Lock()
	defer srBundleMu.Unlock()
	srBundleLastGood = nil
	srBundleRetryAfter = 0
}

// UsesShadowrocketRuleBundle reports whether a custom INI template enables [mihub] shadowrocket-rule-bundle = true.
func UsesShadowrocketRuleBundle(templateText string) bool {
	inSection := false
	for _, raw := range strings.Split(strings.ReplaceAll(templateText, "\r\n", "\n"), "\n") {
		line := strings.ToLower(strings.TrimSpace(raw))
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inSection = line == "[mihub]"
			continue
		}
		if inSection && srBundleDirectiveRe.MatchString(line) {
			return true
		}
	}
	return false
}

// ParseShadowrocketRuleBundle validates and parses a Shadowrocket-Rule-Sets v1 bundle text.
func ParseShadowrocketRuleBundle(text string) ([]ShadowrocketRuleBundleEntry, error) {
	trimmed := strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\r\n \t")
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 51 || lines[0] != shadowrocketBundleHeader {
		return nil, fmt.Errorf("invalid shadowrocket rule bundle header or line count")
	}
	seenKeys := make(map[string]struct{}, len(lines))
	entries := make([]ShadowrocketRuleBundleEntry, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "# ") {
			badCtrl := false
			for _, r := range line {
				if r == '\r' || r <= 8 {
					badCtrl = true
					break
				}
			}
			if !badCtrl {
				entries = append(entries, ShadowrocketRuleBundleEntry{Text: line})
				continue
			}
		}
		var key, action string
		if m := srBundleDomainRe.FindStringSubmatch(line); m != nil {
			key, action = m[1], m[2]
		} else if m := srBundleIPRe.FindStringSubmatch(line); m != nil {
			key, action = m[1], m[2]
		}
		if key == "" || action == "" {
			return nil, fmt.Errorf("invalid rule bundle line")
		}
		if _, dup := seenKeys[key]; dup {
			return nil, fmt.Errorf("duplicate rule bundle key: %s", key)
		}
		seenKeys[key] = struct{}{}
		entries = append(entries, ShadowrocketRuleBundleEntry{
			Text:  line,
			Key:   key,
			Proxy: strings.HasPrefix(action, "PROXY"),
		})
	}
	return entries, nil
}

// LoadShadowrocketRuleBundle loads the Shadowrocket aggregated rule bundle with DB + memory caching and gh-proxy mirror.
func LoadShadowrocketRuleBundle(
	ctx context.Context,
	cacheRepo *repo.CacheRepo,
	isChinaClient bool,
	policy netutil.OutboundPolicy,
	overrideURL string,
) []ShadowrocketRuleBundleEntry {
	nowMs := time.Now().UnixMilli()
	srBundleMu.Lock()
	if nowMs < srBundleRetryAfter && len(srBundleLastGood) > 0 {
		out := append([]ShadowrocketRuleBundleEntry(nil), srBundleLastGood...)
		srBundleMu.Unlock()
		return out
	}
	if srBundleInflight != nil {
		flight := srBundleInflight
		srBundleMu.Unlock()
		select {
		case <-flight.done:
			return append([]ShadowrocketRuleBundleEntry(nil), flight.entries...)
		case <-ctx.Done():
			return nil
		}
	}
	flight := &srBundleFlight{done: make(chan struct{})}
	srBundleInflight = flight
	cachedMem := append([]ShadowrocketRuleBundleEntry(nil), srBundleLastGood...)
	srBundleMu.Unlock()

	defer func() {
		srBundleMu.Lock()
		if srBundleInflight == flight {
			srBundleInflight = nil
		}
		srBundleMu.Unlock()
		close(flight.done)
	}()

	fetchCtx, cancelFetch := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelFetch()

	if len(cachedMem) == 0 && cacheRepo != nil {
		if entry, exists, _, err := cacheRepo.GetEntryAllowExpired(fetchCtx, shadowrocketBundleCacheKey); err == nil && exists && entry != nil {
			var stored cachedShadowrocketBundle
			if json.Unmarshal([]byte(entry.RawValue), &stored) == nil && stored.Text != "" && len(stored.Text) <= shadowrocketBundleMaxBytes+32 && stored.Timestamp > 0 {
				if parsed, parseErr := ParseShadowrocketRuleBundle(stored.Text); parseErr == nil {
					srBundleMu.Lock()
					srBundleLastGood = parsed
					srBundleRetryAfter = stored.Timestamp + shadowrocketBundleRefreshWindow.Milliseconds()
					srBundleMu.Unlock()
					if nowMs < stored.Timestamp+shadowrocketBundleRefreshWindow.Milliseconds() {
						flight.entries = parsed
						return append([]ShadowrocketRuleBundleEntry(nil), parsed...)
					}
					cachedMem = parsed
				}
			}
		}
	}

	target := shadowrocketRuleBundleURL
	if strings.TrimSpace(overrideURL) != "" {
		target = strings.TrimSpace(overrideURL)
	}
	candidates := []string{target}
	if isChinaClient && strings.TrimSpace(overrideURL) == "" {
		candidates = []string{GhProxyBase + target, target}
	}

	for _, candidate := range candidates {
		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, candidate, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "text/plain")
		resp, err := netutil.SafeFetch(fetchCtx, req, policy.ApplyToFetch(netutil.FetchOptions{
			Timeout:          4 * time.Second,
			DisableRedirects: true,
		}))
		if err != nil {
			continue
		}
		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, shadowrocketBundleMaxBytes+1))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 || readErr != nil || len(bodyBytes) > shadowrocketBundleMaxBytes {
			continue
		}
		text := string(bodyBytes)
		parsed, parseErr := ParseShadowrocketRuleBundle(text)
		if parseErr != nil {
			continue
		}
		updatedAt := time.Now().UnixMilli()
		srBundleMu.Lock()
		srBundleLastGood = parsed
		srBundleRetryAfter = updatedAt + shadowrocketBundleRefreshWindow.Milliseconds()
		srBundleMu.Unlock()
		if cacheRepo != nil {
			_ = cacheRepo.PutJSON(fetchCtx, shadowrocketBundleCacheKey, cachedShadowrocketBundle{
				Text:      text,
				Timestamp: updatedAt,
			}, nil)
		}
		flight.entries = parsed
		return append([]ShadowrocketRuleBundleEntry(nil), parsed...)
	}

	srBundleMu.Lock()
	srBundleRetryAfter = time.Now().UnixMilli() + shadowrocketBundleRetryBackoff.Milliseconds()
	fallback := append([]ShadowrocketRuleBundleEntry(nil), srBundleLastGood...)
	srBundleMu.Unlock()
	if len(fallback) == 0 {
		flight.entries = cachedMem
		return cachedMem
	}
	flight.entries = fallback
	return fallback
}
