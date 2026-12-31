package agent

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/secrets"
)

func TestHeartbeatTelemetryThrottledAndFlushedOnClose(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer failed: %v", err)
	}

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-hb",
		Name:       "HB-Node",
		PublicHost: "hb.example.com",
	})

	testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID:          "wk-hb",
		AppliedHash: "test-hash",
		Cores: map[string]protocol.CoreRuntimeStatus{
			"xray": {Installed: true, Running: true, Version: "25.1.1"},
		},
		Metrics: &protocol.HostMetrics{
			CPUPercent:    12.5,
			MemUsedBytes:  1024 * 1024 * 256,
			MemTotalBytes: 1024 * 1024 * 1024,
		},
	})

	srv.mu.RLock()
	dirty := srv.dirtyWorkers["wk-hb"]
	srv.mu.RUnlock()
	if !dirty {
		t.Fatalf("expected telemetry-only heartbeat to mark worker dirty instead of synchronous full DB rewrite")
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Reopen and verify telemetry was flushed on Close().
	srv2, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 2 failed: %v", err)
	}
	defer srv2.Close()

	srv2.mu.RLock()
	wk := srv2.state.Workers["wk-hb"]
	srv2.mu.RUnlock()
	if wk == nil || !wk.CoreStatus("xray").Running || wk.CoreStatus("xray").Version != "25.1.1" || wk.Metrics == nil || wk.Metrics.CPUPercent != 12.5 {
		t.Fatalf("expected flushed worker telemetry after reopen, got %+v", wk)
	}
}

