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
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/netutil"
)

const (
	defaultTestURL     = "https://www.gstatic.com/generate_204"
	defaultDownloadURL = "https://speed.cloudflare.com/__down?bytes=5000000"
	maxDownloadBytes   = 5 * 1024 * 1024
)

// Options controls probe execution behavior.
type Options struct {
	CoreBin             string
	XrayBin             string
	DataDir             string
	Engine              string // "" | "auto" | "sing-box" | "xray"
	Mode                string // latency | geo | speed
	TestURL             string
	DownloadURL         string
	Timeout             time.Duration
	AllowPrivateForTest bool
}

type coreProbeItem struct {
	Index     int
	Target    protocol.ProbeTarget
	Parsed    *ParsedProxy
	LocalPort int
}

// RunWithOptions executes real multi-protocol probing via local sing-box/xray when available,
// gracefully falling back to TCP/HTTP reachability probing with `probeMode: "tcp-fallback"`.
func RunWithOptions(ctx context.Context, targets []protocol.ProbeTarget, opts Options) []protocol.ProbeResult {
	if opts.Timeout <= 0 || opts.Timeout > 25*time.Second {
		opts.Timeout = 5 * time.Second
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "geo" && mode != "speed" {
		mode = "latency"
	}
	testURL := strings.TrimSpace(opts.TestURL)
	if testURL == "" {
		testURL = defaultTestURL
	}
	downloadURL := strings.TrimSpace(opts.DownloadURL)
	if downloadURL == "" {
		downloadURL = defaultDownloadURL
	}

	results := make([]protocol.ProbeResult, len(targets))
	cores := DetectAllCores(DetectOptions{
		ExplicitBin:     opts.CoreBin,
		ExplicitXrayBin: opts.XrayBin,
		DataDir:         opts.DataDir,
	})

	singboxItems := make([]coreProbeItem, 0, len(targets))
	xrayItems := make([]coreProbeItem, 0, len(targets))
	fallbackIndices := make([]int, 0, len(targets))
	var fallbackMu sync.Mutex

	if len(cores) > 0 {
		for i, t := range targets {
			parsed, err := ParseProxyURI(t.URL)
			if err != nil {
				fallbackIndices = append(fallbackIndices, i)
				continue
			}
			chosen, ok := selectEngineForProxy(parsed, opts.Engine, cores)
			if !ok {
				fallbackIndices = append(fallbackIndices, i)
				continue
			}
			port, err := allocateFreePort()
			if err != nil {
				fallbackIndices = append(fallbackIndices, i)
				continue
			}
			item := coreProbeItem{
				Index:     i,
				Target:    t,
				Parsed:    parsed,
				LocalPort: port,
			}
			if chosen.Engine == EngineXray {
				xrayItems = append(xrayItems, item)
			} else {
				singboxItems = append(singboxItems, item)
			}
		}
	} else {
		for i := range targets {
			fallbackIndices = append(fallbackIndices, i)
		}
	}

	var batchWG sync.WaitGroup
	runEngineBatch := func(core CoreInfo, items []coreProbeItem) {
		if len(items) == 0 {
			return
		}
		batchWG.Add(1)
		go func() {
			defer batchWG.Done()
			if err := runCoreBatch(ctx, core, items, mode, testURL, downloadURL, opts.Timeout, results); err != nil {
				fallbackMu.Lock()
				for _, it := range items {
					fallbackIndices = append(fallbackIndices, it.Index)
				}
				fallbackMu.Unlock()
			}
		}()
	}
	if sbCore, ok := cores[EngineSingBox]; ok {
		runEngineBatch(sbCore, singboxItems)
	}
	if xrCore, ok := cores[EngineXray]; ok {
		runEngineBatch(xrCore, xrayItems)
	}
	batchWG.Wait()

	if len(fallbackIndices) > 0 {
		sem := make(chan struct{}, 16)
		var wg sync.WaitGroup
		for _, idx := range fallbackIndices {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				results[i] = probeFallbackOne(ctx, targets[i], opts.Timeout, opts.AllowPrivateForTest)
			}(idx)
		}
		wg.Wait()
	}

	return results
}

