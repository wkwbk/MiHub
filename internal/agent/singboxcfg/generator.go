package singboxcfg

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

const (
	SelfSignedPrefix    = "./certs/selfsigned/"
	DefaultClashAPIAddr = "127.0.0.1:10086"
)

// IsSingboxProtocol reports whether an inbound protocol is handled by sing-box by default.
func IsSingboxProtocol(proto string) bool {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "hysteria2", "tuic", "anytls", "naive", "shadowtls", "snell", "direct", "tailscale":
		return true
	default:
		return false
	}
}

// ValidatePortHopping normalizes comma-separated UDP port ranges such as "20000-30000,40000-45000".
func ValidatePortHopping(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	parts := strings.Split(trimmed, ",")
	if len(parts) > 8 {
		return "", fmt.Errorf("端口跳跃最多支持 8 个范围段")
	}
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		bounds := strings.Split(item, "-")
		if len(bounds) != 2 {
			return "", fmt.Errorf("端口跳跃格式无效 %q（应为 start-end，如 20000-30000）", item)
		}
		start, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
		end, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
		if err1 != nil || err2 != nil || start < 1 || end > 65535 || start >= end {
			return "", fmt.Errorf("端口跳跃范围无效 %q（需满足 1 <= start < end <= 65535）", item)
		}
		normalized = append(normalized, fmt.Sprintf("%d-%d", start, end))
	}
	return strings.Join(normalized, ","), nil
}

// InboundActive reports whether an inbound itself is enabled, unexpired, and within quota.
func InboundActive(ib protocol.InboundSpec, nowMs int64) bool {
	if !ib.Enabled {
		return false
	}
	if ib.ExpiryTime > 0 && ib.ExpiryTime <= nowMs {
		return false
	}
	if ib.TotalGB > 0 && (ib.Up+ib.Down) >= ib.TotalGB {
		return false
	}
	return true
}

func sanitizeDomain(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	if d == "" {
		return "bing.com"
	}
	var b strings.Builder
	for _, r := range d {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" || strings.Contains(out, "..") {
		return "bing.com"
	}
	return out
}

// SelfSignedPaths returns canonical relative self-signed certificate and key paths for a domain.
func SelfSignedPaths(domain string) (certPath, keyPath string) {
	safe := sanitizeDomain(domain)
	return fmt.Sprintf("%s%s/cert.pem", SelfSignedPrefix, safe), fmt.Sprintf("%s%s/key.pem", SelfSignedPrefix, safe)
}

// EnsureSelfSignedCert loads an existing valid self-signed ECDSA P-256 cert or creates one in certsDir/selfsigned/<domain>.
func EnsureSelfSignedCert(certsDir, domain string) (certFile, keyFile string, err error) {
	safe := sanitizeDomain(domain)
	dir := filepath.Join(certsDir, "selfsigned", safe)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("create selfsigned dir: %w", err)
	}
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")

	if certPEM, err := os.ReadFile(certFile); err == nil {
		if _, err := os.Stat(keyFile); err == nil {
			if block, _ := pem.Decode(certPEM); block != nil {
				if parsed, err := x509.ParseCertificate(block.Bytes); err == nil {
					if time.Now().Add(24 * time.Hour).Before(parsed.NotAfter) {
						return certFile, keyFile, nil
					}
				}
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate ECDSA key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", fmt.Errorf("generate serial: %w", err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: safe},
		NotBefore:    now.Add(-1 * time.Hour),
		NotAfter:     now.Add(3650 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{safe},
	}
	if ip := net.ParseIP(safe); ip != nil {
		tmpl.DNSNames = nil
		tmpl.IPAddresses = []net.IP{ip}
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", fmt.Errorf("create self-signed certificate: %w", err)
	}
	keyBytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", "", fmt.Errorf("marshal PKCS8 private key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes})
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return "", "", fmt.Errorf("write selfsigned cert: %w", err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return "", "", fmt.Errorf("write selfsigned key: %w", err)
	}
	return certFile, keyFile, nil
}

