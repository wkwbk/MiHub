package xraycfg

import (
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"strings"
	"time"
)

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
		if !protocol.InboundActive(ib, nowMs) {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
		core := strings.ToLower(strings.TrimSpace(ib.Core))
		if core != "" && core != "xray" && core != "xray-core" {
			continue
		}
		if core == "" && protocol.IsSingboxProtocol(proto) {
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
		if mtu := protocol.MapInt(ib.ProtocolSettings, "mtu"); mtu > 0 {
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

func splitCSVSetting(m map[string]any, key string) []string {
	raw := protocol.MapStr(m, key)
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