func selectEngineForProxy(p *ParsedProxy, requestedEngine string, cores map[string]CoreInfo) (CoreInfo, bool) {
	if p == nil || len(cores) == 0 {
		return CoreInfo{}, false
	}
	req := strings.ToLower(strings.TrimSpace(requestedEngine))
	if req == EngineSingBox || req == "singbox" {
		c, ok := cores[EngineSingBox]
		return c, ok
	}
	if req == EngineXray || req == "xray-core" {
		c, ok := cores[EngineXray]
		return c, ok
	}

	// Auto routing by protocol/transport/TLS feature support.
	netType := strings.ToLower(strings.TrimSpace(p.Network))
	if netType == "xhttp" || netType == "splithttp" || netType == "kcp" || strings.TrimSpace(p.ECH) != "" {
		c, ok := cores[EngineXray]
		return c, ok
	}
	switch p.Scheme {
	case "hysteria2", "tuic", "anytls":
		c, ok := cores[EngineSingBox]
		return c, ok
	default:
		if c, ok := cores[EngineSingBox]; ok {
			return c, true
		}
		c, ok := cores[EngineXray]
		return c, ok
	}
}

func allocateFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

func runCoreBatch(
	ctx context.Context,
	core CoreInfo,
	items []coreProbeItem,
	mode string,
	testURL string,
	downloadURL string,
	timeout time.Duration,
	results []protocol.ProbeResult,
) error {
	tmpDir, err := os.MkdirTemp("", "mihub-probe-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	var cfgBytes []byte
	var cmd *exec.Cmd

	cfgPath := filepath.Join(tmpDir, "config.json")
	if core.Engine == EngineXray {
		cfgBytes, err = BuildXrayProbeConfig(items)
	} else {
		cfgBytes, err = BuildSingBoxProbeConfig(items)
	}
	if err != nil {
		return err
	}
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		return err
	}
	cmd = exec.CommandContext(ctx, core.Path, "run", "-c", cfgPath)
	applySysProcAttr(cmd)

	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	ready := waitForPort(ctx, fmt.Sprintf("127.0.0.1:%d", items[0].LocalPort), 2500*time.Millisecond)
	if !ready {
		return fmt.Errorf("%s failed to open local proxy listener", core.Engine)
	}

	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	for _, it := range items {
		wg.Add(1)
		go func(item coreProbeItem) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[item.Index] = probeViaLocalProxy(ctx, core.Engine, item, mode, testURL, downloadURL, timeout)
		}(it)
	}
	wg.Wait()
	return nil
}

func waitForPort(ctx context.Context, addr string, maxWait time.Duration) bool {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
	return false
}

func probeViaLocalProxy(
	ctx context.Context,
	engine string,
	item coreProbeItem,
	mode string,
	testURL string,
	downloadURL string,
	timeout time.Duration,
) protocol.ProbeResult {
	res := protocol.ProbeResult{
		ID:         item.Target.ID,
		Name:       firstNonEmpty(item.Target.Name, item.Parsed.Name),
		URL:        item.Target.URL,
		Host:       item.Parsed.Server,
		Port:       item.Parsed.Port,
		Mode:       "proxy-http",
		ProbeMode:  "core",
		CoreEngine: engine,
	}

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", item.LocalPort))
	transport := &http.Transport{
		Proxy:               http.ProxyURL(proxyURL),
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: timeout,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}

	// 1. Real handshake URLTest latency
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	start := time.Now()
	resp, err := client.Do(req)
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

	// 2. Exit IP / Country / ASN lookup via proxy
	if mode == "geo" || mode == "speed" {
		fetchExitGeo(ctx, client, &res)
	}

	// 3. Optional download throughput test
	if mode == "speed" {
		speedClient := &http.Client{
			Transport: transport,
			Timeout:   8 * time.Second,
		}
		dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
		if err == nil {
			dlStart := time.Now()
			dlResp, err := speedClient.Do(dlReq)
			if err == nil {
				n, _ := io.Copy(io.Discard, io.LimitReader(dlResp.Body, maxDownloadBytes))
				_ = dlResp.Body.Close()
				elapsed := time.Since(dlStart).Seconds()
				if elapsed > 0 && n > 0 {
					mbps := (float64(n) * 8.0) / (elapsed * 1_000_000.0)
					res.SpeedMbps = float64(int(mbps*100)) / 100
				}
			}
		}
	}

	return res
}

func fetchExitGeo(ctx context.Context, client *http.Client, res *protocol.ProbeResult) {
	endpoints := []string{"https://api.ip.sb/geoip", "https://ipinfo.io/json"}
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "curl/8.0")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		_ = resp.Body.Close()
		if resp.StatusCode != 200 || len(body) == 0 {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal(body, &data); err != nil {
			continue
		}
		if ip, ok := data["ip"].(string); ok && ip != "" {
			res.ExitIP = ip
		}
		if cc, ok := data["country_code"].(string); ok && cc != "" {
			res.Country = cc
		} else if cc, ok := data["country"].(string); ok && cc != "" {
			res.Country = cc
		}
		if asnNum, ok := data["asn"].(float64); ok && asnNum > 0 {
			res.ASN = fmt.Sprintf("AS%d", int(asnNum))
		}
		if org, ok := data["asn_organization"].(string); ok && org != "" {
			res.Org = org
		} else if org, ok := data["org"].(string); ok && org != "" {
			res.Org = org
			if res.ASN == "" && strings.HasPrefix(org, "AS") {
				res.ASN = strings.Fields(org)[0]
			}
		}
		if res.ExitIP != "" {
			return
		}
	}
}

