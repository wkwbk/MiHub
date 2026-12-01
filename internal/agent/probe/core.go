package probe

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// CoreInfo describes an available local proxy core binary for real end-to-end probing.
type CoreInfo struct {
	Engine string // "sing-box" | "mihomo" | ""
	Path   string
}

// DetectCore locates sing-box or mihomo using explicit override first, then system PATH.
func DetectCore(preferredBin string) CoreInfo {
	candidates := make([]string, 0, 5)
	if strings.TrimSpace(preferredBin) != "" {
		candidates = append(candidates, strings.TrimSpace(preferredBin))
	}
	candidates = append(candidates, "sing-box", "mihomo", "clash-meta", "clash.meta")

	for _, name := range candidates {
		binPath, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		engine := identifyEngine(binPath)
		if engine != "" {
			return CoreInfo{Engine: engine, Path: binPath}
		}
	}
	return CoreInfo{}
}

func identifyEngine(binPath string) string {
	base := strings.ToLower(filepath.Base(binPath))
	if strings.Contains(base, "sing-box") || strings.Contains(base, "singbox") {
		return "sing-box"
	}
	if strings.Contains(base, "mihomo") || strings.Contains(base, "clash") {
		return "mihomo"
	}
	if out, err := exec.Command(binPath, "version").CombinedOutput(); err == nil {
		lower := strings.ToLower(string(out))
		if strings.Contains(lower, "sing-box") {
			return "sing-box"
		}
		if strings.Contains(lower, "mihomo") || strings.Contains(lower, "meta") {
			return "mihomo"
		}
	}
	return ""
}

// ParsedProxy is a normalized representation of a proxy URI for sing-box / mihomo config generation.
type ParsedProxy struct {
	Scheme      string // vless | vmess | trojan | ss | hysteria2 | tuic | anytls
	Name        string
	Server      string
	Port        int
	UUID        string
	Password    string
	Method      string
	Flow        string
	Network     string // tcp | ws | grpc | xhttp | h2
	Security    string // none | tls | reality
	SNI         string
	ALPN        []string
	Fingerprint string
	PublicKey   string
	ShortID     string
	SpiderX     string
	Path        string
	Host        string
	ServiceName string
	Mode        string
	Insecure    bool
	Obfs        string
	ObfsPass    string
	Congestion  string
}

// ParseProxyURI parses vless, vmess, trojan, ss, hysteria2/hy2, tuic, and anytls URIs.
func ParseProxyURI(raw string) (*ParsedProxy, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.Contains(trimmed, "://") {
		return nil, fmt.Errorf("not a proxy URI")
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "vmess://") {
		return parseVMessURI(trimmed)
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
	}
	scheme := strings.ToLower(u.Scheme)
	remark, _ := url.PathUnescape(u.Fragment)

	switch scheme {
	case "vless", "trojan", "hysteria2", "hy2", "tuic", "anytls":
		host := u.Hostname()
		port, err := strconv.Atoi(u.Port())
		if err != nil || host == "" || port <= 0 {
			return nil, fmt.Errorf("invalid host or port")
		}
		q := u.Query()
		p := &ParsedProxy{
			Scheme:      normalizeScheme(scheme),
			Name:        remark,
			Server:      host,
			Port:        port,
			Network:     strings.ToLower(firstNonEmpty(q.Get("type"), "tcp")),
			Security:    strings.ToLower(q.Get("security")),
			SNI:         firstNonEmpty(q.Get("sni"), q.Get("peer")),
			Fingerprint: q.Get("fp"),
			PublicKey:   q.Get("pbk"),
			ShortID:     q.Get("sid"),
			SpiderX:     q.Get("spx"),
			Path:        q.Get("path"),
			Host:        q.Get("host"),
			ServiceName: firstNonEmpty(q.Get("serviceName"), q.Get("servicename")),
			Mode:        q.Get("mode"),
			Flow:        q.Get("flow"),
			Insecure:    q.Get("insecure") == "1" || strings.EqualFold(q.Get("allowInsecure"), "true") || q.Get("allowInsecure") == "1",
			Obfs:        q.Get("obfs"),
			ObfsPass:    q.Get("obfs-password"),
			Congestion:  firstNonEmpty(q.Get("congestion_control"), "bbr"),
		}
		if alpn := strings.TrimSpace(q.Get("alpn")); alpn != "" {
			for _, a := range strings.Split(alpn, ",") {
				if t := strings.TrimSpace(a); t != "" {
					p.ALPN = append(p.ALPN, t)
				}
			}
		}
		if u.User != nil {
			user := u.User.Username()
			pass, hasPass := u.User.Password()
			switch p.Scheme {
			case "vless":
				p.UUID = user
			case "tuic":
				p.UUID = user
				if hasPass {
					p.Password = pass
				}
			default:
				p.Password = user
				if hasPass {
					p.Password = user + ":" + pass
				}
			}
		}
		if p.Security == "" {
			switch p.Scheme {
			case "trojan", "hysteria2", "tuic", "anytls":
				p.Security = "tls"
			default:
				p.Security = "none"
			}
		}
		return p, nil

	case "ss":
		return parseSSURI(u, remark)

	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", scheme)
	}
}