// ResolveSelfSignedInConfig ensures any self-signed placeholder paths inside a sing-box JSON config exist under certsDir and rewrites them to resolved paths.
func ResolveSelfSignedInConfig(configJSON, certsDir string) (string, error) {
	if strings.TrimSpace(configJSON) == "" {
		return "", nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(configJSON), &root); err != nil {
		return "", err
	}
	inbounds, _ := root["inbounds"].([]any)
	modified := false
	for _, item := range inbounds {
		ibMap, ok := item.(map[string]any)
		if !ok {
			continue
		}
		tlsMap, ok := ibMap["tls"].(map[string]any)
		if !ok {
			continue
		}
		certPath, _ := tlsMap["certificate_path"].(string)
		if strings.HasPrefix(certPath, SelfSignedPrefix) {
			rest := strings.TrimPrefix(certPath, SelfSignedPrefix)
			domain := strings.Split(rest, "/")[0]
			resolvedCert, resolvedKey, err := EnsureSelfSignedCert(certsDir, domain)
			if err != nil {
				return "", err
			}
			tlsMap["certificate_path"] = resolvedCert
			tlsMap["key_path"] = resolvedKey
			modified = true
		}
	}
	if !modified {
		return configJSON, nil
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}

// RenderSingboxConfig builds a sing-box server JSON from active Hysteria2 / TUIC inbounds.
// Returns "" (empty string) when no active sing-box inbounds exist so Worker can stop sing-box.
func RenderSingboxConfig(inbounds []protocol.InboundSpec) (string, error) {
	return RenderSingboxConfigWithRoutingAt(inbounds, nil, nil, time.Now().UnixMilli())
}

// RenderSingboxConfigWithRouting builds sing-box server JSON with full outbounds, routing rules, and Clash API stats.
func RenderSingboxConfigWithRouting(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
) (string, error) {
	return RenderSingboxConfigFullAt(inbounds, outbounds, rules, nil, nil, time.Now().UnixMilli())
}

// RenderSingboxConfigWithRoutingAt builds sing-box server JSON with outbounds/routing evaluated at nowMs.
func RenderSingboxConfigWithRoutingAt(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
	nowMs int64,
) (string, error) {
	return RenderSingboxConfigFullAt(inbounds, outbounds, rules, nil, nil, nowMs)
}

// RenderSingboxConfigFull builds sing-box server JSON with balancers and observatory settings.
func RenderSingboxConfigFull(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
	balancers []protocol.BalancerSpec,
	observatory *protocol.ObservatoryConfig,
) (string, error) {
	return RenderSingboxConfigFullAt(inbounds, outbounds, rules, balancers, observatory, time.Now().UnixMilli())
}

// IsSingboxInbound reports whether an inbound should be rendered by sing-box.
func IsSingboxInbound(ib protocol.InboundSpec) bool {
	core := strings.ToLower(strings.TrimSpace(ib.Core))
	if core != "" {
		return core == "sing-box" || core == "singbox"
	}
	return IsSingboxProtocol(ib.Protocol)
}

// RenderSingboxConfigFullAt builds sing-box server JSON with balancers/routing evaluated at nowMs.
func RenderSingboxConfigFullAt(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
	balancers []protocol.BalancerSpec,
	observatory *protocol.ObservatoryConfig,
	nowMs int64,
) (string, error) {
	sbInbounds := make([]map[string]any, 0)
	sbEndpoints := make([]map[string]any, 0)
	sbInboundTags := make(map[string]bool)
	for _, ib := range inbounds {
		if !IsSingboxInbound(ib) {
			continue
		}
		if !InboundActive(ib, nowMs) {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
		clientless := xraycfg.IsClientlessProtocol(proto)
		active := xraycfg.ActiveClients(ib, nowMs)
		if !clientless && len(active) == 0 {
			continue
		}

		listen := strings.TrimSpace(ib.Listen)
		if listen == "" {
			listen = "0.0.0.0"
		}
		tag := strings.TrimSpace(ib.Tag)
		if tag == "" {
			tag = fmt.Sprintf("%s-%d", proto, ib.Port)
		}

		switch proto {
		case "hysteria2":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"password": c.Password,
				})
			}
			entry := map[string]any{
				"type":        "hysteria2",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
				"tls":         tlsCfg,
			}
			if hy2 := ib.Hysteria2Settings; hy2 != nil {
				if hy2.UpMbps > 0 {
					entry["up_mbps"] = hy2.UpMbps
				}
				if hy2.DownMbps > 0 {
					entry["down_mbps"] = hy2.DownMbps
				}
				if hy2.IgnoreClientBandwidth {
					entry["ignore_client_bandwidth"] = true
				}
				if strings.EqualFold(hy2.ObfsType, "salamander") && strings.TrimSpace(hy2.ObfsPassword) != "" {
					entry["obfs"] = map[string]any{
						"type":     "salamander",
						"password": hy2.ObfsPassword,
					}
				}
			}
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "tuic":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"uuid":     c.UUID,
					"password": c.Password,
				})
			}
			cc := "bbr"
			zeroRTT := false
			if t := ib.TuicSettings; t != nil {
				if v := strings.ToLower(strings.TrimSpace(t.CongestionControl)); v != "" {
					cc = v
				}
				zeroRTT = t.ZeroRttHandshake
			}
			sbInbounds = append(sbInbounds, map[string]any{
				"type":               "tuic",
				"tag":                tag,
				"listen":             listen,
				"listen_port":        ib.Port,
				"users":              users,
				"congestion_control": cc,
				"zero_rtt_handshake": zeroRTT,
				"tls":                tlsCfg,
			})
			sbInboundTags[tag] = true

		case "anytls":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"password": c.Password,
				})
			}
			sbInbounds = append(sbInbounds, map[string]any{
				"type":        "anytls",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
				"tls":         tlsCfg,
			})
			sbInboundTags[tag] = true

		case "vless":
			netType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Network))
			secType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Security))
			allowFlow := (netType == "" || netType == "tcp") && (secType == "tls" || secType == "reality")
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				u := map[string]any{
					"name": c.Email,
					"uuid": c.UUID,
				}
				if allowFlow && strings.TrimSpace(c.Flow) != "" {
					u["flow"] = strings.TrimSpace(c.Flow)
				}
				users = append(users, u)
			}
			entry := map[string]any{
				"type":        "vless",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
			}
			if tlsCfg := buildSingboxInboundSecurity(ib.StreamSettings, proto); tlsCfg != nil {
				entry["tls"] = tlsCfg
			}
			if tr := buildSingboxInboundTransport(ib.StreamSettings); tr != nil {
				entry["transport"] = tr
			}
			applySingboxRawPatch(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "vmess":
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":    c.Email,
					"uuid":    c.UUID,
					"alterId": 0,
				})
			}
			entry := map[string]any{
				"type":        "vmess",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
			}
			if tlsCfg := buildSingboxInboundSecurity(ib.StreamSettings, proto); tlsCfg != nil {
				entry["tls"] = tlsCfg
			}
			if tr := buildSingboxInboundTransport(ib.StreamSettings); tr != nil {
				entry["transport"] = tr
			}
			applySingboxRawPatch(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "trojan":
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"password": c.Password,
				})
			}
			entry := map[string]any{
				"type":        "trojan",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
			}
			if tlsCfg := buildSingboxInboundSecurity(ib.StreamSettings, proto); tlsCfg != nil {
				entry["tls"] = tlsCfg
			}
			if tr := buildSingboxInboundTransport(ib.StreamSettings); tr != nil {
				entry["transport"] = tr
			}
			applySingboxRawPatch(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "shadowsocks":
			method := strings.TrimSpace(ib.Method)
			if method == "" {
				method = "2022-blake3-aes-128-gcm"
			}
			entry := map[string]any{
				"type":        "shadowsocks",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"method":      method,
			}
			if ssNet := strings.ToLower(strings.TrimSpace(ib.SSNetwork)); ssNet == "tcp" || ssNet == "udp" {
				entry["network"] = ssNet
			}
			if strings.TrimSpace(ib.Password) != "" {
				entry["password"] = strings.TrimSpace(ib.Password)
			}
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"name":     c.Email,
					"password": c.Password,
				})
			}
			entry["users"] = users
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "mixed":
			entry := map[string]any{
				"type":        "mixed",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
			}
			if ib.MixedSettings != nil && ib.MixedSettings.Auth == "password" && len(ib.MixedSettings.Accounts) > 0 {
				users := make([]map[string]any, 0, len(ib.MixedSettings.Accounts))
				for _, acc := range ib.MixedSettings.Accounts {
					if strings.TrimSpace(acc.User) == "" {
						continue
					}
					users = append(users, map[string]any{
						"username": acc.User,
						"password": acc.Pass,
					})
				}
				if len(users) > 0 {
					entry["users"] = users
				}
			}
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "http":
			entry := map[string]any{
				"type":        "http",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
			}
			if ib.HTTPSettings != nil && len(ib.HTTPSettings.Accounts) > 0 {
				users := make([]map[string]any, 0, len(ib.HTTPSettings.Accounts))
				for _, acc := range ib.HTTPSettings.Accounts {
					if strings.TrimSpace(acc.User) == "" {
						continue
					}
					users = append(users, map[string]any{
						"username": acc.User,
						"password": acc.Pass,
					})
				}
				if len(users) > 0 {
					entry["users"] = users
				}
			}
			applySingboxRawPatch(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "naive":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"username": c.Email,
					"password": c.Password,
				})
			}
			entry := map[string]any{
				"type":        "naive",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
				"tls":         tlsCfg,
			}
			if netMode := mapString(ib.ProtocolSettings, "network"); netMode == "tcp" || netMode == "udp" {
				entry["network"] = netMode
			}
			if cc := mapString(ib.ProtocolSettings, "quicCongestionControl"); cc != "" {
				entry["quic_congestion_control"] = cc
			}
			applySingboxRawPatch(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "shadowtls":
			ver := mapInt(ib.ProtocolSettings, "version")
			if ver < 1 || ver > 3 {
				ver = 3
			}
			hsServer := mapString(ib.ProtocolSettings, "handshakeServer")
			if hsServer == "" {
				hsServer = "www.microsoft.com"
			}
			hsPort := mapInt(ib.ProtocolSettings, "handshakePort")
			if hsPort <= 0 {
				hsPort = 443
			}
			entry := map[string]any{
				"type":        "shadowtls",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"version":     ver,
				"handshake": map[string]any{
					"server":      hsServer,
					"server_port": hsPort,
				},
			}
			if ver == 3 {
				users := make([]map[string]any, 0, len(active))
				for _, c := range active {
					users = append(users, map[string]any{
						"name":     c.Email,
						"password": c.Password,
					})
				}
				entry["users"] = users
				if mapBool(ib.ProtocolSettings, "strictMode", true) {
					entry["strict_mode"] = true
				}
			} else if len(active) > 0 {
				entry["password"] = active[0].Password
			}
			if ver >= 2 {
				if wsni := mapString(ib.ProtocolSettings, "wildcardSni"); wsni != "" && wsni != "off" {
					entry["wildcard_sni"] = wsni
				}
			}
			if detour := mapString(ib.ProtocolSettings, "detour"); detour != "" {
				entry["detour"] = detour
			}
			applySingboxRawPatch(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "snell":
			ver := mapInt(ib.ProtocolSettings, "version")
			if ver != 5 && ver != 6 {
				ver = 5
			}
			psk := mapString(ib.ProtocolSettings, "psk")
			if psk == "" && len(active) > 0 {
				psk = active[0].Password
			}
			entry := map[string]any{
				"type":        "snell",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"version":     ver,
				"psk":         psk,
			}
			if len(active) > 0 {
				users := make([]map[string]any, 0, len(active))
				for _, c := range active {
					users = append(users, map[string]any{
						"name":    c.Email,
						"userkey": c.Password,
					})
				}
				entry["users"] = users
			}
			if ver == 5 {
				if obfs := mapString(ib.ProtocolSettings, "obfsMode"); obfs != "" && obfs != "none" {
					entry["obfs_mode"] = obfs
				}
			} else {
				if mode := mapString(ib.ProtocolSettings, "v6Mode"); mode != "" && mode != "default" {
					entry["mode"] = mode
				}
			}
			applySingboxRawPatch(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "direct":
			entry := map[string]any{
				"type":        "direct",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
			}
			if netMode := mapString(ib.ProtocolSettings, "network"); netMode == "tcp" || netMode == "udp" {
				entry["network"] = netMode
			}
			if addr := mapString(ib.ProtocolSettings, "overrideAddress"); addr != "" {
				entry["override_address"] = addr
			}
			if port := mapInt(ib.ProtocolSettings, "overridePort"); port > 0 {
				entry["override_port"] = port
			}
			applySingboxRawPatch(entry, ib.StreamSettings.RawStreamPatch)
			sbInbounds = append(sbInbounds, entry)
			sbInboundTags[tag] = true

		case "wireguard":
			wg := ib.WireguardSettings
			if wg == nil || strings.TrimSpace(wg.SecretKey) == "" {
				continue
			}
			subnetIP := strings.TrimSpace(wg.SubnetIP)
			if subnetIP == "" {
				subnetIP = "10.0.0.0"
			}
			serverIP := subnetIP
			if parsed := net.ParseIP(subnetIP).To4(); parsed != nil && parsed[3] == 0 {
				parsed[3] = 1
				serverIP = parsed.String()
			}
			cidr := wg.SubnetCIDR
			if cidr <= 0 {
				cidr = 24
			}
			peers := make([]map[string]any, 0, len(wg.Peers))
			for _, p := range wg.Peers {
				if strings.TrimSpace(p.PublicKey) == "" {
					continue
				}
				peerObj := map[string]any{
					"public_key":  strings.TrimSpace(p.PublicKey),
					"allowed_ips": p.AllowedIPs,
				}
				if strings.TrimSpace(p.PreSharedKey) != "" {
					peerObj["pre_shared_key"] = strings.TrimSpace(p.PreSharedKey)
				}
				if p.KeepAlive > 0 {
					peerObj["persistent_keepalive_interval"] = p.KeepAlive
				}
				peers = append(peers, peerObj)
			}
			ep := map[string]any{
				"type":        "wireguard",
				"tag":         tag,
				"address":     []string{fmt.Sprintf("%s/%d", serverIP, cidr)},
				"private_key": strings.TrimSpace(wg.SecretKey),
				"listen_port": ib.Port,
				"peers":       peers,
			}
			if wg.MTU > 0 {
				ep["mtu"] = wg.MTU
			}
			applySingboxRawPatch(ep, ib.StreamSettings.RawStreamPatch)
			sbEndpoints = append(sbEndpoints, ep)
			sbInboundTags[tag] = true

		case "tailscale":
			stateDir := mapString(ib.ProtocolSettings, "stateDirectory")
			if stateDir == "" {
				stateDir = "./tailscale/" + sanitizeDomain(tag)
			}
			hostname := mapString(ib.ProtocolSettings, "hostname")
			if hostname == "" {
				hostname = tag
			}
			ep := map[string]any{
				"type":            "tailscale",
				"tag":             tag,
				"state_directory": stateDir,
				"hostname":        hostname,
			}
			if ak := mapString(ib.ProtocolSettings, "authKey"); ak != "" {
				ep["auth_key"] = ak
			}
			if cu := mapString(ib.ProtocolSettings, "controlUrl"); cu != "" {
				ep["control_url"] = cu
			}
			if ib.Port > 0 {
				ep["listen_port"] = ib.Port
			}
			if mapBool(ib.ProtocolSettings, "advertiseExitNode", true) {
				ep["advertise_exit_node"] = true
			}
			if routes := splitCSVMapString(ib.ProtocolSettings, "advertiseRoutes"); len(routes) > 0 {
				ep["advertise_routes"] = routes
			}
			if mapBool(ib.ProtocolSettings, "acceptRoutes", false) {
				ep["accept_routes"] = true
			}
			if mapBool(ib.ProtocolSettings, "ephemeral", false) {
				ep["ephemeral"] = true
			}
			applySingboxRawPatch(ep, ib.StreamSettings.RawStreamPatch)
			sbEndpoints = append(sbEndpoints, ep)
			sbInboundTags[tag] = true

		case "masque":
			tlsCfg := buildSingboxTLSForProto(ib.StreamSettings.TLSSettings, proto)
			users := make([]map[string]any, 0, len(active))
			for _, c := range active {
				users = append(users, map[string]any{
					"username": c.Email,
					"password": c.Password,
				})
			}
			addrs := splitCSVMapString(ib.ProtocolSettings, "address")
			if len(addrs) == 0 {
				addrs = []string{"10.0.0.1/24"}
			}
			ep := map[string]any{
				"type":        "masque",
				"tag":         tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"users":       users,
				"address":     addrs,
				"tls":         tlsCfg,
			}
			if p := mapString(ib.ProtocolSettings, "path"); p != "" {
				ep["path"] = p
			}
			if vers := parseCSVInts(mapString(ib.ProtocolSettings, "versions")); len(vers) > 0 {
				ep["version"] = vers
			}
			if routes := splitCSVMapString(ib.ProtocolSettings, "advertiseRoutes"); len(routes) > 0 {
				ep["advertise_routes"] = routes
			}
			applySingboxRawPatch(ep, ib.StreamSettings.RawStreamPatch)
			sbEndpoints = append(sbEndpoints, ep)
			sbInboundTags[tag] = true
		}
	}

	if len(sbInbounds) == 0 && len(sbEndpoints) == 0 {
		return "", nil
	}

	sbOutbounds := make([]map[string]any, 0, len(outbounds)+1)
	validTargets := make(map[string]bool)
	blockedTags := map[string]bool{"blocked": true}
	hasDirect := false
	needsLocalDNS := false
	defaultTarget := ""
	defaultIsBlocked := false

	for _, ob := range outbounds {
		rendered, isEndpoint, isBlocked := translateSingboxOutbound(ob, &needsLocalDNS)
		if isBlocked {
			if ob.Tag != "" {
				blockedTags[ob.Tag] = true
				if ob.IsDefault {
					defaultIsBlocked = true
				}
			}
			continue
		}
		if rendered == nil {
			continue
		}
		tag, _ := rendered["tag"].(string)
		if tag == "direct" {
			hasDirect = true
		}
		validTargets[tag] = true
		if isEndpoint {
			sbEndpoints = append(sbEndpoints, rendered)
		} else {
			sbOutbounds = append(sbOutbounds, rendered)
		}
		if ob.IsDefault {
			defaultTarget = tag
			defaultIsBlocked = false
		}
	}

	if !hasDirect {
		sbOutbounds = append([]map[string]any{{
			"type": "direct",
			"tag":  "direct",
		}}, sbOutbounds...)
		validTargets["direct"] = true
	}

	probeURL := "https://www.gstatic.com/generate_204"
	probeInterval := "1m"
	if observatory != nil {
		if strings.TrimSpace(observatory.ProbeURL) != "" {
			probeURL = strings.TrimSpace(observatory.ProbeURL)
		}
		if strings.TrimSpace(observatory.ProbeInterval) != "" {
			probeInterval = strings.TrimSpace(observatory.ProbeInterval)
		}
	}
	for _, b := range balancers {
		if !b.Enabled || strings.TrimSpace(b.Tag) == "" || len(b.Selector) == 0 || validTargets[b.Tag] {
			continue
		}
		var memberTags []string
		for _, ob := range outbounds {
			tag := strings.TrimSpace(ob.Tag)
			if !validTargets[tag] {
				continue
			}
			for _, rawSel := range b.Selector {
				sel := strings.TrimSpace(rawSel)
				if sel != "" && strings.HasPrefix(tag, sel) {
					memberTags = append(memberTags, tag)
					break
				}
			}
		}
		if len(memberTags) == 0 {
			continue
		}
		strategy := strings.TrimSpace(b.Strategy)
		if strategy == "leastPing" || strategy == "leastLoad" {
			sbOutbounds = append(sbOutbounds, map[string]any{
				"type":      "urltest",
				"tag":       b.Tag,
				"outbounds": memberTags,
				"url":       probeURL,
				"interval":  probeInterval,
			})
		} else {
			sbOutbounds = append(sbOutbounds, map[string]any{
				"type":      "selector",
				"tag":       b.Tag,
				"outbounds": memberTags,
				"default":   memberTags[0],
			})
		}
		validTargets[b.Tag] = true
	}

	finalTag := "direct"
	if defaultTarget != "" && validTargets[defaultTarget] {
		finalTag = defaultTarget
	}

	routeRules := []map[string]any{
		{"action": "sniff"},
	}
	if len(rules) == 0 {
		routeRules = append(routeRules, map[string]any{
			"ip_is_private": true,
			"action":        "reject",
		})
	} else {
		for _, r := range rules {
			if !r.Enabled {
				continue
			}
			if sbRule, ok := translateSingboxRule(r, sbInboundTags, validTargets, blockedTags); ok {
				routeRules = append(routeRules, sbRule)
			}
		}
	}
	if defaultIsBlocked {
		routeRules = append(routeRules, map[string]any{
			"action": "reject",
		})
	}

	doc := map[string]any{
		"log": map[string]any{
			"level":     "info",
			"timestamp": true,
		},
		"experimental": map[string]any{
			"clash_api": map[string]any{
				"external_controller": DefaultClashAPIAddr,
			},
		},
		"inbounds":  sbInbounds,
		"outbounds": sbOutbounds,
		"route": map[string]any{
			"rules": routeRules,
			"final": finalTag,
		},
	}
	if needsLocalDNS {
		doc["dns"] = map[string]any{
			"servers": []map[string]any{
				{"type": "local", "tag": "local-dns"},
			},
		}
	}
	if len(sbEndpoints) > 0 {
		doc["endpoints"] = sbEndpoints
	}

	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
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
		vnext := firstMapSliceItem(ob.Settings, "vnext")
		if vnext == nil {
			return nil, false, false
		}
		host := mapString(vnext, "address")
		port := mapInt(vnext, "port")
		user := firstMapSliceItem(vnext, "users")
		uuid := mapString(user, "id")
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
		if flow := mapString(user, "flow"); flow != "" {
			entry["flow"] = flow
		}
		applySingboxOutboundStream(entry, ob.StreamSettings)
		return entry, false, false
	case "vmess":
		vnext := firstMapSliceItem(ob.Settings, "vnext")
		if vnext == nil {
			return nil, false, false
		}
		host := mapString(vnext, "address")
		port := mapInt(vnext, "port")
		user := firstMapSliceItem(vnext, "users")
		uuid := mapString(user, "id")
		if host == "" || port <= 0 || uuid == "" {
			return nil, false, false
		}
		sec := mapString(user, "security")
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
		srv := firstMapSliceItem(ob.Settings, "servers")
		if srv == nil {
			return nil, false, false
		}
		host := mapString(srv, "address")
		port := mapInt(srv, "port")
		pwd := mapString(srv, "password")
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
		srv := firstMapSliceItem(ob.Settings, "servers")
		if srv == nil {
			return nil, false, false
		}
		host := mapString(srv, "address")
		port := mapInt(srv, "port")
		if host == "" || port <= 0 {
			return nil, false, false
		}
		entry := map[string]any{
			"type":        "socks",
			"tag":         tag,
			"server":      host,
			"server_port": port,
		}
		if user := firstMapSliceItem(srv, "users"); user != nil {
			if uname := mapString(user, "user"); uname != "" {
				entry["username"] = uname
			}
			if pwd := mapString(user, "pass"); pwd != "" {
				entry["password"] = pwd
			}
		}
		return entry, false, false
	case "wireguard":
		secretKey := mapString(ob.Settings, "secretKey")
		addrs := mapStringSlice(ob.Settings, "address")
		peer := firstMapSliceItem(ob.Settings, "peers")
		peerPub := mapString(peer, "publicKey")
		endpoint := mapString(peer, "endpoint")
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
		if res := mapIntSlice(ob.Settings, "reserved"); len(res) == 3 {
			peerObj["reserved"] = res
		}
		ep := map[string]any{
			"type":        "wireguard",
			"tag":         tag,
			"address":     addrs,
			"private_key": secretKey,
			"peers":       []map[string]any{peerObj},
		}
		if mtu := mapInt(ob.Settings, "mtu"); mtu > 0 {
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

	var exactDomains, suffixDomains, keywordDomains []string
	for _, raw := range r.Domain {
		d := strings.TrimSpace(raw)
		if d == "" {
			continue
		}
		lower := strings.ToLower(d)
		if strings.HasPrefix(lower, "geosite:") || strings.HasPrefix(lower, "ext:") || strings.HasPrefix(lower, "regexp:") {
			continue
		}
		switch {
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
		if strings.HasPrefix(lower, "geoip:") || strings.HasPrefix(lower, "ext:") {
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

func firstMapSliceItem(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return nil
	}
	switch list := raw.(type) {
	case []map[string]any:
		if len(list) > 0 {
			return list[0]
		}
	case []any:
		if len(list) > 0 {
			if item, ok := list[0].(map[string]any); ok {
				return item
			}
		}
	}
	return nil
}

func mapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func mapInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	default:
		return 0
	}
}

func mapStringSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	switch list := m[key].(type) {
	case []string:
		return list
	case []any:
		out := make([]string, 0, len(list))
		for _, v := range list {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}

func mapIntSlice(m map[string]any, key string) []int {
	if m == nil {
		return nil
	}
	switch list := m[key].(type) {
	case []int:
		return list
	case []any:
		out := make([]int, 0, len(list))
		for _, v := range list {
			switch n := v.(type) {
			case float64:
				out = append(out, int(n))
			case int:
				out = append(out, n)
			}
		}
		return out
	default:
		return nil
	}
}

func buildSingboxTLSForProto(tls *protocol.TLSSettings, proto string) map[string]any {
	sni := "bing.com"
	alpn := []string{"h2", "http/1.1"}
	if strings.EqualFold(proto, "hysteria2") || strings.EqualFold(proto, "tuic") {
		alpn = []string{"h3"}
	}
	var certFile, keyFile, certPEM, keyPEM string
	if tls != nil {
		if strings.TrimSpace(tls.ServerName) != "" {
			sni = strings.TrimSpace(tls.ServerName)
		}
		if len(tls.ALPN) > 0 {
			alpn = tls.ALPN
		}
		certFile = strings.TrimSpace(tls.CertFile)
		keyFile = strings.TrimSpace(tls.KeyFile)
		certPEM = strings.TrimSpace(tls.CertPEM)
		keyPEM = strings.TrimSpace(tls.KeyPEM)
	}
	out := map[string]any{
		"enabled": true,
		"alpn":    alpn,
	}
	if certPEM != "" && keyPEM != "" {
		out["certificate"] = strings.Split(certPEM, "\n")
		out["key"] = strings.Split(keyPEM, "\n")
	} else {
		if certFile == "" || keyFile == "" {
			certFile, keyFile = SelfSignedPaths(sni)
		}
		out["certificate_path"] = certFile
		out["key_path"] = keyFile
	}
	if sni != "" {
		out["server_name"] = sni
	}
	if tls != nil {
		if v := strings.TrimSpace(tls.MinVersion); v != "" {
			out["min_version"] = v
		}
		if v := strings.TrimSpace(tls.MaxVersion); v != "" {
			out["max_version"] = v
		}
	}
	return out
}

func buildSingboxInboundSecurity(stream protocol.StreamSettings, proto string) map[string]any {
	sec := strings.ToLower(strings.TrimSpace(stream.Security))
	switch sec {
	case "tls":
		return buildSingboxTLSForProto(stream.TLSSettings, proto)
	case "reality":
		r := stream.RealitySettings
		if r == nil {
			return nil
		}
		serverName := ""
		if len(r.ServerNames) > 0 {
			serverName = strings.TrimSpace(r.ServerNames[0])
		}
		destHost := serverName
		destPort := 443
		if dest := strings.TrimSpace(r.Dest); dest != "" {
			if h, pStr, err := net.SplitHostPort(dest); err == nil {
				destHost = h
				if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
					destPort = p
				}
			} else {
				destHost = dest
			}
		}
		if destHost == "" {
			destHost = "www.microsoft.com"
		}
		if serverName == "" {
			serverName = destHost
		}
		shortIDs := make([]string, 0, len(r.ShortIds))
		for _, sid := range r.ShortIds {
			if s := strings.TrimSpace(sid); s != "" {
				shortIDs = append(shortIDs, s)
			}
		}
		if len(shortIDs) == 0 {
			shortIDs = []string{""}
		}
		realityObj := map[string]any{
			"enabled": true,
			"handshake": map[string]any{
				"server":      destHost,
				"server_port": destPort,
			},
			"private_key": strings.TrimSpace(r.PrivateKey),
			"short_id":    shortIDs,
		}
		if r.MaxTimeDiff > 0 {
			realityObj["max_time_difference"] = fmt.Sprintf("%dms", r.MaxTimeDiff)
		}
		return map[string]any{
			"enabled":     true,
			"server_name": serverName,
			"reality":     realityObj,
		}
	default:
		return nil
	}
}

func applySingboxRawPatch(dst, patch map[string]any) {
	if len(patch) == 0 {
		return
	}
	for k, v := range patch {
		if srcChild, ok := v.(map[string]any); ok {
			if dstChild, ok := dst[k].(map[string]any); ok {
				applySingboxRawPatch(dstChild, srcChild)
				continue
			}
		}
		dst[k] = v
	}
}

func buildSingboxInboundTransport(stream protocol.StreamSettings) map[string]any {
	netType := strings.ToLower(strings.TrimSpace(stream.Network))
	switch netType {
	case "ws":
		path := "/"
		var headers map[string]any
		if stream.WSSettings != nil {
			if strings.TrimSpace(stream.WSSettings.Path) != "" {
				path = strings.TrimSpace(stream.WSSettings.Path)
			}
			if len(stream.WSSettings.Headers) > 0 || strings.TrimSpace(stream.WSSettings.Host) != "" {
				headers = make(map[string]any)
				for k, v := range stream.WSSettings.Headers {
					headers[k] = v
				}
				if strings.TrimSpace(stream.WSSettings.Host) != "" {
					headers["Host"] = strings.TrimSpace(stream.WSSettings.Host)
				}
			}
		}
		t := map[string]any{"type": "ws", "path": path}
		if len(headers) > 0 {
			t["headers"] = headers
		}
		return t
	case "grpc":
		svc := "grpc"
		if stream.GRPCSettings != nil && strings.TrimSpace(stream.GRPCSettings.ServiceName) != "" {
			svc = strings.TrimSpace(stream.GRPCSettings.ServiceName)
		}
		return map[string]any{
			"type":         "grpc",
			"service_name": svc,
		}
	case "httpupgrade":
		path := "/"
		host := ""
		if stream.HTTPUpgradeSettings != nil {
			if strings.TrimSpace(stream.HTTPUpgradeSettings.Path) != "" {
				path = strings.TrimSpace(stream.HTTPUpgradeSettings.Path)
			}
			host = strings.TrimSpace(stream.HTTPUpgradeSettings.Host)
		}
		t := map[string]any{
			"type": "httpupgrade",
			"path": path,
		}
		if host != "" {
			t["host"] = host
		}
		return t
	default:
		return nil
	}
}

// BuildClientShareLink formats a standard hysteria2://, tuic:// or anytls:// share URI.
func BuildClientShareLink(ib protocol.InboundSpec, client protocol.ClientSpec, publicHost string) string {
	host := strings.TrimSpace(ib.ShareHost)
	if host == "" {
		host = strings.TrimSpace(publicHost)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	port := ib.SharePort
	if port <= 0 {
		port = ib.Port
	}
	hostPort := net.JoinHostPort(host, strconv.Itoa(port))
	remark := strings.TrimSpace(ib.Remark)
	if client.Email != "" && client.Email != remark {
		if remark == "" {
			remark = client.Email
		} else {
			remark = remark + "-" + client.Email
		}
	}
	if remark == "" {
		remark = ib.Tag
	}

	sni := host
	allowInsecure := false
	alpn := []string{"h3"}
	if tls := ib.StreamSettings.TLSSettings; tls != nil {
		if strings.TrimSpace(tls.ServerName) != "" {
			sni = strings.TrimSpace(tls.ServerName)
		}
		allowInsecure = tls.AllowInsecure
		if len(tls.ALPN) > 0 {
			alpn = tls.ALPN
		}
	}

	switch strings.ToLower(strings.TrimSpace(ib.Protocol)) {
	case "hysteria2":
		q := url.Values{}
		if sni != "" {
			q.Set("sni", sni)
		}
		if allowInsecure {
			q.Set("insecure", "1")
		} else {
			q.Set("insecure", "0")
		}
		if hy2 := ib.Hysteria2Settings; hy2 != nil {
			if strings.EqualFold(hy2.ObfsType, "salamander") && strings.TrimSpace(hy2.ObfsPassword) != "" {
				q.Set("obfs", "salamander")
				q.Set("obfs-password", hy2.ObfsPassword)
			}
			if mport := strings.TrimSpace(hy2.PortHopping); mport != "" {
				q.Set("mport", mport)
			}
		}
		u := url.URL{
			Scheme:   "hysteria2",
			User:     url.User(client.Password),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case "tuic":
		cc := "bbr"
		if t := ib.TuicSettings; t != nil && strings.TrimSpace(t.CongestionControl) != "" {
			cc = strings.ToLower(strings.TrimSpace(t.CongestionControl))
		}
		q := url.Values{}
		q.Set("congestion_control", cc)
		q.Set("alpn", strings.Join(alpn, ","))
		if sni != "" {
			q.Set("sni", sni)
		}
		if allowInsecure {
			q.Set("allow_insecure", "1")
		} else {
			q.Set("allow_insecure", "0")
		}
		u := url.URL{
			Scheme:   "tuic",
			User:     url.UserPassword(client.UUID, client.Password),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case "anytls":
		q := url.Values{}
		if sni != "" {
			q.Set("sni", sni)
		}
		if allowInsecure {
			q.Set("insecure", "1")
		} else {
			q.Set("insecure", "0")
		}
		u := url.URL{
			Scheme:   "anytls",
			User:     url.User(client.Password),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case "naive":
		scheme := "naive+https"
		if strings.EqualFold(mapString(ib.ProtocolSettings, "network"), "udp") {
			scheme = "naive+quic"
		}
		u := url.URL{
			Scheme:   scheme,
			User:     url.UserPassword(client.Email, client.Password),
			Host:     hostPort,
			Fragment: remark,
		}
		return u.String()

	case "snell":
		psk := mapString(ib.ProtocolSettings, "psk")
		if psk == "" {
			psk = client.Password
		}
		ver := mapInt(ib.ProtocolSettings, "version")
		if ver != 5 && ver != 6 {
			ver = 5
		}
		q := url.Values{}
		q.Set("version", strconv.Itoa(ver))
		if ver == 5 {
			if obfs := mapString(ib.ProtocolSettings, "obfsMode"); obfs != "" && obfs != "none" {
				q.Set("obfs", obfs)
			}
		} else if mode := mapString(ib.ProtocolSettings, "v6Mode"); mode != "" && mode != "default" {
			q.Set("mode", mode)
		}
		u := url.URL{
			Scheme:   "snell",
			User:     url.User(psk),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case "shadowtls":
		q := url.Values{}
		if hs := mapString(ib.ProtocolSettings, "handshakeServer"); hs != "" {
			q.Set("sni", hs)
		}
		if ver := mapInt(ib.ProtocolSettings, "version"); ver > 0 {
			q.Set("version", strconv.Itoa(ver))
		}
		u := url.URL{
			Scheme:   "shadowtls",
			User:     url.User(client.Password),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()
	default:
		return ""
	}
}

func mapBool(m map[string]any, key string, fallback bool) bool {
	if m == nil {
		return fallback
	}
	v, ok := m[key]
	if !ok || v == nil {
		return fallback
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return fallback
}

func splitCSVMapString(m map[string]any, key string) []string {
	raw := mapString(m, key)
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseCSVInts(raw string) []int {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []int
	for _, part := range strings.Split(raw, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}
