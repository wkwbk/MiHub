package db_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/wkwbk/MiHub/internal/db"
	_ "modernc.org/sqlite"
)

func assertForeignKeyCheckClean(t *testing.T, ctx context.Context, conn interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) {
	t.Helper()
	rows, err := conn.QueryContext(ctx, `PRAGMA foreign_key_check;`)
	if err != nil {
		t.Fatalf("PRAGMA foreign_key_check failed: %v", err)
	}
	defer rows.Close()
	if rows.Next() {
		var tbl, parent string
		var rowid, fkid int64
		_ = rows.Scan(&tbl, &rowid, &parent, &fkid)
		t.Fatalf("unexpected foreign key violation: table=%s rowid=%d parent=%s fkid=%d", tbl, rowid, parent, fkid)
	}
}

func assertTableCount(t *testing.T, ctx context.Context, q *sql.DB, table string, want int) {
	t.Helper()
	var got int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&got); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	if got != want {
		t.Fatalf("%s count = %d, want %d", table, got, want)
	}
}

func TestForeignKeyConstraintsEnforcedAndCascade(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "fk.db"))
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer database.Close()

	var fkEnabled int
	if err := database.Writer.QueryRowContext(ctx, `PRAGMA foreign_keys;`).Scan(&fkEnabled); err != nil {
		t.Fatalf("query PRAGMA foreign_keys: %v", err)
	}
	if fkEnabled != 1 {
		t.Fatalf("expected PRAGMA foreign_keys=1, got %d", fkEnabled)
	}
	assertForeignKeyCheckClean(t, ctx, database.Writer)

	// Invalid parent references must be rejected across all 8 FK child tables.
	invalidInserts := []struct {
		name string
		sql  string
	}{
		{"profile_shares", `INSERT INTO profile_shares (id, profile_id, token, created_at, updated_at) VALUES ('s1', 'missing-prof', 'tok1', 1, 1)`},
		{"profile_share_ips", `INSERT INTO profile_share_ips (share_id, ip_key, first_seen_at, last_seen_at) VALUES ('missing-share', '1.1.1.1', 1, 1)`},
		{"profile_members", `INSERT INTO profile_members (profile_id, member_id, created_at, updated_at) VALUES ('missing-prof', 'm1', 1, 1)`},
		{"profile_short_links", `INSERT INTO profile_short_links (profile_id, slug, short_url, target_url) VALUES ('missing-prof', 'slug1', 'https://s/1', 'https://t/1')`},
		{"agent_inbounds", `INSERT INTO agent_inbounds (id, worker_id, data) VALUES ('ib1', 'missing-worker', '{}')`},
		{"agent_worker_state", `INSERT INTO agent_worker_state (worker_id) VALUES ('missing-worker')`},
		{"agent_traffic_history", `INSERT INTO agent_traffic_history (worker_id, hour, up, down) VALUES ('missing-worker', '2026-01-01T00', 10, 20)`},
		{"agent_netdiag_history", `INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json) VALUES ('missing-worker', '2026-01-01T00:00:00Z', '{}')`},
	}
	for _, tc := range invalidInserts {
		if _, err := database.Writer.ExecContext(ctx, tc.sql); err == nil {
			t.Fatalf("expected FK constraint error inserting orphan into %s", tc.name)
		}
	}

	// Insert valid profile hierarchy and verify ON DELETE CASCADE.
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		stmts := []string{
			`INSERT INTO profiles (id, link_id, data) VALUES ('p1', 'link1', '{}')`,
			`INSERT INTO profile_shares (id, profile_id, token, created_at, updated_at) VALUES ('sh1', 'p1', 'tok1', 1, 1)`,
			`INSERT INTO profile_share_ips (share_id, ip_key, first_seen_at, last_seen_at) VALUES ('sh1', '1.2.3.4', 1, 1)`,
			`INSERT INTO profile_members (profile_id, member_id, primary_share_id, created_at, updated_at) VALUES ('p1', 'm1', 'sh1', 1, 1)`,
			`INSERT INTO profile_short_links (profile_id, slug, short_url, target_url) VALUES ('p1', 'slug1', 'https://s/1', 'https://t/1')`,
		}
		for _, stmt := range stmts {
			if _, execErr := tx.ExecContext(txCtx, stmt); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("insert valid profile hierarchy: %v", err)
	}

	if _, err := database.Writer.ExecContext(ctx, `DELETE FROM profiles WHERE id = 'p1'`); err != nil {
		t.Fatalf("delete profile p1: %v", err)
	}
	assertTableCount(t, ctx, database.Reader, "profile_shares", 0)
	assertTableCount(t, ctx, database.Reader, "profile_share_ips", 0)
	assertTableCount(t, ctx, database.Reader, "profile_members", 0)
	assertTableCount(t, ctx, database.Reader, "profile_short_links", 0)

	// Insert valid worker hierarchy and verify ON DELETE CASCADE.
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		stmts := []string{
			`INSERT INTO agent_workers (id, name, data) VALUES ('w1', 'node-1', '{}')`,
			`INSERT INTO agent_inbounds (id, worker_id, data) VALUES ('ib1', 'w1', '{}')`,
			`INSERT INTO agent_worker_state (worker_id, config_version) VALUES ('w1', 2)`,
			`INSERT INTO agent_traffic_history (worker_id, hour, up, down) VALUES ('w1', '2026-01-01T00', 100, 200)`,
			`INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json) VALUES ('w1', '2026-01-01T00:00:00Z', '{}')`,
		}
		for _, stmt := range stmts {
			if _, execErr := tx.ExecContext(txCtx, stmt); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("insert valid worker hierarchy: %v", err)
	}

	if _, err := database.Writer.ExecContext(ctx, `DELETE FROM agent_workers WHERE id = 'w1'`); err != nil {
		t.Fatalf("delete worker w1: %v", err)
	}
	assertTableCount(t, ctx, database.Reader, "agent_inbounds", 0)
	assertTableCount(t, ctx, database.Reader, "agent_worker_state", 0)
	assertTableCount(t, ctx, database.Reader, "agent_traffic_history", 0)
	assertTableCount(t, ctx, database.Reader, "agent_netdiag_history", 0)
}

