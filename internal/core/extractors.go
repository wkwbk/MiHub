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
	allWhitespaceRe   = regexp.MustCompile(`\s`)
	base64TestRe      = regexp.MustCompile(`^[A-Za-z0-9+/=]+$`)
	v2raynPrefixRe    = regexp.MustCompile(`(?i)^v2rayn://`)
	surgeKVRe         = regexp.MustCompile(`^([\w-]+)\s*=\s*(.+)$`)
	surgeLineRe       = regexp.MustCompile(`^([^=]+?)\s*=\s*(.+)$`)
	qxIdentAssignRe   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*=`)
	qxStripTagRe      = regexp.MustCompile(`["']`)
	wsHostHeaderRe    = regexp.MustCompile(`(?i)Host:([^|]+)`)

	ss2022KeyLengths = map[string]int{
		"2022-blake3-aes-128-gcm": 16,
		"2022-blake3-aes-256-gcm": 32,
	}
	ss2022OrderedCiphers = []string{
		"2022-blake3-aes-128-gcm",
		"2022-blake3-aes-256-gcm",
	}
)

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
	cleanedText := allWhitespaceRe.ReplaceAllString(text, "")
	norm := NormalizeBase64String(cleanedText)
	if base64TestRe.MatchString(norm) && len(norm) > 20 {
		if dec, err := Base64ToUTF8(norm); err == nil {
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
	port := anyToString(firstNonNil(ob["server_port"], ob["port"]))
	name := anyToString(ob["tag"])
	if server == "" || port == "" {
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
	outbounds, ok := config["outbounds"].([]any)
	if !ok {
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

// --- Surge INI parser (fixes extract-quanx-ini routing bug by checking rhs params[0]) ---

func trimQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

func splitCommaTrim(s string) []string {
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func cleanIniName(raw string) string {
	raw = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(raw), `"`, ""), `'`, "")
	return multiSpaceRe.ReplaceAllString(raw, " ")
}

// ParseSurgeLine parses a Surge INI proxy line into a canonical share URI.
// Unlike the legacy TS parseSurgeLine regex, it validates the right-hand protocol token so
// Quantumult X lines like `anytls=host:port, ...` are NOT misparsed as Surge.
func ParseSurgeLine(line string) string {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") || strings.HasPrefix(t, "[") {
		return ""
	}
	m := surgeLineRe.FindStringSubmatch(t)
	if m == nil {
		return ""
	}
	leftKey := strings.TrimSpace(m[1])
	rhs := m[2]
	params := splitCommaTrim(rhs)
	if len(params) < 3 {
		return ""
	}
	firstLower := strings.ToLower(params[0])

	// Surge line uses `Name = protocol, server, port, ...` (or legacy `ss = Name, server, port, method, pass`).
	// Quantumult X uses `protocol=server:port, ...` or `protocol=Name, server, port, ...`!
	// When `firstLower` is a known Surge protocol keyword, parse as Surge; otherwise let QX parser handle it.
	switch firstLower {
	case "trojan":
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		pwd := ""
		var urlParams []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				if k == "password" {
					pwd = v
				} else if k == "sni" {
					urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
				} else if k == "skip-cert-verify" && v == "true" {
					urlParams = append(urlParams, "allowInsecure=1")
				}
			} else if pwd == "" && opt != "" {
				pwd = trimQuotes(opt)
			}
		}
		if pwd == "" {
			return ""
		}
		fn := cleanIniName(leftKey)
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		return fmt.Sprintf("trojan://%s@%s:%s%s#%s", JSEncodeURIComponent(pwd), server, port, qs, JSEncodeURIComponent(fn))

	case "snell":
		if len(params) < 4 {
			return ""
		}
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		psk := ""
		version := 4
		reuse := true
		tfo := false
		var obfsMode, obfsHost string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				switch k {
				case "psk":
					psk = v
				case "version":
					if n, err := parseLeadingInt(v); err == nil {
						version = n
					}
				case "obfs":
					obfsMode = v
				case "obfs-host":
					obfsHost = v
				case "reuse":
					reuse = v == "true"
				case "tfo":
					tfo = v == "true"
				}
			} else if psk == "" && opt != "" {
				psk = trimQuotes(opt)
			}
		}
		if psk == "" {
			return ""
		}
		urlParams := []string{
			fmt.Sprintf("version=%d", version),
			fmt.Sprintf("reuse=%v", reuse),
			fmt.Sprintf("tfo=%v", tfo),
		}
		if obfsMode != "" {
			urlParams = append(urlParams, "obfs="+obfsMode)
		}
		if obfsHost != "" {
			urlParams = append(urlParams, "obfs-host="+JSEncodeURIComponent(obfsHost))
		}
		return fmt.Sprintf("snell://%s@%s:%s?%s#%s", JSEncodeURIComponent(psk), server, port, strings.Join(urlParams, "&"), JSEncodeURIComponent(leftKey))

	case "ss", "shadowsocks":
		server, port := params[1], params[2]
		var method, pwd, obfsMode, obfsHost string
		var pos []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				switch k {
				case "encrypt-method", "method", "cipher":
					method = v
				case "password":
					pwd = v
				case "obfs":
					obfsMode = v
				case "obfs-host":
					obfsHost = v
				}
			} else if opt != "" {
				pos = append(pos, trimQuotes(opt))
			}
		}
		if method == "" && len(pos) > 0 {
			method = pos[0]
		}
		if pwd == "" && len(pos) > 1 {
			pwd = pos[1]
		}
		if server == "" || port == "" || method == "" || pwd == "" {
			return ""
		}
		ui := UTF8ToBase64(method + ":" + pwd)
		fn := cleanIniName(leftKey)
		var urlParams []string
		if obfsMode != "" {
			urlParams = append(urlParams, "plugin=obfs", "obfs="+JSEncodeURIComponent(obfsMode))
			if obfsHost != "" {
				urlParams = append(urlParams, "obfs-host="+JSEncodeURIComponent(obfsHost))
			}
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		return fmt.Sprintf("ss://%s@%s:%s%s#%s", ui, server, port, qs, JSEncodeURIComponent(fn))

	case "http", "https", "https-proxy":
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		isHTTPS := strings.HasPrefix(strings.ToLower(t), "https-proxy") || firstLower == "https" || firstLower == "https-proxy"
		scheme := "http"
		if isHTTPS {
			scheme = "https"
		}
		var user, pwd string
		var pos []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				if k == "username" {
					user = v
				} else if k == "password" {
					pwd = v
				}
			} else if opt != "" {
				pos = append(pos, trimQuotes(opt))
			}
		}
		if user == "" && len(pos) > 0 {
			user = pos[0]
		}
		if pwd == "" && len(pos) > 1 {
			pwd = pos[1]
		}
		auth := ""
		if user != "" {
			auth = JSEncodeURIComponent(user)
			if pwd != "" {
				auth += ":" + JSEncodeURIComponent(pwd)
			}
			auth += "@"
		}
		fn := cleanIniName(leftKey)
		return fmt.Sprintf("%s://%s%s:%s#%s", scheme, auth, server, port, JSEncodeURIComponent(fn))

	case "socks5":
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		var user, pwd string
		var pos []string
		var urlParams []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				switch k {
				case "username":
					user = v
				case "password":
					pwd = v
				case "tls":
					if v == "true" {
						urlParams = append(urlParams, "tls=1")
					}
				case "sni":
					urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
				case "skip-cert-verify":
					if v == "true" {
						urlParams = append(urlParams, "allowInsecure=1")
					}
				}
			} else if opt != "" {
				pos = append(pos, trimQuotes(opt))
			}
		}
		if user == "" && len(pos) > 0 {
			user = pos[0]
		}
		if pwd == "" && len(pos) > 1 {
			pwd = pos[1]
		}
		auth := ""
		if user != "" {
			auth = JSEncodeURIComponent(user)
			if pwd != "" {
				auth += ":" + JSEncodeURIComponent(pwd)
			}
			auth += "@"
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		fn := cleanIniName(leftKey)
		return fmt.Sprintf("socks5://%s%s:%s%s#%s", auth, server, port, qs, JSEncodeURIComponent(fn))

	case "hysteria2", "hy2":
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		pwd := ""
		var urlParams []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				switch k {
				case "password":
					pwd = v
				case "sni":
					urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
				case "skip-cert-verify":
					if v == "true" {
						urlParams = append(urlParams, "insecure=1")
					}
				case "download-bandwidth":
					urlParams = append(urlParams, "down="+JSEncodeURIComponent(v))
				}
			} else if pwd == "" && opt != "" {
				pwd = trimQuotes(opt)
			}
		}
		if pwd == "" {
			return ""
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		return fmt.Sprintf("hysteria2://%s@%s:%s%s#%s", JSEncodeURIComponent(pwd), server, port, qs, JSEncodeURIComponent(leftKey))

	case "tuic", "tuic-v5":
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		var token, uuid, pwd string
		var urlParams []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				switch k {
				case "token":
					token = v
				case "uuid":
					uuid = v
				case "password":
					pwd = v
				case "sni":
					urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
				case "alpn":
					urlParams = append(urlParams, "alpn="+JSEncodeURIComponent(v))
				case "skip-cert-verify":
					if v == "true" {
						urlParams = append(urlParams, "insecure=1")
					}
				}
			} else if token == "" && uuid == "" && opt != "" {
				token = trimQuotes(opt)
			}
		}
		auth := ""
		if uuid != "" && pwd != "" {
			auth = JSEncodeURIComponent(uuid) + ":" + JSEncodeURIComponent(pwd)
		} else if token != "" {
			auth = JSEncodeURIComponent(token)
		} else if uuid != "" {
			auth = JSEncodeURIComponent(uuid)
		}
		if auth == "" {
			return ""
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		return fmt.Sprintf("tuic://%s@%s:%s%s#%s", auth, server, port, qs, JSEncodeURIComponent(leftKey))

	case "vless":
		if len(params) < 4 {
			return ""
		}
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		var uuid, trType, security string
		enc := "none"
		isHU := false
		var urlParams []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				switch k {
				case "username", "uuid":
					uuid = v
				case "flow":
					if v != "" {
						urlParams = append(urlParams, "flow="+JSEncodeURIComponent(v))
					}
				case "encryption":
					if v != "" && !strings.EqualFold(v, "none") {
						enc = v
					}
				case "reality-public-key":
					if v != "" {
						security = "reality"
						urlParams = append(urlParams, "pbk="+JSEncodeURIComponent(v))
					}
				case "reality-short-id":
					if v != "" {
						urlParams = append(urlParams, "sid="+JSEncodeURIComponent(v))
					}
				case "client-fingerprint":
					if v != "" {
						urlParams = append(urlParams, "fp="+JSEncodeURIComponent(v))
					}
				case "alpn":
					if v != "" {
						urlParams = append(urlParams, "alpn="+JSEncodeURIComponent(v))
					}
				case "sni":
					if v != "" {
						urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
					}
				case "ws":
					if v == "true" && !isHU {
						trType = "ws"
					}
				case "ws-http-upgrade":
					if v == "true" {
						isHU = true
						trType = "httpupgrade"
					}
				case "ws-path", "xhttp-path":
					if v != "" {
						urlParams = append(urlParams, "path="+JSEncodeURIComponent(v))
					}
				case "ws-headers":
					if m := wsHostHeaderRe.FindStringSubmatch(v); m != nil {
						urlParams = append(urlParams, "host="+JSEncodeURIComponent(strings.TrimSpace(m[1])))
					}
				case "grpc":
					if v == "true" {
						trType = "grpc"
					}
				case "grpc-service-name":
					if v != "" {
						urlParams = append(urlParams, "serviceName="+JSEncodeURIComponent(v))
					}
				case "grpc-mode", "xhttp-mode":
					if v != "" {
						urlParams = append(urlParams, "mode="+JSEncodeURIComponent(v))
					}
				case "grpc-authority":
					if v != "" {
						urlParams = append(urlParams, "authority="+JSEncodeURIComponent(v))
					}
				case "xhttp":
					if v == "true" {
						trType = "xhttp"
					}
				case "xhttp-host":
					if v != "" {
						urlParams = append(urlParams, "host="+JSEncodeURIComponent(v))
					}
				case "tls":
					if v == "true" && security == "" {
						security = "tls"
					}
				case "skip-cert-verify":
					if v == "true" {
						urlParams = append(urlParams, "allowInsecure=1")
					}
				}
			} else if uuid == "" && opt != "" {
				uuid = trimQuotes(opt)
			}
		}
		if uuid == "" {
			return ""
		}
		finalParams := []string{"encryption=none"}
		if enc != "none" {
			finalParams[0] = "encryption=" + JSEncodeURIComponent(enc)
		}
		if trType != "" {
			finalParams = append(finalParams, "type="+trType)
		}
		if security != "" {
			finalParams = append(finalParams, "security="+security)
		}
		finalParams = append(finalParams, urlParams...)
		return fmt.Sprintf("vless://%s@%s:%s?%s#%s", uuid, server, port, strings.Join(finalParams, "&"), JSEncodeURIComponent(leftKey))

	case "wireguard":
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		privKey := ""
		var urlParams []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				switch k {
				case "private-key":
					privKey = v
				case "peer-public-key", "public-key":
					urlParams = append(urlParams, "publickey="+JSEncodeURIComponent(v))
				case "client-id":
					urlParams = append(urlParams, "reserved="+JSEncodeURIComponent(strings.ReplaceAll(v, "/", ",")))
				case "self-ip":
					urlParams = append(urlParams, "address="+JSEncodeURIComponent(v))
				case "mtu":
					urlParams = append(urlParams, "mtu="+JSEncodeURIComponent(v))
				case "preshared-key":
					urlParams = append(urlParams, "presharedkey="+JSEncodeURIComponent(v))
				}
			}
		}
		if privKey == "" {
			return ""
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		return fmt.Sprintf("wireguard://%s@%s:%s%s#%s", JSEncodeURIComponent(privKey), server, port, qs, JSEncodeURIComponent(leftKey))

	case "anytls":
		server, port := params[1], params[2]
		if server == "" || port == "" {
			return ""
		}
		pwd := ""
		var urlParams []string
		for _, opt := range params[3:] {
			if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
				k := strings.ToLower(kv[1])
				v := trimQuotes(kv[2])
				switch k {
				case "password":
					pwd = v
				case "sni":
					urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
				case "skip-cert-verify":
					if v == "true" {
						urlParams = append(urlParams, "allowInsecure=1")
					}
				case "alpn":
					urlParams = append(urlParams, "alpn="+JSEncodeURIComponent(v))
				case "reuse":
					urlParams = append(urlParams, "reuse="+JSEncodeURIComponent(v))
				}
			} else if pwd == "" && opt != "" {
				pwd = trimQuotes(opt)
			}
		}
		if pwd == "" {
			return ""
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		return fmt.Sprintf("anytls://%s@%s:%s%s#%s", JSEncodeURIComponent(pwd), server, port, qs, JSEncodeURIComponent(leftKey))
	}

	return ""
}

