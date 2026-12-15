package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestUserHydrateOnlineIPsKickAndAutoDisable(t *testing.T) {
	srv, err := NewMasterServer("wk-tk", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	now := time.Now()
	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID:         "wk-1",
		Name:       "Tokyo-1",
		PublicHost: "198.51.100.10",
		LastSeen:   now,
	}
	srv.state.Inbounds["ib-1"] = &protocol.InboundSpec{
		ID:       "ib-1",
		WorkerID: "wk-1",
		Tag:      "vless-443",
		Protocol: "vless",
		Port:     443,
		Enabled:  true,
	}
	srv.state.Users["usr-1"] = &protocol.UserSpec{
		ID:           "usr-1",
		Email:        "alice@example.com",
		Enable:       true,
		MaxOnlineIPs: 1,
		MaxIPAction:  "disable",
		CreatedAt:    now.UTC().Format(time.RFC3339),
	}
	srv.workerOnlineUserIPs["wk-1"] = map[string][]string{
		"alice@example.com": {"203.0.113.2", "198.51.100.1"},
	}
	srv.mu.Unlock()
	testBindUsersToAllInbounds(t, srv, "usr-1")
	testSetWorkerOnline(t, srv, "wk-1", true)
	srv.mu.Lock()
	hydrated := srv.hydrateUserLocked(srv.state.Users["usr-1"], now)
	srv.mu.Unlock()

	if !hydrated.Online || len(hydrated.OnlineIPs) != 2 || hydrated.OnlineIPs[0] != "198.51.100.1" {
		t.Fatalf("expected hydrated Online=true and sorted OnlineIPs, got %+v", hydrated)
	}

	// Kick without disable clears online IPs and queues kick_user command.
	recKick := httptest.NewRecorder()
	srv.handleUserSubroutes(recKick, httptest.NewRequest(http.MethodPost, "/api/v1/users/usr-1/kick", bytes.NewReader([]byte(`{}`))))
	if recKick.Code != http.StatusOK {
		t.Fatalf("kick status=%d body=%s", recKick.Code, recKick.Body.String())
	}
	var kickResp struct {
		Success       bool              `json:"success"`
		User          protocol.UserSpec `json:"user"`
		KickedWorkers int               `json:"kickedWorkers"`
	}
	if err := json.Unmarshal(recKick.Body.Bytes(), &kickResp); err != nil || !kickResp.Success || kickResp.KickedWorkers != 1 {
		t.Fatalf("unexpected kick response: %s", recKick.Body.String())
	}
	if kickResp.User.Online || len(kickResp.User.OnlineIPs) != 0 || !kickResp.User.Enable {
		t.Fatalf("expected online IPs cleared and user still enabled, got %+v", kickResp.User)
	}

	srv.mu.Lock()
	cmds, _ := srv.drainWorkerCommandsLocked("wk-1")
	if len(cmds) != 1 || cmds[0].Action != "kick_user" || cmds[0].Payload != "alice@example.com" {
		srv.mu.Unlock()
		t.Fatalf("expected kick_user command, got %+v", cmds)
	}

	// Simulate two consecutive over-limit heartbeats -> MaxIPAction="disable" disables user & queues kick_user.
	srv.workerOnlineUserIPs["wk-1"] = map[string][]string{
		"alice@example.com": {"198.51.100.1", "203.0.113.2"},
	}
	hbReq := &protocol.WorkerHeartbeatRequest{
		ID: "wk-1",
		OnlineUserIPs: map[string][]string{
			"alice@example.com": {"198.51.100.1", "203.0.113.2"},
		},
	}
	var alerts []heartbeatPendingAlert
	bumped := make(map[string]struct{})
	srv.evaluateWorkerOnlineIPLimitsLocked(hbReq, now, bumped, &alerts)
	if len(alerts) != 0 || !srv.state.Users["usr-1"].Enable {
		srv.mu.Unlock()
		t.Fatalf("expected strike 1 to only record strike without disabling yet")
	}
	srv.evaluateWorkerOnlineIPLimitsLocked(hbReq, now.Add(5*time.Second), bumped, &alerts)
	disabledAfterStrike2 := !srv.state.Users["usr-1"].Enable
	_, workerBumped := bumped["wk-1"]
	cmds2, _ := srv.drainWorkerCommandsLocked("wk-1")
	srv.mu.Unlock()

	if !disabledAfterStrike2 || !workerBumped || len(alerts) != 1 || !strings.Contains(alerts[0].body, "自动停用") {
		t.Fatalf("expected strike 2 to auto-disable, bump worker, and emit alert; disabled=%v bumped=%v alerts=%+v", disabledAfterStrike2, workerBumped, alerts)
	}
	if len(cmds2) != 1 || cmds2[0].Action != "kick_user" {
		t.Fatalf("expected kick_user command after auto-disable, got %+v", cmds2)
	}
}
