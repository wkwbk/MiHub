package cores

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

const (
	CoreXray    = "xray"
	CoreSingbox = "sing-box"
)

// ProtocolCapability describes the exact capabilities of a protocol under a specific core.
// This acts as the Single Source of Truth for both backend validation and frontend UI rendering.
type ProtocolCapability struct {
	ID                    string        `json:"id"`
	Label                 string        `json:"label"`
	Category              string        `json:"category"` // proxy | quic | tunnel | local
	Summary               string        `json:"summary,omitempty"`
	Guide                 string        `json:"guide,omitempty"`
	ClientsSupported      []string      `json:"clientsSupported,omitempty"`
	ProtocolSection       string        `json:"protocolSection,omitempty"`
	Fields                []FieldSchema `json:"fields,omitempty"`
	CanTransport          bool          `json:"canTransport"`
	AllowedNetworks       []string      `json:"allowedNetworks"`
	DefaultNetwork        string        `json:"defaultNetwork"`
	CanSecurity           bool          `json:"canSecurity"`
	AllowedSecurities     []string      `json:"allowedSecurities"`
	DefaultSecurity       string        `json:"defaultSecurity"`
	CanSniffing           bool          `json:"canSniffing"`
	CanSockopt            bool          `json:"canSockopt"`
	SupportsFallbacks     bool          `json:"supportsFallbacks"`
	SupportsFlow          bool          `json:"supportsFlow"`
	SupportsTestseed      bool          `json:"supportsTestseed"`
	SupportsSniMux        bool          `json:"supportsSniMux"`
	SupportsSelfSignedTls bool          `json:"supportsSelfSignedTls"`
	SupportsPortHopping   bool          `json:"supportsPortHopping"`
	UsesUUID              bool          `json:"usesUUID"`
	UsesPassword          bool          `json:"usesPassword"`
	Clientless            bool          `json:"clientless"`
	DefaultPort           int           `json:"defaultPort"`
	DefaultAlpn           []string      `json:"defaultAlpn,omitempty"`
}

// CoreDescriptor describes a proxy core engine and its supported protocol matrix.
type CoreDescriptor struct {
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Description   string               `json:"description,omitempty"`
	OnDemand      bool                 `json:"onDemand,omitempty"`
	ReservedPorts []int                `json:"reservedPorts,omitempty"`
	Protocols     []ProtocolCapability `json:"protocols"`
}

// InboundPresetDescriptor describes a quick-start inbound preset tied to a specific core + protocol.
type InboundPresetDescriptor struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	Core        string         `json:"core"`
	Protocol    string         `json:"protocol"`
	Network     string         `json:"network"`
	Security    string         `json:"security"`
	DefaultPort int            `json:"defaultPort"`
	CertMode    string         `json:"certMode"` // none | selfsigned | required
	Defaults    map[string]any `json:"defaults,omitempty"`
}

// FieldOption represents one selectable choice in a declarative select FieldSchema.
type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// FieldCondition conditionally reveals a declarative FieldSchema when another field matches one of Values.
type FieldCondition struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

// FieldSchema describes a single form input rendered automatically by the frontend DynamicSchemaFields renderer.
type FieldSchema struct {
	Key         string          `json:"key"`
	Label       string          `json:"label"`
	Type        string          `json:"type"` // text | password | number | select | switch | textarea | json
	Placeholder string          `json:"placeholder,omitempty"`
	Help        string          `json:"help,omitempty"`
	Required    bool            `json:"required,omitempty"`
	Advanced    bool            `json:"advanced,omitempty"`
	Monospace   bool            `json:"monospace,omitempty"`
	Default     any             `json:"default,omitempty"`
	Options     []FieldOption   `json:"options,omitempty"`
	VisibleWhen *FieldCondition `json:"visibleWhen,omitempty"`
}

// TransportDescriptor provides user-facing guidance, compatibility badges, constraints, and declarative fields
// for a transport network (e.g. "xdrive"). Frontends render these automatically without bespoke Vue views.
type TransportDescriptor struct {
	ID                string        `json:"id"`
	Label             string        `json:"label"`
	Summary           string        `json:"summary,omitempty"`
	Guide             string        `json:"guide,omitempty"`
	ClientsSupported  []string      `json:"clientsSupported,omitempty"`
	AllowedSecurities []string      `json:"allowedSecurities,omitempty"` // Optional tighter security restriction (e.g. xdrive forbids reality)
	Fields            []FieldSchema `json:"fields,omitempty"`
}

