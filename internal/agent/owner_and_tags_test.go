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

func TestCleanupLegacyOwnerUserAndWorkerInboundTags(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("test-token", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	// 1a. CleanupLegacyOwnerUser deletes residual usr_owner when unused (no bindings, zero traffic).
	srv.mu.Lock()
	srv.state.Users["usr_owner"] = &protocol.UserSpec{
		ID:     "usr_owner",
		Email:  "owner@local",
		Enable: true,
	}
	_ = srv.saveStateLocked()
	srv.mu.Unlock()

	cleaned, demoted, err := srv.CleanupLegacyOwnerUser(context.Background(), func(string) bool { return false })
	if err != nil || !cleaned || demoted {
		t.Fatalf("expected unused usr_owner cleaned: cleaned=%v demoted=%v err=%v", cleaned, demoted, err)
	}
	if _, ok := srv.GetUserSnapshot("usr_owner"); ok {
		t.Fatalf("unused usr_owner should be deleted")
	}

	// 1b. CleanupLegacyOwnerUser demotes residual usr_owner to ordinary user when it has bindings or traffic.
	srv.mu.Lock()
	srv.state.Users["usr_owner"] = &protocol.UserSpec{
		ID:     "usr_owner",
		Email:  "owner@local",
		Enable: true,
		Up:     1024,
	}
	_ = srv.saveStateLocked()
	srv.mu.Unlock()

	cleaned, demoted, err = srv.CleanupLegacyOwnerUser(context.Background(), nil)
	if err != nil || cleaned || !demoted {
		t.Fatalf("expected used usr_owner demoted: cleaned=%v demoted=%v err=%v", cleaned, demoted, err)
	}
	demotedUser, ok := srv.GetUserSnapshot("usr_owner")
	if !ok || demotedUser.TelemetryKey != "owner@local" {
		t.Fatalf("expected demoted usr_owner retained with telemetryKey, got ok=%v user=%+v", ok, demotedUser)
	}

	mux := http.NewServeMux()
	srv.registerPanelHandlers(mux, nil)

	// 2. Ordinary users (including demoted legacy user) can be deleted normally via single DELETE and batch delete.
	delDemotedRec := httptest.NewRecorder()
	mux.ServeHTTP(delDemotedRec, httptest.NewRequest(http.MethodDelete, "/api/v1/users/usr_owner", nil))
	if delDemotedRec.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting demoted legacy user, got %d body=%s", delDemotedRec.Code, delDemotedRec.Body.String())
	}
	if _, ok := srv.GetUserSnapshot("usr_owner"); ok {
		t.Fatalf("demoted legacy user should have been deleted")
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

	// Batch delete deletes bob cleanly.
	batchBody, _ := json.Marshal(map[string]any{"action": "delete", "ids": []string{bobID}})
	batchRec := httptest.NewRecorder()
	mux.ServeHTTP(batchRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/batch", bytes.NewReader(batchBody)))
	if batchRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on batch delete, got %d %s", batchRec.Code, batchRec.Body.String())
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
