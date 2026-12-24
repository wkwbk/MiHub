package core

import (
	"encoding/json"
	"strings"
)

// ParseVLESSURLToNodeIR parses vless:// URIs including XHTTP extra & download-settings inheritance guard.
func ParseVLESSURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 8 {
		return nil
	}
	body := rawURL[8:]
	atIdx := strings.IndexByte(body, '@')
	if atIdx == -1 {
		return nil
	}
	uuid := body[:atIdx]
	serverPart := body[atIdx+1:]
	if q := strings.IndexByte(serverPart, '?'); q != -1 {
		serverPart = serverPart[:q]
	} else if h := strings.IndexByte(serverPart, '#'); h != -1 {
		serverPart = serverPart[:h]
	}
	if vlessIpv6Re.MatchString(serverPart) && strings.Count(serverPart, ":") > 2 {
		lastCol := strings.LastIndexByte(serverPart, ':')
		serverPart = "[" + serverPart[:lastCol] + "]:" + serverPart[lastCol+1:]
	}
	server, port := ParseHostPort(serverPart)
	if server == "" || port < 1 || port > 65535 {
		return nil
	}

	params := ParseQueryParams(rawURL)
	name := ExtractName(rawURL)
	if name == "" {
		name = "VLESS-" + server
	}
	rawType := strings.ToLower(params.GetOr("type"))
	if rawType == "" {
		rawType = "tcp"
	}
	rawNet := rawType
	if rawNet == "splithttp" {
		rawNet = "xhttp"
	}
	tr := &NodeIRTransport{Type: rawNet}

	switch rawNet {
	case "ws":
		if p := params.GetOr("path"); p != "" {
			tr.Path = p
		}
		if h := params.GetOr("host"); h != "" {
			tr.Host = h
			tr.Headers = map[string]any{"Host": h}
		}
	case "xhttp":
		xhttpOpts := make(map[string]any)
		if p := firstNonEmptyQuery(params, "xhttp-path", "path"); p != "" {
			xhttpOpts["path"] = p
			tr.Path = p
		}
		hostHeaders := make(map[string]any)
		if h := firstNonEmptyQuery(params, "xhttp-host", "host", "sni"); h != "" {
			xhttpOpts["host"] = h
			tr.Host = h
			hostHeaders["Host"] = h
			xhttpOpts["headers"] = hostHeaders
		}
		if mode := params.GetOr("mode"); mode != "" {
			xhttpOpts["mode"] = mode
			tr.Mode = mode
		}
		if extraStr := params.GetOr("extra"); extraStr != "" {
			var extraObj any
			if err := json.Unmarshal([]byte(extraStr), &extraObj); err == nil {
				extraFields := ParseXhttpExtra(extraObj)
				extraHeaders, hasExtraHeaders := extraFields["headers"].(map[string]any)
				delete(extraFields, "headers")
				for k, v := range extraFields {
					xhttpOpts[k] = v
				}
				if hasExtraHeaders && len(extraHeaders) > 0 {
					merged := make(map[string]any, len(extraHeaders))
					for k, v := range extraHeaders {
						if hostHeaders["Host"] != nil && strings.EqualFold(k, "host") {
							continue
						}
						merged[k] = v
					}
					if existing, ok := xhttpOpts["headers"].(map[string]any); ok {
						for k, v := range existing {
							merged[k] = v
						}
					}
					xhttpOpts["headers"] = merged
				}
			}
		}
		if len(xhttpOpts) > 0 {
			upstreamReality := params.GetOr("security") == "reality" && params.GetOr("pbk") != ""
			ApplyDownloadInheritanceGuard(xhttpOpts, upstreamReality)
			if hdrs, ok := xhttpOpts["headers"].(map[string]any); ok {
				cp := make(map[string]any, len(hdrs))
				for k, v := range hdrs {
					cp[k] = v
				}
				tr.Headers = cp
			}
			tr.XhttpOpts = xhttpOpts
		}
	case "grpc":
		if sn := firstNonEmptyQuery(params, "serviceName", "servicename"); sn != "" {
			tr.ServiceName = sn
		}
		if mode := params.GetOr("mode"); mode != "" {
			tr.Mode = mode
		}
		if auth := params.GetOr("authority"); auth != "" {
			tr.Authority = auth
		}
	case "httpupgrade":
		if p := params.GetOr("path"); p != "" {
			tr.Path = p
		}
		if h := params.GetOr("host"); h != "" {
			tr.Host = h
		}
	case "xdrive":
		xdriveOpts := make(map[string]any)
		if svc := params.GetOr("service"); svc != "" {
			xdriveOpts["service"] = svc
		}
		if p := params.GetOr("path"); p != "" {
			tr.Path = p
			xdriveOpts["path"] = p
		}
		if sec := params.GetOr("secrets"); sec != "" {
			xdriveOpts["secrets"] = sec
		}
		if extra := params.GetOr("extra"); extra != "" {
			xdriveOpts["extra"] = extra
		}
		if len(xdriveOpts) > 0 {
			tr.XdriveOpts = xdriveOpts
		}
	}

	secParam := params.GetOr("security")
	if secParam == "" {
		secParam = "none"
	}
	ech := BuildECHConfig(params.GetOr("ech"))
	isReality := secParam == "reality"
	var reality *NodeIRReality
	if isReality {
		reality = parseRealityOpts(params)
	}
	enabled := isReality || secParam == "tls" || ech != nil
	secOut := "none"
	if isReality {
		secOut = "reality"
	} else if enabled {
		secOut = "tls"
	}
	tls := &NodeIRTls{Enabled: enabled, Security: secOut, Reality: reality, ECH: ech}
	if isTruthyQuery(params, "allowInsecure", "insecure") {
		tls.SkipCertVerify = BoolPtr(true)
	}
	if sni := firstNonEmptyQuery(params, "sni", "peer"); sni != "" {
		tls.SNI = StrPtr(sni)
	}
	if fp := params.GetOr("fp"); fp != "" {
		tls.ClientFingerprint = fp
	}
	if alpn := params.GetOr("alpn"); alpn != "" {
		tls.ALPN = strings.Split(alpn, ",")
	}

	encParam := strings.TrimSpace(params.GetOr("encryption"))
	enc := ""
	if encParam != "" && !strings.EqualFold(encParam, "none") {
		enc = encParam
	}

	return &NodeIR{
		Name:        name,
		Protocol:    "vless",
		Server:      server,
		Port:        port,
		DialerProxy: params.GetOr("dp"),
		Auth: &NodeIRAuth{
			UUID:       uuid,
			Flow:       params.GetOr("flow"),
			Encryption: enc,
		},
		Transport: tr,
		TLS:       tls,
	}
}

