package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
)

func TestMigration0011CleanupAndAuditIndex(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy-v10.db")

	writer, err := sql.Open("sqlite", buildFileURI(dbPath, false))
	if err != nil {
		t.Fatalf("open legacy sqlite writer: %v", err)
	}
	if _, err := writer.ExecContext(ctx, createSchemaMigrationsSQL); err != nil {
		writer.Close()
		t.Fatalf("create schema_migrations: %v", err)
	}

	migrations, err := loadEmbeddedMigrations()
	if err != nil {
		writer.Close()
		t.Fatalf("loadEmbeddedMigrations: %v", err)
	}
	for _, m := range migrations {
		if m.version > 10 {
			continue
		}
		if _, err := writer.ExecContext(ctx, m.sql); err != nil {
			writer.Close()
			t.Fatalf("apply migration %s: %v", m.name, err)
		}
		if _, err := writer.ExecContext(
			ctx,
			`INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)`,
			m.version, m.name, m.checksum,
		); err != nil {
			writer.Close()
			t.Fatalf("record migration %s: %v", m.name, err)
		}
		if _, err := writer.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d;", m.version)); err != nil {
			writer.Close()
			t.Fatalf("set user_version for %s: %v", m.name, err)
		}
	}

	seedStmts := []string{
		`INSERT INTO agent_kv_config (key, value_json) VALUES ('cloudflare', '{"apiToken":" cf-legacy-secret "}');`,
		`INSERT INTO profiles (id, link_id, data, config_version) VALUES (
			'prof-1',
			'link-1',
			'{"id":"prof-1","name":"Main","linkId":"link-1","enabled":true,"transformConfigMode":"custom","transformConfig":"legacy","ruleLevel":"full","builtinTransform":true,"subconverter":"https://old.example","clashRuleLevel":"all","customId":"old-custom","configVersion":3,"version":9}',
			3
		);`,
		`INSERT INTO nodes (id, data, config_version) VALUES (
			'node-1',
			'{"id":"node-1","name":"HK-1","url":"vless://example","latency":45,"status":"ok","latencyMode":"tcping","lastTestedAt":"2026-01-01T00:00:00Z","configVersion":2,"version":4}',
			2
		);`,
		`INSERT INTO subscriptions (id, data, config_version) VALUES (
			'sub-1',
			'{"id":"sub-1","name":"Sub-1","url":"https://sub.example/a","configVersion":5,"version":8}',
			5
		);`,
		`INSERT INTO settings (key, value) VALUES (
			'main',
			'{"FileName":"MiHub","BotChatID":"12345","botToken":"legacy-bot-secret","configVersion":2,"version":7}'
		);`,
		`INSERT INTO audit_logs (id, timestamp, action, category, actor, ip, req_id, target, status, detail) VALUES (
			'audit-upper-1',
			1733300000000,
			'AUTH.LOGIN_FAILED',
			'AUTH',
			'admin',
			'127.0.0.1',
			'req-1',
			'admin',
			'FAILURE',
			'{}'
		);`,
	}
	for _, stmt := range seedStmts {
		if _, err := writer.ExecContext(ctx, stmt); err != nil {
			writer.Close()
			t.Fatalf("seed legacy data failed (%s): %v", stmt, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close legacy writer: %v", err)
	}

	database, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open (migrate 0011): %v", err)
	}
	defer database.Close()

	// 1. Legacy cloudflare KV migrated to agent_dns_providers and KV deleted.
	var cfKVCount int
	if err := database.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_kv_config WHERE key = 'cloudflare'`).Scan(&cfKVCount); err != nil {
		t.Fatalf("query cloudflare KV count: %v", err)
	}
	if cfKVCount != 0 {
		t.Fatalf("expected legacy cloudflare KV deleted, got count=%d", cfKVCount)
	}
	var provID, provName, provType, provCfg string
	var provDefault int
	if err := database.Reader.QueryRowContext(
		ctx,
		`SELECT id, name, type, config_json, is_default FROM agent_dns_providers WHERE id = 'cf-default'`,
	).Scan(&provID, &provName, &provType, &provCfg, &provDefault); err != nil {
		t.Fatalf("query migrated cloudflare provider: %v", err)
	}
	var cfgObj map[string]string
	if err := json.Unmarshal([]byte(provCfg), &cfgObj); err != nil {
		t.Fatalf("unmarshal provider config_json: %v", err)
	}
	if provName != "Cloudflare" || provType != "cloudflare" || provDefault != 1 || cfgObj["apiToken"] != "cf-legacy-secret" {
		t.Fatalf("unexpected migrated provider row: id=%q name=%q type=%q default=%d cfg=%v", provID, provName, provType, provDefault, cfgObj)
	}

	// 2. Deprecated JSON keys removed while active fields stay intact.
	checkStripped := func(query string, wantPresent []string, wantAbsent []string) {
		t.Helper()
		var raw string
		if err := database.Reader.QueryRowContext(ctx, query).Scan(&raw); err != nil {
			t.Fatalf("query %s: %v", query, err)
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			t.Fatalf("unmarshal %s: %v", raw, err)
		}
		for _, k := range wantPresent {
			if _, ok := obj[k]; !ok {
				t.Fatalf("expected key %q preserved in %s", k, raw)
			}
		}
		for _, k := range wantAbsent {
			if _, ok := obj[k]; ok {
				t.Fatalf("expected deprecated key %q removed from %s", k, raw)
			}
		}
	}

	checkStripped(
		`SELECT data FROM profiles WHERE id = 'prof-1'`,
		[]string{"id", "name", "linkId", "enabled"},
		[]string{"transformConfigMode", "transformConfig", "ruleLevel", "builtinTransform", "subconverter", "clashRuleLevel", "customId", "configVersion", "version"},
	)
	checkStripped(
		`SELECT data FROM nodes WHERE id = 'node-1'`,
		[]string{"id", "name", "url"},
		[]string{"latency", "status", "latencyMode", "lastTestedAt", "configVersion", "version"},
	)
	checkStripped(
		`SELECT data FROM subscriptions WHERE id = 'sub-1'`,
		[]string{"id", "name", "url"},
		[]string{"configVersion", "version"},
	)
	checkStripped(
		`SELECT value FROM settings WHERE key = 'main'`,
		[]string{"FileName", "BotChatID"},
		[]string{"botToken", "configVersion", "version"},
	)

	// 3. audit_logs normalized to lowercase and idx_audit_logs_status created.
	var action, category, status string
	if err := database.Reader.QueryRowContext(
		ctx,
		`SELECT action, category, status FROM audit_logs WHERE id = 'audit-upper-1'`,
	).Scan(&action, &category, &status); err != nil {
		t.Fatalf("query audit_logs: %v", err)
	}
	if action != "auth.login_failed" || category != "auth" || status != "failure" {
		t.Fatalf("expected lowercased audit fields, got action=%q category=%q status=%q", action, category, status)
	}

	var idxCount int
	if err := database.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_audit_logs_status'`,
	).Scan(&idxCount); err != nil {
		t.Fatalf("query idx_audit_logs_status: %v", err)
	}
	if idxCount != 1 {
		t.Fatalf("expected idx_audit_logs_status to exist")
	}
}
