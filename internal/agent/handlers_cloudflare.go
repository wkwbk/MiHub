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
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func (s *MasterServer) getCloudflareTokenLocked() string {
	if s.state.Cloudflare == nil {
		return ""
	}
	return strings.TrimSpace(s.state.Cloudflare.APIToken)
}

func (s *MasterServer) newCloudflareClient(token string) *cloudflare.Client {
	c := cloudflare.NewClient(token)
	if strings.TrimSpace(s.cfBaseURL) != "" {
		c.BaseURL = strings.TrimSpace(s.cfBaseURL)
	}
	return c
}

func (s *MasterServer) requireCloudflareClient(w http.ResponseWriter, r *http.Request) (*cloudflare.Client, context.Context, context.CancelFunc, bool) {
	s.mu.RLock()
	token := s.getCloudflareTokenLocked()
	s.mu.RUnlock()
	if token == "" {
		writeError(w, http.StatusBadRequest, "请先在「CF 凭据设置」中配置并保存 Cloudflare API Token")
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
			s.state.Cloudflare = nil
			if !s.persistOrAbortLocked(w, r) {
				return
			}
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"success":  true,
				"hasToken": false,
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

		s.mu.Lock()
		s.state.Cloudflare = &cloudflareState{APIToken: token}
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
	client, ctx, cancel, ok := s.requireCloudflareClient(w, r)
	if !ok {
		return
	}
	defer cancel()

	zones, err := client.ListZones(ctx)
	if err != nil {
		writeInternalError(w, http.StatusBadGateway, "cloudflare.list_zones", err, "Cloudflare API 请求失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"zones":   zones,
	})
}

func (s *MasterServer) handleCloudflareZoneSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/cloudflare/zones/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] != "dns" {
		writeError(w, http.StatusNotFound, "unknown cloudflare zone resource")
		return
	}
	zoneID := parts[0]
	recordID := ""
	if len(parts) >= 3 {
		recordID = parts[2]
	}

	client, ctx, cancel, ok := s.requireCloudflareClient(w, r)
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
			writeInternalError(w, http.StatusBadGateway, "cloudflare.list_dns_records", err, "Cloudflare API 请求失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"records": records,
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
			writeInternalError(w, http.StatusBadGateway, "cloudflare.create_dns_record", err, "Cloudflare API 请求失败")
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
			writeInternalError(w, http.StatusBadGateway, "cloudflare.update_dns_record", err, "Cloudflare API 请求失败")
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
			writeInternalError(w, http.StatusBadGateway, "cloudflare.delete_dns_record", err, "Cloudflare API 请求失败")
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

func (s *MasterServer) snapshotManagedCertMetaLocked() (*certmgr.Manager, map[string]managedCertRecord) {
	metaSnap := make(map[string]managedCertRecord, len(s.state.ManagedCerts))
	for domain, meta := range s.state.ManagedCerts {
		if meta == nil {
			continue
		}
		cp := *meta
		cp.TargetWorkerIDs = append([]string(nil), meta.TargetWorkerIDs...)
		metaSnap[domain] = cp
	}
	return s.certMgr, metaSnap
}

func buildManagedCertInfos(certMgr *certmgr.Manager, metaSnap map[string]managedCertRecord) []protocol.ManagedCertInfo {
	if certMgr == nil {
		return []protocol.ManagedCertInfo{}
	}
	diskCerts := certMgr.ListCerts()
	out := make([]protocol.ManagedCertInfo, 0, len(diskCerts))
	for _, c := range diskCerts {
		item := protocol.ManagedCertInfo{
			Domain:    c.Domain,
			Issuer:    c.Issuer,
			NotAfter:  c.NotAfter,
			DaysLeft:  c.DaysLeft,
			UpdatedAt: c.UpdatedAt,
			Method:    "dns-01",
		}
		if meta, ok := metaSnap[c.Domain]; ok {
			item.Email = meta.Email
			if meta.Method != "" {
				item.Method = meta.Method
			}
			if meta.UpdatedAt != "" {
				item.UpdatedAt = meta.UpdatedAt
			}
			item.TargetWorkerIDs = append([]string(nil), meta.TargetWorkerIDs...)
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

func (s *MasterServer) listManagedCerts() []protocol.ManagedCertInfo {
	s.mu.RLock()
	certMgr, metaSnap := s.snapshotManagedCertMetaLocked()
	s.mu.RUnlock()
	return buildManagedCertInfos(certMgr, metaSnap)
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
			Domain string `json:"domain"`
			Email  string `json:"email,omitempty"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		domain := strings.ToLower(strings.TrimSpace(req.Domain))
		if err := certmgr.ValidateCertDomain(domain); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}

		s.mu.RLock()
		token := s.getCloudflareTokenLocked()
		certMgr := s.certMgr
		s.mu.RUnlock()
		if token == "" {
			writeError(w, http.StatusBadRequest, "请先在「CF 凭据设置」中配置并保存 Cloudflare API Token")
			return
		}
		if certMgr == nil {
			writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
			return
		}

		cfClient := s.newCloudflareClient(token)
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()

		info, err := certMgr.IssueCertDNS01(ctx, domain, strings.TrimSpace(req.Email), cfClient, func(line string) {
			log.Printf("[master] %s", line)
		})
		if err != nil {
			writeInternalError(w, http.StatusBadGateway, "cloudflare.issue_cert", err, "DNS-01 证书签发失败")
			return
		}

		nowStr := time.Now().UTC().Format(time.RFC3339)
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
			Domain:          domain,
			Email:           strings.TrimSpace(req.Email),
			Method:          "dns-01",
			UpdatedAt:       nowStr,
			TargetWorkerIDs: targets,
		}
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		writeJSON(w, http.StatusCreated, map[string]any{
			"success": true,
			"cert": protocol.ManagedCertInfo{
				Domain:          info.Domain,
				Email:           strings.TrimSpace(req.Email),
				Issuer:          info.Issuer,
				NotAfter:        info.NotAfter,
				DaysLeft:        info.DaysLeft,
				UpdatedAt:       nowStr,
				Method:          "dns-01",
				TargetWorkerIDs: targets,
			},
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleMasterCertSubroutes(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/api/v1/certs/")
	parts := strings.Split(strings.Trim(rel, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] != "push" {
		writeError(w, http.StatusNotFound, "unknown cert action")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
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
	now := time.Now()
	targetSet := make(map[string]struct{})
	if req.All {
		for id, wk := range s.state.Workers {
			if s.isWorkerOnlineLocked(id, wk, now) {
				targetSet[id] = struct{}{}
			}
		}
	} else {
		for _, id := range req.WorkerIDs {
			cleanID := strings.TrimSpace(id)
			if cleanID == "" {
				continue
			}
			if _, exists := s.state.Workers[cleanID]; !exists {
				s.mu.Unlock()
				writeError(w, http.StatusNotFound, fmt.Sprintf("worker %q not found", cleanID))
				return
			}
			targetSet[cleanID] = struct{}{}
		}
	}

	if len(targetSet) == 0 {
		s.mu.Unlock()
		writeError(w, http.StatusBadRequest, "没有可分发的在线目标主机")
		return
	}

	targets := make([]string, 0, len(targetSet))
	for id := range targetSet {
		targets = append(targets, id)
	}
	sort.Strings(targets)

	for _, id := range targets {
		s.pendingCommands[id] = append(s.pendingCommands[id], protocol.WorkerCommand{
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
			Method:    "dns-01",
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
	s.saveStateLocked()
	s.mu.Unlock()

	log.Printf("[master] queued sync_cert (%s) to %d worker(s): %v", domain, len(targets), targets)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"domain":          domain,
		"pushedWorkerIds": targets,
		"queuedCount":     len(targets),
	})
}

func (s *MasterServer) renewDueMasterCerts(ctx context.Context) {
	s.mu.RLock()
	token := s.getCloudflareTokenLocked()
	certMgr, metaSnap := s.snapshotManagedCertMetaLocked()
	s.mu.RUnlock()
	if token == "" || certMgr == nil {
		return
	}
	certs := buildManagedCertInfos(certMgr, metaSnap)

	cfClient := s.newCloudflareClient(token)
	for _, c := range certs {
		if c.DaysLeft > 30 {
			continue
		}
		renewCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		_, err := certMgr.IssueCertDNS01(renewCtx, c.Domain, c.Email, cfClient, func(line string) {
			log.Printf("[master-renew] %s", line)
		})
		cancel()
		if err != nil {
			log.Printf("[master-renew] warn: failed to renew %s: %v", c.Domain, err)
			continue
		}

		certPEM, keyPEM, err := certMgr.ReadCertPEM(c.Domain)
		if err != nil {
			continue
		}
		s.mu.Lock()
		if meta := s.state.ManagedCerts[c.Domain]; meta != nil {
			meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			for _, wid := range meta.TargetWorkerIDs {
				if _, ok := s.state.Workers[wid]; !ok {
					continue
				}
				s.pendingCommands[wid] = append(s.pendingCommands[wid], protocol.WorkerCommand{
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
