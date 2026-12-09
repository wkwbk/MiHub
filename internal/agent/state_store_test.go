package agent

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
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
		ID:             "wk-hb",
		AppliedVersion: 1,
		XrayInstalled:  true,
		XrayRunning:    true,
		XrayVersion:    "25.1.1",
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
	if wk == nil || !wk.XrayRunning || wk.XrayVersion != "25.1.1" || wk.Metrics == nil || wk.Metrics.CPUPercent != 12.5 {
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
	srv.state.Versions["w1"] = 3
	srv.state.WorkerDefaultOutbound["w1"] = "direct"
	srv.state.ManagedCerts["a.example.com"] = &managedCertRecord{Domain: "a.example.com", Email: "admin@example.com", Method: "dns", TargetWorkerIDs: []string{"w1"}, UpdatedAt: "2026-01-01T00:00:00Z"}
	srv.state.Observatory = &protocol.ObservatoryConfig{SubjectSelector: []string{"proxy"}}
	srv.state.Cloudflare = &cloudflareState{APIToken: "cf-tok-1"}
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
	srv2.agentNodesSynced = true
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
	srv.agentNodesSynced = true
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
}
