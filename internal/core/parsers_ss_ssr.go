package core

import (
	"encoding/json"
	"strings"
)

func parseSSPlugin(pluginStr string) (string, map[string]any) {
	if pluginStr == "" {
		return "", nil
	}
	parts := strings.Split(pluginStr, ";")
	name := parts[0]
	opts := make(map[string]any)
	for i := 1; i < len(parts); i++ {
		item := parts[i]
		if item == "" {
			continue
		}
		eq := strings.IndexByte(item, '=')
		if eq == -1 {
			opts[item] = true
			continue
		}
		k := item[:eq]
		v := item[eq+1:]
		v = strings.ReplaceAll(v, `\=`, "=")
		v = strings.ReplaceAll(v, `\;`, ";")
		v = strings.ReplaceAll(v, `\?`, "?")
		v = strings.ReplaceAll(v, `\:`, ":")
		switch {
		case v == "true" || (k == "mux" && v == "1"):
			opts[k] = true
		case v == "false" || (k == "mux" && v == "0"):
			opts[k] = false
		default:
			opts[k] = v
		}
	}
	return name, opts
}

// ParseSSURLToNodeIR parses SIP002 or legacy ss:// URIs.
func ParseSSURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 5 {
		return nil
	}
	body := rawURL[5:]
	name := ExtractName(rawURL)
	params := ParseQueryParams(rawURL)
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	if q := strings.IndexByte(body, '?'); q != -1 {
		body = body[:q]
	}

	var method, password, server string
	var port int
	if at := strings.LastIndexByte(body, '@'); at != -1 {
		userInfo := body[:at]
		serverPart := body[at+1:]
		dec, err := DecodeAtobNormalized(userInfo)
		if err != nil {
			dec = userInfo
		}
		if col := strings.IndexByte(dec, ':'); col != -1 {
			method = dec[:col]
			password = dec[col+1:]
		}
		server, port = ParseHostPort(serverPart)
	} else {
		dec, err := DecodeAtobNormalized(body)
		if err != nil {
			return nil
		}
		if atIdx := strings.LastIndexByte(dec, '@'); atIdx != -1 {
			up := dec[:atIdx]
			sp := dec[atIdx+1:]
			if col := strings.IndexByte(up, ':'); col != -1 {
				method = up[:col]
				password = up[col+1:]
			}
			server, port = ParseHostPort(sp)
		}
	}
	if method == "" || password == "" || server == "" || port < 1 || port > 65535 {
		return nil
	}

	tls := &NodeIRTls{Enabled: false, Security: "none"}
	pp := make(map[string]any)
	if pluginStr, ok := params.Get("plugin"); ok && pluginStr != "" {
		pName, pOpts := parseSSPlugin(pluginStr)
		if pName != "" || pOpts != nil {
			pp["plugin"] = pName
			pp["pluginOpts"] = pOpts
			if obfsMode, ok := params.Get("obfs"); ok && obfsMode != "" {
				pOpts["mode"] = obfsMode
			}
			if obfsHost, ok := params.Get("obfs-host"); ok && obfsHost != "" {
				pOpts["host"] = obfsHost
			}
			modeStr, _ := pOpts["mode"].(string)
			secStr, _ := pOpts["security"].(string)
			tlsBool, _ := pOpts["tls"].(bool)
			if tlsBool || strings.Contains(modeStr, "tls") || secStr == "tls" {
				tls.Enabled = true
				tls.Security = "tls"
			}
			if hostStr, ok := pOpts["host"].(string); ok && hostStr != "" {
				tls.SNI = StrPtr(hostStr)
			}
		}
	}

	if name == "" {
		name = "SS-" + server
	}
	ir := &NodeIR{
		Name:      name,
		Protocol:  "ss",
		Server:    server,
		Port:      port,
		Auth:      &NodeIRAuth{Cipher: method, Password: password},
		Transport: &NodeIRTransport{Type: "tcp"},
		TLS:       tls,
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}

