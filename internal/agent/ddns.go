package agent

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cloudflare"
	"github.com/wkwbk/MiHub/internal/agent/dnsprovider"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/logging"
)

func extractWorkerIPs(wk *protocol.WorkerInfo) (ipv4, ipv6 string) {
	if wk == nil {
		return "", ""
	}
	if ip := net.ParseIP(strings.TrimSpace(wk.ReportedPublicIPv4)); ip != nil && ip.To4() != nil {
		ipv4 = ip.To4().String()
	}
	if ip := net.ParseIP(strings.TrimSpace(wk.ReportedPublicIPv6)); ip != nil && ip.To4() == nil {
		ipv6 = ip.String()
	}
	for _, cand := range []string{wk.ReportedPublicHost, wk.PublicHost} {
		if ip := net.ParseIP(strings.TrimSpace(cand)); ip != nil {
			if v4 := ip.To4(); v4 != nil {
				if ipv4 == "" {
					ipv4 = v4.String()
				}
			} else if ipv6 == "" {
				ipv6 = ip.String()
			}
		}
	}
	return ipv4, ipv6
}

func (s *MasterServer) syncWorkerDDNS(ctx context.Context, workerID string, force bool) (*protocol.WorkerDDNSConfig, error) {
	s.mu.RLock()
	wk := s.state.Workers[workerID]
	if wk == nil {
		s.mu.RUnlock()
		return nil, fmt.Errorf("worker not found")
	}
	if wk.DDNS == nil || strings.TrimSpace(wk.DDNS.RecordName) == "" {
		s.mu.RUnlock()
		return nil, fmt.Errorf("worker DDNS recordName is not configured")
	}
	ddnsCopy := *wk.DDNS
	if !ddnsCopy.Enabled && !force {
		s.mu.RUnlock()
		return &ddnsCopy, nil
	}
	ipv4, ipv6 := extractWorkerIPs(wk)
	_, _, _, client, _, err := s.resolveDNSProviderClientLocked(ddnsCopy.ProviderID, true)
	s.mu.RUnlock()

	if err != nil {
		s.recordWorkerDDNSError(workerID, err.Error())
		return nil, err
	}
	if ipv4 == "" && ipv6 == "" {
		msg := "worker has no detected public IPv4/IPv6 address yet"
		s.recordWorkerDDNSError(workerID, msg)
		return nil, fmt.Errorf("%s", msg)
	}

	recordName := strings.TrimSuffix(strings.TrimSpace(ddnsCopy.RecordName), ".")
	zoneID := strings.TrimSpace(ddnsCopy.ZoneID)
	if zoneID == "" {
		zones, zErr := client.ListZones(ctx)
		if zErr != nil {
			s.recordWorkerDDNSError(workerID, zErr.Error())
			return nil, zErr
		}
		z, matchErr := dnsprovider.MatchBestZone(zones, recordName)
		if matchErr != nil {
			s.recordWorkerDDNSError(workerID, matchErr.Error())
			return nil, matchErr
		}
		zoneID = z.ID
	}

	ttl := ddnsCopy.TTL
	if ttl <= 0 {
		ttl = 60
	}
	proxied := ddnsCopy.Proxied

	needV4 := ipv4 != "" && (force || ipv4 != ddnsCopy.LastSyncedIP)
	needV6 := ipv6 != "" && (force || ipv6 != ddnsCopy.LastSyncedIPv6)
	if !needV4 && !needV6 {
		return &ddnsCopy, nil
	}

	var syncErr error
	if needV4 {
		var p *bool
		if client.ProviderType() == dnsprovider.TypeCloudflare {
			p = boolPtr(proxied)
		}
		if _, _, err := client.UpsertDNSRecord(ctx, zoneID, cloudflare.DNSRecord{
			Type:    "A",
			Name:    recordName,
			Content: ipv4,
			TTL:     ttl,
			Proxied: p,
		}); err != nil {
			syncErr = err
		} else {
			ddnsCopy.LastSyncedIP = ipv4
		}
	}
	if syncErr == nil && needV6 {
		var p *bool
		if client.ProviderType() == dnsprovider.TypeCloudflare {
			p = boolPtr(proxied)
		}
		if _, _, err := client.UpsertDNSRecord(ctx, zoneID, cloudflare.DNSRecord{
			Type:    "AAAA",
			Name:    recordName,
			Content: ipv6,
			TTL:     ttl,
			Proxied: p,
		}); err != nil {
			syncErr = err
		} else {
			ddnsCopy.LastSyncedIPv6 = ipv6
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	s.mu.Lock()
	if cur := s.state.Workers[workerID]; cur != nil && cur.DDNS != nil {
		cur.DDNS.ZoneID = zoneID
		cur.DDNS.LastSyncedIP = ddnsCopy.LastSyncedIP
		cur.DDNS.LastSyncedIPv6 = ddnsCopy.LastSyncedIPv6
		if syncErr != nil {
			cur.DDNS.LastError = syncErr.Error()
		} else {
			cur.DDNS.LastError = ""
			cur.DDNS.LastSyncedAt = nowStr
		}
		ddnsCopy = *cur.DDNS
		if s.dirtyWorkers != nil {
			s.dirtyWorkers[workerID] = true
		}
		s.markDirtyTablesLocked(tableWorkers)
		if err := s.saveStateLocked(); err != nil {
			logging.Module("agent").Error("persist worker ddns sync state failed", "op", "ddns.persist_sync", "worker_id", workerID, "err", err.Error())
		}
	}
	s.mu.Unlock()
	s.publishPanelEvent(panelTopicWorkers)

	if syncErr != nil {
		return nil, syncErr
	}
	return &ddnsCopy, nil
}

func (s *MasterServer) recordWorkerDDNSError(workerID, errMsg string) {
	s.mu.Lock()
	if cur := s.state.Workers[workerID]; cur != nil && cur.DDNS != nil {
		cur.DDNS.LastError = strings.TrimSpace(errMsg)
		if s.dirtyWorkers != nil {
			s.dirtyWorkers[workerID] = true
		}
		s.markDirtyTablesLocked(tableWorkers)
		if err := s.saveStateLocked(); err != nil {
			logging.Module("agent").Error("persist worker ddns error state failed", "op", "ddns.persist_error", "worker_id", workerID, "err", err.Error())
		}
	}
	s.mu.Unlock()
}

func (s *MasterServer) maybeTriggerWorkerDDNSLocked(wk *protocol.WorkerInfo, now time.Time) {
	if wk == nil || wk.DDNS == nil || !wk.DDNS.Enabled || strings.TrimSpace(wk.DDNS.RecordName) == "" {
		return
	}
	ipv4, ipv6 := extractWorkerIPs(wk)
	if ipv4 == "" && ipv6 == "" {
		return
	}
	needV4 := ipv4 != "" && ipv4 != wk.DDNS.LastSyncedIP
	needV6 := ipv6 != "" && ipv6 != wk.DDNS.LastSyncedIPv6
	if !needV4 && !needV6 {
		return
	}
	if s.ddnsLastAttempt == nil {
		s.ddnsLastAttempt = make(map[string]time.Time)
	}
	if last, ok := s.ddnsLastAttempt[wk.ID]; ok && now.Sub(last) < 60*time.Second {
		return
	}
	s.ddnsLastAttempt[wk.ID] = now

	wid := wk.ID
	s.launchBackgroundTaskLocked(25*time.Second, func(ctx context.Context) {
		if _, err := s.syncWorkerDDNS(ctx, wid, false); err != nil {
			logging.L(ctx, "dns").WarnContext(ctx, "worker ddns auto-sync failed", "op", "dns.ddns_auto_sync", "worker_id", wid, "err", err.Error())
		}
	})
}

func (s *MasterServer) handleWorkerDDNS(w http.ResponseWriter, r *http.Request, workerID, action string) {
	if action == "sync" {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		ddns, err := s.syncWorkerDDNS(ctx, workerID, true)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"ddns":    ddns,
		})
		return
	}

	if action != "" {
		writeError(w, http.StatusNotFound, "unknown worker ddns endpoint")
		return
	}

	switch r.Method {
	case http.MethodPut:
		var req protocol.WorkerDDNSConfig
		if !decodeJSON(w, r, &req) {
			return
		}
		req.RecordName = strings.TrimSuffix(strings.TrimSpace(req.RecordName), ".")
		req.ProviderID = strings.TrimSpace(req.ProviderID)
		req.ZoneID = strings.TrimSpace(req.ZoneID)
		if req.Enabled && req.RecordName == "" {
			writeError(w, http.StatusBadRequest, "recordName is required when DDNS is enabled")
			return
		}

		s.mu.Lock()
		wk, exists := s.state.Workers[workerID]
		if !exists || wk == nil {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "worker not found")
			return
		}
		if wk.DDNS != nil {
			req.LastSyncedIP = wk.DDNS.LastSyncedIP
			req.LastSyncedIPv6 = wk.DDNS.LastSyncedIPv6
			req.LastSyncedAt = wk.DDNS.LastSyncedAt
		}
		cp := req
		wk.DDNS = &cp
		if s.dirtyWorkers != nil {
			s.dirtyWorkers[workerID] = true
		}
		s.markDirtyTablesLocked(tableWorkers)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()
		s.publishPanelEvent(panelTopicWorkers)
		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"ddns":    cp,
		})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
