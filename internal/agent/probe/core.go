package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/core"
)

const (
	EngineSingBox = "sing-box"
	EngineXray    = "xray"
	EngineMihomo  = "mihomo"
)

// CoreInfo describes an available local proxy core binary for real end-to-end probing.
type CoreInfo struct {
	Engine  string // "sing-box" | "xray" | "mihomo" | ""
	Path    string
	Source  string // "explicit" | "managed" | "bundled" | "data_dir" | "path" | ""
	Version string
}

// DetectOptions configures the core binary discovery precedence chain.
type DetectOptions struct {
	ExplicitBin       string
	ExplicitXrayBin   string
	ExplicitMihomoBin string
	DataDir           string
	ActiveVersion     string
	ExecutablePath    func() (string, error)
	LookPath          func(string) (string, error)
	TargetGOOS        string
}

func (o DetectOptions) resolvedEnv() (func() (string, error), func(string) (string, error), string) {
	execFn := o.ExecutablePath
	if execFn == nil {
		execFn = os.Executable
	}
	lookFn := o.LookPath
	if lookFn == nil {
		lookFn = exec.LookPath
	}
	goos := strings.TrimSpace(o.TargetGOOS)
	if goos == "" {
		goos = runtime.GOOS
	}
	return execFn, lookFn, goos
}

// DetectAllCores detects all supported probing engines (sing-box, xray, and mihomo).
func DetectAllCores(opts DetectOptions) map[string]CoreInfo {
	out := make(map[string]CoreInfo, 3)
	if sb := DetectEngineWithOptions(EngineSingBox, opts); sb.Engine != "" {
		out[EngineSingBox] = sb
	}
	if xr := DetectEngineWithOptions(EngineXray, opts); xr.Engine != "" {
		out[EngineXray] = xr
	}
	if mh := DetectEngineWithOptions(EngineMihomo, opts); mh.Engine != "" {
		out[EngineMihomo] = mh
	}
	return out
}

// DetectEngineWithOptions locates a specific probe engine in precedence order:
// 1. Explicit override (--core-bin / --xray-bin / --mihomo-bin)
// 2. Active managed version (<dataDir>/bin/<engine>/<activeVersion>/<bin>)
// 3. Executable sibling bin/ directory (<exeDir>/bin/<bin>)
// 4. Flat data directory bin/ (<dataDir>/bin/<bin>)
// 5. System PATH
func DetectEngineWithOptions(engine string, opts DetectOptions) CoreInfo {
	engine = normalizeEngineName(engine)
	if engine == "" {
		return CoreInfo{}
	}

	execPathFn, lookPathFn, goos := opts.resolvedEnv()

	explicit := opts.ExplicitBin
	switch engine {
	case EngineXray:
		explicit = opts.ExplicitXrayBin
	case EngineMihomo:
		explicit = opts.ExplicitMihomoBin
	}
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		if resolved := resolveBinaryCandidate(trimmed, goos, lookPathFn); resolved != "" && identifyEngine(resolved) == engine {
			return CoreInfo{Engine: engine, Path: resolved, Source: "explicit"}
		}
		return CoreInfo{}
	}

	binName := engineBinaryName(engine, goos)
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

	if exePath, err := execPathFn(); err == nil && strings.TrimSpace(exePath) != "" {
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
		if pathBin, err := lookPathFn(name); err == nil && isExistingRegularFile(pathBin) && identifyEngine(pathBin) == engine {
			return CoreInfo{Engine: engine, Path: pathBin, Source: "path"}
		}
	}

	return CoreInfo{}
}

func normalizeEngineName(engine string) string {
	norm := cores.NormalizeCoreID(engine)
	if norm == EngineSingBox || norm == EngineXray || norm == EngineMihomo {
		return norm
	}
	return ""
}

func engineBinaryName(engine, goos string) string {
	if goos == "windows" {
		return engine + ".exe"
	}
	return engine
}

func isExistingRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func resolveBinaryCandidate(candidate, goos string, lookPathFn func(string) (string, error)) string {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return ""
	}
	if isExistingRegularFile(trimmed) {
		return trimmed
	}
	if goos == "windows" && !strings.HasSuffix(strings.ToLower(trimmed), ".exe") {
		if isExistingRegularFile(trimmed + ".exe") {
			return trimmed + ".exe"
		}
	}
	if lookPathFn != nil {
		if resolved, err := lookPathFn(trimmed); err == nil && isExistingRegularFile(resolved) {
			return resolved
		}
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
	if strings.Contains(base, "mihomo") {
		return EngineMihomo
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "version")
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
	vCtx, vCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer vCancel()
	vCmd := exec.CommandContext(vCtx, binPath, "-v")
	applySysProcAttr(vCmd)
	if out, err := vCmd.CombinedOutput(); err == nil {
		lower := strings.ToLower(string(out))
		if strings.Contains(lower, "mihomo") || strings.Contains(lower, "clash.meta") {
			return EngineMihomo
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
	RawFormat   string
	RawConfig   map[string]any
	IR          *core.NodeIR
}

// ParseProbeTarget parses either a raw structured proxy config (Clash YAML / Sing-Box JSON object)
// or a standard proxy URI into a ParsedProxy.
func ParseProbeTarget(t protocol.ProbeTarget) (*ParsedProxy, error) {
	rawFmt := strings.ToLower(strings.TrimSpace(t.RawFormat))
	if rawFmt != "" && len(t.RawConfig) > 0 {
		cloned := core.CloneRawMap(t.RawConfig)
		var ir *core.NodeIR
		switch rawFmt {
		case "clash":
			ir = core.ClashProxyToNodeIR(cloned, core.ParseNodeIROptions{})
		case "singbox-outbound":
			ir = core.SingboxObjectToNodeIR(cloned, false)
		case "singbox-endpoint":
			ir = core.SingboxObjectToNodeIR(cloned, true)
		default:
			return nil, fmt.Errorf("unsupported rawFormat %q", rawFmt)
		}
		if ir == nil {
			return nil, fmt.Errorf("invalid %s raw proxy config", rawFmt)
		}
		scheme := strings.ToLower(strings.TrimSpace(ir.Protocol))
		if scheme == "wg" || scheme == "amneziawg" {
			scheme = "wireguard"
		}
		name := firstNonEmpty(t.Name, ir.Name)
		ir.Name = name
		return &ParsedProxy{
			Scheme:    scheme,
			Name:      name,
			Server:    ir.Server,
			Port:      ir.Port,
			RawFormat: rawFmt,
			RawConfig: cloned,
			IR:        ir,
		}, nil
	}
	return ParseProxyURI(t.URL)
}

// ParseProxyURI parses supported proxy URIs including vless, vmess, trojan, ss, ssr, socks5,
// http/https proxy, hysteria/hysteria2/hy2, tuic, anytls, wireguard, snell, mieru, naive, ssh, and juicity.
func ParseProxyURI(raw string) (*ParsedProxy, error) {
	trimmed := strings.TrimSpace(raw)
	sepIdx := strings.Index(trimmed, "://")
	if sepIdx <= 0 {
		return nil, fmt.Errorf("not a proxy URI")
	}

	scheme := strings.ToLower(trimmed[:sepIdx])
	switch scheme {
	case "vless", "vmess", "trojan", "ss", "ssr", "socks", "socks5", "socks5-tls",
		"http", "https", "hysteria", "hy", "hysteria2", "hy2", "tuic", "anytls",
		"wireguard", "wg", "snell", "mieru", "mierus", "naive", "ssh", "juicity":
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", scheme)
	}

	// Unwrap legacy full-base64 socks://BASE64(user:pass@host:port)#remark URIs before core parsing.
	if scheme == "socks" || scheme == "socks5" {
		if u, err := url.Parse(trimmed); err == nil && u.Port() == "" && u.User == nil && u.Host != "" {
			if dec, decErr := core.Base64ToBytes(u.Host); decErr == nil && utf8.Valid(dec) {
				inner := strings.TrimSpace(string(dec))
				if strings.Contains(inner, ":") {
					rebuilt := "socks5://" + inner
					if u.RawQuery != "" {
						rebuilt += "?" + u.RawQuery
					}
					if parsedInner, innerErr := ParseProxyURI(rebuilt); innerErr == nil {
						if remark, _ := url.PathUnescape(u.Fragment); remark != "" {
							parsedInner.Name = remark
						}
						return parsedInner, nil
					}
				}
			}
		}
	}

	// Guard HTTP/HTTPS URIs so ordinary webpage URLs (e.g. https://example.com/path) are never treated as proxy nodes.
	if scheme == "http" || scheme == "https" {
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, err
		}
		if u.Hostname() == "" || (u.Path != "" && u.Path != "/") {
			return nil, fmt.Errorf("not an http proxy URI")
		}
		if pStr := u.Port(); pStr != "" {
			p, perr := strconv.Atoi(pStr)
			if perr != nil || p <= 0 || p > 65535 {
				return nil, fmt.Errorf("invalid http proxy port")
			}
		} else if u.User == nil {
			return nil, fmt.Errorf("not an http proxy URI")
		}
	}

	ir := core.ParseURLToNodeIRRaw(trimmed)
	if ir == nil {
		return nil, fmt.Errorf("invalid %s proxy URI", scheme)
	}
	return nodeIRToParsedProxy(ir, trimmed), nil
}

func nodeIRToParsedProxy(ir *core.NodeIR, raw string) *ParsedProxy {
	proto := strings.ToLower(strings.TrimSpace(ir.Protocol))
	scheme := proto
	if scheme == "https" {
		scheme = "http"
	}

	isVMess := proto == "vmess"
	name := ir.Name
	var params *core.QueryParams
	var vmessMeta vmessRawMeta
	if !isVMess {
		name = core.ExtractName(raw)
		params = core.ParseQueryParams(raw)
	} else {
		params = &core.QueryParams{}
		vmessMeta = parseVMessRawMeta(raw)
	}

	auth := ir.Auth
	if auth == nil {
		auth = &core.NodeIRAuth{}
	}
	tr := ir.Transport
	if tr == nil {
		tr = &core.NodeIRTransport{}
	}
	tls := ir.TLS
	if tls == nil {
		tls = &core.NodeIRTls{}
	}
	pp := ir.ProtocolParams

	netType := strings.ToLower(firstNonEmpty(tr.Type, "tcp"))
	if netType == "splithttp" {
		netType = "xhttp"
	}
	host := extractIRTransportHost(tr.Host)
	if host == "" {
		if isVMess {
			host = vmessMeta.Host
		} else {
			host = params.GetOr("host")
		}
	}
	path := tr.Path
	if path == "" {
		if isVMess {
			path = vmessMeta.Path
		} else {
			path = params.GetOr("path")
		}
	}
	serviceName := tr.ServiceName
	if serviceName == "" {
		if isVMess {
			serviceName = path
		} else {
			serviceName = firstNonEmpty(params.GetOr("serviceName"), params.GetOr("servicename"))
		}
	}
	mode := tr.Mode
	if mode == "" && !isVMess {
		mode = params.GetOr("mode")
	}
	headerType := tr.HeaderType
	if headerType == "" && !isVMess {
		headerType = params.GetOr("headerType")
	}
	var seed, extra string
	if !isVMess {
		seed = params.GetOr("seed")
		extra = params.GetOr("extra")
	}

	sec := strings.ToLower(strings.TrimSpace(tls.Security))
	if sec == "" {
		sec = "none"
	}
	if isVMess && sec == "none" && strings.EqualFold(strings.TrimSpace(vmessMeta.TLS), "tls") {
		sec = "tls"
	}
	sni := ""
	if tls.SNI != nil {
		sni = *tls.SNI
	}
	if sni == "" {
		if isVMess {
			sni = firstNonEmpty(vmessMeta.SNI, host)
		} else {
			sni = firstNonEmpty(params.GetOr("sni"), params.GetOr("peer"))
		}
	}
	fp := tls.ClientFingerprint
	if fp == "" && isVMess && sec == "tls" {
		fp = vmessMeta.FP
	}
	alpn := append([]string(nil), tls.ALPN...)
	if len(alpn) == 0 {
		var rawALPN string
		if isVMess {
			if sec == "tls" {
				rawALPN = strings.TrimSpace(vmessMeta.ALPN)
			}
		} else {
			rawALPN = strings.TrimSpace(params.GetOr("alpn"))
		}
		if rawALPN != "" {
			for _, a := range strings.Split(rawALPN, ",") {
				if t := strings.TrimSpace(a); t != "" {
					alpn = append(alpn, t)
				}
			}
		}
	}
	ech := ""
	if !isVMess {
		ech = params.GetOr("ech")
	}
	if ech == "" && tls.ECH != nil {
		ech = firstNonEmpty(tls.ECH.QueryServerName, tls.ECH.Config)
	}
	var pbk, sid, spx string
	if tls.Reality != nil {
		pbk = tls.Reality.PublicKey
		sid = tls.Reality.ShortID
		spx = tls.Reality.SpiderX
	}

	return &ParsedProxy{
		Scheme:      scheme,
		Name:        name,
		Server:      ir.Server,
		Port:        ir.Port,
		UUID:        auth.UUID,
		Username:    auth.Username,
		Password:    auth.Password,
		Method:      auth.Cipher,
		Flow:        auth.Flow,
		Encryption:  firstNonEmpty(auth.Encryption, "none"),
		Network:     netType,
		Security:    sec,
		SNI:         sni,
		ALPN:        alpn,
		Fingerprint: fp,
		PublicKey:   pbk,
		ShortID:     sid,
		SpiderX:     spx,
		Path:        path,
		Host:        host,
		ServiceName: serviceName,
		Mode:        mode,
		Extra:       extra,
		ECH:         ech,
		HeaderType:  headerType,
		Seed:        seed,
		Insecure:    (tls.SkipCertVerify != nil && *tls.SkipCertVerify) || isQueryTruthy(params, "insecure", "allowInsecure", "allow_insecure"),
		Obfs:        protocol.MapStr(pp, "obfs"),
		ObfsPass:    protocol.MapStr(pp, "obfsPassword"),
		Congestion:  firstNonEmpty(protocol.MapStr(pp, "congestionController"), params.GetOr("congestion_control"), "bbr"),
		IR:          ir,
	}
}

type vmessRawMeta struct {
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni"`
	FP   string `json:"fp"`
	ALPN string `json:"alpn"`
}

func parseVMessRawMeta(raw string) vmessRawMeta {
	var meta vmessRawMeta
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToLower(trimmed), "vmess://") {
		return meta
	}
	payload := trimmed[len("vmess://"):]
	if idx := strings.IndexByte(payload, '#'); idx != -1 {
		payload = payload[:idx]
	}
	decoded, err := core.DecodeBase64StrictAtob(core.NormalizeBase64String(payload))
	if err != nil {
		return meta
	}
	if json.Unmarshal(decoded, &meta) != nil {
		return vmessRawMeta{}
	}
	meta.Host = strings.TrimSpace(meta.Host)
	meta.Path = strings.TrimSpace(meta.Path)
	meta.TLS = strings.TrimSpace(meta.TLS)
	meta.SNI = strings.TrimSpace(meta.SNI)
	meta.FP = strings.TrimSpace(meta.FP)
	meta.ALPN = strings.TrimSpace(meta.ALPN)
	return meta
}

func extractIRTransportHost(raw any) string {
	switch hv := raw.(type) {
	case string:
		return hv
	case []string:
		if len(hv) > 0 {
			return hv[0]
		}
	case []any:
		if len(hv) > 0 {
			if s, ok := hv[0].(string); ok {
				return s
			}
		}
	}
	return ""
}

func isQueryTruthy(params *core.QueryParams, keys ...string) bool {
	if params == nil {
		return false
	}
	for _, k := range keys {
		v := strings.TrimSpace(params.GetOr(k))
		if v == "1" || strings.EqualFold(v, "true") {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
