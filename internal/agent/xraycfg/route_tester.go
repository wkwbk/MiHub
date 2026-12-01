package xraycfg

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

// RouteRuleWithSource pairs a RoutingRuleSpec with its human-readable origin (e.g. local or profile name).
type RouteRuleWithSource struct {
	Rule   protocol.RoutingRuleSpec
	Source string
}

var builtinGeositeSuffixes = map[string][]string{
	"openai":    {"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com", "sora.com"},
	"anthropic": {"anthropic.com", "claude.ai", "claude.com"},
	"google":    {"google.com", "googleapis.com", "gstatic.com", "gmail.com", "googlevideo.com"},
	"youtube":   {"youtube.com", "youtu.be", "ytimg.com", "googlevideo.com"},
	"netflix":   {"netflix.com", "nflxvideo.net", "nflximg.net", "nflxext.com", "nflxso.net"},
	"disney":    {"disneyplus.com", "disney-plus.net", "dssott.com", "bamgrid.com"},
	"tiktok":    {"tiktok.com", "tiktokcdn.com", "tiktokv.com", "musical.ly"},
	"telegram":  {"t.me", "telegram.org", "telegram.me", "tdesktop.com", "telegra.ph"},
	"cn":        {"qq.com", "weixin.qq.com", "taobao.com", "tmall.com", "jd.com", "baidu.com", "bilibili.com", "163.com", "126.com", "zhihu.com", "weibo.com", "douyin.com", "aliyun.com", "cn"},
	"private":   {"localhost", "local", "lan", "home.arpa", "internal"},
	"category-ads-all": {
		"doubleclick.net", "googlesyndication.com", "googleadservices.com", "adservice.google.com",
		"ads.pubmatic.com", "adnxs.com", "applovin.com", "umeng.com",
	},
}

var privateIPv4CIDRs = mustParseCIDRs([]string{
	"10.0.0.0/8",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"100.64.0.0/10",
	"0.0.0.0/8",
})

var privateIPv6CIDRs = mustParseCIDRs([]string{
	"::1/128",
	"fc00::/7",
	"fe80::/10",
})

func mustParseCIDRs(list []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(list))
	for _, s := range list {
		if _, cidr, err := net.ParseCIDR(s); err == nil {
			out = append(out, cidr)
		}
	}
	return out
}

func resolveDefaultOutboundTag(outbounds []protocol.OutboundSpec) string {
	for _, ob := range outbounds {
		if ob.IsDefault && strings.TrimSpace(ob.Tag) != "" {
			return ob.Tag
		}
	}
	for _, ob := range outbounds {
		if strings.EqualFold(ob.Protocol, "freedom") && strings.TrimSpace(ob.Tag) != "" {
			return ob.Tag
		}
	}
	if len(outbounds) > 0 && strings.TrimSpace(outbounds[0].Tag) != "" {
		return outbounds[0].Tag
	}
	return "direct"
}

// MatchSelectorOutboundTags resolves all compiled outbound tags matching Xray's prefix selector semantics.
func MatchSelectorOutboundTags(selector []string, outbounds []protocol.OutboundSpec) []string {
	var matched []string
	seen := make(map[string]bool)
	for _, ob := range outbounds {
		tag := strings.TrimSpace(ob.Tag)
		if tag == "" || seen[tag] {
			continue
		}
		for _, rawSel := range selector {
			sel := strings.TrimSpace(rawSel)
			if sel == "" {
				continue
			}
			if strings.HasPrefix(tag, sel) {
				seen[tag] = true
				matched = append(matched, tag)
				break
			}
		}
	}
	return matched
}

