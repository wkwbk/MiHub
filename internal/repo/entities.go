package repo

import (
	"cmp"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/wkwbk/MiHub/internal/core"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	httpURLRegex      = regexp.MustCompile(`(?i)^https?:\/\/.+`)
	httpProxyQueryKey = map[string]struct{}{
		"sni": {}, "peer": {}, "allowinsecure": {}, "insecure": {},
		"fp": {}, "alpn": {}, "tls": {}, "skip-cert-verify": {}, "tfo": {},
	}
	forbiddenCustomHeaders = map[string]struct{}{
		"host": {}, "connection": {}, "keep-alive": {}, "transfer-encoding": {},
		"te": {}, "trailer": {}, "upgrade": {}, "content-length": {},
		"content-type": {}, "expect": {}, "cookie": {}, "set-cookie": {},
		"authorization": {}, "proxy-authorization": {}, "origin": {},
		"referer": {}, "x-forwarded-for": {}, "x-forwarded-host": {},
		"x-forwarded-proto": {}, "x-real-ip": {}, "forwarded": {},
		"via": {}, "user-agent": {}, "accept-encoding": {},
	}
	forbiddenHeaderPrefixes = []string{"proxy-", "sec-", "cf-"}
	headerNamePattern       = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	profileLinkIDPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

	// ReservedPathRoots defines the top-level path segments reserved for panel, API, static assets, and subscription routes.
	ReservedPathRoots = []string{"api", "cron", "panel", "sub", "assets", "icons", "_desktop", "@vite"}

	reservedPathRootSet = func() map[string]struct{} {
		m := make(map[string]struct{}, len(ReservedPathRoots))
		for _, r := range ReservedPathRoots {
			m[r] = struct{}{}
		}
		return m
	}()
	extraReservedProfileAliases = map[string]struct{}{
		"sub": {}, "profile": {}, "profiles": {}, "token": {}, "default": {}, "all": {},
	}
)

// BuildSubscriptionNodeCacheKey returns the SQLite cache key for a single subscription's parsed nodes.
func BuildSubscriptionNodeCacheKey(subID string) string {
	return "node_cache_subscription_" + url.QueryEscape(strings.TrimSpace(subID))
}

// GetPathRootSegment extracts the lowercased first path segment.
func GetPathRootSegment(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimLeft(trimmed, "/")
	if trimmed == "" {
		return ""
	}
	if idx := strings.IndexByte(trimmed, '/'); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	return strings.ToLower(trimmed)
}

// IsReservedPathRoot returns true if raw collides with reserved panel/API paths.
func IsReservedPathRoot(raw string) bool {
	seg := GetPathRootSegment(raw)
	if seg == "" {
		return false
	}
	_, exists := reservedPathRootSet[seg]
	return exists
}

// IsReservedSubPath rejects reserved path roots except the default "sub".
func IsReservedSubPath(raw string) bool {
	seg := GetPathRootSegment(raw)
	if seg == "" || seg == "sub" {
		return false
	}
	_, exists := reservedPathRootSet[seg]
	return exists
}

// IsReservedPanelPath rejects root "/" and reserved path roots for panelBasePath, while allowing empty or explicit default "panel".
func IsReservedPanelPath(raw string) bool {
	spaceTrimmed := strings.TrimSpace(raw)
	trimmed := strings.Trim(spaceTrimmed, "/")
	if trimmed == "" {
		return strings.Contains(spaceTrimmed, "/")
	}
	if strings.EqualFold(trimmed, "panel") {
		return false
	}
	return IsReservedPathRoot(trimmed)
}

// IsValidHTTPURL reports whether raw is a valid http:// or https:// URL with a non-empty host.
func IsValidHTTPURL(raw string) bool {
	u, _ := parseValidHTTPURL(raw)
	return u != nil
}

