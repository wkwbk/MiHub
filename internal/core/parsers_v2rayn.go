package core

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// --- v2rayn:// support ---

var (
	v2raynSchemeRe  = regexp.MustCompile(`(?i)^v2rayn://([a-z0-9+.-]+)/(.+)$`)
	pemHeaderRe     = regexp.MustCompile(`-----[^-]+-----`)
	nonB64CharRe    = regexp.MustCompile(`[^A-Za-z0-9+/=_-]`)
	nonStdB64CharRe = regexp.MustCompile(`[^A-Za-z0-9+/=]`)
)

var v2raynProtoAlias = map[string]string{
	"hy2":         "hysteria2",
	"hy":          "hysteria2",
	"hysteria":    "hysteria2",
	"hysteria2":   "hysteria2",
	"tuic":        "tuic",
	"trojan":      "trojan",
	"vless":       "vless",
	"vmess":       "vmess",
	"anytls":      "anytls",
	"ss":          "ss",
	"shadowsocks": "ss",
}

// DecodedV2raynNode represents decoded v2rayn://<proto>/<b64> payload.
type DecodedV2raynNode struct {
	Protocol string
	Config   map[string]any
}

// IsV2raynURL reports whether a link has scheme v2rayn://.
func IsV2raynURL(rawURL string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "v2rayn://")
}

// DecodeV2raynNodeURL decodes a v2rayn:// URL JSON object.
func DecodeV2raynNodeURL(rawURL string) *DecodedV2raynNode {
	if !IsV2raynURL(rawURL) {
		return nil
	}
	body := strings.TrimSpace(rawURL)[len("v2rayn://"):]
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	if q := strings.IndexByte(body, '?'); q != -1 {
		body = body[:q]
	}
	sl := strings.IndexByte(body, '/')
	if sl <= 0 {
		return nil
	}
	proto := body[:sl]
	payload := body[sl+1:]
	if proto == "" || payload == "" {
		return nil
	}
	text, err := Base64ToUTF8(payload)
	if err != nil {
		return nil
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(text), &cfg); err != nil || cfg == nil {
		return nil
	}
	return &DecodedV2raynNode{Protocol: proto, Config: cfg}
}

// GetV2raynRemarks returns the Remarks field from a v2rayn:// URL.
func GetV2raynRemarks(rawURL string) string {
	dec := DecodeV2raynNodeURL(rawURL)
	if dec == nil {
		return ""
	}
	return anyToString(dec.Config["Remarks"])
}

// RenameV2raynNodeURL rewrites the Remarks field of a v2rayn:// URL preserving key order.
func RenameV2raynNodeURL(rawURL, newName string) string {
	if !IsV2raynURL(rawURL) || newName == "" {
		return rawURL
	}
	body := strings.TrimSpace(rawURL)[len("v2rayn://"):]
	if h := strings.IndexByte(body, '#'); h != -1 {
		body = body[:h]
	}
	if q := strings.IndexByte(body, '?'); q != -1 {
		body = body[:q]
	}
	sl := strings.IndexByte(body, '/')
	if sl <= 0 {
		return rawURL
	}
	proto := body[:sl]
	payload := body[sl+1:]
	text, err := Base64ToUTF8(payload)
	if err != nil {
		return rawURL
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return rawURL
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return rawURL
	}
	obj := OrderedObject{}
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return rawURL
		}
		kStr, _ := kTok.(string)
		var val any
		if err := dec.Decode(&val); err != nil {
			return rawURL
		}
		obj.Set(kStr, val)
	}
	obj.Set("Remarks", newName)
	b, err := json.Marshal(obj)
	if err != nil {
		return rawURL
	}
	return "v2rayn://" + proto + "/" + UTF8ToBase64(string(b))
}

func v2rayNFlag(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	if f, ok := anyToFiniteFloat(v); ok && f == 1 {
		return true
	}
	s := strings.ToLower(strings.TrimSpace(anyToString(v)))
	return s == "true" || s == "1" || s == "yes"
}

