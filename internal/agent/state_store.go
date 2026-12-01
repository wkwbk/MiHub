package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/agent/certmgr"
	"github.com/wkwbk/MiSub-Go/internal/agent/notify"
	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

func newCertManager(dir string) *certmgr.Manager {
	return certmgr.NewManager(dir, "")
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *MasterServer) hasAgentDBData(ctx context.Context) (bool, error) {
	if s.store == nil || s.store.Reader == nil {
		return false, nil
	}
	tables := []string{
		"agent_workers",
		"agent_inbounds",
		"agent_users",
		"agent_hosts",
		"agent_global_outbounds",
		"agent_routing_profiles",
		"agent_balancers",
		"agent_worker_state",
		"agent_managed_certs",
		"agent_kv_config",
	}
	for _, tbl := range tables {
		var exists int
		err := s.store.Reader.QueryRowContext(ctx, "SELECT 1 FROM "+tbl+" LIMIT 1").Scan(&exists)
		if err == nil {
			return true, nil
		}
		if err != sql.ErrNoRows {
			return false, err
		}
	}
	return false, nil
}

func (s *MasterServer) loadStateFromDB(ctx context.Context) error {
	if s.store == nil || s.store.Reader == nil {
		return nil
	}
	r := s.store.Reader

	if err := loadJSONEntityTable(ctx, r, `SELECT id, data FROM agent_workers`, func(id string, raw []byte) error {
		var item protocol.WorkerInfo
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		s.state.Workers[id] = &item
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
	}
	if err := wsRows.Err(); err != nil {
		wsRows.Close()
		return err
	}
	wsRows.Close()

	// agent_managed_certs
	certRows, err := r.QueryContext(ctx, `SELECT domain, email, method, target_worker_ids_json, updated_at FROM agent_managed_certs`)
	if err != nil {
		return err
	}
	for certRows.Next() {
		var domain, email, method, targetsJSON, updatedAt string
		if err := certRows.Scan(&domain, &email, &method, &targetsJSON, &updatedAt); err != nil {
			certRows.Close()
			return err
		}
		var targets []string
		_ = json.Unmarshal([]byte(targetsJSON), &targets)
		s.state.ManagedCerts[domain] = &managedCertRecord{
			Domain:          domain,
			Email:           email,
			Method:          method,
			UpdatedAt:       updatedAt,
			TargetWorkerIDs: targets,
		}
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
			}
		case "cloudflare":
			var cf cloudflareState
			if err := json.Unmarshal([]byte(v), &cf); err == nil {
				s.state.Cloudflare = &cf
			}
		case "notify":
			var nf notify.Config
			if err := json.Unmarshal([]byte(v), &nf); err == nil {
				s.state.Notify = &nf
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
	hasDB, err := s.hasAgentDBData(ctx)
	if err != nil {
		log.Printf("[master] warn: check agent db state failed: %v", err)
	}

	if !hasDB {
		if raw, readErr := os.ReadFile(s.statePath); readErr == nil {
			var loaded persistedState
			if jsonErr := json.Unmarshal(raw, &loaded); jsonErr != nil {
				log.Printf("[master] warn: failed to parse legacy state file %s: %v", s.statePath, jsonErr)
				return
			}
			s.applyLoadedPersistedStateLocked(loaded)
			s.migrateLegacyClientsToUsersLocked()
			s.migrateLegacyOutboundsToGlobalLocked()
			s.migrateLegacyRulesToProfilesLocked()
			for _, ib := range s.state.Inbounds {
				if ib != nil && isInternalRelayInbound(ib) {
					s.hydrateShareLinksLocked(ib)
				}
			}
			if err := s.persistAllStateToDBLocked(ctx); err != nil {
				log.Printf("[master] warn: migrate legacy master-state.json to SQLite failed: %v", err)
				return
			}
			migratedPath := s.statePath + ".migrated"
			if renErr := os.Rename(s.statePath, migratedPath); renErr != nil {
				log.Printf("[master] warn: rename migrated state file failed: %v", renErr)
			} else {
				log.Printf("[master] migrated legacy %s to SQLite (archived at %s)", s.statePath, migratedPath)
			}
			return
		}
		return
	}

	if err := s.loadStateFromDB(ctx); err != nil {
		log.Printf("[master] warn: load state from SQLite failed: %v", err)
		return
	}

	migrated := s.migrateLegacyClientsToUsersLocked()
	if s.migrateLegacyOutboundsToGlobalLocked() {
		migrated = true
	}
	if s.migrateLegacyRulesToProfilesLocked() {
		migrated = true
	}
	for _, ib := range s.state.Inbounds {
		if ib != nil && isInternalRelayInbound(ib) {
			s.hydrateShareLinksLocked(ib)
		}
	}
	if migrated {
		s.saveStateLocked()
	}
}

func (s *MasterServer) applyLoadedPersistedStateLocked(loaded persistedState) {
	if loaded.Workers != nil {
		s.state.Workers = loaded.Workers
	}
	if loaded.Inbounds != nil {
		s.state.Inbounds = loaded.Inbounds
	}
	if loaded.Users != nil {
		s.state.Users = loaded.Users
	}
	if loaded.Hosts != nil {
		s.state.Hosts = loaded.Hosts
	}
	if loaded.GlobalOutbounds != nil {
		s.state.GlobalOutbounds = loaded.GlobalOutbounds
	}
	if loaded.RoutingProfiles != nil {
		s.state.RoutingProfiles = loaded.RoutingProfiles
	}
	if loaded.Balancers != nil {
		s.state.Balancers = loaded.Balancers
	}
	if loaded.Observatory != nil {
		s.state.Observatory = loaded.Observatory
	}
	if loaded.WorkerDefaultOutbound != nil {
		s.state.WorkerDefaultOutbound = loaded.WorkerDefaultOutbound
	}
	if loaded.Versions != nil {
		s.state.Versions = loaded.Versions
	}
	if loaded.Outbounds != nil {
		s.state.Outbounds = loaded.Outbounds
	}
	if loaded.Rules != nil {
		s.state.Rules = loaded.Rules
	}
	if loaded.Cloudflare != nil {
		s.state.Cloudflare = loaded.Cloudflare
	}
	if loaded.ManagedCerts != nil {
		s.state.ManagedCerts = loaded.ManagedCerts
	}
	if loaded.Notify != nil {
		s.state.Notify = loaded.Notify
	}
	if loaded.TrafficHistory != nil {
		s.state.TrafficHistory = loaded.TrafficHistory
	}
	if loaded.NetDiagHistory != nil {
		s.state.NetDiagHistory = loaded.NetDiagHistory
	}
}

func (s *MasterServer) saveStateLocked() {
	if s.dirtyWorkers != nil {
		clear(s.dirtyWorkers)
	}
	if err := s.persistAllStateToDBLocked(context.Background()); err != nil {
		log.Printf("[master] warn: save state to SQLite failed: %v", err)
	}
}

func (s *MasterServer) persistAllStateToDBLocked(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	return s.store.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		tables := []string{
			"agent_workers",
			"agent_inbounds",
			"agent_users",
			"agent_hosts",
			"agent_global_outbounds",
			"agent_routing_profiles",
			"agent_balancers",
			"agent_worker_state",
			"agent_managed_certs",
			"agent_kv_config",
			"agent_traffic_history",
			"agent_netdiag_history",
		}
		for _, tbl := range tables {
			if _, err := tx.ExecContext(txCtx, "DELETE FROM "+tbl); err != nil {
				return err
			}
		}

		for id, wk := range s.state.Workers {
			if wk == nil {
				continue
			}
			raw, err := json.Marshal(wk)
			if err != nil {
				return err
			}
			var lastSeen any
			if !wk.LastSeen.IsZero() {
				lastSeen = wk.LastSeen.UTC().Format(time.RFC3339Nano)
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_workers (id, name, region, public_host, online, last_seen, data, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
				id, wk.Name, wk.Region, wk.PublicHost, boolToInt(wk.Online), lastSeen, string(raw),
			); err != nil {
				return err
			}
		}

		for id, ib := range s.state.Inbounds {
			if ib == nil {
				continue
			}
			raw, err := json.Marshal(ib)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_inbounds (id, worker_id, protocol, port, enabled, data, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
				id, ib.WorkerID, ib.Protocol, ib.Port, boolToInt(ib.Enabled), string(raw),
			); err != nil {
				return err
			}
		}

		for id, u := range s.state.Users {
			if u == nil {
				continue
			}
			raw, err := json.Marshal(u)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_users (id, enabled, data, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
				id, boolToInt(u.Enable), string(raw),
			); err != nil {
				return err
			}
		}

		for id, h := range s.state.Hosts {
			if h == nil {
				continue
			}
			raw, err := json.Marshal(h)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_hosts (id, enabled, data, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
				id, boolToInt(h.Enabled), string(raw),
			); err != nil {
				return err
			}
		}

		for id, g := range s.state.GlobalOutbounds {
			if g == nil {
				continue
			}
			raw, err := json.Marshal(g)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_global_outbounds (id, enabled, data, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
				id, boolToInt(g.Enabled), string(raw),
			); err != nil {
				return err
			}
		}

		for id, rp := range s.state.RoutingProfiles {
			if rp == nil {
				continue
			}
			raw, err := json.Marshal(rp)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_routing_profiles (id, enabled, data, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
				id, boolToInt(rp.Enabled), string(raw),
			); err != nil {
				return err
			}
		}

		for id, b := range s.state.Balancers {
			if b == nil {
				continue
			}
			raw, err := json.Marshal(b)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_balancers (id, enabled, data, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
				id, boolToInt(b.Enabled), string(raw),
			); err != nil {
				return err
			}
		}

		workerStateIDs := make(map[string]struct{})
		for wid := range s.state.Versions {
			workerStateIDs[wid] = struct{}{}
		}
		for wid := range s.state.WorkerDefaultOutbound {
			workerStateIDs[wid] = struct{}{}
		}
		for wid := range s.state.Outbounds {
			workerStateIDs[wid] = struct{}{}
		}
		for wid := range s.state.Rules {
			workerStateIDs[wid] = struct{}{}
		}
		for wid := range workerStateIDs {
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
				return err
			}
			rulesJSON, err := json.Marshal(rules)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_worker_state (worker_id, config_version, default_outbound, outbounds_json, rules_json, updated_at)
				 VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
				wid, s.state.Versions[wid], s.state.WorkerDefaultOutbound[wid], string(outJSON), string(rulesJSON),
			); err != nil {
				return err
			}
		}

		for domain, rec := range s.state.ManagedCerts {
			if rec == nil {
				continue
			}
			targets := rec.TargetWorkerIDs
			if targets == nil {
				targets = []string{}
			}
			targetsJSON, err := json.Marshal(targets)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_managed_certs (domain, email, method, target_worker_ids_json, updated_at)
				 VALUES (?, ?, ?, ?, ?)`,
				domain, rec.Email, rec.Method, string(targetsJSON), rec.UpdatedAt,
			); err != nil {
				return err
			}
		}

		if s.state.Observatory != nil {
			raw, err := json.Marshal(s.state.Observatory)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_kv_config (key, value_json, updated_at) VALUES ('observatory', ?, CURRENT_TIMESTAMP)`,
				string(raw),
			); err != nil {
				return err
			}
		}
		if s.state.Cloudflare != nil {
			raw, err := json.Marshal(s.state.Cloudflare)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_kv_config (key, value_json, updated_at) VALUES ('cloudflare', ?, CURRENT_TIMESTAMP)`,
				string(raw),
			); err != nil {
				return err
			}
		}
		if s.state.Notify != nil {
			raw, err := json.Marshal(s.state.Notify)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_kv_config (key, value_json, updated_at) VALUES ('notify', ?, CURRENT_TIMESTAMP)`,
				string(raw),
			); err != nil {
				return err
			}
		}

		for wid, buckets := range s.state.TrafficHistory {
			for _, b := range buckets {
				if _, err := tx.ExecContext(
					txCtx,
					`INSERT INTO agent_traffic_history (worker_id, hour, up, down, updated_at)
					 VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)`,
					wid, b.Hour, b.Up, b.Down,
				); err != nil {
					return err
				}
			}
		}

		for wid, points := range s.state.NetDiagHistory {
			for _, pt := range points {
				raw, err := json.Marshal(pt)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(
					txCtx,
					`INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json, updated_at)
					 VALUES (?, ?, ?, CURRENT_TIMESTAMP)
					 ON CONFLICT(worker_id, tested_at) DO UPDATE SET data_json = excluded.data_json, updated_at = CURRENT_TIMESTAMP`,
					wid, pt.TestedAt, string(raw),
				); err != nil {
					return err
				}
			}
		}

		synced, removed, err := s.syncAgentNodesInTxLocked(txCtx, tx)
		if err != nil {
			return err
		}
		s.lastNodeSyncSynced = synced
		s.lastNodeSyncRemoved = removed

		return nil
	})
}

