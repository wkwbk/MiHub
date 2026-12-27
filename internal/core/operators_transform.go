package core

import (
	"net"
	"strings"

	"github.com/dlclark/regexp2"
)

// OperatorTraceStepSummary summarizes the effect of one operator step in the pipeline.
type OperatorTraceStepSummary struct {
	StepIndex     int    `json:"stepIndex"`
	Type          string `json:"type"`
	Enabled       bool   `json:"enabled"`
	BeforeCount   int    `json:"beforeCount"`
	AfterCount    int    `json:"afterCount"`
	RemovedCount  int    `json:"removedCount"`
	RenamedCount  int    `json:"renamedCount"`
	ModifiedCount int    `json:"modifiedCount"`
}

// OperatorTraceKeptItem describes a surviving node after the operator pipeline with before/after diff metadata.
type OperatorTraceKeptItem struct {
	OriginalIndex   int      `json:"originalIndex"`
	FinalIndex      int      `json:"finalIndex"`
	OriginalName    string   `json:"originalName"`
	FinalName       string   `json:"finalName"`
	Protocol        string   `json:"protocol"`
	OriginalServer  string   `json:"originalServer"`
	FinalServer     string   `json:"finalServer"`
	Port            int      `json:"port"`
	Region          string   `json:"region"`
	Renamed         bool     `json:"renamed"`
	PropertyChanged bool     `json:"propertyChanged"`
	ChangedProps    []string `json:"changedProps,omitempty"`
}

// OperatorTraceRemovedItem describes a node dropped during the operator pipeline.
type OperatorTraceRemovedItem struct {
	OriginalIndex int    `json:"originalIndex"`
	OriginalName  string `json:"originalName"`
	Protocol      string `json:"protocol"`
	Server        string `json:"server"`
	Port          int    `json:"port"`
	Region        string `json:"region"`
	StepIndex     int    `json:"stepIndex"`
	StepType      string `json:"stepType"`
	Reason        string `json:"reason"` // "filtered" | "deduped" | "unresolved"
}

// OperatorTraceResult holds the full before/after diff trace of an operator chain execution.
type OperatorTraceResult struct {
	BeforeCount   int                        `json:"beforeCount"`
	AfterCount    int                        `json:"afterCount"`
	RemovedCount  int                        `json:"removedCount"`
	RenamedCount  int                        `json:"renamedCount"`
	ModifiedCount int                        `json:"modifiedCount"`
	DedupedCount  int                        `json:"dedupedCount"`
	Steps         []OperatorTraceStepSummary `json:"steps"`
	Kept          []OperatorTraceKeptItem    `json:"kept"`
	Removed       []OperatorTraceRemovedItem `json:"removed"`
}

type recordSnapshot struct {
	name           string
	server         string
	port           int
	protocol       string
	region         string
	udp            string
	tfo            string
	skipCertVerify string
	dialerProxy    string
	interfaceName  string
	ipVersion      string
}

func triBoolState(p *bool) string {
	if p == nil {
		return ""
	}
	if *p {
		return "true"
	}
	return "false"
}

func snapshotRecord(r *NodeRecord) recordSnapshot {
	snap := recordSnapshot{
		name:     r.Name,
		server:   r.Server,
		protocol: r.Protocol,
		region:   r.Region,
	}
	if r.IR != nil {
		snap.port = r.IR.Port
		snap.udp = triBoolState(r.IR.UDP)
		snap.tfo = triBoolState(r.IR.TFO)
		if r.IR.TLS != nil {
			snap.skipCertVerify = triBoolState(r.IR.TLS.SkipCertVerify)
		}
		snap.dialerProxy = r.IR.DialerProxy
		snap.interfaceName = r.IR.InterfaceName
		snap.ipVersion = r.IR.IPVersion
	}
	return snap
}

