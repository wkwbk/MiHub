package subscription

import (
	"fmt"
	"strings"
)

func buildSingboxTunInbound() *OrderedMap {
	return NewOrderedMap(
		OrderedKV{"type", "tun"},
		OrderedKV{"tag", "tun-in"},
		OrderedKV{"address", []string{"172.19.0.1/30"}},
		OrderedKV{"auto_route", true},
		OrderedKV{"strict_route", true},
		OrderedKV{"stack", "mixed"},
	)
}

func collectSingboxDetourRefs(dnsConfig *OrderedMap, ruleSets []SingboxRuleSetDef, proxyOutbounds, endpoints []*OrderedMap) map[string]bool {
	detourRefs := make(map[string]bool)
	if dnsConfig != nil {
		if srvs, ok := dnsConfig.Get("servers"); ok {
			if srvSlice, ok := srvs.([]*OrderedMap); ok {
				for _, srv := range srvSlice {
					if d, ok := srv.Get("detour"); ok && fmt.Sprintf("%v", d) != "" {
						detourRefs[fmt.Sprintf("%v", d)] = true
					}
				}
			}
		}
	}
	for _, rs := range ruleSets {
		if rs.DownloadDetour != "" {
			detourRefs[rs.DownloadDetour] = true
		}
	}
	for _, p := range proxyOutbounds {
		if d, ok := p.Get("detour"); ok && fmt.Sprintf("%v", d) != "" {
			detourRefs[fmt.Sprintf("%v", d)] = true
		}
	}
	for _, ep := range endpoints {
		if d, ok := ep.Get("detour"); ok && fmt.Sprintf("%v", d) != "" {
			detourRefs[fmt.Sprintf("%v", d)] = true
		}
	}
	return detourRefs
}

func findSingboxRejectDefaultGroups(groupOutbounds []*OrderedMap, detourRefs map[string]bool) map[string]string {
	rejectDefaultGroups := make(map[string]string) // tag -> "default" | "drop"
	for _, grp := range groupOutbounds {
		tagV, _ := grp.Get("tag")
		typeV, _ := grp.Get("type")
		tag := fmt.Sprintf("%v", tagV)
		if tag == "" || fmt.Sprintf("%v", typeV) != "selector" || detourRefs[tag] {
			continue
		}
		defV, hasDef := grp.Get("default")
		primary := ""
		if hasDef && defV != nil {
			primary = fmt.Sprintf("%v", defV)
		} else if obs, ok := grp.Get("outbounds"); ok {
			if sSlice, ok := obs.([]string); ok && len(sSlice) > 0 {
				primary = sSlice[0]
			}
		}
		upper := strings.ToUpper(primary)
		if upper == "REJECT" {
			rejectDefaultGroups[tag] = "default"
		} else if upper == "REJECT-DROP" {
			rejectDefaultGroups[tag] = "drop"
		}
	}
	return rejectDefaultGroups
}

func sanitizeSingboxRouteRules(routeRules []*OrderedMap, rejectDefaultGroups map[string]string) []*OrderedMap {
	sanitizedRouteRules := make([]*OrderedMap, 0, len(routeRules))
	for _, rule := range routeRules {
		outV, _ := rule.Get("outbound")
		outTag := fmt.Sprintf("%v", outV)
		upperOut := strings.ToUpper(outTag)
		method := ""
		if upperOut == "REJECT" {
			method = "default"
		} else if upperOut == "REJECT-DROP" {
			method = "drop"
		} else if outTag != "" {
			method = rejectDefaultGroups[outTag]
		}
		if method == "" {
			sanitizedRouteRules = append(sanitizedRouteRules, rule)
			continue
		}
		cp := rule.Clone()
		cp.Delete("outbound")
		cp.Set("action", "reject")
		if method == "drop" {
			cp.Set("method", "drop")
		}
		sanitizedRouteRules = append(sanitizedRouteRules, cp)
	}
	return sanitizedRouteRules
}

