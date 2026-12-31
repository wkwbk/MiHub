package telegram_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/telegram"
)

type fakeAgentOps struct {
	mu           sync.Mutex
	workers      []telegram.WorkerSummary
	certs        []telegram.CertSummary
	restartCalls []string
}

func (f *fakeAgentOps) ListWorkerSummaries() []telegram.WorkerSummary {
	return f.workers
}

func (f *fakeAgentOps) ListCertSummaries() []telegram.CertSummary {
	return f.certs
}

func (f *fakeAgentOps) DispatchRestartCommand(workerQuery, core string) (string, string, error) {
	f.mu.Lock()
	f.restartCalls = append(f.restartCalls, workerQuery+":"+core)
	f.mu.Unlock()
	action := "restart_xray"
	if core == "singbox" || core == "sing-box" {
		action = "restart_singbox"
	}
	return "JP-Edge-01", action, nil
}

func TestTelegramOpsCommandsAndLongPolling(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tg.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"useSharedBot":   false,
			"botToken":       "999999:test-token",
			"pollingMode":    true,
			"allowedUserIds": []string{"10001"},
		},
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}

	var (
		mu       sync.Mutex
		sentMsgs []string
		pollStep int
	)
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		method := parts[len(parts)-1]
		w.Header().Set("Content-Type", "application/json")
		switch method {
		case "getUpdates":
			mu.Lock()
			pollStep++
			step := pollStep
			mu.Unlock()
			if step == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true,
					"result": []any{
						map[string]any{
							"update_id": 100,
							"message": map[string]any{
								"from": map[string]any{"id": 10001},
								"chat": map[string]any{"id": 10001},
								"text": "/workers",
							},
						},
						map[string]any{
							"update_id": 101,
							"message": map[string]any{
								"from": map[string]any{"id": 10001},
								"chat": map[string]any{"id": 10001},
								"text": "/certs",
							},
						},
						map[string]any{
							"update_id": 102,
							"message": map[string]any{
								"from": map[string]any{"id": 10001},
								"chat": map[string]any{"id": 10001},
								"text": "/restart jp singbox",
							},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{}})
		case "sendMessage":
			mu.Lock()
			sentMsgs = append(sentMsgs, payload["text"].(string))
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	defer mockTG.Close()

	agentOps := &fakeAgentOps{
		workers: []telegram.WorkerSummary{
			{ID: "wk-jp", Name: "JP-Edge-01", Region: "JP", Online: true, Cores: map[string]telegram.CoreStatus{
				"xray":     {Installed: true, Running: true},
				"sing-box": {Installed: true, Running: true},
			}},
			{ID: "wk-us", Name: "US-Edge-02", Region: "US", Online: false, LastError: "dial timeout"},
		},
		certs: []telegram.CertSummary{
			{Domain: "*.edge.example.com", Source: "master", DaysLeft: 5},
			{Domain: "node.example.com", Source: "worker", WorkerName: "JP-Edge-01", DaysLeft: 60},
		},
	}

	svc := telegram.NewService(telegram.Deps{
		Settings:    settings,
		Data:        data,
		Cache:       cache,
		Agent:       agentOps,
		TestBaseURL: mockTG.URL,
	})

	nextOffset, err := svc.PollOnce(ctx, 0, 0)
	if err != nil {
		t.Fatalf("PollOnce failed: %v", err)
	}
	if nextOffset != 103 {
		t.Fatalf("expected nextOffset=103, got %d", nextOffset)
	}

	mu.Lock()
	joined := strings.Join(sentMsgs, "\n---\n")
	mu.Unlock()
	if !strings.Contains(joined, "JP-Edge-01") || !strings.Contains(joined, "在线 1 / 总计 2") {
		t.Fatalf("expected /workers output in sent messages, got:\n%s", joined)
	}
	if !strings.Contains(joined, "*.edge.example.com") || !strings.Contains(joined, "5 天") {
		t.Fatalf("expected /certs output in sent messages, got:\n%s", joined)
	}
	if !strings.Contains(joined, "restart_singbox") {
		t.Fatalf("expected /restart confirmation in sent messages, got:\n%s", joined)
	}
	if len(agentOps.restartCalls) != 1 || agentOps.restartCalls[0] != "jp:singbox" {
		t.Fatalf("expected DispatchRestartCommand called with jp:singbox, got %+v", agentOps.restartCalls)
	}
}

