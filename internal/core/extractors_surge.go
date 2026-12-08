package core

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

type iniVMessPayload struct {
	V    string `json:"v"`
	PS   string `json:"ps"`
	Add  string `json:"add"`
	Port int    `json:"port"`
	ID   string `json:"id"`
	Aid  int    `json:"aid"`
	Scy  string `json:"scy,omitempty"`
	Net  string `json:"net"`
	Type string `json:"type"`
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni,omitempty"`
}

func formatHostPort(server, port string) string {
	s := strings.TrimSpace(server)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	return net.JoinHostPort(s, strings.TrimSpace(port))
}

var (
	surgeKVRe      = regexp.MustCompile(`^([\w-]+)\s*=\s*(.+)$`)
	surgeLineRe    = regexp.MustCompile(`^([^=]+?)\s*=\s*(.+)$`)
	wsHostHeaderRe = regexp.MustCompile(`(?i)Host:([^|]+)`)
)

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

func parseSurgeTrojan(leftKey string, params []string) string {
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
	return fmt.Sprintf("trojan://%s@%s%s#%s", JSEncodeURIComponent(pwd), formatHostPort(server, port), qs, JSEncodeURIComponent(fn))
}

func parseSurgeSnell(leftKey string, params []string) string {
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
	return fmt.Sprintf("snell://%s@%s?%s#%s", JSEncodeURIComponent(psk), formatHostPort(server, port), strings.Join(urlParams, "&"), JSEncodeURIComponent(leftKey))
}

func parseSurgeSS(leftKey string, params []string) string {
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
	return fmt.Sprintf("ss://%s@%s%s#%s", ui, formatHostPort(server, port), qs, JSEncodeURIComponent(fn))
}

func parseSurgeHTTP(leftKey, firstLower string, params []string) string {
	server, port := params[1], params[2]
	if server == "" || port == "" {
		return ""
	}
	isHTTPS := firstLower == "https" || firstLower == "https-proxy"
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
	return fmt.Sprintf("%s://%s%s#%s", scheme, auth, formatHostPort(server, port), JSEncodeURIComponent(fn))
}

func parseSurgeSOCKS5(leftKey string, params []string) string {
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
	return fmt.Sprintf("socks5://%s%s%s#%s", auth, formatHostPort(server, port), qs, JSEncodeURIComponent(fn))
}

func parseSurgeHysteria2(leftKey string, params []string) string {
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
	return fmt.Sprintf("hysteria2://%s@%s%s#%s", JSEncodeURIComponent(pwd), formatHostPort(server, port), qs, JSEncodeURIComponent(leftKey))
}

func parseSurgeTUIC(leftKey string, params []string) string {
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
	return fmt.Sprintf("tuic://%s@%s%s#%s", auth, formatHostPort(server, port), qs, JSEncodeURIComponent(leftKey))
}

func parseSurgeVLESS(leftKey string, params []string) string {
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
	return fmt.Sprintf("vless://%s@%s?%s#%s", uuid, formatHostPort(server, port), strings.Join(finalParams, "&"), JSEncodeURIComponent(leftKey))
}

func parseSurgeWireGuard(leftKey string, params []string) string {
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
	return fmt.Sprintf("wireguard://%s@%s%s#%s", JSEncodeURIComponent(privKey), formatHostPort(server, port), qs, JSEncodeURIComponent(leftKey))
}

func parseSurgeAnyTLS(leftKey string, params []string) string {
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
	return fmt.Sprintf("anytls://%s@%s%s#%s", JSEncodeURIComponent(pwd), formatHostPort(server, port), qs, JSEncodeURIComponent(leftKey))
}

func parseSurgeVMess(leftKey string, params []string) string {
	if len(params) < 4 {
		return ""
	}
	server := strings.TrimSpace(params[1])
	portNum, err := strconv.Atoi(strings.TrimSpace(params[2]))
	if server == "" || err != nil || portNum < 1 || portNum > 65535 {
		return ""
	}
	payload := iniVMessPayload{
		V:    "2",
		PS:   cleanIniName(leftKey),
		Add:  server,
		Port: portNum,
		Net:  "tcp",
		Type: "none",
	}
	for _, opt := range params[3:] {
		if kv := surgeKVRe.FindStringSubmatch(opt); kv != nil {
			k := strings.ToLower(kv[1])
			v := trimQuotes(kv[2])
			switch k {
			case "username", "uuid", "id":
				payload.ID = v
			case "encrypt-method", "method", "scy":
				if v != "" {
					payload.Scy = v
				}
			case "alterid", "aid":
				if aid, aidErr := strconv.Atoi(v); aidErr == nil && aid >= 0 {
					payload.Aid = aid
				}
			case "network", "net":
				if v != "" {
					payload.Net = v
				}
			case "ws":
				if strings.EqualFold(v, "true") {
					payload.Net = "ws"
				}
			case "ws-path", "path":
				payload.Path = v
			case "ws-headers":
				if m := wsHostHeaderRe.FindStringSubmatch(v); m != nil {
					payload.Host = strings.TrimSpace(m[1])
				} else if v != "" {
					payload.Host = v
				}
			case "host":
				payload.Host = v
			case "tls":
				if strings.EqualFold(v, "true") {
					payload.TLS = "tls"
				}
			case "sni":
				payload.SNI = v
			}
		} else if payload.ID == "" && opt != "" && !strings.Contains(opt, "=") {
			payload.ID = trimQuotes(opt)
		}
	}
	if payload.ID == "" {
		return ""
	}
	raw, marshalErr := json.Marshal(payload)
	if marshalErr != nil {
		return ""
	}
	return "vmess://" + UTF8ToBase64(string(raw))
}

// ParseSurgeLine parses a Surge INI proxy line into a canonical share URI,
// validating the right-hand protocol token so Quantumult X lines are not misparsed as Surge.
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
	case "vmess":
		return parseSurgeVMess(leftKey, params)
	case "trojan":
		return parseSurgeTrojan(leftKey, params)
	case "snell":
		return parseSurgeSnell(leftKey, params)
	case "ss", "shadowsocks":
		return parseSurgeSS(leftKey, params)
	case "http", "https", "http-proxy", "https-proxy":
		return parseSurgeHTTP(leftKey, firstLower, params)
	case "socks5":
		return parseSurgeSOCKS5(leftKey, params)
	case "hysteria2", "hy2":
		return parseSurgeHysteria2(leftKey, params)
	case "tuic", "tuic-v5":
		return parseSurgeTUIC(leftKey, params)
	case "vless":
		return parseSurgeVLESS(leftKey, params)
	case "wireguard":
		return parseSurgeWireGuard(leftKey, params)
	case "anytls":
		return parseSurgeAnyTLS(leftKey, params)
	}

	return ""
}
