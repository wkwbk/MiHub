package repo

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/core"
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
	reservedPathRootSet     = map[string]struct{}{
		"api": {}, "cron": {}, "panel": {}, "sub": {},
		"assets": {}, "icons": {}, "_desktop": {}, "@vite": {},
	}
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

// IsManualNodeRecord determines whether an entity belongs in the `nodes` table instead of `subscriptions`.
func IsManualNodeRecord(item map[string]any) bool {
	if item == nil {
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
				if strings.TrimSpace(name) == "" {
					name, _ = m["key"].(string)
				}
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
	sort.Strings(keys)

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

// PrepareEntityForWrite clones item, extracts normalized configVersion (>=1), and strips configVersion/version from stored JSON.
func PrepareEntityForWrite(item map[string]any) (string, int64, error) {
	clone := make(map[string]any, len(item))
	for k, v := range item {
		clone[k] = v
	}
	ver := NormalizeConfigVersion(clone["configVersion"], clone["version"])
	delete(clone, "configVersion")
	delete(clone, "version")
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
	var dbVer any
	if cfgVer.Valid && cfgVer.Int64 >= 1 {
		dbVer = cfgVer.Int64
	}
	item["configVersion"] = NormalizeConfigVersion(dbVer, item["configVersion"], item["version"])
	delete(item, "version")
	return item, nil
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
	sort.SliceStable(items, func(i, j int) bool {
		si, _ := ToFloat64(items[i]["sortIndex"])
		sj, _ := ToFloat64(items[j]["sortIndex"])
		return si < sj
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

// EnsureProfileLinkID guarantees profile["linkId"] is non-empty and distinct from profile["id"], removing legacy customId.
func EnsureProfileLinkID(profile map[string]any) (map[string]any, bool) {
	if profile == nil {
		return nil, false
	}
	changed := false
	if _, hasCustom := profile["customId"]; hasCustom {
		delete(profile, "customId")
		changed = true
	}
	existing, _ := profile["linkId"].(string)
	trimmed := strings.TrimSpace(existing)
	if trimmed != "" {
		if profile["linkId"] != trimmed {
			profile["linkId"] = trimmed
			return profile, true
		}
		return profile, changed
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

// NodeRuntimePatch represents runtime probe/network updates for a manual node.
type NodeRuntimePatch struct {
	ID      string
	Probe   map[string]any
	Network map[string]any
}

// ListRemoteSubscriptions reads the subscriptions table directly, filters by IsRemoteSubscriptionRecord, and sorts by sortIndex.
func (r *DataRepo) ListRemoteSubscriptions(ctx context.Context) ([]map[string]any, error) {
	items, err := r.readEntityTable(ctx, "subscriptions")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if IsRemoteSubscriptionRecord(item) {
			out = append(out, item)
		}
	}
	SortItemsBySortIndex(out)
	return out, nil
}

// ListRemoteManualNodes reads the nodes table directly, filters by IsManualNodeRecord, and sorts by sortIndex.
func (r *DataRepo) ListRemoteManualNodes(ctx context.Context) ([]map[string]any, error) {
	items, err := r.readEntityTable(ctx, "nodes")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if IsManualNodeRecord(item) {
			out = append(out, item)
		}
	}
	SortItemsBySortIndex(out)
	return out, nil
}

// GetResourceByID finds an item by id across `nodes` and `subscriptions` (checking `nodes` first to match merge precedence).
func (r *DataRepo) GetResourceByID(ctx context.Context, id string) (map[string]any, string, error) {
	for _, tbl := range []string{"nodes", "subscriptions"} {
		item, found, err := r.getByIDInTable(ctx, tbl, id)
		if err != nil {
			return nil, "", err
		}
		if found {
			return item, tbl, nil
		}
	}
	return nil, "", nil
}

func (r *DataRepo) getByIDInTable(ctx context.Context, table, id string) (map[string]any, bool, error) {
	var raw string
	var cfgVer sql.NullInt64
	q := fmt.Sprintf(`SELECT data, config_version FROM %s WHERE id = ?`, table)
	err := r.db.Reader.QueryRowContext(ctx, q, id).Scan(&raw, &cfgVer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get %s %q: %w", table, id, err)
	}
	item, err := HydrateEntity(id, raw, cfgVer)
	if err != nil {
		return nil, false, err
	}
	return item, true, nil
}

// PutResource saves an item into either `nodes` or `subscriptions` based on IsManualNodeRecord and removes any duplicate from the opposite table.
func (r *DataRepo) PutResource(ctx context.Context, item map[string]any) error {
	return r.PutManyResources(ctx, []map[string]any{item})
}

// PutManyResources saves multiple subscription/node items atomically in one transaction.
func (r *DataRepo) PutManyResources(ctx context.Context, items []map[string]any) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.PutManyResourcesInTx(txCtx, tx, items)
	})
}

// PutManyResourcesInTx saves items inside an already-open transaction.
func (r *DataRepo) PutManyResourcesInTx(txCtx context.Context, tx *sql.Tx, items []map[string]any) error {
	for _, item := range items {
		id, _ := item["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("subscription/node item missing id")
		}
		raw, cfgVer, err := PrepareEntityForWrite(item)
		if err != nil {
			return err
		}
		target := "subscriptions"
		other := "nodes"
		if IsManualNodeRecord(item) {
			target = "nodes"
			other = "subscriptions"
		}
		qInsert := fmt.Sprintf(
			`INSERT INTO %s (id, data, config_version, created_at, updated_at)
			 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET
			   data = excluded.data,
			   config_version = excluded.config_version,
			   updated_at = CURRENT_TIMESTAMP`,
			target,
		)
		if _, err := tx.ExecContext(txCtx, qInsert, id, raw, cfgVer); err != nil {
			return err
		}
		qDel := fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, other)
		if _, err := tx.ExecContext(txCtx, qDel, id); err != nil {
			return err
		}
	}
	return nil
}

// CompareAndSwapResource atomically updates an item in its target table only if COALESCE(config_version,1) == expectedVersion.
// Returns (true, updatedItem, nil) on success, (false, latestItemOrNil, nil) on conflict or concurrent deletion.
func (r *DataRepo) CompareAndSwapResource(ctx context.Context, id string, expectedVersion int64, item map[string]any) (bool, map[string]any, error) {
	id = strings.TrimSpace(id)
	target := "subscriptions"
	other := "nodes"
	if IsManualNodeRecord(item) {
		target = "nodes"
		other = "subscriptions"
	}
	raw, _, err := PrepareEntityForWrite(item)
	if err != nil {
		return false, nil, err
	}

	var updated bool
	err = r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		q := fmt.Sprintf(
			`UPDATE %s
			 SET data = ?, config_version = COALESCE(config_version, 1) + 1, updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? AND COALESCE(config_version, 1) = ?`,
			target,
		)
		res, err := tx.ExecContext(txCtx, q, raw, id, expectedVersion)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n > 0 {
			updated = true
			if _, err := tx.ExecContext(txCtx, fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, other), id); err != nil {
				return err
			}
			return nil
		}
		// Check if row currently exists in the opposite table (migration case)
		qMove := fmt.Sprintf(`SELECT config_version FROM %s WHERE id = ?`, other)
		var otherVer sql.NullInt64
		scanErr := tx.QueryRowContext(txCtx, qMove, id).Scan(&otherVer)
		if scanErr == nil {
			currVer := NormalizeConfigVersion(otherVer.Int64)
			if currVer == expectedVersion {
				qInsert := fmt.Sprintf(
					`INSERT INTO %s (id, data, config_version, created_at, updated_at)
					 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
					 ON CONFLICT(id) DO UPDATE SET data = excluded.data, config_version = excluded.config_version, updated_at = CURRENT_TIMESTAMP`,
					target,
				)
				if _, err := tx.ExecContext(txCtx, qInsert, id, raw, expectedVersion+1); err != nil {
					return err
				}
				if _, err := tx.ExecContext(txCtx, fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, other), id); err != nil {
					return err
				}
				updated = true
			}
		}
		return nil
	})
	if err != nil {
		return false, nil, err
	}
	latest, _, err := r.GetResourceByID(ctx, id)
	if err != nil {
		return updated, nil, err
	}
	return updated, latest, nil
}

