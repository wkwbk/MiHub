package probe

import (
	"encoding/json"
	"fmt"
)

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
