package core

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	clashYAMLHeaderRe = regexp.MustCompile(`(?i)\b(?:proxies|proxy-providers)\s*:`)
	v2raynPrefixRe    = regexp.MustCompile(`(?i)^v2rayn://`)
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

func extractClashProxiesFromObject(obj map[string]any) []string {
	var res []string
	proxiesRaw := firstNonNil(obj["proxies"], obj["Proxy"])
	if proxies, ok := proxiesRaw.([]any); ok {
		for _, item := range proxies {
			if m, ok := item.(map[string]any); ok {
				if u := ConvertClashProxyToURL(m); u != "" {
					res = append(res, u)
				}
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
							if u := ConvertClashProxyToURL(m); u != "" {
								res = append(res, u)
							}
						}
					}
				}
			}
		}
	}
	return res
}

// ExtractValidNodes extracts valid node URLs from Clash YAML, Sing-Box JSON,
// raw JSON lists, Base64 subscriptions, Surge INI, Quantumult X INI, or plain line lists.
func ExtractValidNodes(text string) []string {
	if text == "" {
		return []string{}
	}
	trimmed := strings.TrimSpace(text)

	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var jsonVal any
		if err := json.Unmarshal([]byte(trimmed), &jsonVal); err == nil {
			if jsonObj, ok := jsonVal.(map[string]any); ok {
				if _, hasOut := jsonObj["outbounds"].([]any); hasOut {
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
		return fmt.Sprintf("ss://%s@%s:%s%s", ui, uriServer, port, hash)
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
