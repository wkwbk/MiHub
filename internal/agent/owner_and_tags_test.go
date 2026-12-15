package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestOwnerIdentityProtectionAndWorkerInboundTags(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("test-token", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	// 1. EnsureOwnerUser creates usr_owner idempotently.
	owner1, created1, err := srv.EnsureOwnerUser(context.Background())
	if err != nil || !created1 || !owner1.IsSystemOwner() || owner1.ID != protocol.OwnerUserID {
		t.Fatalf("first EnsureOwnerUser failed: owner=%+v created=%v err=%v", owner1, created1, err)
	}
	if owner1.TelemetryKey != protocol.OwnerUserID || owner1.AuthMode != protocol.UserAuthModeProfile {
		t.Fatalf("unexpected owner attributes: %+v", owner1)
	}
	owner2, created2, err := srv.EnsureOwnerUser(context.Background())
	if err != nil || created2 || owner2.UUID != owner1.UUID {
		t.Fatalf("second EnsureOwnerUser should be idempotent: owner=%+v created=%v err=%v", owner2, created2, err)
	}

	mux := http.NewServeMux()
	srv.registerPanelHandlers(mux, nil)

	// 2. Hard-forbid deleting usr_owner (single DELETE and batch delete).
	delOwnerRec := httptest.NewRecorder()
	mux.ServeHTTP(delOwnerRec, httptest.NewRequest(http.MethodDelete, "/api/v1/users/"+protocol.OwnerUserID, nil))
	if delOwnerRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting usr_owner, got %d body=%s", delOwnerRec.Code, delOwnerRec.Body.String())
	}

	batchOnlyOwnerBody, _ := json.Marshal(map[string]any{"action": "delete", "ids": []string{protocol.OwnerUserID}})
	batchOnlyOwnerRec := httptest.NewRecorder()
	mux.ServeHTTP(batchOnlyOwnerRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/batch", bytes.NewReader(batchOnlyOwnerBody)))
	if batchOnlyOwnerRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 batch-deleting only usr_owner, got %d body=%s", batchOnlyOwnerRec.Code, batchOnlyOwnerRec.Body.String())
	}

	// 3. Create normal user -> immutable TelemetryKey equals ID; renaming Email preserves TelemetryKey.
	createUserBody, _ := json.Marshal(map[string]any{"email": "bob@example.com", "enable": true})
	createUserRec := httptest.NewRecorder()
	mux.ServeHTTP(createUserRec, httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(createUserBody)))
	if createUserRec.Code != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", createUserRec.Code, createUserRec.Body.String())
	}
	var createUserResp struct {
		User protocol.UserSpec `json:"user"`
	}
	_ = json.Unmarshal(createUserRec.Body.Bytes(), &createUserResp)
	bobID := createUserResp.User.ID
	if createUserResp.User.TelemetryKey != bobID {
		t.Fatalf("expected new user TelemetryKey=%q, got %q", bobID, createUserResp.User.TelemetryKey)
	}

	renameBody, _ := json.Marshal(map[string]any{"email": "bob-renamed@example.com"})
	renameRec := httptest.NewRecorder()
	mux.ServeHTTP(renameRec, httptest.NewRequest(http.MethodPut, "/api/v1/users/"+bobID, bytes.NewReader(renameBody)))
	if renameRec.Code != http.StatusOK {
		t.Fatalf("rename user failed: %d %s", renameRec.Code, renameRec.Body.String())
	}
	var renameResp struct {
		User protocol.UserSpec `json:"user"`
	}
	_ = json.Unmarshal(renameRec.Body.Bytes(), &renameResp)
	if renameResp.User.TelemetryKey != bobID {
		t.Fatalf("expected TelemetryKey preserved across email rename, got %q want %q", renameResp.User.TelemetryKey, bobID)
	}

	// Mixed batch delete deletes bob while protecting usr_owner.
	batchMixedBody, _ := json.Marshal(map[string]any{"action": "delete", "ids": []string{protocol.OwnerUserID, bobID}})
	batchMixedRec := httptest.NewRecorder()
	mux.ServeHTTP(batchMixedRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/batch", bytes.NewReader(batchMixedBody)))
	if batchMixedRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on mixed batch delete, got %d %s", batchMixedRec.Code, batchMixedRec.Body.String())
	}
	if _, ok := srv.GetUserSnapshot(protocol.OwnerUserID); !ok {
		t.Fatalf("usr_owner must survive mixed batch delete")
	}
	if _, ok := srv.GetUserSnapshot(bobID); ok {
		t.Fatalf("normal user bob should have been deleted")
	}

	// 4. Worker & Inbound Tags persistence.
	srv.mu.Lock()
	srv.state.Workers["w-tag"] = &protocol.WorkerInfo{ID: "w-tag", Name: "Tokyo", Region: "JP", PublicHost: "jp.example.com"}
	_ = srv.saveStateLocked()
	srv.mu.Unlock()

	updWorkerBody, _ := json.Marshal(map[string]any{"tags": []string{" JP ", "jp", "家宽"}})
	updWorkerRec := httptest.NewRecorder()
	mux.ServeHTTP(updWorkerRec, httptest.NewRequest(http.MethodPut, "/api/v1/workers/w-tag", bytes.NewReader(updWorkerBody)))
	if updWorkerRec.Code != http.StatusOK {
		t.Fatalf("update worker tags failed: %d %s", updWorkerRec.Code, updWorkerRec.Body.String())
	}
	var wkResp struct {
		Worker protocol.WorkerInfo `json:"worker"`
	}
	_ = json.Unmarshal(updWorkerRec.Body.Bytes(), &wkResp)
	if !slices.Equal(wkResp.Worker.Tags, []string{"JP", "家宽"}) {
		t.Fatalf("expected normalized worker tags [JP 家宽], got %+v", wkResp.Worker.Tags)
	}

	createIbBody, _ := json.Marshal(map[string]any{
		"workerId": "w-tag",
		"core":     "xray",
		"protocol": "vless",
		"remark":   "JP VLESS",
		"port":     24443,
		"tags":     []string{"主力", " 主力 ", "低延迟"},
		"streamSettings": map[string]any{
			"network":  "tcp",
			"security": "none",
		},
	})
	createIbRec := httptest.NewRecorder()
	mux.ServeHTTP(createIbRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(createIbBody)))
	if createIbRec.Code != http.StatusCreated {
		t.Fatalf("create inbound with tags failed: %d %s", createIbRec.Code, createIbRec.Body.String())
	}
	var ibResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(createIbRec.Body.Bytes(), &ibResp)
	if !slices.Equal(ibResp.Inbound.Tags, []string{"主力", "低延迟"}) {
		t.Fatalf("expected normalized inbound tags [主力 低延迟], got %+v", ibResp.Inbound.Tags)
	}
}
