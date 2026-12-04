package probe

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/netutil"
)

// BuildOutboundProbeURI converts a structured OutboundSpec into a proxy URI consumable by the probe engine.
func BuildOutboundProbeURI(ob protocol.OutboundSpec) (string, error) {
	if raw := strings.TrimSpace(ob.SourceURI); raw != "" {
		return raw, nil
	}
	proto := strings.ToLower(strings.TrimSpace(ob.Protocol))
	switch proto {
	case "socks", "socks5":
		srv := mapSliceFirst(ob.Settings, "servers")
		if srv == nil {
			return "", fmt.Errorf("socks outbound missing servers")
		}
		host := mapStr(srv, "address")
		port := mapIntVal(srv, "port")
		if host == "" || port <= 0 {
			return "", fmt.Errorf("socks outbound missing host or port")
		}
		u := url.URL{
			Scheme:   "socks5",
			Host:     net.JoinHostPort(host, strconv.Itoa(port)),
			Fragment: ob.Tag,
		}
		if usr := mapSliceFirst(srv, "users"); usr != nil {
			uname := mapStr(usr, "user")
			pass := mapStr(usr, "pass")
			if uname != "" {
				u.User = url.UserPassword(uname, pass)
			}
		}
		return u.String(), nil

	case "vless":
		vnext := mapSliceFirst(ob.Settings, "vnext")
		if vnext == nil {
			return "", fmt.Errorf("vless outbound missing vnext")
		}
		host := mapStr(vnext, "address")
		port := mapIntVal(vnext, "port")
		usr := mapSliceFirst(vnext, "users")
		uuid := mapStr(usr, "id")
		if host == "" || port <= 0 || uuid == "" {
			return "", fmt.Errorf("vless outbound incomplete")
		}
		q := url.Values{}
		applyOutboundStreamQuery(q, ob.StreamSettings)
		if flow := mapStr(usr, "flow"); flow != "" {
			q.Set("flow", flow)
		}
		return fmt.Sprintf("vless://%s@%s?%s#%s", uuid, net.JoinHostPort(host, strconv.Itoa(port)), q.Encode(), url.PathEscape(ob.Tag)), nil

	case "vmess":
		vnext := mapSliceFirst(ob.Settings, "vnext")
		if vnext == nil {
			return "", fmt.Errorf("vmess outbound missing vnext")
		}
		host := mapStr(vnext, "address")
		port := mapIntVal(vnext, "port")
		usr := mapSliceFirst(vnext, "users")
		uuid := mapStr(usr, "id")
		if host == "" || port <= 0 || uuid == "" {
			return "", fmt.Errorf("vmess outbound incomplete")
		}
		payload := map[string]any{
			"v":    "2",
			"ps":   ob.Tag,
			"add":  host,
			"port": strconv.Itoa(port),
			"id":   uuid,
			"aid":  "0",
			"net":  "tcp",
			"tls":  "",
		}
		if s := ob.StreamSettings; s != nil {
			if s.Network != "" {
				payload["net"] = s.Network
			}
			if s.WSSettings != nil {
				payload["path"] = s.WSSettings.Path
				payload["host"] = s.WSSettings.Host
			}
			if strings.EqualFold(s.Security, "tls") {
				payload["tls"] = "tls"
				if s.TLSSettings != nil && s.TLSSettings.ServerName != "" {
					payload["sni"] = s.TLSSettings.ServerName
				}
			}
		}
		raw, _ := json.Marshal(payload)
		return "vmess://" + base64.StdEncoding.EncodeToString(raw), nil

	case "trojan":
		srv := mapSliceFirst(ob.Settings, "servers")
		if srv == nil {
			return "", fmt.Errorf("trojan outbound missing servers")
		}
		host := mapStr(srv, "address")
		port := mapIntVal(srv, "port")
		pwd := mapStr(srv, "password")
		if host == "" || port <= 0 || pwd == "" {
			return "", fmt.Errorf("trojan outbound incomplete")
		}
		q := url.Values{}
		applyOutboundStreamQuery(q, ob.StreamSettings)
		return fmt.Sprintf("trojan://%s@%s?%s#%s", url.PathEscape(pwd), net.JoinHostPort(host, strconv.Itoa(port)), q.Encode(), url.PathEscape(ob.Tag)), nil

	default:
		return "", fmt.Errorf("unsupported outbound protocol %q for URI probing", ob.Protocol)
	}
}

