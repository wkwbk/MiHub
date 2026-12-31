package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

type canonicalConfigContent struct {
	XrayConfig        string         `json:"xrayConfig,omitempty"`
	SingboxConfig     string         `json:"singboxConfig,omitempty"`
	PortHopping       []PortHopRule  `json:"portHopping,omitempty"`
	SniMux            []SniMuxConfig `json:"sniMux,omitempty"`
	SelfSignedDomains []string       `json:"selfSignedDomains,omitempty"`
}

// HashConfigPush returns the deterministic 64-character SHA-256 hex digest of rendered Worker config payloads.
func HashConfigPush(push WorkerConfigPush) string {
	raw, err := json.Marshal(canonicalConfigContent{
		XrayConfig:        push.XrayConfig,
		SingboxConfig:     push.SingboxConfig,
		PortHopping:       push.PortHopping,
		SniMux:            push.SniMux,
		SelfSignedDomains: push.SelfSignedDomains,
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ShortConfigHash returns a compact 7-character fingerprint for UI badges and logs.
func ShortConfigHash(hash string) string {
	clean := strings.TrimSpace(hash)
	if len(clean) <= 7 {
		return clean
	}
	return clean[:7]
}
