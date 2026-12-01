package xraycfg

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

// ImportOutboundFromURI converts a proxy URI (vless://, vmess://, trojan://, socks://, socks5://)
// into a declarative Xray OutboundSpec for chain proxying (中转 -> 落地).
func ImportOutboundFromURI(rawURI, customTag, customRemark string) (*protocol.OutboundSpec, error) {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return nil, fmt.Errorf("sourceUri is required")
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "vmess://") {
		return importVMessOutbound(trimmed, customTag, customRemark)
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid URI: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	remark, _ := url.PathUnescape(u.Fragment)
	if strings.TrimSpace(customRemark) != "" {
		remark = strings.TrimSpace(customRemark)
	}

	rawID, err := GenerateUUIDv4()
	if err != nil {
		return nil, err
	}
	id := "ob-" + rawID[:8]
	tag := strings.TrimSpace(customTag)
	if tag == "" {
		tag = fmt.Sprintf("chain-%s-%s", scheme, rawID[:4])
	}
	if remark == "" {
		remark = tag
	}

	host := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if err != nil || host == "" || port <= 0 {
		return nil, fmt.Errorf("URI missing valid host or port")
	}

	q := u.Query()
	netType := strings.ToLower(strings.TrimSpace(q.Get("type")))
	if netType == "" {
		netType = "tcp"
	}
	sec := strings.ToLower(strings.TrimSpace(q.Get("security")))
	if sec == "" {
		if scheme == "trojan" {
			sec = "tls"
		} else {
			sec = "none"
		}
	}

	stream := &protocol.StreamSettings{
		Network:  netType,
		Security: sec,
	}
	switch netType {
	case "ws":
		stream.WSSettings = &protocol.WSSettings{
			Path: defaultIfEmpty(q.Get("path"), "/"),
			Host: q.Get("host"),
		}
	case "grpc":
		stream.GRPCSettings = &protocol.GRPCSettings{
			ServiceName: firstNonEmptyStr(q.Get("serviceName"), q.Get("servicename")),
			MultiMode:   strings.EqualFold(q.Get("mode"), "multi"),
		}
	case "xhttp":
		stream.XHTTPSettings = &protocol.XHTTPSettings{
			Path: defaultIfEmpty(q.Get("path"), "/"),
			Host: q.Get("host"),
			Mode: defaultIfEmpty(q.Get("mode"), "auto"),
		}
	case "httpupgrade":
		stream.HTTPUpgradeSettings = &protocol.HTTPUpgradeSettings{
			Path: defaultIfEmpty(q.Get("path"), "/"),
			Host: q.Get("host"),
		}
	}

	switch sec {
	case "tls":
		var alpn []string
		if rawAlpn := strings.TrimSpace(q.Get("alpn")); rawAlpn != "" {
			for _, a := range strings.Split(rawAlpn, ",") {
				if t := strings.TrimSpace(a); t != "" {
					alpn = append(alpn, t)
				}
			}
		}
		stream.TLSSettings = &protocol.TLSSettings{
			ServerName: firstNonEmptyStr(q.Get("sni"), q.Get("peer")),
			ALPN:       alpn,
		}
	case "reality":
		sni := firstNonEmptyStr(q.Get("sni"), q.Get("peer"))
		var serverNames []string
		if sni != "" {
			serverNames = []string{sni}
		}
		var shortIds []string
		if sid := strings.TrimSpace(q.Get("sid")); sid != "" {
			shortIds = []string{sid}
		}
		stream.RealitySettings = &protocol.RealitySettings{
			ServerNames: serverNames,
			PublicKey:   q.Get("pbk"),
			ShortIds:    shortIds,
			Fingerprint: defaultIfEmpty(q.Get("fp"), "chrome"),
			SpiderX:     q.Get("spx"),
		}
	}

	var settings map[string]any
	var proto string

	switch scheme {
	case "vless":
		proto = "vless"
		userUUID := ""
		if u.User != nil {
			userUUID = u.User.Username()
		}
		userObj := map[string]any{
			"id":         userUUID,
			"encryption": "none",
		}
		if flow := q.Get("flow"); flow != "" && netType == "tcp" {
			userObj["flow"] = flow
		}
		settings = map[string]any{
			"vnext": []map[string]any{
				{
					"address": host,
					"port":    port,
					"users":   []map[string]any{userObj},
				},
			},
		}

	case "trojan":
		proto = "trojan"
		password := ""
		if u.User != nil {
			password = u.User.Username()
		}
		settings = map[string]any{
			"servers": []map[string]any{
				{
					"address":  host,
					"port":     port,
					"password": password,
				},
			},
		}

	case "socks", "socks5":
		proto = "socks"
		stream = nil
		srv := map[string]any{
			"address": host,
			"port":    port,
		}
		if u.User != nil && u.User.Username() != "" {
			pwd, _ := u.User.Password()
			srv["users"] = []map[string]any{
				{"user": u.User.Username(), "pass": pwd},
			}
		}
		settings = map[string]any{
			"servers": []map[string]any{srv},
		}

	default:
		return nil, fmt.Errorf("unsupported outbound URI scheme %q (use vless, vmess, trojan, socks5)", scheme)
	}

	return &protocol.OutboundSpec{
		ID:             id,
		Tag:            tag,
		Remark:         remark,
		Protocol:       proto,
		SourceURI:      trimmed,
		Settings:       settings,
		StreamSettings: stream,
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func importVMessOutbound(rawURI, customTag, customRemark string) (*protocol.OutboundSpec, error) {
	encoded := strings.TrimSpace(rawURI[len("vmess://"):])
	decoded, err := decodeBase64Any(encoded)
	if err != nil {
		return nil, fmt.Errorf("invalid vmess base64: %w", err)
	}
	var obj struct {
		PS   string `json:"ps"`
		Add  string `json:"add"`
		Port any    `json:"port"`
		ID   string `json:"id"`
		Net  string `json:"net"`
		Host string `json:"host"`
		Path string `json:"path"`
		TLS  string `json:"tls"`
		SNI  string `json:"sni"`
	}
	if err := json.Unmarshal(decoded, &obj); err != nil {
		return nil, fmt.Errorf("invalid vmess json: %w", err)
	}
	var port int
	switch v := obj.Port.(type) {
	case float64:
		port = int(v)
	case string:
		port, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	if obj.Add == "" || port <= 0 {
		return nil, fmt.Errorf("vmess missing host or port")
	}

	rawID, err := GenerateUUIDv4()
	if err != nil {
		return nil, err
	}
	tag := strings.TrimSpace(customTag)
	if tag == "" {
		tag = "chain-vmess-" + rawID[:4]
	}
	remark := strings.TrimSpace(customRemark)
	if remark == "" {
		remark = defaultIfEmpty(obj.PS, tag)
	}

	netType := strings.ToLower(defaultIfEmpty(obj.Net, "tcp"))
	sec := "none"
	if strings.EqualFold(obj.TLS, "tls") {
		sec = "tls"
	}
	stream := &protocol.StreamSettings{
		Network:  netType,
		Security: sec,
	}
	if netType == "ws" {
		stream.WSSettings = &protocol.WSSettings{
			Path: defaultIfEmpty(obj.Path, "/"),
			Host: obj.Host,
		}
	} else if netType == "httpupgrade" {
		stream.HTTPUpgradeSettings = &protocol.HTTPUpgradeSettings{
			Path: defaultIfEmpty(obj.Path, "/"),
			Host: obj.Host,
		}
	}
	if sec == "tls" {
		stream.TLSSettings = &protocol.TLSSettings{
			ServerName: firstNonEmptyStr(obj.SNI, obj.Host),
		}
	}

	return &protocol.OutboundSpec{
		ID:        "ob-" + rawID[:8],
		Tag:       tag,
		Remark:    remark,
		Protocol:  "vmess",
		SourceURI: rawURI,
		Settings: map[string]any{
			"vnext": []map[string]any{
				{
					"address": obj.Add,
					"port":    port,
					"users": []map[string]any{
						{"id": obj.ID, "security": "auto"},
					},
				},
			},
		},
		StreamSettings: stream,
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// BuildWireGuardOutbound creates an Xray WireGuard outbound (for WARP / WireGuard exit).
func BuildWireGuardOutbound(
	tag, remark, secretKey, localAddress, peerPublicKey, endpoint string,
	reserved []int,
	mtu int,
) protocol.OutboundSpec {
	if tag == "" {
		tag = "warp"
	}
	if remark == "" {
		remark = "Cloudflare WARP"
	}
	if endpoint == "" {
		endpoint = "engage.cloudflareclient.com:2408"
	}
	if mtu <= 0 {
		mtu = 1280
	}
	addrs := []string{"172.16.0.2/32"}
	if strings.TrimSpace(localAddress) != "" {
		addrs = nil
		for _, a := range strings.Split(localAddress, ",") {
			if t := strings.TrimSpace(a); t != "" {
				addrs = append(addrs, t)
			}
		}
	}
	peer := map[string]any{
		"publicKey": peerPublicKey,
		"endpoint":  endpoint,
	}
	settings := map[string]any{
		"secretKey": secretKey,
		"address":   addrs,
		"peers":     []map[string]any{peer},
		"mtu":       mtu,
	}
	if len(reserved) == 3 {
		settings["reserved"] = reserved
	}
	rawID, _ := GenerateUUIDv4()
	id := "ob-" + tag
	if len(rawID) >= 8 {
		id = "ob-" + rawID[:8]
	}
	return protocol.OutboundSpec{
		ID:        id,
		Tag:       tag,
		Remark:    remark,
		Protocol:  "wireguard",
		Settings:  settings,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

// BuildOutboundStreamSettings renders client-side Xray outbound streamSettings.
// Unlike inbound realitySettings (privateKey/dest/serverNames/shortIds), outbound
// realitySettings expects serverName, fingerprint, publicKey, shortId, and spiderX.
func BuildOutboundStreamSettings(stream *protocol.StreamSettings) map[string]any {
	if stream == nil {
		return nil
	}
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
	case "ws":
		ws := map[string]any{"path": "/"}
		if stream.WSSettings != nil {
			if stream.WSSettings.Path != "" {
				ws["path"] = stream.WSSettings.Path
			}
			if stream.WSSettings.Host != "" {
				ws["host"] = stream.WSSettings.Host
				ws["headers"] = map[string]any{"Host": stream.WSSettings.Host}
			}
		}
		out["wsSettings"] = ws

	case "grpc":
		grpc := map[string]any{"serviceName": ""}
		if stream.GRPCSettings != nil {
			grpc["serviceName"] = stream.GRPCSettings.ServiceName
			grpc["multiMode"] = stream.GRPCSettings.MultiMode
		}
		out["grpcSettings"] = grpc

	case "xhttp":
		xhttp := map[string]any{"path": "/", "mode": "auto"}
		if stream.XHTTPSettings != nil {
			if stream.XHTTPSettings.Path != "" {
				xhttp["path"] = stream.XHTTPSettings.Path
			}
			if stream.XHTTPSettings.Host != "" {
				xhttp["host"] = stream.XHTTPSettings.Host
			}
			if stream.XHTTPSettings.Mode != "" {
				xhttp["mode"] = stream.XHTTPSettings.Mode
			}
		}
		out["xhttpSettings"] = xhttp

	case "httpupgrade":
		hu := map[string]any{"path": "/"}
		if stream.HTTPUpgradeSettings != nil {
			if stream.HTTPUpgradeSettings.Path != "" {
				hu["path"] = stream.HTTPUpgradeSettings.Path
			}
			if stream.HTTPUpgradeSettings.Host != "" {
				hu["host"] = stream.HTTPUpgradeSettings.Host
			}
		}
		out["httpupgradeSettings"] = hu
	}

	switch sec {
	case "tls":
		tlsCfg := map[string]any{}
		if stream.TLSSettings != nil {
			if stream.TLSSettings.ServerName != "" {
				tlsCfg["serverName"] = stream.TLSSettings.ServerName
			}
			if len(stream.TLSSettings.ALPN) > 0 {
				tlsCfg["alpn"] = stream.TLSSettings.ALPN
			}
		}
		out["tlsSettings"] = tlsCfg

	case "reality":
		r := stream.RealitySettings
		realityCfg := map[string]any{
			"fingerprint": "chrome",
		}
		if r != nil {
			if len(r.ServerNames) > 0 && r.ServerNames[0] != "" {
				realityCfg["serverName"] = r.ServerNames[0]
			}
			if r.Fingerprint != "" {
				realityCfg["fingerprint"] = r.Fingerprint
			}
			if r.PublicKey != "" {
				realityCfg["publicKey"] = r.PublicKey
			}
			if len(r.ShortIds) > 0 && r.ShortIds[0] != "" {
				realityCfg["shortId"] = r.ShortIds[0]
			}
			if r.SpiderX != "" {
				realityCfg["spiderX"] = r.SpiderX
			}
		}
		out["realitySettings"] = realityCfg
	}

	return out
}

func decodeBase64Any(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
}

func defaultIfEmpty(val, fallback string) string {
	if t := strings.TrimSpace(val); t != "" {
		return t
	}
	return fallback
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
