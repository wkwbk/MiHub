package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

type inboundBaseParams struct {
	id           string
	createdAt    string
	core         string
	protoName    string
	cap          cores.ProtocolCapability
	tag          string
	trafficReset string
	listen       string
	remark       string
	enabled      bool
}

func normalizeInboundBase(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec, workerName string) (inboundBaseParams, error) {
	protoName := strings.ToLower(strings.TrimSpace(req.Protocol))
	if protoName == "" && existing != nil {
		protoName = existing.Protocol
	}
	if protoName == "" {
		protoName = "vless"
	}
	requestedCore := strings.TrimSpace(req.Core)
	if requestedCore == "" && existing != nil && strings.EqualFold(existing.Protocol, protoName) {
		requestedCore = existing.Core
	}
	driver, cap, err := cores.Resolve(requestedCore, protoName)
	if err != nil {
		return inboundBaseParams{}, err
	}
	coreID := driver.ID()

	tag := strings.TrimSpace(req.Tag)
	if strings.EqualFold(tag, "api") {
		return inboundBaseParams{}, fmt.Errorf("tag %q is reserved for internal Xray API", tag)
	}
	if tag == "" && existing != nil && strings.TrimSpace(existing.Tag) != "" {
		tag = strings.TrimSpace(existing.Tag)
	}
	if tag == "" {
		tag = fmt.Sprintf("%s-%d", protoName, req.Port)
	}

	trafficReset := strings.ToLower(strings.TrimSpace(req.TrafficReset))
	if trafficReset == "" && existing != nil {
		trafficReset = strings.ToLower(strings.TrimSpace(existing.TrafficReset))
	}
	switch trafficReset {
	case "", "never", "daily", "weekly", "monthly":
		if trafficReset == "" {
			trafficReset = "never"
		}
	default:
		return inboundBaseParams{}, fmt.Errorf("unsupported trafficReset %q (use never, daily, weekly, monthly)", req.TrafficReset)
	}

	if req.Port < 1 || req.Port > 65535 {
		return inboundBaseParams{}, fmt.Errorf("port must be between 1 and 65535")
	}
	if req.SharePort < 0 || req.SharePort > 65535 {
		return inboundBaseParams{}, fmt.Errorf("sharePort must be between 0 and 65535")
	}

	var id, createdAt string
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	} else {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return inboundBaseParams{}, err
		}
		id = "ib-" + rawID[:8]
		createdAt = time.Now().UTC().Format(time.RFC3339)
	}

	listen := strings.TrimSpace(req.Listen)
	if listen == "" {
		listen = "0.0.0.0"
	}
	remark := strings.TrimSpace(req.Remark)
	if remark == "" {
		remark = fmt.Sprintf("%s-%s-%d", workerName, protoName, req.Port)
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}

	return inboundBaseParams{
		id:           id,
		createdAt:    createdAt,
		core:         coreID,
		protoName:    protoName,
		cap:          cap,
		tag:          tag,
		trafficReset: trafficReset,
		listen:       listen,
		remark:       remark,
		enabled:      enabled,
	}, nil
}

func normalizeInboundRealitySettings(stream *protocol.StreamSettings) error {
	if stream.RealitySettings == nil {
		stream.RealitySettings = &protocol.RealitySettings{}
	}
	r := stream.RealitySettings
	if len(r.ServerNames) == 0 {
		r.ServerNames = []string{"www.microsoft.com"}
	}
	if strings.TrimSpace(r.Dest) == "" {
		r.Dest = r.ServerNames[0] + ":443"
	}
	if strings.TrimSpace(r.PrivateKey) == "" || strings.TrimSpace(r.PublicKey) == "" {
		priv, pub, err := xraycfg.GenerateRealityKeyPair()
		if err != nil {
			return err
		}
		r.PrivateKey = priv
		r.PublicKey = pub
	}
	if len(r.ShortIds) == 0 {
		sid, err := xraycfg.GenerateShortID()
		if err != nil {
			return err
		}
		r.ShortIds = []string{sid}
	}
	if strings.TrimSpace(r.Fingerprint) == "" {
		r.Fingerprint = "chrome"
	}
	return nil
}

