package probe

import (
	"context"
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
	"github.com/wkwbk/MiHub/internal/agent/shareuri"
	"github.com/wkwbk/MiHub/internal/core"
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
		srv := protocol.MapSliceFirst(ob.Settings, "servers")
		if srv == nil {
			return "", fmt.Errorf("socks outbound missing servers")
		}
		host := protocol.MapStr(srv, "address")
		port := protocol.MapInt(srv, "port")
		if host == "" || port <= 0 {
			return "", fmt.Errorf("socks outbound missing host or port")
		}
		u := url.URL{
			Scheme:   "socks5",
			Host:     net.JoinHostPort(host, strconv.Itoa(port)),
			Fragment: ob.Tag,
		}
		if usr := protocol.MapSliceFirst(srv, "users"); usr != nil {
			uname := protocol.MapStr(usr, "user")
			pass := protocol.MapStr(usr, "pass")
			if uname != "" {
				u.User = url.UserPassword(uname, pass)
			}
		}
		return u.String(), nil

	case "vless":
		vnext := protocol.MapSliceFirst(ob.Settings, "vnext")
		if vnext == nil {
			return "", fmt.Errorf("vless outbound missing vnext")
		}
		host := protocol.MapStr(vnext, "address")
		port := protocol.MapInt(vnext, "port")
		usr := protocol.MapSliceFirst(vnext, "users")
		uuid := protocol.MapStr(usr, "id")
		if host == "" || port <= 0 || uuid == "" {
			return "", fmt.Errorf("vless outbound incomplete")
		}
		var stream protocol.StreamSettings
		if ob.StreamSettings != nil {
			stream = *ob.StreamSettings
		}
		return shareuri.BuildVLESS(uuid, net.JoinHostPort(host, strconv.Itoa(port)), ob.Tag, "", protocol.MapStr(usr, "flow"), stream, shareuri.SecurityQueryOptions{
			IncludeAllowInsecure: true,
		}), nil

	case "vmess":
		vnext := protocol.MapSliceFirst(ob.Settings, "vnext")
		if vnext == nil {
			return "", fmt.Errorf("vmess outbound missing vnext")
		}
		host := protocol.MapStr(vnext, "address")
		port := protocol.MapInt(vnext, "port")
		usr := protocol.MapSliceFirst(vnext, "users")
		uuid := protocol.MapStr(usr, "id")
		if host == "" || port <= 0 || uuid == "" {
			return "", fmt.Errorf("vmess outbound incomplete")
		}
		var stream protocol.StreamSettings
		if ob.StreamSettings != nil {
			stream = *ob.StreamSettings
		}
		return shareuri.BuildVMess(host, port, uuid, ob.Tag, stream), nil

	case "trojan":
		srv := protocol.MapSliceFirst(ob.Settings, "servers")
		if srv == nil {
			return "", fmt.Errorf("trojan outbound missing servers")
		}
		host := protocol.MapStr(srv, "address")
		port := protocol.MapInt(srv, "port")
		pwd := protocol.MapStr(srv, "password")
		if host == "" || port <= 0 || pwd == "" {
			return "", fmt.Errorf("trojan outbound incomplete")
		}
		var stream protocol.StreamSettings
		if ob.StreamSettings != nil {
			stream = *ob.StreamSettings
		}
		return shareuri.BuildTrojan(pwd, net.JoinHostPort(host, strconv.Itoa(port)), ob.Tag, stream, shareuri.SecurityQueryOptions{
			IncludeAllowInsecure: true,
		}), nil

	case "shadowsocks", "ss":
		srv := protocol.MapSliceFirst(ob.Settings, "servers")
		if srv == nil {
			return "", fmt.Errorf("shadowsocks outbound missing servers")
		}
		host := protocol.MapStr(srv, "address")
		port := protocol.MapInt(srv, "port")
		method := protocol.MapStr(srv, "method")
		pwd := protocol.MapStr(srv, "password")
		if host == "" || port <= 0 || method == "" || pwd == "" {
			return "", fmt.Errorf("shadowsocks outbound incomplete")
		}
		uri := core.SerializeNodeIRToURL(&core.NodeIR{
			Name:     ob.Tag,
			Protocol: "ss",
			Server:   host,
			Port:     port,
			Auth:     &core.NodeIRAuth{Cipher: method, Password: pwd},
		})
		if uri == "" {
			return "", fmt.Errorf("shadowsocks outbound serialization failed")
		}
		return uri, nil

	case "http", "https":
		srv := protocol.MapSliceFirst(ob.Settings, "servers")
		if srv == nil {
			return "", fmt.Errorf("http outbound missing servers")
		}
		host := protocol.MapStr(srv, "address")
		port := protocol.MapInt(srv, "port")
		if host == "" || port <= 0 {
			return "", fmt.Errorf("http outbound missing host or port")
		}
		auth := &core.NodeIRAuth{}
		if usr := protocol.MapSliceFirst(srv, "users"); usr != nil {
			auth.Username = protocol.MapStr(usr, "user")
			auth.Password = protocol.MapStr(usr, "pass")
		}
		targetProto := proto
		tls := &core.NodeIRTls{Enabled: proto == "https", Security: "none"}
		if ob.StreamSettings != nil && strings.EqualFold(strings.TrimSpace(ob.StreamSettings.Security), "tls") {
			targetProto = "https"
			tls.Enabled = true
			tls.Security = "tls"
			if ob.StreamSettings.TLSSettings != nil {
				t := ob.StreamSettings.TLSSettings
				if sni := strings.TrimSpace(t.ServerName); sni != "" {
					tls.SNI = core.StrPtr(sni)
				}
				if t.AllowInsecure {
					tls.SkipCertVerify = core.BoolPtr(true)
				}
				if fp := strings.TrimSpace(t.Fingerprint); fp != "" {
					tls.ClientFingerprint = fp
				}
				if len(t.ALPN) > 0 {
					tls.ALPN = append([]string(nil), t.ALPN...)
				}
			}
		} else if proto == "https" {
			tls.Security = "tls"
		}
		uri := core.SerializeNodeIRToURL(&core.NodeIR{
			Name:     ob.Tag,
			Protocol: targetProto,
			Server:   host,
			Port:     port,
			Auth:     auth,
			TLS:      tls,
		})
		if uri == "" {
			return "", fmt.Errorf("http outbound serialization failed")
		}
		return uri, nil

	default:
		return "", fmt.Errorf("unsupported outbound protocol %q for URI probing", ob.Protocol)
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
	core := DetectEngineWithOptions(EngineSingBox, DetectOptions{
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
			results[i] = probeDirectOutbound(ctx, ob, testURL, opts.Timeout, nowStr, opts.AllowPrivate)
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
			CoreBin:      coreBin,
			XrayBin:      opts.XrayBin,
			MihomoBin:    opts.MihomoBin,
			DataDir:      opts.DataDir,
			Engine:       opts.Engine,
			Mode:         "geo",
			TestURL:      testURL,
			Timeout:      opts.Timeout,
			AllowPrivate: opts.AllowPrivate,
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
	switch strings.ToLower(strings.TrimSpace(ob.DomainStrategy)) {
	case "ipv4_only":
		dialNet = "tcp4"
	case "ipv6_only":
		dialNet = "tcp6"
	}

	var customTr http.RoundTripper
	if dialNet != "tcp" {
		tr := &http.Transport{
			Proxy:               nil,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: timeout,
			DialContext: func(dCtx context.Context, _, addr string) (net.Conn, error) {
				return netutil.SafeDialContext(dCtx, dialNet, addr, netutil.DialOptions{
					Timeout:      timeout,
					AllowPrivate: allowPrivate,
				})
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
		Timeout:      timeout,
		AllowPrivate: allowPrivate,
		Transport:    customTr,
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

	secretKey := protocol.MapStr(ob.Settings, "secretKey")
	addrs := protocol.MapStrSlice(ob.Settings, "address")
	peer := protocol.MapSliceFirst(ob.Settings, "peers")
	peerPub := protocol.MapStr(peer, "publicKey")
	endpoint := protocol.MapStr(peer, "endpoint")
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

func buildWireGuardProbeConfig(ob protocol.OutboundSpec, secretKey string, addrs []string, peerPub, peerHost string, peerPort, localPort int) map[string]any {
	peerObj := map[string]any{
		"address":     peerHost,
		"port":        peerPort,
		"public_key":  peerPub,
		"allowed_ips": []string{"0.0.0.0/0", "::/0"},
	}
	if res := protocol.MapIntSlice(ob.Settings, "reserved"); len(res) == 3 {
		peerObj["reserved"] = res
	}
	ep := map[string]any{
		"type":        "wireguard",
		"tag":         "wg-out",
		"address":     addrs,
		"private_key": secretKey,
		"peers":       []map[string]any{peerObj},
	}
	if mtu := protocol.MapInt(ob.Settings, "mtu"); mtu > 0 {
		ep["mtu"] = mtu
	}
	return map[string]any{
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

	cfg := buildWireGuardProbeConfig(ob, secretKey, addrs, peerPub, peerHost, peerPort, localPort)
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
	if err := startChildCmd(cmd); err != nil {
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
