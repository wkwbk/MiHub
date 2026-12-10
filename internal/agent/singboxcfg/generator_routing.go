package singboxcfg

import (
	"fmt"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"net"
	"strconv"
	"strings"
)

type singboxRuleSetCollector struct {
	downloadDetour string
	order          []string
	items          map[string]map[string]any
}

func newSingboxRuleSetCollector(downloadDetour string) *singboxRuleSetCollector {
	return &singboxRuleSetCollector{
		downloadDetour: strings.TrimSpace(downloadDetour),
		items:          make(map[string]map[string]any),
	}
}

func normalizeSingboxRuleSetCategory(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexByte(s, '@'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if s == "" {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '!' {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func (c *singboxRuleSetCollector) addRemote(tag, urlStr string) string {
	if tag == "" || urlStr == "" {
		return ""
	}
	if _, exists := c.items[tag]; !exists {
		c.order = append(c.order, tag)
		entry := map[string]any{
			"type":            "remote",
			"tag":             tag,
			"format":          "binary",
			"url":             urlStr,
			"update_interval": "24h",
		}
		if c.downloadDetour != "" {
			entry["download_detour"] = c.downloadDetour
		}
		c.items[tag] = entry
	}
	return tag
}

func (c *singboxRuleSetCollector) addGeosite(rawCat string) string {
	cat := normalizeSingboxRuleSetCategory(rawCat)
	if cat == "" {
		return ""
	}
	return c.addRemote("geosite-"+cat, singGeositeSRSBase+"/geosite-"+cat+".srs")
}

func (c *singboxRuleSetCollector) addGeoip(rawCat string) string {
	cat := normalizeSingboxRuleSetCategory(rawCat)
	if cat == "" {
		return ""
	}
	return c.addRemote("geoip-"+cat, singGeoipSRSBase+"/geoip-"+cat+".srs")
}

func (c *singboxRuleSetCollector) list() []map[string]any {
	if c == nil || len(c.order) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(c.order))
	for _, tag := range c.order {
		if entry := c.items[tag]; entry != nil {
			out = append(out, entry)
		}
	}
	return out
}

func translateSingboxOutbound(ob protocol.OutboundSpec, needsLocalDNS *bool) (item map[string]any, isEndpoint bool, isBlocked bool) {
	tag := strings.TrimSpace(ob.Tag)
	if tag == "" {
		return nil, false, false
	}
	proto := strings.ToLower(strings.TrimSpace(ob.Protocol))
	switch proto {
	case "blackhole":
		return nil, false, true
	case "freedom":
		entry := map[string]any{
			"type": "direct",
			"tag":  tag,
		}
		if ds, _ := xraycfg.NormalizeOutboundIPStrategy(ob.DomainStrategy); ds != "" {
			*needsLocalDNS = true
			entry["domain_resolver"] = map[string]any{
				"server":   "local-dns",
				"strategy": ds,
			}
		}
		return entry, false, false
	case "vless":
		vnext := protocol.MapSliceFirst(ob.Settings, "vnext")
		if vnext == nil {
			return nil, false, false
		}
		host := protocol.MapStr(vnext, "address")
		port := protocol.MapInt(vnext, "port")
		user := protocol.MapSliceFirst(vnext, "users")
		uuid := protocol.MapStr(user, "id")
		if host == "" || port <= 0 || uuid == "" {
			return nil, false, false
		}
		entry := map[string]any{
			"type":        "vless",
			"tag":         tag,
			"server":      host,
			"server_port": port,
			"uuid":        uuid,
		}
		if flow := protocol.MapStr(user, "flow"); flow != "" {
			entry["flow"] = flow
		}
		applySingboxOutboundStream(entry, ob.StreamSettings)
		return entry, false, false
	case "vmess":
		vnext := protocol.MapSliceFirst(ob.Settings, "vnext")
		if vnext == nil {
			return nil, false, false
		}
		host := protocol.MapStr(vnext, "address")
		port := protocol.MapInt(vnext, "port")
		user := protocol.MapSliceFirst(vnext, "users")
		uuid := protocol.MapStr(user, "id")
		if host == "" || port <= 0 || uuid == "" {
			return nil, false, false
		}
		sec := protocol.MapStr(user, "security")
		if sec == "" {
			sec = "auto"
		}
		entry := map[string]any{
			"type":        "vmess",
			"tag":         tag,
			"server":      host,
			"server_port": port,
			"uuid":        uuid,
			"security":    sec,
			"alter_id":    0,
		}
		applySingboxOutboundStream(entry, ob.StreamSettings)
		return entry, false, false
	case "trojan":
		srv := protocol.MapSliceFirst(ob.Settings, "servers")
		if srv == nil {
			return nil, false, false
		}
		host := protocol.MapStr(srv, "address")
		port := protocol.MapInt(srv, "port")
		pwd := protocol.MapStr(srv, "password")
		if host == "" || port <= 0 || pwd == "" {
			return nil, false, false
		}
		entry := map[string]any{
			"type":        "trojan",
			"tag":         tag,
			"server":      host,
			"server_port": port,
			"password":    pwd,
		}
		applySingboxOutboundStream(entry, ob.StreamSettings)
		return entry, false, false
	case "socks":
		srv := protocol.MapSliceFirst(ob.Settings, "servers")
		if srv == nil {
			return nil, false, false
		}
		host := protocol.MapStr(srv, "address")
		port := protocol.MapInt(srv, "port")
		if host == "" || port <= 0 {
			return nil, false, false
		}
		entry := map[string]any{
			"type":        "socks",
			"tag":         tag,
			"server":      host,
			"server_port": port,
		}
		if user := protocol.MapSliceFirst(srv, "users"); user != nil {
			if uname := protocol.MapStr(user, "user"); uname != "" {
				entry["username"] = uname
			}
			if pwd := protocol.MapStr(user, "pass"); pwd != "" {
				entry["password"] = pwd
			}
		}
		return entry, false, false
	case "wireguard":
		secretKey := protocol.MapStr(ob.Settings, "secretKey")
		addrs := protocol.MapStrSlice(ob.Settings, "address")
		peer := protocol.MapSliceFirst(ob.Settings, "peers")
		peerPub := protocol.MapStr(peer, "publicKey")
		endpoint := protocol.MapStr(peer, "endpoint")
		if secretKey == "" || len(addrs) == 0 || peerPub == "" || endpoint == "" {
			return nil, false, false
		}
		peerHost, peerPortStr, err := net.SplitHostPort(endpoint)
		peerPort, _ := strconv.Atoi(peerPortStr)
		if err != nil || peerHost == "" || peerPort <= 0 {
			return nil, false, false
		}
		peerObj := map[string]any{
			"address":     peerHost,
			"port":        peerPort,
			"public_key":  peerPub,
			"allowed_ips": []string{"0.0.0.0/0", "::/0"},
		}
		if res := protocol.MapIntSlice(ob.Settings, "reserved"); len(res) == 3 {
			peerObj["reserved"] = res
		}
		ep := map[string]any{
			"type":        "wireguard",
			"tag":         tag,
			"address":     addrs,
			"private_key": secretKey,
			"peers":       []map[string]any{peerObj},
		}
		if mtu := protocol.MapInt(ob.Settings, "mtu"); mtu > 0 {
			ep["mtu"] = mtu
		}
		return ep, true, false
	default:
		return nil, false, false
	}
}

func applySingboxOutboundStream(entry map[string]any, stream *protocol.StreamSettings) {
	if stream == nil {
		return
	}
	netType := strings.ToLower(strings.TrimSpace(stream.Network))
	switch netType {
	case "ws":
		t := map[string]any{"type": "ws", "path": "/"}
		if stream.WSSettings != nil {
			if stream.WSSettings.Path != "" {
				t["path"] = stream.WSSettings.Path
			}
			if stream.WSSettings.Host != "" {
				t["headers"] = map[string]any{"Host": stream.WSSettings.Host}
			}
		}
		entry["transport"] = t
	case "grpc":
		t := map[string]any{"type": "grpc"}
		if stream.GRPCSettings != nil && stream.GRPCSettings.ServiceName != "" {
			t["service_name"] = stream.GRPCSettings.ServiceName
		}
		entry["transport"] = t
	case "httpupgrade":
		t := map[string]any{"type": "httpupgrade", "path": "/"}
		if stream.HTTPUpgradeSettings != nil {
			if stream.HTTPUpgradeSettings.Path != "" {
				t["path"] = stream.HTTPUpgradeSettings.Path
			}
			if stream.HTTPUpgradeSettings.Host != "" {
				t["host"] = stream.HTTPUpgradeSettings.Host
			}
		}
		entry["transport"] = t
	}

	sec := strings.ToLower(strings.TrimSpace(stream.Security))
	switch sec {
	case "tls":
		tlsObj := map[string]any{"enabled": true}
		if stream.TLSSettings != nil {
			if stream.TLSSettings.ServerName != "" {
				tlsObj["server_name"] = stream.TLSSettings.ServerName
			}
			if len(stream.TLSSettings.ALPN) > 0 {
				tlsObj["alpn"] = stream.TLSSettings.ALPN
			}
			if stream.TLSSettings.AllowInsecure {
				tlsObj["insecure"] = true
			}
		}
		entry["tls"] = tlsObj
	case "reality":
		r := stream.RealitySettings
		tlsObj := map[string]any{"enabled": true}
		if r != nil {
			if len(r.ServerNames) > 0 && r.ServerNames[0] != "" {
				tlsObj["server_name"] = r.ServerNames[0]
			}
			fp := r.Fingerprint
			if fp == "" {
				fp = "chrome"
			}
			tlsObj["utls"] = map[string]any{
				"enabled":     true,
				"fingerprint": fp,
			}
			realityObj := map[string]any{
				"enabled":    true,
				"public_key": r.PublicKey,
			}
			if len(r.ShortIds) > 0 && r.ShortIds[0] != "" {
				realityObj["short_id"] = r.ShortIds[0]
			}
			tlsObj["reality"] = realityObj
		}
		entry["tls"] = tlsObj
	}
}

func translateSingboxRule(
	r protocol.RoutingRuleSpec,
	sbInboundTags map[string]bool,
	validTargets map[string]bool,
	blockedTags map[string]bool,
	rsCollector *singboxRuleSetCollector,
) (map[string]any, bool) {
	ruleObj := map[string]any{}
	hadMatchers := len(r.InboundTag) > 0 || len(r.Domain) > 0 || len(r.IP) > 0 || len(r.Protocol) > 0 ||
		strings.TrimSpace(r.Port) != "" || strings.TrimSpace(r.Network) != ""
	matchedAny := false

	if len(r.InboundTag) > 0 {
		var inTags []string
		for _, tag := range r.InboundTag {
			t := strings.TrimSpace(tag)
			if sbInboundTags[t] {
				inTags = append(inTags, t)
			}
		}
		if len(inTags) == 0 {
			return nil, false // Rule targets Xray-only inbound(s)
		}
		ruleObj["inbound"] = inTags
		matchedAny = true
	}

	var exactDomains, suffixDomains, keywordDomains, regexDomains, ruleSetTags []string
	seenRuleSet := make(map[string]bool)
	appendRuleSet := func(tag string) {
		if tag != "" && !seenRuleSet[tag] {
			seenRuleSet[tag] = true
			ruleSetTags = append(ruleSetTags, tag)
		}
	}

	for _, raw := range r.Domain {
		d := strings.TrimSpace(raw)
		if d == "" {
			continue
		}
		lower := strings.ToLower(d)
		switch {
		case strings.HasPrefix(lower, "ext:"):
			continue
		case strings.HasPrefix(lower, "geosite:"):
			if rsCollector != nil {
				appendRuleSet(rsCollector.addGeosite(d[8:]))
			}
		case strings.HasPrefix(lower, "regexp:"):
			if v := strings.TrimSpace(d[7:]); v != "" {
				regexDomains = append(regexDomains, v)
			}
		case strings.HasPrefix(lower, "full:"):
			if v := strings.TrimSpace(d[5:]); v != "" {
				exactDomains = append(exactDomains, v)
			}
		case strings.HasPrefix(lower, "domain:"):
			if v := strings.TrimSpace(d[7:]); v != "" {
				suffixDomains = append(suffixDomains, v)
			}
		case strings.HasPrefix(lower, "keyword:"):
			if v := strings.TrimSpace(d[8:]); v != "" {
				keywordDomains = append(keywordDomains, v)
			}
		default:
			suffixDomains = append(suffixDomains, d)
		}
	}
	if len(exactDomains) > 0 {
		ruleObj["domain"] = exactDomains
		matchedAny = true
	}
	if len(suffixDomains) > 0 {
		ruleObj["domain_suffix"] = suffixDomains
		matchedAny = true
	}
	if len(keywordDomains) > 0 {
		ruleObj["domain_keyword"] = keywordDomains
		matchedAny = true
	}
	if len(regexDomains) > 0 {
		ruleObj["domain_regex"] = regexDomains
		matchedAny = true
	}

	var cidrs []string
	for _, raw := range r.IP {
		ipStr := strings.TrimSpace(raw)
		if ipStr == "" {
			continue
		}
		lower := strings.ToLower(ipStr)
		if lower == "geoip:private" {
			ruleObj["ip_is_private"] = true
			matchedAny = true
			continue
		}
		if strings.HasPrefix(lower, "ext:") {
			continue
		}
		if strings.HasPrefix(lower, "geoip:") {
			if rsCollector != nil {
				appendRuleSet(rsCollector.addGeoip(ipStr[6:]))
			}
			continue
		}
		if _, _, err := net.ParseCIDR(ipStr); err == nil {
			cidrs = append(cidrs, ipStr)
		} else if parsedIP := net.ParseIP(ipStr); parsedIP != nil {
			if parsedIP.To4() != nil {
				cidrs = append(cidrs, ipStr+"/32")
			} else {
				cidrs = append(cidrs, ipStr+"/128")
			}
		}
	}
	if len(cidrs) > 0 {
		ruleObj["ip_cidr"] = cidrs
		matchedAny = true
	}
	if len(ruleSetTags) > 0 {
		ruleObj["rule_set"] = ruleSetTags
		matchedAny = true
	}

	var protos []string
	for _, p := range r.Protocol {
		if t := strings.TrimSpace(p); t != "" {
			protos = append(protos, t)
		}
	}
	if len(protos) > 0 {
		ruleObj["protocol"] = protos
		matchedAny = true
	}

	if netExpr := strings.TrimSpace(r.Network); netExpr != "" {
		var nets []string
		for _, part := range strings.Split(netExpr, ",") {
			n := strings.ToLower(strings.TrimSpace(part))
			if n == "tcp" || n == "udp" {
				nets = append(nets, n)
			}
		}
		if len(nets) == 1 {
			ruleObj["network"] = nets[0]
			matchedAny = true
		} else if len(nets) > 1 {
			ruleObj["network"] = nets
			matchedAny = true
		}
	}

	if portExpr := strings.TrimSpace(r.Port); portExpr != "" {
		var singlePorts []int
		var portRanges []string
		for _, part := range strings.Split(portExpr, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			if strings.Contains(p, "-") {
				bounds := strings.SplitN(p, "-", 2)
				s, e1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
				e, e2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
				if e1 == nil && e2 == nil && s >= 1 && e <= 65535 && s <= e {
					portRanges = append(portRanges, fmt.Sprintf("%d:%d", s, e))
				}
			} else if v, err := strconv.Atoi(p); err == nil && v >= 1 && v <= 65535 {
				singlePorts = append(singlePorts, v)
			}
		}
		if len(singlePorts) > 0 {
			ruleObj["port"] = singlePorts
			matchedAny = true
		}
		if len(portRanges) > 0 {
			ruleObj["port_range"] = portRanges
			matchedAny = true
		}
	}

	if hadMatchers && !matchedAny {
		return nil, false
	}

	targetTag := strings.TrimSpace(r.BalancerTag)
	if targetTag == "" {
		targetTag = strings.TrimSpace(r.OutboundTag)
	}
	if blockedTags[targetTag] {
		ruleObj["action"] = "reject"
	} else if validTargets[targetTag] {
		ruleObj["outbound"] = targetTag
	} else {
		return nil, false
	}

	return ruleObj, true
}
