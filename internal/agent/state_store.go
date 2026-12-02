package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr"
	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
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
		if err := s.saveStateLocked(); err != nil {
			log.Printf("[master] warn: persist migrated state failed: %v", err)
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

func (s *MasterServer) persistAllStateToDBLocked(ctx context.Context) (int, int, error) {
	if s.store == nil {
		return 0, 0, nil
	}
	var syncedCount, removedCount int
	err := s.store.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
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
		syncedCount = synced
		removedCount = removed

		return nil
	})
	return syncedCount, removedCount, err
}

// syncAgentNodesInTxLocked atomically projects active materialized Agent clients and host variants
// into the MiHub `nodes` table (`agent:{inboundId}:{clientId}*`) within the same SQLite transaction.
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
}

type netDiagFlushPoint struct {
	testedAt string
	data     string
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
		var lastSeen any
		if !wk.LastSeen.IsZero() {
			lastSeen = wk.LastSeen.UTC().Format(time.RFC3339Nano)
		}
		workers = append(workers, workerFlushItem{
			id:       id,
			name:     wk.Name,
			region:   wk.Region,
			host:     wk.PublicHost,
			online:   boolToInt(wk.Online),
			lastSeen: lastSeen,
			data:     string(raw),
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

	return s.store.WithTx(context.Background(), func(txCtx context.Context, tx *sql.Tx) error {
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