func TestIncrementalStateStoreDiffPersistence(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	srv.mu.Lock()
	srv.state.Workers["w1"] = &protocol.WorkerInfo{ID: "w1", Name: "Worker1", PublicHost: "1.1.1.1", Online: true, LastSeen: time.Now().UTC()}
	srv.state.Inbounds["ib1"] = &protocol.InboundSpec{ID: "ib1", WorkerID: "w1", Protocol: "vless", Port: 443, Enabled: true}
	srv.state.Users["u1"] = &protocol.UserSpec{ID: "u1", Email: "u1@example.com", UUID: "uuid-1", Enable: true}
	srv.state.Users["u2"] = &protocol.UserSpec{ID: "u2", Email: "u2@example.com", UUID: "uuid-2", Enable: true}
	srv.state.Hosts["h1"] = &protocol.HostOverrideSpec{ID: "h1", Enabled: true}
	srv.state.GlobalOutbounds["go1"] = &protocol.GlobalOutboundSpec{ID: "go1", Tag: "direct", Protocol: "freedom", Enabled: true}
	srv.state.RoutingProfiles["rp1"] = &protocol.RoutingProfileSpec{ID: "rp1", Name: "default", Enabled: true}
	srv.state.Balancers["b1"] = &protocol.BalancerSpec{ID: "b1", Tag: "bal1", Enabled: true}
	srv.state.WorkerDefaultOutbound["w1"] = "direct"
	srv.state.ManagedCerts["a.example.com"] = &managedCertRecord{Domain: "a.example.com", Email: "admin@example.com", Method: "dns", AutoRenew: true, TargetWorkerIDs: []string{"w1"}, UpdatedAt: "2026-01-01T00:00:00Z"}
	srv.state.Observatory = &protocol.ObservatoryConfig{SubjectSelector: []string{"proxy"}}
	srv.state.DNSProviders["cf-default"] = &dnsProviderRecord{
		ID:        "cf-default",
		Name:      "Cloudflare",
		Type:      dnsProviderTypeCloudflare,
		Config:    dnsProviderConfig{APIToken: "cf-tok-1"},
		IsDefault: true,
		CreatedAt: "2026-01-01T00:00:00Z",
		UpdatedAt: "2026-01-01T00:00:00Z",
	}
	srv.state.TrafficHistory["w1"] = []protocol.TrafficBucket{{Hour: "2026-01-01T00", Up: 100, Down: 200}}
	srv.state.NetDiagHistory["w1"] = []protocol.NetDiagHistoryPoint{{TestedAt: "2026-01-01T00:00:00Z"}}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	ctx := context.Background()
	tables := []string{
		"agent_workers", "agent_inbounds", "agent_users", "agent_hosts",
		"agent_global_outbounds", "agent_routing_profiles", "agent_balancers",
		"agent_worker_state", "agent_dns_providers", "agent_managed_certs", "agent_kv_config",
		"agent_traffic_history", "agent_netdiag_history",
	}
	err = srv.store.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, `CREATE TABLE audit_writes (tbl TEXT, op TEXT, key TEXT)`); err != nil {
			return err
		}
		keyCols := map[string]string{
			"agent_worker_state":    "worker_id",
			"agent_managed_certs":   "domain",
			"agent_kv_config":       "key",
			"agent_traffic_history": "worker_id",
			"agent_netdiag_history": "worker_id",
		}
		for _, tbl := range tables {
			kcol := "id"
			if c, ok := keyCols[tbl]; ok {
				kcol = c
			}
			for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
				rowRef := "NEW." + kcol
				if op == "DELETE" {
					rowRef = "OLD." + kcol
				}
				stmt := fmt.Sprintf(
					`CREATE TRIGGER trig_%s_%s AFTER %s ON %s BEGIN INSERT INTO audit_writes (tbl, op, key) VALUES ('%s', '%s', %s); END`,
					tbl, op, op, tbl, tbl, op, rowRef,
				)
				if _, err := tx.ExecContext(txCtx, stmt); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("create triggers: %v", err)
	}

	readAudit := func() map[string]int {
		rows, err := srv.store.Reader.QueryContext(ctx, `SELECT tbl || ':' || op || ':' || key, COUNT(*) FROM audit_writes GROUP BY 1`)
		if err != nil {
			t.Fatalf("read audit: %v", err)
		}
		defer rows.Close()
		out := make(map[string]int)
		for rows.Next() {
			var k string
			var cnt int
			if err := rows.Scan(&k, &cnt); err != nil {
				t.Fatalf("scan audit: %v", err)
			}
			out[k] = cnt
		}
		_, _ = srv.store.Writer.ExecContext(ctx, `DELETE FROM audit_writes`)
		return out
	}

	// 1. No-op save emits zero writes across all 12 tables.
	srv.mu.Lock()
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("noop saveStateLocked: %v", err)
	}
	srv.mu.Unlock()
	if got := readAudit(); len(got) != 0 {
		t.Fatalf("expected 0 SQLite writes on unchanged save, got %+v", got)
	}

	// 2. Updating a single user touches ONLY agent_users u1 (not u2, not other 11 tables).
	srv.mu.Lock()
	srv.state.Users["u1"].Enable = false
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("single-user update saveStateLocked: %v", err)
	}
	srv.mu.Unlock()
	got := readAudit()
	if len(got) != 1 || got["agent_users:UPDATE:u1"] != 1 {
		t.Fatalf("expected only agent_users:UPDATE:u1=1, got %+v", got)
	}

	// 3. flushDirtyWorkers updates SQLite and keeps persistedDigests synced so immediate save emits 0 writes.
	srv.mu.Lock()
	srv.state.Workers["w1"].Region = "JP"
	srv.dirtyWorkers["w1"] = true
	srv.mu.Unlock()
	if err := srv.flushDirtyWorkers(); err != nil {
		t.Fatalf("flushDirtyWorkers: %v", err)
	}
	got = readAudit()
	if len(got) != 1 || got["agent_workers:UPDATE:w1"] != 1 {
		t.Fatalf("expected only agent_workers:UPDATE:w1=1 on flush, got %+v", got)
	}
	srv.mu.Lock()
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("post-flush saveStateLocked: %v", err)
	}
	srv.mu.Unlock()
	if got := readAudit(); len(got) != 0 {
		t.Fatalf("expected 0 writes after flushDirtyWorkers synced digest, got %+v", got)
	}

	// 4. Deleting u2 and balancer b1 deletes only those two rows.
	srv.mu.Lock()
	delete(srv.state.Users, "u2")
	delete(srv.state.Balancers, "b1")
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("delete saveStateLocked: %v", err)
	}
	srv.mu.Unlock()
	got = readAudit()
	if len(got) != 2 || got["agent_users:DELETE:u2"] != 1 || got["agent_balancers:DELETE:b1"] != 1 {
		t.Fatalf("expected only u2 and b1 deletes, got %+v", got)
	}

	_ = srv.Close()

	// Reopen DB and confirm state integrity + clean noop reload.
	srv2, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("reopen NewMasterServer: %v", err)
	}
	defer srv2.Close()

	srv2.mu.Lock()
	if srv2.state.Users["u1"] == nil || srv2.state.Users["u1"].Enable {
		srv2.mu.Unlock()
		t.Fatalf("expected u1 persisted with Enable=false, got %+v", srv2.state.Users["u1"])
	}
	if _, hasU2 := srv2.state.Users["u2"]; hasU2 {
		srv2.mu.Unlock()
		t.Fatal("expected u2 deleted after reopen")
	}
	if _, hasB1 := srv2.state.Balancers["b1"]; hasB1 {
		srv2.mu.Unlock()
		t.Fatal("expected b1 deleted after reopen")
	}
	if srv2.state.Workers["w1"] == nil || srv2.state.Workers["w1"].Region != "JP" {
		srv2.mu.Unlock()
		t.Fatalf("expected w1 region JP after reopen, got %+v", srv2.state.Workers["w1"])
	}
	// Clear audit table and confirm save on freshly loaded state emits 0 writes.
	_, _ = srv2.store.Writer.ExecContext(ctx, `DELETE FROM audit_writes`)
	if err := srv2.saveStateLocked(); err != nil {
		srv2.mu.Unlock()
		t.Fatalf("reopened noop save: %v", err)
	}
	srv2.mu.Unlock()

	rows, err := srv2.store.Reader.QueryContext(ctx, `SELECT COUNT(*) FROM audit_writes`)
	if err != nil {
		t.Fatalf("count audit_writes after reopen: %v", err)
	}
	var cnt int
	if rows.Next() {
		_ = rows.Scan(&cnt)
	}
	rows.Close()
	if cnt != 0 {
		t.Fatalf("expected 0 writes on freshly loaded unchanged state, got %d", cnt)
	}
}

