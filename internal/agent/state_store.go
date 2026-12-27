package agent

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/netdiag"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/notify"
)

const (
	tableWorkers uint32 = 1 << iota
	tableInbounds
	tableUsers
	tableHosts
	tableGlobalOutbounds
	tableRoutingProfiles
	tableBalancers
	tableWorkerState
	tableDNSProviders
	tableManagedCerts
	tableKVConfig
	tableTrafficHistory
	tableNetDiagHistory
	tableAll uint32 = (1 << 13) - 1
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

	defNotify := notify.DefaultConfig()
	nextState := persistedState{
		Workers:               make(map[string]*protocol.WorkerInfo),
		Inbounds:              make(map[string]*protocol.InboundSpec),
		Users:                 make(map[string]*protocol.UserSpec),
		Hosts:                 make(map[string]*protocol.HostOverrideSpec),
		GlobalOutbounds:       make(map[string]*protocol.GlobalOutboundSpec),
		RoutingProfiles:       make(map[string]*protocol.RoutingProfileSpec),
		Balancers:             make(map[string]*protocol.BalancerSpec),
		WorkerDefaultOutbound: make(map[string]string),
		Outbounds:             make(map[string][]protocol.OutboundSpec),
		Rules:                 make(map[string][]protocol.RoutingRuleSpec),
		DNSProviders:          make(map[string]*dnsProviderRecord),
		ManagedCerts:          make(map[string]*managedCertRecord),
		Notify:                &defNotify,
		RevokedWorkers:        make(map[string]int64),
		TrafficHistory:        make(map[string][]protocol.TrafficBucket),
		NetDiagHistory:        make(map[string][]protocol.NetDiagHistoryPoint),
	}
	nextPendingCerts := make(map[string][]string)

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
		if s.keyring != nil && item.Token != "" {
			decTok, decErr := s.keyring.DecryptString(item.Token)
			if decErr != nil {
				return fmt.Errorf("decrypt worker %q token: %w", id, decErr)
			}
			item.Token = decTok
		}
		item.WSConnected = s.hub != nil && s.hub.hasSession(id)
		canonicalItem := item
		canonicalItem.WSConnected = false
		canonicalRaw, marshalErr := json.Marshal(&canonicalItem)
		if marshalErr != nil {
			return marshalErr
		}
		nextState.Workers[id] = &item
		setDigest("agent_workers", id, digestWorkerRow(item.Name, item.Region, item.PublicHost, boolToInt(item.Online), workerLastSeenStr(item.LastSeen), string(canonicalRaw)))
		return nil
	}); err != nil {
		return err
	}

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_inbounds`, func(id string, raw []byte) error {
		var item protocol.InboundSpec
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		nextState.Inbounds[id] = &item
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
		nextState.Users[id] = &item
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
		nextState.Hosts[id] = &item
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
		nextState.GlobalOutbounds[id] = &item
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
		nextState.RoutingProfiles[id] = &item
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
		nextState.Balancers[id] = &item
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
		var _ver int64
		if err := wsRows.Scan(&wid, &_ver, &defOut, &outJSON, &rulesJSON); err != nil {
			wsRows.Close()
			return err
		}
		if defOut != "" {
			nextState.WorkerDefaultOutbound[wid] = defOut
		}
		var outbounds []protocol.OutboundSpec
		if err := json.Unmarshal([]byte(outJSON), &outbounds); err == nil && len(outbounds) > 0 {
			nextState.Outbounds[wid] = outbounds
		}
		var rules []protocol.RoutingRuleSpec
		if err := json.Unmarshal([]byte(rulesJSON), &rules); err == nil && len(rules) > 0 {
			nextState.Rules[wid] = rules
		}
		setDigest("agent_worker_state", wid, digestWorkerStateRow(0, defOut, outJSON, rulesJSON))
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
		if err := decryptDNSProviderConfig(&cfg, s.keyring); err != nil {
			dpRows.Close()
			return fmt.Errorf("decrypt dns provider %q config: %w", id, err)
		}
		canonicalCfg, err := json.Marshal(cfg)
		if err != nil {
			dpRows.Close()
			return err
		}
		nextState.DNSProviders[id] = &dnsProviderRecord{
			ID:        id,
			Name:      name,
			Type:      pType,
			Config:    cfg,
			IsDefault: isDefaultInt != 0,
			CreatedAt: createdAt,
			UpdatedAt: updatedAt,
		}
		setDigest("agent_dns_providers", id, digestDNSProviderRow(name, pType, string(canonicalCfg), isDefaultInt, createdAt, updatedAt))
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
		nextState.ManagedCerts[domain] = &managedCertRecord{
			Domain:             domain,
			Domains:            domains,
			Email:              email,
			Method:             method,
			DNSProviderID:      dnsProviderID,
			AutoRenew:          autoRenewInt != 0,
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
				nextState.Observatory = &obs
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "notify":
			var nf notify.Config
			if err := json.Unmarshal([]byte(v), &nf); err == nil {
				nextState.Notify = &nf
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "revoked_workers":
			var revoked map[string]int64
			if err := json.Unmarshal([]byte(v), &revoked); err == nil && revoked != nil {
				nextState.RevokedWorkers = revoked
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "pending_cert_syncs":
			var pending map[string][]string
			if err := json.Unmarshal([]byte(v), &pending); err == nil && pending != nil {
				nextPendingCerts = pending
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "worker_tags":
			var tags []string
			if err := json.Unmarshal([]byte(v), &tags); err == nil {
				nextState.WorkerTags = protocol.NormalizeTags(tags)
				setDigest("agent_kv_config", k, digestString(v))
			}
		case "netdiag_config":
			var cfg protocol.NetDiagConfig
			if err := json.Unmarshal([]byte(v), &cfg); err == nil {
				if norm, normErr := netdiag.NormalizeTargets(cfg.Targets); normErr == nil && len(norm) > 0 {
					nextState.NetDiagConfig = &protocol.NetDiagConfig{Targets: norm}
					setDigest("agent_kv_config", k, digestString(v))
				}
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
		nextState.TrafficHistory[wid] = append(nextState.TrafficHistory[wid], protocol.TrafficBucket{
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
	trafficBuckets := make(map[string]map[string]protocol.TrafficCounter, len(nextState.TrafficHistory))
	for wid, buckets := range nextState.TrafficHistory {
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
	persistedNetDiag := make(map[string]map[string]protocol.NetDiagHistoryPoint)
	for nhRows.Next() {
		var wid, dataJSON string
		if err := nhRows.Scan(&wid, &dataJSON); err != nil {
			nhRows.Close()
			return err
		}
		var pt protocol.NetDiagHistoryPoint
		if err := json.Unmarshal([]byte(dataJSON), &pt); err == nil {
			nextState.NetDiagHistory[wid] = append(nextState.NetDiagHistory[wid], pt)
			pm := persistedNetDiag[wid]
			if pm == nil {
				pm = make(map[string]protocol.NetDiagHistoryPoint)
				persistedNetDiag[wid] = pm
			}
			pm[pt.TestedAt] = cloneNetDiagPoint(pt)
		}
	}
	if err := nhRows.Err(); err != nil {
		nhRows.Close()
		return err
	}
	nhRows.Close()
	for wid, pts := range nextState.NetDiagHistory {
		setDigest("agent_netdiag_history", wid, digestNetDiagPoints(pts))
	}

	s.state = nextState
	s.pendingCertSyncDomains = nextPendingCerts

	s.persistMu.Lock()
	s.persistedDigests = digests
	s.persistedTrafficBuckets = trafficBuckets
	s.persistedNetDiag = persistedNetDiag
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
		logging.Module("system").Warn("state load failed", "op", "state.load", "err", err.Error())
		return
	}

	if s.ensureDefaultDNSProviderLocked() {
		s.markDirtyTablesLocked(tableDNSProviders | tableKVConfig)
		if err := s.saveStateLocked(); err != nil {
			logging.Module("system").Warn("default dns provider persist failed", "op", "state.save_default_dns", "err", err.Error())
		}
	}

	for _, ib := range s.state.Inbounds {
		if ib != nil && isInternalRelayInbound(ib) {
			s.hydrateShareLinksLocked(ib)
		}
	}
}

func (s *MasterServer) clearIncrementalDirtyMapsLocked() {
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

func (s *MasterServer) clearDirtyMapsLocked() {
	s.clearIncrementalDirtyMapsLocked()
	s.dirtyTables = 0
}

func (s *MasterServer) dirtyMapsTableMaskLocked() uint32 {
	var mask uint32
	if len(s.dirtyWorkers) > 0 {
		mask |= tableWorkers
	}
	if len(s.dirtyInbounds) > 0 {
		mask |= tableInbounds
	}
	if len(s.dirtyUsers) > 0 {
		mask |= tableUsers
	}
	if len(s.dirtyTrafficWorkers) > 0 {
		mask |= tableTrafficHistory
	}
	if len(s.dirtyNetDiagWorkers) > 0 {
		mask |= tableNetDiagHistory
	}
	return mask
}

func (s *MasterServer) saveStateWithContextLocked(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.persistMu.Lock()
	topologyChanged, err := s.persistAllStateToDBLocked(ctx)
	if err != nil {
		s.persistMu.Unlock()
		logging.L(ctx, "system").ErrorContext(ctx, "state save failed", "op", "state.save", "err", err.Error())
		rbCtx, rbCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer rbCancel()
		if rbErr := s.loadStateFromDB(rbCtx); rbErr != nil {
			logging.L(ctx, "system").ErrorContext(ctx, "state rollback reload failed", "op", "state.rollback_reload", "err", rbErr.Error())
		} else {
			clear(s.desiredConfigs)
			clear(s.desiredGen)
			clear(s.activeSnapshot)
			s.clearDirtyMapsLocked()
			s.publishPanelEvent(panelTopicAll)
		}
		return err
	}
	s.clearDirtyMapsLocked()
	s.notifyAllPendingConfigPushesLocked()
	s.publishPanelEvent(panelTopicAll)
	bus := s.eventBus
	s.persistMu.Unlock()
	if topologyChanged {
		s.topologyRev.Add(1)
		if bus != nil {
			bus.Publish(context.Background(), events.TopicNodesSynced, events.NodesSyncedEvent{})
		}
	}
	return nil
}

func (s *MasterServer) saveStateLocked() error {
	return s.saveStateWithContextLocked(context.Background())
}

func (s *MasterServer) persistOrAbortLocked(w http.ResponseWriter, r *http.Request) bool {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if err := s.saveStateWithContextLocked(ctx); err != nil {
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
		slices.Sort(keys)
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
	slices.Sort(removed)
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