func normalizeInboundTLSSettings(cap cores.ProtocolCapability, stream *protocol.StreamSettings) {
	defaultAlpn := append([]string(nil), cap.DefaultAlpn...)
	if len(defaultAlpn) == 0 {
		defaultAlpn = []string{"h2", "http/1.1"}
	}
	if stream.TLSSettings == nil {
		stream.TLSSettings = &protocol.TLSSettings{
			ServerName:    "bing.com",
			ALPN:          defaultAlpn,
			AllowInsecure: cap.SupportsSelfSignedTls,
		}
		return
	}
	if cap.SupportsSelfSignedTls {
		if len(stream.TLSSettings.ALPN) == 0 {
			stream.TLSSettings.ALPN = defaultAlpn
		}
		if (strings.TrimSpace(stream.TLSSettings.CertFile) == "" || strings.TrimSpace(stream.TLSSettings.KeyFile) == "") &&
			strings.TrimSpace(stream.TLSSettings.CertPEM) == "" &&
			strings.TrimSpace(stream.TLSSettings.ServerName) == "" {
			stream.TLSSettings.ServerName = "bing.com"
		}
	}
}

func normalizeInboundStreamSettings(coreID string, cap cores.ProtocolCapability, req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) (protocol.StreamSettings, error) {
	var stream protocol.StreamSettings
	if req.StreamSettings != nil {
		stream = *req.StreamSettings
	} else if existing != nil {
		stream = existing.StreamSettings
	}
	stream.Network = strings.ToLower(strings.TrimSpace(stream.Network))
	if !cap.CanTransport {
		stream.Network = cap.DefaultNetwork
		if stream.Network == "" {
			stream.Network = "tcp"
		}
	} else {
		if stream.Network == "" {
			stream.Network = cap.DefaultNetwork
		}
		if len(cap.AllowedNetworks) > 0 && !cores.ContainsString(cap.AllowedNetworks, stream.Network) {
			return protocol.StreamSettings{}, fmt.Errorf("core %q protocol %q does not support transport network %q (allowed: %s)", coreID, cap.ID, stream.Network, strings.Join(cap.AllowedNetworks, ", "))
		}
	}

	allowedSecurities := cap.AllowedSecurities
	if td, ok := cores.TransportDescriptorFor(stream.Network); ok && len(td.AllowedSecurities) > 0 {
		filtered := make([]string, 0, len(allowedSecurities))
		for _, s := range allowedSecurities {
			if cores.ContainsString(td.AllowedSecurities, s) {
				filtered = append(filtered, s)
			}
		}
		if len(filtered) > 0 {
			allowedSecurities = filtered
		}
	}

	stream.Security = strings.ToLower(strings.TrimSpace(stream.Security))
	if !cap.CanSecurity {
		stream.Security = "none"
	} else {
		if stream.Security == "" {
			if req.StreamSettings == nil && cores.ContainsString(allowedSecurities, cap.DefaultSecurity) {
				stream.Security = cap.DefaultSecurity
			} else if cores.ContainsString(allowedSecurities, "none") {
				stream.Security = "none"
			} else if len(allowedSecurities) > 0 {
				stream.Security = allowedSecurities[0]
			} else {
				stream.Security = cap.DefaultSecurity
			}
		}
		if len(allowedSecurities) > 0 && !cores.ContainsString(allowedSecurities, stream.Security) {
			if req.StreamSettings == nil || stream.Security == "" {
				stream.Security = allowedSecurities[0]
			} else {
				return protocol.StreamSettings{}, fmt.Errorf("core %q protocol %q with transport %q does not support security %q (allowed: %s)", coreID, cap.ID, stream.Network, stream.Security, strings.Join(allowedSecurities, ", "))
			}
		}
	}

	if !cap.CanSockopt {
		stream.Sockopt = nil
	}

	switch stream.Network {
	case "ws":
		if stream.WSSettings == nil {
			stream.WSSettings = &protocol.WSSettings{Path: "/"}
		}
		if stream.WSSettings.Path == "" {
			stream.WSSettings.Path = "/"
		}
	case "grpc":
		if stream.GRPCSettings == nil {
			stream.GRPCSettings = &protocol.GRPCSettings{ServiceName: "grpc"}
		}
	case "xhttp":
		if stream.XHTTPSettings == nil {
			stream.XHTTPSettings = &protocol.XHTTPSettings{Path: "/", Mode: "auto"}
		}
		if stream.XHTTPSettings.Path == "" {
			stream.XHTTPSettings.Path = "/"
		}
		if stream.XHTTPSettings.Mode == "" {
			stream.XHTTPSettings.Mode = "auto"
		}
	case "httpupgrade":
		if stream.HTTPUpgradeSettings == nil {
			stream.HTTPUpgradeSettings = &protocol.HTTPUpgradeSettings{Path: "/"}
		}
		if stream.HTTPUpgradeSettings.Path == "" {
			stream.HTTPUpgradeSettings.Path = "/"
		}
	case "xdrive":
		if err := normalizeXDriveSettings(&stream); err != nil {
			return protocol.StreamSettings{}, err
		}
	}

	switch stream.Security {
	case "reality":
		if err := normalizeInboundRealitySettings(&stream); err != nil {
			return protocol.StreamSettings{}, err
		}
	case "tls":
		normalizeInboundTLSSettings(cap, &stream)
	}

	return stream, nil
}

