package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/secrets"
)

func encryptDNSProviderConfig(cfg dnsProviderConfig, ring *secrets.Keyring) (dnsProviderConfig, bool, error) {
	if ring == nil {
		return cfg, false, nil
	}
	out := cfg
	changed := false
	for _, ptr := range []*string{&out.APIToken, &out.AccessKeyID, &out.AccessKeySecret} {
		enc, did, err := ring.EnsureEncrypted(*ptr)
		if err != nil {
			return dnsProviderConfig{}, false, err
		}
		if did {
			*ptr = enc
			changed = true
		}
	}
	return out, changed, nil
}

func decryptDNSProviderConfig(cfg *dnsProviderConfig, ring *secrets.Keyring) error {
	if ring == nil || cfg == nil {
		return nil
	}
	for _, ptr := range []*string{&cfg.APIToken, &cfg.AccessKeyID, &cfg.AccessKeySecret} {
		if *ptr == "" {
			continue
		}
		dec, err := ring.DecryptString(*ptr)
		if err != nil {
			return err
		}
		*ptr = dec
	}
	return nil
}

// MigratePlaintextSecrets encrypts legacy plaintext worker dial tokens and DNS provider credentials in place.
func (s *MasterServer) MigratePlaintextSecrets(ctx context.Context) error {
	if s == nil || s.store == nil || s.keyring == nil {
		return nil
	}
	return s.store.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		wRows, err := tx.QueryContext(txCtx, `SELECT id, data FROM agent_workers`)
		if err != nil {
			return err
		}
		type rowUpdate struct {
			id   string
			body string
		}
		var wUpdates []rowUpdate
		for wRows.Next() {
			var id, raw string
			if scanErr := wRows.Scan(&id, &raw); scanErr != nil {
				wRows.Close()
				return scanErr
			}
			var wk protocol.WorkerInfo
			if unmErr := json.Unmarshal([]byte(raw), &wk); unmErr != nil || wk.Token == "" {
				continue
			}
			encTok, changed, encErr := s.keyring.EnsureEncrypted(wk.Token)
			if encErr != nil {
				wRows.Close()
				return encErr
			}
			if !changed {
				continue
			}
			wk.Token = encTok
			wk.WSConnected = false
			encoded, marshalErr := json.Marshal(&wk)
			if marshalErr != nil {
				wRows.Close()
				return marshalErr
			}
			wUpdates = append(wUpdates, rowUpdate{id: id, body: string(encoded)})
		}
		if rErr := wRows.Err(); rErr != nil {
			wRows.Close()
			return rErr
		}
		wRows.Close()
		for _, upd := range wUpdates {
			if _, execErr := tx.ExecContext(txCtx, `UPDATE agent_workers SET data = ? WHERE id = ?`, upd.body, upd.id); execErr != nil {
				return execErr
			}
		}

		dRows, err := tx.QueryContext(txCtx, `SELECT id, config_json FROM agent_dns_providers`)
		if err != nil {
			return err
		}
		var dUpdates []rowUpdate
		for dRows.Next() {
			var id, raw string
			if scanErr := dRows.Scan(&id, &raw); scanErr != nil {
				dRows.Close()
				return scanErr
			}
			var cfg dnsProviderConfig
			if unmErr := json.Unmarshal([]byte(raw), &cfg); unmErr != nil {
				continue
			}
			encCfg, changed, encErr := encryptDNSProviderConfig(cfg, s.keyring)
			if encErr != nil {
				dRows.Close()
				return encErr
			}
			if !changed {
				continue
			}
			encoded, marshalErr := json.Marshal(encCfg)
			if marshalErr != nil {
				dRows.Close()
				return marshalErr
			}
			dUpdates = append(dUpdates, rowUpdate{id: id, body: string(encoded)})
		}
		if rErr := dRows.Err(); rErr != nil {
			dRows.Close()
			return rErr
		}
		dRows.Close()
		for _, upd := range dUpdates {
			if _, execErr := tx.ExecContext(txCtx, `UPDATE agent_dns_providers SET config_json = ? WHERE id = ?`, upd.body, upd.id); execErr != nil {
				return execErr
			}
		}
		return nil
	})
}

