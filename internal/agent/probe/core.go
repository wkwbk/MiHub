package probe

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	EngineSingBox = "sing-box"
	EngineXray    = "xray"
)

var (
	executablePathFunc = os.Executable
	lookPathFunc       = exec.LookPath
	targetGOOS         = runtime.GOOS
)

// CoreInfo describes an available local proxy core binary for real end-to-end probing.
type CoreInfo struct {
	Engine  string // "sing-box" | "xray" | ""
	Path    string
	Source  string // "explicit" | "managed" | "bundled" | "data_dir" | "path" | ""
	Version string
}

// DetectOptions configures the core binary discovery precedence chain.
type DetectOptions struct {
	ExplicitBin     string
	ExplicitXrayBin string
	DataDir         string
	ActiveVersion   string
}

// DetectCore locates sing-box using explicit override and standard fallback paths.
func DetectCore(preferredBin string) CoreInfo {
	return DetectCoreWithOptions(DetectOptions{ExplicitBin: preferredBin})
}

// DetectCoreWithOptions locates sing-box in precedence order.
func DetectCoreWithOptions(opts DetectOptions) CoreInfo {
	return DetectEngineWithOptions(EngineSingBox, opts)
}

// DetectAllCores detects all supported probing engines (sing-box and xray).
func DetectAllCores(opts DetectOptions) map[string]CoreInfo {
	out := make(map[string]CoreInfo, 2)
	if sb := DetectEngineWithOptions(EngineSingBox, opts); sb.Engine != "" {
		out[EngineSingBox] = sb
	}
	if xr := DetectEngineWithOptions(EngineXray, opts); xr.Engine != "" {
		out[EngineXray] = xr
	}
	return out
}

// DetectEngineWithOptions locates a specific probe engine in precedence order:
// 1. Explicit override (--core-bin / --xray-bin)
// 2. Active managed version (<dataDir>/bin/<engine>/<activeVersion>/<bin>)
// 3. Executable sibling bin/ directory (<exeDir>/bin/<bin>)
// 4. Flat data directory bin/ (<dataDir>/bin/<bin>)
// 5. System PATH
func DetectEngineWithOptions(engine string, opts DetectOptions) CoreInfo {
	engine = normalizeEngineName(engine)
	if engine == "" {
		return CoreInfo{}
	}

	explicit := opts.ExplicitBin
	if engine == EngineXray {
		explicit = opts.ExplicitXrayBin
	}
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		if resolved := resolveBinaryCandidate(trimmed); resolved != "" && identifyEngine(resolved) == engine {
			return CoreInfo{Engine: engine, Path: resolved, Source: "explicit"}
		}
		return CoreInfo{}
	}

	binName := engineBinaryName(engine)
	dataDir := strings.TrimSpace(opts.DataDir)

	activeVer := strings.TrimSpace(opts.ActiveVersion)
	if activeVer == "" && dataDir != "" {
		activeVer = readActiveVersionFromDisk(dataDir, engine)
	}
	if activeVer != "" && dataDir != "" && isSafeVersionName(activeVer) {
		managedPath := filepath.Join(dataDir, "bin", engine, activeVer, binName)
		if isExistingRegularFile(managedPath) && identifyEngine(managedPath) == engine {
			return CoreInfo{Engine: engine, Path: managedPath, Source: "managed", Version: activeVer}
		}
	}

	if exePath, err := executablePathFunc(); err == nil && strings.TrimSpace(exePath) != "" {
		if resolvedExe, err := filepath.EvalSymlinks(exePath); err == nil && strings.TrimSpace(resolvedExe) != "" {
			exePath = resolvedExe
		}
		bundledPath := filepath.Join(filepath.Dir(exePath), "bin", binName)
		if isExistingRegularFile(bundledPath) && identifyEngine(bundledPath) == engine {
			return CoreInfo{Engine: engine, Path: bundledPath, Source: "bundled"}
		}
	}

	if dataDir != "" {
		dataDirPath := filepath.Join(dataDir, "bin", binName)
		if isExistingRegularFile(dataDirPath) && identifyEngine(dataDirPath) == engine {
			return CoreInfo{Engine: engine, Path: dataDirPath, Source: "data_dir"}
		}
	}

	for _, name := range []string{engine, binName} {
		if pathBin, err := lookPathFunc(name); err == nil && isExistingRegularFile(pathBin) && identifyEngine(pathBin) == engine {
			return CoreInfo{Engine: engine, Path: pathBin, Source: "path"}
		}
	}

	return CoreInfo{}
}

func normalizeEngineName(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "sing-box", "singbox":
		return EngineSingBox
	case "xray", "xray-core":
		return EngineXray
	default:
		return ""
	}
}

func engineBinaryName(engine string) string {
	if targetGOOS == "windows" {
		return engine + ".exe"
	}
	return engine
}

func isExistingRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func resolveBinaryCandidate(candidate string) string {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return ""
	}
	if isExistingRegularFile(trimmed) {
		return trimmed
	}
	if targetGOOS == "windows" && !strings.HasSuffix(strings.ToLower(trimmed), ".exe") {
		if isExistingRegularFile(trimmed + ".exe") {
			return trimmed + ".exe"
		}
	}
	if resolved, err := lookPathFunc(trimmed); err == nil && isExistingRegularFile(resolved) {
		return resolved
	}
	return ""
}