func diffRecordSnapshots(before, after recordSnapshot) []string {
	var changed []string
	if before.server != after.server {
		changed = append(changed, "server")
	}
	if before.udp != after.udp {
		changed = append(changed, "udp")
	}
	if before.tfo != after.tfo {
		changed = append(changed, "tfo")
	}
	if before.skipCertVerify != after.skipCertVerify {
		changed = append(changed, "skipCertVerify")
	}
	if before.dialerProxy != after.dialerProxy {
		changed = append(changed, "dialerProxy")
	}
	if before.interfaceName != after.interfaceName {
		changed = append(changed, "interfaceName")
	}
	if before.ipVersion != after.ipVersion {
		changed = append(changed, "ipVersion")
	}
	return changed
}

func parseTriStateBool(raw any) (val bool, set bool) {
	switch v := raw.(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "on", "1", "enable", "enabled":
			return true, true
		case "false", "off", "0", "disable", "disabled":
			return false, true
		}
	}
	return false, false
}

var validIPVersions = map[string]bool{
	"dual":        true,
	"ipv4":        true,
	"ipv6":        true,
	"ipv4-prefer": true,
	"ipv6-prefer": true,
}

func ensureRecordIR(r *NodeRecord) *NodeIR {
	if r.IR != nil {
		if r.Name != "" && r.IR.Name != r.Name {
			return SetNodeIRName(r.IR, r.Name)
		}
		return CloneNodeIR(r.IR)
	}
	if strings.TrimSpace(r.URL) != "" {
		ir := ParseURLToNodeIRRaw(r.URL)
		if ir != nil && r.Name != "" && ir.Name != r.Name {
			return SetNodeIRName(ir, r.Name)
		}
		return ir
	}
	return nil
}

func syncRecordURLFromIR(cp *NodeRecord, ir *NodeIR) {
	cp.IR = ir
	cp.Server = ir.Server
	if ir.RawFormat == "" && ir.SourceURL != "" {
		if serialized := SerializeNodeIRToURL(ir); serialized != "" {
			ir.SourceURL = serialized
			cp.URL = serialized
		}
	}
}

func singboxStrategyFromIPVersion(ipVersion string) string {
	switch strings.ToLower(strings.TrimSpace(ipVersion)) {
	case "ipv4":
		return "ipv4_only"
	case "ipv6":
		return "ipv6_only"
	case "ipv4-prefer":
		return "prefer_ipv4"
	case "ipv6-prefer":
		return "prefer_ipv6"
	default:
		return ""
	}
}

