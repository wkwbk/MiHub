package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func maskSecretToken(token string) string {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	n := len(runes)
	if n <= 4 {
		return "••••"
	}
	if n <= 8 {
		return "••••" + string(runes[n-2:])
	}
	return string(runes[:3]) + "••••" + string(runes[n-4:])
}

func dnsProviderToInfo(rec *dnsProviderRecord) protocol.DNSProviderInfo {
	pType := strings.TrimSpace(rec.Type)
	if pType == "" {
		pType = dnsProviderTypeCloudflare
	}
	tok := strings.TrimSpace(rec.Config.APIToken)
	return protocol.DNSProviderInfo{
		ID:        rec.ID,
		Name:      rec.Name,
		Type:      pType,
		IsDefault: rec.IsDefault,
		HasToken:  tok != "",
		TokenHint: maskSecretToken(tok),
		CreatedAt: rec.CreatedAt,
		UpdatedAt: rec.UpdatedAt,
	}
}

func generateDNSProviderID() string {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return "cf-" + hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("cf-%x", time.Now().UnixNano())
}

func sortedDNSProviderRecords(providers map[string]*dnsProviderRecord) []*dnsProviderRecord {
	list := make([]*dnsProviderRecord, 0, len(providers))
	for _, rec := range providers {
		if rec != nil {
			list = append(list, rec)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
	return list
}

func (s *MasterServer) ensureDefaultDNSProviderLocked() bool {
	changed := false
	if len(s.state.DNSProviders) == 0 {
		if s.state.Cloudflare != nil {
			s.state.Cloudflare = nil
			changed = true
		}
		return changed
	}

	recs := sortedDNSProviderRecords(s.state.DNSProviders)
	if len(recs) == 0 {
		if s.state.Cloudflare != nil {
			s.state.Cloudflare = nil
			changed = true
		}
		return changed
	}

	defaultIdx := -1
	for i, rec := range recs {
		if rec.IsDefault && strings.TrimSpace(rec.Config.APIToken) != "" {
			defaultIdx = i
			break
		}
	}
	if defaultIdx < 0 {
		for i, rec := range recs {
			if strings.TrimSpace(rec.Config.APIToken) != "" {
				defaultIdx = i
				break
			}
		}
	}
	if defaultIdx < 0 {
		defaultIdx = 0
	}

	for i, rec := range recs {
		wantDefault := i == defaultIdx
		if rec.IsDefault != wantDefault {
			rec.IsDefault = wantDefault
			changed = true
		}
	}

	defaultTok := strings.TrimSpace(recs[defaultIdx].Config.APIToken)
	if defaultTok == "" {
		if s.state.Cloudflare != nil {
			s.state.Cloudflare = nil
			changed = true
		}
	} else if s.state.Cloudflare == nil || strings.TrimSpace(s.state.Cloudflare.APIToken) != defaultTok {
		s.state.Cloudflare = &cloudflareState{APIToken: defaultTok}
		changed = true
	}
	return changed
}

func (s *MasterServer) migrateLegacyCloudflareProviderLocked() bool {
	if s.state.DNSProviders == nil {
		s.state.DNSProviders = make(map[string]*dnsProviderRecord)
	}
	changed := false
	if len(s.state.DNSProviders) == 0 && s.state.Cloudflare != nil {
		legacyTok := strings.TrimSpace(s.state.Cloudflare.APIToken)
		if legacyTok != "" {
			nowStr := time.Now().UTC().Format(time.RFC3339)
			s.state.DNSProviders[legacyCloudflareProviderID] = &dnsProviderRecord{
				ID:        legacyCloudflareProviderID,
				Name:      "Cloudflare",
				Type:      dnsProviderTypeCloudflare,
				Config:    dnsProviderConfig{APIToken: legacyTok},
				IsDefault: true,
				CreatedAt: nowStr,
				UpdatedAt: nowStr,
			}
			changed = true
		}
	}
	if s.ensureDefaultDNSProviderLocked() {
		changed = true
	}
	return changed
}

func (s *MasterServer) listDNSProvidersLocked() []protocol.DNSProviderInfo {
	if len(s.state.DNSProviders) > 0 {
		out := make([]protocol.DNSProviderInfo, 0, len(s.state.DNSProviders))
		for _, rec := range s.state.DNSProviders {
			if rec == nil {
				continue
			}
			out = append(out, dnsProviderToInfo(rec))
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].IsDefault != out[j].IsDefault {
				return out[i].IsDefault
			}
			if out[i].CreatedAt != out[j].CreatedAt {
				return out[i].CreatedAt < out[j].CreatedAt
			}
			return out[i].Name < out[j].Name
		})
		return out
	}

	if s.state.Cloudflare != nil {
		if tok := strings.TrimSpace(s.state.Cloudflare.APIToken); tok != "" {
			return []protocol.DNSProviderInfo{
				{
					ID:        legacyCloudflareProviderID,
					Name:      "Cloudflare",
					Type:      dnsProviderTypeCloudflare,
					IsDefault: true,
					HasToken:  true,
					TokenHint: maskSecretToken(tok),
				},
			}
		}
	}
	return []protocol.DNSProviderInfo{}
}

