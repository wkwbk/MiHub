// Package core implements pure-Go proxy node IR parsing, serialization,
// metadata extraction, operator pipelines, and SS2022 validation.
package core

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// Supported canonical NodeIR protocols.
var NodeIRProtocols = []string{
	"ss",
	"ssr",
	"vmess",
	"vless",
	"trojan",
	"hysteria",
	"hysteria2",
	"tuic",
	"anytls",
	"snell",
	"socks5",
	"http",
	"https",
	"wireguard",
	"naive+https",
	"naive+quic",
	"naive+http",
	"mierus",
	"masque",
	"openvpn",
}

// Supported transport types.
var NodeIRTransportTypes = []string{
	"tcp",
	"ws",
	"grpc",
	"http",
	"h2",
	"quic",
	"httpupgrade",
	"xhttp",
	"xdrive",
	"udp",
}

// NodeIR represents the unified intermediate representation for a proxy node.
type NodeIR struct {
	ID             string           `json:"id,omitempty"`
	Name           string           `json:"name"`
	Protocol       string           `json:"protocol"`
	Server         string           `json:"server"`
	Port           int              `json:"port"`
	UDP            *bool            `json:"udp,omitempty"`
	TFO            *bool            `json:"tfo,omitempty"`
	DialerProxy    string           `json:"dialerProxy,omitempty"`
	InterfaceName  string           `json:"interfaceName,omitempty"`
	IPVersion      string           `json:"ipVersion,omitempty"`
	Auth           *NodeIRAuth      `json:"auth,omitempty"`
	Transport      *NodeIRTransport `json:"transport,omitempty"`
	TLS            *NodeIRTls       `json:"tls,omitempty"`
	ProtocolParams map[string]any   `json:"protocolParams,omitempty"`
	Metadata       *NodeIRMetadata  `json:"metadata,omitempty"`
	SourceURL      string           `json:"sourceUrl,omitempty"`
	RawFormat      string           `json:"rawFormat,omitempty"` // "clash" | "singbox-outbound" | "singbox-endpoint"
	RawConfig      map[string]any   `json:"rawConfig,omitempty"`
}

// CloneRawMap returns a deep copy of a JSON/YAML-like map so callers never mutate cached raw configs.
func CloneRawMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = cloneRawValue(v)
	}
	return out
}

func cloneRawValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		return CloneRawMap(tv)
	case []any:
		out := make([]any, len(tv))
		for i, el := range tv {
			out[i] = cloneRawValue(el)
		}
		return out
	case []string:
		return append([]string(nil), tv...)
	case []int:
		return append([]int(nil), tv...)
	case map[string]string:
		out := make(map[string]string, len(tv))
		for k, s := range tv {
			out[k] = s
		}
		return out
	default:
		return v
	}
}

// CloneNodeIR returns a deep copy of ir.
func CloneNodeIR(ir *NodeIR) *NodeIR {
	if ir == nil {
		return nil
	}
	cp := *ir
	if ir.UDP != nil {
		b := *ir.UDP
		cp.UDP = &b
	}
	if ir.TFO != nil {
		b := *ir.TFO
		cp.TFO = &b
	}
	if ir.Auth != nil {
		a := *ir.Auth
		if ir.Auth.AlterID != nil {
			aid := *ir.Auth.AlterID
			a.AlterID = &aid
		}
		cp.Auth = &a
	}
	if ir.Transport != nil {
		tr := *ir.Transport
		if ir.Transport.Headers != nil {
			tr.Headers = CloneRawMap(ir.Transport.Headers)
		}
		if ir.Transport.XhttpOpts != nil {
			tr.XhttpOpts = CloneRawMap(ir.Transport.XhttpOpts)
		}
		if ir.Transport.XdriveOpts != nil {
			tr.XdriveOpts = CloneRawMap(ir.Transport.XdriveOpts)
		}
		cp.Transport = &tr
	}
	if ir.TLS != nil {
		tl := *ir.TLS
		if ir.TLS.SNI != nil {
			s := *ir.TLS.SNI
			tl.SNI = &s
		}
		if ir.TLS.ALPN != nil {
			tl.ALPN = append([]string(nil), ir.TLS.ALPN...)
		}
		if ir.TLS.SkipCertVerify != nil {
			b := *ir.TLS.SkipCertVerify
			tl.SkipCertVerify = &b
		}
		if ir.TLS.DisableSNI != nil {
			b := *ir.TLS.DisableSNI
			tl.DisableSNI = &b
		}
		if ir.TLS.Reality != nil {
			r := *ir.TLS.Reality
			if ir.TLS.Reality.SupportX25519mlkem768 != nil {
				b := *ir.TLS.Reality.SupportX25519mlkem768
				r.SupportX25519mlkem768 = &b
			}
			tl.Reality = &r
		}
		if ir.TLS.ECH != nil {
			e := *ir.TLS.ECH
			if ir.TLS.ECH.Enabled != nil {
				b := *ir.TLS.ECH.Enabled
				e.Enabled = &b
			}
			tl.ECH = &e
		}
		cp.TLS = &tl
	}
	if ir.ProtocolParams != nil {
		cp.ProtocolParams = CloneRawMap(ir.ProtocolParams)
	}
	if ir.Metadata != nil {
		m := *ir.Metadata
		if ir.Metadata.Tags != nil {
			m.Tags = append([]string(nil), ir.Metadata.Tags...)
		}
		cp.Metadata = &m
	}
	if ir.RawConfig != nil {
		cp.RawConfig = CloneRawMap(ir.RawConfig)
	}
	return &cp
}