func normalizeXDriveSettings(stream *protocol.StreamSettings) error {
	if stream.XDriveSettings == nil {
		stream.XDriveSettings = &protocol.XDriveSettings{Service: "s3"}
	}
	x := stream.XDriveSettings
	svc := strings.TrimSpace(x.Service)
	if svc == "" {
		svc = "s3"
	}
	if strings.EqualFold(svc, "Google Drive") || strings.EqualFold(svc, "google_drive") {
		svc = "google-drive"
	} else {
		svc = strings.ToLower(svc)
	}
	x.Service = svc
	x.RemoteFolder = strings.TrimSpace(x.RemoteFolder)
	x.Extra = strings.TrimSpace(x.Extra)

	cleanedSecrets := make([]string, 0, len(x.Secrets))
	for _, s := range x.Secrets {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			cleanedSecrets = append(cleanedSecrets, trimmed)
		}
	}
	x.Secrets = cleanedSecrets

	var extraMap map[string]any
	if x.Extra != "" {
		if err := json.Unmarshal([]byte(x.Extra), &extraMap); err != nil || extraMap == nil {
			return fmt.Errorf("xdriveSettings.extra must be a valid JSON object")
		}
	}

	switch x.Service {
	case "local":
	case "google-drive":
		if len(x.Secrets) != 3 {
			return fmt.Errorf("xdrive google-drive requires 3 secrets (ClientID, ClientSecret, RefreshToken)")
		}
	case "s3":
		if len(x.Secrets) < 2 || len(x.Secrets) > 3 {
			return fmt.Errorf("xdrive s3 requires 2 or 3 secrets (AccessKey, SecretKey[, SessionToken])")
		}
		hasStructuredS3 := x.S3 != nil && strings.TrimSpace(x.S3.Endpoint) != "" && strings.TrimSpace(x.S3.Bucket) != ""
		hasExtraS3 := extraMap != nil && extraMap["s3"] != nil
		if !hasStructuredS3 && !hasExtraS3 {
			return fmt.Errorf("xdrive s3 requires s3.endpoint and s3.bucket (or an s3 object in extra JSON)")
		}
		if x.S3 != nil {
			x.S3.Endpoint = strings.TrimSpace(x.S3.Endpoint)
			x.S3.Region = strings.TrimSpace(x.S3.Region)
			x.S3.Bucket = strings.TrimSpace(x.S3.Bucket)
		}
	case "template":
		if extraMap == nil || extraMap["template"] == nil {
			return fmt.Errorf("xdrive template service requires a \"template\" object in extra JSON")
		}
	default:
		return fmt.Errorf("unsupported xdrive service %q (use s3, google-drive, template, local)", x.Service)
	}
	return nil
}

