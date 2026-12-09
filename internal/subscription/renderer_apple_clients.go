package subscription

import (
	"fmt"
	"strconv"
	"strings"
)

// --- Surge, Loon, QuanX, Egern Template Renderers ---

// RenderSurgeFromTemplateModel renders a UnifiedTemplateModel to Surge INI.
func RenderSurgeFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	var proxyLines, wgSections []string
	for _, ir := range model.Proxies {
		if res := BuildSurgeProxyFromIR(ir, "template"); res != nil {
			proxyLines = append(proxyLines, res.ProxyLine)
			if res.WireguardSection != "" {
				wgSections = append(wgSections, res.WireguardSection)
			}
		}
	}
	var groupLines []string
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		rpg := RegionPolicyGroup{Name: g.Name, Type: g.Type, Options: g.Options}
		members := FilterAutoGroupMembers(g.Type, g.Members)
		groupLines = append(groupLines, FormatIniProxyGroupLine(rpg, nil, true, false, members))
	}
	var ruleLines []string
	for _, rule := range model.Rules {
		if rule.IsString {
			ruleLines = append(ruleLines, rule.Raw)
			continue
		}
		t := strings.ToUpper(rule.Type)
		if t == "" {
			continue
		}
		ext := ""
		if len(rule.Extras) > 0 {
			ext = "," + strings.Join(rule.Extras, ",")
		}
		switch t {
		case "RULE-SET":
			ruleLines = append(ruleLines, "RULE-SET,"+PinRemoteRuleUrl(rule.Value, true, isChinaClient)+","+rule.Policy+ext)
		case "MATCH", "FINAL":
			ruleLines = append(ruleLines, "FINAL,"+rule.Policy)
		case "GEOIP":
			v := rule.Value
			if v == "" {
				v = "CN"
			}
			ruleLines = append(ruleLines, "GEOIP,"+v+","+rule.Policy+ext)
		default:
			ruleLines = append(ruleLines, t+","+rule.Value+","+rule.Policy+ext)
		}
	}

	out := []string{
		"[General]",
		"loglevel = notify",
		"dns-server = 223.5.5.5, 119.29.29.29",
		"encrypted-dns-server = https://223.5.5.5/dns-query, https://120.53.53.53/dns-query",
		"skip-proxy = 127.0.0.1, 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10, localhost, *.local, elpass.app, e.crashlytics.com, captive.apple.com, ::ffff:0:0:0:0/1, ::ffff:128:0:0:0/1, fe80::/10, fc00::/7, ::1/128",
		"bypass-tun = 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10",
		"ipv6 = true",
		"ipv6-vif = auto",
		"internet-test-url = http://www.apple.com/library/test/success.html",
		"proxy-test-url = http://www.gstatic.com/generate_204",
		"test-timeout = 5",
		"",
		"[Proxy]",
	}
	out = append(out, proxyLines...)
	out = append(out, "")
	if len(wgSections) > 0 {
		out = append(out, strings.Join(wgSections, "\n\n"), "")
	}
	out = append(out, "[Proxy Group]")
	out = append(out, groupLines...)
	out = append(out, "", "[Rule]")
	out = append(out, ruleLines...)
	out = append(out, "")
	return strings.Join(out, "\n")
}

// RenderSurgeFromIniTemplate renders Surge INI from a template text and nodeList.
func RenderSurgeFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	return RenderSurgeFromTemplateModel(BuildOptimizedIniTemplateModel(templateText, nodeList, "surge&ver=4", opts), opts)
}