func identifyEngine(binPath string) string {
	base := strings.ToLower(filepath.Base(binPath))
	if strings.Contains(base, "sing-box") || strings.Contains(base, "singbox") {
		return EngineSingBox
	}
	if strings.Contains(base, "xray") {
		return EngineXray
	}
	cmd := exec.Command(binPath, "version")
	applySysProcAttr(cmd)
	if out, err := cmd.CombinedOutput(); err == nil {
		lower := strings.ToLower(string(out))
		if strings.Contains(lower, "sing-box") {
			return EngineSingBox
		}
		if strings.Contains(lower, "xray ") {
			return EngineXray
		}
	}
	return ""
}

// ParsedProxy is a normalized representation of a proxy URI for sing-box / xray config generation.
type ParsedProxy struct {
	Scheme      string // vless | vmess | trojan | ss | socks5 | hysteria2 | tuic | anytls
	Name        string
	Server      string
	Port        int
	UUID        string
	Username    string
	Password    string
	Method      string
	Flow        string
	Encryption  string
	Network     string // tcp | ws | grpc | xhttp | h2 | kcp | httpupgrade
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
	Extra       string
	ECH         string
	HeaderType  string
	Seed        string
	Insecure    bool
	Obfs        string
	ObfsPass    string
	Congestion  string
}

// ParseProxyURI parses vless, vmess, trojan, ss, socks5, http/https proxy, hysteria2/hy2, tuic, and anytls URIs.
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
	case "vless", "trojan", "hysteria2", "hy2", "tuic", "anytls", "socks", "socks5":
		if (scheme == "socks" || scheme == "socks5") && u.Port() == "" && u.User == nil && u.Host != "" {
			if dec, decErr := decodeBase64Flexible(u.Host); decErr == nil && utf8.Valid(dec) {
				inner := strings.TrimSpace(string(dec))
				if strings.Contains(inner, ":") {
					rebuilt := "socks5://" + inner
					if u.RawQuery != "" {
						rebuilt += "?" + u.RawQuery
					}
					if parsedInner, innerErr := ParseProxyURI(rebuilt); innerErr == nil {
						if remark != "" {
							parsedInner.Name = remark
						}
						return parsedInner, nil
					}
				}
			}
		}
		host := u.Hostname()
		port, err := strconv.Atoi(u.Port())
		if err != nil || host == "" || port <= 0 {
			return nil, fmt.Errorf("invalid host or port")
		}
		q := u.Query()
		netType := strings.ToLower(firstNonEmpty(q.Get("type"), "tcp"))
		if netType == "splithttp" {
			netType = "xhttp"
		}
		p := &ParsedProxy{
			Scheme:      normalizeScheme(scheme),
			Name:        remark,
			Server:      host,
			Port:        port,
			Network:     netType,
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
			Extra:       q.Get("extra"),
			ECH:         q.Get("ech"),
			HeaderType:  q.Get("headerType"),
			Seed:        q.Get("seed"),
			Encryption:  firstNonEmpty(q.Get("encryption"), "none"),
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
			case "socks5":
				if !hasPass && user != "" {
					if decUser, decPass, ok := decodeSocksBase64UserPass(user); ok {
						p.Username = decUser
						p.Password = decPass
						break
					}
				}
				p.Username = user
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

	case "http", "https":
		host := u.Hostname()
		if host == "" || (u.Path != "" && u.Path != "/") {
			return nil, fmt.Errorf("not an http proxy URI")
		}
		var port int
		if pStr := u.Port(); pStr != "" {
			p, err := strconv.Atoi(pStr)
			if err != nil || p <= 0 || p > 65535 {
				return nil, fmt.Errorf("invalid http proxy port")
			}
			port = p
		} else if u.User != nil {
			if scheme == "https" {
				port = 443
			} else {
				port = 80
			}
		} else {
			return nil, fmt.Errorf("not an http proxy URI")
		}
		q := u.Query()
		sec := "none"
		if scheme == "https" {
			sec = "tls"
		}
		p := &ParsedProxy{
			Scheme:   "http",
			Name:     remark,
			Server:   host,
			Port:     port,
			Network:  "tcp",
			Security: sec,
			SNI:      firstNonEmpty(q.Get("sni"), q.Get("peer")),
			Insecure: q.Get("insecure") == "1" || strings.EqualFold(q.Get("allowInsecure"), "true") || q.Get("allowInsecure") == "1",
		}
		if u.User != nil {
			p.Username = u.User.Username()
			if pass, hasPass := u.User.Password(); hasPass {
				p.Password = pass
			}
		}
		return p, nil

	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", scheme)
	}
}

func normalizeScheme(s string) string {
	switch s {
	case "hy2":
		return "hysteria2"
	case "socks":
		return "socks5"
	default:
		return s
	}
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
	case "socks5":
		ob["type"] = "socks"
		ob["version"] = "5"
		if p.Username != "" {
			ob["username"] = p.Username
		}
		if p.Password != "" {
			ob["password"] = p.Password
		}
		return ob, nil
	case "http":
		ob["type"] = "http"
		if p.Username != "" {
			ob["username"] = p.Username
		}
		if p.Password != "" {
			ob["password"] = p.Password
		}
		if p.Security == "tls" {
			tlsObj := map[string]any{
				"enabled":  true,
				"insecure": p.Insecure,
			}
			if p.SNI != "" {
				tlsObj["server_name"] = p.SNI
			}
			ob["tls"] = tlsObj
		}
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

func decodeSocksBase64UserPass(raw string) (string, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, ":") {
		return "", "", false
	}
	dec, err := decodeBase64Flexible(trimmed)
	if err != nil || len(dec) == 0 || !utf8.Valid(dec) {
		return "", "", false
	}
	s := string(dec)
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return "", "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", "", false
		}
	}
	return s[:colon], s[colon+1:], true
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
