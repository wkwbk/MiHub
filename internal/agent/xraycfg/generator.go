package xraycfg

import (
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

// DefaultSniffingDestOverride matches 3x-ui defaults.
var DefaultSniffingDestOverride = []string{"http", "tls", "quic", "fakedns"}

// GenerateUUIDv4 generates a random RFC 4122 v4 UUID using crypto/rand.
func GenerateUUIDv4() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// GenerateRealityKeyPair generates an X25519 keypair in Xray's raw URL-safe base64 format.
func GenerateRealityKeyPair() (privateKey string, publicKey string, err error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	privateKey = base64.RawURLEncoding.EncodeToString(priv.Bytes())
	publicKey = base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
	return privateKey, publicKey, nil
}

// GenerateWireguardKeyPair generates a Curve25519 keypair in WireGuard's standard base64 format.
func GenerateWireguardKeyPair() (privateKey string, publicKey string, err error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	privateKey = base64.StdEncoding.EncodeToString(priv.Bytes())
	publicKey = base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())
	return privateKey, publicKey, nil
}

// GenerateVLESSEncryptionKeyPair generates a server decryption / client encryption pair matching
// `xray vlessenc` (mlkem768x25519plus.native.600s.<serverKey> / mlkem768x25519plus.native.0rtt.<clientKey>).
// auth supports "x25519" (default, compact share links) and "mlkem768" (post-quantum authentication).
func GenerateVLESSEncryptionKeyPair(auth string) (decryption string, encryption string, resolvedAuth string, err error) {
	mode := strings.ToLower(strings.TrimSpace(auth))
	switch mode {
	case "", "x25519":
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return "", "", "", err
		}
		// Match Xray-core's genCurve25519 clamping so the encoded private key matches canonical form.
		raw[0] &= 248
		raw[31] &= 127
		raw[31] |= 64
		priv, err := ecdh.X25519().NewPrivateKey(raw)
		if err != nil {
			return "", "", "", err
		}
		serverKey := base64.RawURLEncoding.EncodeToString(raw)
		clientKey := base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
		return "mlkem768x25519plus.native.600s." + serverKey,
			"mlkem768x25519plus.native.0rtt." + clientKey,
			"x25519", nil

	case "mlkem768":
		var seed [mlkem.SeedSize]byte
		if _, err := rand.Read(seed[:]); err != nil {
			return "", "", "", err
		}
		dk, err := mlkem.NewDecapsulationKey768(seed[:])
		if err != nil {
			return "", "", "", err
		}
		serverKey := base64.RawURLEncoding.EncodeToString(seed[:])
		clientKey := base64.RawURLEncoding.EncodeToString(dk.EncapsulationKey().Bytes())
		return "mlkem768x25519plus.native.600s." + serverKey,
			"mlkem768x25519plus.native.0rtt." + clientKey,
			"mlkem768", nil

	default:
		return "", "", "", fmt.Errorf("unsupported vless encryption auth %q (use x25519 or mlkem768)", auth)
	}
}

// DeriveWireguardPublicKey computes the standard base64 public key for a WireGuard private key.
func DeriveWireguardPublicKey(privateKey string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privateKey))
	if err != nil {
		return "", fmt.Errorf("invalid wireguard privateKey: %w", err)
	}
	priv, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", fmt.Errorf("invalid wireguard privateKey: %w", err)
	}
	return base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()), nil
}

// IsClientlessProtocol reports whether an inbound protocol operates without per-user Clients entries.
func IsClientlessProtocol(proto string) bool {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "wireguard", "mixed", "http", "dokodemo-door", "direct", "tailscale":
		return true
	default:
		return false
	}
}

// GenerateShortID generates an 8-char hex shortId for Xray REALITY.
func GenerateShortID() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// GenerateSSPassword generates a random base64 password sized for SS2022 or standard SS methods.
func GenerateSSPassword(method string) (string, error) {
	size := 16
	if strings.Contains(strings.ToLower(method), "256") || strings.Contains(strings.ToLower(method), "chacha20") {
		size = 32
	}
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// IsSS2022Method returns true when method is a Shadowsocks 2022 AEAD cipher.
func IsSS2022Method(method string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(method)), "2022-blake3-")
}

// NormalizeOutboundIPStrategy validates and canonicalizes an outbound IP preference string.
// Returns "" for automatic / dual-stack default, or one of ipv4_only, ipv6_only, prefer_ipv4, prefer_ipv6.
func NormalizeOutboundIPStrategy(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "auto":
		return "", nil
	case "ipv4_only", "ipv6_only", "prefer_ipv4", "prefer_ipv6":
		return s, nil
	default:
		return "", fmt.Errorf("unsupported domainStrategy %q (use auto, ipv4_only, ipv6_only, prefer_ipv4, prefer_ipv6)", raw)
	}
}

func xrayFreedomDomainStrategy(strategy string) string {
	switch strings.ToLower(strings.TrimSpace(strategy)) {
	case "ipv4_only":
		return "UseIPv4"
	case "ipv6_only":
		return "UseIPv6"
	case "prefer_ipv4":
		return "UseIPv4v6"
	case "prefer_ipv6":
		return "UseIPv6v4"
	default:
		return ""
	}
}

// IsClientActive checks whether a client is enabled and not expired at nowMs.
func IsClientActive(c protocol.ClientSpec, nowMs int64) bool {
	if !c.Enable {
		return false
	}
	if c.ExpiryTime > 0 && c.ExpiryTime <= nowMs {
		return false
	}
	return true
}

// ActiveClients returns all enabled, non-expired clients for an inbound.
func ActiveClients(ib protocol.InboundSpec, nowMs int64) []protocol.ClientSpec {
	out := make([]protocol.ClientSpec, 0, len(ib.Clients))
	for _, c := range ib.Clients {
		if IsClientActive(c, nowMs) {
			out = append(out, c)
		}
	}
	return out
}