func TestTelegramProfilesDualModeBadgesAndPureNodes(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tg-dual.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"profileToken": "sub",
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"useSharedBot":   false,
			"botToken":       "999999:test-token",
			"pollingMode":    true,
			"allowedUserIds": []string{"10001"},
		},
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}
	if err := data.PutManualNode(ctx, map[string]any{
		"id":      "mn-1",
		"name":    "Pure Manual HK",
		"url":     "vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#PureHK",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutManualNode: %v", err)
	}
	if err := data.PutProfile(ctx, map[string]any{
		"id":      "prof-1",
		"name":    "Family DualMode",
		"enabled": true,
		"selfHostedSource": map[string]any{
			"enabled": true,
			"mode":    "all",
		},
	}); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}
	if _, err := database.Writer.ExecContext(ctx,
		`INSERT INTO agent_users (id, kind, enabled, email, data, updated_at) VALUES (?, 'standard', 1, ?, ?, '2026-01-01T00:00:00Z')`,
		"usr-alice", "Alice", `{"id":"usr-alice","email":"Alice","kind":"standard","enable":true,"uuid":"11111111-2222-3333-4444-555555555555","password":"pw-alice"}`,
	); err != nil {
		t.Fatalf("insert agent_user: %v", err)
	}
	if _, err := data.UpsertUserSubscription(ctx, repo.UserSubscription{
		UserID:         "usr-alice",
		PlanID:         "prof-1",
		Token:          "tok-alice",
		NotifyOnAccess: true,
		PortalMode:     "inherit",
	}); err != nil {
		t.Fatalf("UpsertUserSubscription: %v", err)
	}

	var (
		mu       sync.Mutex
		sentMsgs []string
		pollStep int
	)
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		method := parts[len(parts)-1]
		w.Header().Set("Content-Type", "application/json")
		switch method {
		case "getUpdates":
			mu.Lock()
			pollStep++
			step := pollStep
			mu.Unlock()
			if step == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true,
					"result": []any{
						map[string]any{
							"update_id": 200,
							"message": map[string]any{
								"from": map[string]any{"id": 10001},
								"chat": map[string]any{"id": 10001},
								"text": "/profiles",
							},
						},
						map[string]any{
							"update_id": 201,
							"message": map[string]any{
								"from": map[string]any{"id": 10001},
								"chat": map[string]any{"id": 10001},
								"text": "/nodes",
							},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{}})
		case "sendMessage":
			mu.Lock()
			sentMsgs = append(sentMsgs, payload["text"].(string))
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	defer mockTG.Close()

	svc := telegram.NewService(telegram.Deps{
		Settings:    settings,
		Data:        data,
		Cache:       cache,
		PublicURL:   "https://mihub.example.com",
		TestBaseURL: mockTG.URL,
	})
	if _, err := svc.PollOnce(ctx, 0, 0); err != nil {
		t.Fatalf("PollOnce failed: %v", err)
	}

	mu.Lock()
	joined := strings.Join(sentMsgs, "\n---\n")
	mu.Unlock()
	if !strings.Contains(joined, "Family DualMode") || !strings.Contains(joined, "🖥️ 自建源") || !strings.Contains(joined, "👤 1 用户") {
		t.Fatalf("expected /profiles output to include badges, got:\n%s", joined)
	}
	if !strings.Contains(joined, "Pure Manual HK") {
		t.Fatalf("expected /nodes output to include pure manual node, got:\n%s", joined)
	}
}

