package core

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// OperatorRule mirrors OperatorRule from packages/core/src/types.ts.
type OperatorRule struct {
	ID      string         `json:"id,omitempty"`
	Type    string         `json:"type"`
	Enabled *bool          `json:"enabled,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
}

// OperatorContext provides runtime context and metadata lookup for RunOperatorChain.
type OperatorContext struct {
	SubName           string
	UserAgent         string
	Target            string
	NodeMetadataByURL map[string]map[string]any
	IsClash           bool
	IsSurge           bool
	IsQuanX           bool
	IsLoon            bool
	IsShadowrocket    bool
	IsSingBox         bool
}

// OperatorSortKey configures one sort criterion.
type OperatorSortKey struct {
	Key         string
	Order       string
	CustomOrder []any
}

// RegexRule configures a single match or rename regex rule.
type RegexRule struct {
	Pattern     string
	Replacement string
	Flags       string
}

// NodeRecord stores parsed node metadata and transient state across operators.
type NodeRecord struct {
	URL          string
	Protocol     string
	Name         string
	OriginalName string
	Region       string
	RegionZh     string
	RegionCode   string
	Emoji        string
	Server       string
	Port         string
	SubName      string
	Index        int
	Tags         []string
	Tag          string
	Metadata     *NodeIRMetadata
	RegexGroups  map[string]string
	ExtraFields  map[string]any
}

var (
	asciiCode23Re   = regexp.MustCompile(`^[A-Za-z]{2,3}$`)
	hasCJKRe        = regexp.MustCompile(`[\x{4e00}-\x{9fff}]`)
	leadFlagRe      = regexp.MustCompile(`^[\x{1F1E6}-\x{1F1FF}]{2}\s*`)
	templateTokenRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)(?::([a-zA-Z0-9]+))?\}`)
	ipv4StrictRe    = regexp.MustCompile(`^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$`)
	uselessBodyRe   = regexp.MustCompile(`(?i)(?:流量剩余|剩余流量|已用流量|总流量|套餐到期|到期时间|过期时间|订阅已失效|订阅已到期|已过期|官网|群组|频道|联系客服|测试节点|回车更新|点击订阅|剩余套餐|订阅信息)`)
	uselessLocalRe  = regexp.MustCompile(`(?i)(?:流量剩余|剩余流量|订阅已失效|订阅已到期|已过期|到期提醒|到期时间|套餐到期|过期时间)`)

	defaultSortRegionOrder   = []string{"香港", "台湾", "日本", "新加坡", "美国", "韩国", "英国", "德国", "法国", "加拿大"}
	defaultSortProtocolOrder = []string{"vless", "trojan", "vmess", "hysteria2", "ss", "ssr", "anytls"}

	regionCodeToZh = buildRegionCodeToZhMap()
	regionZhToCode = buildZhToCodeMap()
)

func buildRegionCodeToZhMap() map[string]string {
	m := make(map[string]string)
	for _, entry := range regionKeywords {
		for _, kw := range entry.Keywords {
			code := strings.TrimSpace(kw)
			if asciiCode23Re.MatchString(code) {
				upper := strings.ToUpper(code)
				if _, exists := m[upper]; !exists {
					m[upper] = entry.Region
				}
			}
		}
	}
	if gb, ok := m["GB"]; ok {
		if _, exists := m["UK"]; !exists {
			m["UK"] = gb
		}
	}
	return m
}

func buildZhToCodeMap() map[string]string {
	m := make(map[string]string)
	for _, entry := range regionKeywords {
		for _, kw := range entry.Keywords {
			code := strings.TrimSpace(kw)
			if asciiCode23Re.MatchString(code) {
				m[entry.Region] = strings.ToUpper(code)
				break
			}
		}
	}
	return m
}

func toRegionCode(zhRegion string) string {
	region := strings.TrimSpace(zhRegion)
	if region == "" {
		return ""
	}
	if asciiCode23Re.MatchString(region) {
		return strings.ToUpper(region)
	}
	if code, ok := regionZhToCode[region]; ok {
		return code
	}
	return region
}

func toRegionZh(value string) string {
	region := strings.TrimSpace(value)
	if region == "" {
		return ""
	}
	if hasCJKRe.MatchString(region) {
		return region
	}
	if zh, ok := regionCodeToZh[strings.ToUpper(region)]; ok {
		return zh
	}
	return region
}

func normalizeOperatorProto(p any) string {
	lower := strings.ToLower(anyToString(p))
	switch lower {
	case "hy2":
		return "hysteria2"
	case "hy":
		return "hysteria"
	case "socks5":
		return "socks"
	}
	return lower
}

func normalizeLegacyProto(p any) string {
	lower := strings.ToLower(strings.TrimSpace(anyToString(p)))
	if lower == "" {
		lower = "unknown"
	}
	if lower == "hy" || lower == "hy2" || lower == "hysteria" {
		return "hysteria2"
	}
	return lower
}

func normalizeRules(rules any) []RegexRule {
	if rules == nil {
		return nil
	}
	switch tv := rules.(type) {
	case string:
		var out []RegexRule
		for _, line := range strings.Split(strings.ReplaceAll(tv, "\r\n", "\n"), "\n") {
			t := strings.TrimSpace(line)
			if t != "" {
				out = append(out, RegexRule{Pattern: t, Flags: "i"})
			}
		}
		return out
	case []string:
		var out []RegexRule
		for _, s := range tv {
			for _, part := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
				t := strings.TrimSpace(part)
				if t != "" {
					out = append(out, RegexRule{Pattern: t, Flags: "i"})
				}
			}
		}
		return out
	case []any:
		var out []RegexRule
		for _, item := range tv {
			switch r := item.(type) {
			case string:
				for _, part := range strings.Split(strings.ReplaceAll(r, "\r\n", "\n"), "\n") {
					t := strings.TrimSpace(part)
					if t != "" {
						out = append(out, RegexRule{Pattern: t, Flags: "i"})
					}
				}
			case map[string]any:
				if pat, ok := r["pattern"].(string); ok && pat != "" {
					out = append(out, RegexRule{
						Pattern:     pat,
						Replacement: anyToString(r["replacement"]),
						Flags:       anyToString(r["flags"]),
					})
				}
			}
		}
		return out
	}
	return nil
}

