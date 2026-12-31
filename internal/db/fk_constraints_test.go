package db_test

import (
	"context"
	"database/sql"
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

	// Invalid parent references must be rejected across all FK child tables.
	invalidInserts := []struct {
		name string
		sql  string
	}{
		{"sub_users_missing_plan", `INSERT INTO sub_users (id, name, plan_id, token, created_at, updated_at) VALUES ('su1', 'Alice', 'missing-prof', 'tok1', 1, 1)`},
		{"sub_user_ips", `INSERT INTO sub_user_ips (user_id, ip_key, first_seen_at, last_seen_at) VALUES ('missing-sub-user', '1.1.1.1', 1, 1)`},
		{"sub_user_short_links", `INSERT INTO sub_user_short_links (user_id, slug, short_url, target_url) VALUES ('missing-sub-user', 'slug1', 'https://s/1', 'https://t/1')`},
		{"profile_resource_refs", `INSERT INTO profile_resource_refs (profile_id, ref_kind, ref_id) VALUES ('missing-prof', 'subscription', 's1')`},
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

	// Insert valid sub_user + plan hierarchy WITHOUT any agent_users rows (proving zero FK coupling) and verify ON DELETE CASCADE.
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		stmts := []string{
			`INSERT INTO profiles (id, data) VALUES ('p1', '{"id":"p1","name":"Plan1"}')`,
			`INSERT INTO sub_users (id, name, kind, enabled, plan_id, token, created_at, updated_at) VALUES ('su1', 'Alice', 'standard', 1, 'p1', 'tok1', 1, 1)`,
			`INSERT INTO sub_user_ips (user_id, ip_key, first_seen_at, last_seen_at) VALUES ('su1', '1.2.3.4', 1, 1)`,
			`INSERT INTO sub_user_short_links (user_id, slug, short_url, target_url) VALUES ('su1', 'slug1', 'https://s/1', 'https://t/1')`,
		}
		for _, stmt := range stmts {
			if _, execErr := tx.ExecContext(txCtx, stmt); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("insert valid sub_user hierarchy: %v", err)
	}

	if _, err := database.Writer.ExecContext(ctx, `DELETE FROM sub_users WHERE id = 'su1'`); err != nil {
		t.Fatalf("delete sub_user su1: %v", err)
	}
	assertTableCount(t, ctx, database.Reader, "sub_user_ips", 0)
	assertTableCount(t, ctx, database.Reader, "sub_user_short_links", 0)

	// Deleting a plan sets sub_users.plan_id = NULL without deleting the sub_user.
	if _, err := database.Writer.ExecContext(ctx, `INSERT INTO profiles (id, data) VALUES ('p2', '{"id":"p2","name":"Plan2"}')`); err != nil {
		t.Fatalf("insert profile p2: %v", err)
	}
	if _, err := database.Writer.ExecContext(ctx, `INSERT INTO sub_users (id, name, kind, enabled, plan_id, token, created_at, updated_at) VALUES ('su2', 'Bob', 'standard', 1, 'p2', 'tok2', 1, 1)`); err != nil {
		t.Fatalf("insert sub_user su2: %v", err)
	}
	if _, err := database.Writer.ExecContext(ctx, `DELETE FROM profiles WHERE id = 'p2'`); err != nil {
		t.Fatalf("delete profile p2: %v", err)
	}
	var nullPlanID sql.NullString
	if err := database.Reader.QueryRowContext(ctx, `SELECT plan_id FROM sub_users WHERE id = 'su2'`).Scan(&nullPlanID); err != nil {
		t.Fatalf("query su2.plan_id after p2 delete: %v", err)
	}
	if nullPlanID.Valid {
		t.Fatalf("expected su2.plan_id NULL after p2 delete, got %q", nullPlanID.String)
	}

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
