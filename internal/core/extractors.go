package core

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	clashYAMLHeaderRe = regexp.MustCompile(`(?im)^\s*(?:proxies|proxy-providers|Proxy)\s*:`)
	v2raynPrefixRe    = regexp.MustCompile(`(?i)^v2rayn://`)

	singboxNonProxyTypes = map[string]bool{
		"":         true,
		"direct":   true,
		"block":    true,
		"dns":      true,
		"selector": true,
		"urltest":  true,
		"legacy":   true,
	}
)

func extractBase64Candidate(text string) (string, bool) {
	if strings.Contains(text, "://") {
		return "", false
	}
	nonWS := 0
	for i := 0; i < len(text); i++ {
		b := text[i]
		if b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\f' || b == '\v' {
			continue
		}
		if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '+' || b == '/' || b == '=' || b == '-' || b == '_' {
			nonWS++
			continue
		}
		return "", false
	}
	if nonWS <= 20 {
		return "", false
	}
	var bld strings.Builder
	bld.Grow(nonWS + 4)
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch c {
		case ' ', '\t', '\r', '\n', '\f', '\v':
			continue
		case '-':
			bld.WriteByte('+')
		case '_':
			bld.WriteByte('/')
		default:
			bld.WriteByte(c)
		}
	}
	if mod := bld.Len() % 4; mod != 0 {
		for k := 0; k < 4-mod; k++ {
			bld.WriteByte('=')
		}
	}
	return bld.String(), true
}

func extractClashProxyMapsFromObject(obj map[string]any) []map[string]any {
	var res []map[string]any
	proxiesRaw := firstNonNil(obj["proxies"], obj["Proxy"])
	if proxies, ok := proxiesRaw.([]any); ok {
		for _, item := range proxies {
			if m, ok := item.(map[string]any); ok {
				res = append(res, m)
			}
		}
	}
	if providers, ok := obj["proxy-providers"].(map[string]any); ok {
		for _, pRaw := range providers {
			p, ok := pRaw.(map[string]any)
			if !ok {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(anyToString(p["type"])), "inline") {
				if payload, ok := p["payload"].([]any); ok {
					for _, item := range payload {
						if m, ok := item.(map[string]any); ok {
							res = append(res, m)
						}
					}
				}
			}
		}
	}
	return res
}

func extractClashProxiesFromObject(obj map[string]any) []string {
	var res []string
	for _, m := range extractClashProxyMapsFromObject(obj) {
		if u := ConvertClashProxyToURL(m); u != "" {
			res = append(res, u)
		}
	}
	return res
}

func extractClashNodeIRsFromMaps(items []map[string]any) []*NodeIR {
	var res []*NodeIR
	for _, m := range items {
		ir := ClashProxyToNodeIR(m, ParseNodeIROptions{ExtractMetadata: true})
		if ir == nil {
			continue
		}
		if ir.RawFormat == "" && ir.SourceURL == "" && !isRawOnlyClashProtocol(ir.Protocol, false) {
			if u := SerializeNodeIRToURL(ir); u != "" {
				ir.SourceURL = u
			}
		} else if ir.SourceURL == "" && ir.Protocol == "wireguard" && ir.Server != "" && ir.Port > 0 && ir.RawConfig != nil && ir.RawConfig["amnezia-wg-option"] == nil {
			if u := SerializeNodeIRToURL(ir); u != "" {
				ir.SourceURL = u
			}
		}
		res = append(res, ir)
	}
	return res
}

func isLikelyClashProxyListYAML(arr []any) bool {
	if len(arr) == 0 {
		return false
	}
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			return false
		}
		t := strings.ToLower(strings.TrimSpace(anyToString(m["type"])))
		if t == "" || clashNonProxyGroupTypes[t] {
			continue
		}
		if strings.TrimSpace(anyToString(m["name"])) != "" {
			return true
		}
	}
	return false
}

func isLikelySingboxObjectList(arr []any) bool {
	if len(arr) == 0 {
		return false
	}
	found := false
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			return false
		}
		if _, hasURL := m["url"]; hasURL {
			return false
		}
		t := strings.ToLower(strings.TrimSpace(anyToString(m["type"])))
		if t != "" {
			found = true
		}
	}
	return found
}

// ExtractNodeIRs parses any supported subscription/config text directly into structured NodeIRs without lossy URI downgrade.
func ExtractNodeIRs(text string) []*NodeIR {
	irs, _ := ExtractNodesWithFormat(text)
	return irs
}