// EnsureRegionInfo computes regionCode/regionZh/emoji if regionZh is currently empty.
func EnsureRegionInfo(r *NodeRecord, enableEmoji bool) *NodeRecord {
	if r == nil || r.RegionZh != "" {
		return r
	}
	regionZh := ExtractNodeRegion(r.Name)
	var regionCode string
	if r.ExtraFields != nil {
		if rc := anyToString(r.ExtraFields["regionCode"]); rc != "" {
			regionCode = rc
		}
		if rz := anyToString(r.ExtraFields["regionZh"]); rz != "" {
			regionZh = rz
		}
	}
	if regionZh == "其他" && r.Server != "" {
		regionZh = ExtractNodeRegion(r.Server)
	}
	if regionCode == "" {
		regionCode = toRegionCode(regionZh)
	}
	emoji := ""
	if enableEmoji {
		emoji = GetRegionEmoji(regionZh)
	}
	cp := *r
	cp.Region = regionCode
	cp.RegionZh = regionZh
	cp.RegionCode = regionCode
	cp.Emoji = emoji
	return &cp
}

// MatchesRegexRules checks if name matches any safe regex rule in rules.
func MatchesRegexRules(name string, rules []RegexRule) bool {
	for _, rule := range rules {
		if rule.Pattern == "" {
			continue
		}
		if !IsSafeUserRegexPattern(rule.Pattern, 512) {
			continue
		}
		fl := rule.Flags
		if fl == "" {
			fl = "i"
		}
		re, err := CompileUserRegex(rule.Pattern, fl)
		if err != nil {
			continue
		}
		if UserRegexMatch(re, name) {
			return true
		}
	}
	return false
}

// ApplyRegexRename applies regex rules in sequence and captures groups onto record.RegexGroups.
func ApplyRegexRename(name string, rules []RegexRule, record *NodeRecord) string {
	res := name
	var groups map[string]string
	if record != nil && record.RegexGroups != nil {
		groups = record.RegexGroups
	} else {
		groups = make(map[string]string)
	}

	for _, rule := range rules {
		if rule.Pattern == "" {
			continue
		}
		if !IsSafeUserRegexPattern(rule.Pattern, 512) {
			continue
		}
		fl := rule.Flags
		if fl == "" {
			fl = "gi"
		}
		next, captured, ok := UserRegexReplace(rule.Pattern, fl, res, rule.Replacement)
		if !ok {
			continue
		}
		for k, v := range captured {
			groups[k] = v
		}
		res = next
	}

	if record != nil {
		record.RegexGroups = groups
	}
	return strings.TrimSpace(res)
}

func applyTemplateModifier(key string, val any, modifier string, record *NodeRecord) string {
	s := anyToString(val)
	switch modifier {
	case "UPPER":
		return strings.ToUpper(s)
	case "lower":
		return strings.ToLower(s)
	case "Title":
		if s == "" {
			return ""
		}
		runes := []rune(s)
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes)
	case "zh":
		if key == "region" && record != nil && record.RegionZh != "" {
			return record.RegionZh
		}
		if key == "region" {
			return toRegionZh(s)
		}
		return s
	default:
		if key == "index" && digitsOnlyRe.MatchString(modifier) {
			width, _ := strconv.Atoi(modifier)
			numStr := anyToString(val)
			if len(numStr) < width {
				return strings.Repeat("0", width-len(numStr)) + numStr
			}
			return numStr
		}
		return s
	}
}

// RenderTemplate renders `{var}` and `{var:MODIFIER}` including regex capture groups `{g1}` / `{g_name}`.
func RenderTemplate(template string, vars map[string]any, record *NodeRecord) string {
	out := templateTokenRe.ReplaceAllStringFunc(template, func(tok string) string {
		m := templateTokenRe.FindStringSubmatch(tok)
		key := m[1]
		mod := m[2]

		var val any
		found := false
		if vars != nil {
			val, found = vars[key]
		}
		if !found && strings.HasPrefix(key, "g") && record != nil && record.RegexGroups != nil {
			gKey := key[1:]
			if strings.HasPrefix(gKey, "_") {
				gKey = gKey[1:]
			}
			if gv, ok := record.RegexGroups[gKey]; ok {
				val = gv
				found = true
			}
		}
		if !found || val == nil {
			return ""
		}
		if mod != "" {
			return applyTemplateModifier(key, val, mod, record)
		}
		return anyToString(val)
	})
	return strings.TrimSpace(out)
}

func resolveRecordSubName(r *NodeRecord, ctx *OperatorContext) string {
	if r != nil && r.SubName != "" {
		return r.SubName
	}
	if r != nil && r.ExtraFields != nil {
		if s, ok := r.ExtraFields["subName"].(string); ok {
			return s
		}
	}
	if ctx != nil {
		return ctx.SubName
	}
	return ""
}

func recordToDSLMap(r *NodeRecord, idx int, ctx *OperatorContext) map[string]any {
	m := map[string]any{
		"name":         r.Name,
		"originalName": r.OriginalName,
		"protocol":     r.Protocol,
		"region":       r.Region,
		"regionZh":     r.RegionZh,
		"regionCode":   r.RegionCode,
		"emoji":        r.Emoji,
		"server":       r.Server,
		"port":         r.Port,
		"index":        idx,
		"subName":      resolveRecordSubName(r, ctx),
		"regionAlias":  safeRegionAlias(r.RegionZh, r.Region),
		"protocolAlias": safeProtocolAlias(r.Protocol),
	}
	if ctx != nil && ctx.Target != "" {
		m["target"] = ctx.Target
	}
	for k, v := range r.ExtraFields {
		if _, exists := m[k]; !exists {
			m[k] = v
		}
	}
	return m
}

func safeRegionAlias(regionZh, region string) string {
	val := regionZh
	if val == "" {
		val = region
	}
	rz := toRegionZh(val)
	switch rz {
	case "香港":
		return "HK"
	case "台湾":
		return "TW"
	case "日本":
		return "JP"
	case "新加坡":
		return "SG"
	case "美国":
		return "US"
	case "韩国":
		return "KR"
	case "英国":
		return "UK"
	}
	return toRegionCode(rz)
}

func safeProtocolAlias(proto string) string {
	p := normalizeLegacyProto(proto)
	if p == "hysteria2" {
		return "hy2"
	}
	if p == "shadowsocks" {
		return "ss"
	}
	return p
}

// NodeURLsToRecords converts share URI strings into structured NodeRecords.
func NodeURLsToRecords(nodeURLs []string, ensureRegion, enableEmoji bool) []*NodeRecord {
	res := make([]*NodeRecord, 0, len(nodeURLs))
	for _, raw := range nodeURLs {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		info := ParseNodeInfo(t)
		meta := ExtractNodeMetadata(info.Name)
		rec := &NodeRecord{
			URL:          t,
			Protocol:     info.Protocol,
			Name:         info.Name,
			OriginalName: info.Name,
			Server:       info.Server,
			Port:         info.Port,
			Tags:         meta.Tags,
			Metadata:     &meta,
		}
		if ensureRegion {
			rec = EnsureRegionInfo(rec, enableEmoji)
		}
		res = append(res, rec)
	}
	return res
}