func applyOutboundStreamQuery(q url.Values, s *protocol.StreamSettings) {
	if s == nil {
		q.Set("type", "tcp")
		q.Set("security", "none")
		return
	}
	netType := strings.ToLower(strings.TrimSpace(s.Network))
	if netType == "" {
		netType = "tcp"
	}
	sec := strings.ToLower(strings.TrimSpace(s.Security))
	if sec == "" {
		sec = "none"
	}
	q.Set("type", netType)
	q.Set("security", sec)
	if s.WSSettings != nil {
		if s.WSSettings.Path != "" {
			q.Set("path", s.WSSettings.Path)
		}
		if s.WSSettings.Host != "" {
			q.Set("host", s.WSSettings.Host)
		}
	}
	if s.GRPCSettings != nil && s.GRPCSettings.ServiceName != "" {
		q.Set("serviceName", s.GRPCSettings.ServiceName)
	}
	if s.TLSSettings != nil {
		if s.TLSSettings.ServerName != "" {
			q.Set("sni", s.TLSSettings.ServerName)
		}
		if len(s.TLSSettings.ALPN) > 0 {
			q.Set("alpn", strings.Join(s.TLSSettings.ALPN, ","))
		}
		if s.TLSSettings.AllowInsecure {
			q.Set("allowInsecure", "1")
		}
	}
	if s.RealitySettings != nil {
		if len(s.RealitySettings.ServerNames) > 0 && s.RealitySettings.ServerNames[0] != "" {
			q.Set("sni", s.RealitySettings.ServerNames[0])
		}
		if s.RealitySettings.PublicKey != "" {
			q.Set("pbk", s.RealitySettings.PublicKey)
		}
		if len(s.RealitySettings.ShortIds) > 0 && s.RealitySettings.ShortIds[0] != "" {
			q.Set("sid", s.RealitySettings.ShortIds[0])
		}
		if s.RealitySettings.Fingerprint != "" {
			q.Set("fp", s.RealitySettings.Fingerprint)
		}
	}
}

