package probe

import (
	"bytes"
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
	defaultTestURL      = "https://www.gstatic.com/generate_204"
	defaultDownloadURL  = "https://speed.cloudflare.com/__down?bytes=25000000"
	maxDownloadBytes    = 100 * 1024 * 1024
	defaultSpeedTimeout = 10 * time.Second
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
	SpeedTimeout        time.Duration
	Concurrency         int
	AllowPrivateForTest bool
}

type coreProbeItem struct {
	Index     int
	Target    protocol.ProbeTarget
	Parsed    *ParsedProxy
	LocalPort int
}

type coreBatchConfig struct {
	mode         string
	testURL      string
	downloadURL  string
	timeout      time.Duration
	speedTimeout time.Duration
	concurrency  int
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
	if !isHTTPOrHTTPSURL(testURL) {
		testURL = defaultTestURL
	}
	downloadURL := strings.TrimSpace(opts.DownloadURL)
	if !isHTTPOrHTTPSURL(downloadURL) {
		downloadURL = defaultDownloadURL
	}
	speedTimeout := opts.SpeedTimeout
	if speedTimeout <= 0 {
		speedTimeout = defaultSpeedTimeout
	} else if speedTimeout < 3*time.Second {
		speedTimeout = 3 * time.Second
	} else if speedTimeout > 30*time.Second {
		speedTimeout = 30 * time.Second
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		if mode == "speed" {
			concurrency = 2
		} else {
			concurrency = 10
		}
	} else if concurrency > 20 {
		concurrency = 20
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
				if isUDPOnlyProxyURI(t.URL) {
					results[i] = unsupportedProbeResult(t, nil, "UDP 协议不支持 TCP 降级探测")
					continue
				}
				fallbackIndices = append(fallbackIndices, i)
				continue
			}
			chosen, ok := selectEngineForProxy(parsed, opts.Engine, cores)
			if !ok {
				results[i] = unsupportedProbeResult(t, parsed, missingCoreErrorMessage(parsed, opts.Engine, cores))
				continue
			}
			item := coreProbeItem{
				Index:  i,
				Target: t,
				Parsed: parsed,
			}
			if chosen.Engine == EngineXray {
				xrayItems = append(xrayItems, item)
			} else {
				singboxItems = append(singboxItems, item)
			}
		}

		totalCoreItems := len(singboxItems) + len(xrayItems)
		if totalCoreItems > 0 {
			ports, portErr := allocateUniquePorts(totalCoreItems)
			if portErr == nil && len(ports) == totalCoreItems {
				idx := 0
				for i := range singboxItems {
					singboxItems[i].LocalPort = ports[idx]
					idx++
				}
				for i := range xrayItems {
					xrayItems[i].LocalPort = ports[idx]
					idx++
				}
			} else {
				errMsg := "failed to allocate local ports"
				if portErr != nil {
					errMsg = portErr.Error()
				}
				for _, list := range [][]coreProbeItem{singboxItems, xrayItems} {
					for _, it := range list {
						if isUDPOnlyScheme(it.Parsed.Scheme) {
							results[it.Index] = unsupportedProbeResult(it.Target, it.Parsed, errMsg)
						} else {
							fallbackIndices = append(fallbackIndices, it.Index)
						}
					}
				}
				singboxItems = nil
				xrayItems = nil
			}
		}
	} else {
		for i, t := range targets {
			if isUDPOnlyProxyURI(t.URL) {
				results[i] = unsupportedProbeResult(t, nil, "UDP 协议需要安装 sing-box / xray 内核，不支持 TCP 降级探测")
				continue
			}
			fallbackIndices = append(fallbackIndices, i)
		}
	}

	batchCfg := coreBatchConfig{
		mode:         mode,
		testURL:      testURL,
		downloadURL:  downloadURL,
		timeout:      opts.Timeout,
		speedTimeout: speedTimeout,
		concurrency:  concurrency,
	}

	var batchWG sync.WaitGroup
	runEngineBatch := func(core CoreInfo, items []coreProbeItem) {
		if len(items) == 0 {
			return
		}
		batchWG.Add(1)
		go func() {
			defer batchWG.Done()
			var execBatch func(sub []coreProbeItem)
			execBatch = func(sub []coreProbeItem) {
				if len(sub) == 0 {
					return
				}
				err := runCoreBatch(ctx, core, sub, batchCfg, results)
				if err == nil {
					return
				}
				if core.Engine == EngineXray {
					hy2Items := make([]coreProbeItem, 0)
					otherItems := make([]coreProbeItem, 0, len(sub))
					for _, it := range sub {
						if it.Parsed != nil && it.Parsed.Scheme == "hysteria2" {
							hy2Items = append(hy2Items, it)
						} else {
							otherItems = append(otherItems, it)
						}
					}
					if len(hy2Items) > 0 {
						for _, it := range hy2Items {
							results[it.Index] = unsupportedProbeResult(it.Target, it.Parsed, "当前 Xray 版本不支持 Hysteria2，请升级 Xray 或安装 sing-box 内核")
						}
						if len(otherItems) == 0 {
							return
						}
						if retryErr := runCoreBatch(ctx, core, otherItems, batchCfg, results); retryErr == nil {
							return
						} else {
							err = retryErr
						}
						sub = otherItems
					}
				}
				if len(sub) > 1 {
					mid := len(sub) / 2
					execBatch(sub[:mid])
					execBatch(sub[mid:])
					return
				}
				it := sub[0]
				if it.Parsed != nil && isUDPOnlyScheme(it.Parsed.Scheme) {
					results[it.Index] = failedCoreResult(core.Engine, it, err.Error())
					return
				}
				fallbackMu.Lock()
				fallbackIndices = append(fallbackIndices, it.Index)
				fallbackMu.Unlock()
			}
			execBatch(items)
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

func isUDPOnlyScheme(scheme string) bool {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "hysteria", "hysteria2", "hy2", "tuic", "wireguard", "wg", "juicity":
		return true
	default:
		return false
	}
}

func isUDPOnlyProxyURI(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	idx := strings.Index(trimmed, "://")
	if idx <= 0 {
		return false
	}
	return isUDPOnlyScheme(trimmed[:idx])
}

func engineSupportsProxy(engine string, p *ParsedProxy) bool {
	if p == nil {
		return false
	}
	netType := strings.ToLower(strings.TrimSpace(p.Network))
	switch engine {
	case EngineSingBox:
		if netType == "xhttp" || netType == "splithttp" || netType == "kcp" || strings.TrimSpace(p.ECH) != "" {
			return false
		}
		switch p.Scheme {
		case "vless", "vmess", "trojan", "ss", "socks5", "http", "hysteria2", "tuic", "anytls":
			return true
		default:
			return false
		}
	case EngineXray:
		switch p.Scheme {
		case "vless", "vmess", "trojan", "ss", "socks5", "http", "hysteria2":
			return true
		default:
			return false
		}
	default:
		return false
	}
}

func requiredCoreLabel(p *ParsedProxy) string {
	if p == nil {
		return "sing-box / xray"
	}
	netType := strings.ToLower(strings.TrimSpace(p.Network))
	if netType == "xhttp" || netType == "splithttp" || netType == "kcp" || strings.TrimSpace(p.ECH) != "" {
		return EngineXray
	}
	switch p.Scheme {
	case "tuic", "anytls":
		return EngineSingBox
	default:
		return "sing-box / xray"
	}
}

func formatProxyFeatureLabel(p *ParsedProxy) string {
	if p == nil {
		return "UNKNOWN"
	}
	scheme := strings.ToUpper(strings.TrimSpace(p.Scheme))
	netType := strings.ToLower(strings.TrimSpace(p.Network))
	if netType == "xhttp" || netType == "splithttp" {
		return fmt.Sprintf("%s (XHTTP)", scheme)
	}
	if netType == "kcp" {
		return fmt.Sprintf("%s (KCP)", scheme)
	}
	if strings.TrimSpace(p.ECH) != "" {
		return fmt.Sprintf("%s (ECH)", scheme)
	}
	return scheme
}

func missingCoreErrorMessage(p *ParsedProxy, requestedEngine string, cores map[string]CoreInfo) string {
	req := strings.ToLower(strings.TrimSpace(requestedEngine))
	if req == "singbox" {
		req = EngineSingBox
	} else if req == "xray-core" {
		req = EngineXray
	}
	if req == EngineSingBox || req == EngineXray {
		if _, installed := cores[req]; !installed {
			return fmt.Sprintf("未安装指定内核 %s", req)
		}
		return fmt.Sprintf("内核 %s 不支持 %s，请切换为 %s 内核", req, formatProxyFeatureLabel(p), requiredCoreLabel(p))
	}
	return fmt.Sprintf("协议 %s 需要 %s 内核", formatProxyFeatureLabel(p), requiredCoreLabel(p))
}

func unsupportedProbeResult(t protocol.ProbeTarget, parsed *ParsedProxy, errMsg string) protocol.ProbeResult {
	res := protocol.ProbeResult{
		ID:        t.ID,
		Name:      t.Name,
		URL:       t.URL,
		OK:        false,
		Mode:      "unsupported",
		ProbeMode: "unsupported",
		Error:     errMsg,
	}
	if parsed != nil {
		res.Name = firstNonEmpty(t.Name, parsed.Name)
		res.Host = parsed.Server
		res.Port = parsed.Port
		return res
	}
	if h, p, rem, err := extractEndpoint(t.URL); err == nil {
		res.Name = firstNonEmpty(t.Name, rem)
		res.Host = h
		res.Port = p
	}
	return res
}

func selectEngineForProxy(p *ParsedProxy, requestedEngine string, cores map[string]CoreInfo) (CoreInfo, bool) {
	if p == nil || len(cores) == 0 {
		return CoreInfo{}, false
	}
	req := strings.ToLower(strings.TrimSpace(requestedEngine))
	if req == EngineSingBox || req == "singbox" {
		c, ok := cores[EngineSingBox]
		return c, ok && engineSupportsProxy(EngineSingBox, p)
	}
	if req == EngineXray || req == "xray-core" {
		c, ok := cores[EngineXray]
		return c, ok && engineSupportsProxy(EngineXray, p)
	}

	// Auto routing by protocol/transport/TLS feature support.
	netType := strings.ToLower(strings.TrimSpace(p.Network))
	if netType == "xhttp" || netType == "splithttp" || netType == "kcp" || strings.TrimSpace(p.ECH) != "" {
		c, ok := cores[EngineXray]
		return c, ok && engineSupportsProxy(EngineXray, p)
	}
	switch p.Scheme {
	case "tuic", "anytls":
		c, ok := cores[EngineSingBox]
		return c, ok && engineSupportsProxy(EngineSingBox, p)
	default:
		if c, ok := cores[EngineSingBox]; ok && engineSupportsProxy(EngineSingBox, p) {
			return c, true
		}
		c, ok := cores[EngineXray]
		return c, ok && engineSupportsProxy(EngineXray, p)
	}
}

func allocateUniquePorts(count int) ([]int, error) {
	if count <= 0 {
		return nil, nil
	}
	listeners := make([]net.Listener, 0, count)
	ports := make([]int, 0, count)
	defer func() {
		for _, ln := range listeners {
			_ = ln.Close()
		}
	}()
	for i := 0; i < count; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		listeners = append(listeners, ln)
		ports = append(ports, ln.Addr().(*net.TCPAddr).Port)
	}
	return ports, nil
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

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.max > 0 && b.buf.Len() < b.max {
		rem := b.max - b.buf.Len()
		if len(p) > rem {
			_, _ = b.buf.Write(p[:rem])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

func isHTTPOrHTTPSURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func failedCoreResult(engine string, it coreProbeItem, errMsg string) protocol.ProbeResult {
	name := it.Target.Name
	host := ""
	port := 0
	if it.Parsed != nil {
		name = firstNonEmpty(it.Target.Name, it.Parsed.Name)
		host = it.Parsed.Server
		port = it.Parsed.Port
	}
	return protocol.ProbeResult{
		ID:         it.Target.ID,
		Name:       name,
		URL:        it.Target.URL,
		Host:       host,
		Port:       port,
		Mode:       "proxy-http",
		ProbeMode:  "core",
		CoreEngine: engine,
		OK:         false,
		Error:      errMsg,
	}
}

func runCoreBatch(
	ctx context.Context,
	core CoreInfo,
	items []coreProbeItem,
	cfg coreBatchConfig,
	results []protocol.ProbeResult,
) error {
	validItems := make([]coreProbeItem, 0, len(items))
	for _, it := range items {
		var buildErr error
		if core.Engine == EngineXray {
			_, buildErr = buildXrayOutbound(fmt.Sprintf("out-%d", it.Index), it.Parsed)
		} else {
			_, buildErr = buildSingBoxOutbound(fmt.Sprintf("out-%d", it.Index), it.Parsed)
		}
		if buildErr != nil {
			results[it.Index] = failedCoreResult(core.Engine, it, buildErr.Error())
			continue
		}
		validItems = append(validItems, it)
	}
	if len(validItems) == 0 {
		return nil
	}

	tmpDir, err := os.MkdirTemp("", "mihub-probe-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	var cfgBytes []byte
	cfgPath := filepath.Join(tmpDir, "config.json")
	if core.Engine == EngineXray {
		cfgBytes, err = BuildXrayProbeConfig(validItems)
	} else {
		cfgBytes, err = BuildSingBoxProbeConfig(validItems)
	}
	if err != nil {
		return err
	}
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, core.Path, "run", "-c", cfgPath)
	applySysProcAttr(cmd)
	stderrBuf := &limitedBuffer{max: 4096}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		return err
	}
	procDone := make(chan error, 1)
	go func() {
		procDone <- cmd.Wait()
	}()
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-procDone
	}()

	checkAddrs := []string{fmt.Sprintf("127.0.0.1:%d", validItems[0].LocalPort)}
	if len(validItems) > 1 {
		checkAddrs = append(checkAddrs, fmt.Sprintf("127.0.0.1:%d", validItems[len(validItems)-1].LocalPort))
	}
	if ready, waitErr := waitForCoreReady(ctx, checkAddrs, procDone, 4*time.Second); !ready {
		errMsg := stderrBuf.String()
		if waitErr != nil && errMsg != "" {
			return fmt.Errorf("%s exited early (%v): %s", core.Engine, waitErr, errMsg)
		}
		if errMsg != "" {
			return fmt.Errorf("%s failed to open local proxy listener: %s", core.Engine, errMsg)
		}
		if waitErr != nil {
			return fmt.Errorf("%s exited early: %w", core.Engine, waitErr)
		}
		return fmt.Errorf("%s failed to open local proxy listener", core.Engine)
	}

	concurrency := cfg.concurrency
	if concurrency <= 0 {
		concurrency = 10
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for _, it := range validItems {
		wg.Add(1)
		go func(item coreProbeItem) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[item.Index] = probeViaLocalProxy(ctx, core.Engine, item, cfg)
		}(it)
	}
	wg.Wait()
	return nil
}

func waitForCoreReady(ctx context.Context, addrs []string, procDone <-chan error, maxWait time.Duration) (bool, error) {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		select {
		case err := <-procDone:
			return false, err
		default:
		}
		allReady := true
		for _, addr := range addrs {
			conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
			if err != nil {
				allReady = false
				break
			}
			_ = conn.Close()
		}
		if allReady {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case err := <-procDone:
			return false, err
		case <-time.After(100 * time.Millisecond):
		}
	}
	return false, nil
}