// --- Quantumult X INI parser ---

func parseQXServerPort(token string) (string, string, bool) {
	t := strings.TrimSpace(token)
	if strings.HasPrefix(t, "[") {
		if cb := strings.IndexByte(t, ']'); cb != -1 && cb+2 < len(t) && t[cb+1] == ':' {
			return t[1:cb], t[cb+2:], true
		}
	}
	col := strings.LastIndexByte(t, ':')
	if col <= 0 || col == len(t)-1 {
		return "", "", false
	}
	return t[:col], t[col+1:], true
}

func parseQXKV(items []string) map[string]string {
	m := make(map[string]string)
	for _, p := range items {
		eq := strings.IndexByte(p, '=')
		if eq == -1 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(p[:eq]))
		v := trimQuotes(p[eq+1:])
		if k != "" {
			m[k] = v
		}
	}
	return m
}

// ParseQuantumultXLine parses a Quantumult X proxy line into a canonical share URI.
func ParseQuantumultXLine(line string, allowUntitled bool) string {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") || strings.HasPrefix(t, "[") {
		return ""
	}
	eq := strings.IndexByte(t, '=')
	if eq == -1 {
		return ""
	}
	lhs := strings.ToLower(strings.TrimSpace(t[:eq]))
	cfg := t[eq+1:]
	params := splitCommaTrim(cfg)
	if len(params) == 0 {
		return ""
	}

	switch lhs {
	case "shadowsocks", "ss":
		var name, server, port, method, password string
		var extra []string
		if srv, prt, ok := parseQXServerPort(params[0]); ok {
			kv := parseQXKV(params[1:])
			name = JSDecodeURIComponent(kv["tag"])
			if name == "" && allowUntitled {
				name = "Untitled"
			}
			server, port = srv, prt
			method = JSDecodeURIComponent(kv["method"])
			password = JSDecodeURIComponent(kv["password"])
			extra = params[1:]
		} else if len(params) >= 5 {
			name = JSDecodeURIComponent(params[0])
			server = JSDecodeURIComponent(params[1])
			port = JSDecodeURIComponent(params[2])
			method = JSDecodeURIComponent(params[3])
			password = JSDecodeURIComponent(params[4])
			extra = params[5:]
		} else {
			return ""
		}
		if name == "" || server == "" || port == "" || method == "" || password == "" {
			return ""
		}
		ui := UTF8ToBase64(strings.TrimSpace(method) + ":" + strings.TrimSpace(password))
		fn := cleanIniName(name)
		kv := parseQXKV(extra)
		obfs := kv["obfs"]
		obfsHost := kv["obfs-host"]
		obfsURI := kv["obfs-uri"]
		var urlParams []string
		if obfs == "ws" || obfs == "wss" {
			pp := []string{"v2ray-plugin", "mode=websocket"}
			if obfsHost != "" {
				pp = append(pp, "host="+obfsHost)
			}
			if obfsURI != "" {
				pp = append(pp, "path="+obfsURI)
			}
			if obfs == "wss" {
				pp = append(pp, "tls")
			}
			urlParams = append(urlParams, "plugin="+JSEncodeURIComponent(strings.Join(pp, ";")))
		} else if obfs == "http" || obfs == "tls" {
			urlParams = append(urlParams, "plugin=obfs", "obfs="+JSEncodeURIComponent(obfs))
			if obfsHost != "" {
				urlParams = append(urlParams, "obfs-host="+JSEncodeURIComponent(obfsHost))
			}
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		return fmt.Sprintf("ss://%s@%s:%s%s#%s", ui, strings.TrimSpace(server), strings.TrimSpace(port), qs, JSEncodeURIComponent(fn))

	case "anytls":
		merged := make([]string, 0, len(params))
		for _, p := range params {
			if qxIdentAssignRe.MatchString(p) || strings.ContainsRune(p, ':') || len(merged) < 1 || (len(merged) < 3 && !qxIdentAssignRe.MatchString(p)) {
				merged = append(merged, p)
			} else if len(merged) > 0 {
				merged[len(merged)-1] += "," + p
			}
		}
		var name, server, port string
		var extra []string
		if len(merged) > 0 {
			if srv, prt, ok := parseQXServerPort(merged[0]); ok {
				kv := parseQXKV(merged[1:])
				name = JSDecodeURIComponent(kv["tag"])
				if name == "" && allowUntitled {
					name = "Untitled"
				}
				server, port = srv, prt
				extra = merged[1:]
			} else if len(merged) >= 3 {
				name = JSDecodeURIComponent(merged[0])
				server = JSDecodeURIComponent(merged[1])
				port = JSDecodeURIComponent(merged[2])
				extra = merged[3:]
			} else {
				return ""
			}
		}
		if name == "" || server == "" || port == "" {
			return ""
		}
		pwd := ""
		var urlParams []string
		for _, p := range extra {
			eqIdx := strings.IndexByte(p, '=')
			if eqIdx == -1 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(p[:eqIdx]))
			v := trimQuotes(p[eqIdx+1:])
			if v == "" {
				continue
			}
			switch k {
			case "password":
				pwd = JSDecodeURIComponent(v)
			case "sni", "peer", "tls-host":
				urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
			case "alpn":
				urlParams = append(urlParams, "alpn="+JSEncodeURIComponent(v))
			case "tls-verification":
				if v == "false" {
					urlParams = append(urlParams, "allowInsecure=1")
				}
			}
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		fn := cleanIniName(name)
		return fmt.Sprintf("anytls://%s@%s:%s%s#%s", JSEncodeURIComponent(strings.TrimSpace(pwd)), strings.TrimSpace(server), strings.TrimSpace(port), qs, JSEncodeURIComponent(fn))

	case "trojan":
		var name, server, port, pwd string
		var extra []string
		if srv, prt, ok := parseQXServerPort(params[0]); ok {
			kv := parseQXKV(params[1:])
			name = JSDecodeURIComponent(kv["tag"])
			if name == "" && allowUntitled {
				name = "Untitled"
			}
			server, port = srv, prt
			pwd = JSDecodeURIComponent(kv["password"])
			extra = params[1:]
		} else if len(params) >= 4 {
			name = JSDecodeURIComponent(params[0])
			server = JSDecodeURIComponent(params[1])
			port = JSDecodeURIComponent(params[2])
			pwd = JSDecodeURIComponent(params[3])
			extra = params[4:]
		} else {
			return ""
		}
		if name == "" || server == "" || port == "" || pwd == "" {
			return ""
		}
		var urlParams []string
		hasReality := false
		for _, p := range extra {
			eqIdx := strings.IndexByte(p, '=')
			if eqIdx == -1 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(p[:eqIdx]))
			v := trimQuotes(p[eqIdx+1:])
			if v == "" {
				continue
			}
			switch k {
			case "tls-host", "obfs-host", "sni":
				urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
			case "tls-verification":
				if v == "false" {
					urlParams = append(urlParams, "allowInsecure=1")
				}
			case "reality-base64-pubkey", "reality-pubkey":
				hasReality = true
				urlParams = append(urlParams, "pbk="+JSEncodeURIComponent(v))
			case "reality-hex-shortid", "reality-shortid":
				hasReality = true
				urlParams = append(urlParams, "sid="+JSEncodeURIComponent(v))
			case "obfs":
				if v == "ws" || v == "wss" {
					urlParams = append(urlParams, "type=ws")
				}
			case "obfs-uri":
				urlParams = append(urlParams, "path="+JSEncodeURIComponent(v))
			}
		}
		if hasReality {
			urlParams = append([]string{"security=reality"}, urlParams...)
		}
		urlParams = uniqueStrings(urlParams)
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		fn := cleanIniName(name)
		return fmt.Sprintf("trojan://%s@%s:%s%s#%s", JSEncodeURIComponent(strings.TrimSpace(pwd)), strings.TrimSpace(server), strings.TrimSpace(port), qs, JSEncodeURIComponent(fn))

	case "vless":
		var name, server, port, uuid string
		var extra []string
		if srv, prt, ok := parseQXServerPort(params[0]); ok {
			kv := parseQXKV(params[1:])
			name = JSDecodeURIComponent(kv["tag"])
			if name == "" && allowUntitled {
				name = "Untitled"
			}
			server, port = srv, prt
			uuid = JSDecodeURIComponent(firstNonEmptyString(kv["password"], kv["uuid"]))
			extra = params[1:]
		} else if len(params) >= 4 {
			name = JSDecodeURIComponent(params[0])
			server = JSDecodeURIComponent(params[1])
			port = JSDecodeURIComponent(params[2])
			uuid = JSDecodeURIComponent(params[3])
			extra = params[4:]
		} else {
			return ""
		}
		if name == "" || server == "" || port == "" || uuid == "" {
			return ""
		}
		var urlParams []string
		hasReality, hasTLS, isWS := false, false, false
		for _, p := range extra {
			eqIdx := strings.IndexByte(p, '=')
			if eqIdx == -1 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(p[:eqIdx]))
			v := trimQuotes(p[eqIdx+1:])
			if v == "" {
				continue
			}
			switch k {
			case "transport", "type":
				if strings.EqualFold(v, "ws") {
					isWS = true
				}
				urlParams = append(urlParams, "type="+JSEncodeURIComponent(v))
			case "obfs":
				lv := strings.ToLower(v)
				if lv == "over-tls" {
					hasTLS = true
				} else if lv == "ws" {
					isWS = true
					urlParams = append(urlParams, "type=ws")
				} else if lv == "wss" {
					isWS = true
					hasTLS = true
					urlParams = append(urlParams, "type=ws")
				}
			case "path", "obfs-uri":
				urlParams = append(urlParams, "path="+JSEncodeURIComponent(v))
			case "host", "tls-host", "sni":
				urlParams = append(urlParams, "host="+JSEncodeURIComponent(v), "sni="+JSEncodeURIComponent(v))
			case "obfs-host":
				if isWS {
					urlParams = append(urlParams, "host="+JSEncodeURIComponent(v))
				}
				urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
			case "tls", "over-tls":
				if v == "true" {
					hasTLS = true
				}
			case "tls-verification":
				if v == "true" || v == "false" {
					val := "0"
					if v == "false" {
						val = "1"
					}
					urlParams = append(urlParams, "allowInsecure="+val)
				}
			case "skip-cert-verify":
				if v == "true" || v == "false" {
					val := "0"
					if v == "true" {
						val = "1"
					}
					urlParams = append(urlParams, "allowInsecure="+val)
				}
			case "flow", "vless-flow":
				urlParams = append(urlParams, "flow="+JSEncodeURIComponent(v))
			case "reality-base64-pubkey", "reality-pubkey":
				hasReality = true
				urlParams = append(urlParams, "pbk="+JSEncodeURIComponent(v))
			case "reality-hex-shortid", "reality-shortid":
				hasReality = true
				urlParams = append(urlParams, "sid="+JSEncodeURIComponent(v))
			}
		}
		if hasReality {
			urlParams = append(urlParams, "security=reality")
		} else if hasTLS {
			urlParams = append(urlParams, "security=tls")
		}
		urlParams = uniqueStrings(urlParams)
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		fn := cleanIniName(name)
		return fmt.Sprintf("vless://%s@%s:%s%s#%s", strings.TrimSpace(uuid), strings.TrimSpace(server), strings.TrimSpace(port), qs, JSEncodeURIComponent(fn))

	case "hysteria2", "hy2":
		var name, server, port, pwd string
		var extra []string
		if srv, prt, ok := parseQXServerPort(params[0]); ok {
			kv := parseQXKV(params[1:])
			name = JSDecodeURIComponent(kv["tag"])
			if name == "" && allowUntitled {
				name = "Untitled"
			}
			server, port = srv, prt
			pwd = JSDecodeURIComponent(kv["password"])
			extra = params[1:]
		} else if len(params) >= 4 {
			name = JSDecodeURIComponent(params[0])
			server = JSDecodeURIComponent(params[1])
			port = JSDecodeURIComponent(params[2])
			pwd = JSDecodeURIComponent(params[3])
			extra = params[4:]
		} else {
			return ""
		}
		if name == "" || server == "" || port == "" || pwd == "" {
			return ""
		}
		var urlParams []string
		for _, p := range extra {
			eqIdx := strings.IndexByte(p, '=')
			if eqIdx == -1 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(p[:eqIdx]))
			v := strings.TrimSpace(p[eqIdx+1:])
			if v == "" {
				continue
			}
			if k == "sni" || k == "peer" || k == "tls-host" {
				urlParams = append(urlParams, "sni="+JSEncodeURIComponent(v))
			} else if k == "insecure" || k == "tls-verification" {
				val := v
				if v == "false" {
					val = "1"
				}
				urlParams = append(urlParams, "insecure="+val)
			}
		}
		qs := ""
		if len(urlParams) > 0 {
			qs = "?" + strings.Join(urlParams, "&")
		}
		return fmt.Sprintf("hysteria2://%s@%s:%s%s#%s", JSEncodeURIComponent(strings.TrimSpace(pwd)), strings.TrimSpace(server), strings.TrimSpace(port), qs, JSEncodeURIComponent(cleanIniName(name)))

	case "socks5", "http", "https":
		var name, server, port, user, pwd string
		if srv, prt, ok := parseQXServerPort(params[0]); ok {
			kv := parseQXKV(params[1:])
			name = JSDecodeURIComponent(kv["tag"])
			if name == "" && allowUntitled {
				name = "Untitled"
			}
			server, port = srv, prt
			user = JSDecodeURIComponent(kv["username"])
			pwd = JSDecodeURIComponent(kv["password"])
		} else if len(params) >= 3 {
			name = JSDecodeURIComponent(params[0])
			server = JSDecodeURIComponent(params[1])
			port = JSDecodeURIComponent(params[2])
			if len(params) > 3 {
				user = JSDecodeURIComponent(params[3])
			}
			if len(params) > 4 {
				pwd = JSDecodeURIComponent(params[4])
			}
		} else {
			return ""
		}
		if name == "" || server == "" || port == "" {
			return ""
		}
		scheme := lhs
		if lhs == "http" {
			kv := parseQXKV(params[1:])
			if kv["over-tls"] == "true" {
				scheme = "https"
			}
		}
		ui := ""
		if user != "" && pwd != "" {
			ui = JSEncodeURIComponent(strings.TrimSpace(user)) + ":" + JSEncodeURIComponent(strings.TrimSpace(pwd)) + "@"
		}
		return fmt.Sprintf("%s://%s%s:%s#%s", scheme, ui, strings.TrimSpace(server), strings.TrimSpace(port), JSEncodeURIComponent(cleanIniName(name)))
	}
	return ""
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