func normalizeScheme(s string) string {
	if s == "hy2" {
		return "hysteria2"
	}
	return s
}

func parseVMessURI(raw string) (*ParsedProxy, error) {
	encoded := strings.TrimSpace(raw[len("vmess://"):])
	decoded, err := decodeBase64Flexible(encoded)
	if err != nil {
		return nil, fmt.Errorf("invalid vmess base64: %w", err)
	}
	var obj struct {
		PS   string `json:"ps"`
		Add  string `json:"add"`
		Port any    `json:"port"`
		ID   string `json:"id"`
		Net  string `json:"net"`
		Type string `json:"type"`
		Host string `json:"host"`
		Path string `json:"path"`
		TLS  string `json:"tls"`
		SNI  string `json:"sni"`
		ALPN string `json:"alpn"`
		FP   string `json:"fp"`
	}
	if err := json.Unmarshal(decoded, &obj); err != nil {
		return nil, fmt.Errorf("invalid vmess json: %w", err)
	}
	port, err := parseAnyPort(obj.Port)
	if err != nil || obj.Add == "" {
		return nil, fmt.Errorf("vmess missing host or port")
	}
	sec := "none"
	if strings.EqualFold(obj.TLS, "tls") {
		sec = "tls"
	}
	p := &ParsedProxy{
		Scheme:      "vmess",
		Name:        obj.PS,
		Server:      obj.Add,
		Port:        port,
		UUID:        obj.ID,
		Network:     strings.ToLower(firstNonEmpty(obj.Net, "tcp")),
		Security:    sec,
		SNI:         firstNonEmpty(obj.SNI, obj.Host),
		Path:        obj.Path,
		Host:        obj.Host,
		ServiceName: obj.Path,
		Fingerprint: obj.FP,
	}
	if obj.ALPN != "" {
		for _, a := range strings.Split(obj.ALPN, ",") {
			if t := strings.TrimSpace(a); t != "" {
				p.ALPN = append(p.ALPN, t)
			}
		}
	}
	return p, nil
}

func parseSSURI(u *url.URL, remark string) (*ParsedProxy, error) {
	var method, password, host string
	var port int

	if u.Hostname() != "" && u.Port() != "" {
		host = u.Hostname()
		p, err := strconv.Atoi(u.Port())
		if err != nil {
			return nil, fmt.Errorf("invalid ss port")
		}
		port = p
		if u.User != nil {
			if pwd, ok := u.User.Password(); ok {
				method = u.User.Username()
				password = pwd
			} else {
				rawCred := u.User.Username()
				if dec, err := decodeBase64Flexible(rawCred); err == nil {
					parts := strings.SplitN(string(dec), ":", 2)
					if len(parts) == 2 {
						method = parts[0]
						password = parts[1]
					}
				}
			}
		}
	} else {
		dec, err := decodeBase64Flexible(u.Host)
		if err != nil {
			return nil, fmt.Errorf("invalid legacy ss URI")
		}
		at := strings.LastIndex(string(dec), "@")
		if at < 0 {
			return nil, fmt.Errorf("invalid legacy ss payload")
		}
		cred := strings.SplitN(string(dec)[:at], ":", 2)
		hp := strings.SplitN(string(dec)[at+1:], ":", 2)
		if len(cred) != 2 || len(hp) != 2 {
			return nil, fmt.Errorf("invalid legacy ss fields")
		}
		method = cred[0]
		password = cred[1]
		host = hp[0]
		p, err := strconv.Atoi(hp[1])
		if err != nil {
			return nil, fmt.Errorf("invalid legacy ss port")
		}
		port = p
	}

	if host == "" || port <= 0 || method == "" {
		return nil, fmt.Errorf("incomplete ss URI")
	}
	return &ParsedProxy{
		Scheme:   "ss",
		Name:     remark,
		Server:   host,
		Port:     port,
		Method:   method,
		Password: password,
		Network:  "tcp",
		Security: "none",
	}, nil
}

