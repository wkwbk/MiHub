package agent

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/agent/dnsprovider"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/logging"
)

func maskSecretToken(token string) string {
	trimmed := strings.TrimSpace(token)
	runes := []rune(trimmed)
	if len(runes) > 4 && len(runes) <= 8 {
		return "••••" + string(runes[len(runes)-2:])
	}
	return httpx.MaskSecret(trimmed, 3, 4, "••••")
}

func normalizeDNSProviderType(raw string) (string, error) {
	pType := strings.ToLower(strings.TrimSpace(raw))
	if pType == "" {
		return dnsProviderTypeCloudflare, nil
	}
	switch pType {
	case dnsProviderTypeCloudflare, dnsProviderTypeAliyun, dnsProviderTypeDNSPod:
		return pType, nil
	default:
		return "", fmt.Errorf("不支持的 DNS 凭据类型: %s", raw)
	}
}

func dnsProviderHasCredentials(rec *dnsProviderRecord) bool {
	if rec == nil {
		return false
	}
	pType, err := normalizeDNSProviderType(rec.Type)
	if err != nil {
		return false
	}
	switch pType {
	case dnsProviderTypeAliyun:
		return strings.TrimSpace(rec.Config.AccessKeyID) != "" && strings.TrimSpace(rec.Config.AccessKeySecret) != ""
	case dnsProviderTypeDNSPod, dnsProviderTypeCloudflare:
		return strings.TrimSpace(rec.Config.APIToken) != ""
	default:
		return false
	}
}

func dnsProviderToInfo(rec *dnsProviderRecord) protocol.DNSProviderInfo {
	pType := strings.ToLower(strings.TrimSpace(rec.Type))
	if pType == "" {
		pType = dnsProviderTypeCloudflare
	}
	tok := strings.TrimSpace(rec.Config.APIToken)
	akID := strings.TrimSpace(rec.Config.AccessKeyID)
	hasTok := dnsProviderHasCredentials(rec)
	tokHint := maskSecretToken(tok)
	if pType == dnsProviderTypeAliyun {
		tokHint = maskSecretToken(rec.Config.AccessKeySecret)
	}
	return protocol.DNSProviderInfo{
		ID:            rec.ID,
		Name:          rec.Name,
		Type:          pType,
		IsDefault:     rec.IsDefault,
		HasToken:      hasTok,
		TokenHint:     tokHint,
		AccessKeyHint: maskSecretToken(akID),
		CreatedAt:     rec.CreatedAt,
		UpdatedAt:     rec.UpdatedAt,
	}
}

func generateDNSProviderID(pType string) string {
	prefix := "cf-"
	switch strings.ToLower(strings.TrimSpace(pType)) {
	case dnsProviderTypeAliyun:
		prefix = "ali-"
	case dnsProviderTypeDNSPod:
		prefix = "dp-"
	}
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return prefix + hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("%s%x", prefix, time.Now().UnixNano())
}