func TestMigration0005CleansOrphansAndPreservesValidRows(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite db: %v", err)
	}

	if _, err := rawDB.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`); err != nil {
		rawDB.Close()
		t.Fatalf("create schema_migrations: %v", err)
	}

	preMigs := []struct {
		ver  int
		name string
	}{
		{1, "0001_init.sql"},
		{2, "0002_analytics_source_details.sql"},
		{3, "0003_drop_access_logs.sql"},
		{4, "0004_public_icons.sql"},
	}
	for _, m := range preMigs {
		rawSQL, readErr := os.ReadFile(filepath.Join("migrations", m.name))
		if readErr != nil {
			rawDB.Close()
			t.Fatalf("read migration %s: %v", m.name, readErr)
		}
		if _, execErr := rawDB.ExecContext(ctx, string(rawSQL)); execErr != nil {
			rawDB.Close()
			t.Fatalf("exec migration %s: %v", m.name, execErr)
		}
		sum := sha256.Sum256(rawSQL)
		if _, insErr := rawDB.ExecContext(
			ctx,
			`INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)`,
			m.ver, m.name, hex.EncodeToString(sum[:]),
		); insErr != nil {
			rawDB.Close()
			t.Fatalf("record migration %s: %v", m.name, insErr)
		}
	}

	// Seed valid rows AND orphan rows before 0005 runs.
	seedStmts := []string{
		`INSERT INTO profiles (id, link_id, data) VALUES ('p-valid', 'lv', '{}')`,
		`INSERT INTO profile_shares (id, profile_id, token, created_at, updated_at) VALUES ('sh-valid', 'p-valid', 'tok-valid', 1, 1)`,
		`INSERT INTO profile_shares (id, profile_id, token, created_at, updated_at) VALUES ('sh-orphan', 'p-deleted', 'tok-orphan', 1, 1)`,
		`INSERT INTO profile_share_ips (share_id, ip_key, first_seen_at, last_seen_at) VALUES ('sh-valid', '1.1.1.1', 1, 1)`,
		`INSERT INTO profile_share_ips (share_id, ip_key, first_seen_at, last_seen_at) VALUES ('sh-orphan', '2.2.2.2', 1, 1)`,
		`INSERT INTO profile_share_ips (share_id, ip_key, first_seen_at, last_seen_at) VALUES ('sh-missing', '3.3.3.3', 1, 1)`,
		`INSERT INTO profile_members (profile_id, member_id, created_at, updated_at) VALUES ('p-valid', 'm1', 1, 1)`,
		`INSERT INTO profile_members (profile_id, member_id, created_at, updated_at) VALUES ('p-deleted', 'm2', 1, 1)`,
		`INSERT INTO profile_short_links (profile_id, slug, short_url, target_url) VALUES ('p-valid', 'ok', 'https://s/ok', 'https://t/ok')`,
		`INSERT INTO profile_short_links (profile_id, slug, short_url, target_url) VALUES ('p-deleted', 'bad', 'https://s/bad', 'https://t/bad')`,
		`INSERT INTO agent_workers (id, name, data) VALUES ('w-valid', 'ok-worker', '{}')`,
		`INSERT INTO agent_inbounds (id, worker_id, data) VALUES ('ib-valid', 'w-valid', '{}')`,
		`INSERT INTO agent_inbounds (id, worker_id, data) VALUES ('ib-orphan', 'w-deleted', '{}')`,
		`INSERT INTO agent_worker_state (worker_id, config_version) VALUES ('w-valid', 5)`,
		`INSERT INTO agent_worker_state (worker_id, config_version) VALUES ('w-deleted', 9)`,
		`INSERT INTO agent_traffic_history (worker_id, hour, up, down) VALUES ('w-valid', '2026-01-01T00', 10, 20)`,
		`INSERT INTO agent_traffic_history (worker_id, hour, up, down) VALUES ('w-deleted', '2026-01-01T00', 30, 40)`,
		`INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json) VALUES ('w-valid', '2026-01-01T00:00:00Z', '{}')`,
		`INSERT INTO agent_netdiag_history (worker_id, tested_at, data_json) VALUES ('w-deleted', '2026-01-01T00:00:00Z', '{}')`,
	}
	for _, stmt := range seedStmts {
		if _, execErr := rawDB.ExecContext(ctx, stmt); execErr != nil {
			rawDB.Close()
			t.Fatalf("seed statement failed (%s): %v", stmt, execErr)
		}
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close pre-upgrade db: %v", err)
	}

	// Open with db.Open to apply 0005 automatically.
	upgraded, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open upgrade failed: %v", err)
	}
	defer upgraded.Close()

	var fkEnabled int
	if err := upgraded.Writer.QueryRowContext(ctx, `PRAGMA foreign_keys;`).Scan(&fkEnabled); err != nil {
		t.Fatalf("query PRAGMA foreign_keys after upgrade: %v", err)
	}
	if fkEnabled != 1 {
		t.Fatalf("expected PRAGMA foreign_keys=1 after upgrade, got %d", fkEnabled)
	}
	assertForeignKeyCheckClean(t, ctx, upgraded.Writer)

	// Every child table must keep only the 1 valid row and purge all orphan rows.
	for _, tbl := range []string{
		"profile_shares",
		"profile_share_ips",
		"profile_members",
		"profile_short_links",
		"agent_inbounds",
		"agent_worker_state",
		"agent_traffic_history",
		"agent_netdiag_history",
	} {
		assertTableCount(t, ctx, upgraded.Reader, tbl, 1)
	}
}

func TestMigration0007NormalizeBackfillAndCascade(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade_0007.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite db: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`); err != nil {
		rawDB.Close()
		t.Fatalf("create schema_migrations: %v", err)
	}

	preMigs := []struct {
		ver  int
		name string
	}{
		{1, "0001_init.sql"},
		{2, "0002_analytics_source_details.sql"},
		{3, "0003_drop_access_logs.sql"},
		{4, "0004_public_icons.sql"},
		{5, "0005_foreign_key_constraints.sql"},
		{6, "0006_auth_sessions.sql"},
	}
	for _, m := range preMigs {
		sqlBytes, readErr := os.ReadFile(filepath.Join("migrations", m.name))
		if readErr != nil {
			rawDB.Close()
			t.Fatalf("read migration %s: %v", m.name, readErr)
		}
		if _, execErr := rawDB.ExecContext(ctx, string(sqlBytes)); execErr != nil {
			rawDB.Close()
			t.Fatalf("apply %s: %v", m.name, execErr)
		}
		sum := sha256.Sum256(sqlBytes)
		if _, insErr := rawDB.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)`,
			m.ver, m.name, hex.EncodeToString(sum[:]),
		); insErr != nil {
			rawDB.Close()
			t.Fatalf("record %s: %v", m.name, insErr)
		}
	}
	if _, err := rawDB.ExecContext(ctx, `PRAGMA user_version = 6;`); err != nil {
		rawDB.Close()
		t.Fatalf("set user_version=6: %v", err)
	}

	seedStmts := []string{
		`INSERT INTO subscriptions (id, data, config_version) VALUES ('sub-1', '{"id":"sub-1","name":"AirportA","url":"https://a.example/sub","enabled":false,"sourceType":"local","sortIndex":2.5,"nodeCount":18,"lastError":"timeout"}', 2)`,
		`INSERT INTO nodes (id, data, config_version) VALUES ('node-1', '{"id":"node-1","name":"HK-VLESS","url":"vless://uuid@1.2.3.4:443#HK","enabled":true,"sortIndex":1}', 1)`,
		`INSERT INTO profiles (id, link_id, data, config_version) VALUES ('prof-1', 'p_one', '{"id":"prof-1","linkId":"p_one","name":"VIP","enabled":true,"isPublic":true,"sortIndex":3,"downloadCount":42,"shortLink":"https://s.example/vip","subscriptions":["sub-1",{"id":"sub-2"}],"manualNodes":["node-1"],"subProfiles":["prof-child"]}', 3)`,
		`INSERT INTO profiles (id, link_id, data, config_version) VALUES ('prof-empty', 'p_empty', '{"id":"prof-empty","name":"Empty","subscriptions":null}', 1)`,
		`INSERT INTO agent_workers (id, name, data) VALUES ('wk-1', 'Node1', '{"id":"wk-1","name":"Node1"}')`,
		`INSERT INTO agent_inbounds (id, worker_id, protocol, port, enabled, data) VALUES ('ib-1', 'wk-1', 'vless', 443, 1, '{"id":"ib-1","workerId":"wk-1","tag":"in-vless-443","up":1024,"down":2048}')`,
		`INSERT INTO agent_users (id, enabled, data) VALUES ('u-1', 1, '{"id":"u-1","email":"alice@example.com","enable":true,"expiryTime":1893456000000,"totalGB":10737418240,"up":111,"down":222}')`,
	}
	for _, stmt := range seedStmts {
		if _, execErr := rawDB.ExecContext(ctx, stmt); execErr != nil {
			rawDB.Close()
			t.Fatalf("seed statement failed (%s): %v", stmt, execErr)
		}
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close pre-upgrade db: %v", err)
	}

	upgraded, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open upgrade failed: %v", err)
	}
	defer upgraded.Close()

	// Verify subscriptions backfill
	var subName, subURL, subSourceType, subLastErr string
	var subEnabled int
	var subSort float64
	var subNodeCount int64
	if err := upgraded.Reader.QueryRowContext(ctx,
		`SELECT name, url, enabled, source_type, sort_index, node_count, last_error FROM subscriptions WHERE id = 'sub-1'`,
	).Scan(&subName, &subURL, &subEnabled, &subSourceType, &subSort, &subNodeCount, &subLastErr); err != nil {
		t.Fatalf("query backfilled subscription: %v", err)
	}
	if subName != "AirportA" || subURL != "https://a.example/sub" || subEnabled != 0 || subSourceType != "local" || subSort != 2.5 || subNodeCount != 18 || subLastErr != "timeout" {
		t.Fatalf("unexpected subscription backfill: name=%q url=%q enabled=%d src=%q sort=%v nc=%d err=%q",
			subName, subURL, subEnabled, subSourceType, subSort, subNodeCount, subLastErr)
	}

	// Verify nodes backfill
	var nodeName, nodeProto string
	var nodeEnabled int
	var nodeSort float64
	if err := upgraded.Reader.QueryRowContext(ctx,
		`SELECT name, protocol, enabled, sort_index FROM nodes WHERE id = 'node-1'`,
	).Scan(&nodeName, &nodeProto, &nodeEnabled, &nodeSort); err != nil {
		t.Fatalf("query backfilled node: %v", err)
	}
	if nodeName != "HK-VLESS" || nodeProto != "vless" || nodeEnabled != 1 || nodeSort != 1 {
		t.Fatalf("unexpected node backfill: name=%q proto=%q enabled=%d sort=%v", nodeName, nodeProto, nodeEnabled, nodeSort)
	}

	// Verify profiles backfill
	var profName, profSL string
	var profEnabled, profPublic int
	var profSort float64
	var profDC int64
	if err := upgraded.Reader.QueryRowContext(ctx,
		`SELECT name, enabled, is_public, sort_index, download_count, short_link FROM profiles WHERE id = 'prof-1'`,
	).Scan(&profName, &profEnabled, &profPublic, &profSort, &profDC, &profSL); err != nil {
		t.Fatalf("query backfilled profile: %v", err)
	}
	if profName != "VIP" || profEnabled != 1 || profPublic != 1 || profSort != 3 || profDC != 42 || profSL != "https://s.example/vip" {
		t.Fatalf("unexpected profile backfill: name=%q en=%d pub=%d sort=%v dc=%d sl=%q",
			profName, profEnabled, profPublic, profSort, profDC, profSL)
	}

	// Verify profile_resource_refs backfill & cascade delete
	assertTableCount(t, ctx, upgraded.Reader, "profile_resource_refs", 4)
	if _, err := upgraded.Writer.ExecContext(ctx, `DELETE FROM profiles WHERE id = 'prof-1'`); err != nil {
		t.Fatalf("delete prof-1: %v", err)
	}
	assertTableCount(t, ctx, upgraded.Reader, "profile_resource_refs", 0)

	// Verify agent_inbounds and agent_users backfill
	var ibTag string
	var ibUp, ibDown int64
	if err := upgraded.Reader.QueryRowContext(ctx, `SELECT tag, up, down FROM agent_inbounds WHERE id = 'ib-1'`).Scan(&ibTag, &ibUp, &ibDown); err != nil {
		t.Fatalf("query backfilled agent_inbounds: %v", err)
	}
	if ibTag != "in-vless-443" || ibUp != 1024 || ibDown != 2048 {
		t.Fatalf("unexpected agent_inbounds backfill: tag=%q up=%d down=%d", ibTag, ibUp, ibDown)
	}

	var uEmail string
	var uExpiry, uTotal, uUp, uDown int64
	if err := upgraded.Reader.QueryRowContext(ctx,
		`SELECT email, expiry_time, total_bytes, up, down FROM agent_users WHERE id = 'u-1'`,
	).Scan(&uEmail, &uExpiry, &uTotal, &uUp, &uDown); err != nil {
		t.Fatalf("query backfilled agent_users: %v", err)
	}
	if uEmail != "alice@example.com" || uExpiry != 1893456000000 || uTotal != 10737418240 || uUp != 111 || uDown != 222 {
		t.Fatalf("unexpected agent_users backfill: email=%q exp=%d total=%d up=%d down=%d", uEmail, uExpiry, uTotal, uUp, uDown)
	}
}
