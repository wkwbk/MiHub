package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNotifierTelegramWebhookAndCooldown(t *testing.T) {
	var tgCount atomic.Int32
	var whCount atomic.Int32
	var gotSecret string

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tgCount.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer tgSrv.Close()

	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		whCount.Add(1)
		gotSecret = r.Header.Get("X-MiHub-Secret")
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	n := NewNotifier()
	n.telegramBaseURL = tgSrv.URL
	n.cooldown = time.Minute
	n.allowPrivateForTest = true

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.TelegramBotToken = "123:abc"
	cfg.TelegramChatID = "999"
	cfg.WebhookURL = whSrv.URL
	cfg.WebhookSecret = "sec-xyz"

	ctx := context.Background()
	if err := n.Send(ctx, &cfg, "off:wk-1", "worker_offline", "Worker Offline", "wk-1 disconnected"); err != nil {
		t.Fatalf("first Send failed: %v", err)
	}
	// Duplicate within cooldown should be suppressed
	if err := n.Send(ctx, &cfg, "off:wk-1", "worker_offline", "Worker Offline", "wk-1 disconnected"); err != nil {
		t.Fatalf("second Send failed: %v", err)
	}
	if tgCount.Load() != 1 || whCount.Load() != 1 || gotSecret != "sec-xyz" {
		t.Fatalf("unexpected delivery counts/secret: tg=%d wh=%d secret=%q", tgCount.Load(), whCount.Load(), gotSecret)
	}

	// SendTest bypasses cooldown
	if err := n.SendTest(ctx, &cfg); err != nil {
		t.Fatalf("SendTest failed: %v", err)
	}
	if tgCount.Load() != 2 || whCount.Load() != 2 {
		t.Fatalf("expected SendTest to deliver immediately: tg=%d wh=%d", tgCount.Load(), whCount.Load())
	}

	// Default Notifier (allowPrivateForTest=false) must reject private/loopback webhook targets.
	strictNotifier := NewNotifier()
	strictCfg := DefaultConfig()
	strictCfg.Enabled = true
	strictCfg.WebhookURL = whSrv.URL
	if err := strictNotifier.SendTest(ctx, &strictCfg); err == nil {
		t.Fatalf("expected private webhook URL to be blocked by SSRF guard")
	}
}