// ExtractNodesWithFormat parses any supported subscription/config text into NodeIRs and returns the detected format label.
func ExtractNodesWithFormat(text string) ([]*NodeIR, string) {
	return extractNodesWithFormatDepth(text, 0)
}

func extractNodesWithFormatDepth(text string, depth int) ([]*NodeIR, string) {
	if text == "" || depth > 2 {
		return []*NodeIR{}, ""
	}
	trimmed := strings.TrimSpace(text)

	// 1. JSON formats: Sing-Box config/objects/endpoints, Clash JSON, raw node lists.
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var jsonVal any
		if err := json.Unmarshal([]byte(trimmed), &jsonVal); err == nil {
			if irs := ExtractSingboxNodeIRs(jsonVal); len(irs) > 0 {
				return irs, "singbox-json"
			}
			if jsonObj, ok := jsonVal.(map[string]any); ok {
				if maps := extractClashProxyMapsFromObject(jsonObj); len(maps) > 0 {
					if irs := extractClashNodeIRsFromMaps(maps); len(irs) > 0 {
						return irs, "clash-json"
					}
				}
			}
			var rawNodeList []any
			if arr, ok := jsonVal.([]any); ok {
				rawNodeList = arr
			} else if jsonObj, ok := jsonVal.(map[string]any); ok {
				if arr, ok := jsonObj["nodes"].([]any); ok {
					rawNodeList = arr
				}
			}
			if rawNodeList != nil {
				var irs []*NodeIR
				for _, item := range rawNodeList {
					m, ok := item.(map[string]any)
					if !ok {
						continue
					}
					rawFormat := strings.ToLower(strings.TrimSpace(anyToString(m["rawFormat"])))
					if rawCfg, ok := m["rawConfig"].(map[string]any); ok && len(rawCfg) > 0 && rawFormat != "" {
						var ir *NodeIR
						switch rawFormat {
						case "clash":
							ir = ClashProxyToNodeIR(rawCfg, ParseNodeIROptions{ExtractMetadata: true})
						case "singbox-endpoint":
							ir = SingboxObjectToNodeIR(rawCfg, true)
						case "singbox-outbound":
							ir = SingboxObjectToNodeIR(rawCfg, false)
						}
						if ir != nil {
							if nm := strings.TrimSpace(anyToString(m["name"])); nm != "" {
								ir.Name = nm
								meta := ExtractNodeMetadata(nm)
								ir.Metadata = &meta
							}
							irs = append(irs, ir)
							continue
						}
					}
					rawURL := strings.TrimSpace(anyToString(m["url"]))
					if rawURL == "" {
						continue
					}
					if !NodeProtocolRegex.MatchString(rawURL) && !v2raynPrefixRe.MatchString(rawURL) {
						continue
					}
					itemName := strings.TrimSpace(anyToString(m["name"]))
					if itemName != "" {
						rawURL = SetNodeName(rawURL, itemName)
					}
					if ir := ParseURLToNodeIR(rawURL, ParseNodeIROptions{ExtractMetadata: true, Validate: BoolPtr(false)}); ir != nil {
						irs = append(irs, ir)
					}
				}
				if len(irs) > 0 {
					return irs, "json-list"
				}
			}
		}
	}

	// 2. Clash / Mihomo YAML (full config, proxies/Proxy/proxy-providers, or bare proxy list).
	if clashYAMLHeaderRe.MatchString(text) || strings.HasPrefix(trimmed, "- ") {
		var loaded any
		if err := yaml.Unmarshal([]byte(text), &loaded); err == nil {
			switch lv := loaded.(type) {
			case map[string]any:
				if maps := extractClashProxyMapsFromObject(lv); len(maps) > 0 {
					if irs := extractClashNodeIRsFromMaps(maps); len(irs) > 0 {
						return irs, "clash-yaml"
					}
				}
			case []any:
				if isLikelyClashProxyListYAML(lv) {
					var maps []map[string]any
					for _, el := range lv {
						if m, ok := el.(map[string]any); ok {
							maps = append(maps, m)
						}
					}
					if irs := extractClashNodeIRsFromMaps(maps); len(irs) > 0 {
						return irs, "clash-yaml"
					}
				}
			}
		}
	}

	// 3. Base64-encoded subscription (recursively supports Base64-wrapped YAML / JSON / lines).
	if cleanedNorm, ok := extractBase64Candidate(text); ok {
		if dec, err := Base64ToUTF8(cleanedNorm); err == nil {
			if irs, subFmt := extractNodesWithFormatDepth(dec, depth+1); len(irs) > 0 {
				if subFmt == "" || subFmt == "uri" {
					return irs, "base64"
				}
				return irs, "base64+" + subFmt
			}
		}
	}

	// 4. Plain text lines: URI / v2rayn:// / Surge / Quantumult X.
	processed := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(processed, "\n")
	irs := make([]*NodeIR, 0)
	sawSurge, sawQX, sawURI := false, false, false
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		var u string
		switch {
		case v2raynPrefixRe.MatchString(line):
			sawURI = true
			if conv := ParseV2rayNLink(line); conv != "" {
				u = conv
			} else {
				u = line
			}
		case NodeProtocolRegex.MatchString(line):
			sawURI = true
			u = line
		default:
			if surgeURL := ParseSurgeLine(line); surgeURL != "" {
				sawSurge = true
				u = surgeURL
			} else if qxURL := ParseQuantumultXLine(line, true); qxURL != "" {
				sawQX = true
				u = qxURL
			}
		}
		if u == "" {
			continue
		}
		if ir := ParseURLToNodeIR(u, ParseNodeIROptions{ExtractMetadata: true, Validate: BoolPtr(false)}); ir != nil {
			irs = append(irs, ir)
		}
	}
	fmtLabel := ""
	switch {
	case len(irs) == 0:
		fmtLabel = ""
	case sawSurge && !sawURI && !sawQX:
		fmtLabel = "surge"
	case sawQX && !sawURI && !sawSurge:
		fmtLabel = "quanx"
	default:
		fmtLabel = "uri"
	}
	return irs, fmtLabel
}

