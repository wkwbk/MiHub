package probe

import (
	"encoding/json"
	"fmt"
	"strings"
)

// BuildXrayProbeConfig generates a multi-port local HTTP inbound config for Xray-core.
func BuildXrayProbeConfig(items []coreProbeItem) ([]byte, error) {
	inbounds := make([]map[string]any, 0, len(items))
	outbounds := make([]map[string]any, 0, len(items)+1)
	rules := make([]map[string]any, 0, len(items))

	for _, it := range items {
		inTag := fmt.Sprintf("in-%d", it.Index)
		outTag := fmt.Sprintf("out-%d", it.Index)
		inbounds = append(inbounds, map[string]any{
			"tag":      inTag,
			"listen":   "127.0.0.1",
			"port":     it.LocalPort,
			"protocol": "http",
		})
		ob, err := buildXrayOutbound(outTag, it.Parsed)
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, ob)
		rules = append(rules, map[string]any{
			"type":        "field",
			"inboundTag":  []string{inTag},
			"outboundTag": outTag,
		})
	}
	outbounds = append(outbounds, map[string]any{
		"tag":      "direct",
		"protocol": "freedom",
	})

	cfg := map[string]any{
		"log": map[string]any{
			"loglevel": "none",
		},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules":          rules,
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func buildXrayOutbound(tag string, p *ParsedProxy) (map[string]any, error) {
	if p == nil {
		return nil, fmt.Errorf("nil proxy spec")
	}
	ob := map[string]any{
		"tag": tag,
	}

	switch p.Scheme {
	case "vless":
		user := map[string]any{
			"id":         p.UUID,
			"encryption": firstNonEmpty(p.Encryption, "none"),
		}
		if p.Flow != "" && (p.Network == "" || p.Network == "tcp" || p.Network == "raw") {
			user["flow"] = p.Flow
		}
		ob["protocol"] = "vless"
		ob["settings"] = map[string]any{
			"vnext": []map[string]any{{
				"address": p.Server,
				"port":    p.Port,
				"users":   []map[string]any{user},
			}},
		}
	case "vmess":
		ob["protocol"] = "vmess"
		ob["settings"] = map[string]any{
			"vnext": []map[string]any{{
				"address": p.Server,
				"port":    p.Port,
				"users": []map[string]any{{
					"id":       p.UUID,
					"security": "auto",
				}},
			}},
		}
	case "trojan":
		ob["protocol"] = "trojan"
		ob["settings"] = map[string]any{
			"servers": []map[string]any{{
				"address":  p.Server,
				"port":     p.Port,
				"password": p.Password,
			}},
		}
	case "ss":
		ob["protocol"] = "shadowsocks"
		ob["settings"] = map[string]any{
			"servers": []map[string]any{{
				"address":  p.Server,
				"port":     p.Port,
				"method":   p.Method,
				"password": p.Password,
			}},
		}
		return ob, nil
	case "socks", "socks5":
		srv := map[string]any{
			"address": p.Server,
			"port":    p.Port,
		}
		if p.Username != "" || p.Password != "" {
			srv["users"] = []map[string]any{{
				"user": p.Username,
				"pass": p.Password,
			}}
		}
		ob["protocol"] = "socks"
		ob["settings"] = map[string]any{
			"servers": []map[string]any{srv},
		}
		return ob, nil
	case "http":
		srv := map[string]any{
			"address": p.Server,
			"port":    p.Port,
		}
		if p.Username != "" || p.Password != "" {
			srv["users"] = []map[string]any{{
				"user": p.Username,
				"pass": p.Password,
			}}
		}
		ob["protocol"] = "http"
		ob["settings"] = map[string]any{
			"servers": []map[string]any{srv},
		}
		if p.Security == "tls" {
			tlsCfg := map[string]any{
				"allowInsecure": p.Insecure,
			}
			if p.SNI != "" {
				tlsCfg["serverName"] = p.SNI
			}
			ob["streamSettings"] = map[string]any{
				"security":    "tls",
				"tlsSettings": tlsCfg,
			}
		}
		return ob, nil
	case "hysteria2":
		ob["protocol"] = "hysteria"
		ob["settings"] = map[string]any{
			"version": 2,
			"address": p.Server,
			"port":    p.Port,
		}
		alpn := p.ALPN
		if len(alpn) == 0 {
			alpn = []string{"h3"}
		}
		tlsCfg := map[string]any{
			"allowInsecure": p.Insecure,
			"serverName":    firstNonEmpty(p.SNI, p.Server),
			"alpn":          alpn,
		}
		if p.Fingerprint != "" {
			tlsCfg["fingerprint"] = p.Fingerprint
		}
		if strings.TrimSpace(p.ECH) != "" {
			tlsCfg["echConfigList"] = strings.TrimSpace(p.ECH)
		}
		stream := map[string]any{
			"network":     "hysteria",
			"security":    "tls",
			"tlsSettings": tlsCfg,
			"hysteriaSettings": map[string]any{
				"version": 2,
				"auth":    p.Password,
			},
		}
		if strings.EqualFold(strings.TrimSpace(p.Obfs), "salamander") && p.ObfsPass != "" {
			stream["finalmask"] = map[string]any{
				"udp": []map[string]any{{
					"type": "salamander",
					"settings": map[string]any{
						"password": p.ObfsPass,
					},
				}},
			}
		}
		ob["streamSettings"] = stream
		return ob, nil
	default:
		return nil, fmt.Errorf("unsupported xray protocol %q", p.Scheme)
	}

	netType := strings.ToLower(strings.TrimSpace(p.Network))
	if netType == "" {
		netType = "tcp"
	}
	if netType == "splithttp" {
		netType = "xhttp"
	}
	if netType == "h2" {
		netType = "http"
	}

	stream := map[string]any{
		"network": netType,
	}

	switch netType {
	case "ws":
		ws := map[string]any{
			"path": firstNonEmpty(p.Path, "/"),
		}
		if p.Host != "" {
			ws["headers"] = map[string]any{"Host": p.Host}
		}
		stream["wsSettings"] = ws
	case "grpc":
		gs := map[string]any{
			"serviceName": p.ServiceName,
		}
		if strings.EqualFold(p.Mode, "multi") {
			gs["multiMode"] = true
		}
		stream["grpcSettings"] = gs
	case "xhttp":
		xs := map[string]any{
			"path": firstNonEmpty(p.Path, "/"),
		}
		if p.Host != "" {
			xs["host"] = p.Host
		}
		if p.Mode != "" {
			xs["mode"] = p.Mode
		}
		if strings.TrimSpace(p.Extra) != "" {
			var extraObj any
			if err := json.Unmarshal([]byte(p.Extra), &extraObj); err == nil {
				xs["extra"] = extraObj
			}
		}
		stream["xhttpSettings"] = xs
	case "httpupgrade":
		hu := map[string]any{
			"path": firstNonEmpty(p.Path, "/"),
		}
		if p.Host != "" {
			hu["host"] = p.Host
		}
		stream["httpupgradeSettings"] = hu
	case "http":
		hs := map[string]any{
			"path": firstNonEmpty(p.Path, "/"),
		}
		if p.Host != "" {
			hs["host"] = []string{p.Host}
		}
		stream["httpSettings"] = hs
	case "kcp":
		ks := map[string]any{
			"header": map[string]any{
				"type": firstNonEmpty(p.HeaderType, "none"),
			},
		}
		if p.Seed != "" {
			ks["seed"] = p.Seed
		}
		stream["kcpSettings"] = ks
	}

	sec := strings.ToLower(strings.TrimSpace(p.Security))
	if sec == "" {
		sec = "none"
	}
	stream["security"] = sec

	switch sec {
	case "tls":
		tlsCfg := map[string]any{
			"allowInsecure": p.Insecure,
		}
		if p.SNI != "" {
			tlsCfg["serverName"] = p.SNI
		}
		if len(p.ALPN) > 0 {
			tlsCfg["alpn"] = p.ALPN
		}
		if p.Fingerprint != "" {
			tlsCfg["fingerprint"] = p.Fingerprint
		}
		if strings.TrimSpace(p.ECH) != "" {
			tlsCfg["echConfigList"] = strings.TrimSpace(p.ECH)
		}
		stream["tlsSettings"] = tlsCfg
	case "reality":
		rc := map[string]any{
			"publicKey":   p.PublicKey,
			"shortId":     p.ShortID,
			"fingerprint": firstNonEmpty(p.Fingerprint, "chrome"),
		}
		if p.SNI != "" {
			rc["serverName"] = p.SNI
		}
		if p.SpiderX != "" {
			rc["spiderX"] = p.SpiderX
		}
		stream["realitySettings"] = rc
	}

	ob["streamSettings"] = stream
	return ob, nil
}