type flagJSONRow struct {
	id      string
	enabled int
	data    string
}

func collectFlagJSON[T any](
	table string,
	items map[string]*T,
	dh *digestHasher,
	prevDigests, nextDigests map[string]map[string]string,
	enabledFn func(*T) bool,
) ([]flagJSONRow, []string, error) {
	var prevTable map[string]string
	if prevDigests != nil {
		prevTable = prevDigests[table]
	}
	var upserts []flagJSONRow
	for _, id := range slices.Sorted(maps.Keys(items)) {
		item := items[id]
		if item == nil {
			continue
		}
		raw, err := json.Marshal(item)
		if err != nil {
			return nil, nil, err
		}
		en := boolToInt(enabledFn(item))
		d := dh.digestStrings(strconv.Itoa(en), string(raw))
		nextDigests[table][id] = d
		if prevTable[id] != d {
			upserts = append(upserts, flagJSONRow{id: id, enabled: en, data: string(raw)})
		}
	}
	return upserts, sortedRemovedKeys(prevTable, nextDigests[table]), nil
}

func (s *MasterServer) persistAllStateToDBLocked(ctx context.Context) (bool, error) {
	if s.store == nil {
		return false, nil
	}
	var (
		topologyChanged bool
		applyMeta       func()
	)
	err := s.store.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error
		topologyChanged, applyMeta, txErr = s.persistStateToTxLocked(txCtx, tx, false)
		return txErr
	})
	if err == nil && applyMeta != nil {
		applyMeta()
	}
	return topologyChanged, err
}

