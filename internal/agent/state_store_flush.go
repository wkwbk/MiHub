package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/certmgr/acmedns"
	"github.com/wkwbk/MiHub/internal/agent/probe"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/certstore"
)

type workerFlushItem struct {
	id            string
	name          string
	region        string
	host          string
	online        int
	lastSeen      any
	lastSeenStr   string
	canonicalData string
	data          string
}

type inboundFlushItem struct {
	id       string
	workerID string
	protocol string
	port     int
	enabled  int
	tag      string
	up       int64
	down     int64
	data     string
}

type userFlushItem struct {
	id         string
	enabled    int
	email      string
	expiryTime int64
	totalBytes int64
	up         int64
	down       int64
	kind       string
	data       string
}

type trafficHistoryFlushItem struct {
	workerID string
	buckets  []protocol.TrafficBucket
}

type netDiagHistoryFlushItem struct {
	workerID string
	points   []protocol.NetDiagHistoryPoint
	digest   string
}

func cloneNetDiagPoint(pt protocol.NetDiagHistoryPoint) protocol.NetDiagHistoryPoint {
	return protocol.NetDiagHistoryPoint{
		TestedAt:  pt.TestedAt,
		Latencies: maps.Clone(pt.Latencies),
		Losses:    maps.Clone(pt.Losses),
	}
}

func cloneNetDiagPoints(pts []protocol.NetDiagHistoryPoint) []protocol.NetDiagHistoryPoint {
	if len(pts) == 0 {
		return nil
	}
	out := make([]protocol.NetDiagHistoryPoint, len(pts))
	for i, pt := range pts {
		out[i] = cloneNetDiagPoint(pt)
	}
	return out
}

