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

func TestUserTelemetryKeyImmutabilityAndWorkerInboundTags(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("test-token", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	mux := http.NewServeMux()
	srv.registerPanelHandlers(mux, nil)

	// 1. Create normal user -> immutable TelemetryKey equals ID; renaming Email preserves TelemetryKey.
	en := true
	createdBob, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{Email: "bob@example.com", Enable: &en})
	if err != nil {
		t.Fatalf("CreateMemberUser failed: %v", err)
	}
	bobID := createdBob.ID
	if createdBob.TelemetryKey != bobID {
		t.Fatalf("expected new user TelemetryKey=%q, got %q", bobID, createdBob.TelemetryKey)
	}

	renamedBob, found, err := srv.UpdateMemberUser(context.Background(), bobID, protocol.UpsertUserRequest{Email: "bob-renamed@example.com"})
	if err != nil || !found {
		t.Fatalf("UpdateMemberUser failed (found=%v): %v", found, err)
	}
	if renamedBob.TelemetryKey != bobID {
		t.Fatalf("expected TelemetryKey preserved across email rename, got %q want %q", renamedBob.TelemetryKey, bobID)
	}

	if deleted, err := srv.DeleteMemberUser(context.Background(), bobID); err != nil || !deleted {
		t.Fatalf("DeleteMemberUser failed (deleted=%v): %v", deleted, err)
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
