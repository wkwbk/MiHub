package singboxcfg

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/netutil"
)

// EvaluateRoute simulates sing-box routing evaluation using the compiled sing-box rule_set/domain_regex semantics.
func EvaluateRoute(
	req protocol.RouteTestRequest,
	rules []xraycfg.RouteRuleWithSource,
	outbounds []protocol.OutboundSpec,
	balancers []protocol.BalancerSpec,
	sbInboundTags map[string]bool,
) protocol.RouteTestResponse {
	validTargets := make(map[string]bool)
	blockedTags := map[string]bool{"blocked": true}
	hasDirect := false
	needsLocalDNS := false
	defaultTarget := ""
	defaultIsBlocked := false

	for _, ob := range outbounds {
		rendered, _, isBlocked := translateSingboxOutbound(ob, &needsLocalDNS)
		if isBlocked {
			if ob.Tag != "" {
				blockedTags[ob.Tag] = true
				if ob.IsDefault {
					defaultIsBlocked = true
				}
			}
			continue
		}
		if rendered == nil {
			continue
		}
		tag, _ := rendered["tag"].(string)
		if tag == "direct" {
			hasDirect = true
		}
		validTargets[tag] = true
		if ob.IsDefault {
			defaultTarget = tag
			defaultIsBlocked = false
		}
	}
	if !hasDirect {
		validTargets["direct"] = true
	}

	balancerByTag := make(map[string]protocol.BalancerSpec)
	balancerCandidates := make(map[string][]string)
	for _, b := range balancers {
		if !b.Enabled || strings.TrimSpace(b.Tag) == "" || len(b.Selector) == 0 || validTargets[b.Tag] {
			continue
		}
		var memberTags []string
		for _, tag := range xraycfg.MatchSelectorOutboundTags(b.Selector, outbounds) {
			if validTargets[tag] {
				memberTags = append(memberTags, tag)
			}
		}
		if len(memberTags) == 0 {
			continue
		}
		validTargets[b.Tag] = true
		balancerByTag[b.Tag] = b
		balancerCandidates[b.Tag] = memberTags
	}

	finalTag := "direct"
	if defaultTarget != "" && validTargets[defaultTarget] {
		finalTag = defaultTarget
	}
	if defaultIsBlocked {
		finalTag = "blocked"
	}

	resp := protocol.RouteTestResponse{
		WorkerID:           req.WorkerID,
		Core:               "sing-box",
		ActionType:         "default",
		FinalOutboundTag:   finalTag,
		DefaultOutboundTag: finalTag,
	}

	effectiveRules := rules
	if len(effectiveRules) == 0 {
		effectiveRules = []xraycfg.RouteRuleWithSource{
			{
				Source: "默认内网防护",
				Rule: protocol.RoutingRuleSpec{
					ID:          "default-private-block",
					Remark:      "默认拦截私有 IP",
					Enabled:     true,
					Type:        "field",
					IP:          []string{"geoip:private"},
					OutboundTag: "blocked",
				},
			},
		}
	}

	noteSeen := make(map[string]bool)
	addNote := func(n string) {
		if n != "" && !noteSeen[n] {
			noteSeen[n] = true
			resp.Notes = append(resp.Notes, n)
		}
	}

	domainInput := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.Domain), "."))
	ipInput := net.ParseIP(strings.TrimSpace(req.IP))
	protoInput := strings.ToLower(strings.TrimSpace(req.Protocol))
	netInput := strings.ToLower(strings.TrimSpace(req.Network))
	inboundInput := strings.ToLower(strings.TrimSpace(req.InboundTag))

	evalIdx := 0
	for _, item := range effectiveRules {
		r := item.Rule
		if !r.Enabled {
			continue
		}
		evalIdx++
		target := strings.TrimSpace(r.OutboundTag)
		if bTag := strings.TrimSpace(r.BalancerTag); bTag != "" {
			target = "balancer:" + bTag
		}

		sbRule, ok := translateSingboxRule(r, sbInboundTags, validTargets, blockedTags, newSingboxRuleSetCollector(""))
		if !ok {
			skipReason := explainSingboxSkippedRule(r, sbInboundTags, validTargets, blockedTags)
			resp.Trace = append(resp.Trace, protocol.RouteTestTraceItem{
				Index:   evalIdx,
				RuleID:  r.ID,
				Remark:  r.Remark,
				Source:  item.Source,
				Target:  target,
				Matched: false,
				Reason:  skipReason,
			})
			continue
		}

		matched, conds, reason, notes := matchSingboxCompiledRule(r, sbRule, domainInput, ipInput, req.Port, protoInput, netInput, inboundInput)
		for _, n := range notes {
			addNote(n)
		}
		resp.Trace = append(resp.Trace, protocol.RouteTestTraceItem{
			Index:             evalIdx,
			RuleID:            r.ID,
			Remark:            r.Remark,
			Source:            item.Source,
			Target:            target,
			Matched:           matched,
			MatchedConditions: conds,
			Reason:            reason,
		})

		if matched && !resp.Matched {
			resp.Matched = true
			resp.MatchedRuleID = r.ID
			resp.MatchedRuleRemark = r.Remark
			resp.MatchedSource = item.Source
			resp.MatchedConditions = conds
			if bTag := strings.TrimSpace(r.BalancerTag); bTag != "" {
				resp.ActionType = "balancer"
				resp.FinalBalancerTag = bTag
				resp.FinalOutboundTag = ""
				if bal, exists := balancerByTag[bTag]; exists {
					resp.BalancerStrategy = bal.Strategy
					resp.BalancerCandidates = balancerCandidates[bTag]
				}
			} else {
				resp.ActionType = "outbound"
				resp.FinalOutboundTag = strings.TrimSpace(r.OutboundTag)
			}
		}
	}

	resp.EvaluatedCount = evalIdx
	return resp
}

