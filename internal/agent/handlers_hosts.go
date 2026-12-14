package agent

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/logging"
)

func expandHostAddresses(raw string) []string {
	replacer := strings.NewReplacer("\r\n", ",", "\n", ",", "\r", ",")
	parts := strings.Split(replacer.Replace(raw), ",")
	seen := make(map[string]bool)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		addr := strings.TrimSpace(p)
		if addr == "" || seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
	}
	return out
}

func cloneStreamSettings(src protocol.StreamSettings) protocol.StreamSettings {
	cp := src
	if src.WSSettings != nil {
		v := *src.WSSettings
		cp.WSSettings = &v
	}
	if src.GRPCSettings != nil {
		v := *src.GRPCSettings
		cp.GRPCSettings = &v
	}
	if src.XHTTPSettings != nil {
		v := *src.XHTTPSettings
		cp.XHTTPSettings = &v
	}
	if src.HTTPUpgradeSettings != nil {
		v := *src.HTTPUpgradeSettings
		cp.HTTPUpgradeSettings = &v
	}
	if src.TLSSettings != nil {
		v := *src.TLSSettings
		v.ALPN = append([]string(nil), src.TLSSettings.ALPN...)
		cp.TLSSettings = &v
	}
	if src.RealitySettings != nil {
		v := *src.RealitySettings
		v.ServerNames = append([]string(nil), src.RealitySettings.ServerNames...)
		v.ShortIds = append([]string(nil), src.RealitySettings.ShortIds...)
		cp.RealitySettings = &v
	}
	return cp
}

func formatHostOverrideRemark(baseRemark, inboundRemark string, idx, total int) string {
	base := strings.TrimSpace(baseRemark)
	if base == "" {
		base = strings.TrimSpace(inboundRemark)
	}
	if base == "" {
		base = "Host"
	}
	if total > 1 {
		return fmt.Sprintf("%s #%d", base, idx+1)
	}
	return base
}

func applyHostOverrideToInbound(
	ib protocol.InboundSpec,
	h protocol.HostOverrideSpec,
	addr string,
	idx int,
	total int,
) protocol.InboundSpec {
	cp := ib
	cp.StreamSettings = cloneStreamSettings(ib.StreamSettings)
	cp.ShareHost = addr
	if h.Port > 0 {
		cp.SharePort = h.Port
	}
	cp.Remark = formatHostOverrideRemark(h.Remark, ib.Remark, idx, total)

	sec := strings.ToLower(strings.TrimSpace(h.Security))
	if sec != "" && sec != "same" {
		cp.StreamSettings.Security = sec
	}
	effSec := strings.ToLower(strings.TrimSpace(cp.StreamSettings.Security))

	switch effSec {
	case "tls":
		if cp.StreamSettings.TLSSettings == nil {
			cp.StreamSettings.TLSSettings = &protocol.TLSSettings{}
		}
		if sni := strings.TrimSpace(h.SNI); sni != "" {
			cp.StreamSettings.TLSSettings.ServerName = sni
		}
		if len(h.ALPN) > 0 {
			cp.StreamSettings.TLSSettings.ALPN = append([]string(nil), h.ALPN...)
		}
		if h.AllowInsecure != nil {
			cp.StreamSettings.TLSSettings.AllowInsecure = *h.AllowInsecure
		}
		if fp := strings.TrimSpace(h.Fingerprint); fp != "" {
			cp.StreamSettings.TLSSettings.Fingerprint = fp
		}
	case "reality":
		if cp.StreamSettings.RealitySettings == nil {
			cp.StreamSettings.RealitySettings = &protocol.RealitySettings{}
		}
		if sni := strings.TrimSpace(h.SNI); sni != "" {
			cp.StreamSettings.RealitySettings.ServerNames = []string{sni}
		}
		if fp := strings.TrimSpace(h.Fingerprint); fp != "" {
			cp.StreamSettings.RealitySettings.Fingerprint = fp
		}
	}

	hostHdr := strings.TrimSpace(h.Host)
	pathVal := strings.TrimSpace(h.Path)
	switch strings.ToLower(strings.TrimSpace(cp.StreamSettings.Network)) {
	case "ws":
		if cp.StreamSettings.WSSettings == nil {
			cp.StreamSettings.WSSettings = &protocol.WSSettings{}
		}
		if hostHdr != "" {
			cp.StreamSettings.WSSettings.Host = hostHdr
		}
		if pathVal != "" {
			cp.StreamSettings.WSSettings.Path = pathVal
		}
	case "xhttp":
		if cp.StreamSettings.XHTTPSettings == nil {
			cp.StreamSettings.XHTTPSettings = &protocol.XHTTPSettings{}
		}
		if hostHdr != "" {
			cp.StreamSettings.XHTTPSettings.Host = hostHdr
		}
		if pathVal != "" {
			cp.StreamSettings.XHTTPSettings.Path = pathVal
		}
	case "httpupgrade":
		if cp.StreamSettings.HTTPUpgradeSettings == nil {
			cp.StreamSettings.HTTPUpgradeSettings = &protocol.HTTPUpgradeSettings{}
		}
		if hostHdr != "" {
			cp.StreamSettings.HTTPUpgradeSettings.Host = hostHdr
		}
		if pathVal != "" {
			cp.StreamSettings.HTTPUpgradeSettings.Path = pathVal
		}
	case "grpc":
		if pathVal != "" {
			if cp.StreamSettings.GRPCSettings == nil {
				cp.StreamSettings.GRPCSettings = &protocol.GRPCSettings{}
			}
			cp.StreamSettings.GRPCSettings.ServiceName = strings.TrimPrefix(pathVal, "/")
		}
	}

	return cp
}

