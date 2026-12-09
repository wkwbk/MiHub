package agent

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *MasterServer) loadStateFromDB(ctx context.Context) error {
	if s.store == nil || s.store.Reader == nil {
		return nil
	}
	r := s.store.Reader

	digests := make(map[string]map[string]string, 13)
	setDigest := func(table, key, d string) {
		m := digests[table]
		if m == nil {
			m = make(map[string]string)
			digests[table] = m
		}
		m[key] = d
	}

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_workers`, func(id string, raw []byte) error {
		var item protocol.WorkerInfo
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		item.WSConnected = false
		s.state.Workers[id] = &item
		setDigest("agent_workers", id, digestWorkerRow(item.Name, item.Region, item.PublicHost, boolToInt(item.Online), workerLastSeenStr(item.LastSeen), string(raw)))
		return nil
	}); err != nil {
		return err
	}

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_inbounds`, func(id string, raw []byte) error {
		var item protocol.InboundSpec
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		s.state.Inbounds[id] = &item
		setDigest("agent_inbounds", id, digestInboundRow(item.WorkerID, item.Protocol, item.Port, boolToInt(item.Enabled), string(raw)))
		return nil
	}); err != nil {
		return err
	}

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_users`, func(id string, raw []byte) error {
		var item protocol.UserSpec
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		s.state.Users[id] = &item
		setDigest("agent_users", id, digestFlagJSONRow(boolToInt(item.Enable), string(raw)))
		return nil
	}); err != nil {
		return err
	}

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_hosts`, func(id string, raw []byte) error {
		var item protocol.HostOverrideSpec
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		s.state.Hosts[id] = &item
		setDigest("agent_hosts", id, digestFlagJSONRow(boolToInt(item.Enabled), string(raw)))
		return nil
	}); err != nil {
		return err
	}

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_global_outbounds`, func(id string, raw []byte) error {
		var item protocol.GlobalOutboundSpec
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		s.state.GlobalOutbounds[id] = &item
		setDigest("agent_global_outbounds", id, digestFlagJSONRow(boolToInt(item.Enabled), string(raw)))
		return nil
	}); err != nil {
		return err
	}

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_routing_profiles`, func(id string, raw []byte) error {
		var item protocol.RoutingProfileSpec
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		s.state.RoutingProfiles[id] = &item
		setDigest("agent_routing_profiles", id, digestFlagJSONRow(boolToInt(item.Enabled), string(raw)))
		return nil
	}); err != nil {
		return err
	}

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_balancers`, func(id string, raw []byte) error {
		var item protocol.BalancerSpec
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		s.state.Balancers[id] = &item
		setDigest("agent_balancers", id, digestFlagJSONRow(boolToInt(item.Enabled), string(raw)))
		return nil
	}); err != nil {
		return err
	}

	// agent_worker_state
	wsRows, err := r.QueryContext(ctx, `SELECT worker_id, config_version, default_outbound, outbounds_json, rules_json FROM agent_worker_state`)
	if err != nil {
		return err
	}
	for wsRows.Next() {
		var wid, defOut, outJSON, rulesJSON string
		var ver int64
		if err := wsRows.Scan(&wid, &ver, &defOut, &outJSON, &rulesJSON); err != nil {
			wsRows.Close()
			return err
		}
		if ver > 0 {
			s.state.Versions[wid] = ver
		}
		if defOut != "" {
			s.state.WorkerDefaultOutbound[wid] = defOut
		}
		var outbounds []protocol.OutboundSpec
		if err := json.Unmarshal([]byte(outJSON), &outbounds); err == nil && len(outbounds) > 0 {
			s.state.Outbounds[wid] = outbounds
		}
		var rules []protocol.RoutingRuleSpec
		if err := json.Unmarshal([]byte(rulesJSON), &rules); err == nil && len(rules) > 0 {
			s.state.Rules[wid] = rules
		}
		setDigest("agent_worker_state", wid, digestWorkerStateRow(ver, defOut, outJSON, rulesJSON))
	}
	if err := wsRows.Err(); err != nil {
		wsRows.Close()
		return err
	}
	wsRows.Close()

	// agent_dns_providers
	dpRows, err := r.QueryContext(ctx, `SELECT id, name, type, config_json, is_default, created_at, updated_at FROM agent_dns_providers`)
	if err != nil {
		return err
	}
	for dpRows.Next() {
		var id, name, pType, configJSON, createdAt, updatedAt string
		var isDefaultInt int
		if err := dpRows.Scan(&id, &name, &pType, &configJSON, &isDefaultInt, &createdAt, &updatedAt); err != nil {
			dpRows.Close()
			return err
		}
		var cfg dnsProviderConfig
		_ = json.Unmarshal([]byte(configJSON), &cfg)
		if pType == "" {
			pType = dnsProviderTypeCloudflare
		}
		s.state.DNSProviders[id] = &dnsProviderRecord{
			ID:        id,
			Name:      name,
			Type:      pType,
			Config:    cfg,
			IsDefault: isDefaultInt != 0,
			CreatedAt: createdAt,
			UpdatedAt: updatedAt,
		}
		setDigest("agent_dns_providers", id, digestDNSProviderRow(name, pType, configJSON, isDefaultInt, createdAt, updatedAt))
	}
	if err := dpRows.Err(); err != nil {
		dpRows.Close()
		return err
	}
	dpRows.Close()

	// agent_managed_certs
	certRows, err := r.QueryContext(ctx, `SELECT domain, email, method, target_worker_ids_json, updated_at, san_domains_json, auto_renew, last_error, dns_provider_id, auto_sync_new_workers FROM agent_managed_certs`)
	if err != nil {
		return err
	}
	for certRows.Next() {
		var domain, email, method, targetsJSON, updatedAt, sanJSON, lastError, dnsProviderID string
		var autoRenewInt, autoSyncInt int
		if err := certRows.Scan(&domain, &email, &method, &targetsJSON, &updatedAt, &sanJSON, &autoRenewInt, &lastError, &dnsProviderID, &autoSyncInt); err != nil {
			certRows.Close()
			return err
		}
		var targets []string
		_ = json.Unmarshal([]byte(targetsJSON), &targets)
		var domains []string
		_ = json.Unmarshal([]byte(sanJSON), &domains)
		autoRenewVal := autoRenewInt != 0
		s.state.ManagedCerts[domain] = &managedCertRecord{
			Domain:             domain,
			Domains:            domains,
			Email:              email,
			Method:             method,
			DNSProviderID:      dnsProviderID,
			AutoRenew:          &autoRenewVal,
			AutoSyncNewWorkers: autoSyncInt != 0,
			LastError:          lastError,
			UpdatedAt:          updatedAt,
			TargetWorkerIDs:    targets,
		}
		setDigest("agent_managed_certs", domain, digestManagedCertRow(email, method, targetsJSON, updatedAt, sanJSON, autoRenewInt, lastError, dnsProviderID, autoSyncInt))
	}
	if err := certRows.Err(); err != nil {
		certRows.Close()
		return err
	}
	certRows.Close()

	// agent_kv_config
	kvRows, err := r.QueryContext(ctx, `SELECT key, value_json FROM agent_kv_config`)
	if err != nil {
		return err
	}
	for kvRows.Next() {
		var k, v string
		if err := kvRows.Scan(&k, &v); err != nil {
			kvRows.Close()
			return err
		}
		switch k {
		case "observatory":
			var obs protocol.ObservatoryConfig
			if err := json.Unmarshal([]byte(v), &obs); err == nil {
				s.state.Observatory = &obs
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "cloudflare":
			var cf cloudflareState
			if err := json.Unmarshal([]byte(v), &cf); err == nil {
				s.state.Cloudflare = &cf
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "notify":
			var nf notify.Config
			if err := json.Unmarshal([]byte(v), &nf); err == nil {
				s.state.Notify = &nf
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "revoked_workers":
			var revoked map[string]int64
			if err := json.Unmarshal([]byte(v), &revoked); err == nil && revoked != nil {
				s.state.RevokedWorkers = revoked
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "pending_cert_syncs":
			var pending map[string][]string
			if err := json.Unmarshal([]byte(v), &pending); err == nil && pending != nil {
				s.pendingCertSyncDomains = pending
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "worker_groups":
			var groups []string
			if err := json.Unmarshal([]byte(v), &groups); err == nil {
				s.state.WorkerGroups = normalizeWorkerGroups(groups)
				setDigest("agent_kv_config", k, digestString(v))
			}
		}
	}
	if err := kvRows.Err(); err != nil {
		kvRows.Close()
		return err
	}
	kvRows.Close()

	// agent_traffic_history
	thRows, err := r.QueryContext(ctx, `SELECT worker_id, hour, up, down FROM agent_traffic_history ORDER BY worker_id, hour ASC`)
	if err != nil {
		return err
	}
	for thRows.Next() {
		var wid, hour string
		var up, down int64
		if err := thRows.Scan(&wid, &hour, &up, &down); err != nil {
			thRows.Close()
			return err
		}
		s.state.TrafficHistory[wid] = append(s.state.TrafficHistory[wid], protocol.TrafficBucket{
			Hour: hour,
			Up:   up,
			Down: down,
		})
	}
	if err := thRows.Err(); err != nil {
		thRows.Close()
		return err
	}
	thRows.Close()
	trafficBuckets := make(map[string]map[string]protocol.TrafficCounter, len(s.state.TrafficHistory))
	for wid, buckets := range s.state.TrafficHistory {
		setDigest("agent_traffic_history", wid, digestTrafficHistory(buckets))
		bm := make(map[string]protocol.TrafficCounter, len(buckets))
		for _, b := range buckets {
			bm[b.Hour] = protocol.TrafficCounter{Up: b.Up, Down: b.Down}
		}
		trafficBuckets[wid] = bm
	}

	// agent_netdiag_history
	nhRows, err := r.QueryContext(ctx, `SELECT worker_id, data_json FROM agent_netdiag_history ORDER BY worker_id, tested_at ASC`)
	if err != nil {
		return err
	}
	for nhRows.Next() {
		var wid, dataJSON string
		if err := nhRows.Scan(&wid, &dataJSON); err != nil {
			nhRows.Close()
			return err
		}
		var pt protocol.NetDiagHistoryPoint
		if err := json.Unmarshal([]byte(dataJSON), &pt); err == nil {
			s.state.NetDiagHistory[wid] = append(s.state.NetDiagHistory[wid], pt)
		}
	}
	if err := nhRows.Err(); err != nil {
		nhRows.Close()
		return err
	}
	nhRows.Close()
	for wid, pts := range s.state.NetDiagHistory {
		setDigest("agent_netdiag_history", wid, digestNetDiagPoints(pts))
	}

	s.persistMu.Lock()
	s.persistedDigests = digests
	s.persistedTrafficBuckets = trafficBuckets
	s.persistMu.Unlock()

	return nil
}

func loadJSONEntityTable(ctx context.Context, r *sql.DB, query string, onRow func(id string, raw []byte) error) error {
	rows, err := r.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		if err := onRow(id, []byte(raw)); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *MasterServer) loadState() {
	ctx := context.Background()
	if err := s.loadStateFromDB(ctx); err != nil {
		log.Printf("[master] warn: load state from SQLite failed: %v", err)
		return
	}

	if s.migrateLegacyCloudflareProviderLocked() {
		if err := s.saveStateLocked(); err != nil {
			log.Printf("[master] warn: persist migrated Cloudflare DNS provider failed: %v", err)
		}
	}

	for _, ib := range s.state.Inbounds {
		if ib != nil && isInternalRelayInbound(ib) {
			s.hydrateShareLinksLocked(ib)
		}
	}
}

func (s *MasterServer) clearDirtyMapsLocked() {
	if s.dirtyWorkers != nil {
		clear(s.dirtyWorkers)
	}
	if s.dirtyInbounds != nil {
		clear(s.dirtyInbounds)
	}
	if s.dirtyUsers != nil {
		clear(s.dirtyUsers)
	}
	if s.dirtyTrafficWorkers != nil {
		clear(s.dirtyTrafficWorkers)
	}
	if s.dirtyNetDiagWorkers != nil {
		clear(s.dirtyNetDiagWorkers)
	}
}

func (s *MasterServer) saveStateWithContextLocked(ctx context.Context) (int, int, error) {
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	synced, removed, err := s.persistAllStateToDBLocked(context.Background())
	if err != nil {
		log.Printf("[master] error: save state to SQLite failed: %v", err)
		return 0, 0, err
	}
	s.clearDirtyMapsLocked()
	s.notifyAllPendingConfigPushesLocked()
	s.publishPanelEvent(panelTopicAll)
	if ctx != nil {
		if res, ok := ctx.Value(nodeSyncResultCtxKey{}).(*NodeSyncResult); ok && res != nil {
			res.Synced += synced
			res.Removed += removed
		}
	}
	return synced, removed, nil
}

func (s *MasterServer) saveStateLocked() error {
	_, _, err := s.saveStateWithContextLocked(context.Background())
	return err
}

func (s *MasterServer) persistOrAbortLocked(w http.ResponseWriter, r *http.Request) bool {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if _, _, err := s.saveStateWithContextLocked(ctx); err != nil {
		s.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "failed to persist state")
		return false
	}
	return true
}

func workerLastSeenStr(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

type digestHasher struct {
	h      hash.Hash
	sum    [sha256.Size]byte
	hexBuf [sha256.Size * 2]byte
	lenBuf [8]byte
}

func newDigestHasher() *digestHasher {
	return &digestHasher{h: sha256.New()}
}

func (d *digestHasher) digestStrings(parts ...string) string {
	d.h.Reset()
	for _, p := range parts {
		l := uint64(len(p))
		d.lenBuf[0] = byte(l)
		d.lenBuf[1] = byte(l >> 8)
		d.lenBuf[2] = byte(l >> 16)
		d.lenBuf[3] = byte(l >> 24)
		d.lenBuf[4] = byte(l >> 32)
		d.lenBuf[5] = byte(l >> 40)
		d.lenBuf[6] = byte(l >> 48)
		d.lenBuf[7] = byte(l >> 56)
		_, _ = d.h.Write(d.lenBuf[:])
		_, _ = d.h.Write([]byte(p))
	}
	sum := d.h.Sum(d.sum[:0])
	hex.Encode(d.hexBuf[:], sum)
	return string(d.hexBuf[:])
}

func digestString(parts ...string) string {
	return newDigestHasher().digestStrings(parts...)
}

func digestWorkerRow(name, region, publicHost string, online int, lastSeen, data string) string {
	return digestString(name, region, publicHost, strconv.Itoa(online), lastSeen, data)
}

func digestInboundRow(workerID, proto string, port, enabled int, data string) string {
	return digestString(workerID, proto, strconv.Itoa(port), strconv.Itoa(enabled), data)
}

func digestFlagJSONRow(enabled int, data string) string {
	return digestString(strconv.Itoa(enabled), data)
}

func digestWorkerStateRow(ver int64, defOut, outJSON, rulesJSON string) string {
	return digestString(strconv.FormatInt(ver, 10), defOut, outJSON, rulesJSON)
}

func digestDNSProviderRow(name, providerType, configJSON string, isDefault int, createdAt, updatedAt string) string {
	return digestString(name, providerType, configJSON, strconv.Itoa(isDefault), createdAt, updatedAt)
}

func digestManagedCertRow(email, method, targetsJSON, updatedAt, sanJSON string, autoRenewInt int, lastError, dnsProviderID string, autoSyncInt int) string {
	return digestString(email, method, targetsJSON, updatedAt, sanJSON, strconv.Itoa(autoRenewInt), lastError, dnsProviderID, strconv.Itoa(autoSyncInt))
}

func digestTrafficHistory(buckets []protocol.TrafficBucket) string {
	h := sha256.New()
	var buf [64]byte
	var sum [sha256.Size]byte
	var hexBuf [sha256.Size * 2]byte
	sep := []byte{0}
	nl := []byte{'\n'}
	for _, b := range buckets {
		_, _ = h.Write([]byte(b.Hour))
		_, _ = h.Write(sep)
		bUp := strconv.AppendInt(buf[:0], b.Up, 10)
		_, _ = h.Write(bUp)
		_, _ = h.Write(sep)
		bDown := strconv.AppendInt(buf[:0], b.Down, 10)
		_, _ = h.Write(bDown)
		_, _ = h.Write(nl)
	}
	hex.Encode(hexBuf[:], h.Sum(sum[:0]))
	return string(hexBuf[:])
}

func digestNetDiagPoints(points []protocol.NetDiagHistoryPoint) string {
	h := sha256.New()
	var buf [64]byte
	var lenBuf [8]byte
	var sum [sha256.Size]byte
	var hexBuf [sha256.Size * 2]byte
	writePart := func(s string) {
		l := uint64(len(s))
		lenBuf[0] = byte(l)
		lenBuf[1] = byte(l >> 8)
		lenBuf[2] = byte(l >> 16)
		lenBuf[3] = byte(l >> 24)
		lenBuf[4] = byte(l >> 32)
		lenBuf[5] = byte(l >> 40)
		lenBuf[6] = byte(l >> 48)
		lenBuf[7] = byte(l >> 56)
		_, _ = h.Write(lenBuf[:])
		_, _ = h.Write([]byte(s))
	}
	var keys []string
	for _, pt := range points {
		writePart(pt.TestedAt)
		if len(pt.Latencies) == 0 {
			writePart("0")
			continue
		}
		keys = keys[:0]
		for k := range pt.Latencies {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		writePart(string(strconv.AppendInt(buf[:0], int64(len(keys)), 10)))
		for _, k := range keys {
			writePart(k)
			writePart(string(strconv.AppendInt(buf[:0], pt.Latencies[k], 10)))
		}
	}
	hex.Encode(hexBuf[:], h.Sum(sum[:0]))
	return string(hexBuf[:])
}

func sortedRemovedKeys(prev, next map[string]string) []string {
	var removed []string
	for k := range prev {
		if _, ok := next[k]; !ok {
			removed = append(removed, k)
		}
	}
	sort.Strings(removed)
	return removed
}

func deleteRowsByKeyInTx(ctx context.Context, tx *sql.Tx, table, keyCol string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	const chunkSize = 200
	for start := 0; start < len(keys); start += chunkSize {
		end := start + chunkSize
		if end > len(keys) {
			end = len(keys)
		}
		chunk := keys[start:end]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, k := range chunk {
			args[i] = k
		}
		query := fmt.Sprintf("DELETE FROM %s WHERE %s IN (%s)", table, keyCol, placeholders)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *MasterServer) persistAllStateToDBLocked(ctx context.Context) (int, int, error) {
	if s.store == nil {
		return 0, 0, nil
	}

	nextDigests := map[string]map[string]string{
		"agent_workers":          make(map[string]string),
		"agent_inbounds":         make(map[string]string),
		"agent_users":            make(map[string]string),
		"agent_hosts":            make(map[string]string),
		"agent_global_outbounds": make(map[string]string),
		"agent_routing_profiles": make(map[string]string),
		"agent_balancers":        make(map[string]string),
		"agent_worker_state":     make(map[string]string),
		"agent_dns_providers":    make(map[string]string),
		"agent_managed_certs":    make(map[string]string),
		"agent_kv_config":        make(map[string]string),
		"agent_traffic_history":  make(map[string]string),
		"agent_netdiag_history":  make(map[string]string),
	}

	dh := newDigestHasher()
	prevDigests := s.persistedDigests
	prevDigest := func(table, key string) string {
		if prevDigests == nil || prevDigests[table] == nil {
			return ""
		}
		return prevDigests[table][key]
	}

	var upsertedWorkers []workerFlushItem
	workerIDs := make([]string, 0, len(s.state.Workers))
	for id, wk := range s.state.Workers {
		if wk != nil {
			workerIDs = append(workerIDs, id)
		}
	}
	sort.Strings(workerIDs)
	for _, id := range workerIDs {
		wk := s.state.Workers[id]
		raw, err := json.Marshal(wk)
		if err != nil {
			return 0, 0, err
		}
		lastSeenStr := workerLastSeenStr(wk.LastSeen)
		var lastSeen any
		if lastSeenStr != "" {
			lastSeen = lastSeenStr
		}
		onlineInt := boolToInt(wk.Online)
		d := dh.digestStrings(wk.Name, wk.Region, wk.PublicHost, strconv.Itoa(onlineInt), lastSeenStr, string(raw))
		nextDigests["agent_workers"][id] = d
		if prevDigest("agent_workers", id) != d {
			upsertedWorkers = append(upsertedWorkers, workerFlushItem{
				id: id, name: wk.Name, region: wk.Region, host: wk.PublicHost,
				online: onlineInt, lastSeen: lastSeen, lastSeenStr: lastSeenStr, data: string(raw),
			})
		}
	}
	deletedWorkers := sortedRemovedKeys(prevDigests["agent_workers"], nextDigests["agent_workers"])

	var upsertedInbounds []inboundFlushItem
	inboundIDs := make([]string, 0, len(s.state.Inbounds))
	for id, ib := range s.state.Inbounds {
		if ib != nil {
			inboundIDs = append(inboundIDs, id)
		}
	}
	sort.Strings(inboundIDs)
	for _, id := range inboundIDs {
		ib := s.state.Inbounds[id]
		raw, err := json.Marshal(ib)
		if err != nil {
			return 0, 0, err
		}
		enabledInt := boolToInt(ib.Enabled)
		d := dh.digestStrings(ib.WorkerID, ib.Protocol, strconv.Itoa(ib.Port), strconv.Itoa(enabledInt), string(raw))
		nextDigests["agent_inbounds"][id] = d
		if prevDigest("agent_inbounds", id) != d {
			upsertedInbounds = append(upsertedInbounds, inboundFlushItem{
				id: id, workerID: ib.WorkerID, protocol: ib.Protocol,
				port: ib.Port, enabled: enabledInt, data: string(raw),
			})
		}
	}
	deletedInbounds := sortedRemovedKeys(prevDigests["agent_inbounds"], nextDigests["agent_inbounds"])

	var upsertedUsers []userFlushItem
	userIDs := make([]string, 0, len(s.state.Users))
	for id, u := range s.state.Users {
		if u != nil {
			userIDs = append(userIDs, id)
		}
	}
	sort.Strings(userIDs)
	for _, id := range userIDs {
		u := s.state.Users[id]
		raw, err := json.Marshal(u)
		if err != nil {
			return 0, 0, err
		}
		enabledInt := boolToInt(u.Enable)
		d := dh.digestStrings(strconv.Itoa(enabledInt), string(raw))
		nextDigests["agent_users"][id] = d
		if prevDigest("agent_users", id) != d {
			upsertedUsers = append(upsertedUsers, userFlushItem{id: id, enabled: enabledInt, data: string(raw)})
		}
	}
	deletedUsers := sortedRemovedKeys(prevDigests["agent_users"], nextDigests["agent_users"])

	type flagJSONRow struct {
		id      string
		enabled int
		data    string
	}
	collectFlagJSON := func(table string, items map[string]any, enabledFn func(any) int) ([]flagJSONRow, []string, error) {
		ids := make([]string, 0, len(items))
		for id := range items {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		var upserts []flagJSONRow
		for _, id := range ids {
			raw, err := json.Marshal(items[id])
			if err != nil {
				return nil, nil, err
			}
			en := enabledFn(items[id])
			d := dh.digestStrings(strconv.Itoa(en), string(raw))
			nextDigests[table][id] = d
			if prevDigest(table, id) != d {
				upserts = append(upserts, flagJSONRow{id: id, enabled: en, data: string(raw)})
			}
		}
		return upserts, sortedRemovedKeys(prevDigests[table], nextDigests[table]), nil
	}

	hostMap := make(map[string]any, len(s.state.Hosts))
	for id, h := range s.state.Hosts {
		if h != nil {
			hostMap[id] = h
		}
	}
	upsertedHosts, deletedHosts, err := collectFlagJSON("agent_hosts", hostMap, func(v any) int {
		return boolToInt(v.(*protocol.HostOverrideSpec).Enabled)
	})
	if err != nil {
		return 0, 0, err
	}

	goMap := make(map[string]any, len(s.state.GlobalOutbounds))
	for id, g := range s.state.GlobalOutbounds {
		if g != nil {
			goMap[id] = g
		}
	}
	upsertedGlobalOutbounds, deletedGlobalOutbounds, err := collectFlagJSON("agent_global_outbounds", goMap, func(v any) int {
		return boolToInt(v.(*protocol.GlobalOutboundSpec).Enabled)
	})
	if err != nil {
		return 0, 0, err
	}

	rpMap := make(map[string]any, len(s.state.RoutingProfiles))
	for id, rp := range s.state.RoutingProfiles {
		if rp != nil {
			rpMap[id] = rp
		}
	}
	upsertedRoutingProfiles, deletedRoutingProfiles, err := collectFlagJSON("agent_routing_profiles", rpMap, func(v any) int {
		return boolToInt(v.(*protocol.RoutingProfileSpec).Enabled)
	})
	if err != nil {
		return 0, 0, err
	}

	balMap := make(map[string]any, len(s.state.Balancers))
	for id, b := range s.state.Balancers {
		if b != nil {
			balMap[id] = b
		}
	}
	upsertedBalancers, deletedBalancers, err := collectFlagJSON("agent_balancers", balMap, func(v any) int {
		return boolToInt(v.(*protocol.BalancerSpec).Enabled)
	})
	if err != nil {
		return 0, 0, err
	}

	type workerStateRow struct {
		workerID  string
		ver       int64
		defOut    string
		outJSON   string
		rulesJSON string
	}
	workerStateIDsSet := make(map[string]struct{})
	for wid := range s.state.Versions {
		workerStateIDsSet[wid] = struct{}{}
	}
	for wid := range s.state.WorkerDefaultOutbound {
		workerStateIDsSet[wid] = struct{}{}
	}
	for wid := range s.state.Outbounds {
		workerStateIDsSet[wid] = struct{}{}
	}
	for wid := range s.state.Rules {
		workerStateIDsSet[wid] = struct{}{}
	}
	workerStateIDs := make([]string, 0, len(workerStateIDsSet))
	for wid := range workerStateIDsSet {
		workerStateIDs = append(workerStateIDs, wid)
	}
	sort.Strings(workerStateIDs)
	var upsertedWorkerStates []workerStateRow
	for _, wid := range workerStateIDs {
		outbounds := s.state.Outbounds[wid]
		if outbounds == nil {
			outbounds = []protocol.OutboundSpec{}
		}
		rules := s.state.Rules[wid]
		if rules == nil {
			rules = []protocol.RoutingRuleSpec{}
		}
		outJSON, err := json.Marshal(outbounds)
		if err != nil {
			return 0, 0, err
		}
		rulesJSON, err := json.Marshal(rules)
		if err != nil {
			return 0, 0, err
		}
		ver := s.state.Versions[wid]
		defOut := s.state.WorkerDefaultOutbound[wid]
		d := dh.digestStrings(strconv.FormatInt(ver, 10), defOut, string(outJSON), string(rulesJSON))
		nextDigests["agent_worker_state"][wid] = d
		if prevDigest("agent_worker_state", wid) != d {
			upsertedWorkerStates = append(upsertedWorkerStates, workerStateRow{
				workerID: wid, ver: ver, defOut: defOut, outJSON: string(outJSON), rulesJSON: string(rulesJSON),
			})
		}
	}
	deletedWorkerStates := sortedRemovedKeys(prevDigests["agent_worker_state"], nextDigests["agent_worker_state"])

	type dnsProviderRow struct {
		id           string
		name         string
		providerType string
		configJSON   string
		isDefault    int
		createdAt    string
		updatedAt    string
	}
	providerIDs := make([]string, 0, len(s.state.DNSProviders))
	for id, rec := range s.state.DNSProviders {
		if rec != nil {
			providerIDs = append(providerIDs, id)
		}
	}
	sort.Strings(providerIDs)
	var upsertedDNSProviders []dnsProviderRow
	for _, id := range providerIDs {
		rec := s.state.DNSProviders[id]
		pType := rec.Type
		if pType == "" {
			pType = dnsProviderTypeCloudflare
		}
		cfgRaw, err := json.Marshal(rec.Config)
		if err != nil {
			return 0, 0, err
		}
		isDefaultInt := boolToInt(rec.IsDefault)
		d := dh.digestStrings(rec.Name, pType, string(cfgRaw), strconv.Itoa(isDefaultInt), rec.CreatedAt, rec.UpdatedAt)
		nextDigests["agent_dns_providers"][id] = d
		if prevDigest("agent_dns_providers", id) != d {
			upsertedDNSProviders = append(upsertedDNSProviders, dnsProviderRow{
				id: id, name: rec.Name, providerType: pType, configJSON: string(cfgRaw),
				isDefault: isDefaultInt, createdAt: rec.CreatedAt, updatedAt: rec.UpdatedAt,
			})
		}
	}
	deletedDNSProviders := sortedRemovedKeys(prevDigests["agent_dns_providers"], nextDigests["agent_dns_providers"])

	type managedCertRow struct {
		domain        string
		email         string
		method        string
		targetsJSON   string
		updatedAt     string
		sanJSON       string
		autoRenew     int
		autoSync      int
		lastError     string
		dnsProviderID string
	}
	certDomains := make([]string, 0, len(s.state.ManagedCerts))
	for domain, rec := range s.state.ManagedCerts {
		if rec != nil {
			certDomains = append(certDomains, domain)
		}
	}
	sort.Strings(certDomains)
	var upsertedCerts []managedCertRow
	for _, domain := range certDomains {
		rec := s.state.ManagedCerts[domain]
		targets := rec.TargetWorkerIDs
		if targets == nil {
			targets = []string{}
		}
		targetsJSON, err := json.Marshal(targets)
		if err != nil {
			return 0, 0, err
		}
		domains := rec.Domains
		if domains == nil {
			domains = []string{}
		}
		sanJSON, err := json.Marshal(domains)
		if err != nil {
			return 0, 0, err
		}
		autoRenewInt := 0
		if rec.autoRenewEnabled() {
			autoRenewInt = 1
		}
		autoSyncInt := boolToInt(rec.AutoSyncNewWorkers)
		d := dh.digestStrings(rec.Email, rec.Method, string(targetsJSON), rec.UpdatedAt, string(sanJSON), strconv.Itoa(autoRenewInt), rec.LastError, rec.DNSProviderID, strconv.Itoa(autoSyncInt))
		nextDigests["agent_managed_certs"][domain] = d
		if prevDigest("agent_managed_certs", domain) != d {
			upsertedCerts = append(upsertedCerts, managedCertRow{
				domain: domain, email: rec.Email, method: rec.Method, targetsJSON: string(targetsJSON), updatedAt: rec.UpdatedAt,
				sanJSON: string(sanJSON), autoRenew: autoRenewInt, autoSync: autoSyncInt, lastError: rec.LastError, dnsProviderID: rec.DNSProviderID,
			})
		}
	}
	deletedCerts := sortedRemovedKeys(prevDigests["agent_managed_certs"], nextDigests["agent_managed_certs"])

	type kvRow struct {
		key string
		val string
	}
	var upsertedKV []kvRow
	addKV := func(key string, obj any) error {
		raw, err := json.Marshal(obj)
		if err != nil {
			return err
		}
		valStr := string(raw)
		d := dh.digestStrings(valStr)
		nextDigests["agent_kv_config"][key] = d
		if prevDigest("agent_kv_config", key) != d {
			upsertedKV = append(upsertedKV, kvRow{key: key, val: valStr})
		}
		return nil
	}
	if s.state.Observatory != nil {
		if err := addKV("observatory", s.state.Observatory); err != nil {
			return 0, 0, err
		}
	}
	if s.state.Cloudflare != nil {
		if err := addKV("cloudflare", s.state.Cloudflare); err != nil {
			return 0, 0, err
		}
	}
	if s.state.Notify != nil {
		if err := addKV("notify", s.state.Notify); err != nil {
			return 0, 0, err
		}
	}
	if len(s.state.RevokedWorkers) > 0 {
		if err := addKV("revoked_workers", s.state.RevokedWorkers); err != nil {
			return 0, 0, err
		}
	}
	if pendingSyncMap := s.buildPendingCertSyncSnapshotLocked(); len(pendingSyncMap) > 0 {
		if err := addKV("pending_cert_syncs", pendingSyncMap); err != nil {
			return 0, 0, err
		}
	}
	if len(s.state.WorkerGroups) > 0 {
		if err := addKV("worker_groups", normalizeWorkerGroups(s.state.WorkerGroups)); err != nil {
			return 0, 0, err
		}
	}
	deletedKV := sortedRemovedKeys(prevDigests["agent_kv_config"], nextDigests["agent_kv_config"])

	var upsertedTraffic []trafficHistoryFlushItem
	trafficWIDs := make([]string, 0, len(s.state.TrafficHistory))
	for wid, buckets := range s.state.TrafficHistory {
		if len(buckets) > 0 {
			trafficWIDs = append(trafficWIDs, wid)
		}
	}
	sort.Strings(trafficWIDs)
	for _, wid := range trafficWIDs {
		buckets := s.state.TrafficHistory[wid]
		d := digestTrafficHistory(buckets)
		nextDigests["agent_traffic_history"][wid] = d
		if prevDigest("agent_traffic_history", wid) != d {
			upsertedTraffic = append(upsertedTraffic, trafficHistoryFlushItem{workerID: wid, buckets: buckets})
		}
	}
	deletedTraffic := sortedRemovedKeys(prevDigests["agent_traffic_history"], nextDigests["agent_traffic_history"])

	var upsertedDiag []netDiagHistoryFlushItem
	diagWIDs := make([]string, 0, len(s.state.NetDiagHistory))
	for wid, pts := range s.state.NetDiagHistory {
		if len(pts) > 0 {
			diagWIDs = append(diagWIDs, wid)
		}
	}
	sort.Strings(diagWIDs)
	for _, wid := range diagWIDs {
		pts := s.state.NetDiagHistory[wid]
		d := digestNetDiagPoints(pts)
		nextDigests["agent_netdiag_history"][wid] = d
		if prevDigest("agent_netdiag_history", wid) != d {
			encoded := make([]netDiagFlushPoint, 0, len(pts))
			for _, pt := range pts {
				raw, err := json.Marshal(pt)
				if err != nil {
					return 0, 0, err
				}
				encoded = append(encoded, netDiagFlushPoint{testedAt: pt.TestedAt, data: string(raw)})
			}
			upsertedDiag = append(upsertedDiag, netDiagHistoryFlushItem{workerID: wid, points: encoded, digest: d})
		}
	}
	deletedDiag := sortedRemovedKeys(prevDigests["agent_netdiag_history"], nextDigests["agent_netdiag_history"])

	topologyChanged := len(upsertedWorkers) > 0 || len(deletedWorkers) > 0 ||
		len(upsertedInbounds) > 0 || len(deletedInbounds) > 0 ||
		len(upsertedUsers) > 0 || len(deletedUsers) > 0 ||
		len(upsertedHosts) > 0 || len(deletedHosts) > 0
	anyOtherChange := len(upsertedGlobalOutbounds) > 0 || len(deletedGlobalOutbounds) > 0 ||
		len(upsertedRoutingProfiles) > 0 || len(deletedRoutingProfiles) > 0 ||
		len(upsertedBalancers) > 0 || len(deletedBalancers) > 0 ||
		len(upsertedWorkerStates) > 0 || len(deletedWorkerStates) > 0 ||
		len(upsertedCerts) > 0 || len(deletedCerts) > 0 ||
		len(upsertedKV) > 0 || len(deletedKV) > 0 ||
		len(upsertedTraffic) > 0 || len(deletedTraffic) > 0 ||
		len(upsertedDiag) > 0 || len(deletedDiag) > 0
	needNodeSync := topologyChanged || !s.agentNodesSynced

	if !anyOtherChange && !needNodeSync {
		return 0, 0, nil
	}

	var syncedCount, removedCount int
	err = s.store.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_workers", "id", deletedWorkers); err != nil {
			return err
		}
		for _, item := range upsertedWorkers {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_workers (id, name, region, public_host, online, last_seen, data, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(id) DO UPDATE SET
				   name = excluded.name,
				   region = excluded.region,
				   public_host = excluded.public_host,
				   online = excluded.online,
				   last_seen = excluded.last_seen,
				   data = excluded.data,
				   updated_at = CURRENT_TIMESTAMP`,
				item.id, item.name, item.region, item.host, item.online, item.lastSeen, item.data,
			); err != nil {
				return err
			}
		}

		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_inbounds", "id", deletedInbounds); err != nil {
			return err
		}
		for _, item := range upsertedInbounds {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_inbounds (id, worker_id, protocol, port, enabled, data, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(id) DO UPDATE SET
				   worker_id = excluded.worker_id,
				   protocol = excluded.protocol,
				   port = excluded.port,
				   enabled = excluded.enabled,
				   data = excluded.data,
				   updated_at = CURRENT_TIMESTAMP`,
				item.id, item.workerID, item.protocol, item.port, item.enabled, item.data,
			); err != nil {
				return err
			}
		}

		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_users", "id", deletedUsers); err != nil {
			return err
		}
		for _, item := range upsertedUsers {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_users (id, enabled, data, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(id) DO UPDATE SET
				   enabled = excluded.enabled,
				   data = excluded.data,
				   updated_at = CURRENT_TIMESTAMP`,
				item.id, item.enabled, item.data,
			); err != nil {
				return err
			}
		}

		upsertFlagTable := func(table string, upserts []flagJSONRow, deletes []string) error {
			if err := deleteRowsByKeyInTx(txCtx, tx, table, "id", deletes); err != nil {
				return err
			}
			for _, item := range upserts {
				query := fmt.Sprintf(
					`INSERT INTO %s (id, enabled, data, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)
					 ON CONFLICT(id) DO UPDATE SET
					   enabled = excluded.enabled,
					   data = excluded.data,
					   updated_at = CURRENT_TIMESTAMP`,
					table,
				)
				if _, err := tx.ExecContext(txCtx, query, item.id, item.enabled, item.data); err != nil {
					return err
				}
			}
			return nil
		}
		if err := upsertFlagTable("agent_hosts", upsertedHosts, deletedHosts); err != nil {
			return err
		}
		if err := upsertFlagTable("agent_global_outbounds", upsertedGlobalOutbounds, deletedGlobalOutbounds); err != nil {
			return err
		}
		if err := upsertFlagTable("agent_routing_profiles", upsertedRoutingProfiles, deletedRoutingProfiles); err != nil {
			return err
		}
		if err := upsertFlagTable("agent_balancers", upsertedBalancers, deletedBalancers); err != nil {
			return err
		}

		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_worker_state", "worker_id", deletedWorkerStates); err != nil {
			return err
		}
		for _, item := range upsertedWorkerStates {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_worker_state (worker_id, config_version, default_outbound, outbounds_json, rules_json, updated_at)
				 VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(worker_id) DO UPDATE SET
				   config_version = excluded.config_version,
				   default_outbound = excluded.default_outbound,
				   outbounds_json = excluded.outbounds_json,
				   rules_json = excluded.rules_json,
				   updated_at = CURRENT_TIMESTAMP`,
				item.workerID, item.ver, item.defOut, item.outJSON, item.rulesJSON,
			); err != nil {
				return err
			}
		}

		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_dns_providers", "id", deletedDNSProviders); err != nil {
			return err
		}
		for _, item := range upsertedDNSProviders {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_dns_providers (id, name, type, config_json, is_default, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?)
				 ON CONFLICT(id) DO UPDATE SET
				   name = excluded.name,
				   type = excluded.type,
				   config_json = excluded.config_json,
				   is_default = excluded.is_default,
				   created_at = excluded.created_at,
				   updated_at = excluded.updated_at`,
				item.id, item.name, item.providerType, item.configJSON, item.isDefault, item.createdAt, item.updatedAt,
			); err != nil {
				return err
			}
		}

		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_managed_certs", "domain", deletedCerts); err != nil {
			return err
		}
		for _, item := range upsertedCerts {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_managed_certs (domain, email, method, target_worker_ids_json, updated_at, san_domains_json, auto_renew, last_error, dns_provider_id, auto_sync_new_workers)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				 ON CONFLICT(domain) DO UPDATE SET
				   email = excluded.email,
				   method = excluded.method,
				   target_worker_ids_json = excluded.target_worker_ids_json,
				   updated_at = excluded.updated_at,
				   san_domains_json = excluded.san_domains_json,
				   auto_renew = excluded.auto_renew,
				   last_error = excluded.last_error,
				   dns_provider_id = excluded.dns_provider_id,
				   auto_sync_new_workers = excluded.auto_sync_new_workers`,
				item.domain, item.email, item.method, item.targetsJSON, item.updatedAt, item.sanJSON, item.autoRenew, item.lastError, item.dnsProviderID, item.autoSync,
			); err != nil {
				return err
			}
		}

		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_kv_config", "key", deletedKV); err != nil {
			return err
		}
		for _, item := range upsertedKV {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_kv_config (key, value_json, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(key) DO UPDATE SET
				   value_json = excluded.value_json,
				   updated_at = CURRENT_TIMESTAMP`,
				item.key, item.val,
			); err != nil {
				return err
			}
		}

		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_traffic_history", "worker_id", deletedTraffic); err != nil {
			return err
		}
		for _, item := range upsertedTraffic {
			if err := syncTrafficHistoryInTx(txCtx, tx, item, s.persistedTrafficBuckets[item.workerID]); err != nil {
				return err
			}
		}

		if err := deleteRowsByKeyInTx(txCtx, tx, "agent_netdiag_history", "worker_id", deletedDiag); err != nil {
			return err
		}
		for _, item := range upsertedDiag {
			if _, err := tx.ExecContext(txCtx, `DELETE FROM agent_netdiag_history WHERE worker_id = ?`, item.workerID); err != nil {
				return err
			}
			for _, pt := range item.points {
				if _, err := tx.ExecContext(
					txCtx,
					`INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json, updated_at)
					 VALUES (?, ?, ?, CURRENT_TIMESTAMP)
					 ON CONFLICT(worker_id, tested_at) DO UPDATE SET data_json = excluded.data_json, updated_at = CURRENT_TIMESTAMP`,
					item.workerID, pt.testedAt, pt.data,
				); err != nil {
					return err
				}
			}
		}

		if needNodeSync {
			synced, removed, err := s.syncAgentNodesInTxLocked(txCtx, tx)
			if err != nil {
				return err
			}
			syncedCount = synced
			removedCount = removed
		}

		return nil
	})
	if err == nil {
		s.persistedDigests = nextDigests
		if s.persistedTrafficBuckets == nil {
			s.persistedTrafficBuckets = make(map[string]map[string]protocol.TrafficCounter)
		}
		for _, wid := range deletedTraffic {
			delete(s.persistedTrafficBuckets, wid)
		}
		for _, item := range upsertedTraffic {
			updatePersistedTrafficBucketEntry(s.persistedTrafficBuckets, item)
		}
		if needNodeSync {
			s.agentNodesSynced = true
		}
		if (syncedCount > 0 || removedCount > 0) && s.onNodesSynced != nil {
			s.onNodesSynced(ctx)
		}
	}
	return syncedCount, removedCount, err
}