func normalizeHysteria2InboundSettings(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) (*protocol.Hysteria2Settings, error) {
	var hy2Settings *protocol.Hysteria2Settings
	if req.Hysteria2Settings != nil {
		cp := *req.Hysteria2Settings
		hy2Settings = &cp
	} else if existing != nil && existing.Hysteria2Settings != nil {
		cp := *existing.Hysteria2Settings
		hy2Settings = &cp
	} else {
		hy2Settings = &protocol.Hysteria2Settings{}
	}
	hop, hopErr := protocol.ValidatePortHopping(hy2Settings.PortHopping)
	if hopErr != nil {
		return nil, hopErr
	}
	hy2Settings.PortHopping = hop
	return hy2Settings, nil
}

func normalizeTuicInboundSettings(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) *protocol.TuicSettings {
	var tuicSettings *protocol.TuicSettings
	if req.TuicSettings != nil {
		cp := *req.TuicSettings
		tuicSettings = &cp
	} else if existing != nil && existing.TuicSettings != nil {
		cp := *existing.TuicSettings
		tuicSettings = &cp
	} else {
		tuicSettings = &protocol.TuicSettings{CongestionControl: "bbr"}
	}
	if strings.TrimSpace(tuicSettings.CongestionControl) == "" {
		tuicSettings.CongestionControl = "bbr"
	}
	return tuicSettings
}

func normalizeInboundSniffing(req protocol.UpsertInboundRequest) protocol.SniffingSettings {
	sniffing := protocol.SniffingSettings{
		Enabled:      true,
		DestOverride: xraycfg.DefaultSniffingDestOverride,
	}
	if req.Sniffing != nil {
		sniffing = *req.Sniffing
		if len(sniffing.DestOverride) == 0 {
			sniffing.DestOverride = xraycfg.DefaultSniffingDestOverride
		}
	}
	return sniffing
}

func normalizeShadowsocksInboundCreds(protoName string, req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) (method, serverPass string, err error) {
	method = strings.TrimSpace(req.Method)
	serverPass = strings.TrimSpace(req.Password)
	if protoName == "shadowsocks" {
		if method == "" {
			method = "2022-blake3-aes-128-gcm"
		}
		if serverPass == "" {
			if existing != nil && existing.Password != "" && existing.Method == method {
				serverPass = existing.Password
			} else {
				serverPass, err = xraycfg.GenerateSSPassword(method)
				if err != nil {
					return "", "", err
				}
			}
		}
	}
	return method, serverPass, nil
}

func normalizeInternalRelayClients(
	req protocol.UpsertInboundRequest,
	existing *protocol.InboundSpec,
	protoName, method string,
	stream protocol.StreamSettings,
	remark string,
) ([]protocol.ClientSpec, error) {
	if existing == nil || !isInternalRelayInbound(existing) {
		return nil, nil
	}
	clients := req.Clients
	if len(clients) == 0 {
		clients = existing.Clients
	}
	existingClientsByID := make(map[string]protocol.ClientSpec)
	for _, ec := range existing.Clients {
		if ec.ID != "" {
			existingClientsByID[ec.ID] = ec
		}
	}
	normalizedClients := make([]protocol.ClientSpec, 0, len(clients))
	for idx, c := range clients {
		nc, err := normalizeClientSpec(c, protoName, method, stream, fmt.Sprintf("%s-%d", remark, idx+1))
		if err != nil {
			return nil, err
		}
		if prev, ok := existingClientsByID[nc.ID]; ok {
			nc.Up = prev.Up
			nc.Down = prev.Down
			if prev.LastResetAt > 0 {
				nc.LastResetAt = prev.LastResetAt
			}
			if nc.Enable {
				nc.QuotaDisabled = false
			} else {
				nc.QuotaDisabled = prev.QuotaDisabled
			}
		}
		if nc.ResetDay > 0 && nc.LastResetAt == 0 {
			nc.LastResetAt = time.Now().UnixMilli()
		}
		normalizedClients = append(normalizedClients, nc)
	}
	return normalizedClients, nil
}

