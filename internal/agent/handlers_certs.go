package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	certstore "github.com/wkwbk/MiHub/internal/agent/certmgr/store"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/logging"
)

func (s *MasterServer) snapshotManagedCertMetaLocked() (*certstore.Store, map[string]managedCertRecord, map[string]string, func(string, string) (bool, string)) {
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
	return s.certStore, metaSnap, s.snapshotDNSProviderNamesLocked(), s.panelTLSUsageChecker
}

func buildManagedCertInfos(certStore *certstore.Store, metaSnap map[string]managedCertRecord, providerNames map[string]string, usageChecker func(string, string) (bool, string)) []protocol.ManagedCertInfo {
	if certStore == nil {
		return []protocol.ManagedCertInfo{}
	}
	diskCerts := certStore.ListCerts()
	out := make([]protocol.ManagedCertInfo, 0, len(diskCerts))
	for _, c := range diskCerts {
		item := protocol.ManagedCertInfo{
			Domain:    c.Domain,
			Domains:   append([]string(nil), c.DNSNames...),
			KeyType:   c.KeyType,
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
			if item.KeyType == "" && meta.KeyType != "" {
				item.KeyType = meta.KeyType
			}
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
			certFile, keyFile := certStore.CertPaths(c.Domain)
			if used, _ := usageChecker(certFile, keyFile); used {
				item.UsedByPanelTLS = true
			}
		}
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b protocol.ManagedCertInfo) int {
		return cmp.Compare(a.Domain, b.Domain)
	})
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
	slices.Sort(targets)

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
	slices.Sort(meta.TargetWorkerIDs)
	s.markDirtyTablesLocked(tableManagedCerts)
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
			KeyType            string   `json:"keyType,omitempty"`
			DNSProviderID      string   `json:"dnsProviderId,omitempty"`
			TargetWorkerIDs    []string `json:"targetWorkerIds,omitempty"`
			PushAll            bool     `json:"pushAll,omitempty"`
			AutoRenew          *bool    `json:"autoRenew,omitempty"`
			AutoSyncNewWorkers bool     `json:"autoSyncNewWorkers,omitempty"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		keyType, err := certstore.NormalizeKeyType(req.KeyType)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		rawDomains := make([]string, 0, 1+len(req.Domains))
		if strings.TrimSpace(req.Domain) != "" {
			rawDomains = append(rawDomains, req.Domain)
		}
		rawDomains = append(rawDomains, req.Domains...)
		domains, err := certstore.NormalizeCertDomains(rawDomains)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		primaryDomain := domains[0]

		s.mu.RLock()
		resolvedID, resolvedName, _, dnsClient, statusCode, tokErr := s.resolveDNSProviderClientLocked(strings.TrimSpace(req.DNSProviderID), false)
		certStore := s.certStore
		dnsIssuer := s.dnsIssuer
		s.mu.RUnlock()
		if tokErr != nil {
			writeError(w, statusCode, tokErr.Error())
			return
		}
		if certStore == nil || dnsIssuer == nil {
			writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()

		info, err := dnsIssuer.IssueSANWithKeyType(ctx, domains, strings.TrimSpace(req.Email), keyType, dnsClient, func(line string) {
			logging.L(ctx, "cert").InfoContext(ctx, line, "op", "cert.issue_dns", "domains", strings.Join(domains, ","))
		})
		if err != nil {
			status := http.StatusBadGateway
			clientMsg := "DNS 验证证书签发失败"
			var clientErr interface {
				error
				IsClientError() bool
				ErrorDetail() string
			}
			if errors.As(err, &clientErr) && clientErr.IsClientError() {
				status = http.StatusBadRequest
				if detail := strings.TrimSpace(clientErr.ErrorDetail()); detail != "" {
					clientMsg = fmt.Sprintf("DNS 验证证书签发失败: %s", detail)
				}
			}
			writeInternalError(w, r, status, "cert", "cert.issue_dns", err, clientMsg, "domains", strings.Join(domains, ","), "provider", resolvedName, "key_type", keyType)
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
			certPEM, keyPEM, _ = certStore.ReadCertPEM(primaryDomain)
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
			KeyType:            keyType,
			Method:             "dns-01",
			DNSProviderID:      resolvedID,
			AutoRenew:          boolPtr(autoRenewVal),
			AutoSyncNewWorkers: req.AutoSyncNewWorkers,
			LastError:          "",
			UpdatedAt:          nowStr,
			TargetWorkerIDs:    targets,
		}
		s.markDirtyTablesLocked(tableManagedCerts)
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

		respKeyType := info.KeyType
		if respKeyType == "" {
			respKeyType = keyType
		}
		resp := map[string]any{
			"success": true,
			"cert": protocol.ManagedCertInfo{
				Domain:             info.Domain,
				Domains:            append([]string(nil), domains...),
				Email:              email,
				KeyType:            respKeyType,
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
	if err := certstore.ValidateCertDomain(domain); err != nil {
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
		parsedPrimary, _, err := certstore.ParsePrimaryDomainFromPEM(certBytes)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("无法从证书中自动识别域名，请手动填写主域名 (%v)", err))
			return
		}
		domain = parsedPrimary
	} else if err := certstore.ValidateCertDomain(domain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.RLock()
	certMgr := s.certStore
	s.mu.RUnlock()
	if certMgr == nil {
		writeError(w, http.StatusInternalServerError, "certificate manager unavailable")
		return
	}

	prevCertPEM, prevKeyPEM, prevReadErr := certMgr.ReadCertPEM(domain)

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
	var prevMeta *managedCertRecord
	if existing != nil {
		metaCopy := *existing
		metaCopy.Domains = append([]string(nil), existing.Domains...)
		metaCopy.TargetWorkerIDs = append([]string(nil), existing.TargetWorkerIDs...)
		prevMeta = &metaCopy
	}
	var targets []string
	if existing != nil {
		targets = append([]string(nil), existing.TargetWorkerIDs...)
	}
	s.state.ManagedCerts[domain] = &managedCertRecord{
		Domain:             domain,
		Domains:            domains,
		KeyType:            info.KeyType,
		Method:             "custom",
		AutoRenew:          boolPtr(false),
		AutoSyncNewWorkers: req.AutoSyncNewWorkers,
		LastError:          "",
		UpdatedAt:          nowStr,
		TargetWorkerIDs:    targets,
	}
	s.markDirtyTablesLocked(tableManagedCerts)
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
		s.mu.Lock()
		if prevMeta != nil {
			s.state.ManagedCerts[domain] = prevMeta
		} else {
			delete(s.state.ManagedCerts, domain)
		}
		s.mu.Unlock()
		if prevReadErr == nil && len(prevCertPEM) > 0 && len(prevKeyPEM) > 0 {
			_, _ = certMgr.InstallCertPEM(domain, prevCertPEM, prevKeyPEM)
		} else {
			_ = certMgr.DeleteCert(domain)
		}
		return
	}
	s.mu.Unlock()

	resp := map[string]any{
		"success": true,
		"cert": protocol.ManagedCertInfo{
			Domain:             info.Domain,
			Domains:            domains,
			KeyType:            info.KeyType,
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
	certMgr := s.certStore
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

	logging.L(r.Context(), "cert").InfoContext(r.Context(), "cert sync queued", "op", "cert.sync", "domain", domain, "worker_count", len(targets), "workers", targets)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":         true,
		"domain":          domain,
		"pushedWorkerIds": targets,
		"queuedCount":     len(targets),
	})
}

func resolveRenewalKeyType(candidates ...string) string {
	for _, raw := range candidates {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if norm, err := certstore.NormalizeKeyType(raw); err == nil {
			return norm
		}
	}
	return certstore.KeyTypeECDSAP256
}

func (s *MasterServer) handleMasterCertRenew(w http.ResponseWriter, r *http.Request, domain string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	s.mu.RLock()
	certMgr := s.certStore
	dnsIssuer := s.dnsIssuer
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

	if certMgr == nil || dnsIssuer == nil {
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
	diskKeyType := ""
	if diskInfo != nil {
		diskKeyType = diskInfo.KeyType
	}
	keyType := resolveRenewalKeyType(metaCopy.KeyType, diskKeyType)

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	info, issueErr := dnsIssuer.IssueSANWithKeyType(ctx, domains, strings.TrimSpace(metaCopy.Email), keyType, dnsClient, func(line string) {
		logging.L(ctx, "cert").InfoContext(ctx, line, "op", "cert.renew_dns", "domain", domain)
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
				KeyType:         keyType,
				Method:          "dns-01",
				AutoRenew:       boolPtr(true),
				TargetWorkerIDs: metaCopy.TargetWorkerIDs,
			}
			s.state.ManagedCerts[domain] = meta
		}
		meta.LastError = issueErr.Error()
		s.markDirtyTablesLocked(tableManagedCerts)
		_ = s.saveStateLocked()
		s.mu.Unlock()
		writeInternalError(w, r, http.StatusBadGateway, "cert", "cert.renew_dns", issueErr, "证书续期失败", "domain", domain)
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
			KeyType:         keyType,
			Method:          "dns-01",
			DNSProviderID:   resolvedID,
			AutoRenew:       boolPtr(true),
			TargetWorkerIDs: metaCopy.TargetWorkerIDs,
		}
		s.state.ManagedCerts[domain] = meta
	}
	meta.Domains = domains
	meta.KeyType = keyType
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
	s.markDirtyTablesLocked(tableManagedCerts)
	if !s.persistOrAbortLocked(w, r) {
		return
	}
	s.mu.Unlock()

	respKeyType := info.KeyType
	if respKeyType == "" {
		respKeyType = keyType
	}
	resp := map[string]any{
		"success": true,
		"cert": protocol.ManagedCertInfo{
			Domain:          info.Domain,
			Domains:         domains,
			Email:           finalEmail,
			KeyType:         respKeyType,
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
	certMgr := s.certStore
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
	s.markDirtyTablesLocked(tableManagedCerts)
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
	certMgr := s.certStore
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
	if hasMeta {
		s.mu.Lock()
		var prevMeta *managedCertRecord
		if s.state.ManagedCerts != nil {
			if existing := s.state.ManagedCerts[domain]; existing != nil {
				prevMeta = existing
				delete(s.state.ManagedCerts, domain)
				s.markDirtyTablesLocked(tableManagedCerts)
			}
		}
		if !s.persistOrAbortLocked(w, r) {
			if prevMeta != nil {
				s.mu.Lock()
				if s.state.ManagedCerts == nil {
					s.state.ManagedCerts = make(map[string]*managedCertRecord)
				}
				s.state.ManagedCerts[domain] = prevMeta
				s.mu.Unlock()
			}
			return
		}
		s.mu.Unlock()

		if err := certMgr.DeleteCert(domain); err != nil {
			logging.L(r.Context(), "cert").WarnContext(r.Context(), "cert file delete failed after db commit", "op", "cert.delete", "domain", domain, "err", err.Error())
		}
	} else {
		if err := certMgr.DeleteCert(domain); err != nil {
			writeInternalError(w, r, http.StatusInternalServerError, "cert", "cert.delete", err, "删除证书文件失败", "domain", domain)
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"domain":  domain,
	})
}

func (s *MasterServer) renewDueMasterCerts(ctx context.Context) {
	s.mu.RLock()
	hasAnyProvider := s.hasAnyDNSProviderLocked()
	dnsIssuer := s.dnsIssuer
	certMgr, metaSnap, providerNames, usageChecker := s.snapshotManagedCertMetaLocked()
	s.mu.RUnlock()
	if !hasAnyProvider || certMgr == nil || dnsIssuer == nil {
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
				s.markDirtyTablesLocked(tableManagedCerts)
				if saveErr := s.saveStateLocked(); saveErr != nil {
					logging.L(ctx, "cert").WarnContext(ctx, "cert auto-renew token error persist failed", "op", "cert.auto_renew", "domain", c.Domain, "err", saveErr.Error())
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
		keyType := resolveRenewalKeyType(c.KeyType)
		renewCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		_, err := dnsIssuer.IssueSANWithKeyType(renewCtx, domains, c.Email, keyType, dnsClient, func(line string) {
			logging.L(renewCtx, "cert").InfoContext(renewCtx, line, "op", "cert.auto_renew", "domain", c.Domain)
		})
		cancel()
		if err != nil {
			logging.L(ctx, "cert").WarnContext(ctx, "cert auto-renew failed", "op", "cert.auto_renew", "domain", c.Domain, "days_left", c.DaysLeft, "err", err.Error())
			s.mu.Lock()
			if meta := s.state.ManagedCerts[c.Domain]; meta != nil {
				meta.LastError = err.Error()
				s.markDirtyTablesLocked(tableManagedCerts)
				if saveErr := s.saveStateLocked(); saveErr != nil {
					logging.L(ctx, "cert").WarnContext(ctx, "cert auto-renew error persist failed", "op", "cert.auto_renew", "domain", c.Domain, "err", saveErr.Error())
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
			if meta.KeyType == "" {
				meta.KeyType = keyType
			}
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
			s.markDirtyTablesLocked(tableManagedCerts)
			if err := s.saveStateLocked(); err != nil {
				logging.L(ctx, "cert").WarnContext(ctx, "cert auto-renew persist failed", "op", "cert.auto_renew", "domain", c.Domain, "err", err.Error())
			}
		}
		s.mu.Unlock()
	}
}