// syncAgentNodesInTxLocked atomically projects active materialized Agent clients and host variants
// into the MiHub `nodes` table (`agent:{inboundId}:{clientId}*`) within the same SQLite transaction.
func (s *MasterServer) syncAgentNodesInTxLocked(txCtx context.Context, tx *sql.Tx) (int, int, error) {
	dataRepo := s.dataRepo
	if dataRepo == nil {
		if s.store == nil {
			return 0, 0, nil
		}
		dataRepo = repo.NewDataRepo(s.store)
	}
	hasNodesTable, err := dataRepo.HasNodesTableInTx(txCtx, tx)
	if err != nil {
		return 0, 0, err
	}
	if !hasNodesTable {
		return 0, 0, nil
	}

	now := time.Now()
	nowMs := now.UnixMilli()
	nowISO := now.UTC().Format(time.RFC3339Nano)

	type desiredAgentNode struct {
		ID             string
		Name           string
		URL            string
		Tags           []string
		Protocol       string
		Notes          string
		AgentUserID    string
		AgentInboundID string
		AgentWorkerID  string
		AgentHostID    string
	}
	desired := make(map[string]desiredAgentNode)

	inboundIDs := make([]string, 0, len(s.state.Inbounds))
	for id := range s.state.Inbounds {
		inboundIDs = append(inboundIDs, id)
	}
	sort.Strings(inboundIDs)

	for _, ibID := range inboundIDs {
		ib := s.state.Inbounds[ibID]
		if ib == nil || isInternalRelayInbound(ib) || !protocol.InboundActive(*ib, nowMs) {
			continue
		}
		mat := s.materializeInboundLocked(ib, now)
		proto := strings.TrimSpace(ib.Protocol)
		if proto == "" {
			proto = "vless"
		}
		protoTag := strings.ToUpper(proto)
		if protoTag == "" {
			protoTag = "AGENT"
		}
		remarkName := strings.TrimSpace(ib.Remark)
		inboundLabel := remarkName
		if inboundLabel == "" {
			inboundLabel = ib.ID
		}

		for _, c := range mat.Clients {
			if !c.Enable || !c.SubSync {
				continue
			}
			if c.ExpiryTime > 0 && c.ExpiryTime <= nowMs {
				continue
			}
			shareLink := strings.TrimSpace(c.ShareLink)
			if shareLink == "" {
				continue
			}
			clientName := strings.TrimSpace(c.Email)
			nodeName := clientName
			if remarkName != "" && clientName != "" && remarkName != clientName {
				nodeName = remarkName + " · " + clientName
			} else if nodeName == "" {
				if remarkName != "" {
					nodeName = remarkName
				} else {
					nodeName = fmt.Sprintf("Agent-%d", ib.Port)
				}
			}

			primaryID := fmt.Sprintf("agent:%s:%s", ib.ID, c.ID)
			desired[primaryID] = desiredAgentNode{
				ID:             primaryID,
				Name:           nodeName,
				URL:            shareLink,
				Tags:           []string{"Agent", protoTag},
				Protocol:       proto,
				Notes:          fmt.Sprintf("Worker: %s · Inbound: %s", ib.WorkerID, inboundLabel),
				AgentUserID:    c.ID,
				AgentInboundID: ib.ID,
				AgentWorkerID:  ib.WorkerID,
			}

			for idx, hl := range c.HostLinks {
				hlLink := strings.TrimSpace(hl.ShareLink)
				if hlLink == "" {
					continue
				}
				hostID := strings.TrimSpace(hl.HostID)
				if hostID == "" {
					hostID = fmt.Sprintf("%d", idx)
				}
				varID := fmt.Sprintf("agent:%s:%s:h:%s:%d", ib.ID, c.ID, hostID, idx)
				hostRemark := strings.TrimSpace(hl.Remark)
				varName := nodeName
				if hostRemark != "" && clientName != "" && hostRemark != clientName {
					varName = hostRemark + " · " + clientName
				} else if hostRemark != "" {
					varName = hostRemark
				}
				tags := []string{"Agent", protoTag, "Host"}
				seenTag := map[string]struct{}{"Agent": {}, protoTag: {}, "Host": {}}
				for _, t := range hl.Tags {
					tt := strings.TrimSpace(t)
					if tt == "" {
						continue
					}
					if _, exists := seenTag[tt]; !exists {
						seenTag[tt] = struct{}{}
						tags = append(tags, tt)
					}
				}
				desired[varID] = desiredAgentNode{
					ID:             varID,
					Name:           varName,
					URL:            hlLink,
					Tags:           tags,
					Protocol:       proto,
					Notes:          fmt.Sprintf("Worker: %s · Inbound: %s · Host: %s", ib.WorkerID, inboundLabel, hl.Address),
					AgentUserID:    c.ID,
					AgentInboundID: ib.ID,
					AgentWorkerID:  ib.WorkerID,
					AgentHostID:    hostID,
				}
			}
		}

		// Sync standalone clientless WireGuard inbounds so they appear as managed nodes too.
		if strings.EqualFold(proto, "wireguard") {
			publicHost := "127.0.0.1"
			if wk := s.state.Workers[ib.WorkerID]; wk != nil && strings.TrimSpace(wk.PublicHost) != "" {
				publicHost = wk.PublicHost
			}
			if wgLink := strings.TrimSpace(cores.BuildStandaloneShareLink(*ib, publicHost)); wgLink != "" {
				wgID := fmt.Sprintf("agent:%s", ib.ID)
				wgName := remarkName
				if wgName == "" {
					wgName = fmt.Sprintf("WireGuard-%d", ib.Port)
				}
				desired[wgID] = desiredAgentNode{
					ID:             wgID,
					Name:           wgName,
					URL:            wgLink,
					Tags:           []string{"Agent", "WIREGUARD"},
					Protocol:       "wireguard",
					Notes:          fmt.Sprintf("Worker: %s · Inbound: %s", ib.WorkerID, inboundLabel),
					AgentInboundID: ib.ID,
					AgentWorkerID:  ib.WorkerID,
				}
			}
		}
	}

	existing, err := dataRepo.ListNodesByPrefixInTx(txCtx, tx, "agent:")
	if err != nil {
		return 0, 0, err
	}

	synced := 0
	desiredIDs := make([]string, 0, len(desired))
	for id := range desired {
		desiredIDs = append(desiredIDs, id)
	}
	sort.Strings(desiredIDs)

	for _, id := range desiredIDs {
		d := desired[id]
		prev := existing[id]
		nodeMap := map[string]any{
			"id":           d.ID,
			"name":         d.Name,
			"url":          d.URL,
			"enabled":      true,
			"isManualNode": true,
			"tags":         d.Tags,
			"source":       "agent",
			"protocol":     d.Protocol,
			"notes":        d.Notes,
		}
		if d.AgentUserID != "" {
			nodeMap["agentUserId"] = d.AgentUserID
		}
		if d.AgentInboundID != "" {
			nodeMap["agentInboundId"] = d.AgentInboundID
		}
		if d.AgentWorkerID != "" {
			nodeMap["agentWorkerId"] = d.AgentWorkerID
		}
		if d.AgentHostID != "" {
			nodeMap["agentHostId"] = d.AgentHostID
		}
		var cfgVer int64 = 1
		if prev != nil {
			if cv, ok := repo.ToInt64(prev["configVersion"]); ok && cv >= 1 {
				cfgVer = cv
			}
			for _, keepKey := range []string{"sortIndex", "createdAt", "colorTag", "probe", "network"} {
				if val, exists := prev[keepKey]; exists && val != nil {
					if keepKey == "probe" || keepKey == "network" {
						prevURL, _ := prev["url"].(string)
						if strings.TrimSpace(prevURL) != d.URL {
							continue
						}
					}
					nodeMap[keepKey] = val
				}
			}
			prevName, _ := prev["name"].(string)
			prevURL, _ := prev["url"].(string)
			prevNotes, _ := prev["notes"].(string)
			prevProto, _ := prev["protocol"].(string)
			prevEnabled, _ := prev["enabled"].(bool)
			prevUserID, _ := prev["agentUserId"].(string)
			prevInboundID, _ := prev["agentInboundId"].(string)
			prevWorkerID, _ := prev["agentWorkerId"].(string)
			prevHostID, _ := prev["agentHostId"].(string)
			prevTagsBytes, _ := json.Marshal(prev["tags"])
			nextTagsBytes, _ := json.Marshal(d.Tags)
			if prevName == d.Name &&
				prevURL == d.URL &&
				prevNotes == d.Notes &&
				prevProto == d.Protocol &&
				prevEnabled &&
				prevUserID == d.AgentUserID &&
				prevInboundID == d.AgentInboundID &&
				prevWorkerID == d.AgentWorkerID &&
				prevHostID == d.AgentHostID &&
				string(prevTagsBytes) == string(nextTagsBytes) {
				// No visual/config/metadata change: keep row untouched without bumping updated_at or config_version
				continue
			}
			nodeMap["updatedAt"] = nowISO
			cfgVer++
		} else {
			nodeMap["createdAt"] = nowISO
			nodeMap["updatedAt"] = nowISO
		}
		if err := dataRepo.UpsertNodeInTx(txCtx, tx, d.ID, nodeMap, cfgVer); err != nil {
			return 0, 0, err
		}
		synced++
	}

	var removeIDs []string
	for existingID := range existing {
		if _, stillDesired := desired[existingID]; !stillDesired {
			removeIDs = append(removeIDs, existingID)
		}
	}
	if len(removeIDs) > 0 {
		if err := dataRepo.DeleteNodesByIDsInTx(txCtx, tx, removeIDs); err != nil {
			return 0, 0, err
		}
		if err := dataRepo.PruneManualNodeRefsFromProfilesInTx(txCtx, tx, removeIDs); err != nil {
			return 0, 0, err
		}
	}

	return synced, len(removeIDs), nil
}