// EvaluateRoute simulates Xray routing evaluation against compiled rules, outbounds, and balancers.
func EvaluateRoute(
	req protocol.RouteTestRequest,
	rules []RouteRuleWithSource,
	outbounds []protocol.OutboundSpec,
	balancers []protocol.BalancerSpec,
) protocol.RouteTestResponse {
	defaultTag := resolveDefaultOutboundTag(outbounds)
	resp := protocol.RouteTestResponse{
		WorkerID:           req.WorkerID,
		ActionType:         "default",
		FinalOutboundTag:   defaultTag,
		DefaultOutboundTag: defaultTag,
	}

	effectiveRules := rules
	if len(effectiveRules) == 0 {
		effectiveRules = []RouteRuleWithSource{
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

	balancerByTag := make(map[string]protocol.BalancerSpec)
	for _, b := range balancers {
		if b.Enabled && strings.TrimSpace(b.Tag) != "" {
			balancerByTag[b.Tag] = b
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

		matched, conds, reason, notes := matchRoutingRule(r, domainInput, ipInput, req.Port, protoInput, netInput, inboundInput)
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
				if bal, ok := balancerByTag[bTag]; ok {
					resp.BalancerStrategy = bal.Strategy
					resp.BalancerCandidates = MatchSelectorOutboundTags(bal.Selector, outbounds)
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

func matchRoutingRule(
	r protocol.RoutingRuleSpec,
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

	if len(r.InboundTag) > 0 {
		hasCondition = true
		if inboundTag == "" {
			return false, nil, "未提供 inboundTag", notes
		}
		ok := false
		for _, t := range r.InboundTag {
			if strings.EqualFold(strings.TrimSpace(t), inboundTag) {
				ok = true
				conds = append(conds, "inboundTag="+strings.TrimSpace(t))
				break
			}
		}
		if !ok {
			return false, nil, "inboundTag 不匹配", notes
		}
	}

	if len(r.Protocol) > 0 {
		hasCondition = true
		if proto == "" {
			return false, nil, "未提供 protocol", notes
		}
		ok := false
		for _, p := range r.Protocol {
			if strings.EqualFold(strings.TrimSpace(p), proto) {
				ok = true
				conds = append(conds, "protocol="+strings.TrimSpace(p))
				break
			}
		}
		if !ok {
			return false, nil, "protocol 不匹配", notes
		}
	}

	if strings.TrimSpace(r.Network) != "" {
		hasCondition = true
		if network == "" {
			return false, nil, "未提供 network", notes
		}
		ok := false
		for _, part := range strings.Split(r.Network, ",") {
			if strings.EqualFold(strings.TrimSpace(part), network) {
				ok = true
				conds = append(conds, "network="+strings.TrimSpace(part))
				break
			}
		}
		if !ok {
			return false, nil, "network 不匹配", notes
		}
	}

	if strings.TrimSpace(r.Port) != "" {
		hasCondition = true
		if port <= 0 {
			return false, nil, "未提供 port", notes
		}
		if !matchPortExpr(r.Port, port) {
			return false, nil, fmt.Sprintf("port %d 不在范围 %s", port, r.Port), notes
		}
		conds = append(conds, fmt.Sprintf("port=%s", r.Port))
	}

	if len(r.Domain) > 0 {
		hasCondition = true
		if domain == "" {
			return false, nil, "未提供 domain", notes
		}
		matchedPattern := ""
		for _, raw := range r.Domain {
			m, note := matchDomainPattern(raw, domain)
			if note != "" {
				notes = append(notes, note)
			}
			if m {
				matchedPattern = strings.TrimSpace(raw)
				break
			}
		}
		if matchedPattern == "" {
			return false, nil, "domain 不匹配", notes
		}
		conds = append(conds, "domain="+matchedPattern)
	}

	if len(r.IP) > 0 {
		hasCondition = true
		if ip == nil {
			return false, nil, "未提供有效 IP", notes
		}
		matchedPattern := ""
		for _, raw := range r.IP {
			m, note := matchIPPattern(raw, ip)
			if note != "" {
				notes = append(notes, note)
			}
			if m {
				matchedPattern = strings.TrimSpace(raw)
				break
			}
		}
		if matchedPattern == "" {
			return false, nil, "ip 不匹配", notes
		}
		conds = append(conds, "ip="+matchedPattern)
	}

	if !hasCondition {
		return true, []string{"catch-all"}, "无附加条件（全量匹配）", notes
	}
	return true, conds, "全部条件命中", notes
}

func matchPortExpr(expr string, port int) bool {
	for _, part := range strings.Split(expr, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if strings.Contains(p, "-") {
			bounds := strings.SplitN(p, "-", 2)
			s, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
			e, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err1 == nil && err2 == nil && port >= s && port <= e {
				return true
			}
		} else if single, err := strconv.Atoi(p); err == nil && port == single {
			return true
		}
	}
	return false
}

func matchDomainSuffix(host, suffix string) bool {
	s := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(suffix), "."))
	if s == "" {
		return false
	}
	return host == s || strings.HasSuffix(host, "."+s)
}

func matchDomainPattern(raw, host string) (bool, string) {
	pat := strings.TrimSpace(raw)
	if pat == "" {
		return false, ""
	}
	lower := strings.ToLower(pat)
	switch {
	case strings.HasPrefix(lower, "full:"):
		return host == strings.ToLower(strings.TrimSpace(pat[5:])), ""
	case strings.HasPrefix(lower, "domain:"):
		return matchDomainSuffix(host, pat[7:]), ""
	case strings.HasPrefix(lower, "keyword:"):
		kw := strings.ToLower(strings.TrimSpace(pat[8:]))
		return kw != "" && strings.Contains(host, kw), ""
	case strings.HasPrefix(lower, "regexp:"):
		re, err := regexp.Compile(pat[7:])
		if err != nil {
			return false, fmt.Sprintf("正则规则 %q 无效: %v", pat, err)
		}
		return re.MatchString(host), ""
	case strings.HasPrefix(lower, "geosite:"):
		cat := strings.TrimSpace(lower[len("geosite:"):])
		if idx := strings.Index(cat, "@"); idx >= 0 {
			cat = cat[:idx]
		}
		suffixes, ok := builtinGeositeSuffixes[cat]
		if !ok {
			return false, fmt.Sprintf("离线模拟仅内置常见 geosite 分类，未展开 %q（实际运行由 Worker Xray geosite.dat 精确匹配）", pat)
		}
		for _, s := range suffixes {
			if matchDomainSuffix(host, s) {
				return true, ""
			}
		}
		return false, ""
	case strings.HasPrefix(lower, "ext:"):
		return false, fmt.Sprintf("离线模拟无法读取外部规则文件 %q", pat)
	default:
		// Xray plain domain pattern matches substring or domain suffix.
		return matchDomainSuffix(host, lower) || strings.Contains(host, lower), ""
	}
}

func isPrivateIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		for _, c := range privateIPv4CIDRs {
			if c.Contains(ip4) {
				return true
			}
		}
		return false
	}
	for _, c := range privateIPv6CIDRs {
		if c.Contains(ip) {
			return true
		}
	}
	return false
}

func matchIPPattern(raw string, ip net.IP) (bool, string) {
	pat := strings.TrimSpace(raw)
	if pat == "" {
		return false, ""
	}
	lower := strings.ToLower(pat)
	if lower == "geoip:private" {
		return isPrivateIP(ip), ""
	}
	if strings.HasPrefix(lower, "geoip:") || strings.HasPrefix(lower, "ext:") {
		return false, fmt.Sprintf("离线模拟未加载 GeoIP 数据库，未展开 %q（仅内置 geoip:private 与 CIDR 精确匹配）", pat)
	}
	if _, cidr, err := net.ParseCIDR(pat); err == nil {
		return cidr.Contains(ip), ""
	}
	if targetIP := net.ParseIP(pat); targetIP != nil {
		return targetIP.Equal(ip), ""
	}
	return false, ""
}