// CoreCatalogResponse is returned by GET /api/v1/cores/capabilities for frontend capability-driven rendering.
type CoreCatalogResponse struct {
	Success    bool                           `json:"success"`
	Cores      []CoreDescriptor               `json:"cores"`
	Presets    []InboundPresetDescriptor      `json:"presets"`
	Transports map[string]TransportDescriptor `json:"transports,omitempty"`
}

// RenderContext carries all state needed by a CoreDriver to render a worker's runtime configuration.
type RenderContext struct {
	Inbounds    []protocol.InboundSpec
	Outbounds   []protocol.OutboundSpec
	Rules       []protocol.RoutingRuleSpec
	Balancers   []protocol.BalancerSpec
	Observatory *protocol.ObservatoryConfig
	NowMs       int64
}

// CoreDriver is the pluggable interface that every proxy core (xray, sing-box, mihomo, ...) implements.
// Adding a new core only requires implementing CoreDriver and calling Register().
type CoreDriver interface {
	ID() string
	Order() int
	Descriptor() CoreDescriptor
	Presets() []InboundPresetDescriptor
	Transports() []TransportDescriptor
	SupportsProtocol(proto string) (ProtocolCapability, bool)
	RenderConfig(ctx RenderContext) (string, error)
	BuildClientShareLink(ib protocol.InboundSpec, client protocol.ClientSpec, publicHost string) string
	BuildStandaloneShareLink(ib protocol.InboundSpec, publicHost string) string
}

var (
	registryMu sync.RWMutex
	drivers    = make(map[string]CoreDriver)
)

// Register registers (or replaces) a CoreDriver in the global registry.
func Register(d CoreDriver) {
	if d == nil {
		return
	}
	id := NormalizeCoreID(d.ID())
	if id == "" {
		return
	}
	registryMu.Lock()
	drivers[id] = d
	registryMu.Unlock()
}

// NormalizeCoreID canonicalizes core identifiers (e.g. "singbox" -> "sing-box").
func NormalizeCoreID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "singbox", "sing_box":
		return CoreSingbox
	case "xray-core", "xray_core":
		return CoreXray
	case "clash-meta", "clash.meta", "clash_meta", "mihomo-core":
		return "mihomo"
	default:
		return s
	}
}

// Get retrieves a registered CoreDriver by ID.
func Get(coreID string) (CoreDriver, bool) {
	id := NormalizeCoreID(coreID)
	registryMu.RLock()
	d, ok := drivers[id]
	registryMu.RUnlock()
	return d, ok
}

// List returns all registered drivers in deterministic display order.
func List() []CoreDriver {
	registryMu.RLock()
	out := make([]CoreDriver, 0, len(drivers))
	for _, d := range drivers {
		out = append(out, d)
	}
	registryMu.RUnlock()
	slices.SortFunc(out, func(a, b CoreDriver) int {
		if c := cmp.Compare(a.Order(), b.Order()); c != 0 {
			return c
		}
		return cmp.Compare(a.ID(), b.ID())
	})
	return out
}

// DefaultCoreForProtocol returns the preferred default core for a protocol when core is omitted.
func DefaultCoreForProtocol(proto string) string {
	p := strings.ToLower(strings.TrimSpace(proto))
	for _, d := range List() {
		if _, ok := d.SupportsProtocol(p); ok {
			return d.ID()
		}
	}
	return CoreXray
}

// EffectiveCore resolves the effective core ID for an InboundSpec.
func EffectiveCore(ib protocol.InboundSpec) string {
	if id := NormalizeCoreID(ib.Core); id != "" {
		return id
	}
	return DefaultCoreForProtocol(ib.Protocol)
}

// DriverForInbound returns the CoreDriver responsible for an InboundSpec.
func DriverForInbound(ib protocol.InboundSpec) (CoreDriver, bool) {
	return Get(EffectiveCore(ib))
}