func opSetProperty(records []*NodeRecord, params map[string]any) []*NodeRecord {
	if len(records) == 0 || params == nil {
		return records
	}
	udpVal, setUDP := parseTriStateBool(params["udp"])
	tfoVal, setTFO := parseTriStateBool(params["tfo"])
	scvVal, setSCV := parseTriStateBool(params["skipCertVerify"])
	dialerProxy := strings.TrimSpace(anyToString(params["dialerProxy"]))
	clearDialer := params["clearDialerProxy"] == true
	interfaceName := strings.TrimSpace(anyToString(params["interfaceName"]))
	ipVersion := strings.ToLower(strings.TrimSpace(anyToString(params["ipVersion"])))
	if ipVersion != "" && !validIPVersions[ipVersion] {
		ipVersion = ""
	}
	if !setUDP && !setTFO && !setSCV && dialerProxy == "" && !clearDialer && interfaceName == "" && ipVersion == "" {
		return records
	}

	var matcher func(*NodeRecord) bool
	if m, ok := params["match"].(map[string]any); ok && m != nil && m["enabled"] == true {
		pattern := strings.TrimSpace(anyToString(m["pattern"]))
		protocols := readStringList(m["protocols"])
		regions := readStringList(m["regions"])
		if pattern != "" || len(protocols) > 0 || len(regions) > 0 {
			var re *regexp2.Regexp
			hasRe := false
			if pattern != "" && IsSafeUserRegexPattern(pattern, 512) {
				if compiled, err := CompileUserRegex(pattern, "i"); err == nil {
					re = compiled
					hasRe = true
				}
			}
			protoSet := make(map[string]bool, len(protocols))
			for _, p := range protocols {
				if norm := normalizeOperatorProto(p); norm != "" {
					protoSet[norm] = true
				}
			}
			regionSet := make(map[string]bool, len(regions))
			for _, rg := range regions {
				if t := strings.TrimSpace(rg); t != "" {
					regionSet[toRegionZh(t)] = true
					regionSet[strings.ToLower(t)] = true
				}
			}
			matcher = func(r *NodeRecord) bool {
				if len(protoSet) > 0 && !protoSet[normalizeOperatorProto(r.Protocol)] {
					return false
				}
				if len(regionSet) > 0 {
					enriched := EnsureRegionInfo(r, false)
					hit := regionSet[toRegionZh(enriched.RegionZh)] ||
						regionSet[strings.ToLower(enriched.Region)] ||
						regionSet[strings.ToLower(enriched.RegionCode)]
					if !hit {
						return false
					}
				}
				if pattern != "" && (!hasRe || !UserRegexMatch(re, r.Name)) {
					return false
				}
				return true
			}
		}
	}

	res := make([]*NodeRecord, len(records))
	for i, r := range records {
		if r == nil || (matcher != nil && !matcher(r)) {
			res[i] = r
			continue
		}
		ir := ensureRecordIR(r)
		if ir == nil {
			res[i] = r
			continue
		}
		if setUDP {
			ir.UDP = BoolPtr(udpVal)
		}
		if setTFO {
			ir.TFO = BoolPtr(tfoVal)
		}
		if setSCV {
			if ir.TLS == nil {
				ir.TLS = &NodeIRTls{Enabled: false, Security: "none"}
			}
			ir.TLS.SkipCertVerify = BoolPtr(scvVal)
		}
		if clearDialer {
			ir.DialerProxy = ""
		} else if dialerProxy != "" {
			ir.DialerProxy = dialerProxy
		}
		if interfaceName != "" {
			ir.InterfaceName = interfaceName
		}
		if ipVersion != "" {
			ir.IPVersion = ipVersion
		}

		if len(ir.RawConfig) > 0 {
			switch ir.RawFormat {
			case "clash":
				if setUDP {
					ir.RawConfig["udp"] = udpVal
				}
				if setTFO {
					ir.RawConfig["tfo"] = tfoVal
				}
				if setSCV {
					ir.RawConfig["skip-cert-verify"] = scvVal
				}
				if clearDialer {
					delete(ir.RawConfig, "dialer-proxy")
				} else if dialerProxy != "" {
					ir.RawConfig["dialer-proxy"] = dialerProxy
				}
				if interfaceName != "" {
					ir.RawConfig["interface-name"] = interfaceName
				}
				if ipVersion != "" {
					ir.RawConfig["ip-version"] = ipVersion
				}
			case "singbox-outbound", "singbox-endpoint":
				if setTFO {
					ir.RawConfig["tcp_fast_open"] = tfoVal
				}
				if setSCV {
					tlsMap, _ := ir.RawConfig["tls"].(map[string]any)
					if tlsMap == nil {
						tlsMap = make(map[string]any)
						ir.RawConfig["tls"] = tlsMap
					}
					tlsMap["insecure"] = scvVal
				}
				if clearDialer {
					delete(ir.RawConfig, "detour")
				} else if dialerProxy != "" {
					ir.RawConfig["detour"] = dialerProxy
				}
				if interfaceName != "" {
					ir.RawConfig["bind_interface"] = interfaceName
				}
				if ipVersion != "" {
					if ds := singboxStrategyFromIPVersion(ipVersion); ds != "" {
						ir.RawConfig["domain_strategy"] = ds
					} else {
						delete(ir.RawConfig, "domain_strategy")
					}
				}
			}
		}

		cp := *r
		syncRecordURLFromIR(&cp, ir)
		res[i] = &cp
	}
	return res
}

