package repo

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
)

func TestAuditLogRepoLifecycleAndRedaction(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	auditRepo := NewAuditLogRepo(database)
	now := time.Now().UnixMilli()

	// Append entries including sensitive values that must be redacted.
	if err := auditRepo.Append(ctx, AuditLogEntry{
		ID:        "a-1",
		Timestamp: now - 2000,
		Action:    "auth.login_failed",
		Category:  "auth",
		Actor:     "anonymous",
		IP:        "203.0.113.10",
		ReqID:     "req-1",
		Target:    "admin",
		Status:    "failure",
		Detail: map[string]any{
			"reason":   "invalid_password",
			"password": "my-plain-password",
			"token":    "secret-tok",
		},
	}); err != nil {
		t.Fatalf("Append a-1: %v", err)
	}

	if err := auditRepo.Append(ctx, AuditLogEntry{
		ID:        "a-2",
		Timestamp: now - 1000,
		Action:    "settings.update",
		Category:  "settings",
		Actor:     "admin",
		IP:        "127.0.0.1",
		ReqID:     "req-2",
		Target:    "main",
		Status:    "success",
		Detail:    map[string]any{"keys": []string{"myToken", "enableAccessLog"}},
	}); err != nil {
		t.Fatalf("Append a-2: %v", err)
	}

	// Old entry beyond maxAge for Prune test.
	if err := auditRepo.Append(ctx, AuditLogEntry{
		ID:        "a-old",
		Timestamp: time.Now().Add(-100 * 24 * time.Hour).UnixMilli(),
		Action:    "auth.login",
		Category:  "auth",
		Status:    "success",
	}); err != nil {
		t.Fatalf("Append a-old: %v", err)
	}

	// Verify old entry was auto-pruned on Append and secrets were redacted.
	all, total, err := auditRepo.List(ctx, AuditLogQueryOptions{Limit: 10})
	if err != nil {
		t.Fatalf("List all: %v", err)
	}
	if total != 2 || len(all) != 2 {
		t.Fatalf("expected 2 entries (old auto-pruned), got total=%d len=%d", total, len(all))
	}
	if all[0].ID != "a-2" || all[1].ID != "a-1" {
		t.Fatalf("expected newest-first ordering [a-2, a-1], got [%s, %s]", all[0].ID, all[1].ID)
	}

	rawDetail, _ := json.Marshal(all[1].Detail)
	if strings.Contains(string(rawDetail), "my-plain-password") || strings.Contains(string(rawDetail), "secret-tok") {
		t.Fatalf("expected password and token redacted in stored detail, got %s", rawDetail)
	}
	if !strings.Contains(string(rawDetail), "[REDACTED]") || all[1].Detail["reason"] != "invalid_password" {
		t.Fatalf("expected [REDACTED] and reason in detail, got %s", rawDetail)
	}

	// Filter by category & status & search.
	filtered, fTotal, err := auditRepo.List(ctx, AuditLogQueryOptions{
		Category: "auth",
		Status:   "failure",
		Search:   "203.0.113",
	})
	if err != nil {
		t.Fatalf("List filtered: %v", err)
	}
	if fTotal != 1 || len(filtered) != 1 || filtered[0].ID != "a-1" {
		t.Fatalf("unexpected filtered result: total=%d entries=%+v", fTotal, filtered)
	}

	// Prune down to 1 row.
	deleted, err := auditRepo.Prune(ctx, 1, DefaultAuditLogMaxAge)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 deleted row on Prune(1), got %d", deleted)
	}

	// Clear all rows.
	if err := auditRepo.Clear(ctx); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	afterClear, cTotal, err := auditRepo.List(ctx, AuditLogQueryOptions{})
	if err != nil || cTotal != 0 || len(afterClear) != 0 {
		t.Fatalf("expected empty after Clear, got total=%d len=%d err=%v", cTotal, len(afterClear), err)
	}
}