// UpdateResourceRuntimeFields updates runtime-only fields in `data` WITHOUT incrementing `config_version`.
func (r *DataRepo) UpdateResourceRuntimeFields(ctx context.Context, id string, patch map[string]any) error {
	if len(patch) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for _, tbl := range []string{"subscriptions", "nodes"} {
			var raw string
			err := tx.QueryRowContext(txCtx, fmt.Sprintf(`SELECT data FROM %s WHERE id = ?`, tbl), id).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			m := make(map[string]any)
			if err := json.Unmarshal([]byte(raw), &m); err != nil {
				return err
			}
			for k, v := range patch {
				if k == "id" || k == "configVersion" || k == "version" {
					continue
				}
				if v == nil && (k == "lastGoodNodeCount" || k == "detectedName") {
					delete(m, k)
					continue
				}
				m[k] = v
			}
			nextRaw, err := json.Marshal(m)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(
				txCtx,
				fmt.Sprintf(`UPDATE %s SET data = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, tbl),
				string(nextRaw),
				id,
			)
			return err
		}
		return nil
	})
}

// GetNodesByIDs loads manual nodes from the `nodes` table keyed by ID.
func (r *DataRepo) GetNodesByIDs(ctx context.Context, ids []string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; !ok {
			seen[trimmed] = struct{}{}
			unique = append(unique, trimmed)
		}
	}
	if len(unique) == 0 {
		return out, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(unique)), ",")
	args := make([]any, len(unique))
	for i, id := range unique {
		args[i] = id
	}
	rows, err := r.db.Reader.QueryContext(ctx, fmt.Sprintf(`SELECT id, data FROM nodes WHERE id IN (%s)`, placeholders), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var m map[string]any
		if json.Unmarshal([]byte(raw), &m) == nil && m != nil {
			out[id] = m
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// BatchUpdateNodeRuntime updates probe/network runtime objects on manual nodes without incrementing config_version.
func (r *DataRepo) BatchUpdateNodeRuntime(ctx context.Context, updates []NodeRuntimePatch) error {
	if len(updates) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for _, u := range updates {
			if strings.TrimSpace(u.ID) == "" || (u.Probe == nil && u.Network == nil) {
				continue
			}
			var raw string
			err := tx.QueryRowContext(txCtx, `SELECT data FROM nodes WHERE id = ?`, u.ID).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			m := make(map[string]any)
			if err := json.Unmarshal([]byte(raw), &m); err != nil {
				continue
			}
			for _, legacyKey := range []string{"latency", "status", "latencyMode", "lastTestedAt"} {
				delete(m, legacyKey)
			}
			if u.Probe != nil {
				m["probe"] = u.Probe
			}
			if u.Network != nil {
				m["network"] = u.Network
			}
			nextRaw, err := json.Marshal(m)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`UPDATE nodes SET data = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
				string(nextRaw),
				u.ID,
			); err != nil {
				return err
			}
		}
		return nil
	})
}

