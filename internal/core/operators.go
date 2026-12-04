package core

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// OperatorRule configures a single operator step in a node pipeline.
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
		if co := readAnySlice(m["customOrder"]); len(co) > 0 {
			k.CustomOrder = co
		}
		out = append(out, k)
	}
	return out
}

// RunOperatorChain runs the ordered operator pipeline on nodeURLs.
func RunOperatorChain(nodeURLs []string, operators []OperatorRule, ctx *OperatorContext) []string {
	if len(operators) == 0 {
		return nodeURLs
	}
	if ctx == nil {
		ctx = &OperatorContext{}
	} else {
		cpCtx := *ctx
		ctx = &cpCtx
	}
	if ctx.Target == "" {
		ctx.Target = "base64"
	}
	lowTarget := strings.ToLower(ctx.Target)
	lowUA := strings.ToLower(ctx.UserAgent)
	if !ctx.IsClash && (strings.Contains(lowTarget, "clash") || strings.Contains(lowUA, "clash") || strings.Contains(lowUA, "mihomo")) {
		ctx.IsClash = true
	}
	if !ctx.IsSurge && (strings.Contains(lowTarget, "surge") || strings.Contains(lowUA, "surge")) {
		ctx.IsSurge = true
	}
	if !ctx.IsQuanX && (strings.Contains(lowTarget, "quanx") || strings.Contains(lowUA, "quantumult")) {
		ctx.IsQuanX = true
	}
	if !ctx.IsLoon && (strings.Contains(lowTarget, "loon") || strings.Contains(lowUA, "loon")) {
		ctx.IsLoon = true
	}
	if !ctx.IsShadowrocket && (strings.Contains(lowTarget, "shadowrocket") || strings.Contains(lowUA, "shadowrocket")) {
		ctx.IsShadowrocket = true
	}
	if !ctx.IsSingBox && (strings.Contains(lowTarget, "singbox") || strings.Contains(lowTarget, "sing-box") || strings.Contains(lowUA, "sing-box") || strings.Contains(lowUA, "sfa") || strings.Contains(lowUA, "sfi")) {
		ctx.IsSingBox = true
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
				nameIgnoreEmoji := true
				if b, ok := params["nameIgnoreEmoji"].(bool); ok {
					nameIgnoreEmoji = b
				}
				cmp := MakeComparator(sortKeys, nameIgnoreEmoji)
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
				if po := readAnySlice(pref["protocolOrder"]); len(po) > 0 {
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

// ConvertLegacyNodeTransformToOperators converts a legacy `nodeTransform` config map
// into an equivalent ordered slice of OperatorRule steps for migration to `operators`.
func ConvertLegacyNodeTransformToOperators(nt map[string]any) []OperatorRule {
	if nt == nil || nt["enabled"] != true {
		return nil
	}

	var ops []OperatorRule
	nextID := func(prefix string) string {
		return prefix + "-" + strconv.Itoa(len(ops)+1)
	}

	enableEmoji := true
	if b, ok := nt["enableEmoji"].(bool); ok {
		enableEmoji = b
	}

	// Stage 1: Filter
	if filterCfg, ok := nt["filter"].(map[string]any); ok && filterCfg != nil {
		filterParams := make(map[string]any)
		for _, k := range []string{"include", "exclude", "protocols", "regions", "useless"} {
			if sub, ok := filterCfg[k].(map[string]any); ok && sub["enabled"] == true {
				filterParams[k] = sub
			}
		}
		if len(filterParams) > 0 {
			ops = append(ops, OperatorRule{
				ID:     nextID("filter"),
				Type:   "filter",
				Params: filterParams,
			})
		}
		if fScriptCfg, ok := filterCfg["script"].(map[string]any); ok && fScriptCfg["enabled"] == true {
			if expr := strings.TrimSpace(anyToString(fScriptCfg["expression"])); expr != "" {
				ops = append(ops, OperatorRule{
					ID:   nextID("script"),
					Type: "script",
					Params: map[string]any{
						"action":     "filter",
						"expression": expr,
					},
				})
			}
		}
	}

	renameCfg, _ := nt["rename"].(map[string]any)

	// Stage 2: Regex Rename
	if rRegexCfg, ok := renameCfg["regex"].(map[string]any); ok && rRegexCfg["enabled"] == true {
		if rules := normalizeRules(rRegexCfg["rules"]); len(rules) > 0 {
			ops = append(ops, OperatorRule{
				ID:   nextID("rename"),
				Type: "rename",
				Params: map[string]any{
					"regex": rRegexCfg,
				},
			})
		}
	}

	// Stage 3: Dedup
	if dedupCfg, ok := nt["dedup"].(map[string]any); ok && dedupCfg["enabled"] == true {
		mode := "serverPort"
		if anyToString(dedupCfg["mode"]) == "url" {
			mode = "url"
		}
		includeProtocol, _ := dedupCfg["includeProtocol"].(bool)
		params := map[string]any{
			"mode":            mode,
			"includeProtocol": includeProtocol,
		}
		if pref, ok := dedupCfg["prefer"].(map[string]any); ok && len(pref) > 0 {
			params["prefer"] = pref
		}
		ops = append(ops, OperatorRule{
			ID:     nextID("dedup"),
			Type:   "dedup",
			Params: params,
		})
	}

	// Stage 4: Script Rename
	if rScriptCfg, ok := renameCfg["script"].(map[string]any); ok && rScriptCfg["enabled"] == true {
		if expr := strings.TrimSpace(anyToString(rScriptCfg["expression"])); expr != "" {
			tpl := expr
			if !strings.ContainsRune(tpl, '{') {
				tpl = "{" + tpl + "}"
			}
			ops = append(ops, OperatorRule{
				ID:   nextID("script"),
				Type: "script",
				Params: map[string]any{
					"action":   "rename",
					"template": tpl,
				},
			})
		}
	}

	// Stage 5: Template Rename
	if rTplCfg, ok := renameCfg["template"].(map[string]any); ok && rTplCfg["enabled"] == true {
		tplCopy := make(map[string]any, len(rTplCfg)+2)
		for k, v := range rTplCfg {
			tplCopy[k] = v
		}
		if anyToString(tplCopy["template"]) == "" {
			tplCopy["template"] = "{emoji}{region}-{protocol}-{index}"
		}
		if anyToString(firstNonNil(tplCopy["indexScope"], tplCopy["scope"])) == "" {
			tplCopy["indexScope"] = "regionProtocol"
		}
		tplCopy["enableEmoji"] = enableEmoji
		ops = append(ops, OperatorRule{
			ID:   nextID("rename"),
			Type: "rename",
			Params: map[string]any{
				"template": tplCopy,
			},
		})
	}

	// Stage 6: Sort
	if sortCfg, ok := nt["sort"].(map[string]any); ok && sortCfg["enabled"] == true {
		keys := sortCfg["keys"]
		if len(parseSortKeys(keys)) == 0 {
			reg := make([]any, len(defaultSortRegionOrder))
			for i, s := range defaultSortRegionOrder {
				reg[i] = s
			}
			pro := make([]any, len(defaultSortProtocolOrder))
			for i, s := range defaultSortProtocolOrder {
				pro[i] = s
			}
			keys = []any{
				map[string]any{"key": "region", "order": "asc", "customOrder": reg},
				map[string]any{"key": "protocol", "order": "asc", "customOrder": pro},
				map[string]any{"key": "name", "order": "asc"},
			}
		}
		nameIgnoreEmoji := true
		if b, ok := sortCfg["nameIgnoreEmoji"].(bool); ok {
			nameIgnoreEmoji = b
		}
		ops = append(ops, OperatorRule{
			ID:   nextID("sort"),
			Type: "sort",
			Params: map[string]any{
				"keys":            keys,
				"nameIgnoreEmoji": nameIgnoreEmoji,
			},
		})
	}

	return ops
}

func readAnySlice(v any) []any {
	switch arr := v.(type) {
	case []any:
		return arr
	case []string:
		out := make([]any, len(arr))
		for i, s := range arr {
			out[i] = s
		}
		return out
	case []int:
		out := make([]any, len(arr))
		for i, n := range arr {
			out[i] = n
		}
		return out
	default:
		return nil
	}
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