// --- SS2022 Validator & Fixer ---

// ValidateSS2022Node validates Shadowsocks 2022 cipher key lengths matching ss2022-validator.ts.
func ValidateSS2022Node(nodeURL string) SS2022ValidationResult {
	if nodeURL == "" || !strings.HasPrefix(nodeURL, "ss://") {
		return SS2022ValidationResult{Valid: true}
	}
	atIdx := strings.IndexByte(nodeURL, '@')
	hashIdx := strings.IndexByte(nodeURL, '#')
	if atIdx == -1 {
		end := len(nodeURL)
		if hashIdx != -1 {
			end = hashIdx
		}
		poss := nodeURL[5:end]
		if regexp.MustCompile(`^[A-Za-z0-9+/=_-]+$`).MatchString(poss) {
			return SS2022ValidationResult{Valid: true}
		}
		return SS2022ValidationResult{Valid: true, Warning: "SS 节点格式不标准 (缺少 @)"}
	}
	b64Part := nodeURL[5:atIdx]
	decBytes, err := DecodeBase64StrictAtob(b64Part)
	if err != nil {
		return SS2022ValidationResult{Valid: true, Warning: fmt.Sprintf("无法解码 SS 节点: %v", err)}
	}
	decoded := string(decBytes)
	colIdx := strings.IndexByte(decoded, ':')
	if colIdx == -1 {
		return SS2022ValidationResult{Valid: true, Warning: "SS 节点格式不标准 (缺少 :)"}
	}
	cipher := decoded[:colIdx]
	password := decoded[colIdx+1:]
	if !strings.HasPrefix(cipher, "2022-") {
		return SS2022ValidationResult{Valid: true}
	}
	expectedLen, ok := ss2022KeyLengths[cipher]
	if !ok {
		return SS2022ValidationResult{Valid: true, Warning: "未知的 SS 2022 加密方式: " + cipher}
	}
	keyBytes, err := DecodeBase64StrictAtob(password)
	if err != nil {
		prefix := password
		if len(prefix) > 20 {
			prefix = prefix[:20]
		}
		return SS2022ValidationResult{
			Valid: false,
			Error: fmt.Sprintf("SS 2022 密码不是有效的 Base64: %v", err),
			Details: &SS2022ValidationDetails{
				Cipher:   cipher,
				Password: prefix + "...",
			},
		}
	}
	if len(keyBytes) != expectedLen {
		actual := len(keyBytes)
		suggestion := "请联系节点提供商修正配置"
		var suggestedCipher *string
		for _, cName := range ss2022OrderedCiphers {
			if ss2022KeyLengths[cName] == actual {
				cCopy := cName
				suggestedCipher = &cCopy
				suggestion = "建议使用 " + cName + " 加密方式"
				break
			}
		}
		return SS2022ValidationResult{
			Valid: false,
			Error: "SS 2022 密钥长度不匹配",
			Details: &SS2022ValidationDetails{
				Cipher:            cipher,
				ExpectedKeyLength: expectedLen,
				ActualKeyLength:   &actual,
				SuggestedCipher:   suggestedCipher,
				Suggestion:        suggestion,
			},
		}
	}
	return SS2022ValidationResult{Valid: true}
}