func waitForPort(ctx context.Context, addr string, maxWait time.Duration) bool {
	ready, _ := waitForCoreReady(ctx, []string{addr}, nil, maxWait)
	return ready
}

func probeViaLocalProxy(
	ctx context.Context,
	engine string,
	item coreProbeItem,
	cfg coreBatchConfig,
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
		TLSHandshakeTimeout: cfg.timeout,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   cfg.timeout,
	}

	// 1. Real handshake URLTest latency
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.testURL, nil)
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
	if cfg.mode == "geo" || cfg.mode == "speed" {
		fetchExitGeo(ctx, client, &res)
	}

	// 3. Optional download throughput test (measure after response headers arrive to exclude handshake/TTFB overhead)
	if cfg.mode == "speed" {
		dlCtx, cancel := context.WithTimeout(ctx, cfg.speedTimeout)
		defer cancel()
		speedClient := &http.Client{
			Transport: transport,
		}
		dlReq, err := http.NewRequestWithContext(dlCtx, http.MethodGet, cfg.downloadURL, nil)
		if err == nil {
			dlResp, err := speedClient.Do(dlReq)
			if err == nil {
				if dlResp.StatusCode >= 200 && dlResp.StatusCode < 400 {
					dlStart := time.Now()
					n, _ := io.Copy(io.Discard, io.LimitReader(dlResp.Body, maxDownloadBytes))
					elapsed := time.Since(dlStart).Seconds()
					if elapsed > 0 && n > 0 {
						mbps := (float64(n) * 8.0) / (elapsed * 1_000_000.0)
						res.SpeedMbps = float64(int(mbps*100)) / 100
					}
				}
				_ = dlResp.Body.Close()
			}
		}
	}

	return res
}

