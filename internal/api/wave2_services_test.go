package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

func setupWave2ServiceTest(t *testing.T) (*repo.DataRepo, *repo.CacheRepo, *repo.SettingsRepo, *resourceService, *subscriptionService) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "wave2_svc.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	data := repo.NewDataRepo(database)
	cache := repo.NewCacheRepo(database)
	settings := repo.NewSettingsRepo(database)

	resSvc := newResourceService(resourceServiceDeps{
		data:     data,
		cache:    cache,
		settings: settings,
	})
	subSvc := newSubscriptionService(subscriptionServiceDeps{
		data:     data,
		cache:    cache,
		settings: settings,
		outboundPolicy: func() netutil.OutboundPolicy {
			return netutil.OutboundPolicy{AllowPrivate: true}
		},
	})
	t.Cleanup(func() { subSvc.Shutdown(context.Background()) })
	return data, cache, settings, resSvc, subSvc
}

func TestWave2ResourceServiceDirectLifecycleOCCAndPruning(t *testing.T) {
	ctx := context.Background()
	data, _, _, resSvc, _ := setupWave2ServiceTest(t)

	// Create resource + OCC patch + conflict detection without HTTP layer.
	created, svcErr := resSvc.createResource(ctx, subscriptionCfg, map[string]any{
		"name":    "DirectSub",
		"url":     "https://direct.example/sub",
		"enabled": true,
	}, adminResourceOpts(subscriptionCfg))
	if svcErr != nil {
		t.Fatalf("createResource: %+v", svcErr)
	}
	subID := strVal(created, "id")

	patched, svcErr := resSvc.patchResource(ctx, subscriptionCfg, subID, map[string]any{
		"name":          "DirectSubV2",
		"configVersion": 1,
	}, adminResourceOpts(subscriptionCfg))
	if svcErr != nil || strVal(patched, "name") != "DirectSubV2" {
		t.Fatalf("patchResource v1->v2 failed: err=%+v saved=%+v", svcErr, patched)
	}

	// Stale configVersion=1 must return 409 VERSION_CONFLICT.
	_, conflictErr := resSvc.patchResource(ctx, subscriptionCfg, subID, map[string]any{
		"name":          "Stale",
		"configVersion": 1,
	}, adminResourceOpts(subscriptionCfg))
	if conflictErr == nil || conflictErr.status != http.StatusConflict || conflictErr.code != "VERSION_CONFLICT" {
		t.Fatalf("expected 409 VERSION_CONFLICT, got %+v", conflictErr)
	}

	// Batch import manual nodes + profile reference pruning on batch delete.
	imported, svcErr := resSvc.batchImportResources(ctx, nodeCfg, []any{
		map[string]any{"name": "N1", "url": "vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#N1"},
	}, adminResourceOpts(nodeCfg))
	if svcErr != nil || len(imported) != 1 {
		t.Fatalf("batchImportResources: %+v", svcErr)
	}
	nodeID := strVal(imported[0], "id")

	// Child profile + parent profile referencing child by ID and node by ID.
	childProf, svcErr := resSvc.createProfile(ctx, map[string]any{
		"name": "Child",
	}, adminProfileOpts())
	if svcErr != nil {
		t.Fatalf("create childProfile: %+v", svcErr)
	}
	parentProf, svcErr := resSvc.createProfile(ctx, map[string]any{
		"name":          "Parent",
		"subscriptions": []any{subID},
		"manualNodes":   []any{nodeID},
		"subProfiles":   []any{strVal(childProf, "id")},
	}, adminProfileOpts())
	if svcErr != nil {
		t.Fatalf("create parentProfile: %+v", svcErr)
	}

	// Deleting child profile must prune its linkId ref from parent profile via resourceService.
	_, updated, svcErr := resSvc.deleteProfile(ctx, strVal(childProf, "id"), adminProfileOpts())
	if svcErr != nil || len(updated) != 1 {
		t.Fatalf("deleteProfile pruning child_link_w2 failed: err=%+v updated=%+v", svcErr, updated)
	}
	reloadedParent, found, err := data.GetProfileByID(ctx, strVal(parentProf, "id"))
	if err != nil || !found {
		t.Fatalf("GetProfileByID parent: %v", err)
	}
	if subProfs, _ := reloadedParent["subProfiles"].([]any); len(subProfs) != 0 {
		t.Fatalf("expected subProfiles pruned, got %+v", subProfs)
	}

	// Batch toggle + batch delete resources prunes remaining refs.
	toggled, svcErr := resSvc.batchToggleResources(ctx, subscriptionCfg, false, map[string]struct{}{subID: {}}, false)
	if svcErr != nil || len(toggled) != 1 || toggled[0]["enabled"] != false {
		t.Fatalf("batchToggleResources failed: err=%+v toggled=%+v", svcErr, toggled)
	}
	delIDs, updatedFromRes, svcErr := resSvc.batchDeleteResources(ctx, subscriptionCfg, false, map[string]struct{}{subID: {}})
	if svcErr != nil || len(delIDs) != 1 || len(updatedFromRes) != 1 {
		t.Fatalf("batchDeleteResources failed: err=%+v delIDs=%+v updated=%+v", svcErr, delIDs, updatedFromRes)
	}
}