// BuildClientShareLink generates a client URI for a specific client inside an inbound.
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

	remark := strings.TrimSpace(client.Email)
	if remark == "" {
		remark = strings.TrimSpace(ib.Remark)
	}
	if remark == "" {
		remark = ib.Tag
	}

	proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
	netType := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Network))
	if netType == "" {
		netType = "tcp"
	}
	sec := strings.ToLower(strings.TrimSpace(ib.StreamSettings.Security))
	if sec == "" {
		sec = "none"
	}

	switch proto {
	case "vless":
		q := url.Values{}
		q.Set("type", netType)
		enc := strings.TrimSpace(ib.Encryption)
		if enc == "" {
			enc = "none"
		}
		q.Set("encryption", enc)
		appendTransportQuery(q, netType, ib.StreamSettings)
		appendSecurityQuery(q, sec, ib.StreamSettings)
		if client.Flow != "" && netType == "tcp" && (sec == "reality" || sec == "tls") {
			q.Set("flow", client.Flow)
		}
		return fmt.Sprintf("vless://%s@%s?%s#%s",
			client.UUID, hostPort, q.Encode(), url.PathEscape(remark))

	case "trojan":
		q := url.Values{}
		q.Set("type", netType)
		appendTransportQuery(q, netType, ib.StreamSettings)
		appendSecurityQuery(q, sec, ib.StreamSettings)
		return fmt.Sprintf("trojan://%s@%s?%s#%s",
			url.PathEscape(client.Password), hostPort, q.Encode(), url.PathEscape(remark))

	case "hysteria":
		sni := host
		allowInsecure := false
		if tls := ib.StreamSettings.TLSSettings; tls != nil {
			if strings.TrimSpace(tls.ServerName) != "" {
				sni = strings.TrimSpace(tls.ServerName)
			}
			allowInsecure = tls.AllowInsecure
		}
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

	case "vmess":
		payload := map[string]any{
			"v":    "2",
			"ps":   remark,
			"add":  host,
			"port": strconv.Itoa(port),
			"id":   client.UUID,
			"aid":  "0",
			"scy":  "auto",
			"net":  netType,
			"type": "none",
			"host": "",
			"path": "",
			"tls":  "",
		}
		switch netType {
		case "ws":
			if ib.StreamSettings.WSSettings != nil {
				payload["path"] = ib.StreamSettings.WSSettings.Path
				payload["host"] = ib.StreamSettings.WSSettings.Host
			}
		case "grpc":
			if ib.StreamSettings.GRPCSettings != nil {
				payload["path"] = ib.StreamSettings.GRPCSettings.ServiceName
				if ib.StreamSettings.GRPCSettings.MultiMode {
					payload["type"] = "multi"
				} else {
					payload["type"] = "gun"
				}
			}
		case "xhttp":
			if ib.StreamSettings.XHTTPSettings != nil {
				payload["path"] = ib.StreamSettings.XHTTPSettings.Path
				payload["host"] = ib.StreamSettings.XHTTPSettings.Host
				if ib.StreamSettings.XHTTPSettings.Mode != "" {
					payload["type"] = ib.StreamSettings.XHTTPSettings.Mode
				}
			}
		case "httpupgrade":
			if ib.StreamSettings.HTTPUpgradeSettings != nil {
				payload["path"] = ib.StreamSettings.HTTPUpgradeSettings.Path
				payload["host"] = ib.StreamSettings.HTTPUpgradeSettings.Host
			}
		}
		if sec == "tls" {
			payload["tls"] = "tls"
			if ib.StreamSettings.TLSSettings != nil {
				if ib.StreamSettings.TLSSettings.ServerName != "" {
					payload["sni"] = ib.StreamSettings.TLSSettings.ServerName
				}
				if len(ib.StreamSettings.TLSSettings.ALPN) > 0 {
					payload["alpn"] = strings.Join(ib.StreamSettings.TLSSettings.ALPN, ",")
				}
			}
		} else if sec == "reality" {
			payload["tls"] = "reality"
			if ib.StreamSettings.RealitySettings != nil && len(ib.StreamSettings.RealitySettings.ServerNames) > 0 {
				payload["sni"] = ib.StreamSettings.RealitySettings.ServerNames[0]
			}
		}
		raw, _ := json.Marshal(payload)
		return "vmess://" + base64.StdEncoding.EncodeToString(raw)

	case "shadowsocks":
		method := strings.TrimSpace(ib.Method)
		if method == "" {
			method = "2022-blake3-aes-128-gcm"
		}
		credPass := strings.TrimSpace(client.Password)
		if IsSS2022Method(method) && strings.TrimSpace(ib.Password) != "" && credPass != "" {
			credPass = strings.TrimSpace(ib.Password) + ":" + credPass
		} else if credPass == "" {
			credPass = strings.TrimSpace(ib.Password)
		}
		userInfo := base64.RawURLEncoding.EncodeToString([]byte(method + ":" + credPass))
		return fmt.Sprintf("ss://%s@%s#%s", userInfo, hostPort, url.PathEscape(remark))

	default:
		return ""
	}
}

func appendTransportQuery(q url.Values, netType string, stream protocol.StreamSettings) {
	switch netType {
	case "kcp":
		if stream.KCPSettings != nil {
			if stream.KCPSettings.HeaderType != "" {
				q.Set("headerType", stream.KCPSettings.HeaderType)
			} else {
				q.Set("headerType", "none")
			}
			if stream.KCPSettings.Seed != "" {
				q.Set("seed", stream.KCPSettings.Seed)
			}
		} else {
			q.Set("headerType", "none")
		}
	case "ws":
		if stream.WSSettings != nil {
			if stream.WSSettings.Path != "" {
				q.Set("path", stream.WSSettings.Path)
			}
			if stream.WSSettings.Host != "" {
				q.Set("host", stream.WSSettings.Host)
			}
		}
	case "grpc":
		if stream.GRPCSettings != nil {
			if stream.GRPCSettings.ServiceName != "" {
				q.Set("serviceName", stream.GRPCSettings.ServiceName)
			}
			if stream.GRPCSettings.Authority != "" {
				q.Set("authority", stream.GRPCSettings.Authority)
			}
			if stream.GRPCSettings.MultiMode {
				q.Set("mode", "multi")
			} else {
				q.Set("mode", "gun")
			}
		}
	case "xhttp":
		if stream.XHTTPSettings != nil {
			if stream.XHTTPSettings.Path != "" {
				q.Set("path", stream.XHTTPSettings.Path)
			}
			if stream.XHTTPSettings.Host != "" {
				q.Set("host", stream.XHTTPSettings.Host)
			}
			if stream.XHTTPSettings.Mode != "" {
				q.Set("mode", stream.XHTTPSettings.Mode)
			}
		}
	case "httpupgrade":
		if stream.HTTPUpgradeSettings != nil {
			if stream.HTTPUpgradeSettings.Path != "" {
				q.Set("path", stream.HTTPUpgradeSettings.Path)
			}
			if stream.HTTPUpgradeSettings.Host != "" {
				q.Set("host", stream.HTTPUpgradeSettings.Host)
			}
		}
	case "xdrive":
		if stream.XDriveSettings != nil {
			x := stream.XDriveSettings
			if svc := strings.TrimSpace(x.Service); svc != "" {
				q.Set("service", svc)
			}
			if folder := strings.TrimSpace(x.RemoteFolder); folder != "" {
				q.Set("path", folder)
			}
			if len(x.Secrets) > 0 {
				q.Set("secrets", strings.Join(x.Secrets, ","))
			}
			if extraJSON := buildXDriveShareExtraJSON(x); extraJSON != "" {
				q.Set("extra", extraJSON)
			}
		}
	}
}