// TestOutbounds probes latency and exit country/IP for a list of OutboundSpec items.
func TestOutbounds(ctx context.Context, coreBin string, outbounds []protocol.OutboundSpec, opts Options) []protocol.OutboundTestResult {
	if opts.Timeout <= 0 || opts.Timeout > 25*time.Second {
		opts.Timeout = 5 * time.Second
	}
	testURL := strings.TrimSpace(opts.TestURL)
	if testURL == "" {
		testURL = defaultTestURL
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	results := make([]protocol.OutboundTestResult, len(outbounds))
	core := DetectCoreWithOptions(DetectOptions{
		ExplicitBin: coreBin,
		DataDir:     opts.DataDir,
	})

	var uriTargets []protocol.ProbeTarget
	var uriIndices []int

	for i, ob := range outbounds {
		proto := strings.ToLower(strings.TrimSpace(ob.Protocol))
		results[i] = protocol.OutboundTestResult{
			ID:       ob.ID,
			Tag:      ob.Tag,
			Protocol: proto,
			TestedAt: nowStr,
		}

		switch proto {
		case "blackhole":
			results[i].OK = true
			results[i].ProbeMode = "skipped"
		case "freedom":
			results[i] = probeDirectOutbound(ctx, ob, testURL, opts.Timeout, nowStr, opts.AllowPrivateForTest)
		case "wireguard":
			results[i] = probeWireGuardOutbound(ctx, core, ob, testURL, opts.Timeout, nowStr)
		default:
			uri, err := BuildOutboundProbeURI(ob)
			if err != nil {
				results[i].ProbeMode = "skipped"
				results[i].Error = err.Error()
				continue
			}
			uriTargets = append(uriTargets, protocol.ProbeTarget{
				ID:   ob.ID,
				Name: ob.Tag,
				URL:  uri,
			})
			uriIndices = append(uriIndices, i)
		}
	}

	if len(uriTargets) > 0 {
		probeResults := RunWithOptions(ctx, uriTargets, Options{
			CoreBin:             coreBin,
			XrayBin:             opts.XrayBin,
			DataDir:             opts.DataDir,
			Engine:              opts.Engine,
			Mode:                "geo",
			TestURL:             testURL,
			Timeout:             opts.Timeout,
			AllowPrivateForTest: opts.AllowPrivateForTest,
		})
		for j, idx := range uriIndices {
			pr := probeResults[j]
			results[idx].OK = pr.OK
			results[idx].LatencyMs = pr.LatencyMs
			results[idx].ProbeMode = pr.ProbeMode
			results[idx].CoreEngine = pr.CoreEngine
			results[idx].ExitIP = pr.ExitIP
			results[idx].Country = pr.Country
			results[idx].ASN = pr.ASN
			results[idx].Org = pr.Org
			results[idx].Error = pr.Error
		}
	}

	return results
}

func probeDirectOutbound(ctx context.Context, ob protocol.OutboundSpec, testURL string, timeout time.Duration, nowStr string, allowPrivate bool) protocol.OutboundTestResult {
	res := protocol.OutboundTestResult{
		ID:        ob.ID,
		Tag:       ob.Tag,
		Protocol:  strings.ToLower(ob.Protocol),
		ProbeMode: "direct",
		TestedAt:  nowStr,
	}
	if !allowPrivate {
		if _, err := netutil.ValidatePublicNetworkURL(testURL); err != nil {
			res.Error = err.Error()
			return res
		}
	}

	dialNet := "tcp"
	ipNet := "ip"
	switch strings.ToLower(strings.TrimSpace(ob.DomainStrategy)) {
	case "ipv4_only":
		dialNet = "tcp4"
		ipNet = "ip4"
	case "ipv6_only":
		dialNet = "tcp6"
		ipNet = "ip6"
	}

	var customTr http.RoundTripper
	if dialNet != "tcp" {
		dialer := &net.Dialer{Timeout: timeout}
		tr := &http.Transport{
			Proxy:               nil,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: timeout,
			DialContext: func(dCtx context.Context, _, addr string) (net.Conn, error) {
				if allowPrivate {
					return dialer.DialContext(dCtx, dialNet, addr)
				}
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				cleanHost := strings.Trim(strings.TrimSpace(host), "[]")
				if netutil.IsUnsafeHostname(cleanHost) {
					return nil, fmt.Errorf("blocked internal destination: %s", cleanHost)
				}
				if ip := net.ParseIP(cleanHost); ip != nil {
					if netutil.IsPrivateOrReservedIP(ip) {
						return nil, fmt.Errorf("blocked private or reserved IP: %s", cleanHost)
					}
					return dialer.DialContext(dCtx, dialNet, addr)
				}
				ips, err := net.DefaultResolver.LookupIP(dCtx, ipNet, cleanHost)
				if err != nil || len(ips) == 0 {
					if err != nil {
						return nil, err
					}
					return nil, fmt.Errorf("DNS resolution returned no IPs for %s", cleanHost)
				}
				for _, ip := range ips {
					if netutil.IsPrivateOrReservedIP(ip) {
						return nil, fmt.Errorf("DNS resolved %s to private/reserved IP %s", cleanHost, ip.String())
					}
				}
				return dialer.DialContext(dCtx, dialNet, net.JoinHostPort(ips[0].String(), port))
			},
		}
		defer tr.CloseIdleConnections()
		customTr = tr
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	start := time.Now()
	resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Timeout:             timeout,
		AllowPrivateForTest: allowPrivate,
		Transport:           customTr,
	})
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return res
	}
	res.OK = true

	var geoRes protocol.ProbeResult
	geoClient := &http.Client{Timeout: timeout}
	if customTr != nil {
		geoClient.Transport = customTr
	}
	fetchExitGeo(ctx, geoClient, &geoRes)
	res.ExitIP = geoRes.ExitIP
	res.Country = geoRes.Country
	res.ASN = geoRes.ASN
	res.Org = geoRes.Org
	return res
}

func probeWireGuardOutbound(
	ctx context.Context,
	core CoreInfo,
	ob protocol.OutboundSpec,
	testURL string,
	timeout time.Duration,
	nowStr string,
) protocol.OutboundTestResult {
	res := protocol.OutboundTestResult{
		ID:       ob.ID,
		Tag:      ob.Tag,
		Protocol: "wireguard",
		TestedAt: nowStr,
	}

	secretKey := mapStr(ob.Settings, "secretKey")
	addrs := mapStrSlice(ob.Settings, "address")
	peer := mapSliceFirst(ob.Settings, "peers")
	peerPub := mapStr(peer, "publicKey")
	endpoint := mapStr(peer, "endpoint")
	if secretKey == "" || len(addrs) == 0 || peerPub == "" || endpoint == "" {
		res.ProbeMode = "skipped"
		res.Error = "wireguard 配置不完整"
		return res
	}

	if core.Engine == "sing-box" {
		if wgRes, ok := runSingboxWireGuardProbe(ctx, core.Path, ob, secretKey, addrs, peerPub, endpoint, testURL, timeout, nowStr); ok {
			return wgRes
		}
	}

	// Fallback: resolve endpoint host and verify UDP socket reachability.
	host, portStr, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" || portStr == "" {
		res.ProbeMode = "tcp-fallback"
		res.Error = "wireguard endpoint 格式无效"
		return res
	}
	res.ProbeMode = "tcp-fallback"
	dialer := &net.Dialer{Timeout: timeout}
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "udp", net.JoinHostPort(host, portStr))
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	_ = conn.Close()
	res.OK = true
	return res
}