// RecordsToNodeURLs writes modified NodeRecord names back to their URIs when changed.
func RecordsToNodeURLs(records []*NodeRecord) []string {
	out := make([]string, len(records))
	for i, r := range records {
		if r.Name != "" && r.Name != r.OriginalName {
			out[i] = SetNodeName(r.URL, r.Name)
		} else {
			out[i] = r.URL
		}
	}
	return out
}

func stripSingleLeadingEmoji(name string) string {
	return strings.TrimSpace(leadFlagRe.ReplaceAllString(name, ""))
}

// MakeComparator builds a deterministic comparison function for sorting NodeRecords.
func MakeComparator(keys []OperatorSortKey, nameIgnoreEmoji bool) func(a, b *NodeRecord) int {
	customOrderMaps := make([]map[string]int, len(keys))
	type compiledRegex struct {
		re    *regexp2.Regexp
		index int
	}
	customRegexLists := make([][]compiledRegex, len(keys))
	regexCaches := make([]map[string]int, len(keys))

	for i, k := range keys {
		if k.Key == "regex" {
			var list []compiledRegex
			for idx, rawItem := range k.CustomOrder {
				var pat, rawFlags string
				switch tv := rawItem.(type) {
				case string:
					pat = strings.TrimSpace(tv)
					rawFlags = "i"
				case map[string]any:
					pat = strings.TrimSpace(anyToString(tv["pattern"]))
					rawFlags = anyToString(tv["flags"])
					if rawFlags == "" {
						rawFlags = "i"
					}
				}
				if pat == "" {
					continue
				}
				fl := strings.ReplaceAll(strings.ReplaceAll(rawFlags, "g", ""), "y", "")
				if re, err := CompileUserRegex(pat, fl); err == nil {
					list = append(list, compiledRegex{re: re, index: idx})
				}
			}
			customRegexLists[i] = list
			if len(list) > 0 {
				regexCaches[i] = make(map[string]int)
			}
			continue
		}

		var orderStrs []string
		if len(k.CustomOrder) > 0 {
			for _, item := range k.CustomOrder {
				orderStrs = append(orderStrs, anyToString(item))
			}
		} else if k.Key == "region" {
			orderStrs = defaultSortRegionOrder
		} else if k.Key == "protocol" {
			orderStrs = defaultSortProtocolOrder
		}
		if len(orderStrs) > 0 {
			m := make(map[string]int, len(orderStrs))
			for idx, s := range orderStrs {
				m[s] = idx
			}
			customOrderMaps[i] = m
		}
	}

	collator := collate.New(language.Und, collate.Numeric, collate.Loose)
	cmpStr := func(a, b string) int {
		return collator.CompareString(a, b)
	}
	cmpNum := func(a, b string) int {
		an, okA := anyToFiniteFloat(a)
		bn, okB := anyToFiniteFloat(b)
		if !okA && !okB {
			return 0
		}
		if !okA {
			return 1
		}
		if !okB {
			return -1
		}
		if an < bn {
			return -1
		}
		if an > bn {
			return 1
		}
		return 0
	}
	cmpIP := func(a, b string) int {
		ma := ipv4StrictRe.FindStringSubmatch(a)
		mb := ipv4StrictRe.FindStringSubmatch(b)
		if ma != nil && mb != nil {
			for idx := 1; idx <= 4; idx++ {
				ai, _ := strconv.Atoi(ma[idx])
				bi, _ := strconv.Atoi(mb[idx])
				if ai != bi {
					if ai < bi {
						return -1
					}
					return 1
				}
			}
			return 0
		}
		if ma != nil {
			return -1
		}
		if mb != nil {
			return 1
		}
		return cmpStr(a, b)
	}

	getRegexIdx := func(name string, keyIdx int, list []compiledRegex) int {
		cache := regexCaches[keyIdx]
		if cache != nil {
			if c, ok := cache[name]; ok {
				return c
			}
		}
		matchedIdx := math.MaxInt
		for _, item := range list {
			if UserRegexMatch(item.re, name) {
				matchedIdx = item.index
				break
			}
		}
		if cache != nil {
			cache[name] = matchedIdx
		}
		return matchedIdx
	}

	return func(ra, rb *NodeRecord) int {
		for i, k := range keys {
			if k.Key == "" {
				continue
			}
			order := 1
			if strings.EqualFold(k.Order, "desc") {
				order = -1
			}
			orderMap := customOrderMaps[i]

			switch k.Key {
			case "regex":
				list := customRegexLists[i]
				if len(list) == 0 {
					continue
				}
				raIdx := getRegexIdx(ra.Name, i, list)
				rbIdx := getRegexIdx(rb.Name, i, list)
				if raIdx != rbIdx {
					if raIdx < rbIdx {
						return -1
					}
					return 1
				}
				continue
			case "name":
				va, vb := ra.Name, rb.Name
				if nameIgnoreEmoji {
					va = stripSingleLeadingEmoji(va)
					vb = stripSingleLeadingEmoji(vb)
				}
				if c := cmpStr(va, vb); c != 0 {
					return c * order
				}
				continue
			case "region":
				va := ra.RegionZh
				if va == "" {
					va = ra.Region
				}
				vb := rb.RegionZh
				if vb == "" {
					vb = rb.Region
				}
				if orderMap != nil {
					ia, okA := orderMap[va]
					if !okA {
						ia = math.MaxInt
					}
					ib, okB := orderMap[vb]
					if !okB {
						ib = math.MaxInt
					}
					if ia != ib {
						if ia < ib {
							return -1 * order
						}
						return 1 * order
					}
				}
				if c := cmpStr(va, vb); c != 0 {
					return c * order
				}
				continue
			case "tag":
				var ta, tb string
				if len(ra.Tags) > 0 {
					ta = ra.Tags[0]
				} else {
					ta = ra.Tag
				}
				if len(rb.Tags) > 0 {
					tb = rb.Tags[0]
				} else {
					tb = rb.Tag
				}
				if c := cmpStr(ta, tb); c != 0 {
					return c * order
				}
				continue
			case "port":
				if c := cmpNum(ra.Port, rb.Port); c != 0 {
					return c * order
				}
				continue
			case "server":
				if c := cmpIP(ra.Server, rb.Server); c != 0 {
					return c * order
				}
				continue
			default:
				va := recordFieldString(ra, k.Key)
				vb := recordFieldString(rb, k.Key)
				if orderMap != nil {
					ia, okA := orderMap[va]
					if !okA {
						ia = math.MaxInt
					}
					ib, okB := orderMap[vb]
					if !okB {
						ib = math.MaxInt
					}
					if ia != ib {
						if ia < ib {
							return -1 * order
						}
						return 1 * order
					}
				}
				if c := cmpStr(va, vb); c != 0 {
					return c * order
				}
			}
		}
		return 0
	}
}

