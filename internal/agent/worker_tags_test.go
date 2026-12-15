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

func TestWorkerTagsAPIAndPersistence(t *testing.T) {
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

	// 1. PUT /api/v1/worker-tags creates/orders tags and assigns multi-tag arrays to workers.
	putBody, _ := json.Marshal(map[string]any{
		"tags": []string{"  Relay ", "Exit", "relay", "__untagged__", ""},
		"assignments": map[string][]string{
			"w-1": {"Relay", "Exit"},
			"w-2": {"exit"},
			"w-3": {"NonExistent"},
		},
	})
	putRec := httptest.NewRecorder()
	mux.ServeHTTP(putRec, httptest.NewRequest(http.MethodPut, "/api/v1/worker-tags", bytes.NewReader(putBody)))
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/worker-tags: %d %s", putRec.Code, putRec.Body.String())
	}
	var putResp struct {
		Success bool                  `json:"success"`
		Tags    []string              `json:"tags"`
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	if err := json.Unmarshal(putRec.Body.Bytes(), &putResp); err != nil {
		t.Fatalf("unmarshal PUT response: %v", err)
	}
	if !slices.Equal(putResp.Tags, []string{"Relay", "Exit"}) {
		t.Fatalf("expected tags [Relay Exit], got %v", putResp.Tags)
	}

	// 2. GET /api/v1/workers returns both workers and tags catalog.
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/workers: %d %s", getRec.Code, getRec.Body.String())
	}
	var workersResp struct {
		Success bool                  `json:"success"`
		Tags    []string              `json:"tags"`
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &workersResp); err != nil {
		t.Fatalf("unmarshal GET /api/v1/workers: %v", err)
	}
	if !slices.Equal(workersResp.Tags, []string{"Relay", "Exit"}) {
		t.Fatalf("expected GET /api/v1/workers tags [Relay Exit], got %v", workersResp.Tags)
	}
	byID := make(map[string]protocol.WorkerInfo, len(workersResp.Workers))
	for _, wk := range workersResp.Workers {
		byID[wk.ID] = wk
	}
	if !slices.Equal(byID["w-1"].Tags, []string{"Relay", "Exit"}) ||
		!slices.Equal(byID["w-2"].Tags, []string{"Exit"}) ||
		len(byID["w-3"].Tags) != 0 {
		t.Fatalf("unexpected worker tag assignments: %+v", byID)
	}

	// 3. PUT /api/v1/workers/{id} updates tags and registers new tags if missing.
	updBody := []byte(`{"tags":["Backup","Exit"]}`)
	updRec := httptest.NewRecorder()
	mux.ServeHTTP(updRec, httptest.NewRequest(http.MethodPut, "/api/v1/workers/w-3", bytes.NewReader(updBody)))
	if updRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/workers/w-3: %d %s", updRec.Code, updRec.Body.String())
	}

	// 4. Reorder and delete tag prunes removed tag from workers while preserving remaining tags.
	delTagBody, _ := json.Marshal(map[string]any{
		"tags": []string{"Exit", "Backup"},
	})
	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, httptest.NewRequest(http.MethodPut, "/api/v1/worker-tags", bytes.NewReader(delTagBody)))
	if delRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/worker-tags reorder/delete: %d %s", delRec.Code, delRec.Body.String())
	}

	_ = srv.Close()

	// 5. Reopen MasterServer and verify SQLite persistence.
	srv2, err := NewMasterServer("test-token", "", dir)
	if err != nil {
		t.Fatalf("reopen NewMasterServer: %v", err)
	}
	defer srv2.Close()

	tagsAfter := srv2.snapshotWorkerTags()
	if !slices.Equal(tagsAfter, []string{"Exit", "Backup"}) {
		t.Fatalf("expected persisted tags [Exit Backup], got %v", tagsAfter)
	}
	srv2.mu.RLock()
	w1Tags := slices.Clone(srv2.state.Workers["w-1"].Tags)
	w2Tags := slices.Clone(srv2.state.Workers["w-2"].Tags)
	w3Tags := slices.Clone(srv2.state.Workers["w-3"].Tags)
	srv2.mu.RUnlock()
	if !slices.Equal(w1Tags, []string{"Exit"}) ||
		!slices.Equal(w2Tags, []string{"Exit"}) ||
		!slices.Equal(w3Tags, []string{"Backup", "Exit"}) {
		t.Fatalf("unexpected persisted worker tags: w1=%v w2=%v w3=%v", w1Tags, w2Tags, w3Tags)
	}
}