// HasNodesTableInTx reports whether the `nodes` table exists in the SQLite schema.
func (r *DataRepo) HasNodesTableInTx(txCtx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	if err := tx.QueryRowContext(
		txCtx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'nodes'`,
	).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func prefixUpperBound(prefix string) (string, bool) {
	if prefix == "" {
		return "", false
	}
	b := []byte(prefix)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < 0xff {
			b[i]++
			return string(b[:i+1]), true
		}
	}
	return "", false
}

// ListNodesByPrefixInTx loads hydrated node records whose id starts with prefix using a primary-key range scan.
func (r *DataRepo) ListNodesByPrefixInTx(txCtx context.Context, tx *sql.Tx, prefix string) (map[string]map[string]any, error) {
	var rows *sql.Rows
	var err error
	if upper, ok := prefixUpperBound(prefix); ok {
		rows, err = tx.QueryContext(
			txCtx,
			`SELECT id, data, config_version FROM nodes WHERE id >= ? AND id < ?`,
			prefix,
			upper,
		)
	} else if prefix != "" {
		rows, err = tx.QueryContext(
			txCtx,
			`SELECT id, data, config_version FROM nodes WHERE id >= ?`,
			prefix,
		)
	} else {
		rows, err = tx.QueryContext(txCtx, `SELECT id, data, config_version FROM nodes`)
	}
	if err != nil {
		return nil, fmt.Errorf("list nodes by prefix %q: %w", prefix, err)
	}
	defer rows.Close()

	result := make(map[string]map[string]any)
	for rows.Next() {
		var id, raw string
		var cfgVer sql.NullInt64
		if scanErr := rows.Scan(&id, &raw, &cfgVer); scanErr != nil {
			return nil, fmt.Errorf("scan node %q: %w", prefix, scanErr)
		}
		item, hydErr := HydrateEntity(id, raw, cfgVer)
		if hydErr != nil {
			continue
		}
		result[id] = item
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate nodes by prefix %q: %w", prefix, err)
	}
	return result, nil
}

// UpsertNodeInTx inserts or updates a single node row inside an already-open transaction.
func (r *DataRepo) UpsertNodeInTx(txCtx context.Context, tx *sql.Tx, id string, item map[string]any, cfgVer int64) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("node missing id")
	}
	raw, normalizedVer, err := PrepareEntityForWrite(item)
	if err != nil {
		return err
	}
	if cfgVer < 1 {
		cfgVer = normalizedVer
	}
	_, err = tx.ExecContext(
		txCtx,
		`INSERT INTO nodes (id, data, config_version, created_at, updated_at)
		 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		 ON CONFLICT(id) DO UPDATE SET
		   data = excluded.data,
		   config_version = excluded.config_version,
		   updated_at = CURRENT_TIMESTAMP`,
		id,
		raw,
		cfgVer,
	)
	return err
}

// DeleteNodesByIDsInTx removes nodes by ID within an already-open transaction.
func (r *DataRepo) DeleteNodesByIDsInTx(txCtx context.Context, tx *sql.Tx, ids []string) error {
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// DeleteResourcesByIDs removes items from both `subscriptions` and `nodes` and deletes their node caches.
func (r *DataRepo) DeleteResourcesByIDs(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.DeleteResourcesByIDsInTx(txCtx, tx, ids, true)
	})
}

// DeleteResourcesByIDsInTx removes items from `subscriptions` and `nodes` (and optionally their node caches) in an existing transaction.
func (r *DataRepo) DeleteResourcesByIDsInTx(txCtx context.Context, tx *sql.Tx, ids []string, clearNodeCache bool) error {
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM subscriptions WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
			return err
		}
		if clearNodeCache {
			if _, err := tx.ExecContext(txCtx, `DELETE FROM cache WHERE key = ?`, BuildSubscriptionNodeCacheKey(id)); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetProfileByID looks up a profile by internal id or link_id.
func (r *DataRepo) GetProfileByID(ctx context.Context, id string) (map[string]any, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, false, nil
	}
	var pk, raw string
	var cfgVer sql.NullInt64
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT id, data, config_version FROM profiles WHERE id = ? OR link_id = ? COLLATE NOCASE LIMIT 1`,
		id, id,
	).Scan(&pk, &raw, &cfgVer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get profile %q: %w", id, err)
	}
	item, err := HydrateEntity(pk, raw, cfgVer)
	if err != nil {
		return nil, false, err
	}
	return item, true, nil
}