// RenderLoonFromTemplateModel renders a UnifiedTemplateModel to Loon INI.
func RenderLoonFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	var proxyLines, groupLines, ruleLines, remoteRuleLines []string
	for _, ir := range model.Proxies {
		if l := BuildLoonProxyLineFromIR(ir, "template"); l != "" {
			proxyLines = append(proxyLines, l)
		}
	}
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		rpg := RegionPolicyGroup{Name: g.Name, Type: g.Type, Filter: strings.Join(g.Filters, "|"), Options: g.Options}
		members := FilterAutoGroupMembers(g.Type, g.Members)
		groupLines = append(groupLines, FormatIniProxyGroupLine(rpg, nil, false, true, members))
	}
	for _, rule := range model.Rules {
		if rule.IsString {
			ruleLines = append(ruleLines, rule.Raw)
			continue
		}
		t := strings.ToUpper(rule.Type)
		if t == "RULE-SET" || rule.Source == "remote" {
			if t == "RULE-SET" && rule.Value != "" && rule.Policy != "" {
				remoteRuleLines = append(remoteRuleLines, fmt.Sprintf("%s, policy=%s, enabled=true", PinRemoteRuleUrl(rule.Value, true, isChinaClient), rule.Policy))
			}
			continue
		}
		if t == "" {
			continue
		}
		ext := ""
		if len(rule.Extras) > 0 {
			ext = "," + strings.Join(rule.Extras, ",")
		}
		switch t {
		case "MATCH", "FINAL":
			ruleLines = append(ruleLines, "FINAL,"+rule.Policy)
		case "GEOIP":
			v := rule.Value
			if v == "" {
				v = "CN"
			}
			ruleLines = append(ruleLines, "GEOIP,"+v+","+rule.Policy+ext)
		default:
			ruleLines = append(ruleLines, t+","+rule.Value+","+rule.Policy+ext)
		}
	}

	out := []string{
		"[General]",
		"ip-mode = ipv4-preferred",
		"dns-server = 223.5.5.5, 119.29.29.29",
		"doh-server = https://223.5.5.5/dns-query, https://120.53.53.53/dns-query",
		"skip-proxy = 127.0.0.1, 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10, localhost, *.local, elpass.app, e.crashlytics.com, captive.apple.com, ::ffff:0:0:0:0/1, ::ffff:128:0:0:0/1, fe80::/10, fc00::/7, ::1/128",
		"bypass-tun = 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, 100.64.0.0/10",
		"interface-mode = auto",
		"disable-stun = true",
		"allow-udp-proxy = true",
		"allow-wifi-access = false",
		"wifi-access-http-port = 7222",
		"wifi-access-socks5-port = 7221",
		"resource-parser = https://github.com/sub-store-org/Sub-Store/releases/latest/download/sub-store-parser.loon.min.js",
		"geoip-url = https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/country.mmdb",
		"proxy-test-url = http://www.gstatic.com/generate_204",
		"internet-test-url = http://www.apple.com/library/test/success.html",
		"",
		"[Proxy]",
	}
	out = append(out, proxyLines...)
	out = append(out, "", "[Proxy Group]")
	out = append(out, groupLines...)
	out = append(out, "", "[Rule]")
	out = append(out, ruleLines...)
	out = append(out, "", "[Remote Rule]")
	out = append(out, remoteRuleLines...)
	out = append(out, "")
	return strings.Join(out, "\n")
}

// RenderLoonFromIniTemplate renders Loon INI from a template text and nodeList.
func RenderLoonFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	return RenderLoonFromTemplateModel(BuildOptimizedIniTemplateModel(templateText, nodeList, "loon", opts), opts)
}

