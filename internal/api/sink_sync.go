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

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	sinkProfileCommentPrefix = "mihub:profile:"
	sinkListPageLimit        = 100
	sinkListMaxPages         = 20
	sinkSyncRequestTimeout   = 10 * time.Second
)

type sinkConfig struct {
	APIURL   string
	APIToken string
}

type sinkLinkItem struct {
	Slug    string
	URL     string
	Comment string
	Raw     map[string]any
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

func profileShortLinkComment(profileID string) string {
	id := strings.TrimSpace(profileID)
	if id == "" {
		return ""
	}
	return sinkProfileCommentPrefix + id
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

func profileIdentifiers(p map[string]any) []string {
	if p == nil {
		return nil
	}
	seen := make(map[string]struct{}, 3)
	out := make([]string, 0, 3)
	for _, key := range []string{"customId", "linkId", "id"} {
		val := strings.TrimSpace(strVal(p, key))
		if val == "" {
			continue
		}
		lower := strings.ToLower(val)
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, val)
	}
	return out
}

func effectiveProfileIdentifier(p map[string]any) string {
	if p == nil {
		return ""
	}
	for _, key := range []string{"customId", "linkId", "id"} {
		if val := strings.TrimSpace(strVal(p, key)); val != "" {
			return val
		}
	}
	return ""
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
	if len(segs) == 3 && (segs[1] == "profiles" || !strings.HasSuffix(strings.ToLower(segs[2]), ".conf")) {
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

func (rt *Router) sinkDoJSON(ctx context.Context, cfg sinkConfig, method, endpoint string, payload any) (int, map[string]any, error) {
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
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             sinkSyncRequestTimeout,
		AllowPrivateForTest: rt.allowPrivateFetchForTest,
		Transport:           rt.testHTTPTransport,
	})
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	var data map[string]any
	_ = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&data)
	return resp.StatusCode, data, nil
}

func parseSinkLinkItem(raw map[string]any) (sinkLinkItem, bool) {
	if raw == nil {
		return sinkLinkItem{}, false
	}
	slug := trimmedStr(raw, "slug")
	if slug == "" {
		return sinkLinkItem{}, false
	}
	return sinkLinkItem{
		Slug:    slug,
		URL:     trimmedStr(raw, "url"),
		Comment: trimmedStr(raw, "comment"),
		Raw:     raw,
	}, true
}

func (rt *Router) sinkListAllLinks(ctx context.Context, cfg sinkConfig) ([]sinkLinkItem, error) {
	var all []sinkLinkItem
	seen := make(map[string]struct{})
	cursor := ""
	for page := 0; page < sinkListMaxPages; page++ {
		q := url.Values{}
		q.Set("limit", strconv.Itoa(sinkListPageLimit))
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		endpoint := cfg.APIURL + "/api/link/list?" + q.Encode()
		status, data, err := rt.sinkDoJSON(ctx, cfg, http.MethodGet, endpoint, nil)
		if err != nil {
			return all, err
		}
		if status < 200 || status >= 300 {
			return all, fmt.Errorf("Sink list HTTP %d", status)
		}
		rawList, _ := data["links"].([]any)
		if rawList == nil {
			rawList, _ = data["data"].([]any)
		}
		for _, item := range rawList {
			m, _ := item.(map[string]any)
			if parsed, ok := parseSinkLinkItem(m); ok {
				if _, dup := seen[parsed.Slug]; !dup {
					seen[parsed.Slug] = struct{}{}
					all = append(all, parsed)
				}
			}
		}
		if toBoolFlag(data["list_complete"]) {
			break
		}
		nextCursor := trimmedStr(data, "cursor")
		if nextCursor == "" || nextCursor == cursor {
			break
		}
		cursor = nextCursor
	}
	return all, nil
}

func (rt *Router) sinkQueryLink(ctx context.Context, cfg sinkConfig, slug string) (map[string]any, error) {
	endpoint := cfg.APIURL + "/api/link/query?slug=" + url.QueryEscape(slug)
	status, data, err := rt.sinkDoJSON(ctx, cfg, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("Sink query HTTP %d", status)
	}
	if linkObj, ok := data["link"].(map[string]any); ok {
		return linkObj, nil
	}
	if trimmedStr(data, "slug") != "" {
		return data, nil
	}
	return nil, nil
}

func buildSinkEditPayload(slug, newURL string, existing map[string]any) map[string]any {
	payload := make(map[string]any)
	// Preserve non-sensitive editable metadata if available from Sink.
	skipKeys := map[string]struct{}{
		"password":  {},
		"createdAt": {},
		"updatedAt": {},
		"clicks":    {},
		"visits":    {},
	}
	for k, v := range existing {
		if _, skip := skipKeys[k]; skip || v == nil {
			continue
		}
		payload[k] = v
	}
	payload["slug"] = slug
	payload["url"] = newURL
	return payload
}