func buildXDriveShareExtraJSON(x *protocol.XDriveSettings) string {
	if x == nil {
		return ""
	}
	merged := make(map[string]any)
	if raw := strings.TrimSpace(x.Extra); raw != "" {
		_ = json.Unmarshal([]byte(raw), &merged)
	}
	if x.Service == "s3" && x.S3 != nil && merged["s3"] == nil {
		s3Obj := map[string]any{}
		if v := strings.TrimSpace(x.S3.Endpoint); v != "" {
			s3Obj["endpoint"] = v
		}
		if v := strings.TrimSpace(x.S3.Region); v != "" {
			s3Obj["region"] = v
		}
		if v := strings.TrimSpace(x.S3.Bucket); v != "" {
			s3Obj["bucket"] = v
		}
		if x.S3.PathStyle != nil {
			s3Obj["pathStyle"] = *x.S3.PathStyle
		}
		if len(s3Obj) > 0 {
			merged["s3"] = s3Obj
		}
	}
	if len(merged) == 0 {
		return ""
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return ""
	}
	return string(b)
}

func appendSecurityQuery(q url.Values, sec string, stream protocol.StreamSettings) {
	q.Set("security", sec)
	switch sec {
	case "tls":
		if stream.TLSSettings != nil {
			if stream.TLSSettings.ServerName != "" {
				q.Set("sni", stream.TLSSettings.ServerName)
			}
			if len(stream.TLSSettings.ALPN) > 0 {
				q.Set("alpn", strings.Join(stream.TLSSettings.ALPN, ","))
			}
			if strings.TrimSpace(stream.TLSSettings.Fingerprint) != "" {
				q.Set("fp", strings.TrimSpace(stream.TLSSettings.Fingerprint))
			}
			if strings.TrimSpace(stream.TLSSettings.ECHConfigList) != "" {
				q.Set("ech", strings.TrimSpace(stream.TLSSettings.ECHConfigList))
			}
		}
	case "reality":
		if stream.RealitySettings != nil {
			r := stream.RealitySettings
			if r.PublicKey != "" {
				q.Set("pbk", r.PublicKey)
			}
			fp := r.Fingerprint
			if fp == "" {
				fp = "chrome"
			}
			q.Set("fp", fp)
			if len(r.ServerNames) > 0 && r.ServerNames[0] != "" {
				q.Set("sni", r.ServerNames[0])
			}
			if len(r.ShortIds) > 0 && r.ShortIds[0] != "" {
				q.Set("sid", r.ShortIds[0])
			}
			if r.SpiderX != "" {
				q.Set("spx", r.SpiderX)
			}
			if strings.TrimSpace(r.MLDSA65Verify) != "" {
				q.Set("pqv", strings.TrimSpace(r.MLDSA65Verify))
			}
		}
	}
}

// BuildStandaloneShareLink generates a convenience URI for clientless inbounds (mixed/http/wireguard).
func BuildStandaloneShareLink(ib protocol.InboundSpec, publicHost string) string {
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
	if remark == "" {
		remark = ib.Tag
	}
	switch strings.ToLower(strings.TrimSpace(ib.Protocol)) {
	case "mixed":
		if ib.MixedSettings != nil && ib.MixedSettings.Auth == "password" && len(ib.MixedSettings.Accounts) > 0 {
			acc := ib.MixedSettings.Accounts[0]
			cred := base64.StdEncoding.EncodeToString([]byte(acc.User + ":" + acc.Pass))
			return fmt.Sprintf("socks://%s@%s#%s", cred, hostPort, url.PathEscape(remark))
		}
		return fmt.Sprintf("socks://%s#%s", hostPort, url.PathEscape(remark))
	case "http":
		if ib.HTTPSettings != nil && len(ib.HTTPSettings.Accounts) > 0 {
			acc := ib.HTTPSettings.Accounts[0]
			return fmt.Sprintf("http://%s:%s@%s#%s", url.QueryEscape(acc.User), url.QueryEscape(acc.Pass), hostPort, url.PathEscape(remark))
		}
		return fmt.Sprintf("http://%s#%s", hostPort, url.PathEscape(remark))
	case "wireguard":
		if ib.WireguardSettings != nil && len(ib.WireguardSettings.Peers) > 0 {
			peer := ib.WireguardSettings.Peers[0]
			if strings.TrimSpace(peer.PrivateKey) != "" && strings.TrimSpace(ib.WireguardSettings.PublicKey) != "" {
				q := url.Values{}
				q.Set("publickey", ib.WireguardSettings.PublicKey)
				if len(peer.AllowedIPs) > 0 {
					q.Set("address", strings.Join(peer.AllowedIPs, ","))
				}
				if ib.WireguardSettings.MTU > 0 {
					q.Set("mtu", strconv.Itoa(ib.WireguardSettings.MTU))
				}
				return fmt.Sprintf("wireguard://%s@%s?%s#%s",
					url.PathEscape(peer.PrivateKey), hostPort, q.Encode(), url.PathEscape(remark))
			}
		}
	}
	return ""
}

// RenderXrayConfig produces a complete Xray-core JSON configuration using the current time.
func RenderXrayConfig(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
) (string, error) {
	return RenderXrayConfigFull(inbounds, outbounds, rules, nil, nil, time.Now().UnixMilli())
}

// RenderXrayConfigAt produces a complete Xray-core JSON configuration evaluated at nowMs,
// automatically filtering disabled/expired clients and injecting stats, policy, and local API inbound.
func RenderXrayConfigAt(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
	nowMs int64,
) (string, error) {
	return RenderXrayConfigFull(inbounds, outbounds, rules, nil, nil, nowMs)
}