// GetProfileByLinkID resolves a public profile strictly by link_id (never internal id).
func (r *DataRepo) GetProfileByLinkID(ctx context.Context, linkID string) (map[string]any, bool, error) {
	target := strings.TrimSpace(linkID)
	if target == "" {
		return nil, false, nil
	}
	var pk, raw string
	var cfgVer sql.NullInt64
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT id, data, config_version FROM profiles WHERE link_id = ? COLLATE NOCASE LIMIT 1`,
		target,
	).Scan(&pk, &raw, &cfgVer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get public profile %q: %w", target, err)
	}
	item, err := HydrateEntity(pk, raw, cfgVer)
	if err != nil {
		return nil, false, err
	}
	return item, true, nil
}

func nullableTrimmed(v any) sql.NullString {
	s, _ := v.(string)
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: trimmed, Valid: true}
}

// PutProfile saves a single profile.
func (r *DataRepo) PutProfile(ctx context.Context, item map[string]any) error {
	return r.PutManyProfiles(ctx, []map[string]any{item})
}

// PutManyProfiles saves profiles atomically in one transaction.
func (r *DataRepo) PutManyProfiles(ctx context.Context, items []map[string]any) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.PutManyProfilesInTx(txCtx, tx, items)
	})
}

// PutManyProfilesInTx saves profiles inside an already-open transaction.
func (r *DataRepo) PutManyProfilesInTx(txCtx context.Context, tx *sql.Tx, items []map[string]any) error {
	for _, item := range items {
		id, _ := item["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("profile missing id")
		}
		raw, cfgVer, err := PrepareEntityForWrite(item)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO profiles (id, link_id, data, config_version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET
			   link_id = excluded.link_id,
			   data = excluded.data,
			   config_version = excluded.config_version,
			   updated_at = CURRENT_TIMESTAMP`,
			id,
			nullableTrimmed(item["linkId"]),
			raw,
			cfgVer,
		); err != nil {
			return err
		}
	}
	return nil
}