func (s *MasterServer) persistStateToTxLocked(txCtx context.Context, tx *sql.Tx, forceAllTables bool) (bool, func(), error) {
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

	scanMask := s.dirtyTables | s.dirtyMapsTableMaskLocked()
	if forceAllTables || s.dirtyTables == 0 || len(prevDigests) == 0 {
		scanMask = tableAll
	}
	canSkip := func(bit uint32, table string) bool {
		return !forceAllTables && scanMask&bit == 0 && prevDigests != nil && prevDigests[table] != nil
	}

	var upsertedWorkers []workerFlushItem
	var deletedWorkers []string
	if canSkip(tableWorkers, "agent_workers") {
		nextDigests["agent_workers"] = prevDigests["agent_workers"]
	} else {
		for _, id := range slices.Sorted(maps.Keys(s.state.Workers)) {
			wk := s.state.Workers[id]
			if wk == nil {
				continue
			}
			canonicalJSON, dbData, err := encodeWorkerForDB(wk, s.keyring)
			if err != nil {
				return false, nil, err
			}
			lastSeenStr := workerLastSeenStr(wk.LastSeen)
			var lastSeen any
			if lastSeenStr != "" {
				lastSeen = lastSeenStr
			}
			onlineInt := boolToInt(wk.Online)
			d := dh.digestStrings(wk.Name, wk.Region, wk.PublicHost, strconv.Itoa(onlineInt), lastSeenStr, canonicalJSON)
			nextDigests["agent_workers"][id] = d
			if prevDigest("agent_workers", id) != d {
				upsertedWorkers = append(upsertedWorkers, workerFlushItem{
					id: id, name: wk.Name, region: wk.Region, host: wk.PublicHost,
					online: onlineInt, lastSeen: lastSeen, lastSeenStr: lastSeenStr,
					canonicalData: canonicalJSON, data: dbData,
				})
			}
		}
		deletedWorkers = sortedRemovedKeys(prevDigests["agent_workers"], nextDigests["agent_workers"])
	}

	var upsertedInbounds []inboundFlushItem
	var deletedInbounds []string
	if canSkip(tableInbounds, "agent_inbounds") {
		nextDigests["agent_inbounds"] = prevDigests["agent_inbounds"]
	} else {
		for _, id := range slices.Sorted(maps.Keys(s.state.Inbounds)) {
			ib := s.state.Inbounds[id]
			if ib == nil {
				continue
			}
			row, encErr := encodeInboundRow(ib)
			if encErr != nil {
				return false, nil, encErr
			}
			d := digestInboundRow(row.workerID, row.protocol, row.port, row.enabled, row.tag, row.up, row.down, row.data)
			nextDigests["agent_inbounds"][id] = d
			if prevDigest("agent_inbounds", id) != d {
				upsertedInbounds = append(upsertedInbounds, row)
			}
		}
		deletedInbounds = sortedRemovedKeys(prevDigests["agent_inbounds"], nextDigests["agent_inbounds"])
	}

	var upsertedUsers []userFlushItem
	var deletedUsers []string
	if canSkip(tableUsers, "agent_users") {
		nextDigests["agent_users"] = prevDigests["agent_users"]
	} else {
		for _, id := range slices.Sorted(maps.Keys(s.state.Users)) {
			u := s.state.Users[id]
			if u == nil {
				continue
			}
			row, encErr := encodeUserRow(u)
			if encErr != nil {
				return false, nil, encErr
			}
			d := digestUserRow(row.enabled, row.email, row.expiryTime, row.totalBytes, row.up, row.down, row.kind, row.data)
			nextDigests["agent_users"][id] = d
			if prevDigest("agent_users", id) != d {
				upsertedUsers = append(upsertedUsers, row)
			}
		}
		deletedUsers = sortedRemovedKeys(prevDigests["agent_users"], nextDigests["agent_users"])
	}

	var (
		upsertedHosts           []flagJSONRow
		deletedHosts            []string
		upsertedGlobalOutbounds []flagJSONRow
		deletedGlobalOutbounds  []string
		upsertedRoutingProfiles []flagJSONRow
		deletedRoutingProfiles  []string
		upsertedBalancers       []flagJSONRow
		deletedBalancers        []string
	)
	var err error
	if canSkip(tableHosts, "agent_hosts") {
		nextDigests["agent_hosts"] = prevDigests["agent_hosts"]
	} else {
		upsertedHosts, deletedHosts, err = collectFlagJSON("agent_hosts", s.state.Hosts, dh, prevDigests, nextDigests, func(v *protocol.HostOverrideSpec) bool {
			return v.Enabled
		})
		if err != nil {
			return false, nil, err
		}
	}

	if canSkip(tableGlobalOutbounds, "agent_global_outbounds") {
		nextDigests["agent_global_outbounds"] = prevDigests["agent_global_outbounds"]
	} else {
		upsertedGlobalOutbounds, deletedGlobalOutbounds, err = collectFlagJSON("agent_global_outbounds", s.state.GlobalOutbounds, dh, prevDigests, nextDigests, func(v *protocol.GlobalOutboundSpec) bool {
			return v.Enabled
		})
		if err != nil {
			return false, nil, err
		}
	}

	if canSkip(tableRoutingProfiles, "agent_routing_profiles") {
		nextDigests["agent_routing_profiles"] = prevDigests["agent_routing_profiles"]
	} else {
		upsertedRoutingProfiles, deletedRoutingProfiles, err = collectFlagJSON("agent_routing_profiles", s.state.RoutingProfiles, dh, prevDigests, nextDigests, func(v *protocol.RoutingProfileSpec) bool {
			return v.Enabled
		})
		if err != nil {
			return false, nil, err
		}
	}

	if canSkip(tableBalancers, "agent_balancers") {
		nextDigests["agent_balancers"] = prevDigests["agent_balancers"]
	} else {
		upsertedBalancers, deletedBalancers, err = collectFlagJSON("agent_balancers", s.state.Balancers, dh, prevDigests, nextDigests, func(v *protocol.BalancerSpec) bool {
			return v.Enabled
		})
		if err != nil {
			return false, nil, err
		}
	}

	type workerStateRow struct {
		workerID  string
		ver       int64
		defOut    string
		outJSON   string
		rulesJSON string
	}
	var upsertedWorkerStates []workerStateRow
	var deletedWorkerStates []string
	if canSkip(tableWorkerState, "agent_worker_state") {
		nextDigests["agent_worker_state"] = prevDigests["agent_worker_state"]
	} else {
		workerStateIDsSet := make(map[string]struct{})
		for wid := range s.state.WorkerDefaultOutbound {
			workerStateIDsSet[wid] = struct{}{}
		}
		for wid := range s.state.Outbounds {
			workerStateIDsSet[wid] = struct{}{}
		}
		for wid := range s.state.Rules {
			workerStateIDsSet[wid] = struct{}{}
		}
		for _, wid := range slices.Sorted(maps.Keys(workerStateIDsSet)) {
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
				return false, nil, err
			}
			rulesJSON, err := json.Marshal(rules)
			if err != nil {
				return false, nil, err
			}
			defOut := s.state.WorkerDefaultOutbound[wid]
			d := dh.digestStrings("0", defOut, string(outJSON), string(rulesJSON))
			nextDigests["agent_worker_state"][wid] = d
			if prevDigest("agent_worker_state", wid) != d {
				upsertedWorkerStates = append(upsertedWorkerStates, workerStateRow{
					workerID: wid, ver: 0, defOut: defOut, outJSON: string(outJSON), rulesJSON: string(rulesJSON),
				})
			}
		}
		deletedWorkerStates = sortedRemovedKeys(prevDigests["agent_worker_state"], nextDigests["agent_worker_state"])
	}

	type dnsProviderRow struct {
		id           string
		name         string
		providerType string
		configJSON   string
		isDefault    int
		createdAt    string
		updatedAt    string
	}
	var upsertedDNSProviders []dnsProviderRow
	var deletedDNSProviders []string
	if canSkip(tableDNSProviders, "agent_dns_providers") {
		nextDigests["agent_dns_providers"] = prevDigests["agent_dns_providers"]
	} else {
		for _, id := range slices.Sorted(maps.Keys(s.state.DNSProviders)) {
			rec := s.state.DNSProviders[id]
			if rec == nil {
				continue
			}
			pType := rec.Type
			cfgRaw, err := json.Marshal(rec.Config)
			if err != nil {
				return false, nil, err
			}
			isDefaultInt := boolToInt(rec.IsDefault)
			d := dh.digestStrings(rec.Name, pType, string(cfgRaw), strconv.Itoa(isDefaultInt), rec.CreatedAt, rec.UpdatedAt)
			nextDigests["agent_dns_providers"][id] = d
			if prevDigest("agent_dns_providers", id) != d {
				dbCfgJSON := string(cfgRaw)
				if s.keyring != nil {
					encCfg, changed, encErr := encryptDNSProviderConfig(rec.Config, s.keyring)
					if encErr != nil {
						return false, nil, encErr
					}
					if changed {
						dbRaw, marshalErr := json.Marshal(encCfg)
						if marshalErr != nil {
							return false, nil, marshalErr
						}
						dbCfgJSON = string(dbRaw)
					}
				}
				upsertedDNSProviders = append(upsertedDNSProviders, dnsProviderRow{
					id: id, name: rec.Name, providerType: pType, configJSON: dbCfgJSON,
					isDefault: isDefaultInt, createdAt: rec.CreatedAt, updatedAt: rec.UpdatedAt,
				})
			}
		}
		deletedDNSProviders = sortedRemovedKeys(prevDigests["agent_dns_providers"], nextDigests["agent_dns_providers"])
	}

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
	var upsertedCerts []managedCertRow
	var deletedCerts []string
	if canSkip(tableManagedCerts, "agent_managed_certs") {
		nextDigests["agent_managed_certs"] = prevDigests["agent_managed_certs"]
	} else {
		for _, domain := range slices.Sorted(maps.Keys(s.state.ManagedCerts)) {
			rec := s.state.ManagedCerts[domain]
			if rec == nil {
				continue
			}
			targets := rec.TargetWorkerIDs
			if targets == nil {
				targets = []string{}
			}
			targetsJSON, err := json.Marshal(targets)
			if err != nil {
				return false, nil, err
			}
			domains := rec.Domains
			if domains == nil {
				domains = []string{}
			}
			sanJSON, err := json.Marshal(domains)
			if err != nil {
				return false, nil, err
			}
			autoRenewInt := boolToInt(rec.AutoRenew)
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
		deletedCerts = sortedRemovedKeys(prevDigests["agent_managed_certs"], nextDigests["agent_managed_certs"])
	}

	type kvRow struct {
		key string
		val string
	}
	var upsertedKV []kvRow
	var deletedKV []string
	if canSkip(tableKVConfig, "agent_kv_config") {
		nextDigests["agent_kv_config"] = prevDigests["agent_kv_config"]
	} else {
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
				return false, nil, err
			}
		}
		if s.notifyConfigProvider == nil && s.state.Notify != nil {
			if err := addKV("notify", s.state.Notify); err != nil {
				return false, nil, err
			}
		}
		if len(s.state.RevokedWorkers) > 0 {
			if err := addKV("revoked_workers", s.state.RevokedWorkers); err != nil {
				return false, nil, err
			}
		}
		if pendingSyncMap := s.buildPendingCertSyncSnapshotLocked(); len(pendingSyncMap) > 0 {
			if err := addKV("pending_cert_syncs", pendingSyncMap); err != nil {
				return false, nil, err
			}
		}
		if len(s.state.WorkerTags) > 0 {
			if err := addKV("worker_tags", protocol.NormalizeTags(s.state.WorkerTags)); err != nil {
				return false, nil, err
			}
		}
		if s.state.NetDiagConfig != nil && len(s.state.NetDiagConfig.Targets) > 0 {
			if err := addKV("netdiag_config", s.state.NetDiagConfig); err != nil {
				return false, nil, err
			}
		}
		deletedKV = sortedRemovedKeys(prevDigests["agent_kv_config"], nextDigests["agent_kv_config"])
	}

	var upsertedTraffic []trafficHistoryFlushItem
	var deletedTraffic []string
	if canSkip(tableTrafficHistory, "agent_traffic_history") {
		nextDigests["agent_traffic_history"] = prevDigests["agent_traffic_history"]
	} else {
		for _, wid := range slices.Sorted(maps.Keys(s.state.TrafficHistory)) {
			buckets := s.state.TrafficHistory[wid]
			if len(buckets) == 0 {
				continue
			}
			d := digestTrafficHistory(buckets)
			nextDigests["agent_traffic_history"][wid] = d
			if prevDigest("agent_traffic_history", wid) != d {
				upsertedTraffic = append(upsertedTraffic, trafficHistoryFlushItem{workerID: wid, buckets: buckets})
			}
		}
		deletedTraffic = sortedRemovedKeys(prevDigests["agent_traffic_history"], nextDigests["agent_traffic_history"])
	}

	var upsertedDiag []netDiagHistoryFlushItem
	var deletedDiag []string
	if canSkip(tableNetDiagHistory, "agent_netdiag_history") {
		nextDigests["agent_netdiag_history"] = prevDigests["agent_netdiag_history"]
	} else {
		for _, wid := range slices.Sorted(maps.Keys(s.state.NetDiagHistory)) {
			pts := s.state.NetDiagHistory[wid]
			if len(pts) == 0 {
				continue
			}
			d := digestNetDiagPoints(pts)
			nextDigests["agent_netdiag_history"][wid] = d
			if prevDigest("agent_netdiag_history", wid) != d {
				upsertedDiag = append(upsertedDiag, netDiagHistoryFlushItem{
					workerID: wid,
					points:   cloneNetDiagPoints(pts),
					digest:   d,
				})
			}
		}
		deletedDiag = sortedRemovedKeys(prevDigests["agent_netdiag_history"], nextDigests["agent_netdiag_history"])
	}

	topologyChanged := len(upsertedWorkers) > 0 || len(deletedWorkers) > 0 ||
		len(upsertedInbounds) > 0 || len(deletedInbounds) > 0 ||
		len(upsertedUsers) > 0 || len(deletedUsers) > 0 ||
		len(upsertedHosts) > 0 || len(deletedHosts) > 0
	anyOtherChange := len(upsertedGlobalOutbounds) > 0 || len(deletedGlobalOutbounds) > 0 ||
		len(upsertedRoutingProfiles) > 0 || len(deletedRoutingProfiles) > 0 ||
		len(upsertedBalancers) > 0 || len(deletedBalancers) > 0 ||
		len(upsertedWorkerStates) > 0 || len(deletedWorkerStates) > 0 ||
		len(upsertedDNSProviders) > 0 || len(deletedDNSProviders) > 0 ||
		len(upsertedCerts) > 0 || len(deletedCerts) > 0 ||
		len(upsertedKV) > 0 || len(deletedKV) > 0 ||
		len(upsertedTraffic) > 0 || len(deletedTraffic) > 0 ||
		len(upsertedDiag) > 0 || len(deletedDiag) > 0
	if !anyOtherChange && !topologyChanged {
		return false, func() {}, nil
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_workers", "id", deletedWorkers); err != nil {
		return false, nil, err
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
			return false, nil, err
		}
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_inbounds", "id", deletedInbounds); err != nil {
		return false, nil, err
	}
	for _, item := range upsertedInbounds {
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO agent_inbounds (id, worker_id, protocol, port, enabled, tag, up, down, data, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET
			   worker_id = excluded.worker_id,
			   protocol = excluded.protocol,
			   port = excluded.port,
			   enabled = excluded.enabled,
			   tag = excluded.tag,
			   up = excluded.up,
			   down = excluded.down,
			   data = excluded.data,
			   updated_at = CURRENT_TIMESTAMP`,
			item.id, item.workerID, item.protocol, item.port, item.enabled, item.tag, item.up, item.down, item.data,
		); err != nil {
			return false, nil, err
		}
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_users", "id", deletedUsers); err != nil {
		return false, nil, err
	}
	for _, item := range upsertedUsers {
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO agent_users (id, enabled, email, expiry_time, total_bytes, up, down, kind, data, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET
			   enabled = excluded.enabled,
			   email = excluded.email,
			   expiry_time = excluded.expiry_time,
			   total_bytes = excluded.total_bytes,
			   up = excluded.up,
			   down = excluded.down,
			   kind = excluded.kind,
			   data = excluded.data,
			   updated_at = CURRENT_TIMESTAMP`,
			item.id, item.enabled, item.email, item.expiryTime, item.totalBytes, item.up, item.down, item.kind, item.data,
		); err != nil {
			return false, nil, err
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
		return false, nil, err
	}
	if err := upsertFlagTable("agent_global_outbounds", upsertedGlobalOutbounds, deletedGlobalOutbounds); err != nil {
		return false, nil, err
	}
	if err := upsertFlagTable("agent_routing_profiles", upsertedRoutingProfiles, deletedRoutingProfiles); err != nil {
		return false, nil, err
	}
	if err := upsertFlagTable("agent_balancers", upsertedBalancers, deletedBalancers); err != nil {
		return false, nil, err
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_worker_state", "worker_id", deletedWorkerStates); err != nil {
		return false, nil, err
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
			return false, nil, err
		}
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_dns_providers", "id", deletedDNSProviders); err != nil {
		return false, nil, err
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
			return false, nil, err
		}
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_managed_certs", "domain", deletedCerts); err != nil {
		return false, nil, err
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
			return false, nil, err
		}
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_kv_config", "key", deletedKV); err != nil {
		return false, nil, err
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
			return false, nil, err
		}
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_traffic_history", "worker_id", deletedTraffic); err != nil {
		return false, nil, err
	}
	for _, item := range upsertedTraffic {
		if err := syncTrafficHistoryInTx(txCtx, tx, item, s.persistedTrafficBuckets[item.workerID]); err != nil {
			return false, nil, err
		}
	}

	if err := deleteRowsByKeyInTx(txCtx, tx, "agent_netdiag_history", "worker_id", deletedDiag); err != nil {
		return false, nil, err
	}
	for _, item := range upsertedDiag {
		if err := syncNetDiagHistoryInTx(txCtx, tx, item, s.persistedNetDiag[item.workerID]); err != nil {
			return false, nil, err
		}
	}

	applyMeta := func() {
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
		if s.persistedNetDiag == nil {
			s.persistedNetDiag = make(map[string]map[string]protocol.NetDiagHistoryPoint)
		}
		for _, wid := range deletedDiag {
			delete(s.persistedNetDiag, wid)
		}
		for _, item := range upsertedDiag {
			updatePersistedNetDiagEntry(s.persistedNetDiag, item)
		}
	}
	return topologyChanged, applyMeta, nil
}
