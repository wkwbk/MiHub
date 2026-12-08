package core

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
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
	return fmt.Sprintf("ss://%s@%s%s#%s", ui, formatHostPort(server, port), qs, JSEncodeURIComponent(fn))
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
	return fmt.Sprintf("anytls://%s@%s%s#%s", JSEncodeURIComponent(strings.TrimSpace(pwd)), formatHostPort(server, port), qs, JSEncodeURIComponent(fn))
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
	return fmt.Sprintf("trojan://%s@%s%s#%s", JSEncodeURIComponent(strings.TrimSpace(pwd)), formatHostPort(server, port), qs, JSEncodeURIComponent(fn))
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
	return fmt.Sprintf("vless://%s@%s%s#%s", strings.TrimSpace(uuid), formatHostPort(server, port), qs, JSEncodeURIComponent(fn))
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
	return fmt.Sprintf("hysteria2://%s@%s%s#%s", JSEncodeURIComponent(strings.TrimSpace(pwd)), formatHostPort(server, port), qs, JSEncodeURIComponent(cleanIniName(name)))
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
	return fmt.Sprintf("%s://%s%s#%s", scheme, ui, formatHostPort(server, port), JSEncodeURIComponent(cleanIniName(name)))
}

func parseQXVMess(params []string, allowUntitled bool) string {
	var name, server, rawPort, method, id, aidRaw string
	var extra []string
	if srv, prt, ok := parseQXServerPort(params[0]); ok {
		kv := parseQXKV(params[1:])
		name = JSDecodeURIComponent(kv["tag"])
		if name == "" && allowUntitled {
			name = "Untitled"
		}
		server, rawPort = srv, prt
		method = JSDecodeURIComponent(firstNonEmptyString(kv["method"], kv["encrypt-method"]))
		id = JSDecodeURIComponent(kv["password"])
		if id == "" {
			id = JSDecodeURIComponent(kv["uuid"])
		}
		aidRaw = JSDecodeURIComponent(kv["alterid"])
		extra = params[1:]
	} else if len(params) >= 6 {
		name = JSDecodeURIComponent(params[0])
		server = JSDecodeURIComponent(params[1])
		rawPort = JSDecodeURIComponent(params[2])
		method = JSDecodeURIComponent(params[3])
		id = JSDecodeURIComponent(params[4])
		aidRaw = JSDecodeURIComponent(params[5])
		extra = params[6:]
	} else {
		return ""
	}
	name = cleanIniName(name)
	server = strings.TrimSpace(server)
	id = strings.TrimSpace(id)
	portNum, err := strconv.Atoi(strings.TrimSpace(rawPort))
	if name == "" || server == "" || id == "" || err != nil || portNum < 1 || portNum > 65535 {
		return ""
	}
	aid := 0
	if aidRaw != "" {
		if parsedAid, aidErr := strconv.Atoi(strings.TrimSpace(aidRaw)); aidErr == nil && parsedAid >= 0 {
			aid = parsedAid
		}
	}
	payload := iniVMessPayload{
		V:    "2",
		PS:   name,
		Add:  server,
		Port: portNum,
		ID:   id,
		Aid:  aid,
		Scy:  strings.TrimSpace(method),
		Net:  "tcp",
		Type: "none",
	}
	for _, p := range extra {
		eq := strings.IndexByte(p, '=')
		if eq == -1 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(p[:eq]))
		v := trimQuotes(p[eq+1:])
		if k == "" || v == "" {
			continue
		}
		switch k {
		case "net", "type":
			payload.Net = JSDecodeURIComponent(v)
		case "host":
			payload.Host = JSDecodeURIComponent(v)
		case "path":
			payload.Path = JSDecodeURIComponent(v)
		case "tls", "over-tls":
			if strings.EqualFold(v, "true") {
				payload.TLS = "tls"
			}
		case "obfs":
			switch strings.ToLower(v) {
			case "ws":
				payload.Net = "ws"
			case "wss":
				payload.Net = "ws"
				payload.TLS = "tls"
			case "over-tls":
				payload.TLS = "tls"
			}
		case "obfs-host":
			payload.Host = JSDecodeURIComponent(v)
		case "tls-host", "sni":
			payload.SNI = JSDecodeURIComponent(v)
		case "obfs-uri":
			payload.Path = JSDecodeURIComponent(v)
		}
	}
	raw, marshalErr := json.Marshal(payload)
	if marshalErr != nil {
		return ""
	}
	return "vmess://" + UTF8ToBase64(string(raw))
}

