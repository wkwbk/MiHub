package xraycfg

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
)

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
		sni := "bing.com"
		certEntry := map[string]any{}
		if t := stream.TLSSettings; t != nil {
			if strings.TrimSpace(t.ServerName) != "" {
				sni = strings.TrimSpace(t.ServerName)
				tlsCfg["serverName"] = sni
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
			if strings.TrimSpace(t.CertFile) != "" && strings.TrimSpace(t.KeyFile) != "" {
				certEntry["certificateFile"] = strings.TrimSpace(t.CertFile)
				certEntry["keyFile"] = strings.TrimSpace(t.KeyFile)
			} else if certLines := splitPEMLines(t.CertPEM); len(certLines) > 0 {
				if keyLines := splitPEMLines(t.KeyPEM); len(keyLines) > 0 {
					certEntry["certificate"] = certLines
					certEntry["key"] = keyLines
				}
			}
			if len(certEntry) == 0 {
				certEntry["certificateFile"] = selfsigned.CertPlaceholder(sni)
				certEntry["keyFile"] = selfsigned.KeyPlaceholder(sni)
			}
			if t.OCSPStapling > 0 {
				certEntry["ocspStapling"] = t.OCSPStapling
			}
		} else {
			certEntry["certificateFile"] = selfsigned.CertPlaceholder(sni)
			certEntry["keyFile"] = selfsigned.KeyPlaceholder(sni)
		}
		tlsCfg["certificates"] = []map[string]any{certEntry}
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
		protocol.DeepMergeMap(out, stream.RawStreamPatch)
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
		if idle := protocol.MapInt(ib.ProtocolSettings, "udpIdleTimeout"); idle >= 2 && idle <= 600 {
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
		if p := protocol.MapStr(ib.ProtocolSettings, "path"); p != "" {
			mq["path"] = p
		} else {
			mq["path"] = "/.well-known/masque/ip/{target}/{ipproto}/"
		}
		if h := protocol.MapStr(ib.ProtocolSettings, "host"); h != "" {
			mq["host"] = h
		}
		out["masqueSettings"] = mq
	}

	if len(stream.RawStreamPatch) > 0 {
		protocol.DeepMergeMap(out, stream.RawStreamPatch)
	}
	return out
}