func sanitizeSingboxGroupOutbounds(groupOutbounds []*OrderedMap, rejectDefaultGroups map[string]string) []*OrderedMap {
	workingGroups := make([]*OrderedMap, 0, len(groupOutbounds))
	for _, grp := range groupOutbounds {
		tagV, _ := grp.Get("tag")
		tag := fmt.Sprintf("%v", tagV)
		if rejectDefaultGroups[tag] != "" {
			continue
		}
		obsV, _ := grp.Get("outbounds")
		obs, _ := obsV.([]string)
		var filtered []string
		for _, m := range obs {
			up := strings.ToUpper(m)
			if up == "REJECT" || up == "REJECT-DROP" || rejectDefaultGroups[m] != "" {
				continue
			}
			filtered = append(filtered, m)
		}
		cp := grp.Clone()
		cp.Set("outbounds", filtered)
		workingGroups = append(workingGroups, cp)
	}

	droppedUrltests := make(map[string]bool)
	changed := true
	for changed {
		changed = false
		for _, grp := range workingGroups {
			tagV, _ := grp.Get("tag")
			tag := fmt.Sprintf("%v", tagV)
			if droppedUrltests[tag] {
				continue
			}
			typeV, _ := grp.Get("type")
			obsV, _ := grp.Get("outbounds")
			obs, _ := obsV.([]string)
			var next []string
			for _, m := range obs {
				if !droppedUrltests[m] {
					next = append(next, m)
				}
			}
			grp.Set("outbounds", next)
			if fmt.Sprintf("%v", typeV) == "urltest" && len(next) == 0 {
				droppedUrltests[tag] = true
				changed = true
			}
		}
	}

	sanitizedGroups := make([]*OrderedMap, 0, len(workingGroups))
	for _, grp := range workingGroups {
		tagV, _ := grp.Get("tag")
		tag := fmt.Sprintf("%v", tagV)
		if droppedUrltests[tag] {
			continue
		}
		typeV, _ := grp.Get("type")
		gType := fmt.Sprintf("%v", typeV)
		obsV, _ := grp.Get("outbounds")
		obs, _ := obsV.([]string)
		if gType == "selector" && len(obs) == 0 {
			obs = []string{"DIRECT"}
		}
		cp := grp.Clone()
		cp.Set("outbounds", obs)
		if gType == "selector" {
			curDefV, _ := cp.Get("default")
			curDef := fmt.Sprintf("%v", curDefV)
			found := false
			for _, m := range obs {
				if m == curDef && curDef != "" {
					found = true
					break
				}
			}
			if !found && len(obs) > 0 {
				cp.Set("default", obs[0])
			}
		} else {
			cp.Delete("default")
		}
		sanitizedGroups = append(sanitizedGroups, cp)
	}
	return sanitizedGroups
}

