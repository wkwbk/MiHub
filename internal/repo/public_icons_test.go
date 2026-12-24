package repo_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/wkwbk/MiHub/internal/repo"
)

func TestPublicIconRepo_PutGetListAndDeleteUnused(t *testing.T) {
	database := openTestDB(t)
	iconRepo := repo.NewPublicIconRepo(database)
	ctx := context.Background()

	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	hash1, err := iconRepo.Put(ctx, "image/png", pngBytes)
	if err != nil {
		t.Fatalf("Put png: %v", err)
	}
	if len(hash1) != 32 {
		t.Fatalf("expected 32-char hash, got %q", hash1)
	}

	// Duplicate Put must return the exact same hash idempotently.
	hash1Dup, err := iconRepo.Put(ctx, "image/png", pngBytes)
	if err != nil {
		t.Fatalf("Put duplicate png: %v", err)
	}
	if hash1Dup != hash1 {
		t.Fatalf("expected identical hash on duplicate put: %q vs %q", hash1Dup, hash1)
	}

	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6"/></svg>`)
	hash2, err := iconRepo.Put(ctx, "image/svg+xml", svgBytes)
	if err != nil {
		t.Fatalf("Put svg: %v", err)
	}
	if hash2 == hash1 {
		t.Fatalf("expected distinct hash for svg, got %q", hash2)
	}

	rec, found, err := iconRepo.Get(ctx, hash1)
	if err != nil || !found || rec == nil {
		t.Fatalf("Get(%q): found=%v err=%v", hash1, found, err)
	}
	if rec.Mime != "image/png" || !bytes.Equal(rec.Data, pngBytes) {
		t.Fatalf("unexpected Get record: mime=%q data=%x", rec.Mime, rec.Data)
	}

	list, err := iconRepo.ListAll(ctx)
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 icons, got %d", len(list))
	}

	// DeleteUnused immediately purges any unreferenced icon without a grace delay.
	deleted, err := iconRepo.DeleteUnused(ctx, map[string]struct{}{hash1: {}})
	if err != nil {
		t.Fatalf("DeleteUnused: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 unreferenced icon deleted immediately, got %d", deleted)
	}

	if _, found2, _ := iconRepo.Get(ctx, hash2); found2 {
		t.Fatalf("expected unreferenced icon %q to be deleted", hash2)
	}
	if _, found1, _ := iconRepo.Get(ctx, hash1); !found1 {
		t.Fatalf("expected referenced icon %q to remain", hash1)
	}
}