// NodeIRAuth stores protocol authentication credentials.
type NodeIRAuth struct {
	UUID         string `json:"uuid,omitempty"`
	Password     string `json:"password,omitempty"`
	Username     string `json:"username,omitempty"`
	Cipher       string `json:"cipher,omitempty"`
	AlterID      *int   `json:"alterId,omitempty"`
	PSK          string `json:"psk,omitempty"`
	Token        string `json:"token,omitempty"`
	PrivateKey   string `json:"privateKey,omitempty"`
	PublicKey    string `json:"publicKey,omitempty"`
	PresharedKey string `json:"presharedKey,omitempty"`
	Flow         string `json:"flow,omitempty"`
	Encryption   string `json:"encryption,omitempty"`
}

// NodeIRTransport stores transport configuration.
type NodeIRTransport struct {
	Type         string         `json:"type"`
	Path         string         `json:"path,omitempty"`
	Host         any            `json:"host,omitempty"`
	Headers      map[string]any `json:"headers,omitempty"`
	ServiceName  string         `json:"serviceName,omitempty"`
	Mode         string         `json:"mode,omitempty"`
	HeaderType   string         `json:"headerType,omitempty"`
	QuicSecurity string         `json:"quicSecurity,omitempty"`
	QuicKey      string         `json:"quicKey,omitempty"`
	Authority    string         `json:"authority,omitempty"`
	XhttpOpts    map[string]any `json:"xhttpOpts,omitempty"`
	XdriveOpts   map[string]any `json:"xdriveOpts,omitempty"`
}

// NodeIRReality stores REALITY TLS parameters.
type NodeIRReality struct {
	PublicKey             string `json:"publicKey,omitempty"`
	ShortID               string `json:"shortId,omitempty"`
	SpiderX               string `json:"spiderX,omitempty"`
	SupportX25519mlkem768 *bool  `json:"supportX25519mlkem768,omitempty"`
	Mldsa65Verify         string `json:"mldsa65Verify,omitempty"`
}

// NodeIREch stores ECH configuration.
type NodeIREch struct {
	Enabled         *bool  `json:"enabled,omitempty"`
	Config          string `json:"config,omitempty"`
	QueryServerName string `json:"queryServerName,omitempty"`
}

// NodeIRTls stores TLS, Reality, and ECH parameters.
type NodeIRTls struct {
	Enabled                     bool           `json:"enabled"`
	Security                    string         `json:"security"`
	SNI                         *string        `json:"sni,omitempty"`
	ALPN                        []string       `json:"alpn,omitempty"`
	SkipCertVerify              *bool          `json:"skipCertVerify,omitempty"`
	ClientFingerprint           string         `json:"clientFingerprint,omitempty"`
	Fingerprint                 string         `json:"fingerprint,omitempty"`
	PinnedPeerCertSha256        string         `json:"pinnedPeerCertSha256,omitempty"`
	ServerCertFingerprintSha256 string         `json:"serverCertFingerprintSha256,omitempty"`
	DisableSNI                  *bool          `json:"disableSni,omitempty"`
	Reality                     *NodeIRReality `json:"reality,omitempty"`
	ECH                         *NodeIREch     `json:"ech,omitempty"`
}

