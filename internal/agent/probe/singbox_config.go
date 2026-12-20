package probe

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/subscription"
)

// BuildSingBoxProbeConfig generates a multi-port local HTTP inbound config for sing-box,
// reusing internal/subscription.BuildSingboxOutboundFromIR as the single sing-box outbound builder.
func BuildSingBoxProbeConfig(items []coreProbeItem) ([]byte, error) {
	inbounds := make([]map[string]any, 0, len(items))
	outbounds := make([]any, 0, len(items)+1)
	endpoints := make([]any, 0)
	rules := make([]map[string]any, 0, len(items))

	for _, it := range items {
		inTag := fmt.Sprintf("in-%d", it.Index)
		outTag := fmt.Sprintf("out-%d", it.Index)
		inbounds = append(inbounds, map[string]any{
			"type":        "http",
			"tag":         inTag,
			"listen":      "127.0.0.1",
			"listen_port": it.LocalPort,
		})
		if it.Parsed != nil && strings.EqualFold(strings.TrimSpace(it.Parsed.RawFormat), "singbox-endpoint") && len(it.Parsed.RawConfig) > 0 {
			ep := core.CloneRawMap(it.Parsed.RawConfig)
			ep["tag"] = outTag
			delete(ep, "detour")
			endpoints = append(endpoints, ep)
		} else {
			ob, err := buildSingBoxOutbound(outTag, it.Parsed)
			if err != nil {
				return nil, err
			}
			outbounds = append(outbounds, ob)
		}
		rules = append(rules, map[string]any{
			"inbound":  []string{inTag},
			"outbound": outTag,
		})
	}
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})

	cfg := map[string]any{
		"log":       map[string]any{"level": "error"},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": rules,
			"final": "direct",
		},
	}
	if len(endpoints) > 0 {
		cfg["endpoints"] = endpoints
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func parsedProxyToNodeIR(p *ParsedProxy) *core.NodeIR {
	if p == nil {
		return nil
	}
	if p.IR != nil {
		return p.IR
	}
	proto := p.Scheme
	if proto == "http" && p.Security == "tls" {
		proto = "https"
	}
	var sniPtr *string
	if p.SNI != "" {
		s := p.SNI
		sniPtr = &s
	}
	skipVerify := p.Insecure
	tls := &core.NodeIRTls{
		Security:          p.Security,
		SNI:               sniPtr,
		ALPN:              p.ALPN,
		ClientFingerprint: p.Fingerprint,
		SkipCertVerify:    &skipVerify,
	}
	if p.Security == "reality" {
		tls.Reality = &core.NodeIRReality{
			PublicKey: p.PublicKey,
			ShortID:   p.ShortID,
			SpiderX:   p.SpiderX,
		}
	}
	pp := map[string]any{}
	if p.Obfs != "" {
		pp["obfs"] = p.Obfs
	}
	if p.ObfsPass != "" {
		pp["obfsPassword"] = p.ObfsPass
	}
	if p.Congestion != "" {
		pp["congestionController"] = p.Congestion
	}
	return &core.NodeIR{
		Name:     p.Name,
		Protocol: proto,
		Server:   p.Server,
		Port:     p.Port,
		Auth: &core.NodeIRAuth{
			UUID:       p.UUID,
			Username:   p.Username,
			Password:   p.Password,
			Cipher:     p.Method,
			Flow:       p.Flow,
			Encryption: p.Encryption,
		},
		Transport: &core.NodeIRTransport{
			Type:        firstNonEmpty(p.Network, "tcp"),
			Path:        p.Path,
			Host:        p.Host,
			ServiceName: p.ServiceName,
			Mode:        p.Mode,
			HeaderType:  p.HeaderType,
		},
		TLS:            tls,
		ProtocolParams: pp,
	}
}

func buildSingBoxOutbound(tag string, p *ParsedProxy) (*subscription.OrderedMap, error) {
	if p == nil {
		return nil, fmt.Errorf("nil proxy spec")
	}
	if strings.EqualFold(strings.TrimSpace(p.RawFormat), "singbox-outbound") && len(p.RawConfig) > 0 {
		ob := core.CloneRawMap(p.RawConfig)
		ob["tag"] = tag
		delete(ob, "detour")
		om := subscription.NewOrderedMap()
		for k, v := range ob {
			om.Set(k, v)
		}
		return om, nil
	}
	ir := parsedProxyToNodeIR(p)
	if ir == nil {
		return nil, fmt.Errorf("nil proxy spec")
	}
	om := subscription.BuildSingboxOutboundFromIR(ir, false)
	if om == nil {
		return nil, fmt.Errorf("unsupported sing-box protocol %q", p.Scheme)
	}
	om.Set("tag", tag)
	return om, nil
}