// ParseVMessURLToNodeIR parses vmess:// base64 JSON URIs.
func ParseVMessURLToNodeIR(rawURL string) *NodeIR {
	if len(rawURL) < 8 {
		return nil
	}
	jsonBytes, err := DecodeBase64StrictAtob(NormalizeBase64String(rawURL[8:]))
	if err != nil {
		return nil
	}
	var cfg map[string]any
	if err := json.Unmarshal(jsonBytes, &cfg); err != nil || cfg == nil {
		return nil
	}
	server := strings.TrimSpace(anyToString(firstNonNil(cfg["add"], cfg["host"], cfg["sni"])))
	port := anyToInt(cfg["port"])
	if server == "" || port < 1 || port > 65535 {
		return nil
	}
	rawNet := strings.ToLower(anyToString(cfg["net"]))
	if rawNet == "" {
		rawNet = "tcp"
	}
	tr := &NodeIRTransport{Type: rawNet}
	switch rawNet {
	case "ws":
		if p := anyToString(cfg["path"]); p != "" {
			tr.Path = p
		}
		if h := anyToString(cfg["host"]); h != "" {
			tr.Host = h
			tr.Headers = map[string]any{"Host": h}
		}
	case "grpc":
		if p := anyToString(cfg["path"]); p != "" {
			tr.ServiceName = p
		} else if h := anyToString(cfg["host"]); h != "" {
			tr.ServiceName = h
		}
	case "h2":
		if p := anyToString(cfg["path"]); p != "" {
			tr.Path = p
		}
		if h := anyToString(cfg["host"]); h != "" {
			parts := strings.Split(h, ",")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			tr.Host = parts
		}
	case "http":
		p := anyToString(cfg["path"])
		if p == "" {
			p = "/"
		}
		tr.Path = p
		hosts := []string{}
		if h := anyToString(cfg["host"]); h != "" {
			for _, part := range strings.Split(h, ",") {
				hosts = append(hosts, strings.TrimSpace(part))
			}
		}
		tr.Host = hosts
		tr.Headers = map[string]any{"Host": hosts}
	case "httpupgrade":
		if p := anyToString(cfg["path"]); p != "" {
			tr.Path = p
		}
		if h := anyToString(cfg["host"]); h != "" {
			tr.Host = h
		}
	case "quic":
		if t := anyToString(cfg["type"]); t != "" {
			tr.HeaderType = t
		}
		if h := anyToString(cfg["host"]); h != "" {
			tr.QuicSecurity = h
		}
		if p := anyToString(cfg["path"]); p != "" {
			tr.QuicKey = p
		}
	}

	tlsStr := strings.ToLower(strings.TrimSpace(anyToString(cfg["tls"])))
	tlsFlag := tlsStr == "tls" || tlsStr == "reality"
	secOut := "none"
	if tlsStr == "reality" {
		secOut = "reality"
	} else if tlsFlag {
		secOut = "tls"
	}
	tls := &NodeIRTls{Enabled: tlsFlag, Security: secOut}
	if tlsFlag {
		if sni := anyToString(cfg["sni"]); sni != "" {
			tls.SNI = StrPtr(sni)
		}
		if fp := anyToString(cfg["fp"]); fp != "" {
			tls.ClientFingerprint = fp
		}
		if alpn := anyToString(cfg["alpn"]); alpn != "" {
			var list []string
			for _, s := range strings.Split(alpn, ",") {
				if t := strings.TrimSpace(s); t != "" {
					list = append(list, t)
				}
			}
			if len(list) > 0 {
				tls.ALPN = list
			}
		}
		if ech := BuildECHConfig(anyToString(cfg["ech"])); ech != nil {
			tls.ECH = ech
		}
	}

	name := strings.TrimSpace(anyToString(cfg["ps"]))
	if name == "" {
		name = "VMess-" + server
	}
	aid := anyToInt(cfg["aid"])
	if aid < 0 {
		aid = 0
	}
	cipher := anyToString(cfg["scy"])
	if cipher == "" {
		cipher = "auto"
	}
	auth := &NodeIRAuth{
		AlterID: IntPtr(aid),
		Cipher:  cipher,
	}
	if cfg["id"] != nil {
		auth.UUID = anyToString(cfg["id"])
	}
	return &NodeIR{
		Name:      name,
		Protocol:  "vmess",
		Server:    server,
		Port:      port,
		Auth:      auth,
		Transport: tr,
		TLS:       tls,
	}
}
