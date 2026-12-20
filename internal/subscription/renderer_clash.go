package subscription

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"gopkg.in/yaml.v3"
)

func sanitizeClashProxiesForOrderedOutput(irs []*core.NodeIR, stripEchFPConflict bool) []*OrderedMap {
	out := make([]*OrderedMap, 0, len(irs))
	tVal := true
	for _, ir := range irs {
		if ir == nil {
			continue
		}
		m := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{
			StripMetadata:               true,
			StripEchFingerprintConflict: &stripEchFPConflict,
			ValidateClientFingerprint:   &tVal,
		})
		if m != nil {
			out = append(out, ClashProxyToOrderedMap(m))
		}
	}
	return out
}

func normalizeYamlChainConfigs(parsed map[string]any) []ChainProxyConfig {
	rawDecl, ok := parsed["x-mihub-chain-proxy"]
	if !ok || rawDecl == nil {
		return nil
	}
	delete(parsed, "x-mihub-chain-proxy")
	var decls []any
	switch v := rawDecl.(type) {
	case []any:
		decls = v
	case map[string]any:
		decls = []any{v}
	}
	var out []ChainProxyConfig
	for _, el := range decls {
		m, ok := el.(map[string]any)
		if !ok || m == nil {
			continue
		}
		strOf := func(keys ...string) string {
			for _, k := range keys {
				if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			}
			return ""
		}
		out = append(out, ChainProxyConfig{
			Group:  strOf("group", "landing-group"),
			Entry:  strOf("entry", "entry-group"),
			Prefix: strOf("prefix", "clone-prefix"),
		})
	}
	return out
}

// RenderClashYamlProfileTemplate renders a full Clash YAML profile template with proxies, chain-proxy, & safe DNS.
func RenderClashYamlProfileTemplate(templateText, nodeList string, opts BuiltinGeneratorOptions) string {
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(templateText), &parsed); err != nil || parsed == nil {
		return ""
	}
	chainConfigs := normalizeYamlChainConfigs(parsed)

	irs := resolveGeneratorNodeIRs(nodeList, opts, true)
	enableMeta := true
	if opts.IsMeta != nil {
		enableMeta = *opts.IsMeta
	}
	if len(chainConfigs) > 0 {
		var nextGroups []any
		irs, nextGroups = ApplyMihomoChainProxyToClashMap(parsed, irs, chainConfigs, enableMeta)
		if len(nextGroups) > 0 {
			parsed["proxy-groups"] = nextGroups
		}
	}

	expandClashYamlTemplatePlaceholders(parsed, irs, opts.FileName)

	var listeners []*OrderedMap
	if opts.MultiSocks != nil && opts.MultiSocks.Enabled {
		listeners = BuildMihomoSocksListeners(BuildMultiSocksBindings(irs, opts.MultiSocks))
	}
	allowLan := opts.MultiSocks != nil && opts.MultiSocks.Enabled && opts.MultiSocks.Listen == "0.0.0.0"
	bindAddr := "127.0.0.1"
	if allowLan {
		bindAddr = "*"
	}

	rawDNS := strings.TrimSpace(opts.CustomDnsOverride)
	if rawDNS == "" {
		if dnsObj, ok := parsed["dns"].(map[string]any); ok && dnsObj != nil {
			if b, err := json.Marshal(dnsObj); err == nil {
				rawDNS = string(b)
			}
		}
	}
	safeDNS := ResolveSafeDnsConfig(rawDNS, opts.DnsMode, DNSProxyGroup)

	om := projectMapByKeyOrder(parsed, nil)
	om.Set("allow-lan", allowLan)
	om.Set("bind-address", bindAddr)
	om.Set("ipv6", false)
	if _, ok := parsed["unified-delay"]; !ok {
		om.Set("unified-delay", true)
	}
	if _, ok := parsed["tcp-concurrent"]; !ok {
		om.Set("tcp-concurrent", true)
	}
	if _, ok := parsed["geodata-mode"]; !ok {
		om.Set("geodata-mode", true)
	}
	if _, ok := parsed["geodata-loader"]; !ok {
		om.Set("geodata-loader", "memconservative")
	}
	geoxOM := NewOrderedMap()
	for _, kv := range GeoxUrls {
		geoxOM.Set(kv[0], kv[1])
	}
	if _, ok := parsed["geox-url"]; !ok {
		om.Set("geox-url", geoxOM)
	}
	om.Set("external-controller", "127.0.0.1:9090")
	om.Set("dns", safeDNS)
	publicProxies := sanitizeClashProxiesForOrderedOutput(irs, true)
	var groupOrdered []*OrderedMap
	if rawPG, ok := parsed["proxy-groups"].([]any); ok {
		for _, el := range rawPG {
			if gm, ok := el.(map[string]any); ok {
				groupOrdered = append(groupOrdered, ClashProxyToOrderedMap(gm))
			}
		}
	}
	sanitizeClashDialerProxyRefs(publicProxies, groupOrdered)
	om.Set("proxies", publicProxies)
	if proxyProvidersMap, _ := BuildClashProxyProvidersMap(opts.ProxyProviders, opts.Interval); proxyProvidersMap != nil && len(proxyProvidersMap.Entries) > 0 {
		if existingRaw, hasExisting := om.Get("proxy-providers"); hasExisting {
			if existingMap, ok := existingRaw.(map[string]any); ok && existingMap != nil {
				merged := projectMapByKeyOrder(existingMap, nil)
				for _, kv := range proxyProvidersMap.Entries {
					if _, dup := merged.Get(kv.Key); !dup {
						merged.Set(kv.Key, kv.Value)
					}
				}
				om.Set("proxy-providers", merged)
			} else {
				om.Set("proxy-providers", proxyProvidersMap)
			}
		} else {
			om.Set("proxy-providers", proxyProvidersMap)
		}
	}
	if len(listeners) > 0 {
		om.Set("listeners", listeners)
	}
	y, _ := MarshalYAML(om, YAMLMarshalOpts{})
	return y
}