func isHostHeaderTransport(trType string) bool {
	switch strings.ToLower(strings.TrimSpace(trType)) {
	case "ws", "http", "h2", "httpupgrade", "xhttp":
		return true
	default:
		return false
	}
}

func opResolveDomain(records []*NodeRecord, params map[string]any, ctx *OperatorContext) []*NodeRecord {
	if len(records) == 0 || ctx == nil || ctx.ResolveDomains == nil {
		return records
	}
	provider := strings.ToLower(strings.TrimSpace(anyToString(params["provider"])))
	if provider == "" {
		provider = "auto"
	}
	ipType := strings.TrimSpace(anyToString(params["ipType"]))
	if ipType == "" {
		ipType = "IPv4"
	}
	removeUnresolved := params["removeUnresolved"] == true

	seen := make(map[string]struct{})
	domains := make([]string, 0)
	for _, r := range records {
		if r == nil {
			continue
		}
		srv := strings.Trim(strings.TrimSpace(r.Server), "[]")
		if srv == "" || net.ParseIP(srv) != nil {
			continue
		}
		low := strings.ToLower(srv)
		if _, exists := seen[low]; !exists {
			seen[low] = struct{}{}
			domains = append(domains, low)
		}
	}
	if len(domains) == 0 {
		return records
	}

	resolved := ctx.ResolveDomains(domains, provider, ipType)
	res := make([]*NodeRecord, 0, len(records))
	for _, r := range records {
		if r == nil {
			continue
		}
		origHost := strings.Trim(strings.TrimSpace(r.Server), "[]")
		if origHost == "" || net.ParseIP(origHost) != nil {
			res = append(res, r)
			continue
		}
		ip := strings.TrimSpace(resolved[strings.ToLower(origHost)])
		if ip == "" || net.ParseIP(ip) == nil {
			if !removeUnresolved {
				res = append(res, r)
			}
			continue
		}
		ir := ensureRecordIR(r)
		if ir == nil {
			res = append(res, r)
			continue
		}

		// Preserve TLS SNI & WS/HTTP Host header before substituting server with resolved IP.
		if ir.TLS != nil && ir.TLS.Enabled && (ir.TLS.SNI == nil || strings.TrimSpace(*ir.TLS.SNI) == "") {
			sni := origHost
			ir.TLS.SNI = &sni
		}
		if ir.Transport != nil && isHostHeaderTransport(ir.Transport.Type) {
			if strings.TrimSpace(anyToString(ir.Transport.Host)) == "" {
				ir.Transport.Host = origHost
			}
		}
		ir.Server = ip

		if len(ir.RawConfig) > 0 {
			switch ir.RawFormat {
			case "clash":
				ir.RawConfig["server"] = ip
				if ir.TLS != nil && ir.TLS.Enabled {
					if strings.TrimSpace(anyToString(ir.RawConfig["servername"])) == "" &&
						strings.TrimSpace(anyToString(ir.RawConfig["sni"])) == "" {
						if strings.EqualFold(ir.Protocol, "vless") || strings.EqualFold(ir.Protocol, "vmess") {
							ir.RawConfig["servername"] = origHost
						} else {
							ir.RawConfig["sni"] = origHost
						}
					}
				}
			case "singbox-outbound", "singbox-endpoint":
				ir.RawConfig["server"] = ip
				if tlsMap, ok := ir.RawConfig["tls"].(map[string]any); ok && tlsMap != nil {
					if tlsMap["enabled"] == true && strings.TrimSpace(anyToString(tlsMap["server_name"])) == "" {
						tlsMap["server_name"] = origHost
					}
				}
			}
		}

		cp := *r
		syncRecordURLFromIR(&cp, ir)
		res = append(res, &cp)
	}
	return res
}