// ExtractValidNodes extracts valid node URLs from Clash YAML, Sing-Box JSON,
// raw JSON lists, Base64 subscriptions, Surge INI, Quantumult X INI, or plain line lists.
func ExtractValidNodes(text string) []string {
	return extractValidNodesDepth(text, 0)
}

func extractValidNodesDepth(text string, depth int) []string {
	if text == "" || depth > 2 {
		return []string{}
	}
	trimmed := strings.TrimSpace(text)

	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var jsonVal any
		if err := json.Unmarshal([]byte(trimmed), &jsonVal); err == nil {
			if jsonObj, ok := jsonVal.(map[string]any); ok {
				if _, hasOut := jsonObj["outbounds"]; hasOut {
					if nodes := ExtractSingboxNodes(jsonObj); len(nodes) > 0 {
						return nodes
					}
				}
				if nodes := extractClashProxiesFromObject(jsonObj); len(nodes) > 0 {
					return nodes
				}
			}
			var rawNodeList []any
			if arr, ok := jsonVal.([]any); ok {
				rawNodeList = arr
			} else if jsonObj, ok := jsonVal.(map[string]any); ok {
				if arr, ok := jsonObj["nodes"].([]any); ok {
					rawNodeList = arr
				}
			}
			if rawNodeList != nil {
				var nodes []string
				for _, item := range rawNodeList {
					m, ok := item.(map[string]any)
					if !ok {
						continue
					}
					rawURL := strings.TrimSpace(anyToString(m["url"]))
					if rawURL == "" {
						continue
					}
					if !NodeProtocolRegex.MatchString(rawURL) && !v2raynPrefixRe.MatchString(rawURL) {
						continue
					}
					itemName := strings.TrimSpace(anyToString(m["name"]))
					if itemName != "" {
						rawURL = SetNodeName(rawURL, itemName)
					}
					nodes = append(nodes, rawURL)
				}
				if len(nodes) > 0 {
					return nodes
				}
			}
		}
	}

	if clashYAMLHeaderRe.MatchString(text) {
		var loaded any
		if err := yaml.Unmarshal([]byte(text), &loaded); err == nil {
			if yamlObj, ok := loaded.(map[string]any); ok {
				if nodes := extractClashProxiesFromObject(yamlObj); len(nodes) > 0 {
					return nodes
				}
			}
		}
	}

	processed := text
	if cleanedNorm, ok := extractBase64Candidate(text); ok {
		if dec, err := Base64ToUTF8(cleanedNorm); err == nil {
			if clashYAMLHeaderRe.MatchString(dec) || strings.HasPrefix(strings.TrimSpace(dec), "{") || strings.HasPrefix(strings.TrimSpace(dec), "[") {
				if nodes := extractValidNodesDepth(dec, depth+1); len(nodes) > 0 {
					return nodes
				}
			}
			processed = dec
		}
	}

	processed = strings.ReplaceAll(processed, "\r\n", "\n")
	lines := strings.Split(processed, "\n")
	nodes := make([]string, 0)
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if v2raynPrefixRe.MatchString(line) {
			if conv := ParseV2rayNLink(line); conv != "" {
				nodes = append(nodes, conv)
			} else {
				nodes = append(nodes, line)
			}
			continue
		}
		if NodeProtocolRegex.MatchString(line) {
			nodes = append(nodes, line)
			continue
		}
		if surgeURL := ParseSurgeLine(line); surgeURL != "" {
			nodes = append(nodes, surgeURL)
			continue
		}
		if qxURL := ParseQuantumultXLine(line, true); qxURL != "" {
			nodes = append(nodes, qxURL)
		}
	}
	return nodes
}