// BuildSingboxConfigEnvelope builds the top-level Sing-Box 1.12/1.14+ JSON config OrderedMap.
func BuildSingboxConfigEnvelope(
	dnsConfig *OrderedMap,
	proxyOutbounds []*OrderedMap,
	endpoints []*OrderedMap,
	groupOutbounds []*OrderedMap,
	finalOutbound string,
	ruleSets []SingboxRuleSetDef,
	routeRules []*OrderedMap,
	clashApi *OrderedMap,
	useHttpClients bool,
) *OrderedMap {
	detourRefs := collectSingboxDetourRefs(dnsConfig, ruleSets, proxyOutbounds, endpoints)
	rejectDefaultGroups := findSingboxRejectDefaultGroups(groupOutbounds, detourRefs)
	sanitizedRouteRules := sanitizeSingboxRouteRules(routeRules, rejectDefaultGroups)
	sanitizedGroups := sanitizeSingboxGroupOutbounds(groupOutbounds, rejectDefaultGroups)

	finalOutbounds := []*OrderedMap{
		NewOrderedMap(OrderedKV{"tag", "DIRECT"}, OrderedKV{"type", "direct"}),
	}
	for _, p := range proxyOutbounds {
		t, _ := p.Get("tag")
		ty, _ := p.Get("type")
		if fmt.Sprintf("%v", t) == "DIRECT" && fmt.Sprintf("%v", ty) == "direct" {
			continue
		}
		finalOutbounds = append(finalOutbounds, p)
	}
	finalOutbounds = append(finalOutbounds, sanitizedGroups...)

	finalOutboundTags := make(map[string]bool)
	for _, o := range finalOutbounds {
		if t, ok := o.Get("tag"); ok && fmt.Sprintf("%v", t) != "" {
			finalOutboundTags[fmt.Sprintf("%v", t)] = true
		}
	}
	for _, ep := range endpoints {
		if t, ok := ep.Get("tag"); ok && fmt.Sprintf("%v", t) != "" {
			finalOutboundTags[fmt.Sprintf("%v", t)] = true
		}
	}

	resolvedFinal := finalOutbound
	if !finalOutboundTags[resolvedFinal] {
		resolvedFinal = "DIRECT"
		for _, g := range sanitizedGroups {
			t, _ := g.Get("tag")
			if ts := fmt.Sprintf("%v", t); ts != "" && ts != DNSProxyGroup {
				resolvedFinal = ts
				break
			}
		}
	}

	sanitizedDNS := dnsConfig.Clone()
	if srvsV, ok := sanitizedDNS.Get("servers"); ok {
		if srvs, ok := srvsV.([]*OrderedMap); ok {
			nextSrvs := make([]*OrderedMap, 0, len(srvs))
			for _, srv := range srvs {
				cp := srv.Clone()
				dV, hasD := cp.Get("detour")
				detour := ""
				if hasD && dV != nil {
					detour = strings.TrimSpace(fmt.Sprintf("%v", dV))
				}
				if detour == "" || strings.ToUpper(detour) == "DIRECT" || !finalOutboundTags[detour] {
					cp.Delete("detour")
				} else {
					cp.Set("detour", detour)
				}
				nextSrvs = append(nextSrvs, cp)
			}
			sanitizedDNS.Set("servers", nextSrvs)
		}
	}

	preferredDetour := ""
	for _, rs := range ruleSets {
		d := strings.TrimSpace(rs.DownloadDetour)
		if d != "" && strings.ToUpper(d) != "DIRECT" && finalOutboundTags[d] {
			preferredDetour = d
			break
		}
	}

	sanitizedRuleSets := make([]*OrderedMap, 0, len(ruleSets))
	var httpClients []*OrderedMap
	defaultHttpClient := ""

	if useHttpClients {
		for _, rs := range ruleSets {
			cp := rs
			cp.DownloadDetour = ""
			sanitizedRuleSets = append(sanitizedRuleSets, cp.ToOrderedMap())
		}
		if len(sanitizedRuleSets) > 0 {
			client := NewOrderedMap(OrderedKV{"tag", "rule-set-http"})
			if preferredDetour != "" {
				client.Set("detour", preferredDetour)
			}
			httpClients = []*OrderedMap{client}
			defaultHttpClient = "rule-set-http"
		}
	} else {
		for _, rs := range ruleSets {
			cp := rs
			if strings.ToLower(cp.Type) != "remote" {
				cp.DownloadDetour = ""
			} else {
				d := strings.TrimSpace(cp.DownloadDetour)
				if d == "" || strings.ToUpper(d) == "DIRECT" || !finalOutboundTags[d] {
					cp.DownloadDetour = "DIRECT"
				} else {
					cp.DownloadDetour = d
				}
			}
			sanitizedRuleSets = append(sanitizedRuleSets, cp.ToOrderedMap())
		}
	}

	defaultDomainResolver := "dns-cn-1"
	if srvsV, ok := sanitizedDNS.Get("servers"); ok {
		if srvs, ok := srvsV.([]*OrderedMap); ok && len(srvs) > 0 {
			if firstTag, ok := srvs[0].Get("tag"); ok && fmt.Sprintf("%v", firstTag) != "" {
				defaultDomainResolver = fmt.Sprintf("%v", firstTag)
			}
			for _, srv := range srvs {
				_, hasDetour := srv.Get("detour")
				sv, _ := srv.Get("server")
				if !hasDetour && isIPDNSServer(fmt.Sprintf("%v", sv)) {
					if t, ok := srv.Get("tag"); ok {
						defaultDomainResolver = fmt.Sprintf("%v", t)
					}
					break
				}
			}
		}
	}

	exp := NewOrderedMap(OrderedKV{"cache_file", NewOrderedMap(OrderedKV{"enabled", true})})
	if clashApi != nil {
		exp.Set("clash_api", clashApi)
	}

	route := NewOrderedMap(
		OrderedKV{"auto_detect_interface", true},
		OrderedKV{"default_domain_resolver", defaultDomainResolver},
	)
	if defaultHttpClient != "" {
		route.Set("default_http_client", defaultHttpClient)
	}
	route.Set("final", resolvedFinal)
	route.Set("rule_set", sanitizedRuleSets)
	route.Set("rules", sanitizedRouteRules)

	env := NewOrderedMap(
		OrderedKV{"log", NewOrderedMap(OrderedKV{"level", "info"})},
		OrderedKV{"dns", sanitizedDNS},
	)
	if len(endpoints) > 0 {
		env.Set("endpoints", endpoints)
	}
	if len(httpClients) > 0 {
		env.Set("http_clients", httpClients)
	}
	env.Set("inbounds", []*OrderedMap{buildSingboxTunInbound()})
	env.Set("outbounds", finalOutbounds)
	env.Set("route", route)
	env.Set("experimental", exp)
	return env
}