// RunOperatorChainTraceIR runs operators on NodeIRs and returns a full before/after diff trace.
func RunOperatorChainTraceIR(irs []*NodeIR, operators []OperatorRule, ctx *OperatorContext) OperatorTraceResult {
	trace := OperatorTraceResult{
		Steps:   make([]OperatorTraceStepSummary, 0, len(operators)),
		Kept:    make([]OperatorTraceKeptItem, 0),
		Removed: make([]OperatorTraceRemovedItem, 0),
	}
	if len(irs) == 0 {
		return trace
	}
	effCtx := prepareOperatorContext(ctx)
	records := NodeIRsToRecords(irs, false, false)
	trace.BeforeCount = len(records)

	initial := make([]recordSnapshot, len(records))
	for i, rec := range records {
		rec.TraceID = i
		initial[i] = snapshotRecord(rec)
	}

	if len(effCtx.NodeMetadataByURL) > 0 {
		applyNodeMetadataByURL(records, effCtx.NodeMetadataByURL)
	}

	for stepIdx, op := range operators {
		enabled := op.Enabled == nil || *op.Enabled
		summary := OperatorTraceStepSummary{
			StepIndex:   stepIdx,
			Type:        op.Type,
			Enabled:     enabled,
			BeforeCount: len(records),
			AfterCount:  len(records),
		}
		if !enabled {
			trace.Steps = append(trace.Steps, summary)
			continue
		}

		beforeSnaps := make(map[int]recordSnapshot, len(records))
		for _, r := range records {
			beforeSnaps[r.TraceID] = snapshotRecord(r)
		}

		next := applySingleOperator(records, op, effCtx)
		afterSet := make(map[int]struct{}, len(next))
		renamedStep := 0
		modifiedStep := 0
		for _, r := range next {
			afterSet[r.TraceID] = struct{}{}
			if bs, ok := beforeSnaps[r.TraceID]; ok {
				as := snapshotRecord(r)
				if bs.name != as.name {
					renamedStep++
				}
				if len(diffRecordSnapshots(bs, as)) > 0 {
					modifiedStep++
				}
			}
		}

		removedStep := 0
		reason := "filtered"
		switch op.Type {
		case "dedup":
			reason = "deduped"
		case "resolve-domain":
			reason = "unresolved"
		}
		for _, r := range records {
			if _, alive := afterSet[r.TraceID]; alive {
				continue
			}
			removedStep++
			initSnap := initial[r.TraceID]
			trace.Removed = append(trace.Removed, OperatorTraceRemovedItem{
				OriginalIndex: r.TraceID,
				OriginalName:  initSnap.name,
				Protocol:      initSnap.protocol,
				Server:        initSnap.server,
				Port:          initSnap.port,
				Region:        initSnap.region,
				StepIndex:     stepIdx,
				StepType:      op.Type,
				Reason:        reason,
			})
			if reason == "deduped" {
				trace.DedupedCount++
			}
		}

		summary.AfterCount = len(next)
		summary.RemovedCount = removedStep
		summary.RenamedCount = renamedStep
		summary.ModifiedCount = modifiedStep
		trace.Steps = append(trace.Steps, summary)
		records = next
	}

	trace.AfterCount = len(records)
	trace.RemovedCount = len(trace.Removed)
	trace.Kept = make([]OperatorTraceKeptItem, 0, len(records))
	for finalIdx, r := range records {
		initSnap := initial[r.TraceID]
		finalSnap := snapshotRecord(r)
		changed := diffRecordSnapshots(initSnap, finalSnap)
		renamed := initSnap.name != finalSnap.name
		propChanged := len(changed) > 0
		if renamed {
			trace.RenamedCount++
		}
		if propChanged {
			trace.ModifiedCount++
		}
		trace.Kept = append(trace.Kept, OperatorTraceKeptItem{
			OriginalIndex:   r.TraceID,
			FinalIndex:      finalIdx,
			OriginalName:    initSnap.name,
			FinalName:       finalSnap.name,
			Protocol:        finalSnap.protocol,
			OriginalServer:  initSnap.server,
			FinalServer:     finalSnap.server,
			Port:            finalSnap.port,
			Region:          finalSnap.region,
			Renamed:         renamed,
			PropertyChanged: propChanged,
			ChangedProps:    changed,
		})
	}
	return trace
}