// --- Sing-Box outbound -> URI extraction ---

func singboxTLSParams(ob map[string]any) [][2]string {
	var params [][2]string
	if tlsObj, ok := ob["tls"].(map[string]any); ok && tlsObj["enabled"] == true {
		if sn := anyToString(tlsObj["server_name"]); sn != "" {
			params = append(params, [2]string{"sni", sn})
		}
		if tlsObj["insecure"] == true {
			params = append(params, [2]string{"allowInsecure", "1"})
		}
		if alpn := readStringList(tlsObj["alpn"]); len(alpn) > 0 {
			params = append(params, [2]string{"alpn", strings.Join(alpn, ",")})
		}
		if utls, ok := tlsObj["utls"].(map[string]any); ok && anyToString(utls["fingerprint"]) != "" {
			params = append(params, [2]string{"fp", anyToString(utls["fingerprint"])})
		}
		if reality, ok := tlsObj["reality"].(map[string]any); ok && reality["enabled"] == true {
			params = append(params, [2]string{"security", "reality"})
			if pbk := anyToString(reality["public_key"]); pbk != "" {
				params = append(params, [2]string{"pbk", pbk})
			}
			if sid := anyToString(reality["short_id"]); sid != "" {
				params = append(params, [2]string{"sid", sid})
			}
		} else {
			params = append(params, [2]string{"security", "tls"})
		}
	}
	if flow := anyToString(ob["flow"]); flow != "" {
		params = append(params, [2]string{"flow", flow})
	}
	if tr, ok := ob["transport"].(map[string]any); ok {
		if t := anyToString(tr["type"]); t != "" && t != "tcp" {
			params = append(params, [2]string{"type", t})
			if p := anyToString(tr["path"]); p != "" {
				params = append(params, [2]string{"path", p})
			}
			hdrs, _ := tr["headers"].(map[string]any)
			var th string
			switch hv := tr["host"].(type) {
			case []any:
				if len(hv) > 0 {
					th = anyToString(hv[0])
				}
			case []string:
				if len(hv) > 0 {
					th = hv[0]
				}
			default:
				th = anyToString(firstNonNil(tr["host"], hdrs["Host"], hdrs["host"]))
			}
			if th != "" {
				params = append(params, [2]string{"host", th})
			}
			if sn := anyToString(tr["service_name"]); sn != "" {
				params = append(params, [2]string{"serviceName", sn})
			}
		}
	}
	return params
}

func buildSingboxQuery(params [][2]string) string {
	qp := &QueryParams{}
	for _, kv := range params {
		if kv[1] != "" {
			qp.Set(kv[0], kv[1])
		}
	}
	qs := qp.String()
	if qs == "" {
		return ""
	}
	return "?" + qs
}

