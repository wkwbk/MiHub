package subscription

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/wkwbk/MiHub/internal/core"
)

func ppStringMap(pp map[string]any, key string) map[string]any {
	if pp == nil || pp[key] == nil {
		return nil
	}
	if m, ok := pp[key].(map[string]any); ok {
		return m
	}
	if ms, ok := pp[key].(map[string]string); ok {
		out := make(map[string]any, len(ms))
		for k, v := range ms {
			out[k] = v
		}
		return out
	}
	return nil
}

func ppString(pp map[string]any, key string) string {
	if pp == nil || pp[key] == nil {
		return ""
	}
	return fmt.Sprintf("%v", pp[key])
}

func ppBool(pp map[string]any, key string) (bool, bool) {
	if pp == nil || pp[key] == nil {
		return false, false
	}
	b, ok := pp[key].(bool)
	return b, ok
}

func headerHost(headers map[string]any) string {
	for k, v := range headers {
		if strings.ToLower(k) == "host" {
			if arr, ok := v.([]string); ok && len(arr) > 0 {
				return arr[0]
			}
			if arr, ok := v.([]any); ok && len(arr) > 0 {
				return fmt.Sprintf("%v", arr[0])
			}
			return fmt.Sprintf("%v", v)
		}
	}
	return ""
}

func transportHostString(host any) string {
	switch hv := host.(type) {
	case string:
		return hv
	case []string:
		if len(hv) > 0 {
			return hv[0]
		}
	case []any:
		if len(hv) > 0 {
			return fmt.Sprintf("%v", hv[0])
		}
	}
	return ""
}

func resolveTransportHost(tr *core.NodeIRTransport, preferHostField bool) string {
	if tr == nil {
		return ""
	}
	if preferHostField {
		if h := transportHostString(tr.Host); h != "" {
			return h
		}
		return headerHost(tr.Headers)
	}
	if h := headerHost(tr.Headers); h != "" {
		return h
	}
	return transportHostString(tr.Host)
}

func parseSSPluginInfo(pp map[string]any) (plugin string, opts map[string]any, optsMode string, wsTLS bool) {
	plugin = ppString(pp, "plugin")
	opts, _ = pp["pluginOpts"].(map[string]any)
	if opts != nil {
		if opts["mode"] != nil {
			optsMode = fmt.Sprintf("%v", opts["mode"])
		}
		wsTLS = opts["tls"] == true || optsMode == "websocket-tls"
	}
	return plugin, opts, optsMode, wsTLS
}

