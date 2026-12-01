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
	"udp",
}

// NodeIR represents the unified intermediate representation for a proxy node.
type NodeIR struct {
	ID             string         `json:"id,omitempty"`
	Name           string         `json:"name"`
	Protocol       string         `json:"protocol"`
	Server         string         `json:"server"`
	Port           int            `json:"port"`
	UDP            *bool          `json:"udp,omitempty"`
	TFO            *bool          `json:"tfo,omitempty"`
	DialerProxy    string         `json:"dialerProxy,omitempty"`
	Auth           *NodeIRAuth    `json:"auth,omitempty"`
	Transport      *NodeIRTransport `json:"transport,omitempty"`
	TLS            *NodeIRTls     `json:"tls,omitempty"`
	ProtocolParams map[string]any `json:"protocolParams,omitempty"`
	Metadata       *NodeIRMetadata `json:"metadata,omitempty"`
	SourceURL      string         `json:"sourceUrl,omitempty"`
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
	Enabled                   bool           `json:"enabled"`
	Security                  string         `json:"security"`
	SNI                       *string        `json:"sni,omitempty"`
	ALPN                      []string       `json:"alpn,omitempty"`
	SkipCertVerify            *bool          `json:"skipCertVerify,omitempty"`
	ClientFingerprint         string         `json:"clientFingerprint,omitempty"`
	Fingerprint               string         `json:"fingerprint,omitempty"`
	PinnedPeerCertSha256      string         `json:"pinnedPeerCertSha256,omitempty"`
	ServerCertFingerprintSha256 string       `json:"serverCertFingerprintSha256,omitempty"`
	DisableSNI                *bool          `json:"disableSni,omitempty"`
	Reality                   *NodeIRReality `json:"reality,omitempty"`
	ECH                       *NodeIREch     `json:"ech,omitempty"`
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

// SS2022ValidationDetails describes key length mismatches or invalid passwords.
type SS2022ValidationDetails struct {
	Cipher            string  `json:"cipher"`
	Password          string  `json:"password,omitempty"`
	ExpectedKeyLength int     `json:"expectedKeyLength,omitempty"`
	ActualKeyLength   *int    `json:"actualKeyLength,omitempty"`
	SuggestedCipher   *string `json:"suggestedCipher,omitempty"`
	Suggestion        string  `json:"suggestion,omitempty"`
}

// SS2022ValidationResult represents the validation result for an SS2022 node.
type SS2022ValidationResult struct {
	Valid   bool                     `json:"valid"`
	Warning string                   `json:"warning,omitempty"`
	Error   string                   `json:"error,omitempty"`
	Details *SS2022ValidationDetails `json:"details,omitempty"`
}

// SS2022FixChanges records cipher updates made by FixSS2022Node.
type SS2022FixChanges struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason,omitempty"`
}

// SS2022FixResult represents the outcome of attempting to fix an SS2022 node.
type SS2022FixResult struct {
	Fixed       bool              `json:"fixed"`
	OriginalURL string            `json:"originalUrl"`
	FixedURL    string            `json:"fixedUrl,omitempty"`
	Reason      string            `json:"reason,omitempty"`
	Error       string            `json:"error,omitempty"`
	Changes     *SS2022FixChanges `json:"changes,omitempty"`
}

// ValidateNodeIR enforces the same constraints as Zod NodeIRSchema.
func ValidateNodeIR(ir *NodeIR) bool {
	if ir == nil {
		return false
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

// AsBoolValue extracts a boolean from interface value matching TS Boolean / boolean checks.
func AsBoolValue(v any) (bool, bool) {
	if b, ok := v.(bool); ok {
		return b, true
	}
	return false, false
}