func explainSingboxSkippedRule(
	r protocol.RoutingRuleSpec,
	sbInboundTags map[string]bool,
	validTargets map[string]bool,
	blockedTags map[string]bool,
) string {
	if len(r.InboundTag) > 0 {
		hasSB := false
		for _, tag := range r.InboundTag {
			if sbInboundTags[strings.TrimSpace(tag)] {
				hasSB = true
				break
			}
		}
		if !hasSB {
			return "sing-box 已跳过：仅匹配 Xray 入站"
		}
	}
	targetTag := strings.TrimSpace(r.BalancerTag)
	if targetTag == "" {
		targetTag = strings.TrimSpace(r.OutboundTag)
	}
	if !blockedTags[targetTag] && !validTargets[targetTag] {
		return fmt.Sprintf("sing-box 已跳过：目标 %q 不可用或不被 sing-box 支持", targetTag)
	}
	return "sing-box 已跳过：规则仅包含外部规则文件 (ext:) 等不支持条件"
}

func matchSingboxCompiledRule(
	r protocol.RoutingRuleSpec,
	sbRule map[string]any,
	domain string,
	ip net.IP,
	port int,
	proto string,
	network string,
	inboundTag string,
) (bool, []string, string, []string) {
	hasCondition := false
	var conds []string
	var notes []string

	if inTags, _ := sbRule["inbound"].([]string); len(inTags) > 0 {
		hasCondition = true
		if inboundTag == "" {
			return false, nil, "未提供 inboundTag", notes
		}
		ok := false
		for _, t := range inTags {
			if strings.EqualFold(t, inboundTag) {
				ok = true
				conds = append(conds, "inbound="+t)
				break
			}
		}
		if !ok {
			return false, nil, "inbound 不匹配", notes
		}
	}

	if protos, _ := sbRule["protocol"].([]string); len(protos) > 0 {
		hasCondition = true
		if proto == "" {
			return false, nil, "未提供 protocol", notes
		}
		ok := false
		for _, p := range protos {
			if strings.EqualFold(p, proto) {
				ok = true
				conds = append(conds, "protocol="+p)
				break
			}
		}
		if !ok {
			return false, nil, "protocol 不匹配", notes
		}
	}

	if netVal, ok := sbRule["network"]; ok {
		hasCondition = true
		if network == "" {
			return false, nil, "未提供 network", notes
		}
		matchedNet := false
		switch v := netVal.(type) {
		case string:
			if strings.EqualFold(v, network) {
				matchedNet = true
				conds = append(conds, "network="+v)
			}
		case []string:
			for _, n := range v {
				if strings.EqualFold(n, network) {
					matchedNet = true
					conds = append(conds, "network="+n)
					break
				}
			}
		}
		if !matchedNet {
			return false, nil, "network 不匹配", notes
		}
	}

	singlePorts, _ := sbRule["port"].([]int)
	portRanges, _ := sbRule["port_range"].([]string)
	if len(singlePorts) > 0 || len(portRanges) > 0 {
		hasCondition = true
		if port <= 0 {
			return false, nil, "未提供 port", notes
		}
		if !matchSingboxPorts(singlePorts, portRanges, port) {
			return false, nil, fmt.Sprintf("port %d 不在规则范围内", port), notes
		}
		conds = append(conds, fmt.Sprintf("port=%d", port))
	}

	exactDomains, _ := sbRule["domain"].([]string)
	suffixDomains, _ := sbRule["domain_suffix"].([]string)
	keywordDomains, _ := sbRule["domain_keyword"].([]string)
	regexDomains, _ := sbRule["domain_regex"].([]string)
	ruleSetTags, _ := sbRule["rule_set"].([]string)

	var domainRuleSets, ipRuleSets []string
	for _, tag := range ruleSetTags {
		if strings.HasPrefix(tag, "geoip-") {
			ipRuleSets = append(ipRuleSets, tag)
		} else {
			domainRuleSets = append(domainRuleSets, tag)
		}
	}

	if len(exactDomains) > 0 || len(suffixDomains) > 0 || len(keywordDomains) > 0 || len(regexDomains) > 0 || len(domainRuleSets) > 0 {
		hasCondition = true
		if domain == "" {
			return false, nil, "未提供 domain", notes
		}
		matchedLabel := ""
		for _, d := range exactDomains {
			if domain == strings.ToLower(d) {
				matchedLabel = "domain=" + d
				break
			}
		}
		if matchedLabel == "" {
			for _, s := range suffixDomains {
				if matchSingboxDomainSuffix(domain, s) {
					matchedLabel = "domain_suffix=" + s
					break
				}
			}
		}
		if matchedLabel == "" {
			for _, kw := range keywordDomains {
				k := strings.ToLower(kw)
				if k != "" && strings.Contains(domain, k) {
					matchedLabel = "domain_keyword=" + kw
					break
				}
			}
		}
		if matchedLabel == "" {
			for _, rx := range regexDomains {
				re, err := regexp.Compile(rx)
				if err != nil {
					notes = append(notes, fmt.Sprintf("sing-box domain_regex %q 无效: %v", rx, err))
					continue
				}
				if re.MatchString(domain) {
					matchedLabel = "domain_regex=" + rx
					break
				}
			}
		}
		if matchedLabel == "" && len(domainRuleSets) > 0 {
			for _, tag := range domainRuleSets {
				cat := strings.TrimPrefix(tag, "geosite-")
				suffixes, ok := xraycfg.BuiltinGeositeSuffixes[cat]
				if !ok {
					notes = append(notes, fmt.Sprintf("sing-box 离线模拟未下载远程规则集 %q（实际运行由 .srs 二进制规则集匹配）", tag))
					continue
				}
				for _, s := range suffixes {
					if matchSingboxDomainSuffix(domain, s) {
						matchedLabel = "rule_set=" + tag
						break
					}
				}
				if matchedLabel != "" {
					break
				}
			}
		}
		if matchedLabel == "" {
			return false, nil, "sing-box 域名条件不匹配", notes
		}
		conds = append(conds, matchedLabel)
	}

	ipIsPrivate, _ := sbRule["ip_is_private"].(bool)
	cidrs, _ := sbRule["ip_cidr"].([]string)
	if ipIsPrivate || len(cidrs) > 0 || len(ipRuleSets) > 0 {
		hasCondition = true
		if ip == nil {
			return false, nil, "未提供有效 IP", notes
		}
		matchedLabel := ""
		if ipIsPrivate && netutil.IsPrivateOrReservedIP(ip) {
			matchedLabel = "ip_is_private=true"
		}
		if matchedLabel == "" {
			for _, c := range cidrs {
				if _, parsedNet, err := net.ParseCIDR(c); err == nil && parsedNet.Contains(ip) {
					matchedLabel = "ip_cidr=" + c
					break
				}
			}
		}
		if matchedLabel == "" && len(ipRuleSets) > 0 {
			for _, tag := range ipRuleSets {
				notes = append(notes, fmt.Sprintf("sing-box 离线模拟未加载远程规则集 %q（实际运行由 .srs GeoIP 规则集匹配）", tag))
			}
		}
		if matchedLabel == "" {
			return false, nil, "sing-box IP 条件不匹配", notes
		}
		conds = append(conds, matchedLabel)
	}

	// Preserve informational note if an ext: matcher was ignored during compilation.
	for _, d := range r.Domain {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(d)), "ext:") {
			notes = append(notes, fmt.Sprintf("sing-box 不支持外部规则 %q，生成配置时已跳过", strings.TrimSpace(d)))
		}
	}

	if !hasCondition {
		return true, []string{"catch-all"}, "无附加条件（全量匹配）", notes
	}
	return true, conds, "全部条件命中", notes
}

func matchSingboxDomainSuffix(host, suffix string) bool {
	s := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(suffix), "."))
	if s == "" {
		return false
	}
	return host == s || strings.HasSuffix(host, "."+s)
}

func matchSingboxPorts(singlePorts []int, portRanges []string, port int) bool {
	for _, p := range singlePorts {
		if port == p {
			return true
		}
	}
	for _, pr := range portRanges {
		bounds := strings.SplitN(pr, ":", 2)
		if len(bounds) != 2 {
			continue
		}
		s, e1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
		e, e2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
		if e1 == nil && e2 == nil && port >= s && port <= e {
			return true
		}
	}
	return false
}