// RenderQuanxFromTemplateModel renders a UnifiedTemplateModel to Quantumult X INI.
func RenderQuanxFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient
	var proxyLines, groupLines, filterRemoteLines, localRuleLines []string
	for _, ir := range model.Proxies {
		if l := BuildQuanxProxyLineFromIR(ir, false, false); l != "" {
			proxyLines = append(proxyLines, l)
		}
	}
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		gType := strings.ToLower(strings.TrimSpace(g.Type))
		if gType == "" {
			gType = "select"
		}
		members := strings.Join(FilterAutoGroupMembers(gType, g.Members), ", ")
		tol := "50"
		if v, ok := g.Options["tolerance"]; ok && fmt.Sprintf("%v", v) != "" {
			tol = fmt.Sprintf("%v", v)
		}
		iv := "300"
		if v, ok := g.Options["interval"]; ok && fmt.Sprintf("%v", v) != "" {
			iv = fmt.Sprintf("%v", v)
		}
		switch gType {
		case "url-test", "url-latency-benchmark":
			groupLines = append(groupLines, fmt.Sprintf("url-latency-benchmark=%s, %s, check-interval=%s, tolerance=%s", g.Name, members, iv, tol))
		case "fallback", "available":
			groupLines = append(groupLines, fmt.Sprintf("available=%s, %s", g.Name, members))
		default:
			groupLines = append(groupLines, fmt.Sprintf("static=%s, %s", g.Name, members))
		}
	}
	for _, rule := range model.Rules {
		if !rule.IsString && strings.ToUpper(rule.Type) == "RULE-SET" && strings.HasPrefix(rule.Value, "http") {
			filterRemoteLines = append(filterRemoteLines, fmt.Sprintf("filter_remote, %s, tag=%s, force-policy=%s, update-interval=86400, enabled=true", PinRemoteRuleUrl(rule.Value, true, isChinaClient), rule.Policy, rule.Policy))
			continue
		}
		if rule.IsString {
			localRuleLines = append(localRuleLines, rule.Raw)
			continue
		}
		t := strings.ToUpper(rule.Type)
		if t == "" || t == "RULE-SET" {
			continue
		}
		switch t {
		case "MATCH", "FINAL":
			localRuleLines = append(localRuleLines, "FINAL,"+rule.Policy)
		case "DOMAIN-SUFFIX":
			localRuleLines = append(localRuleLines, "HOST-SUFFIX,"+rule.Value+","+rule.Policy)
		case "DOMAIN-KEYWORD":
			localRuleLines = append(localRuleLines, "HOST-KEYWORD,"+rule.Value+","+rule.Policy)
		case "DOMAIN":
			localRuleLines = append(localRuleLines, "HOST,"+rule.Value+","+rule.Policy)
		case "GEOIP":
			v := rule.Value
			if v == "" {
				v = "CN"
			}
			localRuleLines = append(localRuleLines, "GEOIP,"+v+","+rule.Policy)
		default:
			localRuleLines = append(localRuleLines, t+","+rule.Value+","+rule.Policy)
		}
	}

	out := []string{
		"[general]",
		"; 监听端口",
		"network_check_url=http://www.gstatic.com/generate_204",
		"server_check_url=http://www.gstatic.com/generate_204",
		"",
		"[dns]",
		"no-ipv6",
		"server = 223.5.5.5",
		"server = 114.114.114.114",
		"doh-server = https://223.5.5.5/dns-query",
		"",
		"[server_local]",
	}
	out = append(out, proxyLines...)
	out = append(out, "", "[policy]")
	out = append(out, groupLines...)
	out = append(out, "", "[filter_remote]")
	out = append(out, filterRemoteLines...)
	out = append(out, "", "[filter_local]")
	out = append(out, localRuleLines...)
	out = append(out, "")
	return strings.Join(out, "\n")
}

// RenderQuanxFromIniTemplate renders Quantumult X INI from a template text and nodeList.
func RenderQuanxFromIniTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	return RenderQuanxFromTemplateModel(BuildOptimizedIniTemplateModel(templateText, nodeList, "quanx", opts), opts)
}