func TestWave2SubscriptionServiceLosslessRawConfigNodeIR(t *testing.T) {
	ctx := context.Background()
	data, _, _, _, subSvc := setupWave2ServiceTest(t)

	// Lossless MASQUE / custom Clash rawConfig manual node (no URL fallback equivalent).
	if err := data.PutManualNode(ctx, map[string]any{
		"id":           "mn-raw-1",
		"name":         "LosslessClashNode",
		"isManualNode": true,
		"enabled":      true,
		"rawFormat":    "clash",
		"rawConfig": map[string]any{
			"name":        "LosslessClashNode",
			"type":        "masque",
			"server":      "raw.example.com",
			"port":        443,
			"private-key": "raw-private-key",
			"public-key":  "raw-public-key",
			"ip":          "172.16.0.2/32",
		},
	}); err != nil {
		t.Fatalf("PutManualNode rawConfig node: %v", err)
	}

	profile := map[string]any{
		"id":          "prof-raw",
		"name":        "RawProf",
		"enabled":     true,
		"manualNodes": []any{"mn-raw-1"},
	}

	pipeline := subSvc.collectAndBuildForPlan(ctx, profile, false, map[string]any{}, map[string]string{}, false, resolveRequestIdentity(nil))
	if pipeline.RealNodeCount != 1 || len(pipeline.NodeIRs) != 1 {
		t.Fatalf("expected 1 lossless NodeIR, got RealNodeCount=%d len=%d", pipeline.RealNodeCount, len(pipeline.NodeIRs))
	}
	if len(pipeline.Nodes) != 0 {
		t.Fatalf("expected 0 URI strings for raw-only MASQUE node (proving URI round-trip would drop it), got %+v", pipeline.Nodes)
	}
	ir := pipeline.NodeIRs[0]
	if ir.RawFormat != "clash" || ir.RawConfig == nil || ir.RawConfig["private-key"] != "raw-private-key" {
		t.Fatalf("expected preserved RawFormat/RawConfig on NodeIR, got %+v", ir)
	}

	// BuildMultiSocksBindings directly on pipeline.NodeIRs avoids string round-trip loss.
	bindings := subscription.BuildMultiSocksBindings(pipeline.NodeIRs, &subscription.MultiSocksConfig{
		Enabled:   true,
		Listen:    "127.0.0.1",
		StartPort: 42001,
		MaxPorts:  10,
	})
	if len(bindings) != 1 || bindings[0].Port != 42001 || !strings.Contains(bindings[0].ProxyName, "LosslessClashNode") {
		t.Fatalf("unexpected BuildMultiSocksBindings from lossless NodeIR: %+v", bindings)
	}
}