func normalizeWireguardInboundSettings(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) (*protocol.WireguardInboundSettings, error) {
	var wgSettings *protocol.WireguardInboundSettings
	if req.WireguardSettings != nil {
		cp := *req.WireguardSettings
		cp.Peers = append([]protocol.WireguardPeerSpec(nil), req.WireguardSettings.Peers...)
		wgSettings = &cp
	} else if existing != nil && existing.WireguardSettings != nil {
		cp := *existing.WireguardSettings
		cp.Peers = append([]protocol.WireguardPeerSpec(nil), existing.WireguardSettings.Peers...)
		wgSettings = &cp
	} else {
		wgSettings = &protocol.WireguardInboundSettings{
			MTU:        1420,
			SubnetIP:   "10.0.0.0",
			SubnetCIDR: 24,
			DNS:        "1.1.1.1, 1.0.0.1",
		}
	}
	if strings.TrimSpace(wgSettings.SecretKey) == "" {
		priv, pub, err := xraycfg.GenerateWireguardKeyPair()
		if err != nil {
			return nil, err
		}
		wgSettings.SecretKey = priv
		wgSettings.PublicKey = pub
	} else if strings.TrimSpace(wgSettings.PublicKey) == "" {
		if pub, err := xraycfg.DeriveWireguardPublicKey(wgSettings.SecretKey); err == nil {
			wgSettings.PublicKey = pub
		}
	}
	if wgSettings.MTU <= 0 {
		wgSettings.MTU = 1420
	}
	if wgSettings.SubnetCIDR <= 0 {
		wgSettings.SubnetCIDR = 24
	}
	if len(wgSettings.Peers) == 0 {
		pPriv, pPub, err := xraycfg.GenerateWireguardKeyPair()
		if err != nil {
			return nil, err
		}
		wgSettings.Peers = []protocol.WireguardPeerSpec{
			{
				PrivateKey: pPriv,
				PublicKey:  pPub,
				AllowedIPs: []string{"10.0.0.2/32"},
				KeepAlive:  25,
			},
		}
	} else {
		for i := range wgSettings.Peers {
			p := &wgSettings.Peers[i]
			if strings.TrimSpace(p.PublicKey) == "" && strings.TrimSpace(p.PrivateKey) != "" {
				if pub, err := xraycfg.DeriveWireguardPublicKey(p.PrivateKey); err == nil {
					p.PublicKey = pub
				}
			} else if strings.TrimSpace(p.PublicKey) == "" {
				pPriv, pPub, err := xraycfg.GenerateWireguardKeyPair()
				if err != nil {
					return nil, err
				}
				p.PrivateKey = pPriv
				p.PublicKey = pPub
			}
			if len(p.AllowedIPs) == 0 {
				p.AllowedIPs = []string{fmt.Sprintf("10.0.0.%d/32", i+2)}
			}
		}
	}
	return wgSettings, nil
}

func normalizeMixedInboundSettings(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) *protocol.MixedInboundSettings {
	var mixedSettings *protocol.MixedInboundSettings
	if req.MixedSettings != nil {
		cp := *req.MixedSettings
		cp.Accounts = append([]protocol.ProxyAccount(nil), req.MixedSettings.Accounts...)
		mixedSettings = &cp
	} else if existing != nil && existing.MixedSettings != nil {
		cp := *existing.MixedSettings
		cp.Accounts = append([]protocol.ProxyAccount(nil), existing.MixedSettings.Accounts...)
		mixedSettings = &cp
	} else {
		mixedSettings = &protocol.MixedInboundSettings{Auth: "noauth", UDP: false}
	}
	if strings.TrimSpace(mixedSettings.Auth) == "" {
		mixedSettings.Auth = "noauth"
	}
	return mixedSettings
}

