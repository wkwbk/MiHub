package subscription

import (
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

// --- Clash Config Envelope & Multi-Socks ---

// CreateBaseClashConfig assembles the ordered Clash/Mihomo root OrderedMap.
func CreateBaseClashConfig(dns *OrderedMap, proxies []*OrderedMap, proxyProviders *OrderedMap, proxyGroups []*OrderedMap, ruleProviders *OrderedMap, rules []string, managedConfigUrl string, extraTopLevel ...OrderedKV) *OrderedMap {
	om := NewOrderedMap(
		OrderedKV{"mixed-port", 7890},
		OrderedKV{"allow-lan", false},
		OrderedKV{"bind-address", "127.0.0.1"},
		OrderedKV{"ipv6", false},
		OrderedKV{"mode", "rule"},
		OrderedKV{"log-level", "info"},
		OrderedKV{"unified-delay", true},
		OrderedKV{"tcp-concurrent", true},
		OrderedKV{"find-process-mode", "strict"},
		OrderedKV{"geodata-mode", true},
		OrderedKV{"geodata-loader", "memconservative"},
		OrderedKV{"geo-auto-update", true},
		OrderedKV{"geo-update-interval", 24},
	)
	for _, kv := range extraTopLevel {
		om.Set(kv.Key, kv.Value)
	}
	om.Set("sniffer", DefaultSnifferConfig())
	om.Set("dns", dns)
	om.Set("proxies", proxies)
	if proxyProviders != nil && len(proxyProviders.Entries) > 0 {
		om.Set("proxy-providers", proxyProviders)
	}
	om.Set("proxy-groups", proxyGroups)
	if ruleProviders != nil && len(ruleProviders.Entries) > 0 {
		om.Set("rule-providers", ruleProviders)
	}
	om.Set("rules", rules)
	om.Set("profile", NewOrderedMap(
		OrderedKV{"store-selected", true},
		OrderedKV{"store-fake-ip", true},
		OrderedKV{"subscription-url", managedConfigUrl},
	))
	return om
}

// BuildMultiSocksBindings allocates deterministic local SOCKS5 listener ports for routable nodes.
func BuildMultiSocksBindings(nodes []*core.NodeIR, cfg *MultiSocksConfig) []MultiSocksBinding {
	if cfg == nil {
		return nil
	}
	var realNodes []*core.NodeIR
	for _, n := range nodes {
		if n != nil && strings.TrimSpace(n.Name) != "" && !core.IsVirtualInfoNode(n) {
			realNodes = append(realNodes, n)
		}
	}
	startPort := cfg.StartPort
	if startPort < 1 || startPort > maxMultiSocksTcpPort {
		startPort = defaultMultiSocksStartPort
	}
	listen := cfg.Listen
	if listen != "0.0.0.0" {
		listen = "127.0.0.1"
	}
	maxPorts := cfg.MaxPorts
	if maxPorts < 1 {
		maxPorts = defaultMultiSocksMaxPorts
	}
	user := strings.TrimSpace(cfg.Username)
	pass := strings.TrimSpace(cfg.Password)
	hasAuth := user != "" && pass != ""

	var bindings []MultiSocksBinding
	for idx, n := range realNodes {
		if len(bindings) >= maxPorts {
			break
		}
		port := startPort + idx
		if port > maxMultiSocksTcpPort {
			break
		}
		pName := strings.TrimSpace(n.Name)
		meta := n.Metadata
		if meta == nil {
			extracted := core.ExtractNodeMetadata(pName)
			meta = &extracted
		}
		reg := "其他"
		if meta != nil && strings.TrimSpace(meta.Region) != "" {
			reg = strings.TrimSpace(meta.Region)
		}
		b := MultiSocksBinding{
			Port:      port,
			Listen:    listen,
			Protocol:  "socks5",
			ProxyName: pName,
			Region:    reg,
		}
		if hasAuth {
			b.Username = user
			b.Password = pass
		}
		bindings = append(bindings, b)
	}
	return bindings
}

// BuildMihomoSocksListeners builds Mihomo `listeners` entries from MultiSocksBinding list.
func BuildMihomoSocksListeners(bindings []MultiSocksBinding) []*OrderedMap {
	if len(bindings) == 0 {
		return nil
	}
	out := make([]*OrderedMap, 0, len(bindings))
	for _, b := range bindings {
		om := NewOrderedMap(
			OrderedKV{"name", fmt.Sprintf("socks-%d", b.Port)},
			OrderedKV{"type", "socks"},
			OrderedKV{"listen", b.Listen},
			OrderedKV{"port", b.Port},
			OrderedKV{"proxy", b.ProxyName},
			OrderedKV{"udp", true},
		)
		if b.Username != "" && b.Password != "" {
			om.Set("users", []*OrderedMap{
				NewOrderedMap(OrderedKV{"username", b.Username}, OrderedKV{"password", b.Password}),
			})
		}
		out = append(out, om)
	}
	return out
}

// BuildLiteMultiSocksClashConfig creates the lightweight multi-socks-only Clash config.
func BuildLiteMultiSocksClashConfig(proxies []*OrderedMap, listeners []*OrderedMap, listen MultiSocksListen, clashApiFields []OrderedKV, managedConfigUrl string) *OrderedMap {
	proxyNames := make([]string, 0, len(proxies))
	for _, p := range proxies {
		if v, ok := p.Get("name"); ok {
			if s, ok := v.(string); ok && s != "" {
				proxyNames = append(proxyNames, s)
			}
		}
	}
	allowLan := listen == "0.0.0.0"
	bindAddr := "127.0.0.1"
	if allowLan {
		bindAddr = "*"
	}
	dnsOM := NewOrderedMap(
		OrderedKV{"enable", true},
		OrderedKV{"ipv6", false},
		OrderedKV{"enhanced-mode", "fake-ip"},
		OrderedKV{"default-nameserver", []string{"223.5.5.5", "119.29.29.29"}},
		OrderedKV{"nameserver", []string{"https://223.5.5.5/dns-query", "https://120.53.53.53/dns-query"}},
	)
	om := NewOrderedMap(
		OrderedKV{"mixed-port", 7890},
		OrderedKV{"allow-lan", allowLan},
		OrderedKV{"bind-address", bindAddr},
		OrderedKV{"ipv6", false},
		OrderedKV{"mode", "rule"},
		OrderedKV{"log-level", "warning"},
		OrderedKV{"unified-delay", true},
		OrderedKV{"tcp-concurrent", true},
		OrderedKV{"find-process-mode", "off"},
	)
	for _, kv := range clashApiFields {
		om.Set(kv.Key, kv.Value)
	}
	om.Set("dns", dnsOM)
	om.Set("proxies", proxies)
	if len(listeners) > 0 {
		om.Set("listeners", listeners)
	}
	groupMembers := append([]string{"DIRECT"}, proxyNames...)
	om.Set("proxy-groups", []*OrderedMap{
		NewOrderedMap(
			OrderedKV{"name", DefaultSelectGroup},
			OrderedKV{"type", "select"},
			OrderedKV{"proxies", groupMembers},
		),
	})
	om.Set("rules", []string{"MATCH,DIRECT"})
	profileOM := NewOrderedMap(
		OrderedKV{"store-selected", true},
		OrderedKV{"store-fake-ip", true},
	)
	if managedConfigUrl != "" {
		profileOM.Set("subscription-url", managedConfigUrl)
	}
	om.Set("profile", profileOM)
	return om
}

// ApplyMihomoChainProxyToClashMap applies x-mihub-chain-proxy rules to a raw Clash YAML config map.
func ApplyMihomoChainProxyToClashMap(parsed map[string]any, nodeIRs []*core.NodeIR, chainConfigs []ChainProxyConfig, enableDialerProxy bool) ([]*core.NodeIR, []any) {
	rawGroups, _ := parsed["proxy-groups"].([]any)
	if len(chainConfigs) == 0 || len(nodeIRs) == 0 || len(rawGroups) == 0 {
		return nodeIRs, rawGroups
	}
	proxies := append([]*core.NodeIR(nil), nodeIRs...)
	baseNames := make([]string, 0, len(proxies))
	seenBase := make(map[string]bool, len(proxies))
	usedNames := make(map[string]bool, len(proxies))
	for _, p := range proxies {
		if p != nil && p.Name != "" && !seenBase[p.Name] {
			seenBase[p.Name] = true
			usedNames[p.Name] = true
			baseNames = append(baseNames, p.Name)
		}
	}
	if len(baseNames) == 0 {
		return nodeIRs, rawGroups
	}

	var tplGroups []TemplateGroup
	rawByName := make(map[string]map[string]any, len(rawGroups))
	for _, el := range rawGroups {
		gm, ok := el.(map[string]any)
		if !ok || gm == nil {
			continue
		}
		gName := strings.TrimSpace(fmt.Sprintf("%v", gm["name"]))
		if gName == "" {
			continue
		}
		rawByName[gName] = gm
		gType := strings.TrimSpace(fmt.Sprintf("%v", gm["type"]))
		if gType == "" || gm["type"] == nil {
			gType = "select"
		}
		var members []string
		if arr, ok := gm["proxies"].([]any); ok {
			for _, m := range arr {
				if s := strings.TrimSpace(fmt.Sprintf("%v", m)); s != "" {
					members = append(members, s)
				}
			}
		}
		optsMap := make(map[string]any)
		for k, v := range gm {
			if k != "name" && k != "type" && k != "proxies" {
				optsMap[k] = v
			}
		}
		tplGroups = append(tplGroups, TemplateGroup{
			Name:    gName,
			Type:    gType,
			Members: members,
			Options: optsMap,
		})
	}

	ensureGroup := func(name string, members []string) int {
		for i := range tplGroups {
			if tplGroups[i].Name == name {
				return i
			}
		}
		tplGroups = append(tplGroups, TemplateGroup{
			Name:    name,
			Type:    "select",
			Members: append([]string(nil), members...),
			Options: map[string]any{},
		})
		return len(tplGroups) - 1
	}

	dynamicKeys := []string{"include-all", "include-all-proxies", "use", "filter", "exclude-filter"}
	clearDyn := func(g *TemplateGroup) {
		for _, k := range dynamicKeys {
			delete(g.Options, k)
		}
	}

	landingNames := make(map[string]bool)
	for _, cfg := range chainConfigs {
		if g := strings.TrimSpace(cfg.Group); g != "" {
			landingNames[g] = true
		}
	}
	reservedNames := make(map[string]bool)
	handledGroups := make(map[string]bool)
	baseProxiesSnap := append([]*core.NodeIR(nil), proxies...)
	for _, cfg := range chainConfigs {
		landingName := strings.TrimSpace(cfg.Group)
		entryName := strings.TrimSpace(cfg.Entry)
		if landingName == "" || entryName == "" || landingName == entryName || handledGroups[landingName] || landingNames[entryName] {
			continue
		}
		handledGroups[landingName] = true
		prefix := cfg.Prefix
		if prefix == "" {
			prefix = landingName + " - "
		}
		entryIdx := ensureGroup(entryName, baseNames)
		landingIdx := ensureGroup(landingName, nil)
		if len(tplGroups[entryIdx].Members) == 0 {
			tplGroups[entryIdx].Members = append([]string(nil), baseNames...)
		}
		if !enableDialerProxy {
			if len(tplGroups[landingIdx].Members) == 0 {
				tplGroups[landingIdx].Members = append([]string(nil), baseNames...)
			}
			continue
		}

		copyNames := make([]string, 0, len(baseProxiesSnap))
		for _, bp := range baseProxiesSnap {
			if bp == nil || bp.Name == "" {
				continue
			}
			name := prefix + bp.Name
			suffix := 2
			for usedNames[name] {
				name = fmt.Sprintf("%s%s (%d)", prefix, bp.Name, suffix)
				suffix++
			}
			usedNames[name] = true
			reservedNames[name] = true
			cp := *bp
			cp.Name = name
			cp.DialerProxy = entryName
			proxies = append(proxies, &cp)
			copyNames = append(copyNames, name)
		}

		tplGroups[landingIdx].Type = "select"
		tplGroups[landingIdx].Members = copyNames
		clearDyn(&tplGroups[landingIdx])

		filteredEntry := make([]string, 0, len(tplGroups[entryIdx].Members))
		for _, m := range tplGroups[entryIdx].Members {
			if m != landingName && !reservedNames[m] {
				filteredEntry = append(filteredEntry, m)
			}
		}
		tplGroups[entryIdx].Members = filteredEntry
		clearDyn(&tplGroups[entryIdx])
	}

	chainGroupNames := make(map[string]bool)
	for _, cc := range chainConfigs {
		if g := strings.TrimSpace(cc.Group); g != "" {
			chainGroupNames[g] = true
		}
		if e := strings.TrimSpace(cc.Entry); e != "" {
			chainGroupNames[e] = true
		}
	}
	nextGroups := make([]any, 0, len(tplGroups))
	for _, g := range tplGroups {
		rawG := rawByName[g.Name]
		outG := make(map[string]any)
		for k, v := range rawG {
			outG[k] = v
		}
		outG["name"] = g.Name
		if g.Type != "" {
			outG["type"] = g.Type
		}
		_, hadProxies := rawG["proxies"]
		if chainGroupNames[g.Name] || rawG == nil || hadProxies {
			arr := make([]any, len(g.Members))
			for i, m := range g.Members {
				arr[i] = m
			}
			outG["proxies"] = arr
		}
		if enableDialerProxy && chainGroupNames[g.Name] {
			for _, dk := range dynamicKeys {
				delete(outG, dk)
			}
		}
		nextGroups = append(nextGroups, outG)
	}
	return proxies, nextGroups
}