func TestWave2ShareMutationInvalidatesRenderedSubscriptionCacheImmediately(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open(ctx, filepath.Join(dir, "wave2_share_cache.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	dataRepo := repo.NewDataRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	settingsRepo := repo.NewSettingsRepo(database)
	master, err := agent.NewMasterServerWithDB(database, "wave2-worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}
	defer master.Close()

	authSvc := auth.NewService(auth.ServiceOptions{
		SettingsRepo:     settingsRepo,
		CacheRepo:        cacheRepo,
		AuthMode:         "dual",
		DesktopToken:     "wave2-desktop-tok",
		EnvAdminPassword: "test-admin-password",
	})
	rt := NewRouter(RouterOptions{
		Auth:     authSvc,
		Settings: settingsRepo,
		Cache:    cacheRepo,
		Data:     dataRepo,
		Master:   master,
	})
	srv := httptest.NewServer(rt)
	defer func() {
		srv.Close()
		rt.Shutdown(context.Background())
	}()
	base := srv.URL

	prof := map[string]any{
		"id":            "prof-share-cache",
		"linkId":        "p_share_cache",
		"name":          "ShareCacheProfile",
		"enabled":       true,
		"subscriptions": []any{},
		"manualNodes":   []any{"mn-share-1"},
	}
	if err := dataRepo.PutManualNode(ctx, map[string]any{
		"id":           "mn-share-1",
		"name":         "CacheNode",
		"url":          "vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#CacheNode",
		"isManualNode": true,
		"enabled":      true,
	}); err != nil {
		t.Fatalf("PutManualNode: %v", err)
	}
	if err := dataRepo.PutProfile(ctx, prof); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}

	reqCreate, _ := http.NewRequest(http.MethodPost, base+"/api/members", strings.NewReader(`{"email":"CacheMember","kind":"temporary","token":"shcachetok1","displayName":"OldShareTitle","hideTrafficInfo":false,"planId":"prof-share-cache"}`))
	reqCreate.Header.Set("Authorization", "Bearer wave2-desktop-tok")
	reqCreate.Header.Set("Content-Type", "application/json")
	createResp, err := http.DefaultClient.Do(reqCreate)
	if err != nil {
		t.Fatalf("POST /api/members: %v", err)
	}
	var createRes struct {
		Data struct {
			Member struct {
				ID string `json:"id"`
			} `json:"member"`
		} `json:"data"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&createRes); err != nil {
		createResp.Body.Close()
		t.Fatalf("decode create member: %v", err)
	}
	createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated || createRes.Data.Member.ID == "" {
		t.Fatalf("POST /api/members failed: status=%d res=%+v", createResp.StatusCode, createRes)
	}
	userID := createRes.Data.Member.ID

	pull := func(titleExpected string, expectCache string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+"/sub/shcachetok1?target=clash", nil)
		req.Header.Set("User-Agent", "clash-verge/v2.0")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET share sub: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		if gotCache := resp.Header.Get("X-Cache-Status"); expectCache != "" && gotCache != expectCache {
			t.Fatalf("expected X-Cache-Status=%q, got %q", expectCache, gotCache)
		}
		gotDisp := resp.Header.Get("Content-Disposition")
		if !strings.Contains(gotDisp, titleExpected) {
			t.Fatalf("expected Content-Disposition to contain %q, got %q", titleExpected, gotDisp)
		}
	}

	pull("OldShareTitle", "MISS")
	pull("OldShareTitle", "HIT")

	// Update user subscription DisplayName through HTTP PATCH /api/members/{userId}.
	reqPatch, _ := http.NewRequest(http.MethodPatch, base+"/api/members/"+userID, strings.NewReader(`{"displayName":"NewShareTitle"}`))
	reqPatch.Header.Set("Authorization", "Bearer wave2-desktop-tok")
	reqPatch.Header.Set("Content-Type", "application/json")
	patchResp, err := http.DefaultClient.Do(reqPatch)
	if err != nil {
		t.Fatalf("PATCH share: %v", err)
	}
	patchResp.Body.Close()
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH share failed: %d", patchResp.StatusCode)
	}

	// Next pull MUST miss stale render cache and emit the new DisplayName immediately!
	pull("NewShareTitle", "MISS")
}
