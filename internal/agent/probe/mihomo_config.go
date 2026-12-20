package probe

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
)

// BuildMihomoProbeConfig generates a multi-port local HTTP listener JSON config for mihomo.
// Uses only stdlib encoding/json (no yaml.v3 dependency) since Mihomo parses JSON as a YAML 1.2 subset.
// Intentionally omits rules / GEOIP / GEOSITE so Mihomo never tries to download Country.mmdb in an empty temp dir.
func BuildMihomoProbeConfig(items []coreProbeItem) ([]byte, error) {
	listeners := make([]map[string]any, 0, len(items))
	proxies := make([]map[string]any, 0, len(items))

	for _, it := range items {
		inTag := fmt.Sprintf("in-%d", it.Index)
		outTag := fmt.Sprintf("out-%d", it.Index)
		proxy, err := buildMihomoProxy(outTag, it.Parsed)
		if err != nil {
			return nil, err
		}
		proxies = append(proxies, proxy)
		listeners = append(listeners, map[string]any{
			"name":   inTag,
			"type":   "http",
			"listen": "127.0.0.1",
			"port":   it.LocalPort,
			"proxy":  outTag,
		})
	}

	cfg := map[string]any{
		"log-level":         "silent",
		"allow-lan":         false,
		"mixed-port":        0,
		"find-process-mode": "off",
		"ipv6":              true,
		"listeners":         listeners,
		"proxies":           proxies,
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func buildMihomoProxy(outTag string, p *ParsedProxy) (map[string]any, error) {
	if p == nil {
		return nil, fmt.Errorf("nil proxy spec")
	}

	if strings.EqualFold(strings.TrimSpace(p.RawFormat), "clash") && len(p.RawConfig) > 0 {
		proxy := core.CloneRawMap(p.RawConfig)
		proxyType, _ := proxy["type"].(string)
		if strings.TrimSpace(proxyType) == "" {
			return nil, fmt.Errorf("clash raw proxy missing type field")
		}
		proxy["name"] = outTag
		// Strip external proxy-group dialer-proxy references in isolated single-node probe configs.
		delete(proxy, "dialer-proxy")
		return proxy, nil
	}

	ir := parsedProxyToNodeIR(p)
	if ir == nil {
		return nil, fmt.Errorf("nil proxy IR")
	}
	proxy := core.NodeIRToClashProxy(ir, core.ClashProxyOptions{})
	if proxy == nil {
		return nil, fmt.Errorf("unsupported mihomo protocol %q", p.Scheme)
	}
	proxy["name"] = outTag
	delete(proxy, "dialer-proxy")
	return proxy, nil
}
