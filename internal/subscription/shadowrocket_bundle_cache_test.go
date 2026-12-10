package subscription

import (
	"context"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestShadowrocketBundleCacheSurvivesNodeCacheInvalidation(t *testing.T) {
	if strings.HasPrefix(shadowrocketBundleCacheKey, "node_cache_") {
		t.Fatalf("shadowrocketBundleCacheKey %q must not share node_cache_* invalidation prefix", shadowrocketBundleCacheKey)
	}

	ctx := context.Background()
	database, err := db.Open(ctx, db.ResolvePath(t.TempDir()))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	cacheRepo := repo.NewCacheRepo(database)
	dataRepo := repo.NewDataRepo(database)

	if err := cacheRepo.PutJSON(ctx, shadowrocketBundleCacheKey, map[string]any{"text": "ok", "timestamp": 1}, nil); err != nil {
		t.Fatalf("seed bundle cache: %v", err)
	}
	repo.InvalidateNodeCaches(ctx, cacheRepo, dataRepo)

	_, found, err := cacheRepo.GetEntry(ctx, shadowrocketBundleCacheKey)
	if err != nil || !found {
		t.Fatalf("expected shadowrocket bundle cache to survive InvalidateNodeCaches, found=%v err=%v", found, err)
	}
}