func certPemToPinSha256(pem any) string {
	s, ok := pem.(string)
	if !ok || s == "" {
		return ""
	}
	body := nonStdB64CharRe.ReplaceAllString(pemHeaderRe.ReplaceAllString(s, ""), "")
	if len(body) < 64 {
		return ""
	}
	b, err := Base64ToBytes(body)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	parts := make([]string, len(sum))
	for i, byt := range sum {
		parts[i] = fmt.Sprintf("%02X", byt)
	}
	return strings.Join(parts, ":")
}

// ParseV2rayNLink converts v2rayn:// links into standard share URIs.
func ParseV2rayNLink(link string) string {
	m := v2raynSchemeRe.FindStringSubmatch(strings.TrimSpace(link))
	if m == nil {
		return ""
	}
	payload := strings.SplitN(strings.SplitN(m[2], "#", 2)[0], "?", 2)[0]
	clean := nonB64CharRe.ReplaceAllString(payload, "")
	b, err := Base64ToBytes(clean)
	if err != nil {
		return ""
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil || cfg == nil {
		return ""
	}
	tag := anyToString(firstNonNil(cfg["Protocol"], cfg["protocol"], m[1]))
	proto := v2raynProtoAlias[strings.ToLower(tag)]
	if proto == "" {
		return ""
	}
	server := anyToString(firstNonNil(cfg["Address"], cfg["address"], cfg["Server"], cfg["server"]))
	port := anyToString(firstNonNil(cfg["Port"], cfg["port"]))
	if server == "" || port == "" {
		return ""
	}
	host := FormatURIServer(server)
	name := anyToString(firstNonNil(cfg["Remarks"], cfg["remarks"], cfg["Name"]))
	if name == "" {
		name = proto + "-" + server
	}
	sni := anyToString(firstNonNil(cfg["Sni"], cfg["sni"], cfg["ServerName"], cfg["Host"]))
	pin := certPemToPinSha256(firstNonNil(cfg["Cert"], cfg["cert"], cfg["Certificate"]))
	insecure := v2rayNFlag(firstNonNil(cfg["AllowInsecure"], cfg["allowInsecure"], cfg["Insecure"])) ||
		(pin == "" && firstNonNil(cfg["Cert"], cfg["cert"]) != nil && anyToString(firstNonNil(cfg["Cert"], cfg["cert"])) != "")
	extra, _ := cfg["ProtoExtraObj"].(map[string]any)
	up := firstNonNil(cfg["UpMbps"], extra["UpMbps"], cfg["upMbps"])
	down := firstNonNil(cfg["DownMbps"], extra["DownMbps"], cfg["downMbps"])
	password := anyToString(firstNonNil(cfg["Password"], cfg["password"], cfg["Auth"], cfg["auth"]))

	switch proto {
	case "hysteria2":
		if password == "" {
			return ""
		}
		qp := &QueryParams{}
		if sni != "" {
			qp.Set("sni", sni)
		}
		if insecure {
			qp.Set("insecure", "1")
		} else {
			qp.Set("insecure", "0")
		}
		if pin != "" {
			qp.Set("pinSHA256", pin)
		}
		if up != nil && anyToString(up) != "" {
			qp.Set("up", anyToString(up)+" Mbps")
		}
		if down != nil && anyToString(down) != "" {
			qp.Set("down", anyToString(down)+" Mbps")
		}
		obfs := anyToString(firstNonNil(cfg["Obfs"], cfg["obfs"]))
		if obfs != "" && obfs != "none" {
			qp.Set("obfs", obfs)
			if op := anyToString(firstNonNil(cfg["ObfsPassword"], cfg["obfs-password"])); op != "" {
				qp.Set("obfs-password", op)
			}
		}
		return fmt.Sprintf("hysteria2://%s@%s:%s?%s#%s", JSEncodeURIComponent(password), host, port, qp.String(), JSEncodeURIComponent(name))
	case "trojan":
		qp := &QueryParams{}
		if sni != "" {
			qp.Set("sni", sni)
		}
		if insecure {
			qp.Set("allowInsecure", "1")
		}
		if pin != "" {
			qp.Set("pinSHA256", pin)
		}
		return fmt.Sprintf("trojan://%s@%s:%s?%s#%s", JSEncodeURIComponent(password), host, port, qp.String(), JSEncodeURIComponent(name))
	case "anytls":
		qp := &QueryParams{}
		if sni != "" {
			qp.Set("sni", sni)
		}
		if insecure {
			qp.Set("insecure", "1")
		}
		if fp := anyToString(firstNonNil(cfg["Fingerprint"], cfg["fingerprint"])); fp != "" {
			qp.Set("fp", fp)
		}
		return fmt.Sprintf("anytls://%s@%s:%s?%s#%s", JSEncodeURIComponent(password), host, port, qp.String(), JSEncodeURIComponent(name))
	case "tuic":
		uuid := anyToString(firstNonNil(cfg["Username"], cfg["Id"], cfg["id"], cfg["UUID"]))
		qp := &QueryParams{}
		if sni != "" {
			qp.Set("sni", sni)
		}
		if insecure {
			qp.Set("allow_insecure", "1")
		}
		if cfg["Alpn"] != nil && anyToString(cfg["Alpn"]) != "" {
			qp.Set("alpn", anyToString(cfg["Alpn"]))
		}
		if cc := anyToString(firstNonNil(extra["CongestionControl"], cfg["CongestionControl"], cfg["congestionControl"])); cc != "" {
			qp.Set("congestion_control", cc)
		}
		return fmt.Sprintf("tuic://%s:%s@%s:%s?%s#%s", JSEncodeURIComponent(uuid), JSEncodeURIComponent(password), host, port, qp.String(), JSEncodeURIComponent(name))
	case "vless":
		uuid := anyToString(firstNonNil(cfg["Id"], cfg["id"], cfg["UUID"], cfg["Password"]))
		if uuid == "" {
			return ""
		}
		qp := &QueryParams{}
		qp.Set("encryption", "none")
		sec := strings.ToLower(anyToString(firstNonNil(cfg["StreamSecurity"], cfg["streamSecurity"], "tls")))
		qp.Set("security", sec)
		if sni != "" {
			qp.Set("sni", sni)
		}
		if flow := anyToString(firstNonNil(cfg["Flow"], cfg["flow"])); flow != "" {
			qp.Set("flow", flow)
		}
		net := strings.ToLower(anyToString(firstNonNil(cfg["Network"], cfg["network"], "tcp")))
		if net != "" && net != "tcp" && net != "raw" {
			qp.Set("type", net)
		}
		if net == "ws" {
			if p := anyToString(firstNonNil(cfg["Path"], cfg["path"])); p != "" {
				qp.Set("path", p)
			}
			if hh := anyToString(firstNonNil(cfg["RequestHost"], cfg["Host"], cfg["host"])); hh != "" {
				qp.Set("host", hh)
			}
		} else if net == "grpc" {
			if svc := anyToString(firstNonNil(cfg["Path"], cfg["path"])); svc != "" {
				qp.Set("serviceName", svc)
			}
		}
		if insecure {
			qp.Set("allowInsecure", "1")
		}
		if pin != "" {
			qp.Set("pinSHA256", pin)
		}
		if sec == "reality" {
			if cfg["PublicKey"] != nil && anyToString(cfg["PublicKey"]) != "" {
				qp.Set("pbk", anyToString(cfg["PublicKey"]))
			}
			if cfg["ShortId"] != nil && anyToString(cfg["ShortId"]) != "" {
				qp.Set("sid", anyToString(cfg["ShortId"]))
			}
			if cfg["SpiderX"] != nil && anyToString(cfg["SpiderX"]) != "" {
				qp.Set("spx", anyToString(cfg["SpiderX"]))
			}
		}
		if fp := anyToString(firstNonNil(cfg["Fingerprint"], cfg["fingerprint"])); fp != "" {
			qp.Set("fp", fp)
		}
		return fmt.Sprintf("vless://%s@%s:%s?%s#%s", uuid, host, port, qp.String(), JSEncodeURIComponent(name))
	case "vmess":
		uuid := anyToString(firstNonNil(cfg["Id"], cfg["id"], cfg["UUID"]))
		if uuid == "" {
			return ""
		}
		aidStr := anyToString(firstNonNil(cfg["AlterId"], cfg["aid"], "0"))
		scyStr := anyToString(firstNonNil(cfg["Security"], cfg["security"], "auto"))
		netStr := strings.ToLower(anyToString(firstNonNil(cfg["Network"], cfg["network"], "tcp")))
		hostStr := anyToString(firstNonNil(cfg["Host"], cfg["host"], sni))
		pathStr := anyToString(firstNonNil(cfg["Path"], cfg["path"], "/"))
		tlsVal := ""
		if strings.ToLower(anyToString(firstNonNil(cfg["StreamSecurity"], cfg["streamSecurity"]))) == "tls" {
			tlsVal = "tls"
		}
		obj := OrderedObject{}
		obj.Set("v", "2")
		obj.Set("ps", name)
		obj.Set("add", server)
		obj.Set("port", port)
		obj.Set("id", uuid)
		obj.Set("aid", aidStr)
		obj.Set("scy", scyStr)
		obj.Set("net", netStr)
		obj.Set("type", "none")
		obj.Set("host", hostStr)
		obj.Set("path", pathStr)
		obj.Set("tls", tlsVal)
		obj.Set("sni", sni)
		js, _ := json.Marshal(obj)
		return "vmess://" + UTF8ToBase64(string(js))
	case "ss":
		method := anyToString(firstNonNil(cfg["Method"], cfg["method"]))
		if method == "" || password == "" {
			return ""
		}
		ui := UTF8ToBase64(method + ":" + password)
		return fmt.Sprintf("ss://%s@%s:%s#%s", ui, host, port, JSEncodeURIComponent(name))
	}
	return ""
}

// ParseV2raynURLToNodeIR directly parses v2rayn:// URIs into NodeIR.
func ParseV2raynURLToNodeIR(rawURL string) *NodeIR {
	decoded := DecodeV2raynNodeURL(rawURL)
	if decoded == nil {
		return nil
	}
	cfg := decoded.Config
	tag := anyToString(firstNonNil(cfg["Protocol"], cfg["protocol"], decoded.Protocol))
	proto := v2raynProtoAlias[strings.ToLower(tag)]
	// v2rayn protocol aliases intentionally exclude vmess.
	if proto == "" || proto == "vmess" {
		return nil
	}
	server := strings.TrimSpace(anyToString(firstNonNil(cfg["Address"], cfg["address"], cfg["Server"], cfg["server"])))
	portFloat, ok := anyToFiniteFloat(firstNonNil(cfg["Port"], cfg["port"]))
	port := int(portFloat)
	if server == "" || !ok || float64(port) != portFloat || port < 1 || port > 65535 {
		return nil
	}
	name := strings.TrimSpace(anyToString(firstNonNil(cfg["Remarks"], cfg["remarks"], cfg["Name"])))
	if name == "" {
		name = proto + "-" + server
	}
	skipCert := v2rayNFlag(firstNonNil(cfg["AllowInsecure"], cfg["allowInsecure"], cfg["Insecure"])) ||
		anyToString(firstNonNil(cfg["Cert"], cfg["cert"])) != ""
	rawNet := strings.ToLower(anyToString(firstNonNil(cfg["Network"], cfg["network"])))
	net := rawNet
	if net == "raw" {
		net = "tcp"
	}
	streamSec := strings.ToLower(anyToString(firstNonNil(cfg["StreamSecurity"], cfg["streamSecurity"])))
	tlsEnabled := streamSec == "tls" || streamSec == "reality"

	auth := &NodeIRAuth{}
	tr := &NodeIRTransport{Type: "tcp"}
	tls := &NodeIRTls{Enabled: false, Security: "none"}
	pp := make(map[string]any)
	var udp *bool

	switch proto {
	case "hysteria2":
		pwd := anyToString(firstNonNil(cfg["Password"], cfg["password"], cfg["Auth"], cfg["auth"]))
		if pwd == "" {
			return nil
		}
		auth.Password = pwd
		tls.Enabled = true
		tls.Security = "tls"
		extra, _ := cfg["ProtoExtraObj"].(map[string]any)
		if up := firstNonNil(cfg["UpMbps"], extra["UpMbps"], cfg["upMbps"]); up != nil && anyToString(up) != "" && up != false && up != float64(0) {
			pp["up"] = anyToString(up) + " Mbps"
		}
		if dn := firstNonNil(cfg["DownMbps"], extra["DownMbps"], cfg["downMbps"]); dn != nil && anyToString(dn) != "" && dn != false && dn != float64(0) {
			pp["down"] = anyToString(dn) + " Mbps"
		}
	case "tuic":
		auth.UUID = anyToString(firstNonNil(cfg["Username"], cfg["Id"], cfg["id"], cfg["UUID"]))
		auth.Password = anyToString(firstNonNil(cfg["Password"], cfg["password"]))
		udp = BoolPtr(true)
		tls.Enabled = true
		tls.Security = "tls"
		if cfg["Alpn"] != nil && anyToString(cfg["Alpn"]) != "" {
			var list []string
			for _, item := range strings.Split(anyToString(cfg["Alpn"]), ",") {
				if t := strings.TrimSpace(item); t != "" {
					list = append(list, t)
				}
			}
			tls.ALPN = list
		}
		extra, _ := cfg["ProtoExtraObj"].(map[string]any)
		if cc := firstNonNil(extra["CongestionControl"], cfg["CongestionControl"], cfg["congestionControl"]); cc != nil && anyToString(cc) != "" {
			pp["congestionController"] = anyToString(cc)
		}
	case "trojan":
		auth.Password = anyToString(firstNonNil(cfg["Password"], cfg["password"], cfg["Id"]))
		tls.Enabled = true
		tls.Security = "tls"
	case "vless":
		uuid := anyToString(firstNonNil(cfg["Id"], cfg["id"], cfg["UUID"], cfg["Password"]))
		if uuid == "" {
			return nil
		}
		auth.UUID = uuid
		if flow := anyToString(firstNonNil(cfg["Flow"], cfg["flow"])); flow != "" {
			auth.Flow = flow
		}
		if net != "" && net != "tcp" {
			tr.Type = net
			if net == "ws" {
				if p := anyToString(firstNonNil(cfg["Path"], cfg["path"])); p != "" {
					tr.Path = p
				}
				if h := anyToString(firstNonNil(cfg["RequestHost"], cfg["Host"], cfg["host"])); h != "" {
					tr.Host = h
					tr.Headers = map[string]any{"Host": h}
				}
			} else if net == "grpc" {
				if p := anyToString(firstNonNil(cfg["Path"], cfg["path"])); p != "" {
					tr.ServiceName = p
				}
			}
		}
		if streamSec == "reality" {
			tls.Enabled = true
			tls.Security = "reality"
			r := &NodeIRReality{}
			hasR := false
			if cfg["PublicKey"] != nil && anyToString(cfg["PublicKey"]) != "" {
				r.PublicKey = anyToString(cfg["PublicKey"])
				hasR = true
			}
			if cfg["ShortId"] != nil && anyToString(cfg["ShortId"]) != "" {
				r.ShortID = anyToString(cfg["ShortId"])
				hasR = true
			}
			if hasR {
				tls.Reality = r
			}
		} else if tlsEnabled {
			tls.Enabled = true
			tls.Security = "tls"
		}
	case "anytls":
		auth.Password = anyToString(firstNonNil(cfg["Password"], cfg["password"]))
		udp = BoolPtr(true)
		tls.Enabled = true
		tls.Security = "tls"
	case "ss":
		cipher := anyToString(firstNonNil(cfg["Method"], cfg["method"]))
		pwd := anyToString(firstNonNil(cfg["Password"], cfg["password"]))
		if cipher == "" || pwd == "" {
			return nil
		}
		auth.Cipher = cipher
		auth.Password = pwd
		udp = BoolPtr(true)
	default:
		return nil
	}

	if sni := firstNonNil(cfg["Sni"], cfg["sni"], cfg["ServerName"]); sni != nil && anyToString(sni) != "" {
		tls.SNI = StrPtr(anyToString(sni))
	}
	if fp := firstNonNil(cfg["Fingerprint"], cfg["fingerprint"]); fp != nil && anyToString(fp) != "" {
		tls.ClientFingerprint = anyToString(fp)
	}
	if skipCert {
		tls.SkipCertVerify = BoolPtr(true)
	}

	ir := &NodeIR{
		Name:      name,
		Protocol:  proto,
		Server:    server,
		Port:      port,
		UDP:       udp,
		Auth:      auth,
		Transport: tr,
		TLS:       tls,
	}
	if len(pp) > 0 {
		ir.ProtocolParams = pp
	}
	return ir
}