// GetSurgeWireGuardSectionName builds a WG_<name> section name matching JS UTF-16 regex semantics:
// every UTF-16 code unit not matching [a-zA-Z0-9_\u4e00-\u9fa5] (or hyphen when allowHyphen) becomes '_'.
func GetSurgeWireGuardSectionName(name string, allowHyphen bool) string {
	if name == "" {
		name = "WireGuard"
	}
	units := utf16.Encode([]rune(name))
	var b strings.Builder
	b.WriteString("WG_")
	for _, u := range units {
		ok := (u >= 'a' && u <= 'z') ||
			(u >= 'A' && u <= 'Z') ||
			(u >= '0' && u <= '9') ||
			u == '_' ||
			(u >= 0x4e00 && u <= 0x9fa5) ||
			(allowHyphen && u == '-')
		if ok {
			b.WriteRune(rune(u))
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// --- Shared Surge & Shadowrocket WireGuard INI Exporter ---

// BuildIniWireGuardSectionFromIR builds a [WireGuard ...] INI block for Surge or Shadowrocket.
func BuildIniWireGuardSectionFromIR(ir *core.NodeIR, name, sectionName, defaultDns, defaultAllowedIps string, quoteSingleAllowedIp, includeClientId bool) string {
	auth := ir.Auth
	if auth == nil {
		auth = &core.NodeIRAuth{}
	}
	pp := ir.ProtocolParams
	if sectionName == "" {
		baseName := name
		if baseName == "" {
			baseName = ir.Name
		}
		if baseName == "" {
			baseName = "WireGuard"
		}
		sectionName = GetSurgeWireGuardSectionName(baseName, false)
	}
	lines := []string{"[WireGuard " + sectionName + "]"}
	if auth.PrivateKey != "" {
		lines = append(lines, "private-key = "+auth.PrivateKey)
	}
	addrs := core.ResolveNodeIRWireguardAddresses(pp)
	ipv4, ipv6 := core.ExtractWireguardBareIPPair(addrs)
	if ipv4 != "" {
		lines = append(lines, "self-ip = "+ipv4)
	}
	if ipv6 != "" {
		lines = append(lines, "self-ip-v6 = "+ipv6)
	}
	if pp != nil && pp["dns"] != nil {
		var dnsServers string
		switch dv := pp["dns"].(type) {
		case []string:
			dnsServers = strings.Join(dv, ", ")
		case []any:
			var parts []string
			for _, x := range dv {
				parts = append(parts, fmt.Sprintf("%v", x))
			}
			dnsServers = strings.Join(parts, ", ")
		default:
			dnsServers = fmt.Sprintf("%v", dv)
		}
		if dnsServers != "" {
			lines = append(lines, "dns-server = "+dnsServers)
		}
	} else if defaultDns != "" {
		lines = append(lines, "dns-server = "+defaultDns)
	}
	if pp != nil && pp["mtu"] != nil {
		lines = append(lines, fmt.Sprintf("mtu = %v", pp["mtu"]))
	}

	var peerParts []string
	if auth.PublicKey != "" {
		peerParts = append(peerParts, "public-key = "+auth.PublicKey)
	}
	allowedIps := ""
	if pp != nil && pp["allowedIps"] != nil {
		switch av := pp["allowedIps"].(type) {
		case []string:
			allowedIps = strings.Join(av, ", ")
		case []any:
			var parts []string
			for _, x := range av {
				parts = append(parts, fmt.Sprintf("%v", x))
			}
			allowedIps = strings.Join(parts, ", ")
		default:
			allowedIps = fmt.Sprintf("%v", av)
		}
	} else if defaultAllowedIps != "" {
		allowedIps = defaultAllowedIps
	} else if ipv6 == "" {
		allowedIps = "0.0.0.0/0"
	} else {
		allowedIps = "0.0.0.0/0, ::/0"
	}
	if quoteSingleAllowedIp || strings.Contains(allowedIps, ",") {
		peerParts = append(peerParts, fmt.Sprintf(`allowed-ips = "%s"`, allowedIps))
	} else {
		peerParts = append(peerParts, "allowed-ips = "+allowedIps)
	}
	endpointHost := ir.Server
	if strings.Contains(endpointHost, ":") && !strings.HasPrefix(endpointHost, "[") {
		endpointHost = "[" + endpointHost + "]"
	}
	peerParts = append(peerParts, fmt.Sprintf("endpoint = %s:%d", endpointHost, ir.Port))
	if auth.PresharedKey != "" {
		peerParts = append(peerParts, "preshared-key = "+auth.PresharedKey)
	}
	if pp != nil && pp["persistentKeepalive"] != nil {
		peerParts = append(peerParts, fmt.Sprintf("keepalive = %v", pp["persistentKeepalive"]))
	}
	if includeClientId && pp != nil && pp["reserved"] != nil {
		res := ""
		switch rv := pp["reserved"].(type) {
		case []string:
			res = strings.Join(rv, "/")
		case []int:
			var parts []string
			for _, x := range rv {
				parts = append(parts, strconv.Itoa(x))
			}
			res = strings.Join(parts, "/")
		case []any:
			var parts []string
			for _, x := range rv {
				parts = append(parts, fmt.Sprintf("%v", x))
			}
			res = strings.Join(parts, "/")
		default:
			res = fmt.Sprintf("%v", rv)
		}
		peerParts = append(peerParts, "client-id = "+res)
	}
	if len(peerParts) > 0 {
		lines = append(lines, "peer = ("+strings.Join(peerParts, ", ")+")")
	}
	return strings.Join(lines, "\n")
}

// SurgeProxyExportResult represents an exported Surge [Proxy] line and optional [WireGuard] section.
type SurgeProxyExportResult struct {
	ProxyLine        string
	WireguardSection string
}