// syncAgentNodesInTxLocked atomically projects active materialized Agent clients and host variants
// into the MiSub `nodes` table (`agent:{inboundId}:{clientId}*`) within the same SQLite transaction.
func (s *MasterServer) syncAgentNodesInTxLocked(txCtx context.Context, tx *sql.Tx) (int, int, error) {
	var hasNodesTable int
	if err := tx.QueryRowContext(
		txCtx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'nodes'`,
	).Scan(&hasNodesTable); err != nil {
		return 0, 0, err
	}
	if hasNodesTable == 0 {
		return 0, 0, nil
	}

	now := time.Now()
	nowMs := now.UnixMilli()
	nowISO := now.UTC().Format(time.RFC3339Nano)

	type desiredAgentNode struct {
		ID       string
		Name     string
		URL      string
		Tags     []string
		Protocol string
		Notes    string
	}
	desired := make(map[string]desiredAgentNode)

	inboundIDs := make([]string, 0, len(s.state.Inbounds))
	for id := range s.state.Inbounds {
		inboundIDs = append(inboundIDs, id)
	}
	sort.Strings(inboundIDs)

	for _, ibID := range inboundIDs {
		ib := s.state.Inbounds[ibID]
		if ib == nil || isInternalRelayInbound(ib) || !ib.Enabled {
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
				ID:       primaryID,
				Name:     nodeName,
				URL:      shareLink,
				Tags:     []string{"Agent", protoTag},
				Protocol: proto,
				Notes:    fmt.Sprintf("Worker: %s · Inbound: %s", ib.WorkerID, inboundLabel),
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
					ID:       varID,
					Name:     varName,
					URL:      hlLink,
					Tags:     tags,
					Protocol: proto,
					Notes:    fmt.Sprintf("Worker: %s · Inbound: %s · Host: %s", ib.WorkerID, inboundLabel, hl.Address),
				}
			}
		}
	}

	existing := make(map[string]map[string]any)
	rows, err := tx.QueryContext(txCtx, `SELECT id, data, config_version FROM nodes WHERE id LIKE 'agent:%'`)
	if err != nil {
		return 0, 0, err
	}
	for rows.Next() {
		var id, raw string
		var cfgVer sql.NullInt64
		if scanErr := rows.Scan(&id, &raw, &cfgVer); scanErr != nil {
			_ = rows.Close()
			return 0, 0, scanErr
		}
		m := make(map[string]any)
		if err := json.Unmarshal([]byte(raw), &m); err == nil {
			if cfgVer.Valid && cfgVer.Int64 >= 1 {
				m["_cfgVer"] = cfgVer.Int64
			} else {
				m["_cfgVer"] = int64(1)
			}
			existing[id] = m
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, 0, err
	}
	_ = rows.Close()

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
		var cfgVer int64 = 1
		if prev != nil {
			if cv, ok := prev["_cfgVer"].(int64); ok && cv >= 1 {
				cfgVer = cv
			}
			for _, keepKey := range []string{"sortIndex", "createdAt", "colorTag", "latency", "status", "latencyMode", "lastTestedAt"} {
				if val, exists := prev[keepKey]; exists && val != nil {
					if keepKey == "latency" || keepKey == "status" || keepKey == "latencyMode" || keepKey == "lastTestedAt" {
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
			prevTagsBytes, _ := json.Marshal(prev["tags"])
			nextTagsBytes, _ := json.Marshal(d.Tags)
			if prevName == d.Name &&
				prevURL == d.URL &&
				prevNotes == d.Notes &&
				prevProto == d.Protocol &&
				prevEnabled &&
				string(prevTagsBytes) == string(nextTagsBytes) {
				// No visual/config change: keep row untouched without bumping updated_at or config_version
				continue
			}
			nodeMap["updatedAt"] = nowISO
			cfgVer++
		} else {
			nodeMap["createdAt"] = nowISO
			nodeMap["updatedAt"] = nowISO
		}
		delete(nodeMap, "configVersion")
		delete(nodeMap, "version")
		rawJSON, err := json.Marshal(nodeMap)
		if err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO nodes (id, data, config_version, created_at, updated_at)
			 VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			 ON CONFLICT(id) DO UPDATE SET
			   data = excluded.data,
			   config_version = excluded.config_version,
			   updated_at = CURRENT_TIMESTAMP`,
			d.ID,
			string(rawJSON),
			cfgVer,
		); err != nil {
			return 0, 0, err
		}
		synced++
	}

	removed := 0
	for existingID := range existing {
		if _, stillDesired := desired[existingID]; !stillDesired {
			if _, err := tx.ExecContext(txCtx, `DELETE FROM nodes WHERE id = ?`, existingID); err != nil {
				return 0, 0, err
			}
			removed++
		}
	}

	return synced, removed, nil
}