func TestTelegramAtomicBindPreservesConcurrentSettings(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tg-bind.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"subName": "InitialHub",
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"botToken":       "999999:test-token",
			"webhookSecret":  "test-secret",
			"allowedUserIds": []string{"10001"},
		},
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}
	if err := data.PutProfile(ctx, map[string]any{
		"id":      "prof-bind-1",
		"name":    "BindTarget",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutProfile: %v", err)
	}

	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer mockTG.Close()

	// Simulate an admin changing an unrelated key in SettingsKeyMain right before /bind runs.
	if err := settings.UpdateMapAtomic(ctx, repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
		cur["subName"] = "UpdatedByAdmin"
		return true, nil
	}); err != nil {
		t.Fatalf("UpdateMapAtomic: %v", err)
	}

	svc := telegram.NewService(telegram.Deps{
		Settings:    settings,
		Data:        data,
		Cache:       cache,
		TestBaseURL: mockTG.URL,
	})
	body, _ := json.Marshal(map[string]any{
		"message": map[string]any{
			"from": map[string]any{"id": 10001},
			"chat": map[string]any{"id": 10001},
			"text": "/bind BindTarget",
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/telegram/webhook", strings.NewReader(string(body)))
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "test-secret")
	rec := httptest.NewRecorder()
	svc.HandleTelegramWebhook(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("HandleTelegramWebhook status=%d body=%s", rec.Code, rec.Body.String())
	}
	if err := svc.WaitWebhookTasks(ctx); err != nil {
		t.Fatalf("WaitWebhookTasks: %v", err)
	}

	latest, _, err := settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		t.Fatalf("GetMap: %v", err)
	}
	if latest["subName"] != "UpdatedByAdmin" {
		t.Fatalf("concurrent subName edit was clobbered: got %v", latest["subName"])
	}
	tgCfg, _ := latest["telegramPushConfig"].(map[string]any)
	bound, _ := tgCfg["boundProfiles"].(map[string]any)
	if bound["10001"] != "prof-bind-1" {
		t.Fatalf("expected user 10001 bound to prof-bind-1, got %v", bound)
	}
}

func TestHandleTelegramWebhookAsyncAndDeduplication(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tg-webhook-async.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	settings := repo.NewSettingsRepo(database)
	data := repo.NewDataRepo(database)
	cache := repo.NewCacheRepo(database)

	var tgSendCalls atomic.Int32
	releaseMock := make(chan struct{})
	mockEntered := make(chan struct{}, 4)
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tgSendCalls.Add(1)
		select {
		case mockEntered <- struct{}{}:
		default:
		}
		<-releaseMock
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer mockTG.Close()

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"useSharedBot":   false,
			"botToken":       "123:ASYNC",
			"webhookSecret":  "async-secret",
			"allowedUserIds": []string{"10001"},
		},
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}

	svc := telegram.NewService(telegram.Deps{
		Settings:    settings,
		Data:        data,
		Cache:       cache,
		TestBaseURL: mockTG.URL,
	})

	sendUpdate := func(updateID int64) time.Duration {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"update_id": updateID,
			"message": map[string]any{
				"from": map[string]any{"id": 10001},
				"chat": map[string]any{"id": 10001},
				"text": "/ping",
			},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/telegram/webhook", strings.NewReader(string(payload)))
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "async-secret")
		rec := httptest.NewRecorder()
		start := time.Now()
		svc.HandleTelegramWebhook(rec, req)
		elapsed := time.Since(start)
		if rec.Code != http.StatusOK {
			t.Fatalf("unexpected status %d", rec.Code)
		}
		return elapsed
	}

	// 1. Webhook returns 200 immediately before slow mockTG finishes.
	elapsed := sendUpdate(9001)
	if elapsed > 200*time.Millisecond {
		t.Fatalf("expected HandleTelegramWebhook to return immediately, took %v", elapsed)
	}

	// Wait until background worker enters mockTG.
	select {
	case <-mockEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async webhook worker")
	}

	// 2. Duplicate update_id 9001 must be ignored.
	_ = sendUpdate(9001)
	close(releaseMock)

	waitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := svc.WaitWebhookTasks(waitCtx); err != nil {
		t.Fatalf("WaitWebhookTasks: %v", err)
	}
	if got := tgSendCalls.Load(); got != 1 {
		t.Fatalf("expected duplicate update_id 9001 to be processed once, got %d calls", got)
	}
}