func recordFieldString(r *NodeRecord, key string) string {
	switch key {
	case "protocol":
		return r.Protocol
	case "name":
		return r.Name
	case "region":
		return r.Region
	case "regionZh":
		return r.RegionZh
	case "server":
		return r.Server
	case "port":
		return r.Port
	}
	if r.ExtraFields != nil {
		return anyToString(r.ExtraFields[key])
	}
	return ""
}

func opFilter(records []*NodeRecord, params map[string]any) []*NodeRecord {
	if params == nil {
		return records
	}
	res := append([]*NodeRecord(nil), records...)

	if inc, ok := params["include"].(map[string]any); ok && inc["enabled"] == true {
		rules := normalizeRules(inc["rules"])
		if len(rules) > 0 {
			filtered := make([]*NodeRecord, 0, len(res))
			for _, r := range res {
				enriched := EnsureRegionInfo(r, true)
				matchClean := r.Metadata != nil && r.Metadata.CleanName != "" && MatchesRegexRules(r.Metadata.CleanName, rules)
				if MatchesRegexRules(r.Name, rules) || matchClean ||
					MatchesRegexRules(enriched.RegionZh, rules) ||
					MatchesRegexRules(enriched.Region, rules) ||
					MatchesRegexRules(enriched.RegionCode, rules) {
					filtered = append(filtered, r)
				}
			}
			res = filtered
		}
	}

	if exc, ok := params["exclude"].(map[string]any); ok && exc["enabled"] == true {
		rules := normalizeRules(exc["rules"])
		if len(rules) > 0 {
			filtered := make([]*NodeRecord, 0, len(res))
			for _, r := range res {
				enriched := EnsureRegionInfo(r, true)
				matchClean := r.Metadata != nil && r.Metadata.CleanName != "" && MatchesRegexRules(r.Metadata.CleanName, rules)
				hit := MatchesRegexRules(r.Name, rules) || matchClean ||
					MatchesRegexRules(enriched.RegionZh, rules) ||
					MatchesRegexRules(enriched.Region, rules) ||
					MatchesRegexRules(enriched.RegionCode, rules)
				if !hit {
					filtered = append(filtered, r)
				}
			}
			res = filtered
		}
	}

	if protos, ok := params["protocols"].(map[string]any); ok && protos["enabled"] == true {
		if vals, ok := protos["values"].([]any); ok {
			allowed := make(map[string]bool, len(vals))
			for _, v := range vals {
				allowed[normalizeOperatorProto(v)] = true
			}
			filtered := make([]*NodeRecord, 0, len(res))
			for _, r := range res {
				if allowed[normalizeOperatorProto(r.Protocol)] {
					filtered = append(filtered, r)
				}
			}
			res = filtered
		}
	}

	if regions, ok := params["regions"].(map[string]any); ok && regions["enabled"] == true {
		if vals, ok := regions["values"].([]any); ok {
			allowed := make(map[string]bool, len(vals))
			for _, v := range vals {
				allowed[anyToString(v)] = true
			}
			filtered := make([]*NodeRecord, 0, len(res))
			for _, r := range res {
				enriched := EnsureRegionInfo(r, true)
				if allowed[enriched.RegionZh] || allowed[enriched.Region] {
					filtered = append(filtered, enriched)
				}
			}
			res = filtered
		}
	}

	return res
}

func opRename(records []*NodeRecord, params map[string]any, ctx *OperatorContext) []*NodeRecord {
	if params == nil {
		return records
	}
	res := append([]*NodeRecord(nil), records...)

	if regexCfg, ok := params["regex"].(map[string]any); ok && regexCfg["enabled"] == true {
		rules := normalizeRules(regexCfg["rules"])
		if len(rules) > 0 {
			for i, r := range res {
				enriched := EnsureRegionInfo(r, true)
				vars := map[string]any{
					"name":     r.Name,
					"protocol": r.Protocol,
					"region":   enriched.Region,
					"regionZh": enriched.RegionZh,
					"emoji":    enriched.Emoji,
					"server":   r.Server,
					"port":     r.Port,
					"subName":  resolveRecordSubName(r, ctx),
				}
				processed := make([]RegexRule, len(rules))
				for ri, rule := range rules {
					processed[ri] = rule
					if strings.ContainsRune(rule.Replacement, '{') {
						processed[ri].Replacement = RenderTemplate(rule.Replacement, vars, r)
					}
				}
				newName := ApplyRegexRename(r.Name, processed, r)
				if newName != r.Name {
					cp := *r
					cp.Name = newName
					cp.URL = SetNodeName(r.URL, newName)
					cp.Region = ""
					cp.RegionZh = ""
					cp.Emoji = ""
					res[i] = &cp
				}
			}
		}
	}

	if tplCfg, ok := params["template"].(map[string]any); ok && tplCfg["enabled"] == true {
		tplStr := anyToString(tplCfg["template"])
		if tplStr != "" {
			counters := make(map[string]int)
			scope := anyToString(firstNonNil(tplCfg["indexScope"], tplCfg["scope"]))
			if scope == "" {
				scope = "region"
			}
			offsetVal := 1
			if off, ok := anyToFiniteFloat(firstNonNil(tplCfg["offset"], tplCfg["indexStart"])); ok && off != 0 {
				offsetVal = int(off)
			}
			for i, r := range res {
				enriched := EnsureRegionInfo(r, true)
				rz := enriched.RegionZh
				if rz == "" {
					rz = "Other"
				}
				gk := "global"
				switch scope {
				case "region":
					gk = "r:" + rz
				case "protocol":
					gk = "p:" + r.Protocol
				case "regionProtocol":
					gk = "rp:" + rz + "|" + r.Protocol
				}
				counters[gk]++
				groupIdx := counters[gk]
				vars := map[string]any{
					"name":        r.Name,
					"protocol":    r.Protocol,
					"region":      enriched.Region,
					"regionZh":    enriched.RegionZh,
					"emoji":       enriched.Emoji,
					"server":      r.Server,
					"port":        r.Port,
					"subName":     resolveRecordSubName(r, ctx),
					"index":       groupIdx + offsetVal - 1,
					"globalIndex": i + offsetVal,
				}
				newName := RenderTemplate(tplStr, vars, r)
				if newName != r.Name {
					cp := *r
					cp.Name = newName
					cp.URL = SetNodeName(r.URL, newName)
					res[i] = &cp
				}
			}
		}
	}

	return res
}

