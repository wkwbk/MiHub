package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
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
	n.SetTelegramBaseURL(tgSrv.URL)
	n.cooldown = time.Minute
	n.SetOutboundPolicy(netutil.OutboundPolicy{AllowPrivate: true})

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

	// Empty eventKey in Send bypasses cooldown
	if err := n.Send(ctx, &cfg, "", "test", "MiHub Agent 测试通知", "bypass cooldown"); err != nil {
		t.Fatalf("Send bypass-cooldown failed: %v", err)
	}
	if tgCount.Load() != 2 || whCount.Load() != 2 {
		t.Fatalf("expected Send with empty eventKey to deliver immediately: tg=%d wh=%d", tgCount.Load(), whCount.Load())
	}

	// CanSend reflects cooldown window without mutating state.
	if !n.CanSend(&cfg, "quota:u-check", "quota_warning") {
		t.Fatal("expected CanSend=true before first Send")
	}
	if err := n.Send(ctx, &cfg, "quota:u-check", "quota_warning", "Quota", "90%"); err != nil {
		t.Fatalf("Send quota_warning failed: %v", err)
	}
	if n.CanSend(&cfg, "quota:u-check", "quota_warning") {
		t.Fatal("expected CanSend=false inside cooldown after Send")
	}

	// Default Notifier (allowPrivateForTest=false) must reject private/loopback webhook targets.
	strictNotifier := NewNotifier()
	strictCfg := DefaultConfig()
	strictCfg.Enabled = true
	strictCfg.WebhookURL = whSrv.URL
	if err := strictNotifier.Send(ctx, &strictCfg, "", "test", "MiHub Agent 测试通知", "ssrf check"); err == nil {
		t.Fatalf("expected private webhook URL to be blocked by SSRF guard")
	}
}