// RenderXrayConfigFull produces a complete Xray-core JSON configuration including balancers and observatory settings.
func RenderXrayConfigFull(
	inbounds []protocol.InboundSpec,
	outbounds []protocol.OutboundSpec,
	rules []protocol.RoutingRuleSpec,
	balancers []protocol.BalancerSpec,
	observatory *protocol.ObservatoryConfig,
	nowMs int64,
) (string, error) {
	// Always include local dokodemo-door API inbound on 127.0.0.1:10085 for stats/handler gRPC
	renderedInbounds := make([]map[string]any, 0, len(inbounds)+1)
	renderedInbounds = append(renderedInbounds, map[string]any{
		"tag":      "api",
		"listen":   "127.0.0.1",
		"port":     10085,
		"protocol": "dokodemo-door",
		"settings": map[string]any{
			"address": "127.0.0.1",
		},
	})

	for _, ib := range inbounds {
		if !ib.Enabled {
			continue
		}
		if ib.ExpiryTime > 0 && ib.ExpiryTime <= nowMs {
			continue
		}
		if ib.TotalGB > 0 && (ib.Up+ib.Down) >= ib.TotalGB {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
		core := strings.ToLower(strings.TrimSpace(ib.Core))
		if core != "" && core != "xray" && core != "xray-core" {
			continue
		}
		if core == "" && (proto == "hysteria2" || proto == "tuic" || proto == "anytls" || proto == "naive" || proto == "shadowtls" || proto == "snell" || proto == "direct" || proto == "tailscale") {
			continue
		}
		clientless := IsClientlessProtocol(proto)
		active := ActiveClients(ib, nowMs)
		if !clientless && len(active) == 0 {
			continue
		}

		listen := ib.Listen
		if listen == "" {
			listen = "0.0.0.0"
		}
		settings := buildInboundSettings(proto, ib, active)
		if settings == nil {
			continue
		}

		tag := strings.TrimSpace(ib.Tag)
		if tag == "" {
			tag = fmt.Sprintf("%s-%d", proto, ib.Port)
		}
		entry := map[string]any{
			"tag":      tag,
			"listen":   listen,
			"port":     ib.Port,
			"protocol": proto,
			"settings": settings,
		}

		if proto != "shadowsocks" && !clientless {
			entry["streamSettings"] = buildStreamSettingsForInbound(ib)
		} else if ib.StreamSettings.Sockopt != nil && ib.StreamSettings.Sockopt.Enabled {
			entry["streamSettings"] = map[string]any{
				"sockopt": buildSockoptMap(ib.StreamSettings.Sockopt),
			}
		}

		sniffingDest := ib.Sniffing.DestOverride
		if len(sniffingDest) == 0 {
			sniffingDest = DefaultSniffingDestOverride
		}
		sniffCfg := map[string]any{
			"enabled":      ib.Sniffing.Enabled,
			"destOverride": sniffingDest,
		}
		if ib.Sniffing.MetadataOnly {
			sniffCfg["metadataOnly"] = true
		}
		if ib.Sniffing.RouteOnly {
			sniffCfg["routeOnly"] = true
		}
		if len(ib.Sniffing.DomainsExcluded) > 0 {
			sniffCfg["domainsExcluded"] = ib.Sniffing.DomainsExcluded
		}
		entry["sniffing"] = sniffCfg

		renderedInbounds = append(renderedInbounds, entry)
	}

	// Merge outbounds: ensure direct (freedom) & blocked (blackhole) exist,
	// and place explicit IsDefault outbound (or freedom) first so Xray uses it as default.
	mergedOutbounds := make([]protocol.OutboundSpec, 0, len(outbounds)+2)
	hasDirect := false
	hasBlocked := false
	for _, ob := range outbounds {
		if ob.Tag == "direct" || strings.EqualFold(ob.Protocol, "freedom") {
			hasDirect = true
		}
		if ob.Tag == "blocked" || strings.EqualFold(ob.Protocol, "blackhole") {
			hasBlocked = true
		}
		mergedOutbounds = append(mergedOutbounds, ob)
	}
	if !hasDirect {
		mergedOutbounds = append(mergedOutbounds, protocol.OutboundSpec{
			ID:       "ob-direct",
			Tag:      "direct",
			Remark:   "Direct Freedom",
			Protocol: "freedom",
		})
	}
	if !hasBlocked {
		mergedOutbounds = append(mergedOutbounds, protocol.OutboundSpec{
			ID:       "ob-blocked",
			Tag:      "blocked",
			Remark:   "Blackhole",
			Protocol: "blackhole",
		})
	}

	// Determine primary index (IsDefault takes priority; otherwise first freedom outbound)
	primaryIdx := -1
	for i, ob := range mergedOutbounds {
		if ob.IsDefault {
			primaryIdx = i
			break
		}
	}
	if primaryIdx < 0 {
		for i, ob := range mergedOutbounds {
			if strings.EqualFold(ob.Protocol, "freedom") {
				primaryIdx = i
				break
			}
		}
	}
	if primaryIdx > 0 {
		primary := mergedOutbounds[primaryIdx]
		mergedOutbounds = append(
			[]protocol.OutboundSpec{primary},
			append(mergedOutbounds[:primaryIdx], mergedOutbounds[primaryIdx+1:]...)...,
		)
	}

	renderedOutbounds := make([]map[string]any, 0, len(mergedOutbounds))
	for _, ob := range mergedOutbounds {
		entry := map[string]any{
			"tag":      ob.Tag,
			"protocol": ob.Protocol,
		}
		var settingsCopy map[string]any
		if len(ob.Settings) > 0 {
			settingsCopy = make(map[string]any, len(ob.Settings)+1)
			for k, v := range ob.Settings {
				settingsCopy[k] = v
			}
		}
		if strings.EqualFold(ob.Protocol, "freedom") {
			if ds := xrayFreedomDomainStrategy(ob.DomainStrategy); ds != "" {
				if settingsCopy == nil {
					settingsCopy = make(map[string]any, 1)
				}
				settingsCopy["domainStrategy"] = ds
			}
		}
		if len(settingsCopy) > 0 {
			entry["settings"] = settingsCopy
		}
		if ob.StreamSettings != nil {
			entry["streamSettings"] = BuildOutboundStreamSettings(ob.StreamSettings)
		}
		renderedOutbounds = append(renderedOutbounds, entry)
	}

	validBalancerTags := make(map[string]bool)
	renderedBalancers := make([]map[string]any, 0, len(balancers))
	var balancerSelectors []string
	selectorSeen := make(map[string]bool)
	hasLeastPing := false
	hasLeastLoad := false
	for _, b := range balancers {
		if !b.Enabled || strings.TrimSpace(b.Tag) == "" || len(b.Selector) == 0 {
			continue
		}
		strategy := strings.TrimSpace(b.Strategy)
		if strategy == "" {
			strategy = "random"
		}
		if strategy == "leastPing" {
			hasLeastPing = true
		} else if strategy == "leastLoad" {
			hasLeastLoad = true
		}
		validBalancerTags[b.Tag] = true
		item := map[string]any{
			"tag":      b.Tag,
			"selector": b.Selector,
			"strategy": map[string]any{"type": strategy},
		}
		if fb := strings.TrimSpace(b.FallbackTag); fb != "" && fb != b.Tag {
			item["fallbackTag"] = fb
		}
		renderedBalancers = append(renderedBalancers, item)
		for _, sel := range b.Selector {
			s := strings.TrimSpace(sel)
			if s != "" && !selectorSeen[s] {
				selectorSeen[s] = true
				balancerSelectors = append(balancerSelectors, s)
			}
		}
	}

	// API routing rule must come first so 127.0.0.1:10085 routes to Xray API service
	renderedRules := make([]map[string]any, 0, len(rules)+2)
	renderedRules = append(renderedRules, map[string]any{
		"type":        "field",
		"inboundTag":  []string{"api"},
		"outboundTag": "api",
	})
	if len(rules) == 0 {
		renderedRules = append(renderedRules, map[string]any{
			"type":        "field",
			"ip":          []string{"geoip:private"},
			"outboundTag": "blocked",
		})
	} else {
		for _, r := range rules {
			if !r.Enabled {
				continue
			}
			ruleType := r.Type
			if ruleType == "" {
				ruleType = "field"
			}
			entry := map[string]any{
				"type": ruleType,
			}
			if bTag := strings.TrimSpace(r.BalancerTag); bTag != "" && validBalancerTags[bTag] {
				entry["balancerTag"] = bTag
			} else if strings.TrimSpace(r.OutboundTag) != "" {
				entry["outboundTag"] = strings.TrimSpace(r.OutboundTag)
			} else {
				continue
			}
			if len(r.Domain) > 0 {
				entry["domain"] = r.Domain
			}
			if len(r.IP) > 0 {
				entry["ip"] = r.IP
			}
			if strings.TrimSpace(r.Port) != "" {
				entry["port"] = strings.TrimSpace(r.Port)
			}
			if strings.TrimSpace(r.Network) != "" {
				entry["network"] = strings.TrimSpace(r.Network)
			}
			if len(r.InboundTag) > 0 {
				entry["inboundTag"] = r.InboundTag
			}
			if len(r.Protocol) > 0 {
				entry["protocol"] = r.Protocol
			}
			renderedRules = append(renderedRules, entry)
		}
	}

	routingCfg := map[string]any{
		"domainStrategy": "AsIs",
		"rules":          renderedRules,
	}
	if len(renderedBalancers) > 0 {
		routingCfg["balancers"] = renderedBalancers
	}

	cfg := map[string]any{
		"log": map[string]any{
			"loglevel": "warning",
		},
		"stats": map[string]any{},
		"api": map[string]any{
			"tag":      "api",
			"services": []string{"HandlerService", "StatsService"},
		},
		"policy": map[string]any{
			"levels": map[string]any{
				"0": map[string]any{
					"statsUserUplink":   true,
					"statsUserDownlink": true,
					"statsUserOnline":   true,
				},
			},
			"system": map[string]any{
				"statsInboundUplink":    true,
				"statsInboundDownlink":  true,
				"statsOutboundUplink":   true,
				"statsOutboundDownlink": true,
			},
		},
		"inbounds":  renderedInbounds,
		"outbounds": renderedOutbounds,
		"routing":   routingCfg,
	}

	subjects := balancerSelectors
	if observatory != nil && len(observatory.SubjectSelector) > 0 {
		subjects = observatory.SubjectSelector
	}
	probeURL := "https://www.gstatic.com/generate_204"
	probeInterval := "1m"
	enableConcurrency := false
	if observatory != nil {
		if strings.TrimSpace(observatory.ProbeURL) != "" {
			probeURL = strings.TrimSpace(observatory.ProbeURL)
		}
		if strings.TrimSpace(observatory.ProbeInterval) != "" {
			probeInterval = strings.TrimSpace(observatory.ProbeInterval)
		}
		enableConcurrency = observatory.EnableConcurrency
	}
	if hasLeastLoad && len(subjects) > 0 {
		cfg["burstObservatory"] = map[string]any{
			"subjectSelector": subjects,
			"pingConfig": map[string]any{
				"destination": probeURL,
				"interval":    probeInterval,
				"sampling":    3,
				"timeout":     "5s",
			},
		}
	} else if ((observatory != nil && observatory.Enabled) || hasLeastPing) && len(subjects) > 0 {
		cfg["observatory"] = map[string]any{
			"subjectSelector":   subjects,
			"probeUrl":          probeURL,
			"probeInterval":     probeInterval,
			"enableConcurrency": enableConcurrency,
		}
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func renderFallbacks(fallbacks []protocol.FallbackSpec) []map[string]any {
	if len(fallbacks) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(fallbacks))
	for _, fb := range fallbacks {
		dest := strings.TrimSpace(fb.Dest)
		if dest == "" {
			continue
		}
		item := map[string]any{"dest": dest}
		if strings.TrimSpace(fb.Name) != "" {
			item["name"] = strings.TrimSpace(fb.Name)
		}
		if strings.TrimSpace(fb.ALPN) != "" {
			item["alpn"] = strings.TrimSpace(fb.ALPN)
		}
		if strings.TrimSpace(fb.Path) != "" {
			item["path"] = strings.TrimSpace(fb.Path)
		}
		if fb.Xver > 0 {
			item["xver"] = fb.Xver
		}
		out = append(out, item)
	}
	return out
}

func buildInboundSettings(proto string, ib protocol.InboundSpec, active []protocol.ClientSpec) map[string]any {
	switch proto {
	case "vless":
		clients := make([]map[string]any, 0, len(active))
		for _, c := range active {
			item := map[string]any{
				"id":    c.UUID,
				"email": c.Email,
			}
			if c.Flow != "" && strings.ToLower(ib.StreamSettings.Network) == "tcp" {
				item["flow"] = c.Flow
			}
			clients = append(clients, item)
		}
		decryption := strings.TrimSpace(ib.Decryption)
		if decryption == "" {
			decryption = "none"
		}
		settings := map[string]any{
			"clients":    clients,
			"decryption": decryption,
		}
		if len(ib.Testseed) == 4 {
			settings["testseed"] = ib.Testseed
		}
		if fbs := renderFallbacks(ib.Fallbacks); len(fbs) > 0 {
			settings["fallbacks"] = fbs
		}
		return settings

	case "vmess":
		clients := make([]map[string]any, 0, len(active))
		for _, c := range active {
			clients = append(clients, map[string]any{
				"id":      c.UUID,
				"email":   c.Email,
				"alterId": 0,
			})
		}
		return map[string]any{
			"clients": clients,
		}

	case "trojan":
		clients := make([]map[string]any, 0, len(active))
		for _, c := range active {
			clients = append(clients, map[string]any{
				"password": c.Password,
				"email":    c.Email,
			})
		}
		settings := map[string]any{
			"clients": clients,
		}
		if fbs := renderFallbacks(ib.Fallbacks); len(fbs) > 0 {
			settings["fallbacks"] = fbs
		}
		return settings

	case "shadowsocks":
		method := strings.TrimSpace(ib.Method)
		if method == "" {
			method = "2022-blake3-aes-128-gcm"
		}
		clients := make([]map[string]any, 0, len(active))
		for _, c := range active {
			clients = append(clients, map[string]any{
				"password": c.Password,
				"email":    c.Email,
				"method":   method,
			})
		}
		ssNet := strings.TrimSpace(ib.SSNetwork)
		if ssNet == "" {
			ssNet = "tcp,udp"
		}
		settings := map[string]any{
			"method":  method,
			"network": ssNet,
			"clients": clients,
		}
		if ib.IVCheck {
			settings["ivCheck"] = true
		}
		if strings.TrimSpace(ib.Password) != "" {
			settings["password"] = strings.TrimSpace(ib.Password)
		}
		return settings

	case "hysteria":
		clients := make([]map[string]any, 0, len(active))
		for _, c := range active {
			clients = append(clients, map[string]any{
				"email": c.Email,
				"auth":  c.Password,
			})
		}
		return map[string]any{
			"version": 2,
			"clients": clients,
		}

	case "masque":
		clients := make([]map[string]any, 0, len(active))
		for _, c := range active {
			clients = append(clients, map[string]any{
				"email": c.Email,
				"pass":  c.Password,
			})
		}
		addrs := splitCSVSetting(ib.ProtocolSettings, "address")
		if len(addrs) == 0 {
			addrs = []string{"10.0.0.1/24"}
		}
		settings := map[string]any{
			"clients": clients,
			"address": addrs,
		}
		if mtu := protoSettingInt(ib.ProtocolSettings, "mtu"); mtu > 0 {
			settings["mtu"] = mtu
		}
		return settings

	case "wireguard":
		wg := ib.WireguardSettings
		if wg == nil {
			wg = &protocol.WireguardInboundSettings{}
		}
		peers := make([]map[string]any, 0, len(wg.Peers))
		for _, p := range wg.Peers {
			if strings.TrimSpace(p.PublicKey) == "" {
				continue
			}
			peer := map[string]any{
				"publicKey": strings.TrimSpace(p.PublicKey),
			}
			if strings.TrimSpace(p.PreSharedKey) != "" {
				peer["preSharedKey"] = strings.TrimSpace(p.PreSharedKey)
			}
			if len(p.AllowedIPs) > 0 {
				peer["allowedIPs"] = p.AllowedIPs
			}
			if p.KeepAlive > 0 {
				peer["keepAlive"] = p.KeepAlive
			}
			peers = append(peers, peer)
		}
		settings := map[string]any{
			"secretKey": strings.TrimSpace(wg.SecretKey),
			"peers":     peers,
		}
		if wg.MTU > 0 {
			settings["mtu"] = wg.MTU
		}
		if wg.NoKernelTun {
			settings["noKernelTun"] = true
		}
		return settings

	case "mixed":
		mx := ib.MixedSettings
		if mx == nil {
			mx = &protocol.MixedInboundSettings{Auth: "noauth"}
		}
		auth := strings.TrimSpace(mx.Auth)
		if auth == "" {
			auth = "noauth"
		}
		settings := map[string]any{
			"auth": auth,
			"udp":  mx.UDP,
		}
		if mx.UDP && strings.TrimSpace(mx.IP) != "" {
			settings["ip"] = strings.TrimSpace(mx.IP)
		}
		if auth == "password" && len(mx.Accounts) > 0 {
			accounts := make([]map[string]any, 0, len(mx.Accounts))
			for _, a := range mx.Accounts {
				if strings.TrimSpace(a.User) != "" {
					accounts = append(accounts, map[string]any{"user": a.User, "pass": a.Pass})
				}
			}
			settings["accounts"] = accounts
		}
		return settings

	case "http":
		ht := ib.HTTPSettings
		if ht == nil {
			ht = &protocol.HTTPInboundSettings{}
		}
		settings := map[string]any{
			"allowTransparent": ht.AllowTransparent,
		}
		if len(ht.Accounts) > 0 {
			accounts := make([]map[string]any, 0, len(ht.Accounts))
			for _, a := range ht.Accounts {
				if strings.TrimSpace(a.User) != "" {
					accounts = append(accounts, map[string]any{"user": a.User, "pass": a.Pass})
				}
			}
			if len(accounts) > 0 {
				settings["accounts"] = accounts
			}
		}
		return settings

	case "dokodemo-door":
		tun := ib.TunnelSettings
		if tun == nil {
			tun = &protocol.TunnelInboundSettings{}
		}
		netType := strings.TrimSpace(tun.Network)
		if netType == "" {
			netType = "tcp,udp"
		}
		settings := map[string]any{
			"address":        strings.TrimSpace(tun.Address),
			"port":           tun.Port,
			"network":        netType,
			"followRedirect": tun.FollowRedirect,
		}
		return settings

	default:
		return nil
	}
}

func buildSockoptMap(s *protocol.SockoptSettings) map[string]any {
	if s == nil {
		return nil
	}
	out := map[string]any{}
	if s.Mark > 0 {
		out["mark"] = s.Mark
	}
	if s.TCPFastOpen {
		out["tcpFastOpen"] = true
	}
	if tp := strings.TrimSpace(s.TProxy); tp != "" && tp != "off" {
		out["tproxy"] = tp
	}
	if s.AcceptProxyProtocol {
		out["acceptProxyProtocol"] = true
	}
	if s.TCPKeepAliveInterval > 0 {
		out["tcpKeepAliveInterval"] = s.TCPKeepAliveInterval
	}
	if s.TCPKeepAliveIdle > 0 {
		out["tcpKeepAliveIdle"] = s.TCPKeepAliveIdle
	}
	if s.TCPUserTimeout > 0 {
		out["tcpUserTimeout"] = s.TCPUserTimeout
	}
	if s.TCPMaxSeg > 0 {
		out["tcpMaxSeg"] = s.TCPMaxSeg
	}
	if strings.TrimSpace(s.TCPCongestion) != "" {
		out["tcpcongestion"] = strings.TrimSpace(s.TCPCongestion)
	}
	if s.V6Only {
		out["V6Only"] = true
	}
	if s.Penetrate {
		out["penetrate"] = true
	}
	if len(s.TrustedXForwardedFor) > 0 {
		out["trustedXForwardedFor"] = s.TrustedXForwardedFor
	}
	return out
}

func splitPEMLines(raw string) []string {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "\r\n", "\n")
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}

func buildStreamSettings(stream protocol.StreamSettings) map[string]any {
	netType := strings.ToLower(strings.TrimSpace(stream.Network))
	if netType == "" {
		netType = "tcp"
	}
	sec := strings.ToLower(strings.TrimSpace(stream.Security))
	if sec == "" {
		sec = "none"
	}

	out := map[string]any{
		"network":  netType,
		"security": sec,
	}

	switch netType {
	case "tcp":
		if stream.TCPSettings != nil {
			tcpCfg := map[string]any{}
			if stream.TCPSettings.AcceptProxyProtocol {
				tcpCfg["acceptProxyProtocol"] = true
			}
			if stream.TCPSettings.HeaderType == "http" {
				req := map[string]any{
					"version": "1.1",
					"method":  "GET",
					"path":    []string{"/"},
				}
				if len(stream.TCPSettings.HTTPPath) > 0 {
					req["path"] = stream.TCPSettings.HTTPPath
				}
				if len(stream.TCPSettings.HTTPHost) > 0 {
					req["headers"] = map[string]any{"Host": stream.TCPSettings.HTTPHost}
				}
				tcpCfg["header"] = map[string]any{
					"type":    "http",
					"request": req,
				}
			}
			if len(tcpCfg) > 0 {
				out["tcpSettings"] = tcpCfg
			}
		}

	case "kcp":
		kcp := map[string]any{
			"mtu":              1350,
			"tti":              50,
			"uplinkCapacity":   5,
			"downlinkCapacity": 20,
			"congestion":       false,
			"readBufferSize":   2,
			"writeBufferSize":  2,
			"header":           map[string]any{"type": "none"},
		}
		if stream.KCPSettings != nil {
			k := stream.KCPSettings
			if k.MTU > 0 {
				kcp["mtu"] = k.MTU
			}
			if k.TTI > 0 {
				kcp["tti"] = k.TTI
			}
			if k.UplinkCapacity >= 0 && stream.KCPSettings.UplinkCapacity > 0 {
				kcp["uplinkCapacity"] = k.UplinkCapacity
			}
			if k.DownlinkCapacity > 0 {
				kcp["downlinkCapacity"] = k.DownlinkCapacity
			}
			kcp["congestion"] = k.Congestion
			if k.ReadBufferSize > 0 {
				kcp["readBufferSize"] = k.ReadBufferSize
			}
			if k.WriteBufferSize > 0 {
				kcp["writeBufferSize"] = k.WriteBufferSize
			}
			ht := strings.TrimSpace(k.HeaderType)
			if ht == "" {
				ht = "none"
			}
			kcp["header"] = map[string]any{"type": ht}
			if strings.TrimSpace(k.Seed) != "" {
				kcp["seed"] = strings.TrimSpace(k.Seed)
			}
		}
		out["kcpSettings"] = kcp

	case "ws":
		ws := map[string]any{"path": "/"}
		if stream.WSSettings != nil {
			if stream.WSSettings.Path != "" {
				ws["path"] = stream.WSSettings.Path
			}
			if stream.WSSettings.Host != "" {
				ws["host"] = stream.WSSettings.Host
			}
			if stream.WSSettings.AcceptProxyProtocol {
				ws["acceptProxyProtocol"] = true
			}
			if stream.WSSettings.HeartbeatPeriod > 0 {
				ws["heartbeatPeriod"] = stream.WSSettings.HeartbeatPeriod
			}
			headers := make(map[string]string)
			for k, v := range stream.WSSettings.Headers {
				if strings.TrimSpace(k) != "" {
					headers[strings.TrimSpace(k)] = v
				}
			}
			if stream.WSSettings.Host != "" && headers["Host"] == "" {
				headers["Host"] = stream.WSSettings.Host
			}
			if len(headers) > 0 {
				ws["headers"] = headers
			}
		}
		out["wsSettings"] = ws

	case "grpc":
		grpc := map[string]any{"serviceName": ""}
		if stream.GRPCSettings != nil {
			grpc["serviceName"] = stream.GRPCSettings.ServiceName
			grpc["multiMode"] = stream.GRPCSettings.MultiMode
			if strings.TrimSpace(stream.GRPCSettings.Authority) != "" {
				grpc["authority"] = strings.TrimSpace(stream.GRPCSettings.Authority)
			}
			if stream.GRPCSettings.IdleTimeout > 0 {
				grpc["idle_timeout"] = stream.GRPCSettings.IdleTimeout
			}
			if stream.GRPCSettings.HealthCheckTimeout > 0 {
				grpc["health_check_timeout"] = stream.GRPCSettings.HealthCheckTimeout
			}
		}
		out["grpcSettings"] = grpc

	case "xhttp":
		xhttp := map[string]any{
			"path": "/",
			"mode": "auto",
		}
		if stream.XHTTPSettings != nil {
			x := stream.XHTTPSettings
			if x.Path != "" {
				xhttp["path"] = x.Path
			}
			if x.Host != "" {
				xhttp["host"] = x.Host
			}
			if x.Mode != "" {
				xhttp["mode"] = x.Mode
			}
			if strings.TrimSpace(x.ScMaxEachPostBytes) != "" {
				xhttp["scMaxEachPostBytes"] = strings.TrimSpace(x.ScMaxEachPostBytes)
			}
			if x.ScMaxBufferedPosts > 0 {
				xhttp["scMaxBufferedPosts"] = x.ScMaxBufferedPosts
			}
			if strings.TrimSpace(x.ScMinPostsIntervalMs) != "" {
				xhttp["scMinPostsIntervalMs"] = strings.TrimSpace(x.ScMinPostsIntervalMs)
			}
			if strings.TrimSpace(x.XPaddingBytes) != "" {
				xhttp["xPaddingBytes"] = strings.TrimSpace(x.XPaddingBytes)
			}
			if x.NoGRPCHeader {
				xhttp["noGRPCHeader"] = true
			}
			if len(x.Headers) > 0 {
				xhttp["headers"] = x.Headers
			}
		}
		out["xhttpSettings"] = xhttp

	case "httpupgrade":
		hu := map[string]any{
			"path": "/",
		}
		if stream.HTTPUpgradeSettings != nil {
			if stream.HTTPUpgradeSettings.Path != "" {
				hu["path"] = stream.HTTPUpgradeSettings.Path
			}
			if stream.HTTPUpgradeSettings.Host != "" {
				hu["host"] = stream.HTTPUpgradeSettings.Host
			}
			if stream.HTTPUpgradeSettings.AcceptProxyProtocol {
				hu["acceptProxyProtocol"] = true
			}
			if len(stream.HTTPUpgradeSettings.Headers) > 0 {
				hu["headers"] = stream.HTTPUpgradeSettings.Headers
			}
		}
		out["httpupgradeSettings"] = hu

	case "xdrive":
		out["xdriveSettings"] = buildXDriveSettingsMap(stream.XDriveSettings)
	}

	switch sec {
	case "tls":
		tlsCfg := map[string]any{}
		if stream.TLSSettings != nil {
			t := stream.TLSSettings
			if t.ServerName != "" {
				tlsCfg["serverName"] = t.ServerName
			}
			if len(t.ALPN) > 0 {
				tlsCfg["alpn"] = t.ALPN
			}
			if strings.TrimSpace(t.MinVersion) != "" {
				tlsCfg["minVersion"] = strings.TrimSpace(t.MinVersion)
			}
			if strings.TrimSpace(t.MaxVersion) != "" {
				tlsCfg["maxVersion"] = strings.TrimSpace(t.MaxVersion)
			}
			if strings.TrimSpace(t.CipherSuites) != "" {
				tlsCfg["cipherSuites"] = strings.TrimSpace(t.CipherSuites)
			}
			if t.RejectUnknownSNI {
				tlsCfg["rejectUnknownSni"] = true
			}
			if strings.TrimSpace(t.ECHServerKeys) != "" {
				tlsCfg["echServerKeys"] = strings.TrimSpace(t.ECHServerKeys)
			}
			certEntry := map[string]any{}
			if t.CertFile != "" && t.KeyFile != "" {
				certEntry["certificateFile"] = t.CertFile
				certEntry["keyFile"] = t.KeyFile
			} else if certLines := splitPEMLines(t.CertPEM); len(certLines) > 0 {
				if keyLines := splitPEMLines(t.KeyPEM); len(keyLines) > 0 {
					certEntry["certificate"] = certLines
					certEntry["key"] = keyLines
				}
			}
			if len(certEntry) > 0 {
				if t.OCSPStapling > 0 {
					certEntry["ocspStapling"] = t.OCSPStapling
				}
				tlsCfg["certificates"] = []map[string]any{certEntry}
			}
		}
		out["tlsSettings"] = tlsCfg

	case "reality":
		r := stream.RealitySettings
		if r == nil {
			r = &protocol.RealitySettings{}
		}
		serverNames := r.ServerNames
		if len(serverNames) == 0 {
			serverNames = []string{"www.microsoft.com"}
		}
		dest := r.Dest
		if dest == "" {
			dest = serverNames[0] + ":443"
		}
		shortIds := r.ShortIds
		if len(shortIds) == 0 {
			shortIds = []string{""}
		}
		realityCfg := map[string]any{
			"show":        r.Show,
			"dest":        dest,
			"xver":        r.Xver,
			"serverNames": serverNames,
			"privateKey":  r.PrivateKey,
			"shortIds":    shortIds,
		}
		if r.MaxTimeDiff > 0 {
			realityCfg["maxTimediff"] = r.MaxTimeDiff
		}
		if strings.TrimSpace(r.MinClientVer) != "" {
			realityCfg["minClientVer"] = strings.TrimSpace(r.MinClientVer)
		}
		if strings.TrimSpace(r.MaxClientVer) != "" {
			realityCfg["maxClientVer"] = strings.TrimSpace(r.MaxClientVer)
		}
		if strings.TrimSpace(r.MLDSA65Seed) != "" {
			realityCfg["mldsa65Seed"] = strings.TrimSpace(r.MLDSA65Seed)
		}
		out["realitySettings"] = realityCfg
	}

	if stream.Sockopt != nil && stream.Sockopt.Enabled {
		if sockCfg := buildSockoptMap(stream.Sockopt); len(sockCfg) > 0 {
			out["sockopt"] = sockCfg
		}
	}

	if len(stream.RawStreamPatch) > 0 {
		deepMergeMap(out, stream.RawStreamPatch)
	}

	return out
}

func buildXDriveSettingsMap(x *protocol.XDriveSettings) map[string]any {
	out := make(map[string]any)
	if x != nil && strings.TrimSpace(x.Extra) != "" {
		_ = json.Unmarshal([]byte(strings.TrimSpace(x.Extra)), &out)
	}
	if x == nil {
		out["service"] = "local"
		return out
	}
	if svc := strings.TrimSpace(x.Service); svc != "" {
		out["service"] = svc
	} else if _, ok := out["service"]; !ok {
		out["service"] = "s3"
	}
	if folder := strings.TrimSpace(x.RemoteFolder); folder != "" {
		out["remoteFolder"] = folder
	}
	if len(x.Secrets) > 0 {
		out["secrets"] = x.Secrets
	}
	if x.Service == "s3" && x.S3 != nil {
		s3Obj, _ := out["s3"].(map[string]any)
		if s3Obj == nil {
			s3Obj = map[string]any{}
		}
		if v := strings.TrimSpace(x.S3.Endpoint); v != "" {
			s3Obj["endpoint"] = v
		}
		if v := strings.TrimSpace(x.S3.Region); v != "" {
			s3Obj["region"] = v
		}
		if v := strings.TrimSpace(x.S3.Bucket); v != "" {
			s3Obj["bucket"] = v
		}
		if x.S3.PathStyle != nil {
			s3Obj["pathStyle"] = *x.S3.PathStyle
		}
		if len(s3Obj) > 0 {
			out["s3"] = s3Obj
		}
	}
	return out
}

func buildStreamSettingsForInbound(ib protocol.InboundSpec) map[string]any {
	stream := ib.StreamSettings
	proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
	if proto == "hysteria" {
		stream.Network = "hysteria"
	} else if proto == "masque" {
		stream.Network = "masque"
	}
	out := buildStreamSettings(stream)

	switch proto {
	case "hysteria":
		hyCfg := map[string]any{
			"version": 2,
		}
		if idle := protoSettingInt(ib.ProtocolSettings, "udpIdleTimeout"); idle >= 2 && idle <= 600 {
			hyCfg["udpIdleTimeout"] = idle
		} else {
			hyCfg["udpIdleTimeout"] = 60
		}
		out["hysteriaSettings"] = hyCfg

		// Translate Hysteria2 obfs (salamander) & brutal bandwidth limits into Xray finalmask when present.
		if hy2 := ib.Hysteria2Settings; hy2 != nil {
			fm, _ := out["finalmask"].(map[string]any)
			ensureFM := func() map[string]any {
				if fm == nil {
					fm = map[string]any{}
					out["finalmask"] = fm
				}
				return fm
			}
			if strings.EqualFold(hy2.ObfsType, "salamander") && strings.TrimSpace(hy2.ObfsPassword) != "" {
				f := ensureFM()
				if _, exists := f["udp"]; !exists {
					f["udp"] = []map[string]any{{
						"type": "salamander",
						"settings": map[string]any{
							"password": strings.TrimSpace(hy2.ObfsPassword),
						},
					}}
				}
			}
			if hy2.UpMbps > 0 || hy2.DownMbps > 0 {
				f := ensureFM()
				if _, exists := f["quicParams"]; !exists {
					qp := map[string]any{"congestion": "brutal"}
					if hy2.UpMbps > 0 {
						qp["brutalUp"] = fmt.Sprintf("%d mbps", hy2.UpMbps)
					}
					if hy2.DownMbps > 0 {
						qp["brutalDown"] = fmt.Sprintf("%d mbps", hy2.DownMbps)
					}
					f["quicParams"] = qp
				}
			}
		}

	case "masque":
		mq := map[string]any{}
		if p := protoSettingString(ib.ProtocolSettings, "path"); p != "" {
			mq["path"] = p
		} else {
			mq["path"] = "/.well-known/masque/ip/{target}/{ipproto}/"
		}
		if h := protoSettingString(ib.ProtocolSettings, "host"); h != "" {
			mq["host"] = h
		}
		out["masqueSettings"] = mq
	}

	if len(stream.RawStreamPatch) > 0 {
		deepMergeMap(out, stream.RawStreamPatch)
	}
	return out
}

func protoSettingString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func protoSettingInt(m map[string]any, key string) int {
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

func splitCSVSetting(m map[string]any, key string) []string {
	raw := protoSettingString(m, key)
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

func deepMergeMap(dst, src map[string]any) {
	for k, v := range src {
		if srcChild, ok := v.(map[string]any); ok {
			if dstChild, ok := dst[k].(map[string]any); ok {
				deepMergeMap(dstChild, srcChild)
				continue
			}
		}
		dst[k] = v
	}
}