// CompareAndSwapProfile performs OCC update on a profile row.
func (r *DataRepo) CompareAndSwapProfile(ctx context.Context, id string, expectedVersion int64, item map[string]any) (bool, map[string]any, error) {
	id = strings.TrimSpace(id)
	raw, _, err := PrepareEntityForWrite(item)
	if err != nil {
		return false, nil, err
	}
	var updated bool
	err = r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(
			txCtx,
			`UPDATE profiles
			 SET link_id = ?, data = ?, config_version = COALESCE(config_version, 1) + 1, updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? AND COALESCE(config_version, 1) = ?`,
			nullableTrimmed(item["linkId"]),
			raw,
			id,
			expectedVersion,
		)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		updated = n > 0
		return nil
	})
	if err != nil {
		return false, nil, err
	}
	latest, _, err := r.GetProfileByID(ctx, id)
	if err != nil {
		return updated, nil, err
	}
	return updated, latest, nil
}

// DeleteProfilesByIDs removes profiles and clears their profile node caches.
func (r *DataRepo) DeleteProfilesByIDs(ctx context.Context, profiles []map[string]any) error {
	if len(profiles) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return r.DeleteProfilesByIDsInTx(txCtx, tx, profiles, true)
	})
}

// DeleteProfilesByIDsInTx removes profiles (and optionally their profile node caches) within an existing transaction.
func (r *DataRepo) DeleteProfilesByIDsInTx(txCtx context.Context, tx *sql.Tx, profiles []map[string]any, clearNodeCache bool) error {
	for _, p := range profiles {
		id, _ := p["id"].(string)
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM profiles WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM profile_short_links WHERE profile_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM profile_share_ips WHERE share_id IN (SELECT id FROM profile_shares WHERE profile_id = ?)`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(txCtx, `DELETE FROM profile_shares WHERE profile_id = ?`, id); err != nil {
			return err
		}
		if clearNodeCache {
			for _, keyName := range []string{"id", "linkId"} {
				if val, _ := p[keyName].(string); strings.TrimSpace(val) != "" {
					_, _ = tx.ExecContext(txCtx, `DELETE FROM cache WHERE key = ?`, "node_cache_profile_"+strings.TrimSpace(val))
				}
			}
		}
	}
	return nil
}

// IncrementProfileDownloadCount increments downloadCount without modifying config_version.
func (r *DataRepo) IncrementProfileDownloadCount(ctx context.Context, idOrLinkID string) (int64, error) {
	var nextCount sql.NullInt64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(
			txCtx,
			`UPDATE profiles
			 SET data = json_set(data, '$.downloadCount', COALESCE(CAST(json_extract(data, '$.downloadCount') AS INTEGER), 0) + 1),
			     updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? OR link_id = ? COLLATE NOCASE
			 RETURNING json_extract(data, '$.downloadCount')`,
			idOrLinkID, idOrLinkID,
		)
		err := row.Scan(&nextCount)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	return nextCount.Int64, err
}

// ResetProfileDownloadCounts resets downloadCount to 0 without modifying config_version.
func (r *DataRepo) ResetProfileDownloadCounts(ctx context.Context, profileID string) error {
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if strings.TrimSpace(profileID) != "" {
			_, err := tx.ExecContext(
				txCtx,
				`UPDATE profiles
				 SET data = json_set(data, '$.downloadCount', 0), updated_at = CURRENT_TIMESTAMP
				 WHERE id = ?`,
				strings.TrimSpace(profileID),
			)
			return err
		}
		_, err := tx.ExecContext(
			txCtx,
			`UPDATE profiles SET data = json_set(data, '$.downloadCount', 0), updated_at = CURRENT_TIMESTAMP`,
		)
		return err
	})
}

// UpdateProfileShortLink updates shortLink without modifying config_version and reports whether a row was matched.
func (r *DataRepo) UpdateProfileShortLink(ctx context.Context, idOrLinkID, shortLink string) (bool, error) {
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(
			txCtx,
			`UPDATE profiles
			 SET data = json_set(data, '$.shortLink', ?), updated_at = CURRENT_TIMESTAMP
			 WHERE id = ? OR link_id = ? COLLATE NOCASE`,
			shortLink,
			idOrLinkID, idOrLinkID,
		)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			updated = true
		}
		return nil
	})
	return updated, err
}

// PruneSubscriptionRefsFromProfiles removes deleted subscription IDs from all profiles, bumping affected profiles' configVersion.
func (r *DataRepo) PruneSubscriptionRefsFromProfiles(ctx context.Context, deletedIDs []string) ([]map[string]any, error) {
	return r.pruneProfileRefs(ctx, deletedIDs, "subscriptions", true)
}

// PruneManualNodeRefsFromProfiles removes deleted manual node IDs from all profiles, bumping affected profiles' configVersion.
func (r *DataRepo) PruneManualNodeRefsFromProfiles(ctx context.Context, deletedIDs []string) ([]map[string]any, error) {
	return r.pruneProfileRefs(ctx, deletedIDs, "manualNodes", false)
}

// PruneManualNodeRefsFromProfilesInTx removes deleted manual node IDs from all profiles inside an existing transaction.
func (r *DataRepo) PruneManualNodeRefsFromProfilesInTx(txCtx context.Context, tx *sql.Tx, deletedIDs []string) error {
	_, err := r.pruneProfileRefsInTx(txCtx, tx, deletedIDs, "manualNodes", false)
	return err
}

// PruneSubProfileRefsFromProfiles removes deleted profile IDs/customIds from other profiles' subProfiles.
func (r *DataRepo) PruneSubProfileRefsFromProfiles(ctx context.Context, deletedTokens []string) ([]map[string]any, error) {
	return r.pruneProfileRefs(ctx, deletedTokens, "subProfiles", false)
}

func (r *DataRepo) pruneProfileRefs(ctx context.Context, deletedIDs []string, field string, supportsObjRef bool) ([]map[string]any, error) {
	if len(deletedIDs) == 0 {
		return []map[string]any{}, nil
	}
	var updated []map[string]any
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error
		updated, txErr = r.pruneProfileRefsInTx(txCtx, tx, deletedIDs, field, supportsObjRef)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return []map[string]any{}, nil
	}
	return updated, nil
}

func (r *DataRepo) pruneProfileRefsInTx(txCtx context.Context, tx *sql.Tx, deletedIDs []string, field string, supportsObjRef bool) ([]map[string]any, error) {
	delSet := make(map[string]struct{}, len(deletedIDs))
	for _, id := range deletedIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			delSet[trimmed] = struct{}{}
		}
	}
	if len(delSet) == 0 {
		return []map[string]any{}, nil
	}
	var tableCount int
	if err := tx.QueryRowContext(txCtx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'profiles'`).Scan(&tableCount); err != nil {
		return nil, err
	}
	if tableCount == 0 {
		return []map[string]any{}, nil
	}
	rows, err := tx.QueryContext(txCtx, `SELECT id, data, config_version FROM profiles ORDER BY rowid ASC`)
	if err != nil {
		return nil, fmt.Errorf("query profiles: %w", err)
	}
	profiles := make([]map[string]any, 0)
	for rows.Next() {
		var id, raw string
		var cfgVer sql.NullInt64
		if scanErr := rows.Scan(&id, &raw, &cfgVer); scanErr != nil {
			rows.Close()
			return nil, fmt.Errorf("scan profiles: %w", scanErr)
		}
		item, hydErr := HydrateEntity(id, raw, cfgVer)
		if hydErr != nil {
			continue
		}
		profiles = append(profiles, item)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate profiles: %w", rowsErr)
	}
	rows.Close()

	updated := make([]map[string]any, 0)
	for _, p := range profiles {
		rawArr, ok := p[field].([]any)
		if !ok || len(rawArr) == 0 {
			continue
		}
		kept := make([]any, 0, len(rawArr))
		changed := false
		for _, el := range rawArr {
			var refID string
			switch v := el.(type) {
			case string:
				refID = strings.TrimSpace(v)
			case map[string]any:
				if supportsObjRef {
					refID, _ = v["id"].(string)
					refID = strings.TrimSpace(refID)
				}
			}
			if refID != "" {
				if _, match := delSet[refID]; match {
					changed = true
					continue
				}
			}
			kept = append(kept, el)
		}
		if changed {
			p[field] = kept
			p["configVersion"] = NormalizeConfigVersion(p["configVersion"]) + 1
			p["updatedAt"] = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
			updated = append(updated, p)
		}
	}
	if len(updated) > 0 {
		if err := r.PutManyProfilesInTx(txCtx, tx, updated); err != nil {
			return nil, err
		}
	}
	return updated, nil
}