func sortedDNSProviderRecords(providers map[string]*dnsProviderRecord) []*dnsProviderRecord {
	list := make([]*dnsProviderRecord, 0, len(providers))
	for _, rec := range providers {
		if rec != nil {
			list = append(list, rec)
		}
	}
	slices.SortFunc(list, func(a, b *dnsProviderRecord) int {
		if c := cmp.Compare(a.CreatedAt, b.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return list
}

func (s *MasterServer) ensureDefaultDNSProviderLocked() bool {
	changed := false
	if len(s.state.DNSProviders) == 0 {
		return changed
	}

	recs := sortedDNSProviderRecords(s.state.DNSProviders)
	if len(recs) == 0 {
		return changed
	}

	defaultIdx := -1
	for i, rec := range recs {
		if rec.IsDefault && dnsProviderHasCredentials(rec) {
			defaultIdx = i
			break
		}
	}
	if defaultIdx < 0 {
		for i, rec := range recs {
			if dnsProviderHasCredentials(rec) {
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
		slices.SortFunc(out, func(a, b protocol.DNSProviderInfo) int {
			if a.IsDefault != b.IsDefault {
				if a.IsDefault {
					return -1
				}
				return 1
			}
			if c := cmp.Compare(a.CreatedAt, b.CreatedAt); c != 0 {
				return c
			}
			return cmp.Compare(a.Name, b.Name)
		})
		return out
	}

	return []protocol.DNSProviderInfo{}
}

func (s *MasterServer) snapshotDNSProviderNamesLocked() map[string]string {
	names := make(map[string]string, len(s.state.DNSProviders))
	for id, rec := range s.state.DNSProviders {
		if rec != nil {
			names[id] = rec.Name
		}
	}
	return names
}

func (s *MasterServer) newDNSProviderClient(rec *dnsProviderRecord) (dnsprovider.Client, error) {
	if rec == nil {
		return nil, fmt.Errorf("DNS 凭据为空")
	}
	pType, err := normalizeDNSProviderType(rec.Type)
	if err != nil {
		return nil, err
	}
	switch pType {
	case dnsProviderTypeCloudflare:
		tok := strings.TrimSpace(rec.Config.APIToken)
		if tok == "" {
			return nil, fmt.Errorf("凭据「%s」未配置有效 Token", rec.Name)
		}
		return dnsprovider.NewCloudflareAdapter(s.newCloudflareClient(tok)), nil
	case dnsProviderTypeAliyun:
		akID := strings.TrimSpace(rec.Config.AccessKeyID)
		akSec := strings.TrimSpace(rec.Config.AccessKeySecret)
		if akID == "" || akSec == "" {
			return nil, fmt.Errorf("凭据「%s」未配置有效的 Aliyun AccessKey ID / Secret", rec.Name)
		}
		c := dnsprovider.NewAliyunClient(akID, akSec)
		if strings.TrimSpace(s.aliyunDNSBaseURL) != "" {
			c.BaseURL = strings.TrimSpace(s.aliyunDNSBaseURL)
		}
		return c, nil
	case dnsProviderTypeDNSPod:
		tok := strings.TrimSpace(rec.Config.APIToken)
		if tok == "" || !strings.Contains(tok, ",") {
			return nil, fmt.Errorf("凭据「%s」DNSPod LoginToken 格式应为 ID,Token", rec.Name)
		}
		c := dnsprovider.NewDNSPodClient(tok)
		if strings.TrimSpace(s.dnspodBaseURL) != "" {
			c.BaseURL = strings.TrimSpace(s.dnspodBaseURL)
		}
		return c, nil
	default:
		return nil, fmt.Errorf("不支持的 DNS 凭据类型: %s", pType)
	}
}

func (s *MasterServer) hasAnyDNSProviderLocked() bool {
	for _, rec := range s.state.DNSProviders {
		if dnsProviderHasCredentials(rec) {
			return true
		}
	}
	return false
}

func (s *MasterServer) resolveDNSProviderClientLocked(providerID string, fallbackToDefault bool) (string, string, string, dnsprovider.Client, int, error) {
	pid := strings.TrimSpace(providerID)
	if pid != "" {
		if s.state.DNSProviders != nil {
			if rec := s.state.DNSProviders[pid]; rec != nil {
				client, err := s.newDNSProviderClient(rec)
				if err != nil {
					return "", "", "", nil, http.StatusBadRequest, err
				}
				return rec.ID, rec.Name, client.ProviderType(), client, http.StatusOK, nil
			}
		}
		if !fallbackToDefault {
			return "", "", "", nil, http.StatusNotFound, fmt.Errorf("指定的 DNS 凭据不存在")
		}
	}

	if len(s.state.DNSProviders) > 0 {
		recs := sortedDNSProviderRecords(s.state.DNSProviders)
		for _, rec := range recs {
			if rec.IsDefault && dnsProviderHasCredentials(rec) {
				if client, err := s.newDNSProviderClient(rec); err == nil {
					return rec.ID, rec.Name, client.ProviderType(), client, http.StatusOK, nil
				}
			}
		}
		for _, rec := range recs {
			if dnsProviderHasCredentials(rec) {
				if client, err := s.newDNSProviderClient(rec); err == nil {
					return rec.ID, rec.Name, client.ProviderType(), client, http.StatusOK, nil
				}
			}
		}
	}

	return "", "", "", nil, http.StatusBadRequest, fmt.Errorf("请先配置 DNS API 凭据")
}

func (s *MasterServer) resolveCloudflareTokenLocked(providerID string, fallbackToDefault bool) (string, string, string, int, error) {
	pid := strings.TrimSpace(providerID)
	if pid != "" {
		if s.state.DNSProviders != nil {
			if rec := s.state.DNSProviders[pid]; rec != nil {
				if rec.Type != "" && rec.Type != dnsProviderTypeCloudflare {
					return "", "", "", http.StatusBadRequest, fmt.Errorf("BIND 导入/导出仅支持 Cloudflare DNS 凭据")
				}
				tok := strings.TrimSpace(rec.Config.APIToken)
				if tok == "" {
					return "", "", "", http.StatusBadRequest, fmt.Errorf("凭据「%s」未配置有效 Token", rec.Name)
				}
				return rec.ID, rec.Name, tok, http.StatusOK, nil
			}
		}
		if !fallbackToDefault {
			return "", "", "", http.StatusNotFound, fmt.Errorf("指定的 Cloudflare 凭据不存在")
		}
	}

	if len(s.state.DNSProviders) > 0 {
		recs := sortedDNSProviderRecords(s.state.DNSProviders)
		for _, rec := range recs {
			if rec.IsDefault && dnsProviderHasCredentials(rec) {
				if rec.Type != "" && rec.Type != dnsProviderTypeCloudflare {
					return "", "", "", http.StatusBadRequest, fmt.Errorf("当前默认 DNS 凭据不支持 BIND 导入/导出，请切换至 Cloudflare 凭据")
				}
				if tok := strings.TrimSpace(rec.Config.APIToken); tok != "" {
					return rec.ID, rec.Name, tok, http.StatusOK, nil
				}
			}
		}
		for _, rec := range recs {
			if rec.Type == "" || rec.Type == dnsProviderTypeCloudflare {
				if tok := strings.TrimSpace(rec.Config.APIToken); tok != "" {
					return rec.ID, rec.Name, tok, http.StatusOK, nil
				}
			}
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
			Name            string `json:"name"`
			Type            string `json:"type,omitempty"`
			APIToken        string `json:"apiToken,omitempty"`
			AccessKeyID     string `json:"accessKeyId,omitempty"`
			AccessKeySecret string `json:"accessKeySecret,omitempty"`
			IsDefault       bool   `json:"isDefault,omitempty"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		pType, err := normalizeDNSProviderType(req.Type)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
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

		cfg := dnsProviderConfig{
			APIToken:        strings.TrimSpace(req.APIToken),
			AccessKeyID:     strings.TrimSpace(req.AccessKeyID),
			AccessKeySecret: strings.TrimSpace(req.AccessKeySecret),
		}
		tempRec := &dnsProviderRecord{
			Name:   name,
			Type:   pType,
			Config: cfg,
		}
		client, err := s.newDNSProviderClient(tempRec)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		verifyStatus, err := client.Verify(ctx)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%s 凭据校验失败: %v", strings.ToUpper(pType), err))
			return
		}

		nowStr := time.Now().UTC().Format(time.RFC3339)
		s.mu.Lock()
		id := generateDNSProviderID(pType)
		for s.state.DNSProviders[id] != nil {
			id = generateDNSProviderID(pType)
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
			Type:      pType,
			Config:    cfg,
			IsDefault: makeDefault,
			CreatedAt: nowStr,
			UpdatedAt: nowStr,
		}
		s.state.DNSProviders[id] = rec
		s.ensureDefaultDNSProviderLocked()
		info := dnsProviderToInfo(rec)
		s.markDirtyTablesLocked(tableDNSProviders)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		logging.L(r.Context(), "dns").InfoContext(r.Context(), "dns provider saved", "op", "dns.provider_save", "provider_type", pType, "provider", name, "provider_id", id, "is_default", info.IsDefault)
		writeJSON(w, http.StatusCreated, map[string]any{
			"success":  true,
			"provider": info,
			"verified": true,
			"status":   verifyStatus,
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
		Name            string `json:"name,omitempty"`
		APIToken        string `json:"apiToken,omitempty"`
		AccessKeyID     string `json:"accessKeyId,omitempty"`
		AccessKeySecret string `json:"accessKeySecret,omitempty"`
		IsDefault       *bool  `json:"isDefault,omitempty"`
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
	akID := strings.TrimSpace(req.AccessKeyID)
	akSecret := strings.TrimSpace(req.AccessKeySecret)

	s.mu.RLock()
	var existingCopy *dnsProviderRecord
	if rec := s.state.DNSProviders[id]; rec != nil {
		cp := *rec
		existingCopy = &cp
	}
	s.mu.RUnlock()
	if existingCopy == nil {
		writeError(w, http.StatusNotFound, "指定的 DNS 凭据不存在")
		return
	}

	if token != "" || akID != "" || akSecret != "" {
		if token != "" {
			existingCopy.Config.APIToken = token
		}
		if akID != "" {
			existingCopy.Config.AccessKeyID = akID
		}
		if akSecret != "" {
			existingCopy.Config.AccessKeySecret = akSecret
		}
		client, err := s.newDNSProviderClient(existingCopy)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if _, err := client.Verify(ctx); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("凭据校验失败: %v", err))
			return
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	s.mu.Lock()
	rec := s.state.DNSProviders[id]
	if rec == nil {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "指定的 DNS 凭据不存在")
		return
	}
	if name != "" {
		rec.Name = name
	}
	if token != "" {
		rec.Config.APIToken = token
	}
	if akID != "" {
		rec.Config.AccessKeyID = akID
	}
	if akSecret != "" {
		rec.Config.AccessKeySecret = akSecret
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
	s.markDirtyTablesLocked(tableDNSProviders)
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
	if s.state.DNSProviders[id] == nil {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "指定的 DNS 凭据不存在")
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
	detachedDdnsWorkers := 0
	for wid, wk := range s.state.Workers {
		if wk != nil && wk.DDNS != nil && wk.DDNS.ProviderID == id {
			wk.DDNS.Enabled = false
			wk.DDNS.ProviderID = ""
			wk.DDNS.ZoneID = ""
			wk.DDNS.LastError = "绑定的 DNS 凭据已删除，请重新配置 DDNS"
			detachedDdnsWorkers++
			if s.dirtyWorkers != nil {
				s.dirtyWorkers[wid] = true
			}
		}
	}
	s.ensureDefaultDNSProviderLocked()
	dirtyMask := tableDNSProviders | tableManagedCerts
	if detachedDdnsWorkers > 0 {
		dirtyMask |= tableWorkers
	}
	s.markDirtyTablesLocked(dirtyMask)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	if detachedDdnsWorkers > 0 {
		s.publishPanelEvent(panelTopicWorkers)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":             true,
		"id":                  id,
		"detachedCerts":       detachedCerts,
		"detachedDdnsWorkers": detachedDdnsWorkers,
	})
}

func (s *MasterServer) handleDNSProviderTest(w http.ResponseWriter, r *http.Request, id string) {
	s.mu.RLock()
	_, name, pType, client, statusCode, err := s.resolveDNSProviderClientLocked(id, false)
	s.mu.RUnlock()
	if err != nil {
		writeError(w, statusCode, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	verifyStatus, err := client.Verify(ctx)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%s 凭据校验失败: %v", strings.ToUpper(pType), err))
		return
	}
	zones, err := client.ListZones(ctx)
	if err != nil {
		writeInternalError(w, r, http.StatusBadGateway, "dns", "dns.test_zones", err, "DNS Zone 查询失败", "provider", name)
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
		"type":      pType,
		"status":    verifyStatus,
		"zoneCount": len(zones),
		"zones":     zoneNames,
	})
}