func normalizeHTTPInboundSettings(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) *protocol.HTTPInboundSettings {
	if req.HTTPSettings != nil {
		cp := *req.HTTPSettings
		cp.Accounts = append([]protocol.ProxyAccount(nil), req.HTTPSettings.Accounts...)
		return &cp
	}
	if existing != nil && existing.HTTPSettings != nil {
		cp := *existing.HTTPSettings
		cp.Accounts = append([]protocol.ProxyAccount(nil), existing.HTTPSettings.Accounts...)
		return &cp
	}
	return &protocol.HTTPInboundSettings{}
}

func normalizeTunnelInboundSettings(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) *protocol.TunnelInboundSettings {
	var tunnelSettings *protocol.TunnelInboundSettings
	if req.TunnelSettings != nil {
		cp := *req.TunnelSettings
		tunnelSettings = &cp
	} else if existing != nil && existing.TunnelSettings != nil {
		cp := *existing.TunnelSettings
		tunnelSettings = &cp
	} else {
		tunnelSettings = &protocol.TunnelInboundSettings{Network: "tcp,udp"}
	}
	if strings.TrimSpace(tunnelSettings.Network) == "" {
		tunnelSettings.Network = "tcp,udp"
	}
	return tunnelSettings
}

func normalizeInboundSpec(req protocol.UpsertInboundRequest, existing *protocol.InboundSpec, workerName string) (*protocol.InboundSpec, error) {
	base, err := normalizeInboundBase(req, existing, workerName)
	if err != nil {
		return nil, err
	}

	stream, err := normalizeInboundStreamSettings(base.core, base.cap, req, existing)
	if err != nil {
		return nil, err
	}

	var hy2Settings *protocol.Hysteria2Settings
	if base.protoName == "hysteria2" || base.protoName == "hysteria" {
		hy2Settings, err = normalizeHysteria2InboundSettings(req, existing)
		if err != nil {
			return nil, err
		}
	}

	protoSettings, err := normalizeProtocolSettings(base.protoName, base.cap, req, existing)
	if err != nil {
		return nil, err
	}

	var tuicSettings *protocol.TuicSettings
	if base.protoName == "tuic" {
		tuicSettings = normalizeTuicInboundSettings(req, existing)
	}

	sniffing := normalizeInboundSniffing(req)
	if !base.cap.CanSniffing {
		sniffing.Enabled = false
	}

	method, serverPass, err := normalizeShadowsocksInboundCreds(base.protoName, req, existing)
	if err != nil {
		return nil, err
	}

	normalizedClients, err := normalizeInternalRelayClients(req, existing, base.protoName, method, stream, base.remark)
	if err != nil {
		return nil, err
	}

	var wgSettings *protocol.WireguardInboundSettings
	if base.protoName == "wireguard" {
		wgSettings, err = normalizeWireguardInboundSettings(req, existing)
		if err != nil {
			return nil, err
		}
	}

	var mixedSettings *protocol.MixedInboundSettings
	if base.protoName == "mixed" {
		mixedSettings = normalizeMixedInboundSettings(req, existing)
	}

	var httpSettings *protocol.HTTPInboundSettings
	if base.protoName == "http" {
		httpSettings = normalizeHTTPInboundSettings(req, existing)
	}

	var tunnelSettings *protocol.TunnelInboundSettings
	if base.protoName == "dokodemo-door" {
		tunnelSettings = normalizeTunnelInboundSettings(req, existing)
	}

	ssNetwork := strings.TrimSpace(req.SSNetwork)
	if ssNetwork == "" && existing != nil {
		ssNetwork = strings.TrimSpace(existing.SSNetwork)
	}
	if base.protoName == "shadowsocks" && ssNetwork == "" {
		ssNetwork = "tcp,udp"
	}

	decryption := strings.TrimSpace(req.Decryption)
	if decryption == "" && existing != nil {
		decryption = strings.TrimSpace(existing.Decryption)
	}
	if base.protoName == "vless" && decryption == "" {
		decryption = "none"
	}
	encryption := strings.TrimSpace(req.Encryption)
	if encryption == "" && existing != nil {
		encryption = strings.TrimSpace(existing.Encryption)
	}
	if base.protoName == "vless" && encryption == "" {
		encryption = "none"
	}
	if base.protoName == "vless" && stream.Network == "xdrive" {
		if strings.EqualFold(decryption, "none") || decryption == "" {
			return nil, fmt.Errorf("xdrive transport requires VLESS decryption (cannot be \"none\"); generate a pair via xray vlessenc or the panel generator")
		}
		if strings.EqualFold(encryption, "none") || encryption == "" {
			return nil, fmt.Errorf("xdrive transport requires VLESS encryption (cannot be \"none\"); generate a pair via xray vlessenc or the panel generator")
		}
	}

	var testseed []int
	if base.cap.SupportsTestseed {
		testseed = append([]int(nil), req.Testseed...)
		if len(testseed) == 0 && existing != nil && len(existing.Testseed) == 4 && req.StreamSettings == nil {
			testseed = append([]int(nil), existing.Testseed...)
		}
	}

	var fallbacks []protocol.FallbackSpec
	if base.cap.SupportsFallbacks {
		fallbacks = append([]protocol.FallbackSpec(nil), req.Fallbacks...)
	}

	var prevUp, prevDown, prevResetAt int64
	var prevRelayLandingID string
	if existing != nil {
		prevUp = existing.Up
		prevDown = existing.Down
		prevResetAt = existing.LastTrafficResetAt
		prevRelayLandingID = existing.RelayLandingInboundID
	}
	if base.trafficReset != "never" && prevResetAt == 0 {
		prevResetAt = time.Now().UnixMilli()
	}

	tags := protocol.NormalizeTags(req.Tags)
	if req.Tags == nil && existing != nil {
		tags = protocol.NormalizeTags(existing.Tags)
	}

	return &protocol.InboundSpec{
		ID:                    base.id,
		WorkerID:              req.WorkerID,
		Core:                  base.core,
		Tag:                   base.tag,
		Remark:                base.remark,
		Tags:                  tags,
		Protocol:              base.protoName,
		Listen:                base.listen,
		Port:                  req.Port,
		ShareHost:             strings.TrimSpace(req.ShareHost),
		SharePort:             req.SharePort,
		Enabled:               base.enabled,
		SniMux:                req.SniMux && cores.SupportsSniMux(base.core, base.protoName, stream.Security),
		Method:                method,
		Password:              serverPass,
		SSNetwork:             ssNetwork,
		IVCheck:               req.IVCheck,
		Decryption:            decryption,
		Encryption:            encryption,
		Testseed:              testseed,
		Fallbacks:             fallbacks,
		TotalGB:               req.TotalGB,
		ExpiryTime:            req.ExpiryTime,
		TrafficReset:          base.trafficReset,
		LastTrafficResetAt:    prevResetAt,
		StreamSettings:        stream,
		Sniffing:              sniffing,
		Hysteria2Settings:     hy2Settings,
		TuicSettings:          tuicSettings,
		WireguardSettings:     wgSettings,
		MixedSettings:         mixedSettings,
		HTTPSettings:          httpSettings,
		TunnelSettings:        tunnelSettings,
		ProtocolSettings:      protoSettings,
		Clients:               normalizedClients,
		Up:                    prevUp,
		Down:                  prevDown,
		RelayLandingInboundID: prevRelayLandingID,
		CreatedAt:             base.createdAt,
		UpdatedAt:             time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func normalizeClientSpec(
	c protocol.ClientSpec,
	protoName string,
	ssMethod string,
	stream protocol.StreamSettings,
	fallbackEmail string,
) (protocol.ClientSpec, error) {
	if strings.TrimSpace(c.ID) == "" {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return c, err
		}
		c.ID = "cl-" + rawID[:8]
	}
	c.Online = false
	if c.ResetDay < 0 || c.ResetDay > 28 {
		return c, fmt.Errorf("resetDay must be between 0 and 28")
	}
	if c.MaxOnlineIPs < 0 {
		c.MaxOnlineIPs = 0
	}
	if c.ResetDay > 0 && c.LastResetAt == 0 {
		c.LastResetAt = time.Now().UnixMilli()
	}
	c.Email = strings.TrimSpace(c.Email)
	if c.Email == "" {
		c.Email = fallbackEmail
	}

	switch protoName {
	case "vless", "vmess":
		if strings.TrimSpace(c.UUID) == "" {
			u, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return c, err
			}
			c.UUID = u
		}
		if protoName == "vless" && stream.Network == "tcp" && stream.Security == "reality" && strings.TrimSpace(c.Flow) == "" {
			c.Flow = "xtls-rprx-vision"
		}
	case "trojan", "hysteria2", "hysteria", "anytls", "masque", "naive", "shadowtls", "snell":
		if strings.TrimSpace(c.Password) == "" {
			p, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return c, err
			}
			c.Password = p
		}
	case "tuic":
		if strings.TrimSpace(c.UUID) == "" {
			u, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return c, err
			}
			c.UUID = u
		}
		if strings.TrimSpace(c.Password) == "" {
			p, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return c, err
			}
			c.Password = p
		}
	case "shadowsocks":
		if strings.TrimSpace(c.Password) == "" {
			p, err := xraycfg.GenerateSSPassword(ssMethod)
			if err != nil {
				return c, err
			}
			c.Password = p
		}
	}
	return c, nil
}