func parseValidHTTPURL(raw string) (*url.URL, string) {
	trimmed := strings.TrimSpace(raw)
	if !httpURLRegex.MatchString(trimmed) {
		return nil, ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Hostname() == "" {
		return nil, ""
	}
	return parsed, trimmed
}

func hasExplicitAuthorityPort(rawURL string) bool {
	idx := strings.Index(rawURL, "://")
	if idx == -1 {
		return false
	}
	afterScheme := rawURL[idx+3:]
	endIdx := strings.IndexAny(afterScheme, "/?#")
	authority := afterScheme
	if endIdx >= 0 {
		authority = afterScheme[:endIdx]
	}
	if atIdx := strings.LastIndexByte(authority, '@'); atIdx >= 0 {
		authority = authority[atIdx+1:]
	}
	if authority == "" {
		return false
	}
	var portStr string
	if strings.HasPrefix(authority, "[") {
		pos := strings.LastIndex(authority, "]:")
		if pos == -1 {
			return false
		}
		portStr = authority[pos+2:]
	} else if !strings.Contains(authority, "]") {
		pos := strings.LastIndexByte(authority, ':')
		if pos == -1 {
			return false
		}
		portStr = authority[pos+1:]
	} else {
		return false
	}
	port, err := strconv.Atoi(portStr)
	return err == nil && port >= 1 && port <= 65535
}

func hasOnlyHTTPProxyQueryParams(rawQuery string) bool {
	if rawQuery == "" {
		return true
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return false
	}
	for k := range q {
		if _, ok := httpProxyQueryKey[strings.ToLower(k)]; !ok {
			return false
		}
	}
	return true
}

// IsHTTPProxyNodeURL reports whether an http(s) URL represents an HTTP/HTTPS proxy node rather than a subscription URL.
func IsHTTPProxyNodeURL(rawURL string) bool {
	parsed, trimmed := parseValidHTTPURL(rawURL)
	if parsed == nil {
		return false
	}
	if parsed.User != nil && (parsed.User.Username() != "" || func() bool { _, has := parsed.User.Password(); return has }()) {
		return true
	}
	return hasExplicitAuthorityPort(trimmed) &&
		(parsed.Path == "" || parsed.Path == "/") &&
		strings.Contains(trimmed, "#") &&
		len(parsed.Fragment) > 0 &&
		hasOnlyHTTPProxyQueryParams(parsed.RawQuery)
}

// IsExplicitManualHTTPProxyURL reports whether an http(s) URL can be added as an explicit HTTP proxy manual node.
func IsExplicitManualHTTPProxyURL(rawURL string) bool {
	if IsHTTPProxyNodeURL(rawURL) {
		return true
	}
	parsed, trimmed := parseValidHTTPURL(rawURL)
	if parsed == nil {
		return false
	}
	return hasExplicitAuthorityPort(trimmed) &&
		(parsed.Path == "" || parsed.Path == "/") &&
		hasOnlyHTTPProxyQueryParams(parsed.RawQuery)
}

// IsValidRemoteSubscriptionURL reports whether rawURL is a valid remote subscription endpoint (excluding HTTP proxy nodes).
func IsValidRemoteSubscriptionURL(rawURL string) bool {
	return IsValidHTTPURL(rawURL) && !IsHTTPProxyNodeURL(rawURL)
}

// IsValidManualNodeURL reports whether rawURL uses a supported node share scheme or explicit HTTP proxy node format.
func IsValidManualNodeURL(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "http://") || strings.HasPrefix(strings.ToLower(trimmed), "https://") {
		return IsExplicitManualHTTPProxyURL(trimmed)
	}
	return core.NodeProtocolRegex.MatchString(trimmed)
}

// IsRawConfigManualNode reports whether item stores a lossless raw Clash/Sing-Box proxy config.
func IsRawConfigManualNode(item map[string]any) bool {
	if item == nil {
		return false
	}
	rawFmt, _ := item["rawFormat"].(string)
	switch strings.ToLower(strings.TrimSpace(rawFmt)) {
	case "clash", "singbox-outbound", "singbox-endpoint":
	default:
		return false
	}
	cfg, ok := item["rawConfig"].(map[string]any)
	return ok && len(cfg) > 0
}