// SingboxOutboundToURL converts a sing-box outbound object to a share URI.
func SingboxOutboundToURL(ob map[string]any) string {
	if ob == nil {
		return ""
	}
	typ := strings.ToLower(anyToString(ob["type"]))
	server := anyToString(ob["server"])
	portRaw := firstNonNil(ob["server_port"], ob["port"])
	portNum, portOK := anyToFiniteFloat(portRaw)
	port := anyToString(portRaw)
	name := anyToString(ob["tag"])
	if server == "" || port == "" || (portOK && (portNum < 1 || portNum > 65535)) || port == "0" {
		return ""
	}
	uriServer := FormatURIServer(server)
	hash := ""
	if name != "" {
		hash = "#" + JSEncodeURIComponent(name)
	}

	switch typ {
	case "vless":
		params := singboxTLSParams(ob)
		if enc := anyToString(ob["encryption"]); enc != "" {
			params = append(params, [2]string{"encryption", enc})
		} else {
			params = append(params, [2]string{"encryption", "none"})
		}
		return fmt.Sprintf("vless://%s@%s:%s%s%s", anyToString(ob["uuid"]), uriServer, port, buildSingboxQuery(params), hash)
	case "vmess":
		tr, _ := ob["transport"].(map[string]any)
		hdrs, _ := tr["headers"].(map[string]any)
		tlsObj, _ := ob["tls"].(map[string]any)
		var tHost string
		switch hv := tr["host"].(type) {
		case []any:
			if len(hv) > 0 {
				tHost = anyToString(hv[0])
			}
		default:
			tHost = anyToString(firstNonNil(tr["host"], hdrs["Host"], hdrs["host"]))
		}
		netType := anyToString(tr["type"])
		if netType == "" {
			netType = "tcp"
		}
		tlsVal := ""
		if tlsObj["enabled"] == true {
			tlsVal = "tls"
		}
		obj := &OrderedObject{}
		obj.Set("v", "2")
		obj.Set("ps", name)
		obj.Set("add", server)
		obj.Set("port", port)
		obj.Set("id", ob["uuid"])
		obj.Set("aid", anyToString(firstNonNil(ob["alter_id"], 0)))
		scy := anyToString(ob["security"])
		if scy == "" {
			scy = "auto"
		}
		obj.Set("scy", scy)
		obj.Set("net", netType)
		obj.Set("type", "none")
		obj.Set("host", tHost)
		obj.Set("path", anyToString(tr["path"]))
		obj.Set("tls", tlsVal)
		obj.Set("sni", anyToString(tlsObj["server_name"]))
		js, _ := MarshalOrderedJSON(obj)
		return "vmess://" + UTF8ToBase64URL(js)
	case "trojan":
		params := singboxTLSParams(ob)
		return fmt.Sprintf("trojan://%s@%s:%s%s%s", JSEncodeURIComponent(anyToString(ob["password"])), uriServer, port, buildSingboxQuery(params), hash)
	case "shadowsocks":
		method := anyToString(ob["method"])
		if method == "" {
			method = "aes-256-gcm"
		}
		pwd := anyToString(ob["password"])
		ui := strings.TrimRight(UTF8ToBase64(method+":"+pwd), "=")
		qp := &QueryParams{}
		if plugin := anyToString(ob["plugin"]); plugin != "" {
			pv := plugin
			if opts := anyToString(ob["plugin_opts"]); opts != "" {
				pv += ";" + opts
			}
			qp.Set("plugin", pv)
		}
		qs := qp.String()
		if qs != "" {
			qs = "?" + qs
		}
		return fmt.Sprintf("ss://%s@%s:%s%s%s", ui, uriServer, port, qs, hash)
	case "hysteria2", "hy2":
		params := singboxTLSParams(ob)
		if obfs, ok := ob["obfs"].(map[string]any); ok && anyToString(obfs["type"]) != "" {
			params = append(params, [2]string{"obfs", anyToString(obfs["type"])})
			if p := anyToString(obfs["password"]); p != "" {
				params = append(params, [2]string{"obfs-password", p})
			}
		}
		return fmt.Sprintf("hysteria2://%s@%s:%s%s%s", JSEncodeURIComponent(anyToString(ob["password"])), uriServer, port, buildSingboxQuery(params), hash)
	case "tuic":
		params := singboxTLSParams(ob)
		if cc := anyToString(ob["congestion_control"]); cc != "" {
			params = append(params, [2]string{"congestion_control", cc})
		}
		auth := JSEncodeURIComponent(anyToString(ob["uuid"])) + ":" + JSEncodeURIComponent(anyToString(ob["password"]))
		return fmt.Sprintf("tuic://%s@%s:%s%s%s", auth, uriServer, port, buildSingboxQuery(params), hash)
	case "anytls":
		params := singboxTLSParams(ob)
		return fmt.Sprintf("anytls://%s@%s:%s%s%s", JSEncodeURIComponent(anyToString(ob["password"])), uriServer, port, buildSingboxQuery(params), hash)
	}
	return ""
}