func normalizeProtocolSettings(protoName string, cap cores.ProtocolCapability, req protocol.UpsertInboundRequest, existing *protocol.InboundSpec) (map[string]any, error) {
	out := make(map[string]any)
	if existing != nil && existing.ProtocolSettings != nil && strings.EqualFold(existing.Protocol, protoName) {
		for k, v := range existing.ProtocolSettings {
			out[k] = v
		}
	}
	if req.ProtocolSettings != nil {
		for k, v := range req.ProtocolSettings {
			out[k] = v
		}
	}
	for _, f := range cap.Fields {
		if _, exists := out[f.Key]; !exists && f.Default != nil {
			out[f.Key] = f.Default
		}
	}
	switch protoName {
	case "hysteria":
		if raw, ok := out["udpIdleTimeout"]; ok {
			if n := toInt(raw); n != 0 && (n < 2 || n > 600) {
				return nil, fmt.Errorf("hysteria udpIdleTimeout must be between 2 and 600")
			}
		}
	case "masque":
		if strings.TrimSpace(toString(out["address"])) == "" {
			out["address"] = "10.0.0.1/24"
		}
		if strings.TrimSpace(toString(out["path"])) == "" {
			out["path"] = "/.well-known/masque/ip/{target}/{ipproto}/"
		}
	case "shadowtls":
		v := strings.TrimSpace(toString(out["version"]))
		if v == "" {
			v = "3"
		}
		if v != "1" && v != "2" && v != "3" {
			return nil, fmt.Errorf("shadowtls version must be 1, 2, or 3")
		}
		out["version"] = v
		if strings.TrimSpace(toString(out["handshakeServer"])) == "" {
			out["handshakeServer"] = "www.microsoft.com"
		}
		if toInt(out["handshakePort"]) <= 0 {
			out["handshakePort"] = 443
		}
	case "snell":
		v := strings.TrimSpace(toString(out["version"]))
		if v == "" {
			v = "5"
		}
		if v != "5" && v != "6" {
			return nil, fmt.Errorf("snell version must be 5 or 6")
		}
		out["version"] = v
		if strings.TrimSpace(toString(out["psk"])) == "" {
			psk, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return nil, err
			}
			out["psk"] = strings.ReplaceAll(psk, "-", "")
		}
	case "direct":
		if addr := strings.TrimSpace(toString(out["overrideAddress"])); addr != "" {
			out["overrideAddress"] = addr
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case string:
		var parsed int
		_, _ = fmt.Sscanf(strings.TrimSpace(n), "%d", &parsed)
		return parsed
	default:
		return 0
	}
}
