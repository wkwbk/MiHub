package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestWorkerGroupsAPIAndPersistence(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("test-token", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}

	srv.mu.Lock()
	srv.state.Workers["w-1"] = &protocol.WorkerInfo{ID: "w-1", Name: "Node-1", Region: "US", PublicHost: "1.1.1.1"}
	srv.state.Workers["w-2"] = &protocol.WorkerInfo{ID: "w-2", Name: "Node-2", Region: "JP", PublicHost: "2.2.2.2"}
	srv.state.Workers["w-3"] = &protocol.WorkerInfo{ID: "w-3", Name: "Node-3", Region: "HK", PublicHost: "3.3.3.3"}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	mux := http.NewServeMux()
	srv.registerPanelHandlers(mux, nil)

	// 1. PUT /api/v1/worker-groups creates/orders groups and assigns workers.
	putBody, _ := json.Marshal(map[string]any{
		"groups": []string{"  Relay ", "Exit", "Relay", ""},
		"assignments": map[string]string{
			"w-1": "Relay",
			"w-2": "Exit",
			"w-3": "NonExistent",
		},
	})
	putRec := httptest.NewRecorder()
	mux.ServeHTTP(putRec, httptest.NewRequest(http.MethodPut, "/api/v1/worker-groups", bytes.NewReader(putBody)))
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/worker-groups: %d %s", putRec.Code, putRec.Body.String())
	}
	var putResp struct {
		Success bool                  `json:"success"`
		Groups  []string              `json:"groups"`
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	if err := json.Unmarshal(putRec.Body.Bytes(), &putResp); err != nil {
		t.Fatalf("unmarshal PUT response: %v", err)
	}
	if !slices.Equal(putResp.Groups, []string{"Relay", "Exit"}) {
		t.Fatalf("expected groups [Relay Exit], got %v", putResp.Groups)
	}

	// 2. GET /api/v1/workers returns both workers and groups.
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/workers: %d %s", getRec.Code, getRec.Body.String())
	}
	var workersResp struct {
		Success bool                  `json:"success"`
		Groups  []string              `json:"groups"`
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &workersResp); err != nil {
		t.Fatalf("unmarshal GET /api/v1/workers: %v", err)
	}
	if !slices.Equal(workersResp.Groups, []string{"Relay", "Exit"}) {
		t.Fatalf("expected GET /api/v1/workers groups [Relay Exit], got %v", workersResp.Groups)
	}
	byID := make(map[string]protocol.WorkerInfo, len(workersResp.Workers))
	for _, wk := range workersResp.Workers {
		byID[wk.ID] = wk
	}
	if byID["w-1"].Group != "Relay" || byID["w-2"].Group != "Exit" || byID["w-3"].Group != "" {
		t.Fatalf("unexpected worker group assignments: %+v", byID)
	}

	// 3. PUT /api/v1/workers/{id} updates group and registers new group if missing.
	updBody := []byte(`{"group":"Backup"}`)
	updRec := httptest.NewRecorder()
	mux.ServeHTTP(updRec, httptest.NewRequest(http.MethodPut, "/api/v1/workers/w-3", bytes.NewReader(updBody)))
	if updRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/workers/w-3: %d %s", updRec.Code, updRec.Body.String())
	}

	// 4. Reorder and delete group clears removed group from workers.
	delGroupBody, _ := json.Marshal(map[string]any{
		"groups": []string{"Exit", "Backup"},
	})
	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, httptest.NewRequest(http.MethodPut, "/api/v1/worker-groups", bytes.NewReader(delGroupBody)))
	if delRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/worker-groups reorder/delete: %d %s", delRec.Code, delRec.Body.String())
	}

	_ = srv.Close()

	// 5. Reopen MasterServer and verify SQLite persistence.
	srv2, err := NewMasterServer("test-token", "", dir)
	if err != nil {
		t.Fatalf("reopen NewMasterServer: %v", err)
	}
	defer srv2.Close()

	groupsAfter := srv2.snapshotWorkerGroups()
	if !slices.Equal(groupsAfter, []string{"Exit", "Backup"}) {
		t.Fatalf("expected persisted groups [Exit Backup], got %v", groupsAfter)
	}
	srv2.mu.RLock()
	w1Group := srv2.state.Workers["w-1"].Group
	w2Group := srv2.state.Workers["w-2"].Group
	w3Group := srv2.state.Workers["w-3"].Group
	srv2.mu.RUnlock()
	if w1Group != "" || w2Group != "Exit" || w3Group != "Backup" {
		t.Fatalf("unexpected persisted worker groups: w1=%q w2=%q w3=%q", w1Group, w2Group, w3Group)
	}
}
