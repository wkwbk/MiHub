package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	sinkManagedTag            = "mihub"
	sinkMaxTagsPerLink        = 10
	sinkSearchKeywordMaxBytes = 48
	sinkSearchLimitPerUser    = 200
	sinkSearchLimitGlobal     = 1000
	sinkSyncRequestTimeout    = 10 * time.Second
)

type sinkConfig struct {
	APIURL   string
	APIToken string
}

type sinkLinkItem struct {
	Slug string
	URL  string
}

type shortLinkSyncSummary struct {
	Enabled bool     `json:"enabled"`
	Matched int      `json:"matched"`
	Updated int      `json:"updated,omitempty"`
	Deleted int      `json:"deleted,omitempty"`
	Failed  int      `json:"failed,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

func (s *shortLinkSyncSummary) addError(msg string) {
	if s == nil || msg == "" {
		return
	}
	if len(s.Errors) < 5 {
		s.Errors = append(s.Errors, msg)
	}
}

func (rt *Router) resolveActiveSinkConfig(ctx context.Context) (sinkConfig, map[string]any, bool) {
	settingsMain, _, err := rt.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return sinkConfig{}, nil, false
	}
	cfg, ok := extractActiveSinkConfig(settingsMain)
	return cfg, settingsMain, ok
}

func extractActiveSinkConfig(settingsMain map[string]any) (sinkConfig, bool) {
	if settingsMain == nil {
		return sinkConfig{}, false
	}
	slCfg, _ := settingsMain["shortLink"].(map[string]any)
	if !toBoolFlag(slCfg["enabled"]) {
		return sinkConfig{}, false
	}
	apiURL, err := normalizeSinkAPIURL(strVal(slCfg, "apiUrl"))
	if err != nil {
		return sinkConfig{}, false
	}
	apiToken := trimmedStr(slCfg, "apiToken")
	if apiToken == "" {
		return sinkConfig{}, false
	}
	return sinkConfig{APIURL: apiURL, APIToken: apiToken}, true
}

func ensureSinkManagedTag(raw any) []string {
	var out []string
	seen := make(map[string]struct{})
	addTag := func(tag string) {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return
		}
		key := strings.ToLower(tag)
		if _, dup := seen[key]; dup {
			return
		}
		if len(out) >= sinkMaxTagsPerLink {
			return
		}
		seen[key] = struct{}{}
		out = append(out, tag)
	}
	switch v := raw.(type) {
	case []string:
		for _, item := range v {
			addTag(item)
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				addTag(s)
			}
		}
	}
	addTag(sinkManagedTag)
	return out
}

func sinkSearchEscapedByteLen(s string) int {
	trimmed := strings.TrimSpace(s)
	n := 0
	for _, r := range trimmed {
		lr := unicode.ToLower(r)
		n += utf8.RuneLen(lr)
		if lr == '!' || lr == '%' || lr == '_' {
			n++
		}
	}
	return n
}

func truncateSinkSearchKeyword(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	cost := 0
	for _, r := range trimmed {
		lr := unicode.ToLower(r)
		rcost := utf8.RuneLen(lr)
		if lr == '!' || lr == '%' || lr == '_' {
			rcost++
		}
		if cost+rcost > sinkSearchKeywordMaxBytes {
			break
		}
		cost += rcost
		b.WriteRune(r)
	}
	return b.String()
}

func buildSinkUserSearchKeyword(subPath, token string) string {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return ""
	}
	escapedTok := url.PathEscape(tok)
	full := "/" + url.PathEscape(subPath) + "/" + escapedTok
	if sinkSearchEscapedByteLen(full) <= sinkSearchKeywordMaxBytes {
		return full
	}
	if sinkSearchEscapedByteLen(escapedTok) <= sinkSearchKeywordMaxBytes {
		return escapedTok
	}
	return truncateSinkSearchKeyword(escapedTok)
}

func buildSinkSubPathSearchKeyword(subPath string) string {
	sp := strings.TrimSpace(subPath)
	if sp == "" {
		return ""
	}
	seg := "/" + url.PathEscape(sp) + "/"
	if sinkSearchEscapedByteLen(seg) <= sinkSearchKeywordMaxBytes {
		return seg
	}
	return truncateSinkSearchKeyword(seg)
}

func extractSlugFromShortURL(shortURL, apiURL string) string {
	shortURL = strings.TrimSpace(shortURL)
	apiURL = strings.TrimRight(strings.TrimSpace(apiURL), "/")
	if shortURL == "" || apiURL == "" {
		return ""
	}
	prefix := apiURL + "/"
	if len(shortURL) <= len(prefix) || !strings.EqualFold(shortURL[:len(prefix)], prefix) {
		return ""
	}
	rest := shortURL[len(prefix):]
	if idx := strings.IndexAny(rest, "/?#"); idx >= 0 {
		rest = rest[:idx]
	}
	return strings.TrimSpace(rest)
}

func parseSubscriptionURLSegments(rawURL string) (*url.URL, []string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, nil, false
	}
	rawTrim := strings.Trim(u.Path, "/")
	if rawTrim == "" {
		return nil, nil, false
	}
	rawSegs := strings.Split(rawTrim, "/")
	if len(rawSegs) != 2 && len(rawSegs) != 3 {
		return nil, nil, false
	}
	segs := make([]string, len(rawSegs))
	for i, seg := range rawSegs {
		if dec, err := url.PathUnescape(seg); err == nil {
			segs[i] = dec
		} else {
			segs[i] = seg
		}
	}
	if len(segs) == 3 && !strings.HasSuffix(strings.ToLower(segs[2]), ".conf") {
		return nil, nil, false
	}
	return u, segs, true
}

func matchSubscriptionURL(rawURL, subPath string, identifiers []string) bool {
	_, segs, ok := parseSubscriptionURLSegments(rawURL)
	if !ok || segs[0] != subPath {
		return false
	}
	for _, id := range identifiers {
		if id != "" && strings.EqualFold(segs[1], id) {
			return true
		}
	}
	return false
}

func rewriteSubscriptionURL(rawURL, oldSubPath, newSubPath string, oldIDs []string, newID string) (string, bool) {
	u, segs, ok := parseSubscriptionURLSegments(rawURL)
	if !ok {
		return rawURL, false
	}
	if oldSubPath != "" && segs[0] != oldSubPath {
		return rawURL, false
	}
	if len(oldIDs) > 0 {
		matched := false
		for _, id := range oldIDs {
			if id != "" && strings.EqualFold(segs[1], id) {
				matched = true
				break
			}
		}
		if !matched {
			return rawURL, false
		}
	}

	nextSegs := make([]string, len(segs))
	copy(nextSegs, segs)
	if newSubPath != "" {
		nextSegs[0] = newSubPath
	}
	if newID != "" {
		nextSegs[1] = newID
	}

	if nextSegs[0] == segs[0] && nextSegs[1] == segs[1] {
		return rawURL, false
	}

	escaped := make([]string, len(nextSegs))
	for i, seg := range nextSegs {
		escaped[i] = url.PathEscape(seg)
	}
	u.RawPath = ""
	u.Path = "/" + strings.Join(escaped, "/")
	nextURL := u.String()
	return nextURL, nextURL != rawURL
}

func (rt *Router) sinkDoRaw(ctx context.Context, cfg sinkConfig, method, endpoint string, payload any) (int, []byte, error) {
	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MiHub/ShortLink")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	policy := rt.getOutboundPolicy()
	resp, err := netutil.SafeFetch(ctx, req, policy.ApplyToFetch(netutil.FetchOptions{
		Timeout: sinkSyncRequestTimeout,
	}))
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if readErr != nil {
		return resp.StatusCode, nil, readErr
	}
	return resp.StatusCode, rawBody, nil
}

func (rt *Router) sinkDoJSON(ctx context.Context, cfg sinkConfig, method, endpoint string, payload any) (int, map[string]any, error) {
	status, rawBody, err := rt.sinkDoRaw(ctx, cfg, method, endpoint, payload)
	if err != nil {
		return status, nil, err
	}
	var data map[string]any
	if len(rawBody) > 0 {
		_ = json.Unmarshal(rawBody, &data)
	}
	return status, data, nil
}

func (rt *Router) sinkSearchLinks(ctx context.Context, cfg sinkConfig, keyword string, limit int) ([]sinkLinkItem, error) {
	kw := strings.TrimSpace(keyword)
	if kw == "" || limit <= 0 {
		return nil, nil
	}
	q := url.Values{}
	q.Set("q", kw)
	q.Set("status", "all")
	q.Set("limit", strconv.Itoa(limit))
	endpoint := cfg.APIURL + "/api/link/search?" + q.Encode()
	status, rawBody, err := rt.sinkDoRaw(ctx, cfg, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		var errObj map[string]any
		if len(rawBody) > 0 {
			_ = json.Unmarshal(rawBody, &errObj)
		}
		detail := trimmedStr(errObj, "message")
		if detail == "" {
			detail = trimmedStr(errObj, "error")
		}
		if detail != "" {
			return nil, fmt.Errorf("Sink search HTTP %d: %s", status, detail)
		}
		return nil, fmt.Errorf("Sink search HTTP %d", status)
	}
	var rawList []map[string]any
	if err := json.Unmarshal(rawBody, &rawList); err != nil {
		return nil, fmt.Errorf("decode Sink search response: %w", err)
	}
	items := make([]sinkLinkItem, 0, len(rawList))
	seen := make(map[string]struct{}, len(rawList))
	for _, entry := range rawList {
		slug := trimmedStr(entry, "slug")
		if slug == "" {
			continue
		}
		if _, dup := seen[slug]; dup {
			continue
		}
		seen[slug] = struct{}{}
		items = append(items, sinkLinkItem{
			Slug: slug,
			URL:  trimmedStr(entry, "url"),
		})
	}
	return items, nil
}

func (rt *Router) sinkQueryLink(ctx context.Context, cfg sinkConfig, slug string) (map[string]any, error) {
	endpoint := cfg.APIURL + "/api/link/query?slug=" + url.QueryEscape(slug)
	status, data, err := rt.sinkDoJSON(ctx, cfg, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("Sink query %q HTTP %d", slug, status)
	}
	if trimmedStr(data, "slug") != "" {
		return data, nil
	}
	return nil, nil
}

func buildSinkEditPayload(slug, newURL string, existing map[string]any) map[string]any {
	payload := make(map[string]any)
	// Preserve non-sensitive editable metadata from Sink 0.4.1.
	skipKeys := map[string]struct{}{
		"id":         {},
		"ownerEmail": {},
		"password":   {},
		"createdAt":  {},
		"updatedAt":  {},
	}
	nowUnix := time.Now().Unix()
	for k, v := range existing {
		if _, skip := skipKeys[k]; skip || v == nil {
			continue
		}
		if k == "comment" {
			if c, ok := v.(string); ok && strings.TrimSpace(c) == "" {
				continue
			}
		}
		if k == "expiration" {
			// Sink 0.4.1 EditLinkSchema rejects expiration <= current unix timestamp.
			if exp, ok := repo.ToFloat64(v); ok && int64(exp) <= nowUnix {
				continue
			}
		}
		payload[k] = v
	}
	payload["slug"] = slug
	payload["url"] = newURL
	payload["tags"] = ensureSinkManagedTag(existing["tags"])
	return payload
}

func (rt *Router) sinkEditLink(ctx context.Context, cfg sinkConfig, slug, newURL string, existing map[string]any) error {
	if existing == nil {
		queried, err := rt.sinkQueryLink(ctx, cfg, slug)
		if err != nil {
			return err
		}
		existing = queried
	}
	payload := buildSinkEditPayload(slug, newURL, existing)
	status, data, err := rt.sinkDoJSON(ctx, cfg, http.MethodPut, cfg.APIURL+"/api/link/edit", payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		detail := trimmedStr(data, "message")
		if detail == "" {
			detail = trimmedStr(data, "error")
		}
		if detail != "" {
			return fmt.Errorf("Sink edit %q HTTP %d: %s", slug, status, detail)
		}
		return fmt.Errorf("Sink edit %q HTTP %d", slug, status)
	}
	return nil
}

func (rt *Router) sinkDeleteLink(ctx context.Context, cfg sinkConfig, slug string) error {
	status, data, err := rt.sinkDoJSON(ctx, cfg, http.MethodPost, cfg.APIURL+"/api/link/delete", map[string]string{
		"slug": slug,
	})
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return nil
	}
	if status < 200 || status >= 300 {
		detail := trimmedStr(data, "message")
		if detail == "" {
			detail = trimmedStr(data, "error")
		}
		if detail != "" {
			return fmt.Errorf("Sink delete %q HTTP %d: %s", slug, status, detail)
		}
		return fmt.Errorf("Sink delete %q HTTP %d", slug, status)
	}
	return nil
}

// syncSinkOnUserDeleted removes all Sink short links pointing to the deleted user's subscription.
func (rt *Router) syncSinkOnUserDeleted(ctx context.Context, userID string, sub *repo.UserSubscription, tracked []repo.UserShortLinkRecord) *shortLinkSyncSummary {
	uid := strings.TrimSpace(userID)
	if uid == "" && sub == nil && len(tracked) == 0 {
		return nil
	}
	cfg, settingsMain, ok := rt.resolveActiveSinkConfig(ctx)
	if !ok {
		return nil
	}
	subPath := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
	summary := &shortLinkSyncSummary{Enabled: true}

	slugsToDelete := make(map[string]struct{})
	var identifiers []string
	if sub != nil {
		if tok := strings.TrimSpace(sub.Token); tok != "" {
			identifiers = append(identifiers, tok)
		}
		if slug := extractSlugFromShortURL(sub.ShortLink, cfg.APIURL); slug != "" {
			slugsToDelete[slug] = struct{}{}
		}
	}
	for _, rec := range tracked {
		if rec.APIURL == "" || strings.EqualFold(rec.APIURL, cfg.APIURL) {
			if rec.Slug != "" {
				slugsToDelete[rec.Slug] = struct{}{}
			}
		}
	}

	if len(identifiers) > 0 {
		if remoteLinks, err := rt.sinkSearchLinks(ctx, cfg, buildSinkUserSearchKeyword(subPath, identifiers[0]), sinkSearchLimitPerUser); err != nil {
			summary.addError("搜索 Sink 短链失败: " + err.Error())
		} else {
			for _, item := range remoteLinks {
				if matchSubscriptionURL(item.URL, subPath, identifiers) {
					slugsToDelete[item.Slug] = struct{}{}
				}
			}
		}
	}

	summary.Matched = len(slugsToDelete)
	for slug := range slugsToDelete {
		if err := rt.sinkDeleteLink(ctx, cfg, slug); err != nil {
			summary.Failed++
			summary.addError(err.Error())
		} else {
			summary.Deleted++
			_ = rt.data.DeleteUserShortLinkBySlug(ctx, cfg.APIURL, slug)
		}
	}
	return summary
}

// syncSinkOnUserTokenUpdated updates all Sink short links when a user's subscription token changes.
func (rt *Router) syncSinkOnUserTokenUpdated(ctx context.Context, userID, oldToken, newToken string) *shortLinkSyncSummary {
	uid := strings.TrimSpace(userID)
	oldTok := strings.TrimSpace(oldToken)
	newTok := strings.TrimSpace(newToken)
	if uid == "" || oldTok == "" || newTok == "" || strings.EqualFold(oldTok, newTok) {
		return nil
	}

	cfg, settingsMain, ok := rt.resolveActiveSinkConfig(ctx)
	if !ok {
		return nil
	}
	subPath := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
	candidateIDs := []string{oldTok}
	summary := &shortLinkSyncSummary{Enabled: true}

	slugSet := make(map[string]struct{})

	// 1. Local tracked short links.
	if tracked, err := rt.data.ListUserShortLinksByUserIDs(ctx, []string{uid}); err == nil {
		for _, rec := range tracked {
			if rec.APIURL != "" && !strings.EqualFold(rec.APIURL, cfg.APIURL) {
				continue
			}
			if rec.Slug != "" {
				slugSet[rec.Slug] = struct{}{}
			}
		}
	}

	// 2. User subscription's primary shortLink field.
	if sub, found, err := rt.data.GetUserSubscriptionByUserID(ctx, uid); err == nil && found && sub != nil {
		if slug := extractSlugFromShortURL(sub.ShortLink, cfg.APIURL); slug != "" {
			slugSet[slug] = struct{}{}
		}
	}

	// 3. Remote Sink 0.4.1 indexed search for untracked links matching subscription URL.
	if remoteLinks, err := rt.sinkSearchLinks(ctx, cfg, buildSinkUserSearchKeyword(subPath, oldTok), sinkSearchLimitPerUser); err != nil {
		summary.addError("搜索 Sink 短链失败: " + err.Error())
	} else {
		for _, item := range remoteLinks {
			if matchSubscriptionURL(item.URL, subPath, candidateIDs) {
				slugSet[item.Slug] = struct{}{}
			}
		}
	}

	for slug := range slugSet {
		queried, qErr := rt.sinkQueryLink(ctx, cfg, slug)
		if qErr != nil {
			summary.Matched++
			summary.Failed++
			summary.addError(qErr.Error())
			continue
		}
		if queried == nil {
			continue
		}
		targetURL := trimmedStr(queried, "url")
		if targetURL == "" {
			continue
		}
		nextURL, changed := rewriteSubscriptionURL(targetURL, subPath, subPath, candidateIDs, newTok)
		if !changed {
			continue
		}
		summary.Matched++
		if err := rt.sinkEditLink(ctx, cfg, slug, nextURL, queried); err != nil {
			summary.Failed++
			summary.addError(err.Error())
		} else {
			summary.Updated++
			_ = rt.data.UpsertUserShortLink(ctx, repo.UserShortLinkRecord{
				UserID:    uid,
				Slug:      slug,
				ShortURL:  cfg.APIURL + "/" + slug,
				TargetURL: nextURL,
				APIURL:    cfg.APIURL,
			})
		}
	}

	return summary
}

// syncSinkOnSettingsUpdated updates Sink short links when global profileToken (subPath) changes.
func (rt *Router) syncSinkOnSettingsUpdated(ctx context.Context, oldSettings, newSettings map[string]any) *shortLinkSyncSummary {
	oldSubPath := normalizeSubPathSegment(oldSettings["profileToken"], "sub")
	newSubPath := normalizeSubPathSegment(newSettings["profileToken"], "sub")
	if oldSubPath == newSubPath {
		return nil
	}

	cfg, ok := extractActiveSinkConfig(newSettings)
	if !ok {
		return nil
	}
	summary := &shortLinkSyncSummary{Enabled: true}

	subs, _ := rt.data.ListAllUserSubscriptions(ctx, time.Now().UnixMilli())
	userTokens := make([]string, 0, len(subs))
	for _, sub := range subs {
		if tok := strings.TrimSpace(sub.Token); tok != "" {
			userTokens = append(userTokens, tok)
		}
	}

	slugToUserID := make(map[string]string)

	if tracked, err := rt.data.ListAllUserShortLinks(ctx); err == nil {
		for _, rec := range tracked {
			if rec.APIURL != "" && !strings.EqualFold(rec.APIURL, cfg.APIURL) {
				continue
			}
			if rec.Slug != "" {
				slugToUserID[rec.Slug] = rec.UserID
			}
		}
	}

	if remoteLinks, err := rt.sinkSearchLinks(ctx, cfg, buildSinkSubPathSearchKeyword(oldSubPath), sinkSearchLimitGlobal); err != nil {
		summary.addError("搜索 Sink 短链失败: " + err.Error())
	} else {
		for _, item := range remoteLinks {
			if _, exists := slugToUserID[item.Slug]; exists {
				continue
			}
			if len(userTokens) > 0 && matchSubscriptionURL(item.URL, oldSubPath, userTokens) {
				slugToUserID[item.Slug] = ""
			}
		}
	}

	for slug, uid := range slugToUserID {
		queried, qErr := rt.sinkQueryLink(ctx, cfg, slug)
		if qErr != nil {
			summary.Matched++
			summary.Failed++
			summary.addError(qErr.Error())
			continue
		}
		if queried == nil {
			continue
		}
		targetURL := trimmedStr(queried, "url")
		if targetURL == "" {
			continue
		}
		nextURL, changed := rewriteSubscriptionURL(targetURL, oldSubPath, newSubPath, nil, "")
		if !changed {
			continue
		}
		summary.Matched++
		if err := rt.sinkEditLink(ctx, cfg, slug, nextURL, queried); err != nil {
			summary.Failed++
			summary.addError(err.Error())
		} else {
			summary.Updated++
			if uid != "" {
				_ = rt.data.UpdateUserShortLinkTargetURL(ctx, cfg.APIURL, slug, nextURL)
			}
		}
	}

	return summary
}