func netDiagPointEqual(a, b protocol.NetDiagHistoryPoint) bool {
	return a.TestedAt == b.TestedAt &&
		maps.Equal(a.Latencies, b.Latencies) &&
		maps.Equal(a.Losses, b.Losses)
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

func syncNetDiagHistoryInTx(
	txCtx context.Context,
	tx *sql.Tx,
	item netDiagHistoryFlushItem,
	prevPoints map[string]protocol.NetDiagHistoryPoint,
) error {
	if len(item.points) == 0 {
		_, err := tx.ExecContext(txCtx, `DELETE FROM agent_netdiag_history WHERE worker_id = ?`, item.workerID)
		return err
	}
	if prevPoints == nil {
		if _, err := tx.ExecContext(txCtx, `DELETE FROM agent_netdiag_history WHERE worker_id = ?`, item.workerID); err != nil {
			return err
		}
		for _, pt := range item.points {
			raw, err := json.Marshal(pt)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json, updated_at)
				 VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
				item.workerID, pt.TestedAt, string(raw),
			); err != nil {
				return err
			}
		}
		return nil
	}

	desired := make(map[string]struct{}, len(item.points))
	for _, pt := range item.points {
		desired[pt.TestedAt] = struct{}{}
		prevPt, existed := prevPoints[pt.TestedAt]
		if !existed || !netDiagPointEqual(prevPt, pt) {
			raw, err := json.Marshal(pt)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json, updated_at)
				 VALUES (?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(worker_id, tested_at) DO UPDATE SET
				   data_json = excluded.data_json,
				   updated_at = CURRENT_TIMESTAMP`,
				item.workerID, pt.TestedAt, string(raw),
			); err != nil {
				return err
			}
		}
	}
	for oldTestedAt := range prevPoints {
		if _, keep := desired[oldTestedAt]; !keep {
			if _, err := tx.ExecContext(
				txCtx,
				`DELETE FROM agent_netdiag_history WHERE worker_id = ? AND tested_at = ?`,
				item.workerID, oldTestedAt,
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func updatePersistedNetDiagEntry(dst map[string]map[string]protocol.NetDiagHistoryPoint, item netDiagHistoryFlushItem) {
	if dst == nil {
		return
	}
	if len(item.points) == 0 {
		delete(dst, item.workerID)
		return
	}
	pm := make(map[string]protocol.NetDiagHistoryPoint, len(item.points))
	for _, pt := range item.points {
		pm[pt.TestedAt] = cloneNetDiagPoint(pt)
	}
	dst[item.workerID] = pm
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

// FlushDirtyTelemetry triggers an immediate incremental telemetry and member-traffic flush to SQLite.
func (s *MasterServer) FlushDirtyTelemetry() error {
	return s.flushDirtyWorkers()
}

// flushDirtyWorkers persists throttled in-memory worker telemetry & traffic updates to SQLite incrementally.
func (s *MasterServer) flushDirtyWorkers() error {
	if s.store == nil {
		return nil
	}
	s.mu.Lock()
	if len(s.dirtyWorkers) == 0 && len(s.dirtyInbounds) == 0 && len(s.dirtyUsers) == 0 &&
		len(s.dirtyTrafficWorkers) == 0 && len(s.dirtyNetDiagWorkers) == 0 && len(s.dirtyMemberTraffic) == 0 {
		s.mu.Unlock()
		return nil
	}

	workerIDs := make([]string, 0, len(s.dirtyWorkers))
	for id := range s.dirtyWorkers {
		workerIDs = append(workerIDs, id)
	}
	slices.Sort(workerIDs)
	workers := make([]workerFlushItem, 0, len(workerIDs))
	for _, id := range workerIDs {
		wk := s.state.Workers[id]
		if wk == nil {
			continue
		}
		canonicalJSON, dbJSON, err := encodeWorkerForDB(wk, s.keyring)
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
			id:            id,
			name:          wk.Name,
			region:        wk.Region,
			host:          wk.PublicHost,
			online:        boolToInt(wk.Online),
			lastSeen:      lastSeen,
			lastSeenStr:   lastSeenStr,
			canonicalData: canonicalJSON,
			data:          dbJSON,
		})
	}

	inboundIDs := make([]string, 0, len(s.dirtyInbounds))
	for id := range s.dirtyInbounds {
		inboundIDs = append(inboundIDs, id)
	}
	slices.Sort(inboundIDs)
	inbounds := make([]inboundFlushItem, 0, len(inboundIDs))
	for _, id := range inboundIDs {
		ib := s.state.Inbounds[id]
		if ib == nil {
			continue
		}
		row, err := encodeInboundRow(ib)
		if err != nil {
			continue
		}
		inbounds = append(inbounds, row)
	}

	userIDs := make([]string, 0, len(s.dirtyUsers))
	for id := range s.dirtyUsers {
		userIDs = append(userIDs, id)
	}
	slices.Sort(userIDs)
	users := make([]userFlushItem, 0, len(userIDs))
	for _, id := range userIDs {
		u := s.state.Users[id]
		if u == nil {
			continue
		}
		row, err := encodeUserRow(u)
		if err != nil {
			continue
		}
		users = append(users, row)
	}

	trafficWorkerIDs := make([]string, 0, len(s.dirtyTrafficWorkers))
	for id := range s.dirtyTrafficWorkers {
		trafficWorkerIDs = append(trafficWorkerIDs, id)
	}
	slices.Sort(trafficWorkerIDs)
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
	slices.Sort(diagWorkerIDs)
	diagItems := make([]netDiagHistoryFlushItem, 0, len(diagWorkerIDs))
	for _, wid := range diagWorkerIDs {
		if _, exists := s.state.Workers[wid]; !exists {
			continue
		}
		pts := s.state.NetDiagHistory[wid]
		diagItems = append(diagItems, netDiagHistoryFlushItem{
			workerID: wid,
			points:   cloneNetDiagPoints(pts),
			digest:   digestNetDiagPoints(pts),
		})
	}

	type memberTrafficFlushItem struct {
		key     memberTrafficBucketKey
		counter protocol.TrafficCounter
	}
	memberTrafficItems := make([]memberTrafficFlushItem, 0, len(s.dirtyMemberTraffic))
	for bk, cnt := range s.dirtyMemberTraffic {
		if cnt.Up > 0 || cnt.Down > 0 {
			memberTrafficItems = append(memberTrafficItems, memberTrafficFlushItem{key: bk, counter: cnt})
		}
	}
	clear(s.dirtyMemberTraffic)

	s.clearIncrementalDirtyMapsLocked()
	// Acquire persistMu before releasing s.mu to maintain strict lock order (mu -> persistMu)
	// and prevent incremental flushes from interleaving behind a newer full saveStateLocked.
	s.persistMu.Lock()
	s.mu.Unlock()

	if len(workers) == 0 && len(inbounds) == 0 && len(users) == 0 && len(trafficItems) == 0 && len(diagItems) == 0 && len(memberTrafficItems) == 0 {
		s.persistMu.Unlock()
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
				return err
			}
		}
		for _, item := range users {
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
				return err
			}
		}
		for _, item := range trafficItems {
			if err := syncTrafficHistoryInTx(txCtx, tx, item, s.persistedTrafficBuckets[item.workerID]); err != nil {
				return err
			}
		}
		for _, item := range diagItems {
			if err := syncNetDiagHistoryInTx(txCtx, tx, item, s.persistedNetDiag[item.workerID]); err != nil {
				return err
			}
		}
		for _, item := range memberTrafficItems {
			if _, err := tx.ExecContext(
				txCtx,
				`INSERT INTO agent_member_traffic_history (member_id, worker_id, inbound_id, hour, up, down, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
				 ON CONFLICT(member_id, worker_id, inbound_id, hour) DO UPDATE SET
				   up = agent_member_traffic_history.up + excluded.up,
				   down = agent_member_traffic_history.down + excluded.down,
				   updated_at = CURRENT_TIMESTAMP`,
				item.key.MemberID, item.key.WorkerID, item.key.InboundID, item.key.Hour, item.counter.Up, item.counter.Down,
			); err != nil {
				return err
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
				m[item.id] = digestWorkerRow(item.name, item.region, item.host, item.online, item.lastSeenStr, item.canonicalData)
			}
		}
		if len(inbounds) > 0 {
			m := ensureTbl("agent_inbounds")
			for _, item := range inbounds {
				m[item.id] = digestInboundRow(item.workerID, item.protocol, item.port, item.enabled, item.tag, item.up, item.down, item.data)
			}
		}
		if len(users) > 0 {
			m := ensureTbl("agent_users")
			for _, item := range users {
				m[item.id] = digestUserRow(item.enabled, item.email, item.expiryTime, item.totalBytes, item.up, item.down, item.kind, item.data)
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
			if s.persistedNetDiag == nil {
				s.persistedNetDiag = make(map[string]map[string]protocol.NetDiagHistoryPoint)
			}
			for _, item := range diagItems {
				if len(item.points) == 0 {
					delete(m, item.workerID)
				} else {
					m[item.workerID] = item.digest
				}
				updatePersistedNetDiagEntry(s.persistedNetDiag, item)
			}
		}
		s.persistMu.Unlock()
		return nil
	}
	s.persistMu.Unlock()

	// Re-mark failed dirty keys after releasing persistMu (preserving strict mu -> persistMu order)
	// so transient SQLite errors are retried on the next flush tick instead of silently dropped.
	s.mu.Lock()
	for _, item := range workers {
		if _, ok := s.state.Workers[item.id]; ok {
			s.dirtyWorkers[item.id] = true
		}
	}
	for _, item := range inbounds {
		if _, ok := s.state.Inbounds[item.id]; ok {
			s.dirtyInbounds[item.id] = true
		}
	}
	for _, item := range users {
		if _, ok := s.state.Users[item.id]; ok {
			s.dirtyUsers[item.id] = true
		}
	}
	for _, item := range trafficItems {
		if _, ok := s.state.Workers[item.workerID]; ok {
			s.dirtyTrafficWorkers[item.workerID] = true
		}
	}
	for _, item := range diagItems {
		if _, ok := s.state.Workers[item.workerID]; ok {
			s.dirtyNetDiagWorkers[item.workerID] = true
		}
	}
	if len(memberTrafficItems) > 0 {
		if s.dirtyMemberTraffic == nil {
			s.dirtyMemberTraffic = make(map[memberTrafficBucketKey]protocol.TrafficCounter)
		}
		for _, item := range memberTrafficItems {
			cur := s.dirtyMemberTraffic[item.key]
			cur.Up += item.counter.Up
			cur.Down += item.counter.Down
			s.dirtyMemberTraffic[item.key] = cur
		}
	}
	s.mu.Unlock()
	return err
}

// SetCertsDir replaces the Master certificate manager directory.
func (s *MasterServer) SetCertsDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cs := certstore.New(dir)
	s.certStore = cs
	s.dnsIssuer = acmedns.NewIssuer(cs)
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

func (s *MasterServer) getProbeXrayBin() string {
	s.mu.RLock()
	bin := s.probeXrayBin
	s.mu.RUnlock()
	return bin
}

// SetProbeMihomoBin configures the explicit mihomo probe binary path.
func (s *MasterServer) SetProbeMihomoBin(binPath string) {
	trimmed := strings.TrimSpace(binPath)
	s.mu.Lock()
	s.probeMihomoBin = trimmed
	mgr := s.coreMgr
	s.mu.Unlock()
	if mgr != nil {
		mgr.SetExplicitBin(probe.EngineMihomo, trimmed)
	}
	s.invalidateProbeCoresCache()
}

func (s *MasterServer) getProbeMihomoBin() string {
	s.mu.RLock()
	bin := s.probeMihomoBin
	s.mu.RUnlock()
	return bin
}