// IsLocalSubscriptionRecord reports whether item represents a local inline/file subscription (Sub-Store source: local).
func IsLocalSubscriptionRecord(item map[string]any) bool {
	if item == nil {
		return false
	}
	if b, ok := item["isManualNode"].(bool); ok && b {
		return false
	}
	st, _ := item["sourceType"].(string)
	return strings.EqualFold(strings.TrimSpace(st), "local")
}

// IsSubscriptionRecord reports whether item is a remote or local subscription.
func IsSubscriptionRecord(item map[string]any) bool {
	return IsRemoteSubscriptionRecord(item) || IsLocalSubscriptionRecord(item)
}

// IsManualNodeRecord determines whether an entity belongs in the `nodes` table instead of `subscriptions`.
func IsManualNodeRecord(item map[string]any) bool {
	if item == nil {
		return false
	}
	if IsRawConfigManualNode(item) {
		return true
	}
	if IsLocalSubscriptionRecord(item) {
		return false
	}
	rawURL, _ := item["url"].(string)
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false
	}
	if b, ok := item["isManualNode"].(bool); ok {
		return b
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return true
	}
	return IsHTTPProxyNodeURL(trimmed)
}

// IsRemoteSubscriptionRecord reports whether item represents a remote HTTP/HTTPS subscription.
func IsRemoteSubscriptionRecord(item map[string]any) bool {
	if item == nil {
		return false
	}
	if IsLocalSubscriptionRecord(item) || IsRawConfigManualNode(item) {
		return false
	}
	rawURL, _ := item["url"].(string)
	trimmed := strings.TrimSpace(rawURL)
	lower := strings.ToLower(trimmed)
	if trimmed == "" || (!strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://")) {
		return false
	}
	return !IsManualNodeRecord(item)
}

// SanitizeCustomUserAgent strips control characters and clamps to 256 bytes/runes.
func SanitizeCustomUserAgent(raw any) string {
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if r >= 32 && r != 127 {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) > 256 {
		runes := []rune(out)
		if len(runes) > 256 {
			out = string(runes[:256])
		}
	}
	return out
}