func TestPersistAllStateTrafficBucketDiffAndNetDiagSkip(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk-diff", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	ctx := context.Background()
	srv.mu.Lock()
	srv.state.Workers["w1"] = &protocol.WorkerInfo{ID: "w1", Name: "Node-1"}
	srv.state.TrafficHistory["w1"] = []protocol.TrafficBucket{
		{Hour: "2026-12-08T10:00:00Z", Up: 100, Down: 200},
		{Hour: "2026-12-08T11:00:00Z", Up: 300, Down: 400},
		{Hour: "2026-12-08T12:00:00Z", Up: 500, Down: 600},
	}
	srv.state.NetDiagHistory["w1"] = []protocol.NetDiagHistoryPoint{
		{TestedAt: "2026-12-08T10:00:00Z", Latencies: map[string]int64{"t1": 25, "t2": 40}},
		{TestedAt: "2026-12-08T10:05:00Z", Latencies: map[string]int64{"t1": 30, "t2": 45}},
	}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	if _, err := srv.store.Writer.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS audit_p3 (tbl TEXT NOT NULL, op TEXT NOT NULL);
		CREATE TRIGGER trg_p3_th_ins AFTER INSERT ON agent_traffic_history BEGIN INSERT INTO audit_p3 VALUES ('th', 'INS'); END;
		CREATE TRIGGER trg_p3_th_upd AFTER UPDATE ON agent_traffic_history BEGIN INSERT INTO audit_p3 VALUES ('th', 'UPD'); END;
		CREATE TRIGGER trg_p3_th_del AFTER DELETE ON agent_traffic_history BEGIN INSERT INTO audit_p3 VALUES ('th', 'DEL'); END;
		CREATE TRIGGER trg_p3_nd_ins AFTER INSERT ON agent_netdiag_history BEGIN INSERT INTO audit_p3 VALUES ('nd', 'INS'); END;
		CREATE TRIGGER trg_p3_nd_upd AFTER UPDATE ON agent_netdiag_history BEGIN INSERT INTO audit_p3 VALUES ('nd', 'UPD'); END;
		CREATE TRIGGER trg_p3_nd_del AFTER DELETE ON agent_netdiag_history BEGIN INSERT INTO audit_p3 VALUES ('nd', 'DEL'); END;
	`); err != nil {
		t.Fatalf("create p3 triggers: %v", err)
	}

	readCounts := func() map[string]int {
		rows, err := srv.store.Reader.QueryContext(ctx, `SELECT tbl, op, COUNT(*) FROM audit_p3 GROUP BY tbl, op`)
		if err != nil {
			t.Fatalf("query audit_p3: %v", err)
		}
		defer rows.Close()
		out := make(map[string]int)
		for rows.Next() {
			var tbl, op string
			var c int
			_ = rows.Scan(&tbl, &op, &c)
			out[tbl+":"+op] = c
		}
		return out
	}

	// Modify only one traffic bucket while leaving NetDiagHistory unchanged.
	srv.mu.Lock()
	srv.state.TrafficHistory["w1"][1].Up += 50
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked after single bucket update: %v", err)
	}
	srv.mu.Unlock()

	got := readCounts()
	if got["th:UPD"] != 1 || got["th:INS"] != 0 || got["th:DEL"] != 0 {
		t.Fatalf("expected exactly 1 per-bucket UPDATE on agent_traffic_history, got %+v", got)
	}
	if got["nd:INS"] != 0 || got["nd:UPD"] != 0 || got["nd:DEL"] != 0 {
		t.Fatalf("expected 0 writes on unchanged agent_netdiag_history, got %+v", got)
	}

	// Append 1 new NetDiag point and remove 1 oldest point -> expects exactly 1 INS and 1 DEL (0 UPD).
	srv.mu.Lock()
	srv.state.NetDiagHistory["w1"] = []protocol.NetDiagHistoryPoint{
		srv.state.NetDiagHistory["w1"][1],
		{TestedAt: "2026-12-08T10:06:00Z", Latencies: map[string]int64{"t1": 22, "t2": 38}},
	}
	srv.markDirtyTablesLocked(tableNetDiagHistory)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked after netdiag diff update: %v", err)
	}
	srv.mu.Unlock()

	gotAfterDiag := readCounts()
	if gotAfterDiag["nd:INS"] != 1 || gotAfterDiag["nd:DEL"] != 1 || gotAfterDiag["nd:UPD"] != 0 {
		t.Fatalf("expected 1 INS and 1 DEL on diff agent_netdiag_history, got %+v", gotAfterDiag)
	}
}

func TestInboundQuotaExpiryDeactivationAndProfilePrune(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open(ctx, filepath.Join(dir, "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	srv, err := NewMasterServerWithDB(database, "wk-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	var syncCallbacks atomic.Int32
	bus := events.NewBus(nil, 2, 16)
	bus.Subscribe(events.TopicNodesSynced, func(_ context.Context, _ any) {
		syncCallbacks.Add(1)
	})
	srv.SetEventBus(bus)

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-1",
		Name:       "Edge-1",
		PublicHost: "198.51.100.10",
	})

	nowMs := time.Now().UnixMilli()
	srv.mu.Lock()
	genBefore := srv.desiredGen["wk-1"]
	srv.state.Users["u1"] = &protocol.UserSpec{
		ID:     "u1",
		Email:  "alice@example.com",
		UUID:   "11111111-1111-4111-8111-111111111111",
		Enable: true,
	}
	srv.state.Inbounds["ib-quota"] = &protocol.InboundSpec{
		ID:       "ib-quota",
		WorkerID: "wk-1",
		Tag:      "vless-quota",
		Remark:   "Quota-Node",
		Protocol: "vless",
		Port:     14443,
		Enabled:  true,
		TotalGB:  1000,
	}
	srv.state.Inbounds["ib-exp"] = &protocol.InboundSpec{
		ID:         "ib-exp",
		WorkerID:   "wk-1",
		Tag:        "vless-exp",
		Remark:     "Exp-Node",
		Protocol:   "vless",
		Port:       14444,
		Enabled:    true,
		ExpiryTime: nowMs + 60_000,
	}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	// 1. Exhaust ib-quota via worker telemetry -> bumps worker version and deactivates inbound
	if err := srv.processWorkerTelemetry(&protocol.WorkerHeartbeatRequest{
		ID: "wk-1",
		Traffic: &protocol.TrafficReport{
			Inbounds: map[string]protocol.TrafficCounter{
				"vless-quota": {Up: 600, Down: 500},
			},
		},
	}); err != nil {
		t.Fatalf("processWorkerTelemetry quota: %v", err)
	}

	srv.mu.RLock()
	genAfterQuota := srv.desiredGen["wk-1"]
	ibQuotaActive := protocol.InboundActive(*srv.state.Inbounds["ib-quota"], time.Now().UnixMilli())
	srv.mu.RUnlock()
	if genAfterQuota <= genBefore {
		t.Fatalf("expected worker desiredGen invalidated on inbound quota exhaustion: before=%d after=%d", genBefore, genAfterQuota)
	}
	if ibQuotaActive {
		t.Fatalf("expected ib-quota to become inactive after quota exhaustion")
	}
	_ = syncCallbacks.Load()

	// 2. Expire ib-exp via lifecycle tick -> invalidates worker config and disables inbound
	srv.mu.Lock()
	srv.state.Inbounds["ib-exp"].ExpiryTime = time.Now().Add(-time.Second).UnixMilli()
	srv.runLifecycleTickLocked(time.Now())
	genAfterExp := srv.desiredGen["wk-1"]
	ibExpEnabled := srv.state.Inbounds["ib-exp"].Enabled
	srv.mu.Unlock()

	if genAfterExp <= genAfterQuota {
		t.Fatalf("expected worker desiredGen invalidated on inbound expiry: before=%d after=%d", genAfterQuota, genAfterExp)
	}
	if ibExpEnabled {
		t.Fatalf("expected ib-exp disabled after expiry")
	}
}

func TestSyncedAgentNodeMetadataWireguardAndUserSnapshots(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk-meta", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	ctx := context.Background()
	dataRepo := repo.NewDataRepo(srv.store)

	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{ID: "wk-1", Name: "Node-1", PublicHost: "edge.example.com", Online: true}
	srv.state.Inbounds["ib-vless"] = &protocol.InboundSpec{
		ID:       "ib-vless",
		WorkerID: "wk-1",
		Core:     "xray",
		Protocol: "vless",
		Tag:      "vless-in",
		Remark:   "HK Edge",
		Port:     443,
		Enabled:  true,
		StreamSettings: protocol.StreamSettings{
			Network:  "tcp",
			Security: "tls",
		},
	}
	srv.state.Inbounds["ib-disabled"] = &protocol.InboundSpec{
		ID:       "ib-disabled",
		WorkerID: "wk-1",
		Core:     "xray",
		Protocol: "vless",
		Tag:      "vless-off",
		Port:     8443,
		Enabled:  false,
	}
	srv.state.Inbounds["ib-wg"] = &protocol.InboundSpec{
		ID:       "ib-wg",
		WorkerID: "wk-1",
		Core:     "sing-box",
		Protocol: "wireguard",
		Tag:      "wg-in",
		Remark:   "WG Edge",
		Port:     51820,
		Enabled:  true,
		WireguardSettings: &protocol.WireguardInboundSettings{
			SecretKey: "srv-priv",
			PublicKey: "srv-pub",
			Peers: []protocol.WireguardPeerSpec{
				{
					PrivateKey: "peer-priv",
					PublicKey:  "peer-pub",
					AllowedIPs: []string{"10.0.0.2/32"},
				},
			},
		},
	}
	srv.state.Users["usr-alice"] = &protocol.UserSpec{
		ID:         "usr-alice",
		Email:      "alice@example.com",
		UUID:       "11111111-1111-1111-1111-111111111111",
		Enable:     true,
		Up:         1200,
		Down:       3400,
		TotalGB:    1024 * 1024,
		ExpiryTime: time.Now().Add(24 * time.Hour).UnixMilli(),
		CreatedAt:  "2026-12-09T00:00:00Z",
	}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	testBindUsersToScope(t, srv, protocol.InboundScope{
		Enabled:    true,
		Mode:       protocol.ScopeModeManual,
		InboundIDs: []string{"ib-vless", "ib-disabled"},
	}, "usr-alice")

	resources, err := dataRepo.ListResources(ctx)
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(resources) != 0 {
		t.Fatalf("manual nodes table must stay clean, got %+v", resources)
	}
	// WireGuard & VLESS are resolved dynamically via ResolveAgentUserNodes when user scope is all.
	testBindUsersToAllInbounds(t, srv, "usr-alice")
	dynRes, err := srv.ResolveAgentUserNodes(ctx, "usr-alice")
	if err != nil || len(dynRes.Nodes) != 2 {
		t.Fatalf("expected 2 dynamically resolved nodes (vless + wireguard), got res=%+v err=%v", dynRes, err)
	}

	// Narrow back to manual ib-vless + ib-disabled for hydrated snapshot check.
	testBindUsersToScope(t, srv, protocol.InboundScope{
		Enabled:    true,
		Mode:       protocol.ScopeModeManual,
		InboundIDs: []string{"ib-vless", "ib-disabled"},
	}, "usr-alice")

	snap, ok := srv.GetUserSnapshot("usr-alice")
	if !ok || snap.Email != "alice@example.com" || snap.Up != 1200 || snap.Down != 3400 {
		t.Fatalf("unexpected GetUserSnapshot: ok=%v %+v", ok, snap)
	}
	hydrated, ok := srv.GetHydratedUserSnapshot("usr-alice")
	if !ok || len(hydrated.Links) != 1 || hydrated.Links[0].InboundID != "ib-vless" {
		t.Fatalf("expected GetHydratedUserSnapshot to return 1 active link (ib-vless), got ok=%v links=%+v", ok, hydrated.Links)
	}
	list := srv.ListUserSnapshots()
	if len(list) != 1 || list[0].ID != "usr-alice" {
		t.Fatalf("unexpected ListUserSnapshots: %+v", list)
	}
}

func TestNaturalInboundExpiryDisablesAndPrunesSyncedNodes(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk-natural-exp", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	bus := events.NewBus(nil, 2, 16)
	srv.SetEventBus(bus)

	baseNow := time.Now()
	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{ID: "wk-1", Name: "Node-1", PublicHost: "edge.example.com", Online: true}
	srv.state.Inbounds["ib-exp"] = &protocol.InboundSpec{
		ID:         "ib-exp",
		WorkerID:   "wk-1",
		Core:       "xray",
		Protocol:   "vless",
		Tag:        "vless-exp",
		Port:       24443,
		Enabled:    true,
		ExpiryTime: baseNow.Add(10 * time.Second).UnixMilli(),
	}
	srv.state.Users["u1"] = &protocol.UserSpec{
		ID:     "u1",
		Email:  "u1@example.com",
		UUID:   "11111111-1111-1111-1111-111111111111",
		Enable: true,
	}
	// Populate activeSnapshot at baseNow (before expiry) and persist initial state.
	srv.runLifecycleTickLocked(baseNow)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	genBefore := srv.desiredGen["wk-1"]
	srv.mu.Unlock()

	// Advance wall clock without mutating any struct field directly.
	srv.mu.Lock()
	srv.runLifecycleTickLocked(baseNow.Add(20 * time.Second))
	genAfter := srv.desiredGen["wk-1"]
	enabledAfter := srv.state.Inbounds["ib-exp"].Enabled
	srv.mu.Unlock()

	if enabledAfter {
		t.Fatalf("expected expired inbound to be auto-disabled")
	}
	if genAfter <= genBefore {
		t.Fatalf("expected worker desiredGen invalidated on natural expiry: before=%d after=%d", genBefore, genAfter)
	}
}

func TestSelectiveTableDirtyPersistenceSkipsCleanTables(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{ID: "wk-1", Name: "Node-1", PublicHost: "edge.example.com", Online: true}
	srv.state.Inbounds["ib-1"] = &protocol.InboundSpec{ID: "ib-1", WorkerID: "wk-1", Core: "xray", Protocol: "vless", Tag: "vless-1", Port: 24443, Enabled: true}
	srv.state.Users["u-1"] = &protocol.UserSpec{ID: "u-1", Email: "before@example.com", UUID: "11111111-1111-1111-1111-111111111111", Enable: true}
	srv.state.Hosts["h-1"] = &protocol.HostOverrideSpec{ID: "h-1", Remark: "H1", InboundIDs: []string{"ib-1"}, Address: "cdn.example.com", Enabled: true}
	srv.markDirtyTablesLocked(tableAll)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}

	srv.persistMu.Lock()
	inboundsDigestPtrBefore := fmt.Sprintf("%p", srv.persistedDigests["agent_inbounds"])
	workersDigestPtrBefore := fmt.Sprintf("%p", srv.persistedDigests["agent_workers"])
	hostsDigestPtrBefore := fmt.Sprintf("%p", srv.persistedDigests["agent_hosts"])
	usersDigestPtrBefore := fmt.Sprintf("%p", srv.persistedDigests["agent_users"])
	srv.persistMu.Unlock()

	srv.state.Users["u-1"].Email = "after@example.com"
	srv.markDirtyTablesLocked(tableUsers)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("selective saveStateLocked: %v", err)
	}
	if srv.dirtyTables != 0 {
		srv.mu.Unlock()
		t.Fatalf("expected dirtyTables reset to 0 after commit, got %d", srv.dirtyTables)
	}

	srv.persistMu.Lock()
	inboundsDigestPtrAfter := fmt.Sprintf("%p", srv.persistedDigests["agent_inbounds"])
	workersDigestPtrAfter := fmt.Sprintf("%p", srv.persistedDigests["agent_workers"])
	hostsDigestPtrAfter := fmt.Sprintf("%p", srv.persistedDigests["agent_hosts"])
	usersDigestPtrAfter := fmt.Sprintf("%p", srv.persistedDigests["agent_users"])
	srv.persistMu.Unlock()
	srv.mu.Unlock()

	if inboundsDigestPtrAfter != inboundsDigestPtrBefore || workersDigestPtrAfter != workersDigestPtrBefore || hostsDigestPtrAfter != hostsDigestPtrBefore {
		t.Fatalf("expected clean tables to reuse persistedDigests map without rescan")
	}
	if usersDigestPtrAfter == usersDigestPtrBefore {
		t.Fatalf("expected dirty table agent_users digest map to be rebuilt")
	}
	_ = srv.Close()

	reloaded, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("reload MasterServer: %v", err)
	}
	defer reloaded.Close()

	reloaded.mu.RLock()
	defer reloaded.mu.RUnlock()
	if reloaded.state.Users["u-1"] == nil || reloaded.state.Users["u-1"].Email != "after@example.com" {
		t.Fatalf("expected updated user persisted, got %+v", reloaded.state.Users["u-1"])
	}
	if reloaded.state.Inbounds["ib-1"] == nil || reloaded.state.Hosts["h-1"] == nil || reloaded.state.Workers["wk-1"] == nil {
		t.Fatalf("expected untouched tables preserved in DB")
	}
}

func TestSaveStateSQLiteFailureRollback(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{ID: "wk-1", Name: "Node-1", PublicHost: "edge.example.com", Online: true}
	srv.state.Users["u-1"] = &protocol.UserSpec{ID: "u-1", Email: "committed@example.com", UUID: "11111111-1111-1111-1111-111111111111", Enable: true}
	srv.markDirtyTablesLocked(tableWorkers | tableUsers)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	if _, err := srv.store.Writer.Exec(`
		CREATE TRIGGER block_agent_users_update
		BEFORE UPDATE ON agent_users
		BEGIN
			SELECT RAISE(ABORT, 'injected sqlite failure');
		END;
	`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	srv.mu.Lock()
	srv.state.Users["u-1"].Email = "dirty-should-rollback@example.com"
	srv.state.Users["u-2"] = &protocol.UserSpec{ID: "u-2", Email: "phantom@example.com", UUID: "22222222-2222-2222-2222-222222222222", Enable: true}
	srv.markDirtyTablesLocked(tableUsers)
	saveErr := srv.saveStateLocked()
	rolledEmail := ""
	if u := srv.state.Users["u-1"]; u != nil {
		rolledEmail = u.Email
	}
	phantomExists := srv.state.Users["u-2"] != nil
	dirtyAfterErr := srv.dirtyTables
	srv.mu.Unlock()

	if saveErr == nil {
		t.Fatalf("expected saveStateLocked to fail when SQLite trigger aborts")
	}
	if rolledEmail != "committed@example.com" {
		t.Fatalf("expected in-memory u-1 email rolled back to committed@example.com, got %q", rolledEmail)
	}
	if phantomExists {
		t.Fatalf("expected uncommitted u-2 removed during rollback")
	}
	if dirtyAfterErr != 0 {
		t.Fatalf("expected dirtyTables cleared after rollback, got %d", dirtyAfterErr)
	}

	if _, err := srv.store.Writer.Exec(`DROP TRIGGER block_agent_users_update;`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}

	srv.mu.Lock()
	srv.state.Users["u-1"].Email = "recovered@example.com"
	srv.markDirtyTablesLocked(tableUsers)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked after dropping trigger failed: %v", err)
	}
	srv.mu.Unlock()
}

func TestDeleteWorkerWithDefaultOutboundSucceedsUnderFK(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-fk-del",
		Name:       "FK-Delete-Worker",
		PublicHost: "198.51.100.77",
	})

	srv.mu.Lock()
	srv.state.WorkerDefaultOutbound["wk-fk-del"] = "direct"
	srv.markDirtyTablesLocked(tableWorkerState)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked worker default outbound: %v", err)
	}
	srv.mu.Unlock()

	req := httptest.NewRequest(http.MethodDelete, "/api/agent/workers/wk-fk-del", nil)
	rec := httptest.NewRecorder()
	srv.handleWorkerDelete(rec, req, "wk-fk-del")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200 deleting worker with default outbound, got %d: %s", rec.Code, rec.Body.String())
	}

	var cnt int
	if err := srv.store.Reader.QueryRow(`SELECT COUNT(*) FROM agent_worker_state WHERE worker_id = ?`, "wk-fk-del").Scan(&cnt); err != nil {
		t.Fatalf("count agent_worker_state: %v", err)
	}
	if cnt != 0 {
		t.Fatalf("expected cascaded/deleted agent_worker_state rows = 0, got %d", cnt)
	}
}

func TestFlushDirtyTelemetryPreservesEncryptedWorkerToken(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open(ctx, filepath.Join(dir, "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	rawKey, err := secrets.DeriveKey32("wave1a-flush-worker-key")
	if err != nil {
		t.Fatalf("DeriveKey32: %v", err)
	}
	kr, err := secrets.NewKeyring(rawKey)
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}

	srv, err := NewMasterServerWithKeyring(database, "master-tok", "", dir, kr)
	if err != nil {
		t.Fatalf("NewMasterServerWithKeyring: %v", err)
	}
	defer srv.Close()

	const workerSecret = "worker-dial-secret-flush"
	srv.mu.Lock()
	srv.state.Workers["wk-flush-enc"] = &protocol.WorkerInfo{
		ID:          "wk-flush-enc",
		Name:        "FlushEnc",
		PublicHost:  "198.51.100.88",
		Token:       workerSecret,
		WSConnected: true,
		Online:      true,
		LastSeen:    time.Now().UTC(),
	}
	srv.markDirtyTablesLocked(tableWorkers)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("initial saveStateLocked: %v", err)
	}

	// Simulate heartbeat telemetry update that marks worker dirty and flushes incrementally.
	srv.state.Workers["wk-flush-enc"].Metrics = &protocol.HostMetrics{CPUPercent: 42.5}
	srv.dirtyWorkers["wk-flush-enc"] = true
	srv.mu.Unlock()

	if err := srv.FlushDirtyTelemetry(); err != nil {
		t.Fatalf("FlushDirtyTelemetry: %v", err)
	}

	var afterFlushRaw string
	if err := database.Reader.QueryRowContext(ctx, `SELECT data FROM agent_workers WHERE id = ?`, "wk-flush-enc").Scan(&afterFlushRaw); err != nil {
		t.Fatalf("query afterFlushRaw: %v", err)
	}
	if strings.Contains(afterFlushRaw, workerSecret) || !strings.Contains(afterFlushRaw, secrets.CipherPrefix) {
		t.Fatalf("expected FlushDirtyTelemetry to store encrypted worker token, got %s", afterFlushRaw)
	}

	// Subsequent saveStateLocked must recognize the digest updated by FlushDirtyTelemetry and skip rewriting the row.
	srv.mu.Lock()
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("noop saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	var afterNoopRaw string
	if err := database.Reader.QueryRowContext(ctx, `SELECT data FROM agent_workers WHERE id = ?`, "wk-flush-enc").Scan(&afterNoopRaw); err != nil {
		t.Fatalf("query afterNoopRaw: %v", err)
	}
	if afterNoopRaw != afterFlushRaw {
		t.Fatalf("expected digest match after FlushDirtyTelemetry (no worker row rewrite), got %s vs %s", afterNoopRaw, afterFlushRaw)
	}
}

func TestAgentSQLiteSSOTStructuredColumnsAndNoopReload(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open(ctx, filepath.Join(dir, "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	srv, err := NewMasterServerWithDB(database, "master-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}

	srv.mu.Lock()
	srv.state.Workers["wk-ssot"] = &protocol.WorkerInfo{
		ID:         "wk-ssot",
		Name:       "SSOTWorker",
		PublicHost: "198.51.100.90",
	}
	srv.state.Inbounds["ib-ssot"] = &protocol.InboundSpec{
		ID:       "ib-ssot",
		WorkerID: "wk-ssot",
		Tag:      "vless-ssot-tag",
		Protocol: "vless",
		Port:     443,
		Enabled:  true,
		Up:       1234,
		Down:     5678,
	}
	srv.state.Users["u-ssot"] = &protocol.UserSpec{
		ID:         "u-ssot",
		Email:      "ssot@example.com",
		Enable:     true,
		ExpiryTime: 1893456000000,
		TotalGB:    21474836480,
		Up:         100,
		Down:       200,
	}
	srv.markDirtyTablesLocked(tableWorkers | tableInbounds | tableUsers)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	var ibTag string
	var ibUp, ibDown int64
	if err := database.Reader.QueryRowContext(ctx, `SELECT tag, up, down FROM agent_inbounds WHERE id = 'ib-ssot'`).Scan(&ibTag, &ibUp, &ibDown); err != nil {
		t.Fatalf("query inbound cols: %v", err)
	}
	if ibTag != "vless-ssot-tag" || ibUp != 1234 || ibDown != 5678 {
		t.Fatalf("unexpected inbound cols after saveStateLocked: tag=%q up=%d down=%d", ibTag, ibUp, ibDown)
	}

	var uEmail string
	var uExpiry, uTotal, uUp, uDown int64
	if err := database.Reader.QueryRowContext(ctx, `SELECT email, expiry_time, total_bytes, up, down FROM agent_users WHERE id = 'u-ssot'`).Scan(&uEmail, &uExpiry, &uTotal, &uUp, &uDown); err != nil {
		t.Fatalf("query user cols: %v", err)
	}
	if uEmail != "ssot@example.com" || uExpiry != 1893456000000 || uTotal != 21474836480 || uUp != 100 || uDown != 200 {
		t.Fatalf("unexpected user cols after saveStateLocked: %q %d %d %d %d", uEmail, uExpiry, uTotal, uUp, uDown)
	}

	// Incremental telemetry flush must also update structured traffic columns on agent_inbounds and agent_users.
	srv.mu.Lock()
	srv.state.Inbounds["ib-ssot"].Up = 2000
	srv.state.Inbounds["ib-ssot"].Down = 6000
	srv.state.Users["u-ssot"].Up = 333
	srv.state.Users["u-ssot"].Down = 444
	srv.dirtyInbounds["ib-ssot"] = true
	srv.dirtyUsers["u-ssot"] = true
	srv.mu.Unlock()
	if err := srv.FlushDirtyTelemetry(); err != nil {
		t.Fatalf("FlushDirtyTelemetry: %v", err)
	}
	if err := database.Reader.QueryRowContext(ctx, `SELECT up, down FROM agent_inbounds WHERE id = 'ib-ssot'`).Scan(&ibUp, &ibDown); err != nil {
		t.Fatalf("query inbound after flush: %v", err)
	}
	if ibUp != 2000 || ibDown != 6000 {
		t.Fatalf("expected inbound up=2000 down=6000 after flush, got up=%d down=%d", ibUp, ibDown)
	}
	if err := database.Reader.QueryRowContext(ctx, `SELECT up, down FROM agent_users WHERE id = 'u-ssot'`).Scan(&uUp, &uDown); err != nil {
		t.Fatalf("query user after flush: %v", err)
	}
	if uUp != 333 || uDown != 444 {
		t.Fatalf("expected user up=333 down=444 after flush, got up=%d down=%d", uUp, uDown)
	}

	_ = srv.Close()

	// Reopen MasterServer and verify digest matches load -> persist (no-op save produces zero changes).
	srv2, err := NewMasterServerWithDB(database, "master-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB reload: %v", err)
	}
	defer srv2.Close()

	srv2.mu.Lock()
	changed, err := srv2.persistAllStateToDBLocked(ctx)
	srv2.mu.Unlock()
	if err != nil || changed {
		t.Fatalf("expected no-op reload persistAllStateToDBLocked changed=false err=nil, got changed=%v err=%v", changed, err)
	}
}
