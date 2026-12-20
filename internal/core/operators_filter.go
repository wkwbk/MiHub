package core

import (
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"
)

func normalizeOperatorProto(p any) string {
	lower := strings.ToLower(strings.TrimSpace(anyToString(p)))
	if lower == "" {
		return "unknown"
	}
	switch lower {
	case "hy", "hy2", "hysteria":
		return "hysteria2"
	case "socks5":
		return "socks"
	case "wg":
		return "wireguard"
	case "amneziawg":
		return "wireguard"
	}
	return lower
}

func compileRegexRules(rules []RegexRule) []*regexp2.Regexp {
	if len(rules) == 0 {
		return nil
	}
	compiled := make([]*regexp2.Regexp, 0, len(rules))
	for _, rule := range rules {
		if rule.Pattern == "" || !IsSafeUserRegexPattern(rule.Pattern, 512) {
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
		compiled = append(compiled, re)
	}
	return compiled
}

func matchesCompiledRegexRules(name string, compiled []*regexp2.Regexp) bool {
	for _, re := range compiled {
		if UserRegexMatch(re, name) {
			return true
		}
	}
	return false
}

func opFilter(records []*NodeRecord, params map[string]any) []*NodeRecord {
	if params == nil {
		return records
	}
	res := append([]*NodeRecord(nil), records...)

	if inc, ok := params["include"].(map[string]any); ok && inc["enabled"] == true {
		rules := normalizeRules(inc["rules"])
		if compiled := compileRegexRules(rules); len(compiled) > 0 {
			filtered := make([]*NodeRecord, 0, len(res))
			for _, r := range res {
				enriched := EnsureRegionInfo(r, true)
				if matchesCompiledRegexRules(enriched.Name, compiled) ||
					(enriched.Metadata != nil && enriched.Metadata.CleanName != "" && matchesCompiledRegexRules(enriched.Metadata.CleanName, compiled)) ||
					matchesCompiledRegexRules(enriched.RegionZh, compiled) ||
					matchesCompiledRegexRules(enriched.Region, compiled) ||
					matchesCompiledRegexRules(enriched.RegionCode, compiled) {
					filtered = append(filtered, enriched)
				}
			}
			res = filtered
		}
	}

	if exc, ok := params["exclude"].(map[string]any); ok && exc["enabled"] == true {
		rules := normalizeRules(exc["rules"])
		if compiled := compileRegexRules(rules); len(compiled) > 0 {
			filtered := make([]*NodeRecord, 0, len(res))
			for _, r := range res {
				enriched := EnsureRegionInfo(r, true)
				hit := matchesCompiledRegexRules(enriched.Name, compiled) ||
					(enriched.Metadata != nil && enriched.Metadata.CleanName != "" && matchesCompiledRegexRules(enriched.Metadata.CleanName, compiled)) ||
					matchesCompiledRegexRules(enriched.RegionZh, compiled) ||
					matchesCompiledRegexRules(enriched.Region, compiled) ||
					matchesCompiledRegexRules(enriched.RegionCode, compiled)
				if !hit {
					filtered = append(filtered, enriched)
				}
			}
			res = filtered
		}
	}

	if protos, ok := params["protocols"].(map[string]any); ok && protos["enabled"] == true {
		if vals := readAnySlice(protos["values"]); len(vals) > 0 {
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
		if vals := readAnySlice(regions["values"]); len(vals) > 0 {
			allowed := make(map[string]bool, len(vals))
			for _, v := range vals {
				s := anyToString(v)
				if s != "" {
					allowed[s] = true
				}
				if rz := toRegionZh(s); rz != "" {
					allowed[rz] = true
				}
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

	if useless, ok := params["useless"].(map[string]any); ok && useless["enabled"] == true {
		filtered := make([]*NodeRecord, 0, len(res))
		for _, r := range res {
			if !isUselessNode(r) {
				filtered = append(filtered, r)
			}
		}
		res = filtered
	}

	return res
}

// --- Legacy Filter Rules (applyFilterRules) ---

// FilterRuleSet holds compiled include/exclude filter rules.
type FilterRuleSet struct {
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

// BuildRuleSet parses keep:/proto:/regex rule lines into FilterRuleSet.
func BuildRuleSet(lines []string, stripKeepPrefix bool) FilterRuleSet {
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
	return FilterRuleSet{
		Protocols: protocols,
		NameRegex: nameRegex,
		HasRules:  len(protocols) > 0 || nameRegex != nil,
	}
}

// FilterNodes applies a FilterRuleSet in include or exclude mode.
func FilterNodes(nodes []string, rules FilterRuleSet, include bool) []string {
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

// FilterNodesIR applies a FilterRuleSet in include or exclude mode directly on NodeIRs.
func FilterNodesIR(irs []*NodeIR, rules FilterRuleSet, include bool) []*NodeIR {
	if !rules.HasRules {
		return irs
	}
	out := make([]*NodeIR, 0, len(irs))
	for _, ir := range irs {
		if ir == nil {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(ir.Protocol))
		protoHit := proto != "" && (rules.Protocols[proto] || rules.Protocols[normalizeOperatorProto(proto)])
		name := ir.Name
		region := ""
		if ir.Metadata != nil {
			region = ir.Metadata.Region
		} else {
			meta := ExtractNodeMetadata(name)
			region = meta.Region
		}
		nameHit := false
		if rules.NameRegex != nil {
			nameHit = UserRegexMatch(rules.NameRegex, name) || UserRegexMatch(rules.NameRegex, region)
		}
		if include {
			if protoHit || nameHit {
				out = append(out, ir)
			}
		} else if !protoHit && !nameHit {
			out = append(out, ir)
		}
	}
	return out
}

// ApplyFilterRulesIR applies line-based filter rules (--- divider, keep:, proto:, regex) directly to NodeIRs.
func ApplyFilterRulesIR(irs []*NodeIR, excludeText string) []*NodeIR {
	if strings.TrimSpace(excludeText) == "" {
		return irs
	}
	rawLines := strings.Split(strings.ReplaceAll(excludeText, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) == 0 {
		return irs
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

	res := irs
	if keepRules.HasRules {
		res = FilterNodesIR(res, keepRules, true)
	}
	if excludeRules.HasRules {
		res = FilterNodesIR(res, excludeRules, false)
	}
	return res
}

// ApplyFilterRules applies line-based filter rules (--- divider, keep:, proto:, regex) to node URLs.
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

func isUselessNode(r *NodeRecord) bool {
	if r == nil {
		return true
	}
	name := strings.TrimSpace(r.Name)
	proto := normalizeOperatorProto(r.Protocol)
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
