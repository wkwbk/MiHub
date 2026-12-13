package agent

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cloudflare"
	"github.com/wkwbk/MiHub/internal/agent/dnsprovider"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func (s *MasterServer) getCloudflareTokenLocked() string {
	_, _, token, _, err := s.resolveCloudflareTokenLocked("", true)
	if err != nil {
		return ""
	}
	return token
}

func (s *MasterServer) newCloudflareClient(token string) *cloudflare.Client {
	c := cloudflare.NewClient(token)
	if strings.TrimSpace(s.cfBaseURL) != "" {
		c.BaseURL = strings.TrimSpace(s.cfBaseURL)
	}
	return c
}

func (s *MasterServer) requireDNSProviderClient(w http.ResponseWriter, r *http.Request) (dnsprovider.Client, context.Context, context.CancelFunc, bool) {
	providerID := strings.TrimSpace(r.URL.Query().Get("providerId"))
	s.mu.RLock()
	_, _, _, client, statusCode, err := s.resolveDNSProviderClientLocked(providerID, false)
	s.mu.RUnlock()
	if err != nil {
		writeError(w, statusCode, err.Error())
		return nil, nil, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	return client, ctx, cancel, true
}

func (s *MasterServer) requireCloudflareClient(w http.ResponseWriter, r *http.Request) (*cloudflare.Client, context.Context, context.CancelFunc, bool) {
	providerID := strings.TrimSpace(r.URL.Query().Get("providerId"))
	s.mu.RLock()
	_, _, token, statusCode, err := s.resolveCloudflareTokenLocked(providerID, false)
	s.mu.RUnlock()
	if err != nil {
		writeError(w, statusCode, err.Error())
		return nil, nil, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	return s.newCloudflareClient(token), ctx, cancel, true
}

func (s *MasterServer) handleCloudflareConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		hasToken := s.getCloudflareTokenLocked() != ""
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  true,
			"hasToken": hasToken,
		})

	case http.MethodPost:
		var req struct {
			Token string `json:"token"`
			Clear bool   `json:"clear"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		if req.Clear {
			s.mu.Lock()
			s.ensureDefaultDNSProviderLocked()
			var clearID string
			for _, rec := range sortedDNSProviderRecords(s.state.DNSProviders) {
				if rec != nil && rec.IsDefault && (rec.Type == "" || rec.Type == dnsProviderTypeCloudflare) {
					clearID = rec.ID
					break
				}
			}
			if clearID == "" {
				for _, rec := range sortedDNSProviderRecords(s.state.DNSProviders) {
					if rec != nil && (rec.Type == "" || rec.Type == dnsProviderTypeCloudflare) {
						clearID = rec.ID
						break
					}
				}
			}
			if clearID != "" {
				delete(s.state.DNSProviders, clearID)
			}
			s.ensureDefaultDNSProviderLocked()
			remainingToken := s.getCloudflareTokenLocked() != ""
			if !s.persistOrAbortLocked(w, r) {
				return
			}
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"success":  true,
				"hasToken": remainingToken,
				"verified": false,
			})
			return
		}

		token := strings.TrimSpace(req.Token)
		if token == "" {
			s.mu.RLock()
			token = s.getCloudflareTokenLocked()
			s.mu.RUnlock()
		}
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
		s.ensureDefaultDNSProviderLocked()
		var cfRec *dnsProviderRecord
		recs := sortedDNSProviderRecords(s.state.DNSProviders)
		for _, rec := range recs {
			if rec != nil && rec.IsDefault && (rec.Type == "" || rec.Type == dnsProviderTypeCloudflare) {
				cfRec = rec
				break
			}
		}
		if cfRec == nil {
			for _, rec := range recs {
				if rec != nil && (rec.Type == "" || rec.Type == dnsProviderTypeCloudflare) {
					cfRec = rec
					break
				}
			}
		}
		if cfRec != nil {
			cfRec.Type = dnsProviderTypeCloudflare
			cfRec.Config.APIToken = token
			cfRec.UpdatedAt = nowStr
		} else {
			isDefault := len(s.state.DNSProviders) == 0
			s.state.DNSProviders[legacyCloudflareProviderID] = &dnsProviderRecord{
				ID:        legacyCloudflareProviderID,
				Name:      "Cloudflare",
				Type:      dnsProviderTypeCloudflare,
				Config:    dnsProviderConfig{APIToken: token},
				IsDefault: isDefault,
				CreatedAt: nowStr,
				UpdatedAt: nowStr,
			}
		}
		s.ensureDefaultDNSProviderLocked()
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		log.Printf("[master] Cloudflare API Token verified and saved locally (status=%s)", verifyRes.Status)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":  true,
			"hasToken": true,
			"verified": true,
			"status":   verifyRes.Status,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleCloudflareZones(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	client, ctx, cancel, ok := s.requireDNSProviderClient(w, r)
	if !ok {
		return
	}
	defer cancel()

	zones, err := client.ListZones(ctx)
	if err != nil {
		writeInternalError(w, http.StatusBadGateway, "cloudflare.list_zones", err, "DNS API 请求失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"providerType": client.ProviderType(),
		"zones":        zones,
	})
}

type cloudflareBatchDNSRequest struct {
	Action string   `json:"action"`
	IDs    []string `json:"ids"`
	TTL    *int     `json:"ttl,omitempty"`
}

func (s *MasterServer) handleCloudflareDNSBatch(w http.ResponseWriter, r *http.Request, zoneID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	dnsClient, ctx, cancel, ok := s.requireDNSProviderClient(w, r)
	if !ok {
		return
	}
	defer cancel()

	var req cloudflareBatchDNSRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	action := strings.TrimSpace(req.Action)
	ids := make([]string, 0, len(req.IDs))
	seen := make(map[string]struct{}, len(req.IDs))
	for _, rawID := range req.IDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "ids cannot be empty")
		return
	}

	if cfAdapter, isCF := dnsClient.(*dnsprovider.CloudflareAdapter); isCF && cfAdapter.Raw != nil {
		var batchReq cloudflare.BatchDNSRecordsRequest
		switch action {
		case "delete":
			batchReq.Deletes = make([]cloudflare.BatchDeleteItem, 0, len(ids))
			for _, id := range ids {
				batchReq.Deletes = append(batchReq.Deletes, cloudflare.BatchDeleteItem{ID: id})
			}
		case "proxy_on", "proxy_off":
			proxied := action == "proxy_on"
			batchReq.Patches = make([]cloudflare.BatchPatchItem, 0, len(ids))
			for _, id := range ids {
				p := proxied
				batchReq.Patches = append(batchReq.Patches, cloudflare.BatchPatchItem{
					ID:      id,
					Proxied: &p,
				})
			}
		case "set_ttl":
			if req.TTL == nil || (*req.TTL != 1 && (*req.TTL < 60 || *req.TTL > 86400)) {
				writeError(w, http.StatusBadRequest, "ttl must be 1 (auto) or between 60 and 86400")
				return
			}
			ttlVal := *req.TTL
			batchReq.Patches = make([]cloudflare.BatchPatchItem, 0, len(ids))
			for _, id := range ids {
				t := ttlVal
				batchReq.Patches = append(batchReq.Patches, cloudflare.BatchPatchItem{
					ID:  id,
					TTL: &t,
				})
			}
		default:
			writeError(w, http.StatusBadRequest, "unsupported batch action")
			return
		}

		res, err := cfAdapter.Raw.BatchDNSRecords(ctx, zoneID, batchReq)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"action":    action,
			"processed": len(ids),
			"result":    res,
		})
		return
	}

	if action != "delete" {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%s DNS 服务商仅支持批量删除", dnsClient.ProviderType()))
		return
	}
	deleted := 0
	for _, id := range ids {
		if err := dnsClient.DeleteDNSRecord(ctx, zoneID, id); err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		deleted++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":   true,
		"action":    action,
		"processed": deleted,
	})
}

func (s *MasterServer) handleCloudflareDNSExport(w http.ResponseWriter, r *http.Request, zoneID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	client, ctx, cancel, ok := s.requireCloudflareClient(w, r)
	if !ok {
		return
	}
	defer cancel()

	content, err := client.ExportDNSRecords(ctx, zoneID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"content": content,
	})
}

type cloudflareImportDNSRequest struct {
	Content  string `json:"content"`
	Filename string `json:"filename,omitempty"`
	Proxied  bool   `json:"proxied"`
}

func (s *MasterServer) handleCloudflareDNSImport(w http.ResponseWriter, r *http.Request, zoneID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	client, ctx, cancel, ok := s.requireCloudflareClient(w, r)
	if !ok {
		return
	}
	defer cancel()

	var req cloudflareImportDNSRequest
	if !decodeJSONWithLimit(w, r, &req, maxAgentImportBodyBytes) {
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		writeError(w, http.StatusBadRequest, "BIND zone content cannot be empty")
		return
	}

	res, err := client.ImportDNSRecords(ctx, zoneID, req.Filename, req.Content, req.Proxied)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":            true,
		"recsAdded":          res.RecsAdded,
		"totalRecordsParsed": res.TotalRecordsParsed,
	})
}

func (s *MasterServer) handleCloudflareZoneSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Path
	if strings.HasPrefix(rel, "/api/v1/dns/zones/") {
		rel = strings.TrimPrefix(rel, "/api/v1/dns/zones/")
	} else {
		rel = strings.TrimPrefix(rel, "/api/v1/cloudflare/zones/")
	}
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] != "dns" {
		writeError(w, http.StatusNotFound, "unknown cloudflare zone resource")
		return
	}
	if len(parts) > 3 {
		writeError(w, http.StatusNotFound, "unknown cloudflare zone resource")
		return
	}
	zoneID := parts[0]
	if len(parts) == 3 {
		switch parts[2] {
		case "batch":
			s.handleCloudflareDNSBatch(w, r, zoneID)
			return
		case "export":
			s.handleCloudflareDNSExport(w, r, zoneID)
			return
		case "import":
			s.handleCloudflareDNSImport(w, r, zoneID)
			return
		case "upsert":
			s.handleCloudflareDNSUpsert(w, r, zoneID)
			return
		}
	}
	recordID := ""
	if len(parts) >= 3 {
		recordID = parts[2]
	}

	client, ctx, cancel, ok := s.requireDNSProviderClient(w, r)
	if !ok {
		return
	}
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		if recordID != "" {
			writeError(w, http.StatusNotFound, "unknown dns endpoint")
			return
		}
		records, err := client.ListDNSRecords(ctx, zoneID)
		if err != nil {
			writeInternalError(w, http.StatusBadGateway, "cloudflare.list_dns_records", err, "DNS API 请求失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success":      true,
			"providerType": client.ProviderType(),
			"records":      records,
		})

	case http.MethodPost:
		if recordID != "" {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req cloudflare.DNSRecord
		if !decodeJSON(w, r, &req) {
			return
		}
		created, err := client.CreateDNSRecord(ctx, zoneID, req)
		if err != nil {
			writeInternalError(w, http.StatusBadGateway, "cloudflare.create_dns_record", err, "DNS API 请求失败")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"success": true,
			"record":  created,
		})

	case http.MethodPut:
		if recordID == "" {
			writeError(w, http.StatusBadRequest, "missing dns record id")
			return
		}
		var req cloudflare.DNSRecord
		if !decodeJSON(w, r, &req) {
			return
		}
		updated, err := client.UpdateDNSRecord(ctx, zoneID, recordID, req)
		if err != nil {
			writeInternalError(w, http.StatusBadGateway, "cloudflare.update_dns_record", err, "DNS API 请求失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"record":  updated,
		})

	case http.MethodDelete:
		if recordID == "" {
			writeError(w, http.StatusBadRequest, "missing dns record id")
			return
		}
		if err := client.DeleteDNSRecord(ctx, zoneID, recordID); err != nil {
			writeInternalError(w, http.StatusBadGateway, "cloudflare.delete_dns_record", err, "DNS API 请求失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"id":      recordID,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func boolPtr(v bool) *bool {
	return &v
}

func (s *MasterServer) handleCloudflareDNSUpsert(w http.ResponseWriter, r *http.Request, zoneID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Type                 string  `json:"type"`
		Name                 string  `json:"name"`
		Content              string  `json:"content"`
		TTL                  int     `json:"ttl,omitempty"`
		Proxied              *bool   `json:"proxied,omitempty"`
		Comment              *string `json:"comment,omitempty"`
		WorkerID             string  `json:"workerId,omitempty"`
		SyncWorkerPublicHost bool    `json:"syncWorkerPublicHost,omitempty"`
		EnableDDNS           bool    `json:"enableDdns,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	client, ctx, cancel, ok := s.requireDNSProviderClient(w, r)
	if !ok {
		return
	}
	defer cancel()

	rec, action, err := client.UpsertDNSRecord(ctx, zoneID, cloudflare.DNSRecord{
		Type:    req.Type,
		Name:    req.Name,
		Content: req.Content,
		TTL:     req.TTL,
		Proxied: req.Proxied,
		Comment: req.Comment,
	})
	if err != nil {
		writeInternalError(w, http.StatusBadGateway, "cloudflare.upsert_dns_record", err, "DNS API 请求失败")
		return
	}

	providerID := strings.TrimSpace(r.URL.Query().Get("providerId"))
	workerUpdated := false
	updatedHost := ""
	if (req.SyncWorkerPublicHost || req.EnableDDNS) && strings.TrimSpace(req.WorkerID) != "" && rec != nil {
		cleanDomain := strings.TrimSuffix(strings.TrimSpace(rec.Name), ".")
		if cleanDomain != "" {
			wid := strings.TrimSpace(req.WorkerID)
			s.mu.Lock()
			if wk, exists := s.state.Workers[wid]; exists && wk != nil {
				if req.SyncWorkerPublicHost {
					wk.PublicHost = cleanDomain
					wk.PublicHostOverride = true
					updatedHost = cleanDomain
				}
				if req.EnableDDNS {
					if providerID == "" {
						providerID, _, _, _, _, _ = s.resolveDNSProviderClientLocked("", true)
					}
					proxiedVal := false
					if rec.Proxied != nil {
						proxiedVal = *rec.Proxied
					}
					cfg := &protocol.WorkerDDNSConfig{
						Enabled:      true,
						ProviderID:   providerID,
						ZoneID:       zoneID,
						RecordName:   cleanDomain,
						Proxied:      proxiedVal,
						TTL:          req.TTL,
						LastSyncedAt: time.Now().UTC().Format(time.RFC3339),
					}
					if strings.EqualFold(req.Type, "AAAA") {
						cfg.LastSyncedIPv6 = strings.TrimSpace(rec.Content)
						if wk.DDNS != nil {
							cfg.LastSyncedIP = wk.DDNS.LastSyncedIP
						}
					} else {
						cfg.LastSyncedIP = strings.TrimSpace(rec.Content)
						if wk.DDNS != nil {
							cfg.LastSyncedIPv6 = wk.DDNS.LastSyncedIPv6
						}
					}
					wk.DDNS = cfg
				}
				if s.dirtyWorkers != nil {
					s.dirtyWorkers[wid] = true
				}
				workerUpdated = true
				if !s.persistOrAbortLocked(w, r) {
					return
				}
			}
			s.mu.Unlock()
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":       true,
		"action":        action,
		"record":        rec,
		"workerUpdated": workerUpdated,
		"publicHost":    updatedHost,
	})
}