func (s *MasterServer) snapshotDNSProviderNamesLocked() map[string]string {
	names := make(map[string]string, len(s.state.DNSProviders)+1)
	for id, rec := range s.state.DNSProviders {
		if rec != nil {
			names[id] = rec.Name
		}
	}
	if len(names) == 0 && s.state.Cloudflare != nil && strings.TrimSpace(s.state.Cloudflare.APIToken) != "" {
		names[legacyCloudflareProviderID] = "Cloudflare"
	}
	return names
}

func (s *MasterServer) resolveCloudflareTokenLocked(providerID string, fallbackToDefault bool) (string, string, string, int, error) {
	pid := strings.TrimSpace(providerID)
	if pid != "" {
		if s.state.DNSProviders != nil {
			if rec := s.state.DNSProviders[pid]; rec != nil {
				if rec.Type != "" && rec.Type != dnsProviderTypeCloudflare {
					return "", "", "", http.StatusBadRequest, fmt.Errorf("不支持的 DNS 凭据类型: %s", rec.Type)
				}
				tok := strings.TrimSpace(rec.Config.APIToken)
				if tok == "" {
					return "", "", "", http.StatusBadRequest, fmt.Errorf("凭据「%s」未配置有效 Token", rec.Name)
				}
				return rec.ID, rec.Name, tok, http.StatusOK, nil
			}
		}
		if pid == legacyCloudflareProviderID && len(s.state.DNSProviders) == 0 && s.state.Cloudflare != nil {
			if tok := strings.TrimSpace(s.state.Cloudflare.APIToken); tok != "" {
				return legacyCloudflareProviderID, "Cloudflare", tok, http.StatusOK, nil
			}
		}
		if !fallbackToDefault {
			return "", "", "", http.StatusNotFound, fmt.Errorf("指定的 Cloudflare 凭据不存在")
		}
	}

	if len(s.state.DNSProviders) > 0 {
		recs := sortedDNSProviderRecords(s.state.DNSProviders)
		for _, rec := range recs {
			if rec.IsDefault {
				if tok := strings.TrimSpace(rec.Config.APIToken); tok != "" {
					return rec.ID, rec.Name, tok, http.StatusOK, nil
				}
			}
		}
		for _, rec := range recs {
			if tok := strings.TrimSpace(rec.Config.APIToken); tok != "" {
				return rec.ID, rec.Name, tok, http.StatusOK, nil
			}
		}
	}

	if s.state.Cloudflare != nil {
		if tok := strings.TrimSpace(s.state.Cloudflare.APIToken); tok != "" {
			return legacyCloudflareProviderID, "Cloudflare", tok, http.StatusOK, nil
		}
	}

	return "", "", "", http.StatusBadRequest, fmt.Errorf("请先配置 Cloudflare API 凭据")
}

