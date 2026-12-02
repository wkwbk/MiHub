package core

import (
	"fmt"
	"regexp"
	"strings"
)

var qxIdentAssignRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*=`)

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

func parseQXShadowsocks(params []string, allowUntitled bool) string {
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
}

func parseQXAnyTLS(params []string, allowUntitled bool) string {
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
}

func parseQXTrojan(params []string, allowUntitled bool) string {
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
}

func parseQXVLESS(params []string, allowUntitled bool) string {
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
}

func parseQXHysteria2(params []string, allowUntitled bool) string {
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
}

func parseQXHTTPOrSocks(lhs string, params []string, allowUntitled bool) string {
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
		return parseQXShadowsocks(params, allowUntitled)
	case "anytls":
		return parseQXAnyTLS(params, allowUntitled)
	case "trojan":
		return parseQXTrojan(params, allowUntitled)
	case "vless":
		return parseQXVLESS(params, allowUntitled)
	case "hysteria2", "hy2":
		return parseQXHysteria2(params, allowUntitled)
	case "socks5", "http", "https":
		return parseQXHTTPOrSocks(lhs, params, allowUntitled)
	}
	return ""
}