// RenderEgernFromTemplateModel renders a UnifiedTemplateModel to Egern YAML with double-quoted strings.
func RenderEgernFromTemplateModel(model *UnifiedTemplateModel, opts BuiltinGeneratorOptions) string {
	if model == nil {
		return ""
	}
	isChinaClient := model.Settings.IsChinaClient || opts.IsChinaClient

	proxies := make([]*OrderedMap, 0, len(model.Proxies))
	for _, ir := range model.Proxies {
		if ep := BuildEgernProxyFromIR(ir); ep != nil {
			proxies = append(proxies, ep)
		}
	}

	policyGroups := make([]*OrderedMap, 0, len(model.Groups))
	for _, g := range model.Groups {
		if len(g.Members) == 0 {
			continue
		}
		gType := strings.ToLower(egernS(g.Type))
		if gType == "" {
			gType = "select"
		}
		policies := make([]string, 0, len(g.Members))
		for _, m := range g.Members {
			if m != "" {
				policies = append(policies, egernS(m))
			}
		}
		iv := 600
		if g.Options != nil && g.Options["interval"] != nil {
			if n, err := strconv.Atoi(fmt.Sprintf("%v", g.Options["interval"])); err == nil && n != 0 {
				iv = n
			}
		}
		tol := 100
		if g.Options != nil && g.Options["tolerance"] != nil {
			if n, err := strconv.Atoi(fmt.Sprintf("%v", g.Options["tolerance"])); err == nil && n != 0 {
				tol = n
			}
		}
		switch gType {
		case "url-test", "urltest", "auto-test":
			policyGroups = append(policyGroups, NewOrderedMap(OrderedKV{"auto_test", NewOrderedMap(
				OrderedKV{"name", egernS(g.Name)},
				OrderedKV{"policies", policies},
				OrderedKV{"interval", iv},
				OrderedKV{"tolerance", tol},
			)}))
		case "fallback":
			policyGroups = append(policyGroups, NewOrderedMap(OrderedKV{"fallback", NewOrderedMap(
				OrderedKV{"name", egernS(g.Name)},
				OrderedKV{"policies", policies},
				OrderedKV{"interval", iv},
			)}))
		default:
			policyGroups = append(policyGroups, NewOrderedMap(OrderedKV{"select", NewOrderedMap(
				OrderedKV{"name", egernS(g.Name)},
				OrderedKV{"policies", policies},
			)}))
		}
	}

	rules := make([]*OrderedMap, 0, len(model.Rules))
	for _, r := range model.Rules {
		if r.IsString {
			continue
		}
		t := strings.ToLower(egernS(r.Type))
		if t == "" {
			continue
		}
		pol := egernS(r.Policy)
		if pol == "" {
			pol = "DIRECT"
		}
		val := egernS(r.Value)
		if t == "final" || t == "match" {
			rules = append(rules, NewOrderedMap(OrderedKV{"default", NewOrderedMap(OrderedKV{"policy", pol})}))
			continue
		}
		if t == "rule-set" && (strings.HasPrefix(strings.ToLower(val), "http://") || strings.HasPrefix(strings.ToLower(val), "https://")) {
			rules = append(rules, NewOrderedMap(OrderedKV{"rule_set", NewOrderedMap(
				OrderedKV{"match", PinRemoteRuleUrl(val, true, isChinaClient)},
				OrderedKV{"policy", pol},
				OrderedKV{"update_interval", 86400},
			)}))
			continue
		}
		targetType := strings.ReplaceAll(t, "-", "_")
		rules = append(rules, NewOrderedMap(OrderedKV{targetType, NewOrderedMap(
			OrderedKV{"match", val},
			OrderedKV{"policy", pol},
		)}))
	}

	cfg := NewOrderedMap(
		OrderedKV{"general", NewOrderedMap(
			OrderedKV{"dns_server", []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query", "223.5.5.5"}},
			OrderedKV{"ipv6", false},
		)},
		OrderedKV{"proxies", proxies},
		OrderedKV{"policy_groups", policyGroups},
		OrderedKV{"rules", rules},
	)
	if model.Settings.ManagedConfigUrl != "" {
		iv := model.Settings.Interval
		if iv <= 0 {
			iv = 86400
		}
		cfg.Set("auto_update", NewOrderedMap(
			OrderedKV{"url", egernS(model.Settings.ManagedConfigUrl)},
			OrderedKV{"interval", iv},
		))
	}
	y, _ := MarshalYAML(cfg, YAMLMarshalOpts{ForceQuotes: true, DoubleQuote: true})
	return y
}
