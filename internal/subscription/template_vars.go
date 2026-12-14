package subscription

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/wkwbk/MiHub/internal/core"
)

// TemplateVariableValues holds all 15 documented template placeholder values (and their snake/camel aliases).
type TemplateVariableValues struct {
	ProxyNames           []string
	DefaultRules         []string
	FileName             string
	TargetFormat         string
	NodeCount            int
	RegionNames          []string
	RegionGroupCounts    []string
	RegionGroupList      []string
	ProtocolNames        []string
	ProtocolGroupCounts  []string
	ProtocolGroupList    []string
	PrimaryStrategyChain []string
	AllStrategyGroups    []string
}

func dedupeNonEmptyStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

// BuildTemplateVariableValues computes all 15 template variable values from proxies, groups, fileName, and targetFormat.
func BuildTemplateVariableValues(
	proxies []*core.NodeIR,
	groups []TemplateGroup,
	fileName, targetFormat string,
) TemplateVariableValues {
	proxyNames := make([]string, 0, len(proxies))
	for _, p := range proxies {
		if p != nil && strings.TrimSpace(p.Name) != "" {
			proxyNames = append(proxyNames, strings.TrimSpace(p.Name))
		}
	}

	var regionNames, regionCounts, regionList []string
	regionSet := make(map[string]bool)
	for _, g := range groups {
		if g.Type == "url-test" && !strings.Contains(g.Name, "自动") && !regionSet[g.Name] {
			regionSet[g.Name] = true
			regionNames = append(regionNames, g.Name)
			cnt := len(g.Members)
			regionCounts = append(regionCounts, fmt.Sprintf("%s (%d)", g.Name, cnt))
			regionList = append(regionList, fmt.Sprintf("%s: %s", g.Name, strings.Join(g.Members, ", ")))
		}
	}

	var protoNames, protoCounts, protoList []string
	protoSet := make(map[string]bool)
	for _, g := range groups {
		if strings.Contains(g.Name, "节点") && !regionSet[g.Name] && !protoSet[g.Name] {
			protoSet[g.Name] = true
			protoNames = append(protoNames, g.Name)
			cnt := len(g.Members)
			protoCounts = append(protoCounts, fmt.Sprintf("%s (%d)", g.Name, cnt))
			protoList = append(protoList, fmt.Sprintf("%s: %s", g.Name, strings.Join(g.Members, ", ")))
		}
	}

	// Derive primary strategy group name for fallback MATCH rule.
	matchTarget := "DIRECT"
	for _, g := range groups {
		if strings.TrimSpace(g.Name) != "" {
			if iniMainSelectRe.MatchString(g.Name) {
				matchTarget = g.Name
				break
			}
			if matchTarget == "DIRECT" {
				matchTarget = g.Name
			}
		}
	}

	allChain := dedupeNonEmptyStrings(append(append([]string{}, regionNames...), protoNames...))
	resolvedFileName := strings.TrimSpace(fileName)
	if resolvedFileName == "" {
		resolvedFileName = "MiHub"
	}
	resolvedFormat := strings.TrimSpace(targetFormat)
	if resolvedFormat == "" {
		resolvedFormat = "clash"
	}

	return TemplateVariableValues{
		ProxyNames: proxyNames,
		DefaultRules: []string{
			"GEOIP,LAN,DIRECT",
			"GEOIP,CN,DIRECT",
			"MATCH," + matchTarget,
		},
		FileName:             resolvedFileName,
		TargetFormat:         resolvedFormat,
		NodeCount:            len(proxyNames),
		RegionNames:          regionNames,
		RegionGroupCounts:    regionCounts,
		RegionGroupList:      regionList,
		ProtocolNames:        protoNames,
		ProtocolGroupCounts:  protoCounts,
		ProtocolGroupList:    protoList,
		PrimaryStrategyChain: allChain,
		AllStrategyGroups:    allChain,
	}
}