func opScript(records []*NodeRecord, params map[string]any, ctx *OperatorContext) []*NodeRecord {
	var dslSteps []map[string]any
	if rawDSL, ok := params["dsl"].([]any); ok {
		for _, item := range rawDSL {
			if m, ok := item.(map[string]any); ok {
				dslSteps = append(dslSteps, m)
			}
		}
	} else if _, hasAction := params["action"]; hasAction {
		dslSteps = []map[string]any{params}
	}
	if len(dslSteps) == 0 {
		return records
	}

	res := make([]*NodeRecord, len(records))
	for i, r := range records {
		res[i] = EnsureRegionInfo(r, true)
	}

	for _, step := range dslSteps {
		action := strings.ToLower(anyToString(step["action"]))
		if action == "filter" {
			cond := DslCondition{
				Expression: anyToString(step["expression"]),
				Field:      anyToString(step["field"]),
				Value:      step["value"],
				Op:         anyToString(step["op"]),
				Flags:      anyToString(step["flags"]),
			}
			next := make([]*NodeRecord, 0, len(res))
			for idx, node := range res {
				if MatchesDslCondition(recordToDSLMap(node, idx+1, ctx), cond) {
					next = append(next, node)
				}
			}
			res = next
			continue
		}
		if action == "rename" {
			tpl := anyToString(firstNonNil(step["template"], step["expression"]))
			if tpl == "" {
				continue
			}
			for idx, node := range res {
				dslCtx := recordToDSLMap(node, idx+1, ctx)
				nextName := RenderDslTemplate(tpl, dslCtx)
				if nextName == "" {
					nextName = node.Name
				}
				if nextName == node.Name {
					continue
				}
				cp := *node
				cp.Name = nextName
				cp.URL = SetNodeName(node.URL, nextName)
				if node.Metadata != nil {
					metaCopy := *node.Metadata
					metaCopy.CleanName = nextName
					cp.Metadata = &metaCopy
				}
				res[idx] = &cp
			}
		}
	}
	return res
}

func parseSortKeys(raw any) []OperatorSortKey {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []OperatorSortKey
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		k := OperatorSortKey{
			Key:   anyToString(m["key"]),
			Order: anyToString(m["order"]),
		}
		if co, ok := m["customOrder"].([]any); ok {
			k.CustomOrder = co
		}
		out = append(out, k)
	}
	return out
}

// RunOperatorChain runs the ordered operator pipeline on nodeURLs matching operator-runner.ts.
func RunOperatorChain(nodeURLs []string, operators []OperatorRule, ctx *OperatorContext) []string {
	if len(operators) == 0 {
		return nodeURLs
	}
	if ctx == nil {
		ctx = &OperatorContext{}
	}
	records := NodeURLsToRecords(nodeURLs, false, false)

	if len(ctx.NodeMetadataByURL) > 0 {
		for _, rec := range records {
			if extra, ok := ctx.NodeMetadataByURL[rec.URL]; ok && extra != nil {
				if s, ok := extra["subName"].(string); ok {
					rec.SubName = s
				}
				if t, ok := extra["tag"].(string); ok {
					rec.Tag = t
				}
				if tags := readStringList(extra["tags"]); len(tags) > 0 {
					rec.Tags = tags
				}
				if rec.ExtraFields == nil {
					rec.ExtraFields = make(map[string]any, len(extra))
				}
				for k, v := range extra {
					rec.ExtraFields[k] = v
				}
			}
		}
	}

	for _, op := range operators {
		if op.Enabled != nil && !*op.Enabled {
			continue
		}
		params := op.Params
		if params == nil {
			params = map[string]any{}
		}
		switch op.Type {
		case "filter":
			records = opFilter(records, params)
		case "rename":
			records = opRename(records, params, ctx)
		case "script":
			records = opScript(records, params, ctx)
		case "sort":
			sortKeys := parseSortKeys(params["keys"])
			if len(sortKeys) > 0 {
				needsRegion := false
				for _, sk := range sortKeys {
					if sk.Key == "region" || sk.Key == "regionZh" {
						needsRegion = true
						break
					}
				}
				if needsRegion {
					for i, r := range records {
						records[i] = EnsureRegionInfo(r, true)
					}
				}
				cmp := MakeComparator(sortKeys, true)
				sort.SliceStable(records, func(i, j int) bool {
					return cmp(records[i], records[j]) < 0
				})
			}
		case "dedup":
			mode := "serverPort"
			if anyToString(params["mode"]) == "url" {
				mode = "url"
			}
			includeProtocol := true
			if b, ok := params["includeProtocol"].(bool); ok {
				includeProtocol = b
			}
			var protocolOrder []string
			if pref, ok := params["prefer"].(map[string]any); ok {
				if po, ok := pref["protocolOrder"].([]any); ok {
					for _, p := range po {
						protocolOrder = append(protocolOrder, normalizeOperatorProto(p))
					}
				}
			}
			getProtoRank := func(proto string) int {
				norm := normalizeOperatorProto(proto)
				for idx, p := range protocolOrder {
					if p == norm {
						return idx
					}
				}
				return math.MaxInt
			}

			var keys []string
			seen := make(map[string]*NodeRecord)
			for _, r := range records {
				hasHostPort := r.Server != "" && r.Port != ""
				var key string
				if mode == "url" || !hasHostPort {
					key = strings.SplitN(r.URL, "#", 2)[0]
				} else if includeProtocol {
					key = normalizeOperatorProto(r.Protocol) + "|" + r.Server + ":" + r.Port
				} else {
					key = r.Server + ":" + r.Port
				}
				existing, ok := seen[key]
				if !ok {
					seen[key] = r
					keys = append(keys, key)
					continue
				}
				if len(protocolOrder) > 0 {
					nextRank := getProtoRank(r.Protocol)
					exRank := getProtoRank(existing.Protocol)
					if nextRank < exRank {
						seen[key] = r
						continue
					}
					if nextRank > exRank {
						continue
					}
				}
				if len(r.Name) > len(existing.Name) {
					seen[key] = r
				}
			}
			next := make([]*NodeRecord, 0, len(keys))
			for _, k := range keys {
				next = append(next, seen[k])
			}
			records = next
		}
	}

	return RecordsToNodeURLs(records)
}

// --- Legacy Filter Rules (applyFilterRules) ---

// LegacyRuleSet holds compiled include/exclude filter rules.
type LegacyRuleSet struct {
	Protocols map[string]bool
	NameRegex *regexp2.Regexp
	HasRules  bool
}