func runSingboxWireGuardProbe(
	ctx context.Context,
	binPath string,
	ob protocol.OutboundSpec,
	secretKey string,
	addrs []string,
	peerPub string,
	endpoint string,
	testURL string,
	timeout time.Duration,
	nowStr string,
) (protocol.OutboundTestResult, bool) {
	res := protocol.OutboundTestResult{
		ID:         ob.ID,
		Tag:        ob.Tag,
		Protocol:   "wireguard",
		ProbeMode:  "core",
		CoreEngine: "sing-box",
		TestedAt:   nowStr,
	}
	peerHost, peerPortStr, err := net.SplitHostPort(endpoint)
	peerPort, _ := strconv.Atoi(peerPortStr)
	if err != nil || peerHost == "" || peerPort <= 0 {
		return res, false
	}
	localPort, err := allocateFreePort()
	if err != nil {
		return res, false
	}
	tmpDir, err := os.MkdirTemp("", "mihub-wg-probe-*")
	if err != nil {
		return res, false
	}
	defer os.RemoveAll(tmpDir)

	peerObj := map[string]any{
		"address":     peerHost,
		"port":        peerPort,
		"public_key":  peerPub,
		"allowed_ips": []string{"0.0.0.0/0", "::/0"},
	}
	if rawRes, ok := ob.Settings["reserved"].([]any); ok && len(rawRes) == 3 {
		var ints []int
		for _, v := range rawRes {
			if f, ok := v.(float64); ok {
				ints = append(ints, int(f))
			}
		}
		if len(ints) == 3 {
			peerObj["reserved"] = ints
		}
	} else if intRes, ok := ob.Settings["reserved"].([]int); ok && len(intRes) == 3 {
		peerObj["reserved"] = intRes
	}
	ep := map[string]any{
		"type":        "wireguard",
		"tag":         "wg-out",
		"address":     addrs,
		"private_key": secretKey,
		"peers":       []map[string]any{peerObj},
	}
	if mtu := mapIntVal(ob.Settings, "mtu"); mtu > 0 {
		ep["mtu"] = mtu
	}
	cfg := map[string]any{
		"log": map[string]any{"level": "error"},
		"inbounds": []map[string]any{
			{
				"type":        "http",
				"tag":         "in-wg",
				"listen":      "127.0.0.1",
				"listen_port": localPort,
			},
		},
		"endpoints": []map[string]any{ep},
		"outbounds": []map[string]any{
			{"type": "direct", "tag": "direct"},
		},
		"route": map[string]any{
			"rules": []map[string]any{
				{"inbound": []string{"in-wg"}, "outbound": "wg-out"},
			},
			"final": "wg-out",
		},
	}
	cfgBytes, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return res, false
	}
	cfgPath := filepath.Join(tmpDir, "config.json")
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		return res, false
	}
	cmd := exec.CommandContext(ctx, binPath, "run", "-c", cfgPath)
	applySysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return res, false
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	if !waitForPort(ctx, fmt.Sprintf("127.0.0.1:%d", localPort), 2500*time.Millisecond) {
		return res, false
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", localPort))
	transport := &http.Transport{
		Proxy:               http.ProxyURL(proxyURL),
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: timeout,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		res.Error = err.Error()
		return res, true
	}
	start := time.Now()
	resp, err := client.Do(req)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res, true
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return res, true
	}
	res.OK = true
	var geoRes protocol.ProbeResult
	fetchExitGeo(ctx, client, &geoRes)
	res.ExitIP = geoRes.ExitIP
	res.Country = geoRes.Country
	res.ASN = geoRes.ASN
	res.Org = geoRes.Org
	return res, true
}

func mapSliceFirst(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	switch list := m[key].(type) {
	case []map[string]any:
		if len(list) > 0 {
			return list[0]
		}
	case []any:
		if len(list) > 0 {
			if item, ok := list[0].(map[string]any); ok {
				return item
			}
		}
	}
	return nil
}

func mapStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func mapIntVal(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	default:
		return 0
	}
}

func mapStrSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	switch list := m[key].(type) {
	case []string:
		return list
	case []any:
		out := make([]string, 0, len(list))
		for _, v := range list {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}