func buildOverriddenClientShareLink(ib protocol.InboundSpec, client protocol.ClientSpec, publicHost string, h protocol.HostOverrideSpec, addr string, idx, total int) (string, string, int) {
	overriddenIb := applyHostOverrideToInbound(ib, h, addr, idx, total)
	overriddenClient := client
	remarkLabel := overriddenIb.Remark
	if strings.TrimSpace(client.Email) != "" && strings.TrimSpace(client.Email) != strings.TrimSpace(remarkLabel) {
		overriddenClient.Email = fmt.Sprintf("%s · %s", remarkLabel, strings.TrimSpace(client.Email))
	} else {
		overriddenClient.Email = remarkLabel
	}
	link := cores.BuildClientShareLink(overriddenIb, overriddenClient, publicHost)
	effPort := overriddenIb.SharePort
	if effPort <= 0 {
		effPort = overriddenIb.Port
	}
	return link, remarkLabel, effPort
}

func (s *MasterServer) matchingHostsForInboundLocked(inboundID string) []protocol.HostOverrideSpec {
	if inboundID == "" || len(s.state.Hosts) == 0 {
		return nil
	}
	out := make([]protocol.HostOverrideSpec, 0)
	for _, h := range s.state.Hosts {
		if h == nil || !h.Enabled {
			continue
		}
		if slices.Contains(h.InboundIDs, inboundID) {
			out = append(out, *h)
		}
	}
	slices.SortFunc(out, func(a, b protocol.HostOverrideSpec) int {
		if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
			return c
		}
		if c := cmp.Compare(a.CreatedAt, b.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

func (s *MasterServer) pruneInboundsFromHostsLocked(deletedIDs []string) {
	if len(deletedIDs) == 0 || len(s.state.Hosts) == 0 {
		return
	}
	delSet := make(map[string]bool, len(deletedIDs))
	for _, id := range deletedIDs {
		delSet[id] = true
	}
	for _, h := range s.state.Hosts {
		if h == nil || len(h.InboundIDs) == 0 {
			continue
		}
		filtered := make([]string, 0, len(h.InboundIDs))
		for _, id := range h.InboundIDs {
			if !delSet[id] {
				filtered = append(filtered, id)
			}
		}
		h.InboundIDs = filtered
	}
}

func (s *MasterServer) normalizeHostOverrideSpecLocked(
	req protocol.UpsertHostOverrideRequest,
	existing *protocol.HostOverrideSpec,
) (*protocol.HostOverrideSpec, error) {
	addrs := expandHostAddresses(req.Address)
	if len(addrs) == 0 {
		return nil, fmt.Errorf("请填写至少一个访问地址（域名 / 优选 IP）")
	}
	if req.Port < 0 || req.Port > 65535 {
		return nil, fmt.Errorf("port must be between 0 and 65535")
	}
	sec := strings.ToLower(strings.TrimSpace(req.Security))
	switch sec {
	case "", "same", "tls", "reality", "none":
	default:
		return nil, fmt.Errorf("unsupported security override %q (use same, tls, reality, none)", req.Security)
	}

	seenIb := make(map[string]bool)
	inboundIDs := make([]string, 0, len(req.InboundIDs))
	for _, rawID := range req.InboundIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || seenIb[id] {
			continue
		}
		if ib := s.state.Inbounds[id]; ib != nil && !isInternalRelayInbound(ib) {
			seenIb[id] = true
			inboundIDs = append(inboundIDs, id)
		}
	}

	var alpn []string
	for _, a := range req.ALPN {
		if t := strings.TrimSpace(a); t != "" {
			alpn = append(alpn, t)
		}
	}
	var tags []string
	tagSeen := make(map[string]bool)
	for _, t := range req.Tags {
		clean := strings.TrimSpace(t)
		if clean != "" && !tagSeen[clean] {
			tagSeen[clean] = true
			tags = append(tags, clean)
		}
	}

	remark := strings.TrimSpace(req.Remark)
	if remark == "" {
		remark = addrs[0]
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	var id, createdAt string
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	} else {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return nil, err
		}
		id = "host-" + rawID[:8]
		createdAt = nowStr
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}

	return &protocol.HostOverrideSpec{
		ID:            id,
		Remark:        remark,
		Enabled:       enabled,
		InboundIDs:    inboundIDs,
		Address:       strings.Join(addrs, "\n"),
		Port:          req.Port,
		Security:      sec,
		SNI:           strings.TrimSpace(req.SNI),
		Host:          strings.TrimSpace(req.Host),
		Path:          strings.TrimSpace(req.Path),
		ALPN:          alpn,
		Fingerprint:   strings.TrimSpace(req.Fingerprint),
		AllowInsecure: req.AllowInsecure,
		Tags:          tags,
		SortOrder:     req.SortOrder,
		CreatedAt:     createdAt,
		UpdatedAt:     nowStr,
	}, nil
}

func cloneHostOverrideSpec(h *protocol.HostOverrideSpec) protocol.HostOverrideSpec {
	cp := *h
	cp.InboundIDs = append([]string(nil), h.InboundIDs...)
	cp.ALPN = append([]string(nil), h.ALPN...)
	cp.Tags = append([]string(nil), h.Tags...)
	if h.AllowInsecure != nil {
		v := *h.AllowInsecure
		cp.AllowInsecure = &v
	}
	return cp
}

func (s *MasterServer) handleHosts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		list := make([]protocol.HostOverrideSpec, 0, len(s.state.Hosts))
		for _, h := range s.state.Hosts {
			if h != nil {
				list = append(list, cloneHostOverrideSpec(h))
			}
		}
		s.mu.RUnlock()
		slices.SortFunc(list, func(a, b protocol.HostOverrideSpec) int {
			if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
				return c
			}
			if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
		})
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "hosts": list})

	case http.MethodPost:
		var req protocol.UpsertHostOverrideRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		if s.state.Hosts == nil {
			s.state.Hosts = make(map[string]*protocol.HostOverrideSpec)
		}
		h, err := s.normalizeHostOverrideSpecLocked(req, nil)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		now := time.Now()
		s.state.Hosts[h.ID] = h
		affectedInbounds := s.materializedInboundsListLocked(now, h.InboundIDs)
		cp := cloneHostOverrideSpec(h)
		s.markDirtyTablesLocked(tableHosts)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "host override created", "op", "routing.host_create", "host_id", cp.ID, "remark", cp.Remark, "inbound_count", len(cp.InboundIDs))
		writeJSON(w, http.StatusCreated, map[string]any{
			"success":          true,
			"host":             cp,
			"affectedInbounds": affectedInbounds,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleHostSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/hosts/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusBadRequest, "missing host id")
		return
	}
	hostID := parts[0]

	if len(parts) == 2 && parts[1] == "toggle" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		_ = decodeOptionalJSON(r, &req)

		s.mu.Lock()
		h, exists := s.state.Hosts[hostID]
		if !exists || h == nil {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "host override not found")
			return
		}
		nextEnabled := !h.Enabled
		if req.Enabled != nil {
			nextEnabled = *req.Enabled
		}
		now := time.Now()
		h.Enabled = nextEnabled
		h.UpdatedAt = now.UTC().Format(time.RFC3339)
		affectedInbounds := s.materializedInboundsListLocked(now, h.InboundIDs)
		cp := cloneHostOverrideSpec(h)
		s.markDirtyTablesLocked(tableHosts)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"success":          true,
			"host":             cp,
			"affectedInbounds": affectedInbounds,
		})
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		h, exists := s.state.Hosts[hostID]
		if !exists || h == nil {
			s.mu.RUnlock()
			writeError(w, http.StatusNotFound, "host override not found")
			return
		}
		cp := cloneHostOverrideSpec(h)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "host": cp})

	case http.MethodPut:
		var req protocol.UpsertHostOverrideRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		s.mu.Lock()
		existing, exists := s.state.Hosts[hostID]
		if !exists || existing == nil {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "host override not found")
			return
		}
		oldInbounds := append([]string(nil), existing.InboundIDs...)
		updated, err := s.normalizeHostOverrideSpecLocked(req, existing)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		now := time.Now()
		s.state.Hosts[hostID] = updated
		affectedInbounds := s.materializedInboundsListLocked(now, oldInbounds, updated.InboundIDs)
		cp := cloneHostOverrideSpec(updated)
		s.markDirtyTablesLocked(tableHosts)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"success":          true,
			"host":             cp,
			"affectedInbounds": affectedInbounds,
		})

	case http.MethodDelete:
		s.mu.Lock()
		h, exists := s.state.Hosts[hostID]
		if !exists || h == nil {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "host override not found")
			return
		}
		hRemark := h.Remark
		oldInbounds := append([]string(nil), h.InboundIDs...)
		delete(s.state.Hosts, hostID)
		now := time.Now()
		affectedInbounds := s.materializedInboundsListLocked(now, oldInbounds)
		s.markDirtyTablesLocked(tableHosts)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "api").InfoContext(r.Context(), "host override deleted", "op", "routing.host_delete", "host_id", hostID, "remark", hRemark)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":          true,
			"deletedId":        hostID,
			"affectedInbounds": affectedInbounds,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
