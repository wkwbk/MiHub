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

	// Invalid parent references must be rejected across all Plan B FK child tables.
	invalidInserts := []struct {
		name string
		sql  string
	}{
		{"user_subscriptions", `INSERT INTO user_subscriptions (user_id, token, created_at, updated_at) VALUES ('missing-user', 'tok1', 1, 1)`},
		{"user_subscriptions_missing_plan", `INSERT INTO user_subscriptions (user_id, plan_id, token, created_at, updated_at) VALUES ('u1', 'missing-prof', 'tok1', 1, 1)`},
		{"user_sub_ips", `INSERT INTO user_sub_ips (user_id, ip_key, first_seen_at, last_seen_at) VALUES ('missing-user', '1.1.1.1', 1, 1)`},
		{"user_short_links", `INSERT INTO user_short_links (user_id, slug, short_url, target_url) VALUES ('missing-user', 'slug1', 'https://s/1', 'https://t/1')`},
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

	// Insert valid user + plan hierarchy and verify ON DELETE CASCADE.
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		stmts := []string{
			`INSERT INTO profiles (id, data) VALUES ('p1', '{"id":"p1","name":"Plan1"}')`,
			`INSERT INTO agent_users (id, kind, enabled, email, data) VALUES ('u1', 'standard', 1, 'u1@example.com', '{"id":"u1","email":"u1@example.com"}')`,
			`INSERT INTO user_subscriptions (user_id, plan_id, token, created_at, updated_at) VALUES ('u1', 'p1', 'tok1', 1, 1)`,
			`INSERT INTO user_sub_ips (user_id, ip_key, first_seen_at, last_seen_at) VALUES ('u1', '1.2.3.4', 1, 1)`,
			`INSERT INTO user_short_links (user_id, slug, short_url, target_url) VALUES ('u1', 'slug1', 'https://s/1', 'https://t/1')`,
		}
		for _, stmt := range stmts {
			if _, execErr := tx.ExecContext(txCtx, stmt); execErr != nil {
				return execErr
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("insert valid user hierarchy: %v", err)
	}

	if _, err := database.Writer.ExecContext(ctx, `DELETE FROM agent_users WHERE id = 'u1'`); err != nil {
		t.Fatalf("delete agent_user u1: %v", err)
	}
	assertTableCount(t, ctx, database.Reader, "user_subscriptions", 0)
	assertTableCount(t, ctx, database.Reader, "user_sub_ips", 0)
	assertTableCount(t, ctx, database.Reader, "user_short_links", 0)

	// Deleting a plan sets user_subscriptions.plan_id = NULL without deleting the user subscription.
	if _, err := database.Writer.ExecContext(ctx, `INSERT INTO profiles (id, data) VALUES ('p2', '{"id":"p2","name":"Plan2"}')`); err != nil {
		t.Fatalf("insert profile p2: %v", err)
	}
	if _, err := database.Writer.ExecContext(ctx, `INSERT INTO agent_users (id, kind, enabled, email, data) VALUES ('u2', 'standard', 1, 'u2@example.com', '{"id":"u2","email":"u2@example.com"}')`); err != nil {
		t.Fatalf("insert agent_user u2: %v", err)
	}
	if _, err := database.Writer.ExecContext(ctx, `INSERT INTO user_subscriptions (user_id, plan_id, token, created_at, updated_at) VALUES ('u2', 'p2', 'tok2', 1, 1)`); err != nil {
		t.Fatalf("insert user_subscription u2: %v", err)
	}
	if _, err := database.Writer.ExecContext(ctx, `DELETE FROM profiles WHERE id = 'p2'`); err != nil {
		t.Fatalf("delete profile p2: %v", err)
	}
	var nullPlanID sql.NullString
	if err := database.Reader.QueryRowContext(ctx, `SELECT plan_id FROM user_subscriptions WHERE user_id = 'u2'`).Scan(&nullPlanID); err != nil {
		t.Fatalf("query u2.plan_id after p2 delete: %v", err)
	}
	if nullPlanID.Valid {
		t.Fatalf("expected u2.plan_id NULL after p2 delete, got %q", nullPlanID.String)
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