type workerFlushItem struct {
	id          string
	name        string
	region      string
	host        string
	online      int
	lastSeen    any
	lastSeenStr string
	data        string
}

type inboundFlushItem struct {
	id       string
	workerID string
	protocol string
	port     int
	enabled  int
	data     string
}

type userFlushItem struct {
	id      string
	enabled int
	data    string
}

type trafficHistoryFlushItem struct {
	workerID string
	buckets  []protocol.TrafficBucket
}

type netDiagHistoryFlushItem struct {
	workerID string
	points   []netDiagFlushPoint
	digest   string
}

type netDiagFlushPoint struct {
	testedAt string
	data     string
}

func syncTrafficHistoryInTx(
	txCtx context.Context,
	tx *sql.Tx,
	item trafficHistoryFlushItem,
	prevBuckets map[string]protocol.TrafficCounter,
) error {
	if len(item.buckets) == 0 {
		_, err := tx.ExecContext(txCtx, `DELETE FROM agent_traffic_history WHERE worker_id = ?`, item.workerID)
		return err
	}
	if prevBuckets == nil {
		if _, err := tx.ExecContext(txCtx, `DELETE FROM agent_traffic_history WHERE worker_id = ?`, item.workerID); err != nil {
			return err
		}
		for _, b := range item.buckets {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_traffic_history (worker_id, hour, up, down, updated_at)
				 VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)`,
				item.workerID, b.Hour, b.Up, b.Down,
			); err != nil {
				return err
			}
		}
		return nil
	}

	desiredHours := make(map[string]struct{}, len(item.buckets))
	for _, b := range item.buckets {
		desiredHours[b.Hour] = struct{}{}
		prev, existed := prevBuckets[b.Hour]
		if !existed || prev.Up != b.Up || prev.Down != b.Down {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_traffic_history (worker_id, hour, up, down, updated_at)
				 VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(worker_id, hour) DO UPDATE SET
				   up = excluded.up,
				   down = excluded.down,
				   updated_at = CURRENT_TIMESTAMP`,
				item.workerID, b.Hour, b.Up, b.Down,
			); err != nil {
				return err
			}
		}
	}
	for oldHour := range prevBuckets {
		if _, keep := desiredHours[oldHour]; !keep {
			if _, err := tx.ExecContext(
				txCtx,
				`DELETE FROM agent_traffic_history WHERE worker_id = ? AND hour = ?`,
				item.workerID, oldHour,
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func updatePersistedTrafficBucketEntry(dst map[string]map[string]protocol.TrafficCounter, item trafficHistoryFlushItem) {
	if dst == nil {
		return
	}
	if len(item.buckets) == 0 {
		delete(dst, item.workerID)
		return
	}
	bm := make(map[string]protocol.TrafficCounter, len(item.buckets))
	for _, b := range item.buckets {
		bm[b.Hour] = protocol.TrafficCounter{Up: b.Up, Down: b.Down}
	}
	dst[item.workerID] = bm
}

// flushDirtyWorkers persists throttled in-memory worker telemetry & traffic updates to SQLite incrementally.
func (s *MasterServer) flushDirtyWorkers() error {
	if s.store == nil {
		return nil
	}
	s.mu.Lock()
	if len(s.dirtyWorkers) == 0 && len(s.dirtyInbounds) == 0 && len(s.dirtyUsers) == 0 &&
		len(s.dirtyTrafficWorkers) == 0 && len(s.dirtyNetDiagWorkers) == 0 {
		s.mu.Unlock()
		return nil
	}

	workerIDs := make([]string, 0, len(s.dirtyWorkers))
	for id := range s.dirtyWorkers {
		workerIDs = append(workerIDs, id)
	}
	sort.Strings(workerIDs)
	workers := make([]workerFlushItem, 0, len(workerIDs))
	for _, id := range workerIDs {
		wk := s.state.Workers[id]
		if wk == nil {
			continue
		}
		raw, err := json.Marshal(wk)
		if err != nil {
			continue
		}
		var lastSeenStr string
		var lastSeen any
		if !wk.LastSeen.IsZero() {
			lastSeenStr = workerLastSeenStr(wk.LastSeen)
			lastSeen = lastSeenStr
		}
		workers = append(workers, workerFlushItem{
			id:          id,
			name:        wk.Name,
			region:      wk.Region,
			host:        wk.PublicHost,
			online:      boolToInt(wk.Online),
			lastSeen:    lastSeen,
			lastSeenStr: lastSeenStr,
			data:        string(raw),
		})
	}

	inboundIDs := make([]string, 0, len(s.dirtyInbounds))
	for id := range s.dirtyInbounds {
		inboundIDs = append(inboundIDs, id)
	}
	sort.Strings(inboundIDs)
	inbounds := make([]inboundFlushItem, 0, len(inboundIDs))
	for _, id := range inboundIDs {
		ib := s.state.Inbounds[id]
		if ib == nil {
			continue
		}
		raw, err := json.Marshal(ib)
		if err != nil {
			continue
		}
		inbounds = append(inbounds, inboundFlushItem{
			id:       id,
			workerID: ib.WorkerID,
			protocol: ib.Protocol,
			port:     ib.Port,
			enabled:  boolToInt(ib.Enabled),
			data:     string(raw),
		})
	}

	userIDs := make([]string, 0, len(s.dirtyUsers))
	for id := range s.dirtyUsers {
		userIDs = append(userIDs, id)
	}
	sort.Strings(userIDs)
	users := make([]userFlushItem, 0, len(userIDs))
	for _, id := range userIDs {
		u := s.state.Users[id]
		if u == nil {
			continue
		}
		raw, err := json.Marshal(u)
		if err != nil {
			continue
		}
		users = append(users, userFlushItem{
			id:      id,
			enabled: boolToInt(u.Enable),
			data:    string(raw),
		})
	}

	trafficWorkerIDs := make([]string, 0, len(s.dirtyTrafficWorkers))
	for id := range s.dirtyTrafficWorkers {
		trafficWorkerIDs = append(trafficWorkerIDs, id)
	}
	sort.Strings(trafficWorkerIDs)
	trafficItems := make([]trafficHistoryFlushItem, 0, len(trafficWorkerIDs))
	for _, wid := range trafficWorkerIDs {
		if _, exists := s.state.Workers[wid]; !exists {
			continue
		}
		buckets := append([]protocol.TrafficBucket(nil), s.state.TrafficHistory[wid]...)
		trafficItems = append(trafficItems, trafficHistoryFlushItem{
			workerID: wid,
			buckets:  buckets,
		})
	}

	diagWorkerIDs := make([]string, 0, len(s.dirtyNetDiagWorkers))
	for id := range s.dirtyNetDiagWorkers {
		diagWorkerIDs = append(diagWorkerIDs, id)
	}
	sort.Strings(diagWorkerIDs)
	diagItems := make([]netDiagHistoryFlushItem, 0, len(diagWorkerIDs))
	for _, wid := range diagWorkerIDs {
		if _, exists := s.state.Workers[wid]; !exists {
			continue
		}
		pts := s.state.NetDiagHistory[wid]
		encoded := make([]netDiagFlushPoint, 0, len(pts))
		for _, pt := range pts {
			raw, err := json.Marshal(pt)
			if err != nil {
				continue
			}
			encoded = append(encoded, netDiagFlushPoint{
				testedAt: pt.TestedAt,
				data:     string(raw),
			})
		}
		diagItems = append(diagItems, netDiagHistoryFlushItem{
			workerID: wid,
			points:   encoded,
			digest:   digestNetDiagPoints(pts),
		})
	}

	s.clearDirtyMapsLocked()
	// Acquire persistMu before releasing s.mu to maintain strict lock order (mu -> persistMu)
	// and prevent incremental flushes from interleaving behind a newer full saveStateLocked.
	s.persistMu.Lock()
	s.mu.Unlock()
	defer s.persistMu.Unlock()

	if len(workers) == 0 && len(inbounds) == 0 && len(users) == 0 && len(trafficItems) == 0 && len(diagItems) == 0 {
		return nil
	}

	err := s.store.WithTx(context.Background(), func(txCtx context.Context, tx *sql.Tx) error {
		for _, item := range workers {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_workers (id, name, region, public_host, online, last_seen, data, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(id) DO UPDATE SET
				   name = excluded.name,
				   region = excluded.region,
				   public_host = excluded.public_host,
				   online = excluded.online,
				   last_seen = excluded.last_seen,
				   data = excluded.data,
				   updated_at = CURRENT_TIMESTAMP`,
				item.id, item.name, item.region, item.host, item.online, item.lastSeen, item.data,
			); err != nil {
				return err
			}
		}
		for _, item := range inbounds {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_inbounds (id, worker_id, protocol, port, enabled, data, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(id) DO UPDATE SET
				   worker_id = excluded.worker_id,
				   protocol = excluded.protocol,
				   port = excluded.port,
				   enabled = excluded.enabled,
				   data = excluded.data,
				   updated_at = CURRENT_TIMESTAMP`,
				item.id, item.workerID, item.protocol, item.port, item.enabled, item.data,
			); err != nil {
				return err
			}
		}
		for _, item := range users {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_users (id, enabled, data, updated_at)
				 VALUES (?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(id) DO UPDATE SET
				   enabled = excluded.enabled,
				   data = excluded.data,
				   updated_at = CURRENT_TIMESTAMP`,
				item.id, item.enabled, item.data,
			); err != nil {
				return err
			}
		}
		for _, item := range trafficItems {
			if err := syncTrafficHistoryInTx(txCtx, tx, item, s.persistedTrafficBuckets[item.workerID]); err != nil {
				return err
			}
		}
		for _, item := range diagItems {
			if _, err := tx.ExecContext(txCtx, `DELETE FROM agent_netdiag_history WHERE worker_id = ?`, item.workerID); err != nil {
				return err
			}
			for _, pt := range item.points {
				if _, err := tx.ExecContext(
					txCtx,
					`INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json, updated_at)
					 VALUES (?, ?, ?, CURRENT_TIMESTAMP)
					 ON CONFLICT(worker_id, tested_at) DO UPDATE SET data_json = excluded.data_json, updated_at = CURRENT_TIMESTAMP`,
					item.workerID, pt.testedAt, pt.data,
				); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil {
		if s.persistedDigests == nil {
			s.persistedDigests = make(map[string]map[string]string)
		}
		ensureTbl := func(table string) map[string]string {
			m := s.persistedDigests[table]
			if m == nil {
				m = make(map[string]string)
				s.persistedDigests[table] = m
			}
			return m
		}
		if len(workers) > 0 {
			m := ensureTbl("agent_workers")
			for _, item := range workers {
				m[item.id] = digestWorkerRow(item.name, item.region, item.host, item.online, item.lastSeenStr, item.data)
			}
		}
		if len(inbounds) > 0 {
			m := ensureTbl("agent_inbounds")
			for _, item := range inbounds {
				m[item.id] = digestInboundRow(item.workerID, item.protocol, item.port, item.enabled, item.data)
			}
		}
		if len(users) > 0 {
			m := ensureTbl("agent_users")
			for _, item := range users {
				m[item.id] = digestFlagJSONRow(item.enabled, item.data)
			}
		}
		if len(trafficItems) > 0 {
			m := ensureTbl("agent_traffic_history")
			if s.persistedTrafficBuckets == nil {
				s.persistedTrafficBuckets = make(map[string]map[string]protocol.TrafficCounter)
			}
			for _, item := range trafficItems {
				if len(item.buckets) == 0 {
					delete(m, item.workerID)
				} else {
					m[item.workerID] = digestTrafficHistory(item.buckets)
				}
				updatePersistedTrafficBucketEntry(s.persistedTrafficBuckets, item)
			}
		}
		if len(diagItems) > 0 {
			m := ensureTbl("agent_netdiag_history")
			for _, item := range diagItems {
				if len(item.points) == 0 {
					delete(m, item.workerID)
				} else {
					m[item.workerID] = item.digest
				}
			}
		}
	}
	return err
}

// SetCertsDir replaces the Master certificate manager directory.
func (s *MasterServer) SetCertsDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.certMgr = certmgr.NewManager(dir, "")
}

// SetRepoSlug updates the allowed GitHub repository slug for worker proxy relay.
func (s *MasterServer) SetRepoSlug(slug string) {
	if trimmed := strings.TrimSpace(slug); trimmed != "" {
		s.mu.Lock()
		s.repoSlug = trimmed
		s.mu.Unlock()
	}
}

// SetProbeXrayBin configures the explicit xray probe binary path.
func (s *MasterServer) SetProbeXrayBin(binPath string) {
	trimmed := strings.TrimSpace(binPath)
	s.mu.Lock()
	s.probeXrayBin = trimmed
	mgr := s.coreMgr
	s.mu.Unlock()
	if mgr != nil {
		mgr.SetExplicitBin(probe.EngineXray, trimmed)
	}
	s.invalidateProbeCoresCache()
}