// SanitizeCustomHeaders validates header names/values, strips forbidden headers, and enforces max 20 entries.
// Accepts both map[string]any/map[string]string and []any{map{name, value}}.
func SanitizeCustomHeaders(raw any) map[string]string {
	result := make(map[string]string)
	src := make(map[string]any)
	switch v := raw.(type) {
	case map[string]any:
		src = v
	case map[string]string:
		for k, val := range v {
			src[k] = val
		}
	case []any:
		for _, el := range v {
			if m, ok := el.(map[string]any); ok && m != nil {
				name, _ := m["name"].(string)
				if strings.TrimSpace(name) != "" {
					src[name] = m["value"]
				}
			}
		}
	default:
		return result
	}
	if len(src) == 0 {
		return result
	}

	keys := make([]string, 0, len(src))
	for k := range src {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	seenLower := make(map[string]string)
	order := make([]string, 0, len(keys))
	for _, k := range keys {
		valRaw, ok := src[k].(string)
		if !ok {
			continue
		}
		name := strings.TrimSpace(k)
		if name == "" || len(name) > 64 || !headerNamePattern.MatchString(name) {
			continue
		}
		lower := strings.ToLower(name)
		if _, bad := forbiddenCustomHeaders[lower]; bad {
			continue
		}
		hasForbiddenPrefix := false
		for _, pfx := range forbiddenHeaderPrefixes {
			if strings.HasPrefix(lower, pfx) {
				hasForbiddenPrefix = true
				break
			}
		}
		if hasForbiddenPrefix {
			continue
		}
		if hasDisallowedControlChars(valRaw, true) {
			continue
		}
		val := strings.TrimSpace(valRaw)
		if val == "" || len(val) > 512 {
			continue
		}
		if _, exists := seenLower[lower]; !exists && len(seenLower) >= 20 {
			continue
		}
		if _, exists := seenLower[lower]; !exists {
			order = append(order, lower)
		}
		seenLower[lower] = name + "\x00" + val
	}
	for _, lower := range order {
		parts := strings.SplitN(seenLower[lower], "\x00", 2)
		result[parts[0]] = parts[1]
	}
	return result
}

func hasDisallowedControlChars(s string, allowTab bool) bool {
	for _, r := range s {
		if r == 127 {
			return true
		}
		if r < 32 && !(allowTab && r == '\t') {
			return true
		}
	}
	return false
}

// NormalizeTagArray normalizes string or slice tags, trimming, deduping, and dropping __untagged__.
func NormalizeTagArray(raw any) []string {
	var rawList []string
	switch v := raw.(type) {
	case string:
		rawList = strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '，' })
	case []string:
		rawList = v
	case []any:
		rawList = make([]string, 0, len(v))
		for _, el := range v {
			if el != nil {
				rawList = append(rawList, fmt.Sprint(el))
			}
		}
	default:
		return []string{}
	}
	seen := make(map[string]struct{}, len(rawList))
	out := make([]string, 0, len(rawList))
	for _, item := range rawList {
		t := strings.TrimSpace(item)
		if t == "" || t == "__untagged__" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

// PrepareEntityForWrite clones item, extracts normalized configVersion (>=1), and strips configVersion from stored JSON.
func PrepareEntityForWrite(item map[string]any) (string, int64, error) {
	clone := make(map[string]any, len(item))
	for k, v := range item {
		clone[k] = v
	}
	ver := NormalizeConfigVersion(clone["configVersion"])
	delete(clone, "configVersion")
	raw, err := json.Marshal(clone)
	if err != nil {
		return "", 0, err
	}
	return string(raw), ver, nil
}

// NormalizeConfigVersion returns a configVersion >= 1 from candidate values.
func NormalizeConfigVersion(vals ...any) int64 {
	for _, v := range vals {
		if n, ok := ToInt64(v); ok && n >= 1 {
			return n
		}
	}
	return 1
}

// HydrateEntity parses stored JSON data and ensures id and configVersion (>=1) are set.
func HydrateEntity(id, rawJSON string, cfgVer sql.NullInt64) (map[string]any, error) {
	item := make(map[string]any)
	if err := json.Unmarshal([]byte(rawJSON), &item); err != nil {
		return nil, err
	}
	if existingID, _ := item["id"].(string); strings.TrimSpace(existingID) == "" {
		item["id"] = id
	}
	ver := int64(1)
	if cfgVer.Valid && cfgVer.Int64 >= 1 {
		ver = cfgVer.Int64
	}
	item["configVersion"] = ver
	return item, nil
}

const (
	ProfileRefKindSubscription = "subscription"
	ProfileRefKindManualNode   = "manual_node"
	ProfileRefKindSubProfile   = "sub_profile"
)

// ProfileResourceRef represents a normalized dependency row in profile_resource_refs.
type ProfileResourceRef struct {
	ProfileID string
	RefKind   string
	RefID     string
	SortOrder int
}

// HydrateProfile parses stored profile JSON and overlays SSOT structured columns (download_count, short_link).
func HydrateProfile(id, rawJSON string, cfgVer sql.NullInt64, downloadCount int64, shortLink string) (map[string]any, error) {
	item, err := HydrateEntity(id, rawJSON, cfgVer)
	if err != nil {
		return nil, err
	}
	item["downloadCount"] = downloadCount
	if shortLink != "" {
		item["shortLink"] = shortLink
	} else if cur, ok := item["shortLink"].(string); ok && cur != "" {
		item["shortLink"] = ""
	}
	return item, nil
}

func extractBoolInt(v any, defaultVal int) int {
	switch val := v.(type) {
	case bool:
		if val {
			return 1
		}
		return 0
	default:
		if n, ok := ToInt64(v); ok {
			if n == 0 {
				return 0
			}
			return 1
		}
	}
	return defaultVal
}

func extractSubscriptionColumns(item map[string]any) (name, rawURL string, enabled int, sourceType string, sortIndex float64, nodeCount int64, lastError string) {
	name, _ = item["name"].(string)
	rawURL, _ = item["url"].(string)
	enabled = extractBoolInt(item["enabled"], 1)
	if s, ok := item["sourceType"].(string); ok {
		sourceType = strings.ToLower(strings.TrimSpace(s))
	}
	if sourceType == "" {
		sourceType = "remote"
	}
	sortIndex, _ = ToFloat64(item["sortIndex"])
	nodeCount, _ = ToInt64(item["nodeCount"])
	lastError, _ = item["lastError"].(string)
	return
}

func extractNodeColumns(item map[string]any) (name, protocol string, enabled int, sortIndex float64) {
	name, _ = item["name"].(string)
	if s, ok := item["protocol"].(string); ok {
		protocol = strings.ToLower(strings.TrimSpace(s))
	}
	if protocol == "" {
		if rc, ok := item["rawConfig"].(map[string]any); ok && rc != nil {
			if s, ok := rc["type"].(string); ok {
				protocol = strings.ToLower(strings.TrimSpace(s))
			}
		}
	}
	if protocol == "" {
		if rawURL, ok := item["url"].(string); ok {
			trimmed := strings.TrimSpace(rawURL)
			if idx := strings.Index(trimmed, "://"); idx > 0 {
				protocol = strings.ToLower(trimmed[:idx])
			}
		}
	}
	enabled = extractBoolInt(item["enabled"], 1)
	sortIndex, _ = ToFloat64(item["sortIndex"])
	return
}

func extractProfileColumns(item map[string]any) (name string, enabled, isPublic int, sortIndex float64, downloadCount int64, shortLink string) {
	name, _ = item["name"].(string)
	enabled = extractBoolInt(item["enabled"], 1)
	isPublic = extractBoolInt(item["isPublic"], 0)
	sortIndex, _ = ToFloat64(item["sortIndex"])
	downloadCount, _ = ToInt64(item["downloadCount"])
	shortLink, _ = item["shortLink"].(string)
	return
}

func extractProfileResourceRefs(profileID string, item map[string]any) []ProfileResourceRef {
	if item == nil {
		return nil
	}
	pid := strings.TrimSpace(profileID)
	if pid == "" {
		return nil
	}
	type refSpec struct {
		field    string
		kind     string
		allowObj bool
	}
	specs := []refSpec{
		{field: "subscriptions", kind: ProfileRefKindSubscription, allowObj: true},
		{field: "manualNodes", kind: ProfileRefKindManualNode, allowObj: false},
		{field: "subProfiles", kind: ProfileRefKindSubProfile, allowObj: false},
	}
	type dedupKey struct {
		kind  string
		refID string
	}
	seen := make(map[dedupKey]struct{})
	var refs []ProfileResourceRef
	for _, sp := range specs {
		extractFrom := func(idx int, el any) {
			var refID string
			switch v := el.(type) {
			case string:
				refID = strings.TrimSpace(v)
			case map[string]any:
				if sp.allowObj && v != nil {
					if rawID, ok := v["id"].(string); ok {
						refID = strings.TrimSpace(rawID)
					}
				}
			}
			if refID == "" {
				return
			}
			dk := dedupKey{kind: sp.kind, refID: refID}
			if _, dup := seen[dk]; dup {
				return
			}
			seen[dk] = struct{}{}
			refs = append(refs, ProfileResourceRef{
				ProfileID: pid,
				RefKind:   sp.kind,
				RefID:     refID,
				SortOrder: idx,
			})
		}
		switch arr := item[sp.field].(type) {
		case []any:
			for idx, el := range arr {
				extractFrom(idx, el)
			}
		case []string:
			for idx, el := range arr {
				extractFrom(idx, el)
			}
		}
	}
	return refs
}

// ToFloat64 extracts float64 from JSON numbers/strings if finite.
func ToFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		trimmed := strings.TrimSpace(n)
		if trimmed == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(trimmed, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// ToInt64 extracts an integer from JSON numbers/strings.
func ToInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		if float64(int64(n)) == n {
			return int64(n), true
		}
		return 0, false
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
		if f, err := n.Float64(); err == nil && float64(int64(f)) == f {
			return int64(f), true
		}
		return 0, false
	case string:
		trimmed := strings.TrimSpace(n)
		if trimmed == "" {
			return 0, false
		}
		i, err := strconv.ParseInt(trimmed, 10, 64)
		return i, err == nil
	default:
		return 0, false
	}
}