func (s *MasterServer) handleDNSProviders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		providers := s.listDNSProvidersLocked()
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"providers": providers,
		})

	case http.MethodPost:
		var req struct {
			Name      string `json:"name"`
			Type      string `json:"type,omitempty"`
			APIToken  string `json:"apiToken"`
			IsDefault bool   `json:"isDefault,omitempty"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		pType := strings.ToLower(strings.TrimSpace(req.Type))
		if pType == "" {
			pType = dnsProviderTypeCloudflare
		}
		if pType != dnsProviderTypeCloudflare {
			writeError(w, http.StatusBadRequest, "当前仅支持 Cloudflare 凭据")
			return
		}

		name := strings.TrimSpace(req.Name)
		if name == "" {
			writeError(w, http.StatusBadRequest, "凭据名称不能为空")
			return
		}
		if utf8.RuneCountInString(name) > 64 {
			writeError(w, http.StatusBadRequest, "凭据名称不能超过 64 个字符")
			return
		}

		token := strings.TrimSpace(req.APIToken)
		if token == "" {
			writeError(w, http.StatusBadRequest, "Cloudflare API Token 不能为空")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		verifyRes, err := s.newCloudflareClient(token).VerifyToken(ctx)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("Cloudflare Token 校验失败: %v", err))
			return
		}

		nowStr := time.Now().UTC().Format(time.RFC3339)
		s.mu.Lock()
		s.migrateLegacyCloudflareProviderLocked()
		id := generateDNSProviderID()
		for s.state.DNSProviders[id] != nil {
			id = generateDNSProviderID()
		}
		makeDefault := req.IsDefault || len(s.state.DNSProviders) == 0
		if makeDefault {
			for _, existing := range s.state.DNSProviders {
				if existing != nil {
					existing.IsDefault = false
				}
			}
		}
		rec := &dnsProviderRecord{
			ID:        id,
			Name:      name,
			Type:      dnsProviderTypeCloudflare,
			Config:    dnsProviderConfig{APIToken: token},
			IsDefault: makeDefault,
			CreatedAt: nowStr,
			UpdatedAt: nowStr,
		}
		s.state.DNSProviders[id] = rec
		s.ensureDefaultDNSProviderLocked()
		info := dnsProviderToInfo(rec)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		log.Printf("[master] Cloudflare DNS provider %q (%s) verified and saved (default=%v)", name, id, info.IsDefault)
		writeJSON(w, http.StatusCreated, map[string]any{
			"success":  true,
			"provider": info,
			"verified": true,
			"status":   verifyRes.Status,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleDNSProviderSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/dns-providers/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "unknown dns provider endpoint")
		return
	}
	id, err := url.PathUnescape(parts[0])
	if err != nil || strings.TrimSpace(id) == "" {
		writeError(w, http.StatusBadRequest, "invalid dns provider id")
		return
	}
	id = strings.TrimSpace(id)

	if len(parts) == 2 && parts[1] == "test" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.handleDNSProviderTest(w, r, id)
		return
	}
	if len(parts) != 1 {
		writeError(w, http.StatusNotFound, "unknown dns provider action")
		return
	}

	switch r.Method {
	case http.MethodPut:
		s.handleDNSProviderUpdate(w, r, id)
	case http.MethodDelete:
		s.handleDNSProviderDelete(w, r, id)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleDNSProviderUpdate(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		Name      string `json:"name,omitempty"`
		APIToken  string `json:"apiToken,omitempty"`
		IsDefault *bool  `json:"isDefault,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	name := strings.TrimSpace(req.Name)
	if name != "" && utf8.RuneCountInString(name) > 64 {
		writeError(w, http.StatusBadRequest, "凭据名称不能超过 64 个字符")
		return
	}
	token := strings.TrimSpace(req.APIToken)

	s.mu.RLock()
	exists := s.state.DNSProviders[id] != nil ||
		(id == legacyCloudflareProviderID && len(s.state.DNSProviders) == 0 && s.state.Cloudflare != nil && strings.TrimSpace(s.state.Cloudflare.APIToken) != "")
	s.mu.RUnlock()
	if !exists {
		writeError(w, http.StatusNotFound, "指定的 Cloudflare 凭据不存在")
		return
	}

	if token != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if _, err := s.newCloudflareClient(token).VerifyToken(ctx); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("Cloudflare Token 校验失败: %v", err))
			return
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	s.mu.Lock()
	s.migrateLegacyCloudflareProviderLocked()
	rec := s.state.DNSProviders[id]
	if rec == nil {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "指定的 Cloudflare 凭据不存在")
		return
	}
	if name != "" {
		rec.Name = name
	}
	if token != "" {
		rec.Config.APIToken = token
	}
	if req.IsDefault != nil {
		if *req.IsDefault {
			for _, other := range s.state.DNSProviders {
				if other != nil {
					other.IsDefault = other.ID == id
				}
			}
		} else {
			rec.IsDefault = false
		}
	}
	rec.UpdatedAt = nowStr
	s.ensureDefaultDNSProviderLocked()
	info := dnsProviderToInfo(rec)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"success":  true,
		"provider": info,
	})
}

func (s *MasterServer) handleDNSProviderDelete(w http.ResponseWriter, r *http.Request, id string) {
	s.mu.Lock()
	s.migrateLegacyCloudflareProviderLocked()
	if s.state.DNSProviders[id] == nil {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "指定的 Cloudflare 凭据不存在")
		return
	}
	delete(s.state.DNSProviders, id)
	detachedCerts := 0
	for _, cert := range s.state.ManagedCerts {
		if cert != nil && cert.DNSProviderID == id {
			cert.DNSProviderID = ""
			detachedCerts++
		}
	}
	s.ensureDefaultDNSProviderLocked()
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"id":            id,
		"detachedCerts": detachedCerts,
	})
}

func (s *MasterServer) handleDNSProviderTest(w http.ResponseWriter, r *http.Request, id string) {
	s.mu.RLock()
	_, name, token, statusCode, err := s.resolveCloudflareTokenLocked(id, false)
	s.mu.RUnlock()
	if err != nil {
		writeError(w, statusCode, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	client := s.newCloudflareClient(token)
	verifyRes, err := client.VerifyToken(ctx)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Cloudflare Token 校验失败: %v", err))
		return
	}
	zones, err := client.ListZones(ctx)
	if err != nil {
		writeInternalError(w, http.StatusBadGateway, "dns_providers.test_zones", err, "Cloudflare Zone 查询失败")
		return
	}
	zoneNames := make([]string, 0, min(len(zones), 10))
	for i := 0; i < len(zones) && i < 10; i++ {
		zoneNames = append(zoneNames, zones[i].Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":   true,
		"id":        id,
		"name":      name,
		"status":    verifyRes.Status,
		"zoneCount": len(zones),
		"zones":     zoneNames,
	})
}