func (rt *Router) sinkEditLink(ctx context.Context, cfg sinkConfig, slug, newURL string, existing map[string]any) error {
	if existing == nil {
		if queried, err := rt.sinkQueryLink(ctx, cfg, slug); err == nil && queried != nil {
			existing = queried
		}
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

// syncSinkOnProfilesDeleted removes all Sink short links pointing to the deleted profiles.
func (rt *Router) syncSinkOnProfilesDeleted(ctx context.Context, profiles []map[string]any, tracked []repo.ProfileShortLinkRecord) *shortLinkSyncSummary {
	if len(profiles) == 0 {
		return nil
	}
	cfg, settingsMain, ok := rt.resolveActiveSinkConfig(ctx)
	if !ok {
		return nil
	}
	subPath := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
	summary := &shortLinkSyncSummary{Enabled: true}

	slugsToDelete := make(map[string]struct{})
	allIdentifiers := make([]string, 0, len(profiles)*3)
	commentTargets := make(map[string]struct{}, len(profiles))

	for _, p := range profiles {
		pid := trimmedStr(p, "id")
		if pid != "" {
			commentTargets[profileShortLinkComment(pid)] = struct{}{}
		}
		allIdentifiers = append(allIdentifiers, profileIdentifiers(p)...)
		if slug := extractSlugFromShortURL(strVal(p, "shortLink"), cfg.APIURL); slug != "" {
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

	if remoteLinks, err := rt.sinkListAllLinks(ctx, cfg); err != nil {
		summary.addError("拉取 Sink 短链列表失败: " + err.Error())
	} else {
		for _, item := range remoteLinks {
			if _, ok := commentTargets[item.Comment]; ok {
				slugsToDelete[item.Slug] = struct{}{}
				continue
			}
			if matchSubscriptionURL(item.URL, subPath, allIdentifiers) {
				slugsToDelete[item.Slug] = struct{}{}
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
			_ = rt.data.DeleteProfileShortLinkBySlug(ctx, cfg.APIURL, slug)
		}
	}
	return summary
}

// syncSinkOnProfileUpdated updates all Sink short links when a profile's customId or linkId changes.
func (rt *Router) syncSinkOnProfileUpdated(ctx context.Context, before, after map[string]any) *shortLinkSyncSummary {
	if before == nil || after == nil {
		return nil
	}
	oldCustom := trimmedStr(before, "customId")
	newCustom := trimmedStr(after, "customId")
	oldLink := trimmedStr(before, "linkId")
	newLink := trimmedStr(after, "linkId")
	if strings.EqualFold(oldCustom, newCustom) && strings.EqualFold(oldLink, newLink) {
		return nil
	}

	cfg, settingsMain, ok := rt.resolveActiveSinkConfig(ctx)
	if !ok {
		return nil
	}
	subPath := normalizeSubPathSegment(settingsMain["profileToken"], "sub")
	newEffective := effectiveProfileIdentifier(after)
	if newEffective == "" {
		return nil
	}

	profileID := trimmedStr(after, "id")
	if profileID == "" {
		profileID = trimmedStr(before, "id")
	}
	commentTag := profileShortLinkComment(profileID)

	candidateIDs := append(profileIdentifiers(before), profileIdentifiers(after)...)
	summary := &shortLinkSyncSummary{Enabled: true}

	type syncTarget struct {
		slug      string
		targetURL string
		raw       map[string]any
	}
	targets := make(map[string]*syncTarget)

	// 1. Local tracked short links.
	if tracked, err := rt.data.ListProfileShortLinksByProfileIDs(ctx, []string{profileID}); err == nil {
		for _, rec := range tracked {
			if rec.APIURL != "" && !strings.EqualFold(rec.APIURL, cfg.APIURL) {
				continue
			}
			if rec.Slug != "" {
				targets[rec.Slug] = &syncTarget{
					slug:      rec.Slug,
					targetURL: rec.TargetURL,
				}
			}
		}
	}

	// 2. Profile's primary shortLink field (if not already tracked).
	for _, sl := range []string{strVal(before, "shortLink"), strVal(after, "shortLink")} {
		if slug := extractSlugFromShortURL(sl, cfg.APIURL); slug != "" {
			if _, exists := targets[slug]; !exists {
				targets[slug] = &syncTarget{slug: slug}
			}
		}
	}

	// 3. Remote Sink links (matches comment tag or subscription URL; also enriches raw metadata).
	if remoteLinks, err := rt.sinkListAllLinks(ctx, cfg); err != nil {
		summary.addError("拉取 Sink 短链列表失败: " + err.Error())
	} else {
		for _, item := range remoteLinks {
			if existing, tracked := targets[item.Slug]; tracked {
				existing.raw = item.Raw
				if item.URL != "" {
					existing.targetURL = item.URL
				}
				continue
			}
			if (commentTag != "" && item.Comment == commentTag) || matchSubscriptionURL(item.URL, subPath, candidateIDs) {
				targets[item.Slug] = &syncTarget{
					slug:      item.Slug,
					targetURL: item.URL,
					raw:       item.Raw,
				}
			}
		}
	}

	for _, t := range targets {
		if t.targetURL == "" {
			if queried, err := rt.sinkQueryLink(ctx, cfg, t.slug); err == nil && queried != nil {
				t.raw = queried
				t.targetURL = trimmedStr(queried, "url")
			}
		}
		if t.targetURL == "" {
			continue
		}
		nextURL, changed := rewriteSubscriptionURL(t.targetURL, subPath, subPath, candidateIDs, newEffective)
		if !changed {
			continue
		}
		summary.Matched++
		if err := rt.sinkEditLink(ctx, cfg, t.slug, nextURL, t.raw); err != nil {
			summary.Failed++
			summary.addError(err.Error())
		} else {
			summary.Updated++
			_ = rt.data.UpsertProfileShortLink(ctx, repo.ProfileShortLinkRecord{
				ProfileID: profileID,
				Slug:      t.slug,
				ShortURL:  cfg.APIURL + "/" + t.slug,
				TargetURL: nextURL,
				APIURL:    cfg.APIURL,
			})
		}
	}

	return summary
}

// syncSinkOnSettingsUpdated updates Sink short links when global profileToken or myToken changes.
func (rt *Router) syncSinkOnSettingsUpdated(ctx context.Context, oldSettings, newSettings map[string]any) *shortLinkSyncSummary {
	oldSubPath := normalizeSubPathSegment(oldSettings["profileToken"], "sub")
	newSubPath := normalizeSubPathSegment(newSettings["profileToken"], "sub")
	oldMyToken := trimmedStr(oldSettings, "myToken")
	newMyToken := trimmedStr(newSettings, "myToken")

	subPathChanged := oldSubPath != newSubPath
	myTokenChanged := oldMyToken != "" && oldMyToken != "auto" && newMyToken != "" && newMyToken != "auto" && oldMyToken != newMyToken
	if !subPathChanged && !myTokenChanged {
		return nil
	}

	cfg, ok := extractActiveSinkConfig(newSettings)
	if !ok {
		return nil
	}
	summary := &shortLinkSyncSummary{Enabled: true}

	profiles, _ := rt.data.ListProfiles(ctx)
	profileIDs := make([]string, 0, len(profiles)*3)
	for _, p := range profiles {
		profileIDs = append(profileIDs, profileIdentifiers(p)...)
	}

	type syncTarget struct {
		slug      string
		profileID string
		targetURL string
		raw       map[string]any
	}
	targets := make(map[string]*syncTarget)

	if tracked, err := rt.data.ListAllProfileShortLinks(ctx); err == nil {
		for _, rec := range tracked {
			if rec.APIURL != "" && !strings.EqualFold(rec.APIURL, cfg.APIURL) {
				continue
			}
			if rec.Slug != "" {
				targets[rec.Slug] = &syncTarget{
					slug:      rec.Slug,
					profileID: rec.ProfileID,
					targetURL: rec.TargetURL,
				}
			}
		}
	}

	if remoteLinks, err := rt.sinkListAllLinks(ctx, cfg); err != nil {
		summary.addError("拉取 Sink 短链列表失败: " + err.Error())
	} else {
		for _, item := range remoteLinks {
			if existing, ok := targets[item.Slug]; ok {
				existing.raw = item.Raw
				if item.URL != "" {
					existing.targetURL = item.URL
				}
				continue
			}
			isManagedComment := strings.HasPrefix(item.Comment, sinkProfileCommentPrefix)
			isGlobalMatch := oldMyToken != "" && oldMyToken != "auto" && matchSubscriptionURL(item.URL, oldSubPath, []string{oldMyToken})
			isProfileMatch := subPathChanged && matchSubscriptionURL(item.URL, oldSubPath, profileIDs)
			if isManagedComment || isGlobalMatch || isProfileMatch {
				pid := ""
				if isManagedComment {
					pid = strings.TrimPrefix(item.Comment, sinkProfileCommentPrefix)
				}
				targets[item.Slug] = &syncTarget{
					slug:      item.Slug,
					profileID: pid,
					targetURL: item.URL,
					raw:       item.Raw,
				}
			}
		}
	}

	for _, t := range targets {
		if t.targetURL == "" {
			continue
		}
		var nextURL string
		var changed bool
		if oldMyToken != "" && oldMyToken != "auto" && matchSubscriptionURL(t.targetURL, oldSubPath, []string{oldMyToken}) {
			targetToken := oldMyToken
			if myTokenChanged {
				targetToken = newMyToken
			}
			nextURL, changed = rewriteSubscriptionURL(t.targetURL, oldSubPath, newSubPath, []string{oldMyToken}, targetToken)
		} else if subPathChanged {
			nextURL, changed = rewriteSubscriptionURL(t.targetURL, oldSubPath, newSubPath, nil, "")
		}
		if !changed {
			continue
		}
		summary.Matched++
		if err := rt.sinkEditLink(ctx, cfg, t.slug, nextURL, t.raw); err != nil {
			summary.Failed++
			summary.addError(err.Error())
		} else {
			summary.Updated++
			if t.profileID != "" {
				_ = rt.data.UpdateProfileShortLinkTargetURL(ctx, cfg.APIURL, t.slug, nextURL)
			}
		}
	}

	return summary
}