// BuildSafeRegex compiles an OR-combined regex after enforcing pattern & total length safety.
func BuildSafeRegex(patterns []string) *regexp2.Regexp {
	if len(patterns) == 0 {
		return nil
	}
	var safe []string
	for _, p := range patterns {
		if IsSafeUserRegexPattern(p, 512) {
			safe = append(safe, p)
		}
	}
	if len(safe) == 0 {
		return nil
	}
	combined := strings.Join(safe, "|")
	if len(combined) > 2048 {
		return nil
	}
	re, err := CompileUserRegex(combined, "i")
	if err != nil {
		return nil
	}
	return re
}

// BuildRuleSet parses keep:/proto:/regex rule lines into LegacyRuleSet.
func BuildRuleSet(lines []string, stripKeepPrefix bool) LegacyRuleSet {
	protocols := make(map[string]bool)
	var patterns []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || line == "---" {
			continue
		}
		if stripKeepPrefix && strings.HasPrefix(strings.ToLower(line), "keep:") {
			line = strings.TrimSpace(line[len("keep:"):])
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "proto:") {
			rest := line[len("proto:"):]
			for _, part := range strings.Split(rest, ",") {
				if p := strings.TrimSpace(strings.ToLower(part)); p != "" {
					protocols[p] = true
				}
			}
			continue
		}
		patterns = append(patterns, line)
	}
	nameRegex := BuildSafeRegex(patterns)
	return LegacyRuleSet{
		Protocols: protocols,
		NameRegex: nameRegex,
		HasRules:  len(protocols) > 0 || nameRegex != nil,
	}
}

// FilterNodes applies a LegacyRuleSet in include or exclude mode.
func FilterNodes(nodes []string, rules LegacyRuleSet, include bool) []string {
	if !rules.HasRules {
		return nodes
	}
	out := make([]string, 0, len(nodes))
	for _, link := range nodes {
		info := ParseNodeInfo(link)
		protoHit := info.Protocol != "" && rules.Protocols[info.Protocol]
		nameHit := false
		if rules.NameRegex != nil {
			nameHit = UserRegexMatch(rules.NameRegex, info.Name) || UserRegexMatch(rules.NameRegex, info.Region)
		}
		if include {
			if protoHit || nameHit {
				out = append(out, link)
			}
		} else if !protoHit && !nameHit {
			out = append(out, link)
		}
	}
	return out
}