func fetchExitGeo(ctx context.Context, client *http.Client, res *protocol.ProbeResult) {
	// Prefer non-Cloudflare endpoints first so nodes routing CF CDN traffic elsewhere do not report the CF-routed exit IP.
	endpoints := []string{
		"https://ipinfo.io/json",
		"http://ip-api.com/json/?fields=status,query,countryCode,as,org,isp",
		"https://api.ip.sb/geoip",
	}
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
		if parseExitGeoPayload(body, res) && res.ExitIP != "" {
			return
		}
	}
}

func parseExitGeoPayload(body []byte, res *protocol.ProbeResult) bool {
	if res == nil || len(body) == 0 {
		return false
	}
	var data map[string]any
	if err := json.Unmarshal(body, &data); err != nil {
		return false
	}
	if status, ok := data["status"].(string); ok && strings.EqualFold(strings.TrimSpace(status), "fail") {
		return false
	}
	if ip, ok := data["ip"].(string); ok && strings.TrimSpace(ip) != "" {
		res.ExitIP = strings.TrimSpace(ip)
	} else if q, ok := data["query"].(string); ok && strings.TrimSpace(q) != "" {
		res.ExitIP = strings.TrimSpace(q)
	}
	if cc, ok := data["country_code"].(string); ok && strings.TrimSpace(cc) != "" {
		res.Country = strings.ToUpper(strings.TrimSpace(cc))
	} else if cc, ok := data["countryCode"].(string); ok && strings.TrimSpace(cc) != "" {
		res.Country = strings.ToUpper(strings.TrimSpace(cc))
	} else if cc, ok := data["country"].(string); ok && strings.TrimSpace(cc) != "" {
		res.Country = strings.ToUpper(strings.TrimSpace(cc))
	}
	asRaw, _ := data["as"].(string)
	asRaw = strings.TrimSpace(asRaw)
	if asnNum, ok := data["asn"].(float64); ok && asnNum > 0 {
		res.ASN = fmt.Sprintf("AS%d", int(asnNum))
	} else if asnStr, ok := data["asn"].(string); ok && strings.TrimSpace(asnStr) != "" {
		trimmed := strings.ToUpper(strings.TrimSpace(asnStr))
		if strings.HasPrefix(trimmed, "AS") {
			res.ASN = trimmed
		} else {
			res.ASN = "AS" + trimmed
		}
	} else if asRaw != "" {
		if fields := strings.Fields(asRaw); len(fields) > 0 && strings.HasPrefix(strings.ToUpper(fields[0]), "AS") {
			res.ASN = strings.ToUpper(fields[0])
		}
	}
	if org, ok := data["asn_organization"].(string); ok && strings.TrimSpace(org) != "" {
		res.Org = strings.TrimSpace(org)
	} else if org, ok := data["org"].(string); ok && strings.TrimSpace(org) != "" {
		trimmedOrg := strings.TrimSpace(org)
		fields := strings.Fields(trimmedOrg)
		if len(fields) > 0 && strings.HasPrefix(strings.ToUpper(fields[0]), "AS") {
			if res.ASN == "" {
				res.ASN = strings.ToUpper(fields[0])
			}
			stripped := strings.TrimSpace(strings.TrimPrefix(trimmedOrg, fields[0]))
			if stripped != "" {
				res.Org = stripped
			} else {
				res.Org = trimmedOrg
			}
		} else {
			res.Org = trimmedOrg
		}
	} else if isp, ok := data["isp"].(string); ok && strings.TrimSpace(isp) != "" {
		res.Org = strings.TrimSpace(isp)
	} else if asRaw != "" {
		fields := strings.Fields(asRaw)
		if len(fields) > 1 && strings.HasPrefix(strings.ToUpper(fields[0]), "AS") {
			res.Org = strings.TrimSpace(strings.TrimPrefix(asRaw, fields[0]))
		}
	}
	return res.ExitIP != ""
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