// NodeIRMetadata holds parsed region, flag, multiplier, and tags.
type NodeIRMetadata struct {
	Region       string   `json:"region"`
	Flag         string   `json:"flag"`
	CleanName    string   `json:"cleanName"`
	Tags         []string `json:"tags"`
	OriginalName string   `json:"originalName"`
	Multiplier   float64  `json:"multiplier"`
}

// ParseNodeIROptions configures ParseURLToNodeIR.
type ParseNodeIROptions struct {
	Validate        *bool
	ExtractMetadata bool
	SourceURL       string
}

// BatchParseOptions configures ParseURLsToNodeIRs and URLsToClashProxies.
type BatchParseOptions struct {
	EnableTFO             *bool
	EnableUDP             *bool
	SkipCertVerify        bool
	SupportX25519mlkem768 *bool
	AddFlagEmoji          *bool
}

// ClashProxyOptions configures NodeIRToClashProxy.
type ClashProxyOptions struct {
	StripMetadata               bool
	StripEchFingerprintConflict *bool
	ValidateClientFingerprint   *bool
}

// ParsedNodeInfo represents basic parsed metadata for a node URI.
type ParsedNodeInfo struct {
	Protocol string `json:"protocol"`
	Name     string `json:"name"`
	Region   string `json:"region"`
	Server   string `json:"server,omitempty"`
	Port     string `json:"port,omitempty"`
	URL      string `json:"url,omitempty"`
}

// ValidateNodeIR enforces the same constraints as Zod NodeIRSchema,
// while permitting raw-config passthrough nodes (such as masque, openvpn, tailscale, or future types).
func ValidateNodeIR(ir *NodeIR) bool {
	if ir == nil {
		return false
	}
	if ir.RawFormat != "" && len(ir.RawConfig) > 0 {
		return strings.TrimSpace(ir.Name) != "" && strings.TrimSpace(ir.Protocol) != ""
	}
	if strings.TrimSpace(ir.Name) == "" || strings.TrimSpace(ir.Server) == "" {
		return false
	}
	if ir.Port < 1 || ir.Port > 65535 {
		return false
	}
	if !slices.Contains(NodeIRProtocols, ir.Protocol) {
		return false
	}
	if ir.Auth != nil && ir.Auth.AlterID != nil && *ir.Auth.AlterID < 0 {
		return false
	}
	if ir.Transport != nil && ir.Transport.Type != "" {
		if !slices.Contains(NodeIRTransportTypes, ir.Transport.Type) {
			return false
		}
	}
	if ir.TLS != nil && ir.TLS.Security != "" {
		switch ir.TLS.Security {
		case "none", "tls", "reality":
		default:
			return false
		}
	}
	return true
}

// jsonKV represents an ordered key-value entry for JS-compatible JSON stringify.
type jsonKV struct {
	Key   string
	Value any
}

// OrderedObject preserves key insertion order during JSON marshaling without HTML escaping.
type OrderedObject struct {
	Pairs []jsonKV
}

// Set sets or updates a key in the OrderedObject, preserving position when already present.
func (o *OrderedObject) Set(key string, value any) {
	for i := range o.Pairs {
		if o.Pairs[i].Key == key {
			o.Pairs[i].Value = value
			return
		}
	}
	o.Pairs = append(o.Pairs, jsonKV{Key: key, Value: value})
}

// MarshalJSON encodes the OrderedObject in insertion order without HTML escaping.
func (o OrderedObject) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, kv := range o.Pairs {
		if i > 0 {
			buf.WriteByte(',')
		}
		kBytes, err := marshalNoEscape(kv.Key)
		if err != nil {
			return nil, err
		}
		vBytes, err := marshalNoEscape(kv.Value)
		if err != nil {
			return nil, err
		}
		buf.Write(kBytes)
		buf.WriteByte(':')
		buf.Write(vBytes)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	b := buf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return b, nil
}

// BoolPtr returns a pointer to b.
func BoolPtr(b bool) *bool { return &b }

// IntPtr returns a pointer to v.
func IntPtr(v int) *int { return &v }

// StrPtr returns a pointer to s.
func StrPtr(s string) *string { return &s }
