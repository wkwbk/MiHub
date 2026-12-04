package repo_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestMigrateLegacyNodeTransformIdempotent(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "migrate.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	settingsRepo := repo.NewSettingsRepo(database)
	dataRepo := repo.NewDataRepo(database)

	if err := settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "MiHub",
		"nodeTransformPresets": []any{
			map[string]any{
				"id": "preset-1",
				"config": map[string]any{
					"enabled": true,
					"filter": map[string]any{
						"useless": map[string]any{"enabled": true},
					},
					"dedup": map[string]any{"enabled": true, "mode": "serverPort"},
				},
			},
		},
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}

	if err := dataRepo.PutResource(ctx, map[string]any{
		"id":      "sub-1",
		"name":    "Sub1",
		"url":     "https://example.com/sub1",
		"enabled": true,
		"nodeTransform": map[string]any{
			"enabled": true,
			"filter": map[string]any{
				"exclude": map[string]any{"enabled": true, "rules": []any{"Expire"}},
			},
			"sort": map[string]any{"enabled": true},
		},
	}); err != nil {
		t.Fatalf("seed sub: %v", err)
	}

	if err := dataRepo.PutProfile(ctx, map[string]any{
		"id":                    "prof-1",
		"name":                  "Prof1",
		"enabled":               true,
		"nodeTransformPresetId": "preset-1",
	}); err != nil {
		t.Fatalf("seed profile: %v", err)
	}

	if err := repo.MigrateLegacyNodeTransform(ctx, dataRepo, settingsRepo); err != nil {
		t.Fatalf("first migration failed: %v", err)
	}

	sub, _, err := dataRepo.GetResourceByID(ctx, "sub-1")
	if err != nil {
		t.Fatalf("get sub: %v", err)
	}
	if _, hasLegacy := sub["nodeTransform"]; hasLegacy {
		t.Fatalf("expected legacy nodeTransform deleted on subscription, got %+v", sub)
	}
	opsSub, ok := sub["operators"].([]any)
	if !ok || len(opsSub) != 2 {
		t.Fatalf("expected 2 migrated operators on sub, got %#v", sub["operators"])
	}

	prof, _, err := dataRepo.GetProfileByID(ctx, "prof-1")
	if err != nil {
		t.Fatalf("get profile: %v", err)
	}
	if _, hasPreset := prof["nodeTransformPresetId"]; hasPreset {
		t.Fatalf("expected nodeTransformPresetId deleted on profile, got %+v", prof)
	}
	opsProf, ok := prof["operators"].([]any)
	if !ok || len(opsProf) != 2 {
		t.Fatalf("expected 2 migrated operators on profile, got %#v", prof["operators"])
	}

	// Verify migrated operators execute cleanly with RunOperatorChain
	out := core.RunOperatorChain(
		[]string{
			"trojan://00000000-0000-0000-0000-000000000000@127.0.0.1:443#%E6%B5%81%E9%87%8F%E5%89%A9%E4%BD%99%EF%BC%9A100GB",
			"trojan://pass@127.0.0.1:443#%E5%89%A9%E4%BD%99%E6%B5%81%E9%87%8F%EF%BC%9A100GB",
			"vless://11111111-1111-4111-8111-111111111111@hk1.example.com:443?encryption=none#HK-1",
			"vless://11111111-1111-4111-8111-111111111111@hk1.example.com:443?encryption=none#HK-1-Dup",
		},
		core.ConvertLegacyNodeTransformToOperators(map[string]any{
			"enabled": true,
			"filter":  map[string]any{"useless": map[string]any{"enabled": true}},
			"dedup":   map[string]any{"enabled": true, "mode": "serverPort"},
		}),
		nil,
	)
	if len(out) != 2 {
		t.Fatalf("unexpected migrated operator output len=%d: %#v", len(out), out)
	}

	settingsAfter, _, err := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if _, hasPresets := settingsAfter["nodeTransformPresets"]; hasPresets {
		t.Fatalf("expected nodeTransformPresets removed from settings")
	}

	// Second run must be an idempotent no-op without bumping configVersion again
	verBefore := sub["configVersion"]
	if err := repo.MigrateLegacyNodeTransform(ctx, dataRepo, settingsRepo); err != nil {
		t.Fatalf("second migration failed: %v", err)
	}
	subAfter, _, _ := dataRepo.GetResourceByID(ctx, "sub-1")
	if subAfter["configVersion"] != verBefore {
		t.Fatalf("expected idempotent second run not to bump configVersion: before=%v after=%v", verBefore, subAfter["configVersion"])
	}
}
