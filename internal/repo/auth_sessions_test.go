package repo_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestAuthSessionRepoLifecycleAndPruning(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	sessions := repo.NewAuthSessionRepo(database)
	now := time.Now().UnixMilli()

	rec := repo.AuthSessionRecord{
		ID:         "sess_1",
		TokenHash:  "hash_v1",
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now + 60_000,
		IP:         "127.0.0.1",
		UserAgent:  "test-agent",
	}
	if err := sessions.Create(ctx, rec); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, found, err := sessions.GetByID(ctx, "sess_1")
	if err != nil || !found || got == nil || got.TokenHash != "hash_v1" || got.RevokedAt != nil {
		t.Fatalf("GetByID mismatch: found=%v err=%v rec=%+v", found, err, got)
	}

	// Wrong old hash cannot rotate.
	if ok, err := sessions.RotateToken(ctx, "sess_1", "wrong_hash", "hash_v2", now+10, now+120_000); err != nil || ok {
		t.Fatalf("expected RotateToken with wrong hash to fail, ok=%v err=%v", ok, err)
	}

	// Matching old hash rotates atomically; replay of old hash fails immediately.
	if ok, err := sessions.RotateToken(ctx, "sess_1", "hash_v1", "hash_v2", now+10, now+120_000); err != nil || !ok {
		t.Fatalf("expected RotateToken to succeed, ok=%v err=%v", ok, err)
	}
	if ok, err := sessions.RotateToken(ctx, "sess_1", "hash_v1", "hash_v3", now+20, now+120_000); err != nil || ok {
		t.Fatalf("expected replay RotateToken with hash_v1 to fail, ok=%v err=%v", ok, err)
	}

	// RevokeByID marks revoked_at and blocks subsequent RotateToken.
	if err := sessions.RevokeByID(ctx, "sess_1", now+30); err != nil {
		t.Fatalf("RevokeByID: %v", err)
	}
	if ok, err := sessions.RotateToken(ctx, "sess_1", "hash_v2", "hash_v3", now+40, now+120_000); err != nil || ok {
		t.Fatalf("expected revoked session RotateToken to fail, ok=%v err=%v", ok, err)
	}

	// Expired session creation & pruning.
	if err := sessions.Create(ctx, repo.AuthSessionRecord{
		ID:         "sess_expired",
		TokenHash:  "hash_exp",
		CreatedAt:  now - 10_000,
		LastSeenAt: now - 10_000,
		ExpiresAt:  now - 1,
	}); err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	deleted, err := sessions.PruneExpired(ctx, now)
	if err != nil || deleted != 1 {
		t.Fatalf("expected 1 expired row pruned, got deleted=%d err=%v", deleted, err)
	}
	if _, found, _ := sessions.GetByID(ctx, "sess_expired"); found {
		t.Fatalf("expected sess_expired deleted")
	}

	// RevokeAll revokes active sessions.
	if err := sessions.Create(ctx, repo.AuthSessionRecord{
		ID:         "sess_active",
		TokenHash:  "hash_act",
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now + 60_000,
	}); err != nil {
		t.Fatalf("Create active: %v", err)
	}
	if err := sessions.RevokeAll(ctx, now+50); err != nil {
		t.Fatalf("RevokeAll: %v", err)
	}
	gotAct, found, err := sessions.GetByID(ctx, "sess_active")
	if err != nil || !found || gotAct.RevokedAt == nil {
		t.Fatalf("expected sess_active revoked, got found=%v err=%v rec=%+v", found, err, gotAct)
	}
}