// Resolve validates a (core, protocol) pair and returns the matching driver + capability.
// If requestedCore is empty, the first registered driver supporting proto is selected.
func Resolve(requestedCore, proto string) (CoreDriver, ProtocolCapability, error) {
	p := strings.ToLower(strings.TrimSpace(proto))
	if p == "" {
		p = "vless"
	}
	c := NormalizeCoreID(requestedCore)
	if c == "" {
		for _, d := range List() {
			if cap, ok := d.SupportsProtocol(p); ok {
				return d, cap, nil
			}
		}
		return nil, ProtocolCapability{}, fmt.Errorf("unsupported protocol %q", p)
	}
	d, ok := Get(c)
	if !ok {
		names := make([]string, 0)
		for _, drv := range List() {
			names = append(names, drv.ID())
		}
		return nil, ProtocolCapability{}, fmt.Errorf("unsupported core %q (available: %s)", requestedCore, strings.Join(names, ", "))
	}
	cap, ok := d.SupportsProtocol(p)
	if !ok {
		supported := make([]string, 0, len(d.Descriptor().Protocols))
		for _, pc := range d.Descriptor().Protocols {
			supported = append(supported, pc.ID)
		}
		return nil, ProtocolCapability{}, fmt.Errorf("core %q does not support protocol %q (supported: %s)", d.ID(), p, strings.Join(supported, ", "))
	}
	return d, cap, nil
}

// SupportsSniMux reports whether the given (core, protocol, security) supports TCP SNI multiplexing.
func SupportsSniMux(coreID, proto, security string) bool {
	sec := strings.ToLower(strings.TrimSpace(security))
	if sec != "tls" && sec != "reality" {
		return false
	}
	_, cap, err := Resolve(coreID, proto)
	if err != nil {
		return false
	}
	return cap.SupportsSniMux
}

// IsClientless reports whether the (core, protocol) operates without per-user Clients entries.
func IsClientless(coreID, proto string) bool {
	_, cap, err := Resolve(coreID, proto)
	if err != nil {
		return false
	}
	return cap.Clientless
}

// ReservedPorts returns all local API ports reserved across all registered cores.
func ReservedPorts() map[int]string {
	out := make(map[int]string)
	for _, d := range List() {
		desc := d.Descriptor()
		for _, p := range desc.ReservedPorts {
			out[p] = desc.Name
		}
	}
	return out
}

// Catalog builds the complete CoreCatalogResponse served to the frontend.
func Catalog() CoreCatalogResponse {
	list := List()
	coreDescs := make([]CoreDescriptor, 0, len(list))
	presets := make([]InboundPresetDescriptor, 0)
	transports := make(map[string]TransportDescriptor)
	for _, d := range list {
		coreDescs = append(coreDescs, d.Descriptor())
		presets = append(presets, d.Presets()...)
		for _, td := range d.Transports() {
			if strings.TrimSpace(td.ID) != "" {
				transports[td.ID] = td
			}
		}
	}
	return CoreCatalogResponse{
		Success:    true,
		Cores:      coreDescs,
		Presets:    presets,
		Transports: transports,
	}
}

// TransportDescriptorFor looks up the declarative TransportDescriptor for a transport ID.
func TransportDescriptorFor(network string) (TransportDescriptor, bool) {
	id := strings.ToLower(strings.TrimSpace(network))
	for _, d := range List() {
		for _, td := range d.Transports() {
			if strings.EqualFold(td.ID, id) {
				return td, true
			}
		}
	}
	return TransportDescriptor{}, false
}

// BuildClientShareLink dispatches client share link generation to the inbound's CoreDriver.
func BuildClientShareLink(ib protocol.InboundSpec, client protocol.ClientSpec, publicHost string) string {
	if d, ok := DriverForInbound(ib); ok {
		return d.BuildClientShareLink(ib, client, publicHost)
	}
	return ""
}

// BuildStandaloneShareLink dispatches standalone share link generation to the inbound's CoreDriver.
func BuildStandaloneShareLink(ib protocol.InboundSpec, publicHost string) string {
	if d, ok := DriverForInbound(ib); ok {
		return d.BuildStandaloneShareLink(ib, publicHost)
	}
	return ""
}

// ContainsString reports whether slice contains target (case-insensitive).
func ContainsString(slice []string, target string) bool {
	t := strings.ToLower(strings.TrimSpace(target))
	for _, s := range slice {
		if strings.ToLower(strings.TrimSpace(s)) == t {
			return true
		}
	}
	return false
}