type workerFlushItem struct {
	id       string
	name     string
	region   string
	host     string
	online   int
	lastSeen any
	data     string
}

// flushDirtyWorkers persists throttled in-memory worker telemetry updates to SQLite.
func (s *MasterServer) flushDirtyWorkers() error {
	if s.store == nil {
		return nil
	}
	s.mu.Lock()
	if len(s.dirtyWorkers) == 0 {
		s.mu.Unlock()
		return nil
	}
	ids := make([]string, 0, len(s.dirtyWorkers))
	for id := range s.dirtyWorkers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	items := make([]workerFlushItem, 0, len(ids))
	for _, id := range ids {
		wk := s.state.Workers[id]
		if wk == nil {
			continue
		}
		raw, err := json.Marshal(wk)
		if err != nil {
			continue
		}
		var lastSeen any
		if !wk.LastSeen.IsZero() {
			lastSeen = wk.LastSeen.UTC().Format(time.RFC3339Nano)
		}
		items = append(items, workerFlushItem{
			id:       id,
			name:     wk.Name,
			region:   wk.Region,
			host:     wk.PublicHost,
			online:   boolToInt(wk.Online),
			lastSeen: lastSeen,
			data:     string(raw),
		})
	}
	clear(s.dirtyWorkers)
	s.mu.Unlock()

	if len(items) == 0 {
		return nil
	}

	return s.store.WithTx(context.Background(), func(txCtx context.Context, tx *sql.Tx) error {
		for _, item := range items {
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
		return nil
	})
}

// SetCertsDir replaces the Master certificate manager directory.
func (s *MasterServer) SetCertsDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.certMgr = newCertManager(dir)
}

// SetRepoSlug updates the allowed GitHub repository slug for worker proxy relay.
func (s *MasterServer) SetRepoSlug(slug string) {
	if trimmed := strings.TrimSpace(slug); trimmed != "" {
		s.mu.Lock()
		s.repoSlug = trimmed
		s.mu.Unlock()
	}
}