// FixSS2022Node attempts to fix mismatched SS2022 cipher names matching ss2022-validator.ts.
func FixSS2022Node(nodeURL string) SS2022FixResult {
	val := ValidateSS2022Node(nodeURL)
	if val.Valid || val.Details == nil || val.Details.SuggestedCipher == nil {
		reason := "无法自动修复"
		if val.Valid {
			reason = "节点配置正确,无需修复"
		}
		return SS2022FixResult{
			Fixed:       false,
			OriginalURL: nodeURL,
			Reason:      reason,
		}
	}
	atIdx := strings.IndexByte(nodeURL, '@')
	b64Part := nodeURL[5:atIdx]
	serverPart := nodeURL[atIdx:]
	decBytes, err := DecodeBase64StrictAtob(b64Part)
	if err != nil {
		return SS2022FixResult{Fixed: false, OriginalURL: nodeURL, Error: fmt.Sprintf("修复失败: %v", err)}
	}
	decoded := string(decBytes)
	colIdx := strings.IndexByte(decoded, ':')
	if colIdx == -1 {
		return SS2022FixResult{Fixed: false, OriginalURL: nodeURL, Error: "修复失败: 缺少 :"}
	}
	password := decoded[colIdx+1:]
	suggested := *val.Details.SuggestedCipher
	fixedURL := "ss://" + UTF8ToBase64(suggested+":"+password) + serverPart
	return SS2022FixResult{
		Fixed:       true,
		OriginalURL: nodeURL,
		FixedURL:    fixedURL,
		Changes: &SS2022FixChanges{
			From:   val.Details.Cipher,
			To:     suggested,
			Reason: val.Details.Suggestion,
		},
	}
}