func parseQXTuic(params []string, allowUntitled bool) string {
	var name, server, port, uuid, password, token string
	var extra []string
	if srv, prt, ok := parseQXServerPort(params[0]); ok {
		kv := parseQXKV(params[1:])
		name = JSDecodeURIComponent(kv["tag"])
		if name == "" && allowUntitled {
			name = "Untitled"
		}
		server, port = srv, prt
		uuid = JSDecodeURIComponent(kv["uuid"])
		if uuid == "" && len(params) > 1 && !strings.Contains(params[1], "=") {
			uuid = JSDecodeURIComponent(params[1])
		}
		password = JSDecodeURIComponent(kv["password"])
		token = JSDecodeURIComponent(kv["token"])
		if password == "" && token == "" && len(params) > 2 && !strings.Contains(params[2], "=") {
			password = JSDecodeURIComponent(params[2])
		}
		extra = params[1:]
	} else if len(params) >= 4 {
		name = JSDecodeURIComponent(params[0])
		server = JSDecodeURIComponent(params[1])
		port = JSDecodeURIComponent(params[2])
		if !strings.Contains(params[3], "=") {
			uuid = JSDecodeURIComponent(params[3])
			if len(params) >= 5 && !strings.Contains(params[4], "=") {
				password = JSDecodeURIComponent(params[4])
				extra = params[5:]
			} else {
				extra = params[4:]
			}
		} else {
			extra = params[3:]
		}
		kv := parseQXKV(extra)
		if uuid == "" {
			uuid = JSDecodeURIComponent(kv["uuid"])
		}
		if password == "" {
			password = JSDecodeURIComponent(kv["password"])
		}
		token = JSDecodeURIComponent(kv["token"])
	} else {
		return ""
	}
	fn := cleanIniName(name)
	server = strings.TrimSpace(server)
	port = strings.TrimSpace(port)
	uuid = strings.TrimSpace(uuid)
	password = strings.TrimSpace(password)
	token = strings.TrimSpace(token)
	var auth string
	if uuid != "" && password != "" {
		auth = JSEncodeURIComponent(uuid) + ":" + JSEncodeURIComponent(password)
	} else if uuid != "" && token != "" {
		auth = JSEncodeURIComponent(uuid) + ":" + JSEncodeURIComponent(token)
	} else if token != "" {
		auth = JSEncodeURIComponent(token)
	} else if uuid != "" {
		auth = JSEncodeURIComponent(uuid)
	}
	if fn == "" || server == "" || port == "" || auth == "" {
		return ""
	}
	kv := parseQXKV(extra)
	var urlParams []string
	if sni := kv["sni"]; sni != "" {
		urlParams = append(urlParams, "sni="+JSEncodeURIComponent(sni))
	} else if peer := kv["peer"]; peer != "" {
		urlParams = append(urlParams, "sni="+JSEncodeURIComponent(peer))
	}
	if cc := kv["congestion-controller"]; cc != "" {
		urlParams = append(urlParams, "congestion_control="+JSEncodeURIComponent(cc))
	}
	if udp := kv["udp-relay"]; udp != "" {
		urlParams = append(urlParams, "udp_relay_mode="+JSEncodeURIComponent(udp))
	}
	if alpn := kv["alpn"]; alpn != "" {
		urlParams = append(urlParams, "alpn="+JSEncodeURIComponent(alpn))
	}
	if strings.EqualFold(kv["tls-verification"], "false") || strings.EqualFold(kv["skip-cert-verify"], "true") {
		urlParams = append(urlParams, "allow_insecure=1")
	}
	qs := ""
	if len(urlParams) > 0 {
		qs = "?" + strings.Join(urlParams, "&")
	}
	return fmt.Sprintf("tuic://%s@%s%s#%s", auth, formatHostPort(server, port), qs, JSEncodeURIComponent(fn))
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
	case "vmess":
		return parseQXVMess(params, allowUntitled)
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
	case "tuic":
		return parseQXTuic(params, allowUntitled)
	case "socks5", "http", "https":
		return parseQXHTTPOrSocks(lhs, params, allowUntitled)
	}
	return ""
}
