package xraycfg

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"net"
	"net/url"
	"strconv"
	"strings"
)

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