func expandClashYamlTemplatePlaceholders(parsed map[string]any, irs []*core.NodeIR, fileName string) {
	if parsed == nil {
		return
	}
	rawGroups, _ := parsed["proxy-groups"].([]any)
	tplGroups := make([]TemplateGroup, 0, len(rawGroups))
	for _, el := range rawGroups {
		gm, ok := el.(map[string]any)
		if !ok || gm == nil {
			continue
		}
		g := TemplateGroup{
			Name: fmt.Sprintf("%v", gm["name"]),
			Type: fmt.Sprintf("%v", gm["type"]),
		}
		if ps, ok := gm["proxies"].([]any); ok {
			for _, p := range ps {
				g.Members = append(g.Members, fmt.Sprintf("%v", p))
			}
		}
		tplGroups = append(tplGroups, g)
	}
	vars := BuildTemplateVariableValues(irs, tplGroups, fileName, "clash")

	// First pass: expand group names and proxies.
	expand := NewScalarTemplateExpander(vars)
	for _, el := range rawGroups {
		gm, ok := el.(map[string]any)
		if !ok || gm == nil {
			continue
		}
		if name, ok := gm["name"].(string); ok {
			gm["name"] = expand(name)
		}
		if ps, ok := gm["proxies"].([]any); ok {
			var next []any
			seen := make(map[string]bool)
			for _, p := range ps {
				s := fmt.Sprintf("%v", p)
				if expanded, matched := ExpandMemberListTemplateVar(s, vars); matched {
					for _, item := range expanded {
						if !seen[item] {
							seen[item] = true
							next = append(next, item)
						}
					}
				} else {
					val := expand(s)
					if val != "" && !seen[val] {
						seen[val] = true
						next = append(next, val)
					}
				}
			}
			gm["proxies"] = next
		}
	}

	if rules, ok := parsed["rules"].([]any); ok {
		var nextRules []any
		for _, r := range rules {
			s := fmt.Sprintf("%v", r)
			if strings.TrimSpace(s) == "<%rules%>" {
				for _, dr := range vars.DefaultRules {
					nextRules = append(nextRules, dr)
				}
			} else {
				nextRules = append(nextRules, expand(s))
			}
		}
		parsed["rules"] = nextRules
	}
}