// SingboxObjectToNodeIR converts a sing-box outbound or 1.11+ endpoint object into a lossless NodeIR.
func SingboxObjectToNodeIR(obj map[string]any, isEndpoint bool) *NodeIR {
	if obj == nil {
		return nil
	}
	rawType := strings.ToLower(strings.TrimSpace(anyToString(obj["type"])))
	if singboxNonProxyTypes[rawType] {
		return nil
	}
	protocol := rawType
	switch rawType {
	case "shadowsocks":
		protocol = "ss"
	case "socks":
		protocol = "socks5"
	case "hy2":
		protocol = "hysteria2"
	case "hy":
		protocol = "hysteria"
	case "wg":
		protocol = "wireguard"
	case "mieru":
		protocol = "mierus"
	case "naive":
		protocol = "naive+https"
	}

	tag := strings.TrimSpace(anyToString(obj["tag"]))
	server := strings.TrimSpace(anyToString(firstNonNil(obj["server"], obj["remote_address"])))
	portRaw := firstNonNil(obj["server_port"], obj["port"], obj["remote_port"])
	portFloat, portOK := anyToFiniteFloat(portRaw)
	port := int(portFloat)
	if !portOK || float64(port) != portFloat || port < 1 || port > 65535 {
		port = 0
	}

	var peer0 map[string]any
	if peers, ok := obj["peers"].([]any); ok && len(peers) > 0 {
		if p0, ok := peers[0].(map[string]any); ok {
			peer0 = p0
		}
	}
	if server == "" && peer0 != nil {
		server = strings.TrimSpace(anyToString(firstNonNil(peer0["address"], peer0["server"])))
	}
	if port == 0 && peer0 != nil {
		pf, ok := anyToFiniteFloat(firstNonNil(peer0["port"], peer0["server_port"]))
		p := int(pf)
		if ok && float64(p) == pf && p >= 1 && p <= 65535 {
			port = p
		}
	}

	if tag == "" {
		if server != "" {
			tag = fmt.Sprintf("%s-%s", protocol, server)
		} else {
			tag = protocol
		}
	}

	rawFormat := "singbox-outbound"
	if isEndpoint || rawType == "tailscale" || (rawType == "wireguard" && obj["address"] != nil) {
		rawFormat = "singbox-endpoint"
	}

	ir := &NodeIR{
		Name:        tag,
		Protocol:    protocol,
		Server:      server,
		Port:        port,
		DialerProxy: anyToString(obj["detour"]),
		RawFormat:   rawFormat,
		RawConfig:   CloneRawMap(obj),
	}
	meta := ExtractNodeMetadata(tag)
	ir.Metadata = &meta

	if tfo, ok := obj["tcp_fast_open"].(bool); ok {
		ir.TFO = &tfo
	}

	// Auth extraction
	auth := &NodeIRAuth{}
	hasAuth := false
	if u := anyToString(obj["uuid"]); u != "" {
		auth.UUID = u
		hasAuth = true
	}
	if p := anyToString(obj["password"]); p != "" {
		auth.Password = p
		hasAuth = true
	}
	if un := anyToString(obj["username"]); un != "" {
		auth.Username = un
		hasAuth = true
	}
	if m := anyToString(firstNonNil(obj["method"], obj["security"])); m != "" && (protocol == "ss" || protocol == "vmess") {
		auth.Cipher = m
		hasAuth = true
	}
	if aidVal, ok := anyToFiniteFloat(obj["alter_id"]); ok {
		a := int(aidVal)
		if a < 0 {
			a = 0
		}
		auth.AlterID = &a
		hasAuth = true
	}
	if pk := anyToString(obj["private_key"]); pk != "" {
		auth.PrivateKey = pk
		hasAuth = true
	}
	if pub := anyToString(firstNonNil(obj["peer_public_key"], obj["remote_public_key"], obj["public_key"], peer0["public_key"])); pub != "" {
		auth.PublicKey = pub
		hasAuth = true
	}
	if psk := anyToString(firstNonNil(obj["pre_shared_key"], peer0["pre_shared_key"])); psk != "" {
		auth.PresharedKey = psk
		hasAuth = true
	}
	if f := anyToString(obj["flow"]); f != "" {
		auth.Flow = f
		hasAuth = true
	}
	if e := anyToString(obj["encryption"]); e != "" {
		auth.Encryption = e
		hasAuth = true
	}
	if hasAuth {
		ir.Auth = auth
	}

	// Transport extraction
	if tr, ok := obj["transport"].(map[string]any); ok {
		trType := strings.ToLower(strings.TrimSpace(anyToString(tr["type"])))
		if trType == "" {
			trType = "tcp"
		}
		nTr := &NodeIRTransport{Type: trType}
		if p := anyToString(tr["path"]); p != "" {
			nTr.Path = p
		}
		if sn := anyToString(tr["service_name"]); sn != "" {
			nTr.ServiceName = sn
		}
		if hdrs, ok := tr["headers"].(map[string]any); ok && len(hdrs) > 0 {
			nTr.Headers = CloneRawMap(hdrs)
		}
		if h := firstNonNil(tr["host"], nTr.Headers["Host"], nTr.Headers["host"]); h != nil {
			nTr.Host = cloneRawValue(h)
		}
		ir.Transport = nTr
	}

	// TLS / Reality extraction
	if tlsObj, ok := obj["tls"].(map[string]any); ok && tlsObj["enabled"] == true {
		tl := &NodeIRTls{Enabled: true, Security: "tls"}
		if sn := anyToString(tlsObj["server_name"]); sn != "" {
			tl.SNI = &sn
		}
		if ins, ok := tlsObj["insecure"].(bool); ok {
			tl.SkipCertVerify = &ins
		}
		if alpn := readStringList(tlsObj["alpn"]); len(alpn) > 0 {
			tl.ALPN = alpn
		}
		if utls, ok := tlsObj["utls"].(map[string]any); ok {
			if fp := anyToString(utls["fingerprint"]); fp != "" {
				tl.ClientFingerprint = fp
			}
		}
		if reality, ok := tlsObj["reality"].(map[string]any); ok && reality["enabled"] == true {
			tl.Security = "reality"
			tl.Reality = &NodeIRReality{
				PublicKey: anyToString(reality["public_key"]),
				ShortID:   anyToString(reality["short_id"]),
			}
		}
		ir.TLS = tl
		if protocol == "http" {
			ir.Protocol = "https"
		}
	}

	// Protocol-specific params
	pp := make(map[string]any)
	switch protocol {
	case "ss":
		if p := anyToString(obj["plugin"]); p != "" {
			pp["plugin"] = p
		}
		if po := anyToString(obj["plugin_opts"]); po != "" {
			opts := make(map[string]any)
			for _, part := range strings.Split(po, ";") {
				kv := strings.SplitN(part, "=", 2)
				if len(kv) == 2 && strings.TrimSpace(kv[0]) != "" {
					opts[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
				} else if len(kv) == 1 && strings.TrimSpace(kv[0]) != "" {
					opts[strings.TrimSpace(kv[0])] = true
				}
			}
			if len(opts) > 0 {
				pp["pluginOpts"] = opts
			}
		}
	case "hysteria2":
		if obfs, ok := obj["obfs"].(map[string]any); ok {
			if t := anyToString(obfs["type"]); t != "" {
				pp["obfs"] = t
			}
			if p := anyToString(obfs["password"]); p != "" {
				pp["obfsPassword"] = p
			}
		}
		if obj["up_mbps"] != nil {
			pp["up"] = obj["up_mbps"]
		}
		if obj["down_mbps"] != nil {
			pp["down"] = obj["down_mbps"]
		}
		if obj["server_ports"] != nil {
			pp["ports"] = obj["server_ports"]
		}
	case "tuic":
		if cc := anyToString(obj["congestion_control"]); cc != "" {
			pp["congestionController"] = cc
		}
		if urm := anyToString(obj["udp_relay_mode"]); urm != "" {
			pp["udpRelayMode"] = urm
		}
		if z, ok := obj["zero_rtt_handshake"].(bool); ok {
			pp["zeroRttHandshake"] = z
		}
	case "wireguard":
		addrs := CollectRawWireguardAddresses(obj["address"], obj["local_address"])
		if len(addrs) > 0 {
			pp["addresses"] = addrs
		}
		ipv4, ipv6 := ExtractWireguardBareIPPair(addrs)
		if ipv4 != "" {
			pp["ip"] = ipv4
		}
		if ipv6 != "" {
			pp["ipv6"] = ipv6
		}
		if aips := firstNonNil(obj["allowed_ips"], peer0["allowed_ips"]); aips != nil {
			pp["allowedIps"] = cloneRawValue(aips)
		}
		if res := ParseWireguardReserved(firstNonNil(obj["reserved"], peer0["reserved"])); res != nil {
			pp["reserved"] = res
		}
		if obj["mtu"] != nil {
			pp["mtu"] = obj["mtu"]
		}
	case "masque":
		addrs := CollectRawWireguardAddresses(obj["local_address"], obj["local_addresses"])
		if len(addrs) > 0 {
			pp["ip"] = addrs[0]
		}
		if obj["mtu"] != nil {
			pp["mtu"] = obj["mtu"]
		}
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}

	// Best-effort canonical SourceURL for URI-capable protocols.
	if server != "" && port > 0 && protocol != "masque" && protocol != "openvpn" && protocol != "tailscale" && protocol != "ssh" {
		if u := SerializeNodeIRToURL(ir); u != "" {
			ir.SourceURL = u
		} else if u := SingboxOutboundToURL(obj); u != "" {
			ir.SourceURL = u
		}
	}
	return ir
}

// ExtractSingboxNodeIRs extracts supported outbounds and 1.11+ endpoints from a parsed sing-box JSON value.
func ExtractSingboxNodeIRs(jsonVal any) []*NodeIR {
	if jsonVal == nil {
		return nil
	}
	var res []*NodeIR
	switch v := jsonVal.(type) {
	case map[string]any:
		hasContainer := false
		if ov, exists := v["outbounds"]; exists && ov != nil {
			hasContainer = true
			switch list := ov.(type) {
			case []any:
				for _, item := range list {
					if ob, ok := item.(map[string]any); ok {
						if ir := SingboxObjectToNodeIR(ob, false); ir != nil {
							res = append(res, ir)
						}
					}
				}
			case map[string]any:
				if ir := SingboxObjectToNodeIR(list, false); ir != nil {
					res = append(res, ir)
				}
			}
		}
		if ev, exists := v["endpoints"]; exists && ev != nil {
			hasContainer = true
			switch list := ev.(type) {
			case []any:
				for _, item := range list {
					if ep, ok := item.(map[string]any); ok {
						if ir := SingboxObjectToNodeIR(ep, true); ir != nil {
							res = append(res, ir)
						}
					}
				}
			case map[string]any:
				if ir := SingboxObjectToNodeIR(list, true); ir != nil {
					res = append(res, ir)
				}
			}
		}
		if !hasContainer {
			if _, hasProxies := v["proxies"]; hasProxies {
				return nil
			}
			if _, hasProviders := v["proxy-providers"]; hasProviders {
				return nil
			}
			if rawType := strings.ToLower(strings.TrimSpace(anyToString(v["type"]))); rawType != "" && !singboxNonProxyTypes[rawType] {
				// Avoid misclassifying a Clash single proxy JSON object (which uses `name` + `server` + `port`).
				_, hasClashName := v["name"]
				_, hasSingboxTag := v["tag"]
				_, hasServerPort := v["server_port"]
				if hasSingboxTag || hasServerPort || !hasClashName {
					if ir := SingboxObjectToNodeIR(v, false); ir != nil {
						res = append(res, ir)
					}
				}
			}
		}
	case []any:
		if isLikelySingboxObjectList(v) {
			for _, item := range v {
				if ob, ok := item.(map[string]any); ok {
					if ir := SingboxObjectToNodeIR(ob, false); ir != nil {
						res = append(res, ir)
					}
				}
			}
		}
	}
	return res
}

// ExtractSingboxNodes extracts supported outbounds from a sing-box JSON config object.
func ExtractSingboxNodes(config map[string]any) []string {
	if config == nil {
		return nil
	}
	var outbounds []any
	switch ov := config["outbounds"].(type) {
	case []any:
		outbounds = ov
	case map[string]any:
		outbounds = []any{ov}
	default:
		return nil
	}
	var res []string
	for _, item := range outbounds {
		if ob, ok := item.(map[string]any); ok {
			if u := SingboxOutboundToURL(ob); u != "" {
				res = append(res, u)
			}
		}
	}
	return res
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