func SortItemsBySortIndex(items []map[string]any) {
	slices.SortStableFunc(items, func(a, b map[string]any) int {
		si, _ := ToFloat64(a["sortIndex"])
		sj, _ := ToFloat64(b["sortIndex"])
		return cmp.Compare(si, sj)
	})
}

// MaxSortIndex returns the maximum finite non-negative sortIndex across items (0 if none).
func MaxSortIndex(items []map[string]any) float64 {
	maxVal := 0.0
	for _, item := range items {
		if si, ok := ToFloat64(item["sortIndex"]); ok && si > maxVal {
			maxVal = si
		}
	}
	return maxVal
}

// GenerateProfileLinkID generates a random p_<12 hex> identifier.
func GenerateProfileLinkID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "p_" + hex.EncodeToString(b[:])
}

// EnsureProfileLinkID guarantees profile["linkId"] is non-empty and distinct from profile["id"].
func EnsureProfileLinkID(profile map[string]any) (map[string]any, bool) {
	if profile == nil {
		return nil, false
	}
	existing, _ := profile["linkId"].(string)
	trimmed := strings.TrimSpace(existing)
	if trimmed != "" {
		if profile["linkId"] != trimmed {
			profile["linkId"] = trimmed
			return profile, true
		}
		return profile, false
	}
	id, _ := profile["id"].(string)
	next := GenerateProfileLinkID()
	for id != "" && strings.EqualFold(next, strings.TrimSpace(id)) {
		next = GenerateProfileLinkID()
	}
	profile["linkId"] = next
	return profile, true
}

