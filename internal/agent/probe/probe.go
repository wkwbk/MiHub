package probe

import (
	"bytes"
	"context"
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

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/geoip"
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
	CoreBin         string
	XrayBin         string
	MihomoBin       string
	DataDir         string
	Engine          string // "" | "auto" | "sing-box" | "xray" | "mihomo"
	Mode            string // latency | geo | speed
	TestURL         string
	DownloadURL     string
	Timeout         time.Duration
	SpeedTimeout    time.Duration
	Concurrency     int
	AllowPrivate    bool
	DetectOverrides *DetectOptions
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

// RunWithOptions executes real multi-protocol probing via local sing-box/xray/mihomo when available,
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
	detectOpts := DetectOptions{
		ExplicitBin:       opts.CoreBin,
		ExplicitXrayBin:   opts.XrayBin,
		ExplicitMihomoBin: opts.MihomoBin,
		DataDir:           opts.DataDir,
	}
	if opts.DetectOverrides != nil {
		detectOpts.ExecutablePath = opts.DetectOverrides.ExecutablePath
		detectOpts.LookPath = opts.DetectOverrides.LookPath
		detectOpts.TargetGOOS = opts.DetectOverrides.TargetGOOS
	}
	cores := DetectAllCores(detectOpts)

	singboxItems := make([]coreProbeItem, 0, len(targets))
	xrayItems := make([]coreProbeItem, 0, len(targets))
	mihomoItems := make([]coreProbeItem, 0, len(targets))
	fallbackIndices := make([]int, 0, len(targets))
	var fallbackMu sync.Mutex

	if len(cores) > 0 {
		for i, t := range targets {
			parsed, err := ParseProbeTarget(t)
			if err != nil {
				if strings.TrimSpace(t.RawFormat) != "" {
					results[i] = unsupportedProbeResult(t, nil, fmt.Sprintf("原始节点配置解析失败：%v", err))
					continue
				}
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
			switch chosen.Engine {
			case EngineXray:
				xrayItems = append(xrayItems, item)
			case EngineMihomo:
				mihomoItems = append(mihomoItems, item)
			default:
				singboxItems = append(singboxItems, item)
			}
		}

		totalCoreItems := len(singboxItems) + len(xrayItems) + len(mihomoItems)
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
				for i := range mihomoItems {
					mihomoItems[i].LocalPort = ports[idx]
					idx++
				}
			} else {
				errMsg := "failed to allocate local ports"
				if portErr != nil {
					errMsg = portErr.Error()
				}
				for _, list := range [][]coreProbeItem{singboxItems, xrayItems, mihomoItems} {
					for _, it := range list {
						if it.Parsed != nil && (isUDPOnlyScheme(it.Parsed.Scheme) || it.Parsed.RawFormat != "") {
							results[it.Index] = unsupportedProbeResult(it.Target, it.Parsed, errMsg)
						} else {
							fallbackIndices = append(fallbackIndices, it.Index)
						}
					}
				}
				singboxItems = nil
				xrayItems = nil
				mihomoItems = nil
			}
		}
	} else {
		for i, t := range targets {
			if strings.TrimSpace(t.RawFormat) != "" {
				results[i] = unsupportedProbeResult(t, nil, "原始配置节点需要安装 sing-box / xray / mihomo 内核后才能探测")
				continue
			}
			if isUDPOnlyProxyURI(t.URL) {
				results[i] = unsupportedProbeResult(t, nil, "UDP 协议需要安装 sing-box / xray / mihomo 内核，不支持 TCP 降级探测")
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
				if it.Parsed != nil && (isUDPOnlyScheme(it.Parsed.Scheme) || it.Parsed.RawFormat != "") {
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
	if mhCore, ok := cores[EngineMihomo]; ok {
		runEngineBatch(mhCore, mihomoItems)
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
				results[i] = probeFallbackOne(ctx, targets[i], opts.Timeout, opts.AllowPrivate)
			}(idx)
		}
		wg.Wait()
	}

	return results
}

func isUDPOnlyScheme(scheme string) bool {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "hysteria", "hysteria2", "hy2", "tuic", "wireguard", "wg", "juicity", "masque":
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

func hasAmneziaWGOption(p *ParsedProxy) bool {
	if p == nil || len(p.RawConfig) == 0 {
		return false
	}
	_, ok := p.RawConfig["amnezia-wg-option"]
	return ok
}

func engineSupportsProxy(engine string, p *ParsedProxy) bool {
	if p == nil {
		return false
	}
	netType := strings.ToLower(strings.TrimSpace(p.Network))
	rawFmt := strings.ToLower(strings.TrimSpace(p.RawFormat))
	switch engine {
	case EngineSingBox:
		if netType == "xhttp" || netType == "splithttp" || netType == "kcp" || strings.TrimSpace(p.ECH) != "" {
			return false
		}
		if rawFmt == "singbox-outbound" || rawFmt == "singbox-endpoint" {
			return true
		}
		if hasAmneziaWGOption(p) {
			return false
		}
		if rawFmt == "clash" {
			switch p.Scheme {
			case "openvpn", "masque", "ssr", "mieru", "mierus":
				return false
			}
		}
		switch p.Scheme {
		case "vless", "vmess", "trojan", "ss", "socks5", "http", "hysteria2", "tuic", "anytls":
			return true
		default:
			return false
		}
	case EngineXray:
		if rawFmt != "" || hasAmneziaWGOption(p) {
			return false
		}
		switch p.Scheme {
		case "vless", "vmess", "trojan", "ss", "socks5", "http", "hysteria2":
			return true
		default:
			return false
		}
	case EngineMihomo:
		if rawFmt == "clash" {
			return true
		}
		if rawFmt == "singbox-outbound" || rawFmt == "singbox-endpoint" {
			return false
		}
		if netType == "xhttp" || netType == "splithttp" || netType == "kcp" {
			return false
		}
		switch p.Scheme {
		case "vless", "vmess", "trojan", "ss", "ssr", "socks5", "http",
			"hysteria", "hysteria2", "tuic", "anytls",
			"wireguard", "masque", "openvpn", "snell", "mieru", "mierus", "ssh":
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
		return "sing-box / xray / mihomo"
	}
	rawFmt := strings.ToLower(strings.TrimSpace(p.RawFormat))
	if rawFmt == "clash" || hasAmneziaWGOption(p) {
		return EngineMihomo
	}
	if rawFmt == "singbox-outbound" || rawFmt == "singbox-endpoint" {
		return EngineSingBox
	}
	netType := strings.ToLower(strings.TrimSpace(p.Network))
	if netType == "xhttp" || netType == "splithttp" || netType == "kcp" || strings.TrimSpace(p.ECH) != "" {
		return EngineXray
	}
	switch p.Scheme {
	case "openvpn", "masque", "ssr", "snell", "mieru", "mierus", "hysteria", "wireguard", "ssh":
		return EngineMihomo
	case "tuic", "anytls":
		return "sing-box / mihomo"
	default:
		return "sing-box / xray / mihomo"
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

func missingCoreErrorMessage(p *ParsedProxy, requestedEngine string, coreMap map[string]CoreInfo) string {
	req := cores.NormalizeCoreID(requestedEngine)
	if req == EngineSingBox || req == EngineXray || req == EngineMihomo {
		if _, installed := coreMap[req]; !installed {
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

func selectEngineForProxy(p *ParsedProxy, requestedEngine string, coreMap map[string]CoreInfo) (CoreInfo, bool) {
	if p == nil || len(coreMap) == 0 {
		return CoreInfo{}, false
	}
	req := cores.NormalizeCoreID(requestedEngine)
	if req == EngineSingBox || req == EngineXray || req == EngineMihomo {
		c, ok := coreMap[req]
		return c, ok && engineSupportsProxy(req, p)
	}

	rawFmt := strings.ToLower(strings.TrimSpace(p.RawFormat))
	if rawFmt == "clash" || hasAmneziaWGOption(p) {
		if c, ok := coreMap[EngineMihomo]; ok && engineSupportsProxy(EngineMihomo, p) {
			return c, true
		}
		if c, ok := coreMap[EngineSingBox]; ok && engineSupportsProxy(EngineSingBox, p) {
			return c, true
		}
		return CoreInfo{}, false
	}
	if rawFmt == "singbox-outbound" || rawFmt == "singbox-endpoint" {
		if c, ok := coreMap[EngineSingBox]; ok && engineSupportsProxy(EngineSingBox, p) {
			return c, true
		}
		return CoreInfo{}, false
	}

	// Auto routing by protocol/transport/TLS feature support.
	netType := strings.ToLower(strings.TrimSpace(p.Network))
	if netType == "xhttp" || netType == "splithttp" || netType == "kcp" || strings.TrimSpace(p.ECH) != "" {
		c, ok := coreMap[EngineXray]
		return c, ok && engineSupportsProxy(EngineXray, p)
	}
	switch p.Scheme {
	case "openvpn", "masque", "ssr", "snell", "mieru", "mierus", "hysteria", "wireguard", "ssh":
		c, ok := coreMap[EngineMihomo]
		return c, ok && engineSupportsProxy(EngineMihomo, p)
	case "tuic", "anytls":
		if c, ok := coreMap[EngineSingBox]; ok && engineSupportsProxy(EngineSingBox, p) {
			return c, true
		}
		c, ok := coreMap[EngineMihomo]
		return c, ok && engineSupportsProxy(EngineMihomo, p)
	default:
		if c, ok := coreMap[EngineSingBox]; ok && engineSupportsProxy(EngineSingBox, p) {
			return c, true
		}
		if c, ok := coreMap[EngineXray]; ok && engineSupportsProxy(EngineXray, p) {
			return c, true
		}
		c, ok := coreMap[EngineMihomo]
		return c, ok && engineSupportsProxy(EngineMihomo, p)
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
		switch core.Engine {
		case EngineXray:
			_, buildErr = buildXrayOutbound(fmt.Sprintf("out-%d", it.Index), it.Parsed)
		case EngineMihomo:
			_, buildErr = buildMihomoProxy(fmt.Sprintf("out-%d", it.Index), it.Parsed)
		default:
			if it.Parsed != nil && strings.EqualFold(strings.TrimSpace(it.Parsed.RawFormat), "singbox-endpoint") && len(it.Parsed.RawConfig) > 0 {
				buildErr = nil
			} else {
				_, buildErr = buildSingBoxOutbound(fmt.Sprintf("out-%d", it.Index), it.Parsed)
			}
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
	switch core.Engine {
	case EngineXray:
		cfgBytes, err = BuildXrayProbeConfig(validItems)
	case EngineMihomo:
		cfgBytes, err = BuildMihomoProbeConfig(validItems)
	default:
		cfgBytes, err = BuildSingBoxProbeConfig(validItems)
	}
	if err != nil {
		return err
	}
	if err := os.WriteFile(cfgPath, cfgBytes, 0o600); err != nil {
		return err
	}

	var cmd *exec.Cmd
	if core.Engine == EngineMihomo {
		cmd = exec.CommandContext(ctx, core.Path, "-f", cfgPath, "-d", tmpDir)
	} else {
		cmd = exec.CommandContext(ctx, core.Path, "run", "-c", cfgPath)
	}
	applySysProcAttr(cmd)
	stderrBuf := &limitedBuffer{max: 4096}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		return err
	}
	procDone := make(chan struct{})
	var procErr error
	go func() {
		procErr = cmd.Wait()
		close(procDone)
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
	if ready, exited, waitErr := waitForCoreReady(ctx, checkAddrs, procDone, 4*time.Second); !ready {
		if exited {
			waitErr = procErr
		}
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

func waitForCoreReady(ctx context.Context, addrs []string, procDone <-chan struct{}, maxWait time.Duration) (bool, bool, error) {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false, false, ctx.Err()
		}
		select {
		case <-procDone:
			return false, true, nil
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
			return true, false, nil
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false, false, ctx.Err()
		case <-procDone:
			timer.Stop()
			return false, true, nil
		case <-timer.C:
		}
	}
	return false, false, nil
}

func waitForPort(ctx context.Context, addr string, maxWait time.Duration) bool {
	ready, _, _ := waitForCoreReady(ctx, []string{addr}, nil, maxWait)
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
		if err != nil {
			res.SpeedError = err.Error()
		} else {
			dlResp, err := speedClient.Do(dlReq)
			if err != nil {
				res.SpeedError = err.Error()
			} else {
				if dlResp.StatusCode >= 200 && dlResp.StatusCode < 400 {
					dlStart := time.Now()
					n, copyErr := io.Copy(io.Discard, io.LimitReader(dlResp.Body, maxDownloadBytes))
					elapsed := time.Since(dlStart).Seconds()
					if n > 0 && elapsed > 0 {
						mbps := (float64(n) * 8.0) / (elapsed * 1_000_000.0)
						res.SpeedMbps = float64(int(mbps*100)) / 100
					} else if copyErr != nil {
						res.SpeedError = copyErr.Error()
					} else {
						res.SpeedError = "empty response"
					}
				} else {
					res.SpeedError = fmt.Sprintf("HTTP %d", dlResp.StatusCode)
				}
				_ = dlResp.Body.Close()
			}
		}
	}

	return res
}

func fetchExitGeo(ctx context.Context, client *http.Client, res *protocol.ProbeResult) {
	if info, ok := geoip.DetectExitGeo(ctx, client); ok {
		applyExitGeo(info, res)
	}
}

func parseExitGeoPayload(body []byte, res *protocol.ProbeResult) bool {
	if res == nil {
		return false
	}
	info, ok := geoip.ParseGeoJSON(body)
	if !ok || info.IP == "" {
		return false
	}
	applyExitGeo(info, res)
	return true
}

func applyExitGeo(info geoip.Info, res *protocol.ProbeResult) {
	if res == nil {
		return
	}
	res.ExitIP = info.IP
	if info.CountryCode != "" {
		res.Country = info.CountryCode
	} else if info.Country != "" {
		res.Country = strings.ToUpper(info.Country)
	}
	res.ASN = info.ASN
	res.Org = info.Org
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
			Timeout:      timeout,
			AllowPrivate: allowPrivate,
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
		safeIP, resolveErr := netutil.ResolveSafeIP(ctx, "tcp", host, netutil.DialOptions{})
		if resolveErr != nil {
			res.Error = resolveErr.Error()
			return res
		}
		dialHost = safeIP.String()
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
