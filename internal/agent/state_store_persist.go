package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/cores"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/repo"
)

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

	scanMask := s.dirtyTables | s.dirtyMapsTableMaskLocked()
	if s.dirtyTables == 0 || len(prevDigests) == 0 {
		scanMask = tableAll
	}
	canSkip := func(bit uint32, table string) bool {
		return scanMask&bit == 0 && prevDigests != nil && prevDigests[table] != nil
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
			return 0, 0, err
		}
	}

	if canSkip(tableGlobalOutbounds, "agent_global_outbounds") {
		nextDigests["agent_global_outbounds"] = prevDigests["agent_global_outbounds"]
	} else {
		upsertedGlobalOutbounds, deletedGlobalOutbounds, err = collectFlagJSON("agent_global_outbounds", s.state.GlobalOutbounds, dh, prevDigests, nextDigests, func(v *protocol.GlobalOutboundSpec) bool {
			return v.Enabled
		})
		if err != nil {
			return 0, 0, err
		}
	}

	if canSkip(tableRoutingProfiles, "agent_routing_profiles") {
		nextDigests["agent_routing_profiles"] = prevDigests["agent_routing_profiles"]
	} else {
		upsertedRoutingProfiles, deletedRoutingProfiles, err = collectFlagJSON("agent_routing_profiles", s.state.RoutingProfiles, dh, prevDigests, nextDigests, func(v *protocol.RoutingProfileSpec) bool {
			return v.Enabled
		})
		if err != nil {
			return 0, 0, err
		}
	}

	if canSkip(tableBalancers, "agent_balancers") {
		nextDigests["agent_balancers"] = prevDigests["agent_balancers"]
	} else {
		upsertedBalancers, deletedBalancers, err = collectFlagJSON("agent_balancers", s.state.Balancers, dh, prevDigests, nextDigests, func(v *protocol.BalancerSpec) bool {
			return v.Enabled
		})
		if err != nil {
			return 0, 0, err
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
			if err := syncNetDiagHistoryInTx(txCtx, tx, item); err != nil {
				return err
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

	for _, ibID := range slices.Sorted(maps.Keys(s.state.Inbounds)) {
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
	for _, id := range slices.Sorted(maps.Keys(desired)) {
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