func TestHandleTelegramSetupPollingChecksDeleteWebhookFailure(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tg-setup.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)

	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		method := parts[len(parts)-1]
		w.Header().Set("Content-Type", "application/json")
		if method == "deleteWebhook" {
			_, _ = w.Write([]byte(`{"ok":false,"description":"deleteWebhook denied"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer mockTG.Close()

	svc := telegram.NewService(telegram.Deps{
		Settings:    settings,
		Data:        data,
		Cache:       cache,
		TestBaseURL: mockTG.URL,
	})

	req := httptest.NewRequest(http.MethodPost, "/api/telegram/setup", strings.NewReader(`{"botToken":"123:SETUP","pollingMode":true}`))
	rec := httptest.NewRecorder()
	svc.HandleTelegramSetup(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 Bad Gateway when deleteWebhook fails, got %d", rec.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if ok, _ := resp["success"].(bool); ok {
		t.Fatalf("expected success=false when deleteWebhook fails, got %+v", resp)
	}
	errMsg, _ := resp["error"].(string)
	if !strings.Contains(errMsg, "deleteWebhook") || !strings.Contains(errMsg, "deleteWebhook denied") {
		t.Fatalf("expected deleteWebhook error surfaced in response, got %+v", resp)
	}
}

func TestTelegramRateLimitExpensiveCommandsAndPollingOffsetPersistence(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "tg-rate-offset.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"telegramPushConfig": map[string]any{
			"enabled":        true,
			"useSharedBot":   false,
			"botToken":       "777:POLL",
			"webhookSecret":  "rate-secret",
			"pollingMode":    true,
			"allowedUserIds": []string{"10001"},
			"rateLimit": map[string]any{
				"maxPerMinute": 1,
				"maxPerDay":    10,
			},
		},
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}

	var (
		mu          sync.Mutex
		sentTexts   []string
		pollOffsets []int64
		pollStep    int
		secondPoll  = make(chan struct{})
	)
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		method := parts[len(parts)-1]
		w.Header().Set("Content-Type", "application/json")
		switch method {
		case "getUpdates":
			mu.Lock()
			if v, ok := repo.ToInt64(payload["offset"]); ok {
				pollOffsets = append(pollOffsets, v)
			}
			pollStep++
			step := pollStep
			mu.Unlock()
			switch step {
			case 1:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true,
					"result": []any{
						map[string]any{
							"update_id": 500,
							"message": map[string]any{
								"from": map[string]any{"id": 10001},
								"chat": map[string]any{"id": 10001},
								"text": "/workers",
							},
						},
						map[string]any{
							"update_id": 501,
							"message": map[string]any{
								"from": map[string]any{"id": 10001},
								"chat": map[string]any{"id": 10001},
								"text": "/workers",
							},
						},
					},
				})
			default:
				select {
				case <-secondPoll:
				default:
					close(secondPoll)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{}})
			}
		case "sendMessage":
			mu.Lock()
			if txt, ok := payload["text"].(string); ok {
				sentTexts = append(sentTexts, txt)
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	defer mockTG.Close()

	svc1 := telegram.NewService(telegram.Deps{
		Settings:    settings,
		Data:        data,
		Cache:       cache,
		Agent:       &fakeAgentOps{},
		TestBaseURL: mockTG.URL,
	})
	pollCtx1, cancel1 := context.WithCancel(ctx)
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		svc1.StartPolling(pollCtx1)
	}()
	select {
	case <-secondPoll:
	case <-time.After(3 * time.Second):
		cancel1()
		t.Fatal("timed out waiting for polling cycle")
	}
	cancel1()
	<-done1

	// Second service simulates process restart and must resume at offset 502.
	restarted := make(chan struct{})
	pollCtx2, cancel2 := context.WithCancel(ctx)
	go func() {
		defer close(restarted)
		// Wait briefly for first getUpdates call from restarted service, then cancel.
		for range 40 {
			mu.Lock()
			hasThree := len(pollOffsets) >= 3
			mu.Unlock()
			if hasThree {
				cancel2()
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		cancel2()
	}()
	svc2 := telegram.NewService(telegram.Deps{
		Settings:    settings,
		Data:        data,
		Cache:       cache,
		Agent:       &fakeAgentOps{},
		TestBaseURL: mockTG.URL,
	})
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		svc2.StartPolling(pollCtx2)
	}()
	<-restarted
	<-done2

	mu.Lock()
	defer mu.Unlock()
	if len(sentTexts) < 2 || !strings.Contains(sentTexts[1], "⏳") {
		t.Fatalf("expected second /workers command to hit rate limit with ⏳ reply, got %+v", sentTexts)
	}
	if len(pollOffsets) < 3 || pollOffsets[0] != 0 || pollOffsets[1] != 502 || pollOffsets[2] != 502 {
		t.Fatalf("expected persisted polling offset 502 after restart, got %+v", pollOffsets)
	}
}
