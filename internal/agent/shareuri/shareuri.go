package shareuri

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

// SecurityQueryOptions configures protocol-specific security query serialization nuances.
type SecurityQueryOptions struct {
	DefaultRealityFP     string
	IncludeAllowInsecure bool
}

// ResolveEndpoint resolves the advertised host, port, and joined host:port string.
func ResolveEndpoint(shareHost string, sharePort int, fallbackHost string, fallbackPort int) (host string, port int, hostPort string) {
	host = strings.TrimSpace(shareHost)
	if host == "" {
		host = strings.TrimSpace(fallbackHost)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	port = sharePort
	if port <= 0 {
		port = fallbackPort
	}
	return host, port, net.JoinHostPort(host, strconv.Itoa(port))
}

// BuildHysteria2 formats a standard hysteria2:// share URI.
func BuildHysteria2(password, host, hostPort, remark string, stream protocol.StreamSettings, hy2 *protocol.Hysteria2Settings) string {
	sni := host
	allowInsecure := false
	if tls := stream.TLSSettings; tls != nil {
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
	if hy2 != nil {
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
		User:     url.User(password),
		Host:     hostPort,
		RawQuery: q.Encode(),
		Fragment: remark,
	}
	return u.String()
}

// BuildVLESS formats a standard vless:// share URI.
func BuildVLESS(uuid, hostPort, remark, encryption, flow string, stream protocol.StreamSettings, secOpts SecurityQueryOptions) string {
	netType := normalizeNetworkType(stream.Network)
	sec := normalizeSecurityType(stream.Security)
	q := url.Values{}
	q.Set("type", netType)
	if enc := strings.TrimSpace(encryption); enc != "" {
		q.Set("encryption", enc)
	}
	AppendTransportQuery(q, netType, stream)
	AppendSecurityQuery(q, sec, stream, secOpts)
	if flow = strings.TrimSpace(flow); flow != "" {
		q.Set("flow", flow)
	}
	return fmt.Sprintf("vless://%s@%s?%s#%s", uuid, hostPort, q.Encode(), url.PathEscape(remark))
}

// BuildTrojan formats a standard trojan:// share URI.
func BuildTrojan(password, hostPort, remark string, stream protocol.StreamSettings, secOpts SecurityQueryOptions) string {
	netType := normalizeNetworkType(stream.Network)
	sec := normalizeSecurityType(stream.Security)
	q := url.Values{}
	q.Set("type", netType)
	AppendTransportQuery(q, netType, stream)
	AppendSecurityQuery(q, sec, stream, secOpts)
	u := url.URL{
		Scheme:   "trojan",
		User:     url.User(password),
		Host:     hostPort,
		RawQuery: q.Encode(),
		Fragment: remark,
	}
	return u.String()
}

// BuildVMess formats a base64-encoded VMess v2 share URI.
func BuildVMess(host string, port int, uuid, remark string, stream protocol.StreamSettings) string {
	netType := normalizeNetworkType(stream.Network)
	sec := normalizeSecurityType(stream.Security)
	payload := map[string]any{
		"v":    "2",
		"ps":   remark,
		"add":  host,
		"port": strconv.Itoa(port),
		"id":   uuid,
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
		if stream.WSSettings != nil {
			payload["path"] = stream.WSSettings.Path
			payload["host"] = stream.WSSettings.Host
		}
	case "grpc":
		if stream.GRPCSettings != nil {
			payload["path"] = stream.GRPCSettings.ServiceName
			if stream.GRPCSettings.MultiMode {
				payload["type"] = "multi"
			} else {
				payload["type"] = "gun"
			}
		}
	case "xhttp":
		if stream.XHTTPSettings != nil {
			payload["path"] = stream.XHTTPSettings.Path
			payload["host"] = stream.XHTTPSettings.Host
			if stream.XHTTPSettings.Mode != "" {
				payload["type"] = stream.XHTTPSettings.Mode
			}
		}
	case "httpupgrade":
		if stream.HTTPUpgradeSettings != nil {
			payload["path"] = stream.HTTPUpgradeSettings.Path
			payload["host"] = stream.HTTPUpgradeSettings.Host
		}
	}
	if sec == "tls" {
		payload["tls"] = "tls"
		if stream.TLSSettings != nil {
			if stream.TLSSettings.ServerName != "" {
				payload["sni"] = stream.TLSSettings.ServerName
			}
			if len(stream.TLSSettings.ALPN) > 0 {
				payload["alpn"] = strings.Join(stream.TLSSettings.ALPN, ",")
			}
		}
	} else if sec == "reality" {
		payload["tls"] = "reality"
		if stream.RealitySettings != nil && len(stream.RealitySettings.ServerNames) > 0 {
			payload["sni"] = stream.RealitySettings.ServerNames[0]
		}
	}
	raw, _ := json.Marshal(payload)
	return "vmess://" + base64.StdEncoding.EncodeToString(raw)
}

// AppendTransportQuery encodes transport-specific query parameters from stream into q.
func AppendTransportQuery(q url.Values, netType string, stream protocol.StreamSettings) {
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

// AppendSecurityQuery encodes TLS/REALITY security query parameters from stream into q.
func AppendSecurityQuery(q url.Values, sec string, stream protocol.StreamSettings, opts SecurityQueryOptions) {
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
			if opts.IncludeAllowInsecure && stream.TLSSettings.AllowInsecure {
				q.Set("allowInsecure", "1")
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
				fp = opts.DefaultRealityFP
			}
			if fp != "" {
				q.Set("fp", fp)
			}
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

func normalizeNetworkType(raw string) string {
	netType := strings.ToLower(strings.TrimSpace(raw))
	if netType == "" {
		return "tcp"
	}
	return netType
}

func normalizeSecurityType(raw string) string {
	sec := strings.ToLower(strings.TrimSpace(raw))
	if sec == "" {
		return "none"
	}
	return sec
}
