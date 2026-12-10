package repo

import (
	"context"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
)

func TestCacheRepoProtectiveMetaBatchAndConsumeKey(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, db.ResolvePath(t.TempDir()))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	cache := NewCacheRepo(database)

	// 1. Entry with explicit nodeCount + updatedAt
	if err := cache.PutJSON(ctx, "node_cache_subscription_s1", map[string]any{
		"updatedAt": "2026-12-10T01:00:00Z",
		"nodeCount": 42,
		"nodes":     []string{"vless://a", "vless://b"},
	}, nil); err != nil {
		t.Fatalf("put s1: %v", err)
	}
	// 2. Legacy entry without nodeCount (falls back to json_array_length(nodes))
	if err := cache.PutJSON(ctx, "node_cache_subscription_s2", map[string]any{
		"nodes": []string{"ss://a", "ss://b", "ss://c"},
	}, nil); err != nil {
		t.Fatalf("put s2: %v", err)
	}
	// 3. Expired entry must be omitted
	past := time.Now().Add(-time.Minute).UnixMilli()
	if err := cache.PutJSON(ctx, "node_cache_subscription_expired", map[string]any{
		"updatedAt": "2026-01-01T00:00:00Z",
		"nodeCount": 9,
	}, &past); err != nil {
		t.Fatalf("put expired: %v", err)
	}

	metas, err := cache.GetProtectiveCacheMetaBatch(ctx, []string{
		"node_cache_subscription_s1",
		"node_cache_subscription_s2",
		"node_cache_subscription_expired",
		"node_cache_subscription_missing",
	})
	if err != nil {
		t.Fatalf("GetProtectiveCacheMetaBatch failed: %v", err)
	}
	if len(metas) != 2 {
		t.Fatalf("expected 2 active metas, got %d: %+v", len(metas), metas)
	}
	m1 := metas["node_cache_subscription_s1"]
	if m1.UpdatedAt != "2026-12-10T01:00:00Z" || m1.NodeCount == nil || *m1.NodeCount != 42 {
		t.Fatalf("unexpected m1: %+v", m1)
	}
	m2 := metas["node_cache_subscription_s2"]
	if m2.UpdatedAt == "" || m2.NodeCount == nil || *m2.NodeCount != 3 {
		t.Fatalf("unexpected m2: %+v", m2)
	}

	// 4. ConsumeKey is strictly atomic/one-shot and rejects expired keys.
	future := time.Now().Add(time.Minute).UnixMilli()
	if err := cache.PutJSON(ctx, "nonce:ok", map[string]any{"ok": true}, &future); err != nil {
		t.Fatalf("put nonce:ok: %v", err)
	}
	if err := cache.PutJSON(ctx, "nonce:expired", map[string]any{"ok": true}, &past); err != nil {
		t.Fatalf("put nonce:expired: %v", err)
	}

	ok1, err := cache.ConsumeKey(ctx, "nonce:ok")
	if err != nil || !ok1 {
		t.Fatalf("expected first ConsumeKey(nonce:ok)=true, got %v err=%v", ok1, err)
	}
	ok2, err := cache.ConsumeKey(ctx, "nonce:ok")
	if err != nil || ok2 {
		t.Fatalf("expected second ConsumeKey(nonce:ok)=false, got %v err=%v", ok2, err)
	}
	okExp, err := cache.ConsumeKey(ctx, "nonce:expired")
	if err != nil || okExp {
		t.Fatalf("expected ConsumeKey(nonce:expired)=false, got %v err=%v", okExp, err)
	}
}
