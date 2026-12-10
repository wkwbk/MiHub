package agent

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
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
			s.migrateLegacyCloudflareProviderLocked()
			for id, rec := range s.state.DNSProviders {
				if rec != nil && rec.IsDefault {
					delete(s.state.DNSProviders, id)
					break
				}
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
		s.migrateLegacyCloudflareProviderLocked()
		var defaultRec *dnsProviderRecord
		for _, rec := range s.state.DNSProviders {
			if rec != nil && rec.IsDefault {
				defaultRec = rec
				break
			}
		}
		if defaultRec == nil {
			recs := sortedDNSProviderRecords(s.state.DNSProviders)
			if len(recs) > 0 {
				defaultRec = recs[0]
			}
		}
		if defaultRec != nil {
			defaultRec.Config.APIToken = token
			defaultRec.IsDefault = true
			defaultRec.UpdatedAt = nowStr
		} else {
			s.state.DNSProviders[legacyCloudflareProviderID] = &dnsProviderRecord{
				ID:        legacyCloudflareProviderID,
				Name:      "Cloudflare",
				Type:      dnsProviderTypeCloudflare,
				Config:    dnsProviderConfig{APIToken: token},
				IsDefault: true,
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
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/cloudflare/zones/")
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

func (s *MasterServer) snapshotManagedCertMetaLocked() (*certmgr.Manager, map[string]managedCertRecord, map[string]string, func(string, string) (bool, string)) {
	metaSnap := make(map[string]managedCertRecord, len(s.state.ManagedCerts))
	for domain, meta := range s.state.ManagedCerts {
		if meta == nil {
			continue
		}
		cp := *meta
		cp.Domains = append([]string(nil), meta.Domains...)
		cp.TargetWorkerIDs = append([]string(nil), meta.TargetWorkerIDs...)
		metaSnap[domain] = cp
	}
	return s.certMgr, metaSnap, s.snapshotDNSProviderNamesLocked(), s.panelTLSUsageChecker
}

func buildManagedCertInfos(certMgr *certmgr.Manager, metaSnap map[string]managedCertRecord, providerNames map[string]string, usageChecker func(string, string) (bool, string)) []protocol.ManagedCertInfo {
	if certMgr == nil {
		return []protocol.ManagedCertInfo{}
	}
	diskCerts := certMgr.ListCerts()
	out := make([]protocol.ManagedCertInfo, 0, len(diskCerts))
	for _, c := range diskCerts {
		item := protocol.ManagedCertInfo{
			Domain:    c.Domain,
			Domains:   append([]string(nil), c.DNSNames...),
			Issuer:    c.Issuer,
			NotAfter:  c.NotAfter,
			DaysLeft:  c.DaysLeft,
			UpdatedAt: c.UpdatedAt,
			Method:    "dns-01",
			AutoRenew: true,
		}
		if len(item.Domains) == 0 {
			item.Domains = []string{c.Domain}
		}
		if meta, ok := metaSnap[c.Domain]; ok {
			item.Email = meta.Email
			if len(meta.Domains) > 0 {
				item.Domains = append([]string(nil), meta.Domains...)
			}
			if meta.Method != "" {
				item.Method = meta.Method
			}
			item.DNSProviderID = meta.DNSProviderID
			if meta.DNSProviderID != "" && providerNames != nil {
				item.DNSProviderName = providerNames[meta.DNSProviderID]
			}
			item.AutoRenew = meta.autoRenewEnabled()
			item.AutoSyncNewWorkers = meta.AutoSyncNewWorkers
			item.LastError = meta.LastError
			if meta.UpdatedAt != "" {
				item.UpdatedAt = meta.UpdatedAt
			}
			item.TargetWorkerIDs = append([]string(nil), meta.TargetWorkerIDs...)
		}
		if usageChecker != nil {
			certFile, keyFile := certMgr.CertPaths(c.Domain)
			if used, _ := usageChecker(certFile, keyFile); used {
				item.UsedByPanelTLS = true
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

func (s *MasterServer) listManagedCerts() []protocol.ManagedCertInfo {
	s.mu.RLock()
	certMgr, metaSnap, providerNames, usageChecker := s.snapshotManagedCertMetaLocked()
	s.mu.RUnlock()
	return buildManagedCertInfos(certMgr, metaSnap, providerNames, usageChecker)
}

func (s *MasterServer) queueCertSyncLocked(domain string, certPEM, keyPEM []byte, workerIDs []string, pushAll bool) ([]string, int, error) {
	targetSet := make(map[string]struct{})
	if pushAll {
		for id := range s.state.Workers {
			targetSet[id] = struct{}{}
		}
	} else {
		for _, id := range workerIDs {
			cleanID := strings.TrimSpace(id)
			if cleanID == "" {
				continue
			}
			if _, exists := s.state.Workers[cleanID]; !exists {
				return nil, http.StatusNotFound, fmt.Errorf("worker %q not found", cleanID)
			}
			targetSet[cleanID] = struct{}{}
		}
	}

	if len(targetSet) == 0 {
		return nil, http.StatusBadRequest, fmt.Errorf("没有可分发的目标主机")
	}

	targets := make([]string, 0, len(targetSet))
	for id := range targetSet {
		targets = append(targets, id)
	}
	sort.Strings(targets)

	for _, id := range targets {
		s.enqueuePendingCommandLocked(id, protocol.WorkerCommand{
			ID:        fmt.Sprintf("cmd-%d-%s", time.Now().UnixNano(), id),
			Action:    "sync_cert",
			Domain:    domain,
			CertPEM:   string(certPEM),
			KeyPEM:    string(keyPEM),
			CreatedAt: time.Now().UTC(),
		})
		s.signalWorkerSessionLocked(id)
	}

	if s.state.ManagedCerts == nil {
		s.state.ManagedCerts = make(map[string]*managedCertRecord)
	}
	meta := s.state.ManagedCerts[domain]
	if meta == nil {
		meta = &managedCertRecord{
			Domain:    domain,
			Domains:   []string{domain},
			Method:    "dns-01",
			AutoRenew: boolPtr(true),
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		s.state.ManagedCerts[domain] = meta
	}
	mergedTargets := make(map[string]struct{}, len(meta.TargetWorkerIDs)+len(targets))
	for _, id := range meta.TargetWorkerIDs {
		if _, exists := s.state.Workers[id]; exists {
			mergedTargets[id] = struct{}{}
		}
	}
	for _, id := range targets {
		mergedTargets[id] = struct{}{}
	}
	meta.TargetWorkerIDs = meta.TargetWorkerIDs[:0]
	for id := range mergedTargets {
		meta.TargetWorkerIDs = append(meta.TargetWorkerIDs, id)
	}
	sort.Strings(meta.TargetWorkerIDs)
	return targets, http.StatusOK, nil
}

func (s *MasterServer) handleMasterCerts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		certs := s.listManagedCerts()
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"certs":   certs,
		})

	case http.MethodPost:
		var req struct {
			Domain             string   `json:"domain"`
			Domains            []string `json:"domains,omitempty"`
			Email              string   `json:"email,omitempty"`
			DNSProviderID      string   `json:"dnsProviderId,omitempty"`
			TargetWorkerIDs    []string `json:"targetWorkerIds,omitempty"`
			PushAll            bool     `json:"pushAll,omitempty"`
			AutoRenew          *bool    `json:"autoRenew,omitempty"`
			AutoSyncNewWorkers bool     `json:"autoSyncNewWorkers,omitempty"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		rawDomains := make([]string, 0, 1+len(req.Domains))
		if strings.TrimSpace(req.Domain) != "" {
			rawDomains = append(rawDomains, req.Domain)
		}
		rawDomains = append(rawDomains, req.Domains...)
		domains, err := certmgr.NormalizeCertDomains(rawDomains)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		primaryDomain := domains[0]

		s.mu.RLock()
		resolvedID, resolvedName, _, dnsClient, statusCode, tokErr := s.resolveDNSProviderClientLocked(strings.TrimSpace(req.DNSProviderID), false)
		certMgr := s.certMgr
		s.mu.RUnlock()
		if tokErr != nil {
			writeError(w, statusCode, tokErr.Error())
			return
		}
		if certMgr == nil {
			writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()

		info, err := certMgr.IssueCertDNS01SAN(ctx, domains, strings.TrimSpace(req.Email), dnsClient, func(line string) {
			log.Printf("[master] %s", line)
		})
		if err != nil {
			writeInternalError(w, http.StatusBadGateway, "cloudflare.issue_cert", err, "DNS 验证证书签发失败")
			return
		}

		nowStr := time.Now().UTC().Format(time.RFC3339)
		email := strings.TrimSpace(req.Email)
		autoRenewVal := true
		if req.AutoRenew != nil {
			autoRenewVal = *req.AutoRenew
		}
		var certPEM, keyPEM []byte
		if req.PushAll || len(req.TargetWorkerIDs) > 0 {
			certPEM, keyPEM, _ = certMgr.ReadCertPEM(primaryDomain)
		}

		s.mu.Lock()
		if s.state.ManagedCerts == nil {
			s.state.ManagedCerts = make(map[string]*managedCertRecord)
		}
		existing := s.state.ManagedCerts[primaryDomain]
		var targets []string
		if existing != nil {
			targets = append([]string(nil), existing.TargetWorkerIDs...)
		}
		s.state.ManagedCerts[primaryDomain] = &managedCertRecord{
			Domain:             primaryDomain,
			Domains:            append([]string(nil), domains...),
			Email:              email,
			Method:             "dns-01",
			DNSProviderID:      resolvedID,
			AutoRenew:          boolPtr(autoRenewVal),
			AutoSyncNewWorkers: req.AutoSyncNewWorkers,
			LastError:          "",
			UpdatedAt:          nowStr,
			TargetWorkerIDs:    targets,
		}
		var pushedTargets []string
		var pushErr string
		if (req.PushAll || len(req.TargetWorkerIDs) > 0) && len(certPEM) > 0 && len(keyPEM) > 0 {
			var syncErr error
			pushedTargets, _, syncErr = s.queueCertSyncLocked(primaryDomain, certPEM, keyPEM, req.TargetWorkerIDs, req.PushAll)
			if syncErr != nil {
				pushErr = syncErr.Error()
			} else {
				targets = append([]string(nil), s.state.ManagedCerts[primaryDomain].TargetWorkerIDs...)
			}
		}
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		resp := map[string]any{
			"success": true,
			"cert": protocol.ManagedCertInfo{
				Domain:             info.Domain,
				Domains:            append([]string(nil), domains...),
				Email:              email,
				Issuer:             info.Issuer,
				NotAfter:           info.NotAfter,
				DaysLeft:           info.DaysLeft,
				UpdatedAt:          nowStr,
				Method:             "dns-01",
				DNSProviderID:      resolvedID,
				DNSProviderName:    resolvedName,
				AutoRenew:          autoRenewVal,
				AutoSyncNewWorkers: req.AutoSyncNewWorkers,
				TargetWorkerIDs:    targets,
			},
			"pushedWorkerIds": pushedTargets,
			"queuedCount":     len(pushedTargets),
		}
		if pushErr != "" {
			resp["pushError"] = pushErr
		}
		writeJSON(w, http.StatusCreated, resp)

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleMasterCertSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/certs/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "unknown cert action")
		return
	}

	if len(parts) == 1 && parts[0] == "upload" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.handleMasterCertUpload(w, r)
		return
	}

	decodedDomain, err := url.PathUnescape(parts[0])
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid domain path")
		return
	}
	domain := strings.ToLower(strings.TrimSpace(decodedDomain))
	if err := certmgr.ValidateCertDomain(domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if len(parts) == 1 {
		switch r.Method {
		case http.MethodDelete:
			s.handleMasterCertDelete(w, r, domain)
		case http.MethodPatch:
			s.handleMasterCertPatch(w, r, domain)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "unknown cert action")
		return
	}

	switch parts[1] {
	case "push":
		s.handleMasterCertPush(w, r, domain)
	case "renew":
		s.handleMasterCertRenew(w, r, domain)
	default:
		writeError(w, http.StatusNotFound, "unknown cert action")
	}
}

func (s *MasterServer) handleMasterCertUpload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain             string   `json:"domain,omitempty"`
		CertPEM            string   `json:"certPem"`
		KeyPEM             string   `json:"keyPem"`
		TargetWorkerIDs    []string `json:"targetWorkerIds,omitempty"`
		PushAll            bool     `json:"pushAll,omitempty"`
		AutoSyncNewWorkers bool     `json:"autoSyncNewWorkers,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	certBytes := []byte(strings.TrimSpace(req.CertPEM))
	keyBytes := []byte(strings.TrimSpace(req.KeyPEM))
	if len(certBytes) == 0 || len(keyBytes) == 0 {
		writeError(w, http.StatusBadRequest, "请提供证书 PEM 与私钥 PEM 内容")
		return
	}

	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if domain == "" {
		parsedPrimary, _, err := certmgr.ParsePrimaryDomainFromPEM(certBytes)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("无法从证书中自动识别域名，请手动填写主域名 (%v)", err))
			return
		}
		domain = parsedPrimary
	} else if err := certmgr.ValidateCertDomain(domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.RLock()
	certMgr := s.certMgr
	s.mu.RUnlock()
	if certMgr == nil {
		writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
		return
	}

	info, err := certMgr.InstallCertPEM(domain, certBytes, keyBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	domains := append([]string(nil), info.DNSNames...)
	if len(domains) == 0 {
		domains = []string{domain}
	}

	s.mu.Lock()
	if s.state.ManagedCerts == nil {
		s.state.ManagedCerts = make(map[string]*managedCertRecord)
	}
	existing := s.state.ManagedCerts[domain]
	var targets []string
	if existing != nil {
		targets = append([]string(nil), existing.TargetWorkerIDs...)
	}
	s.state.ManagedCerts[domain] = &managedCertRecord{
		Domain:             domain,
		Domains:            domains,
		Method:             "custom",
		AutoRenew:          boolPtr(false),
		AutoSyncNewWorkers: req.AutoSyncNewWorkers,
		LastError:          "",
		UpdatedAt:          nowStr,
		TargetWorkerIDs:    targets,
	}
	var pushedTargets []string
	var pushErr string
	if req.PushAll || len(req.TargetWorkerIDs) > 0 {
		var syncErr error
		pushedTargets, _, syncErr = s.queueCertSyncLocked(domain, certBytes, keyBytes, req.TargetWorkerIDs, req.PushAll)
		if syncErr != nil {
			pushErr = syncErr.Error()
		} else {
			targets = append([]string(nil), s.state.ManagedCerts[domain].TargetWorkerIDs...)
		}
	}
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	resp := map[string]any{
		"success": true,
		"cert": protocol.ManagedCertInfo{
			Domain:             info.Domain,
			Domains:            domains,
			Issuer:             info.Issuer,
			NotAfter:           info.NotAfter,
			DaysLeft:           info.DaysLeft,
			UpdatedAt:          nowStr,
			Method:             "custom",
			AutoRenew:          false,
			AutoSyncNewWorkers: req.AutoSyncNewWorkers,
			TargetWorkerIDs:    targets,
		},
		"pushedWorkerIds": pushedTargets,
		"queuedCount":     len(pushedTargets),
	}
	if pushErr != "" {
		resp["pushError"] = pushErr
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *MasterServer) handleMasterCertPush(w http.ResponseWriter, r *http.Request, domain string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		WorkerIDs []string `json:"workerIds"`
		All       bool     `json:"all"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	s.mu.RLock()
	certMgr := s.certMgr
	s.mu.RUnlock()
	if certMgr == nil {
		writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
		return
	}
	certPEM, keyPEM, err := certMgr.ReadCertPEM(domain)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("master certificate not found for %s", domain))
		return
	}

	s.mu.Lock()
	targets, statusCode, syncErr := s.queueCertSyncLocked(domain, certPEM, keyPEM, req.WorkerIDs, req.All)
	if syncErr != nil {
		s.mu.Unlock()
		writeError(w, statusCode, syncErr.Error())
		return
	}
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	log.Printf("[master] queued sync_cert (%s) to %d worker(s): %v", domain, len(targets), targets)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"domain":          domain,
		"pushedWorkerIds": targets,
		"queuedCount":     len(targets),
	})
}

func (s *MasterServer) handleMasterCertRenew(w http.ResponseWriter, r *http.Request, domain string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	s.mu.RLock()
	certMgr := s.certMgr
	var metaCopy managedCertRecord
	hasMeta := false
	if s.state.ManagedCerts != nil && s.state.ManagedCerts[domain] != nil {
		hasMeta = true
		metaCopy = *s.state.ManagedCerts[domain]
		metaCopy.Domains = append([]string(nil), s.state.ManagedCerts[domain].Domains...)
		metaCopy.TargetWorkerIDs = append([]string(nil), s.state.ManagedCerts[domain].TargetWorkerIDs...)
	}
	resolvedID, resolvedName, _, dnsClient, statusCode, tokErr := s.resolveDNSProviderClientLocked(metaCopy.DNSProviderID, true)
	s.mu.RUnlock()

	if certMgr == nil {
		writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
		return
	}
	diskInfo, diskErr := certMgr.ReadCertInfo(domain)
	if diskErr != nil && !hasMeta {
		writeError(w, http.StatusNotFound, fmt.Sprintf("master certificate not found for %s", domain))
		return
	}
	if hasMeta && metaCopy.Method == "custom" {
		writeError(w, http.StatusBadRequest, "自定义上传证书不支持自动续期，请通过「替换证书」更新")
		return
	}
	if tokErr != nil || dnsClient == nil {
		writeError(w, statusCode, tokErr.Error())
		return
	}

	domains := append([]string(nil), metaCopy.Domains...)
	if len(domains) == 0 && diskInfo != nil {
		domains = append([]string(nil), diskInfo.DNSNames...)
	}
	if len(domains) == 0 {
		domains = []string{domain}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	info, issueErr := certMgr.IssueCertDNS01SAN(ctx, domains, strings.TrimSpace(metaCopy.Email), dnsClient, func(line string) {
		log.Printf("[master-renew] %s", line)
	})
	if issueErr != nil {
		s.mu.Lock()
		if s.state.ManagedCerts == nil {
			s.state.ManagedCerts = make(map[string]*managedCertRecord)
		}
		meta := s.state.ManagedCerts[domain]
		if meta == nil {
			meta = &managedCertRecord{
				Domain:          domain,
				Domains:         domains,
				Email:           metaCopy.Email,
				Method:          "dns-01",
				AutoRenew:       boolPtr(true),
				TargetWorkerIDs: metaCopy.TargetWorkerIDs,
			}
			s.state.ManagedCerts[domain] = meta
		}
		meta.LastError = issueErr.Error()
		_ = s.saveStateLocked()
		s.mu.Unlock()
		writeInternalError(w, http.StatusBadGateway, "cloudflare.renew_cert", issueErr, "证书续期失败")
		return
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	certPEM, keyPEM, readErr := certMgr.ReadCertPEM(domain)
	var pushedTargets []string
	var pushErr string

	s.mu.Lock()
	if s.state.ManagedCerts == nil {
		s.state.ManagedCerts = make(map[string]*managedCertRecord)
	}
	meta := s.state.ManagedCerts[domain]
	if meta == nil {
		meta = &managedCertRecord{
			Domain:          domain,
			Domains:         domains,
			Email:           metaCopy.Email,
			Method:          "dns-01",
			DNSProviderID:   resolvedID,
			AutoRenew:       boolPtr(true),
			TargetWorkerIDs: metaCopy.TargetWorkerIDs,
		}
		s.state.ManagedCerts[domain] = meta
	}
	meta.Domains = domains
	if meta.DNSProviderID == "" || s.state.DNSProviders[meta.DNSProviderID] == nil {
		meta.DNSProviderID = resolvedID
	}
	meta.LastError = ""
	meta.UpdatedAt = nowStr

	var validBoundIDs []string
	for _, wid := range meta.TargetWorkerIDs {
		if _, exists := s.state.Workers[wid]; exists {
			validBoundIDs = append(validBoundIDs, wid)
		}
	}
	if len(validBoundIDs) > 0 && readErr == nil && len(certPEM) > 0 && len(keyPEM) > 0 {
		var syncErr error
		pushedTargets, _, syncErr = s.queueCertSyncLocked(domain, certPEM, keyPEM, validBoundIDs, false)
		if syncErr != nil {
			pushErr = syncErr.Error()
		}
	}
	finalTargets := append([]string(nil), meta.TargetWorkerIDs...)
	finalEmail := meta.Email
	finalProviderID := meta.DNSProviderID
	finalProviderName := s.snapshotDNSProviderNamesLocked()[finalProviderID]
	if finalProviderName == "" {
		finalProviderName = resolvedName
	}
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	resp := map[string]any{
		"success": true,
		"cert": protocol.ManagedCertInfo{
			Domain:          info.Domain,
			Domains:         domains,
			Email:           finalEmail,
			Issuer:          info.Issuer,
			NotAfter:        info.NotAfter,
			DaysLeft:        info.DaysLeft,
			UpdatedAt:       nowStr,
			Method:          "dns-01",
			DNSProviderID:   finalProviderID,
			DNSProviderName: finalProviderName,
			AutoRenew:       true,
			TargetWorkerIDs: finalTargets,
		},
		"pushedWorkerIds": pushedTargets,
		"queuedCount":     len(pushedTargets),
	}
	if pushErr != "" {
		resp["pushError"] = pushErr
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *MasterServer) handleMasterCertPatch(w http.ResponseWriter, r *http.Request, domain string) {
	var req struct {
		AutoRenew          *bool `json:"autoRenew,omitempty"`
		AutoSyncNewWorkers *bool `json:"autoSyncNewWorkers,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.AutoRenew == nil && req.AutoSyncNewWorkers == nil {
		writeError(w, http.StatusBadRequest, "no updatable certificate policy fields provided")
		return
	}

	s.mu.RLock()
	certMgr := s.certMgr
	_, hasMeta := s.state.ManagedCerts[domain]
	s.mu.RUnlock()
	if certMgr == nil {
		writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
		return
	}
	diskInfo, diskErr := certMgr.ReadCertInfo(domain)
	if diskErr != nil && !hasMeta {
		writeError(w, http.StatusNotFound, fmt.Sprintf("master certificate not found for %s", domain))
		return
	}

	s.mu.Lock()
	if s.state.ManagedCerts == nil {
		s.state.ManagedCerts = make(map[string]*managedCertRecord)
	}
	meta := s.state.ManagedCerts[domain]
	if meta == nil {
		domains := []string{domain}
		if diskInfo != nil && len(diskInfo.DNSNames) > 0 {
			domains = append([]string(nil), diskInfo.DNSNames...)
		}
		meta = &managedCertRecord{
			Domain:    domain,
			Domains:   domains,
			Method:    "dns-01",
			AutoRenew: boolPtr(true),
		}
		s.state.ManagedCerts[domain] = meta
	}
	if req.AutoRenew != nil {
		meta.AutoRenew = boolPtr(*req.AutoRenew)
	}
	if req.AutoSyncNewWorkers != nil {
		meta.AutoSyncNewWorkers = *req.AutoSyncNewWorkers
	}
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	var updated *protocol.ManagedCertInfo
	for _, c := range s.listManagedCerts() {
		if c.Domain == domain {
			cp := c
			updated = &cp
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"cert":    updated,
	})
}

func (s *MasterServer) handleMasterCertDelete(w http.ResponseWriter, r *http.Request, domain string) {
	s.mu.RLock()
	certMgr := s.certMgr
	_, hasMeta := s.state.ManagedCerts[domain]
	usageChecker := s.panelTLSUsageChecker
	s.mu.RUnlock()

	if certMgr == nil {
		writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
		return
	}
	_, diskErr := certMgr.ReadCertInfo(domain)
	if diskErr != nil && !hasMeta {
		writeError(w, http.StatusNotFound, fmt.Sprintf("master certificate not found for %s", domain))
		return
	}
	if usageChecker != nil {
		certFile, keyFile := certMgr.CertPaths(domain)
		if used, reason := usageChecker(certFile, keyFile); used {
			msg := fmt.Sprintf("域名 %s 的证书正在被面板 TLS 使用，请先更换或关闭面板 TLS 后再删除", domain)
			if strings.TrimSpace(reason) != "" {
				msg = fmt.Sprintf("域名 %s 的证书正在被面板 TLS 使用（%s），请先更换或关闭面板 TLS 后再删除", domain, strings.TrimSpace(reason))
			}
			writeError(w, http.StatusConflict, msg)
			return
		}
	}
	if err := certMgr.DeleteCert(domain); err != nil {
		writeInternalError(w, http.StatusInternalServerError, "cloudflare.delete_cert", err, "删除证书文件失败")
		return
	}

	s.mu.Lock()
	if s.state.ManagedCerts != nil {
		delete(s.state.ManagedCerts, domain)
	}
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"domain":  domain,
	})
}

func (s *MasterServer) renewDueMasterCerts(ctx context.Context) {
	s.mu.RLock()
	hasAnyProvider := s.hasAnyDNSProviderLocked()
	certMgr, metaSnap, providerNames, usageChecker := s.snapshotManagedCertMetaLocked()
	s.mu.RUnlock()
	if !hasAnyProvider || certMgr == nil {
		return
	}
	certs := buildManagedCertInfos(certMgr, metaSnap, providerNames, usageChecker)

	for _, c := range certs {
		if c.Method == "custom" || !c.AutoRenew || c.DaysLeft > 30 {
			continue
		}
		s.mu.RLock()
		resolvedID, _, _, dnsClient, _, tokErr := s.resolveDNSProviderClientLocked(c.DNSProviderID, true)
		s.mu.RUnlock()
		if tokErr != nil || dnsClient == nil {
			errMsg := "DNS API 凭据未配置或已失效"
			if tokErr != nil && strings.TrimSpace(tokErr.Error()) != "" {
				errMsg = tokErr.Error()
			}
			s.mu.Lock()
			if meta := s.state.ManagedCerts[c.Domain]; meta != nil {
				meta.LastError = errMsg
				if saveErr := s.saveStateLocked(); saveErr != nil {
					log.Printf("[master-renew] warn: failed to persist renew token error for %s: %v", c.Domain, saveErr)
				}
			}
			s.mu.Unlock()
			s.dispatchAlertAsync(
				"cert_renew_fail:"+c.Domain,
				"cert_expiring",
				fmt.Sprintf("TLS 证书自动续期失败 · %s", c.Domain),
				fmt.Sprintf("域名 %s 自动续期失败：%s", c.Domain, errMsg),
			)
			continue
		}
		domains := c.Domains
		if len(domains) == 0 {
			domains = []string{c.Domain}
		}
		renewCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		_, err := certMgr.IssueCertDNS01SAN(renewCtx, domains, c.Email, dnsClient, func(line string) {
			log.Printf("[master-renew] %s", line)
		})
		cancel()
		if err != nil {
			log.Printf("[master-renew] warn: failed to renew %s: %v", c.Domain, err)
			s.mu.Lock()
			if meta := s.state.ManagedCerts[c.Domain]; meta != nil {
				meta.LastError = err.Error()
				if saveErr := s.saveStateLocked(); saveErr != nil {
					log.Printf("[master-renew] warn: failed to persist renew error for %s: %v", c.Domain, saveErr)
				}
			}
			s.mu.Unlock()
			s.dispatchAlertAsync(
				"cert_renew_fail:"+c.Domain,
				"cert_expiring",
				fmt.Sprintf("TLS 证书自动续期失败 · %s", c.Domain),
				fmt.Sprintf("域名 %s 自动续期失败（剩余 %d 天）：%v", c.Domain, c.DaysLeft, err),
			)
			continue
		}

		certPEM, keyPEM, err := certMgr.ReadCertPEM(c.Domain)
		if err != nil {
			continue
		}
		s.mu.Lock()
		if meta := s.state.ManagedCerts[c.Domain]; meta != nil {
			meta.LastError = ""
			meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			if meta.DNSProviderID == "" || s.state.DNSProviders[meta.DNSProviderID] == nil {
				meta.DNSProviderID = resolvedID
			}
			for _, wid := range meta.TargetWorkerIDs {
				if _, ok := s.state.Workers[wid]; !ok {
					continue
				}
				s.enqueuePendingCommandLocked(wid, protocol.WorkerCommand{
					ID:        fmt.Sprintf("cmd-%d-%s", time.Now().UnixNano(), wid),
					Action:    "sync_cert",
					Domain:    c.Domain,
					CertPEM:   string(certPEM),
					KeyPEM:    string(keyPEM),
					CreatedAt: time.Now().UTC(),
				})
				s.signalWorkerSessionLocked(wid)
			}
			if err := s.saveStateLocked(); err != nil {
				log.Printf("[master-renew] warn: failed to persist renewed cert %s: %v", c.Domain, err)
			}
		}
		s.mu.Unlock()
	}
}