// ProfileLinkID returns the canonical public subscription identifier (linkId) for a profile.
func ProfileLinkID(p map[string]any) string {
	if p == nil {
		return ""
	}
	if s, _ := p["linkId"].(string); strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return ""
}

// ValidateProfileLinkID checks length, allowed chars, reserved aliases, and uniqueness against peers.
func ValidateProfileLinkID(linkID string, currentID string, allProfiles []map[string]any) (string, string) {
	trimmed := strings.TrimSpace(linkID)
	if trimmed == "" {
		return "", ""
	}
	if len(trimmed) > 64 {
		return "too_long", "订阅链接标识过长（最多 64 个字符）"
	}
	if !profileLinkIDPattern.MatchString(trimmed) {
		return "invalid_chars", "订阅链接标识仅支持字母、数字、连字符(-)和下划线(_)"
	}
	lower := strings.ToLower(trimmed)
	if _, bad := extraReservedProfileAliases[lower]; bad || IsReservedPathRoot(trimmed) {
		return "reserved", fmt.Sprintf("%q 是系统保留路径，不能作为订阅链接标识", trimmed)
	}
	for _, peer := range allProfiles {
		peerID, _ := peer["id"].(string)
		if strings.TrimSpace(peerID) == strings.TrimSpace(currentID) {
			continue
		}
		if peerLink := ProfileLinkID(peer); peerLink != "" && strings.EqualFold(peerLink, trimmed) {
			return "duplicate", fmt.Sprintf("订阅链接标识 %q 已被其他订阅组占用", trimmed)
		}
	}
	return "", ""
}