// BuildSingBoxProbeConfig generates a multi-port local HTTP inbound config for sing-box.
func BuildSingBoxProbeConfig(items []coreProbeItem) ([]byte, error) {
	inbounds := make([]map[string]any, 0, len(items))
	outbounds := make([]map[string]any, 0, len(items)+1)
	rules := make([]map[string]any, 0, len(items))

	for _, it := range items {
		inTag := fmt.Sprintf("in-%d", it.Index)
		outTag := fmt.Sprintf("out-%d", it.Index)
		inbounds = append(inbounds, map[string]any{
			"type":        "http",
			"tag":         inTag,
			"listen":      "127.0.0.1",
			"listen_port": it.LocalPort,
		})
		ob, err := buildSingBoxOutbound(outTag, it.Parsed)
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, ob)
		rules = append(rules, map[string]any{
			"inbound":  []string{inTag},
			"outbound": outTag,
		})
	}
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})

	cfg := map[string]any{
		"log":       map[string]any{"level": "error"},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": rules,
			"final": "direct",
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func buildSingBoxOutbound(tag string, p *ParsedProxy) (map[string]any, error) {
	ob := map[string]any{
		"tag":         tag,
		"server":      p.Server,
		"server_port": p.Port,
	}

	switch p.Scheme {
	case "vless":
		ob["type"] = "vless"
		ob["uuid"] = p.UUID
		if p.Flow != "" && p.Network == "tcp" {
			ob["flow"] = p.Flow
		}
	case "vmess":
		ob["type"] = "vmess"
		ob["uuid"] = p.UUID
		ob["security"] = "auto"
		ob["alter_id"] = 0
	case "trojan":
		ob["type"] = "trojan"
		ob["password"] = p.Password
	case "ss":
		ob["type"] = "shadowsocks"
		ob["method"] = p.Method
		ob["password"] = p.Password
		return ob, nil
	case "hysteria2":
		ob["type"] = "hysteria2"
		ob["password"] = p.Password
		if p.Obfs != "" {
			ob["obfs"] = map[string]any{
				"type":     p.Obfs,
				"password": p.ObfsPass,
			}
		}
	case "tuic":
		ob["type"] = "tuic"
		ob["uuid"] = p.UUID
		ob["password"] = p.Password
		ob["congestion_control"] = firstNonEmpty(p.Congestion, "bbr")
	case "anytls":
		ob["type"] = "anytls"
		ob["password"] = p.Password
	default:
		return nil, fmt.Errorf("unsupported sing-box protocol %q", p.Scheme)
	}

	if p.Security == "tls" || p.Security == "reality" {
		tlsObj := map[string]any{
			"enabled":  true,
			"insecure": p.Insecure,
		}
		if p.SNI != "" {
			tlsObj["server_name"] = p.SNI
		}
		if len(p.ALPN) > 0 {
			tlsObj["alpn"] = p.ALPN
		}
		if p.Fingerprint != "" || p.Security == "reality" {
			tlsObj["utls"] = map[string]any{
				"enabled":     true,
				"fingerprint": firstNonEmpty(p.Fingerprint, "chrome"),
			}
		}
		if p.Security == "reality" {
			tlsObj["reality"] = map[string]any{
				"enabled":    true,
				"public_key": p.PublicKey,
				"short_id":   p.ShortID,
			}
		}
		ob["tls"] = tlsObj
	}

	switch p.Network {
	case "ws":
		tr := map[string]any{
			"type": "ws",
			"path": firstNonEmpty(p.Path, "/"),
		}
		if p.Host != "" {
			tr["headers"] = map[string]any{"Host": p.Host}
		}
		ob["transport"] = tr
	case "grpc":
		ob["transport"] = map[string]any{
			"type":         "grpc",
			"service_name": p.ServiceName,
		}
	case "http", "h2":
		tr := map[string]any{
			"type": "http",
			"path": firstNonEmpty(p.Path, "/"),
		}
		if p.Host != "" {
			tr["host"] = []string{p.Host}
		}
		ob["transport"] = tr
	}

	return ob, nil
}

// BuildMihomoProbeConfig generates a multi-listener JSON config (valid YAML 1.2) for mihomo.
func BuildMihomoProbeConfig(items []coreProbeItem) ([]byte, error) {
	listeners := make([]map[string]any, 0, len(items))
	proxies := make([]map[string]any, 0, len(items))

	for _, it := range items {
		pName := fmt.Sprintf("p-%d", it.Index)
		listeners = append(listeners, map[string]any{
			"name":   fmt.Sprintf("l-%d", it.Index),
			"type":   "http",
			"port":   it.LocalPort,
			"listen": "127.0.0.1",
			"proxy":  pName,
		})
		px, err := buildMihomoProxy(pName, it.Parsed)
		if err != nil {
			return nil, err
		}
		proxies = append(proxies, px)
	}

	cfg := map[string]any{
		"log-level": "error",
		"mode":      "rule",
		"listeners": listeners,
		"proxies":   proxies,
		"rules":     []string{"MATCH,DIRECT"},
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func buildMihomoProxy(name string, p *ParsedProxy) (map[string]any, error) {
	px := map[string]any{
		"name":   name,
		"server": p.Server,
		"port":   p.Port,
		"udp":    true,
	}

	switch p.Scheme {
	case "vless":
		px["type"] = "vless"
		px["uuid"] = p.UUID
		if p.Flow != "" && p.Network == "tcp" {
			px["flow"] = p.Flow
		}
		if p.Security == "tls" || p.Security == "reality" {
			px["tls"] = true
			if p.SNI != "" {
				px["servername"] = p.SNI
			}
		}
	case "vmess":
		px["type"] = "vmess"
		px["uuid"] = p.UUID
		px["alterId"] = 0
		px["cipher"] = "auto"
		if p.Security == "tls" {
			px["tls"] = true
			if p.SNI != "" {
				px["servername"] = p.SNI
			}
		}
	case "trojan":
		px["type"] = "trojan"
		px["password"] = p.Password
		if p.SNI != "" {
			px["sni"] = p.SNI
		}
	case "ss":
		px["type"] = "ss"
		px["cipher"] = p.Method
		px["password"] = p.Password
		return px, nil
	case "hysteria2":
		px["type"] = "hysteria2"
		px["password"] = p.Password
		if p.SNI != "" {
			px["sni"] = p.SNI
		}
		if p.Obfs != "" {
			px["obfs"] = p.Obfs
			px["obfs-password"] = p.ObfsPass
		}
	case "tuic":
		px["type"] = "tuic"
		px["uuid"] = p.UUID
		px["password"] = p.Password
		px["congestion-controller"] = firstNonEmpty(p.Congestion, "bbr")
		if p.SNI != "" {
			px["sni"] = p.SNI
		}
	case "anytls":
		px["type"] = "anytls"
		px["password"] = p.Password
		if p.SNI != "" {
			px["sni"] = p.SNI
		}
	default:
		return nil, fmt.Errorf("unsupported mihomo protocol %q", p.Scheme)
	}

	if p.Insecure {
		px["skip-cert-verify"] = true
	}
	if p.Fingerprint != "" {
		px["client-fingerprint"] = p.Fingerprint
	}
	if len(p.ALPN) > 0 {
		px["alpn"] = p.ALPN
	}
	if p.Security == "reality" {
		px["reality-opts"] = map[string]any{
			"public-key": p.PublicKey,
			"short-id":   p.ShortID,
		}
	}
	if p.Network != "" && p.Network != "tcp" {
		px["network"] = p.Network
		switch p.Network {
		case "ws":
			opts := map[string]any{"path": firstNonEmpty(p.Path, "/")}
			if p.Host != "" {
				opts["headers"] = map[string]any{"Host": p.Host}
			}
			px["ws-opts"] = opts
		case "grpc":
			px["grpc-opts"] = map[string]any{"grpc-service-name": p.ServiceName}
		}
	}
	return px, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