// ApplyFilterRules mirrors legacy-adapter.ts applyFilterRules (--- divider, keep:, proto:, regex).
func ApplyFilterRules(validNodes []string, excludeText string) []string {
	if strings.TrimSpace(excludeText) == "" {
		return validNodes
	}
	rawLines := strings.Split(strings.ReplaceAll(excludeText, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) == 0 {
		return validNodes
	}

	divIdx := -1
	for i, l := range lines {
		if l == "---" {
			divIdx = i
			break
		}
	}
	var excludeLines, keepLines []string
	if divIdx != -1 {
		for _, l := range lines[:divIdx] {
			if strings.HasPrefix(strings.ToLower(l), "keep:") {
				keepLines = append(keepLines, l)
			} else {
				excludeLines = append(excludeLines, l)
			}
		}
		keepLines = append(keepLines, lines[divIdx+1:]...)
	} else {
		for _, l := range lines {
			if strings.HasPrefix(strings.ToLower(l), "keep:") {
				keepLines = append(keepLines, l)
			} else {
				excludeLines = append(excludeLines, l)
			}
		}
	}

	excludeRules := BuildRuleSet(excludeLines, false)
	keepRules := BuildRuleSet(keepLines, true)

	res := validNodes
	if keepRules.HasRules {
		res = FilterNodes(res, keepRules, true)
	}
	if excludeRules.HasRules {
		res = FilterNodes(res, excludeRules, false)
	}
	return res
}

// --- Legacy NodeTransform Pipeline (applyNodeTransformPipeline) ---

func isUselessNode(r *NodeRecord) bool {
	if r == nil {
		return true
	}
	name := strings.TrimSpace(r.Name)
	proto := normalizeLegacyProto(r.Protocol)
	server := strings.ToLower(strings.TrimSpace(r.Server))
	port, _ := strconv.Atoi(strings.TrimSpace(r.Port))

	isVirtual := proto == "trojan" &&
		server == "127.0.0.1" &&
		port == 443 &&
		strings.Contains(r.URL, "trojan://"+virtualInfoNodePassword+"@127.0.0.1:443#") &&
		virtualInfoRe.MatchString(name)
	if isVirtual {
		return false
	}
	if name == "" {
		return true
	}
	if proto == "trojan" && server == "127.0.0.1" && uselessLocalRe.MatchString(name) {
		return true
	}
	return uselessBodyRe.MatchString(name)
}

func defaultSortKeys() []OperatorSortKey {
	reg := make([]any, len(defaultSortRegionOrder))
	for i, s := range defaultSortRegionOrder {
		reg[i] = s
	}
	pro := make([]any, len(defaultSortProtocolOrder))
	for i, s := range defaultSortProtocolOrder {
		pro[i] = s
	}
	return []OperatorSortKey{
		{Key: "region", Order: "asc", CustomOrder: reg},
		{Key: "protocol", Order: "asc", CustomOrder: pro},
		{Key: "name", Order: "asc"},
	}
}

// ApplyNodeTransformPipeline implements the 6-stage legacy transform pipeline verbatim.
func ApplyNodeTransformPipeline(nodeURLs []string, transformConfig map[string]any, ctx *OperatorContext) []string {
	if transformConfig == nil || transformConfig["enabled"] != true {
		return nodeURLs
	}

	enableEmoji := true
	if b, ok := transformConfig["enableEmoji"].(bool); ok {
		enableEmoji = b
	}

	filterCfg, _ := transformConfig["filter"].(map[string]any)
	incCfg, _ := filterCfg["include"].(map[string]any)
	excCfg, _ := filterCfg["exclude"].(map[string]any)
	protCfg, _ := filterCfg["protocols"].(map[string]any)
	regCfg, _ := filterCfg["regions"].(map[string]any)
	fScriptCfg, _ := filterCfg["script"].(map[string]any)
	uselessCfg, _ := filterCfg["useless"].(map[string]any)

	renameCfg, _ := transformConfig["rename"].(map[string]any)
	rRegexCfg, _ := renameCfg["regex"].(map[string]any)
	rScriptCfg, _ := renameCfg["script"].(map[string]any)
	rTplCfg, _ := renameCfg["template"].(map[string]any)

	dedupCfg, _ := transformConfig["dedup"].(map[string]any)
	sortCfg, _ := transformConfig["sort"].(map[string]any)

	sortEnabled := sortCfg["enabled"] == true
	nameIgnoreEmoji := true
	if b, ok := sortCfg["nameIgnoreEmoji"].(bool); ok {
		nameIgnoreEmoji = b
	}
	sortKeys := parseSortKeys(sortCfg["keys"])
	if len(sortKeys) == 0 {
		sortKeys = defaultSortKeys()
	}

	sortKeySet := make(map[string]bool)
	for _, sk := range sortKeys {
		sortKeySet[sk.Key] = true
	}

	records := NodeURLsToRecords(nodeURLs, false, false)
	if ctx != nil && ctx.SubName != "" {
		for _, r := range records {
			r.SubName = ctx.SubName
		}
	}

	fScriptExpr := strings.TrimSpace(anyToString(fScriptCfg["expression"]))
	needRegionEmoji := rTplCfg["enabled"] == true ||
		(regCfg["enabled"] == true && len(readAnySlice(regCfg["values"])) > 0) ||
		(sortEnabled && sortKeySet["region"]) ||
		(fScriptCfg["enabled"] == true && fScriptExpr != "")

	// Stage 1: Filter
	if incCfg["enabled"] == true {
		if rules := normalizeRules(incCfg["rules"]); len(rules) > 0 {
			next := make([]*NodeRecord, 0, len(records))
			for _, r := range records {
				if MatchesRegexRules(r.Name, rules) {
					next = append(next, r)
				}
			}
			records = next
		}
	}
	if excCfg["enabled"] == true {
		if rules := normalizeRules(excCfg["rules"]); len(rules) > 0 {
			next := make([]*NodeRecord, 0, len(records))
			for _, r := range records {
				if !MatchesRegexRules(r.Name, rules) {
					next = append(next, r)
				}
			}
			records = next
		}
	}
	if protCfg["enabled"] == true {
		if vals := readAnySlice(protCfg["values"]); len(vals) > 0 {
			allowed := make(map[string]bool, len(vals))
			for _, v := range vals {
				allowed[normalizeLegacyProto(v)] = true
			}
			next := make([]*NodeRecord, 0, len(records))
			for _, r := range records {
				if allowed[r.Protocol] {
					next = append(next, r)
				}
			}
			records = next
		}
	}
	if regCfg["enabled"] == true {
		if vals := readAnySlice(regCfg["values"]); len(vals) > 0 {
			allowed := make(map[string]bool, len(vals))
			for _, v := range vals {
				if rz := toRegionZh(anyToString(v)); rz != "" {
					allowed[rz] = true
				}
			}
			next := make([]*NodeRecord, 0, len(records))
			for _, r := range records {
				enriched := EnsureRegionInfo(r, enableEmoji)
				if enriched.RegionZh != "" && allowed[enriched.RegionZh] {
					next = append(next, enriched)
				}
			}
			records = next
		}
	}
	if fScriptCfg["enabled"] == true && fScriptExpr != "" {
		next := make([]*NodeRecord, 0, len(records))
		for idx, r := range records {
			cur := r
			if needRegionEmoji {
				cur = EnsureRegionInfo(r, enableEmoji)
			}
			if EvaluateDslExpression(fScriptExpr, recordToDSLMap(cur, idx+1, ctx)) {
				next = append(next, cur)
			}
		}
		records = next
	}
	if uselessCfg["enabled"] == true {
		next := make([]*NodeRecord, 0, len(records))
		for _, r := range records {
			if !isUselessNode(r) {
				next = append(next, r)
			}
		}
		records = next
	}

	// Stage 2: Regex Rename
	regexEnabled := rRegexCfg["enabled"] == true
	regexRules := normalizeRules(rRegexCfg["rules"])
	if regexEnabled && len(regexRules) > 0 {
		for i, r := range records {
			newName := ApplyRegexRename(r.Name, regexRules, r)
			if newName != r.Name {
				cp := *r
				cp.Name = newName
				cp.Region = ""
				cp.RegionZh = ""
				cp.Emoji = ""
				records[i] = &cp
			}
		}
	}

	// Stage 3: Dedup (note legacy includeProtocol defaults false; no longer-name tiebreaker)
	if dedupCfg["enabled"] == true {
		mode := "serverPort"
		if anyToString(dedupCfg["mode"]) == "url" {
			mode = "url"
		}
		if mode == "url" {
			seen := make(map[string]bool)
			next := make([]*NodeRecord, 0, len(records))
			for _, r := range records {
				if seen[r.URL] {
					continue
				}
				seen[r.URL] = true
				next = append(next, r)
			}
			records = next
		} else {
			includeProto, _ := dedupCfg["includeProtocol"].(bool)
			var protoOrder []string
			if pref, ok := dedupCfg["prefer"].(map[string]any); ok {
				for _, p := range readAnySlice(pref["protocolOrder"]) {
					protoOrder = append(protoOrder, strings.ToLower(anyToString(p)))
				}
			}
			rank := func(p string) int {
				lp := strings.ToLower(p)
				for idx, item := range protoOrder {
					if item == lp {
						return idx
					}
				}
				return math.MaxInt
			}
			var keys []string
			m := make(map[string]*NodeRecord)
			for _, r := range records {
				srv := strings.ToLower(strings.TrimSpace(r.Server))
				prt := strings.TrimSpace(r.Port)
				var k string
				if srv == "" || prt == "" {
					k = "__raw__:" + r.URL
				} else {
					base := srv + ":" + prt
					if includeProto {
						k = r.Protocol + "|" + base
					} else {
						k = base
					}
				}
				ex, ok := m[k]
				if !ok {
					m[k] = r
					keys = append(keys, k)
					continue
				}
				if len(protoOrder) > 0 && rank(r.Protocol) < rank(ex.Protocol) {
					m[k] = r
				}
			}
			next := make([]*NodeRecord, 0, len(keys))
			for _, k := range keys {
				next = append(next, m[k])
			}
			records = next
		}
	}

	if needRegionEmoji {
		for i, r := range records {
			records[i] = EnsureRegionInfo(r, enableEmoji)
		}
	}

	// Stage 4: Script Rename
	rScriptExpr := strings.TrimSpace(anyToString(rScriptCfg["expression"]))
	if rScriptCfg["enabled"] == true && rScriptExpr != "" {
		tpl := rScriptExpr
		if !strings.ContainsRune(tpl, '{') {
			tpl = "{" + tpl + "}"
		}
		for i, r := range records {
			enriched := r
			if !needRegionEmoji {
				enriched = EnsureRegionInfo(r, enableEmoji)
			}
			newName := RenderDslTemplate(tpl, recordToDSLMap(enriched, i+1, ctx))
			if newName == "" {
				newName = enriched.Name
			}
			cp := *enriched
			cp.Name = newName
			if newName != "" {
				cp.URL = SetNodeName(enriched.URL, newName)
			}
			records[i] = &cp
		}
	}

	// Stage 5: Template Rename
	if rTplCfg["enabled"] == true {
		tplStr := anyToString(rTplCfg["template"])
		if tplStr == "" {
			tplStr = "{emoji}{region}-{protocol}-{index}"
		}
		indexStart := 1
		if f, ok := anyToFiniteFloat(rTplCfg["indexStart"]); ok {
			indexStart = int(f)
		}
		indexPad := 2
		if f, ok := anyToFiniteFloat(rTplCfg["indexPad"]); ok {
			indexPad = int(f)
		}
		indexScope := anyToString(rTplCfg["indexScope"])
		if indexScope == "" {
			indexScope = "regionProtocol"
		}
		regionAlias := toStringMap(rTplCfg["regionAlias"])
		protocolAlias := toStringMap(rTplCfg["protocolAlias"])
		tplHasEmoji := strings.Contains(tplStr, "{emoji}")

		var bucketKeys []string
		buckets := make(map[string][]*NodeRecord)
		for _, r := range records {
			gk := "global"
			switch indexScope {
			case "region":
				gk = "r:" + r.Region
			case "protocol":
				gk = "p:" + r.Protocol
			case "regionProtocol":
				gk = "rp:" + r.Region + "|" + r.Protocol
			}
			if _, ok := buckets[gk]; !ok {
				bucketKeys = append(bucketKeys, gk)
			}
			buckets[gk] = append(buckets[gk], r)
		}

		for _, gk := range bucketKeys {
			curIdx := indexStart
			for _, r := range buckets[gk] {
				regText := r.Region
				if a, ok := regionAlias[r.Region]; ok {
					regText = a
				}
				proText := r.Protocol
				if a, ok := protocolAlias[r.Protocol]; ok {
					proText = a
				}
				idxStr := strconv.Itoa(curIdx)
				if indexPad > 0 && len(idxStr) < indexPad {
					idxStr = strings.Repeat("0", indexPad-len(idxStr)) + idxStr
				}
				curIdx++
				nameVal := r.Name
				if tplHasEmoji {
					nameVal = stripSingleLeadingEmoji(nameVal)
				}
				vars := map[string]any{
					"emoji":    r.Emoji,
					"region":   regText,
					"protocol": proText,
					"index":    idxStr,
					"name":     nameVal,
					"server":   r.Server,
					"port":     r.Port,
					"subName":  r.SubName,
				}
				newName := RenderTemplate(tplStr, vars, r)
				r.Name = newName
				r.URL = SetNodeName(r.URL, newName)
			}
		}
	} else if regexEnabled && len(regexRules) > 0 {
		for _, r := range records {
			if r.Name != "" {
				r.URL = SetNodeName(r.URL, r.Name)
			}
		}
	}

	// Stage 6: Sort
	if sortEnabled && len(sortKeys) > 0 {
		cmp := MakeComparator(sortKeys, nameIgnoreEmoji)
		sort.SliceStable(records, func(i, j int) bool {
			return cmp(records[i], records[j]) < 0
		})
	}

	out := make([]string, len(records))
	for i, r := range records {
		out[i] = r.URL
	}
	return out
}

// AdaptLegacyTransform bridges legacy NodeTransform config to OperatorRules.
func AdaptLegacyTransform(config map[string]any) []OperatorRule {
	if config == nil || config["enabled"] != true {
		return nil
	}
	var ops []OperatorRule
	trueVal := true

	if f, ok := config["filter"].(map[string]any); ok {
		hasFilter := false
		for _, key := range []string{"include", "exclude", "protocols", "regions", "script", "useless"} {
			if sub, ok := f[key].(map[string]any); ok && sub["enabled"] == true {
				hasFilter = true
				break
			}
		}
		if hasFilter {
			ops = append(ops, OperatorRule{ID: "legacy-filter", Type: "filter", Enabled: &trueVal, Params: f})
		}
	}
	if r, ok := config["rename"].(map[string]any); ok {
		if rx, ok := r["regex"].(map[string]any); ok && rx["enabled"] == true && len(readAnySlice(rx["rules"])) > 0 {
			ops = append(ops, OperatorRule{ID: "legacy-rename-regex", Type: "rename", Enabled: &trueVal, Params: map[string]any{"regex": rx}})
		}
		if tp, ok := r["template"].(map[string]any); ok && tp["enabled"] == true {
			tplStr := anyToString(tp["template"])
			if tplStr == "" {
				tplStr = "{emoji}{region}-{protocol}-{index}"
			}
			offset := firstNonNil(tp["indexStart"], 1)
			scope := firstNonNil(tp["indexScope"], "region")
			ops = append(ops, OperatorRule{
				ID:      "legacy-rename-template",
				Type:    "rename",
				Enabled: &trueVal,
				Params: map[string]any{
					"template": map[string]any{
						"enabled":    true,
						"template":   tplStr,
						"offset":     offset,
						"indexScope": scope,
					},
				},
			})
		}
		if rs, ok := r["script"].(map[string]any); ok && rs["enabled"] == true && anyToString(rs["expression"]) != "" {
			ops = append(ops, OperatorRule{
				ID:      "legacy-rename-script",
				Type:    "script",
				Enabled: &trueVal,
				Params: map[string]any{
					"dsl": []any{map[string]any{"action": "rename", "template": rs["expression"]}},
				},
			})
		}
	}
	if d, ok := config["dedup"].(map[string]any); ok && d["enabled"] == true {
		ops = append(ops, OperatorRule{ID: "legacy-dedup", Type: "dedup", Enabled: &trueVal, Params: d})
	}
	if s, ok := config["sort"].(map[string]any); ok && s["enabled"] == true && len(readAnySlice(s["keys"])) > 0 {
		ops = append(ops, OperatorRule{ID: "legacy-sort", Type: "sort", Enabled: &trueVal, Params: s})
	}
	return ops
}

func readAnySlice(v any) []any {
	if arr, ok := v.([]any); ok {
		return arr
	}
	return nil
}

func toStringMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok {
		return map[string]string{}
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		if s, ok := val.(string); ok {
			out[k] = s
		}
	}
	return out
}

// ParseHostPortExported exposes host:port tuple formatting (unused helper keep clean).
var _ = fmt.Sprintf