func probeFallbackOne(ctx context.Context, t protocol.ProbeTarget, timeout time.Duration, allowPrivate bool) protocol.ProbeResult {
	res := protocol.ProbeResult{
		ID:        t.ID,
		Name:      t.Name,
		URL:       t.URL,
		ProbeMode: "tcp-fallback",
	}

	raw := strings.TrimSpace(t.URL)
	if raw == "" {
		res.Mode = "tcp"
		res.Error = "empty target URL"
		return res
	}

	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		res.Mode = "http"
		u, err := url.Parse(raw)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Host = u.Hostname()
		if p, err := strconv.Atoi(u.Port()); err == nil {
			res.Port = p
		} else if u.Scheme == "https" {
			res.Port = 443
		} else {
			res.Port = 80
		}

		if !allowPrivate {
			if _, err := netutil.ValidatePublicNetworkURL(raw); err != nil {
				res.Error = err.Error()
				return res
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		start := time.Now()
		resp, err := netutil.SafeFetch(ctx, req, netutil.FetchOptions{
			Timeout:             timeout,
			AllowPrivateForTest: allowPrivate,
		})
		res.LatencyMs = time.Since(start).Milliseconds()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		res.OK = resp.StatusCode >= 200 && resp.StatusCode < 500
		if !res.OK {
			res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return res
	}

	res.Mode = "tcp"
	host, port, remark, err := extractEndpoint(raw)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Host = host
	res.Port = port
	if res.Name == "" && remark != "" {
		res.Name = remark
	}

	dialHost := host
	if !allowPrivate {
		cleanHost := strings.Trim(strings.TrimSpace(host), "[]")
		if netutil.IsUnsafeHostname(cleanHost) {
			res.Error = "blocked internal destination"
			return res
		}
		if ip := net.ParseIP(cleanHost); ip != nil {
			if netutil.IsPrivateOrReservedIP(ip) {
				res.Error = "blocked private or reserved IP"
				return res
			}
			dialHost = ip.String()
		} else {
			ips, lookupErr := net.DefaultResolver.LookupIP(ctx, "ip", cleanHost)
			if lookupErr != nil || len(ips) == 0 {
				if lookupErr != nil {
					res.Error = lookupErr.Error()
				} else {
					res.Error = "DNS resolution returned no IPs"
				}
				return res
			}
			for _, ip := range ips {
				if netutil.IsPrivateOrReservedIP(ip) {
					res.Error = "blocked private or reserved IP"
					return res
				}
			}
			dialHost = ips[0].String()
		}
	}

	dialer := &net.Dialer{Timeout: timeout}
	addr := net.JoinHostPort(dialHost, strconv.Itoa(port))
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	_ = conn.Close()
	res.OK = true
	return res
}

func extractEndpoint(raw string) (host string, port int, remark string, err error) {
	if p, err := ParseProxyURI(raw); err == nil {
		return p.Server, p.Port, p.Name, nil
	}

	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", 0, "", err
		}
		h := u.Hostname()
		pStr := u.Port()
		if h == "" || pStr == "" {
			return "", 0, "", fmt.Errorf("missing host or port in URI")
		}
		p, err := strconv.Atoi(pStr)
		if err != nil {
			return "", 0, "", fmt.Errorf("invalid port %q", pStr)
		}
		rem, _ := url.PathUnescape(u.Fragment)
		return h, p, rem, nil
	}

	h, pStr, err := net.SplitHostPort(raw)
	if err != nil {
		return "", 0, "", fmt.Errorf("invalid host:port %q", raw)
	}
	p, err := strconv.Atoi(pStr)
	if err != nil {
		return "", 0, "", fmt.Errorf("invalid port %q", pStr)
	}
	return h, p, "", nil
}

func decodeBase64Flexible(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
}

func parseAnyPort(v any) (int, error) {
	switch val := v.(type) {
	case float64:
		return int(val), nil
	case string:
		return strconv.Atoi(strings.TrimSpace(val))
	default:
		return 0, fmt.Errorf("unsupported port type")
	}
}