// ParseSSRURLToNodeIR parses ssr:// URIs.
func ParseSSRURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 6 {
		return nil
	}
	decoded := Base64DecodeString(rawURL[6:])
	mainParts := strings.Split(decoded, ":")
	if len(mainParts) < 6 {
		return nil
	}
	server := mainParts[0]
	port, err := parseLeadingInt(mainParts[1])
	if err != nil || server == "" || port < 1 || port > 65535 {
		return nil
	}
	ssrProtocol := mainParts[2]
	cipher := mainParts[3]
	obfs := mainParts[4]
	passwordPart := strings.Join(mainParts[5:], ":")
	pwEnd := strings.IndexByte(passwordPart, '/')
	pwB64 := passwordPart
	if pwEnd != -1 {
		pwB64 = passwordPart[:pwEnd]
	}
	password := Base64DecodeString(pwB64)
	name := "SSR-" + server
	pp := map[string]any{
		"ssrProtocol": ssrProtocol,
		"obfs":        obfs,
	}
	if pwEnd != -1 && pwEnd+2 <= len(passwordPart) {
		params := ParseQueryString(passwordPart[pwEnd+2:])
		if v := params.GetOr("obfsparam"); v != "" {
			pp["obfsParam"] = Base64DecodeString(v)
		}
		if v := params.GetOr("protoparam"); v != "" {
			pp["protocolParam"] = Base64DecodeString(v)
		}
		if v := params.GetOr("remarks"); v != "" {
			if dec := Base64DecodeString(v); dec != "" {
				name = dec
			}
		}
		if v := params.GetOr("group"); v != "" {
			pp["group"] = Base64DecodeString(v)
		}
		if v := params.GetOr("udpport"); v != "" {
			pp["udpport"] = v
		}
	}
	return &NodeIR{
		Name:           name,
		Protocol:       "ssr",
		Server:         server,
		Port:           port,
		UDP:            BoolPtr(true),
		Auth:           &NodeIRAuth{Cipher: cipher, Password: password},
		Transport:      &NodeIRTransport{Type: "tcp"},
		TLS:            &NodeIRTls{Enabled: false, Security: "none"},
		ProtocolParams: pp,
	}
}

// ParseSSDURLToNodeIR parses ssd:// subscription links (extracts the first server as NodeIR).
func ParseSSDURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 6 {
		return nil
	}
	decoded := Base64DecodeString(rawURL[6:])
	var cfg map[string]any
	if err := json.Unmarshal([]byte(decoded), &cfg); err != nil || cfg == nil {
		return nil
	}
	serversRaw, ok := cfg["servers"].([]any)
	if !ok || len(serversRaw) == 0 {
		return nil
	}
	first, ok := serversRaw[0].(map[string]any)
	if !ok {
		return nil
	}
	server, _ := first["server"].(string)
	port := anyToInt(first["port"])
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	pp := make(map[string]any)
	if p, ok := first["plugin"].(string); ok && p != "" {
		pp["plugin"] = p
	}
	if po := first["plugin_options"]; po != nil && po != "" {
		pp["pluginOpts"] = map[string]any{"host": po}
	}
	cipher, _ := cfg["encryption"].(string)
	if cipher == "" {
		cipher, _ = first["encryption"].(string)
	}
	if cipher == "" {
		cipher = "aes-256-gcm"
	}
	pwd, _ := cfg["password"].(string)
	if pwd == "" {
		pwd, _ = first["password"].(string)
	}
	name, _ := first["remarks"].(string)
	if name == "" {
		name = "SSD-" + server
	}
	ir := &NodeIR{
		Name:      name,
		Protocol:  "ss",
		Server:    server,
		Port:      port,
		Auth:      &NodeIRAuth{Cipher: cipher, Password: pwd},
		Transport: &NodeIRTransport{Type: "tcp"},
		TLS:       &NodeIRTls{Enabled: false, Security: "none"},
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}
