package subscription

import (
	"fmt"
	"strings"
)

func sanitizeSingboxDetourRefs(outbounds, endpoints, groupOutbounds []*OrderedMap) {
	validTags := map[string]bool{
		"direct": true,
		"block":  true,
		"DIRECT": true,
		"REJECT": true,
	}
	for _, list := range [][]*OrderedMap{outbounds, endpoints, groupOutbounds} {
		for _, item := range list {
			if item == nil {
				continue
			}
			if tv, ok := item.Get("tag"); ok {
				if s := strings.TrimSpace(fmt.Sprintf("%v", tv)); s != "" {
					validTags[s] = true
				}
			}
		}
	}
	for _, list := range [][]*OrderedMap{outbounds, endpoints} {
		for _, item := range list {
			if item == nil {
				continue
			}
			dAny, has := item.Get("detour")
			if !has || dAny == nil {
				continue
			}
			d := strings.TrimSpace(fmt.Sprintf("%v", dAny))
			selfTag := ""
			if tv, ok := item.Get("tag"); ok {
				selfTag = strings.TrimSpace(fmt.Sprintf("%v", tv))
			}
			if d == "" || d == selfTag || !validTags[d] {
				item.Delete("detour")
			}
		}
	}
}

func isSingboxEndpointType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "wireguard", "masque", "tailscale":
		return true
	}
	return false
}

// GenerateBuiltinSingboxConfig generates complete Sing-Box 1.12/1.14+ JSON configuration.
func GenerateBuiltinSingboxConfig(nodeList string, opts BuiltinGeneratorOptions) string {
	useHttpClients := IsSingbox114OrLater(opts.UserAgent, opts.SearchParams)
	allowSnell := IsSingbox114OrLater(opts.UserAgent, opts.SearchParams)
	nodeIRs := parseBuiltinNodeIRs(nodeList, opts)

	var outbounds, endpoints, nodeItems []*OrderedMap
	var allRegionNodes []RegionGroupNode
	usedNames := make(map[string]int)

	for _, ir := range nodeIRs {
		if ir == nil {
			continue
		}
		baseName := strings.TrimSpace(clashSpaceRe.ReplaceAllString(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(ir.Name, "\r", " "), "\n", " "), "\t", " "), " "))
		if baseName == "" {
			baseName = "Untitled"
		}
		uniqueName := GetUniqueName(baseName, usedNames)
		cp := *ir
		cp.Name = uniqueName

		if ep := BuildSingboxEndpointFromIR(&cp); ep != nil {
			endpoints = append(endpoints, ep)
			nodeItems = append(nodeItems, ep)
			tagV, _ := ep.Get("tag")
			t := fmt.Sprintf("%v", tagV)
			allRegionNodes = append(allRegionNodes, RegionGroupNode{Name: t, Tag: t, Metadata: cp.Metadata})
			continue
		}
		if ob := BuildSingboxOutboundFromIR(&cp, allowSnell); ob != nil {
			outbounds = append(outbounds, ob)
			nodeItems = append(nodeItems, ob)
			tagV, _ := ob.Get("tag")
			t := fmt.Sprintf("%v", tagV)
			allRegionNodes = append(allRegionNodes, RegionGroupNode{Name: t, Tag: t, Metadata: cp.Metadata})
		}
	}

	resolved := ResolveBuiltinPolicyGroups(allRegionNodes, opts)
	proxyGroups := resolved.ProxyGroups
	adv := resolved.AdvancedBase

	if resolved.IsRelay {
		items, nextGroups := MaterializeRelayChainNodes("tag", "detour", RelayEntryGroup, nodeItems, proxyGroups, allRegionNodes)
		if len(items) > 0 {
			outbounds = nil
			endpoints = nil
			for _, it := range items {
				ty, _ := it.Get("type")
				if isSingboxEndpointType(fmt.Sprintf("%v", ty)) {
					endpoints = append(endpoints, it)
				} else {
					outbounds = append(outbounds, it)
				}
			}
		}
		proxyGroups = nextGroups
	}

	groupOutbounds := make([]*OrderedMap, 0, len(proxyGroups))
	for _, g := range proxyGroups {
		gType := "selector"
		if g.Type == "url-test" || g.Type == "fallback" {
			gType = "urltest"
		}
		om := NewOrderedMap(
			OrderedKV{"tag", g.Name},
			OrderedKV{"type", gType},
			OrderedKV{"outbounds", g.Proxies},
		)
		if gType == "selector" && len(g.Proxies) > 0 {
			om.Set("default", g.Proxies[0])
		}
		if gType == "urltest" {
			om.Set("url", DefaultTestUrl)
			om.Set("interval", "10m")
			om.Set("tolerance", 50)
			om.Set("idle_timeout", "30m")
		}
		groupOutbounds = append(groupOutbounds, om)
	}

	visOut := buildBuiltinVisualRules("singbox", opts, resolved, nil)

	dnsCnRS := GetSingboxDnsRuleSet(opts.IsChinaClient)
	seenTags := map[string]bool{dnsCnRS.Tag: true}
	ruleSets := []SingboxRuleSetDef{dnsCnRS}
	for _, rs := range visOut.SingboxRuleSets {
		if !seenTags[rs.Tag] {
			seenTags[rs.Tag] = true
			ruleSets = append(ruleSets, rs)
		}
	}

	routeRules := make([]*OrderedMap, 0, 1+len(SingboxLocalRouteRules)+len(visOut.SingboxRules))
	routeRules = append(routeRules, SingboxSniffRule)
	routeRules = append(routeRules, SingboxLocalRouteRules...)
	routeRules = append(routeRules, visOut.SingboxRules...)

	dnsConfig := BuildSingboxDnsConfig(opts.CustomDnsOverride, opts.DnsMode, DNSProxyGroup)
	sanitizeSingboxDetourRefs(outbounds, endpoints, groupOutbounds)
	var clashApi *OrderedMap
	if adv.EnableClashApi {
		ec := adv.ExternalController
		if ec == "" {
			ec = "0.0.0.0:9090"
		}
		clashApi = NewOrderedMap(
			OrderedKV{"external_controller", ec},
			OrderedKV{"external_ui", "ui"},
		)
		if adv.ExternalUiDownloadUrl != "" {
			clashApi.Set("external_ui_download_url", adv.ExternalUiDownloadUrl)
		}
	}

	cfg := BuildSingboxConfigEnvelope(dnsConfig, outbounds, endpoints, groupOutbounds, FinalFallbackGroup, ruleSets, routeRules, clashApi, useHttpClients)
	if adv.BaseConfig != nil {
		if rawSB, ok := adv.BaseConfig.Singbox.(string); ok && rawSB != "" {
			cfg = ApplySingboxBaseConfigOverride(cfg, rawSB)
		}
	}
	out, _ := MarshalJSONOrdered(cfg)
	return out
}
