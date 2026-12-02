package agent

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/notify"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func (s *MasterServer) ensureNotifyConfigLocked() *notify.Config {
	if s.state.Notify == nil {
		def := notify.DefaultConfig()
		s.state.Notify = &def
	}
	return s.state.Notify
}

func redactedNotifyView(cfg *notify.Config) map[string]any {
	if cfg == nil {
		def := notify.DefaultConfig()
		cfg = &def
	}
	return map[string]any{
		"enabled":          cfg.Enabled,
		"hasTelegramToken": strings.TrimSpace(cfg.TelegramBotToken) != "",
		"telegramChatId":   cfg.TelegramChatID,
		"webhookUrl":       cfg.WebhookURL,
		"hasWebhookSecret": strings.TrimSpace(cfg.WebhookSecret) != "",
		"events":           cfg.Events,
	}
}

func (s *MasterServer) handleNotifyConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		cfg := s.state.Notify
		view := redactedNotifyView(cfg)
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "config": view})

	case http.MethodPost:
		var req struct {
			Enabled            *bool              `json:"enabled"`
			TelegramBotToken   *string            `json:"telegramBotToken"`
			TelegramChatID     *string            `json:"telegramChatId"`
			WebhookURL         *string            `json:"webhookUrl"`
			WebhookSecret      *string            `json:"webhookSecret"`
			ClearTelegramToken bool               `json:"clearTelegramToken"`
			ClearWebhookSecret bool               `json:"clearWebhookSecret"`
			Events             *notify.EventFlags `json:"events"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}

		s.mu.Lock()
		cfg := s.ensureNotifyConfigLocked()
		if req.Enabled != nil {
			cfg.Enabled = *req.Enabled
		}
		if req.ClearTelegramToken {
			cfg.TelegramBotToken = ""
		} else if req.TelegramBotToken != nil && strings.TrimSpace(*req.TelegramBotToken) != "" {
			cfg.TelegramBotToken = strings.TrimSpace(*req.TelegramBotToken)
		}
		if req.TelegramChatID != nil {
			cfg.TelegramChatID = strings.TrimSpace(*req.TelegramChatID)
		}
		if req.WebhookURL != nil {
			cfg.WebhookURL = strings.TrimSpace(*req.WebhookURL)
		}
		if req.ClearWebhookSecret {
			cfg.WebhookSecret = ""
		} else if req.WebhookSecret != nil && strings.TrimSpace(*req.WebhookSecret) != "" {
			cfg.WebhookSecret = strings.TrimSpace(*req.WebhookSecret)
		}
		if req.Events != nil {
			cfg.Events = *req.Events
		}
		view := redactedNotifyView(cfg)
		if !s.persistOrAbortLocked(w, r) {
			return
		}
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{"success": true, "config": view})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *MasterServer) handleNotifyTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.mu.RLock()
	var cfgCopy notify.Config
	if s.state.Notify != nil {
		cfgCopy = *s.state.Notify
	} else {
		cfgCopy = notify.DefaultConfig()
	}
	s.mu.RUnlock()

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := s.notifier.SendTest(ctx, &cfgCopy); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "测试通知发送成功"})
}

func (s *MasterServer) dispatchAlertAsync(eventKey, eventType, title, body string) {
	s.mu.RLock()
	if s.state.Notify == nil || !s.state.Notify.Enabled {
		s.mu.RUnlock()
		return
	}
	cfgCopy := *s.state.Notify
	s.mu.RUnlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		_ = s.notifier.Send(ctx, &cfgCopy, eventKey, eventType, title, body)
	}()
}

func (s *MasterServer) handleWorkerNetDiag(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.mu.RLock()
	wk, exists := s.state.Workers[workerID]
	if !exists {
		s.mu.RUnlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	var latest *protocol.NetDiagReport
	if wk.NetDiag != nil {
		cp := *wk.NetDiag
		cp.Results = append([]protocol.NetDiagItem(nil), wk.NetDiag.Results...)
		latest = &cp
	}
	diagHist := append([]protocol.NetDiagHistoryPoint(nil), s.state.NetDiagHistory[workerID]...)
	trafficHist := append([]protocol.TrafficBucket(nil), s.state.TrafficHistory[workerID]...)
	workerName := wk.Name
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"workerId":       workerID,
		"workerName":     workerName,
		"latest":         latest,
		"history":        diagHist,
		"trafficHistory": trafficHist,
	})
}