// ExpandMemberListTemplateVar expands list-typed placeholders (such as <%proxies%> or <%region_strategy_chain%>).
func ExpandMemberListTemplateVar(token string, vars TemplateVariableValues) ([]string, bool) {
	switch strings.TrimSpace(token) {
	case "<%proxies%>", "<%proxy_list%>":
		return append([]string(nil), vars.ProxyNames...), true
	case "<%rules%>":
		return append([]string(nil), vars.DefaultRules...), true
	case "<%regionStrategyChain%>", "<%region_strategy_chain%>":
		return append([]string(nil), vars.RegionNames...), true
	case "<%protocolStrategyChain%>", "<%protocol_strategy_chain%>":
		return append([]string(nil), vars.ProtocolNames...), true
	case "<%all_strategy_groups%>", "<%allStrategyGroups%>":
		return append([]string(nil), vars.AllStrategyGroups...), true
	case "<%primary_strategy_chain%>", "<%primaryStrategyChain%>":
		return append([]string(nil), vars.PrimaryStrategyChain...), true
	case "<%region_group_names%>", "<%regionGroupNames%>":
		return append([]string(nil), vars.RegionNames...), true
	case "<%protocol_group_names%>", "<%protocolGroupNames%>":
		return append([]string(nil), vars.ProtocolNames...), true
	default:
		return nil, false
	}
}

// NewScalarTemplateReplacer builds a reusable replacer for all 15 template placeholders.
func NewScalarTemplateReplacer(vars TemplateVariableValues) *strings.Replacer {
	return strings.NewReplacer(
		"<%proxies%>", strings.Join(vars.ProxyNames, ", "),
		"<%rules%>", strings.Join(vars.DefaultRules, "\n"),
		"<%file_name%>", vars.FileName,
		"<%fileName%>", vars.FileName,
		"<%target_format%>", vars.TargetFormat,
		"<%targetFormat%>", vars.TargetFormat,
		"<%node_count%>", strconv.Itoa(vars.NodeCount),
		"<%nodeCount%>", strconv.Itoa(vars.NodeCount),
		"<%primary_strategy_chain%>", strings.Join(vars.PrimaryStrategyChain, ", "),
		"<%primaryStrategyChain%>", strings.Join(vars.PrimaryStrategyChain, ", "),
		"<%region_strategy_chain%>", strings.Join(vars.RegionNames, ", "),
		"<%regionStrategyChain%>", strings.Join(vars.RegionNames, ", "),
		"<%protocol_strategy_chain%>", strings.Join(vars.ProtocolNames, ", "),
		"<%protocolStrategyChain%>", strings.Join(vars.ProtocolNames, ", "),
		"<%all_strategy_groups%>", strings.Join(vars.AllStrategyGroups, ", "),
		"<%allStrategyGroups%>", strings.Join(vars.AllStrategyGroups, ", "),
		"<%region_group_names%>", strings.Join(vars.RegionNames, ", "),
		"<%regionGroupNames%>", strings.Join(vars.RegionNames, ", "),
		"<%region_group_counts%>", strings.Join(vars.RegionGroupCounts, ", "),
		"<%regionGroupCounts%>", strings.Join(vars.RegionGroupCounts, ", "),
		"<%region_group_list%>", strings.Join(vars.RegionGroupList, " | "),
		"<%regionGroupList%>", strings.Join(vars.RegionGroupList, " | "),
		"<%protocol_group_names%>", strings.Join(vars.ProtocolNames, ", "),
		"<%protocolGroupNames%>", strings.Join(vars.ProtocolNames, ", "),
		"<%protocol_group_counts%>", strings.Join(vars.ProtocolGroupCounts, ", "),
		"<%protocolGroupCounts%>", strings.Join(vars.ProtocolGroupCounts, ", "),
		"<%protocol_group_list%>", strings.Join(vars.ProtocolGroupList, " | "),
		"<%protocolGroupList%>", strings.Join(vars.ProtocolGroupList, " | "),
	)
}

// NewScalarTemplateExpander returns a lazy cached expansion function reusing a single *strings.Replacer across calls.
func NewScalarTemplateExpander(vars TemplateVariableValues) func(string) string {
	getReplacer := sync.OnceValue(func() *strings.Replacer {
		return NewScalarTemplateReplacer(vars)
	})
	return func(text string) string {
		if !strings.Contains(text, "<%") {
			return text
		}
		return getReplacer().Replace(text)
	}
}

// ExpandScalarTemplateVars replaces all 15 template placeholders (snake_case & camelCase) inside a string.
func ExpandScalarTemplateVars(text string, vars TemplateVariableValues) string {
	if !strings.Contains(text, "<%") {
		return text
	}
	return NewScalarTemplateReplacer(vars).Replace(text)
}
