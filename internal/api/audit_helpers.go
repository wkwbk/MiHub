package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/events"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/repo"
)

func (rt *Router) resolveAuditActor(r *http.Request) string {
	if r == nil {
		return "system"
	}
	ctx := r.Context()
	if extTok, ok := ctx.Value(extTokenCtxKey{}).(extTokenIdentity); ok {
		if id := strings.TrimSpace(extTok.ID); id != "" {
			return "ext_api:" + id
		}
		if name := strings.TrimSpace(extTok.Name); name != "" {
			return "ext_api:" + name
		}
		return "ext_api"
	}
	if cached, ok := ctx.Value(authContextKey{}).(auth.AuthResult); ok && cached.Authenticated {
		if strings.TrimSpace(cached.Method) != "" {
			return cached.Method
		}
		return "admin"
	}
	if rt != nil && rt.auth != nil {
		res := rt.auth.AuthenticateRequest(ctx, r)
		if res.Authenticated {
			if strings.TrimSpace(res.Method) != "" {
				return res.Method
			}
			return "admin"
		}
		return "anonymous"
	}
	return "admin"
}

func (rt *Router) recordAudit(r *http.Request, category, action, target, status string, detail map[string]any) {
	if rt == nil {
		return
	}
	var ctx context.Context
	var ip, reqID string
	if r != nil {
		ctx = r.Context()
		ip = auth.ClientIP(r)
		reqID = logging.ReqIDFromContext(ctx)
	} else {
		ctx = context.Background()
	}
	actor := rt.resolveAuditActor(r)
	rt.recordAuditInternal(ctx, actor, ip, reqID, category, action, target, status, detail)
}

func (rt *Router) recordAuditCtx(ctx context.Context, actor, ip, category, action, target, status string, detail map[string]any) {
	if rt == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	rt.recordAuditInternal(ctx, actor, ip, logging.ReqIDFromContext(ctx), category, action, target, status, detail)
}

func (rt *Router) recordAuditInternal(ctx context.Context, actor, ip, reqID, category, action, target, status string, detail map[string]any) {
	if rt == nil || rt.bus == nil {
		return
	}
	rt.bus.Publish(ctx, events.TopicAudit, events.AuditEvent{
		Timestamp: time.Now().UnixMilli(),
		Category:  category,
		Action:    action,
		Actor:     actor,
		IP:        ip,
		ReqID:     reqID,
		Target:    target,
		Status:    status,
		Detail:    detail,
	})
}

func (rt *Router) registerEventSubscribers() {
	if rt == nil || rt.bus == nil {
		return
	}
	rt.bus.Subscribe(events.TopicAudit, func(ctx context.Context, payload any) {
		ev, ok := payload.(events.AuditEvent)
		if !ok || rt.auditLogs == nil {
			return
		}
		_ = rt.auditLogs.Append(ctx, repo.AuditLogEntry{
			Timestamp: ev.Timestamp,
			Action:    ev.Action,
			Category:  ev.Category,
			Actor:     ev.Actor,
			IP:        ev.IP,
			ReqID:     ev.ReqID,
			Target:    ev.Target,
			Status:    ev.Status,
			Detail:    ev.Detail,
		})
	})
	rt.bus.Subscribe(events.TopicAudit, func(ctx context.Context, payload any) {
		ev, ok := payload.(events.AuditEvent)
		if !ok || rt.logMgr == nil {
			return
		}
		attrs := []any{
			"category", ev.Category,
			"action", ev.Action,
			"actor", ev.Actor,
			"ip", ev.IP,
			"status", ev.Status,
		}
		if strings.TrimSpace(ev.Target) != "" {
			attrs = append(attrs, "target", ev.Target)
		}
		if len(ev.Detail) > 0 {
			for k, v := range ev.Detail {
				attrs = append(attrs, k, v)
			}
		}
		logger := rt.logMgr.Module("audit")
		if strings.EqualFold(ev.Status, "failure") {
			logger.WarnContext(ctx, "audit event", attrs...)
		} else {
			logger.InfoContext(ctx, "audit event", attrs...)
		}
	})
	rt.bus.Subscribe(events.TopicPanelNotify, func(ctx context.Context, payload any) {
		ev, ok := payload.(events.PanelNotificationEvent)
		if !ok || rt.notifier == nil {
			return
		}
		delivered := rt.notifier.DispatchPanelNotification(ctx, ev.SettingsMain, ev.EventType, ev.Title, ev.HTMLBody, ev.PlainBody)
		if !delivered && ev.OnUndelivered != nil {
			ev.OnUndelivered(ctx)
		}
	})
	rt.bus.Subscribe(events.TopicSettingsUpdated, func(_ context.Context, payload any) {
		ev, ok := payload.(events.SettingsUpdatedEvent)
		if !ok {
			return
		}
		if !ev.PreferencesOnly {
			rt.notifySettingsUpdatedAsync(ev.NewSettings)
		}
		if rt.analytics != nil {
			oldMax, oldAge := repo.ResolveAnalyticsRetention(ev.OldSettings)
			newMax, newAge := repo.ResolveAnalyticsRetention(ev.NewSettings)
			if newMax < oldMax || newAge < oldAge {
				rt.bus.SubmitAsync(func(ctx context.Context) {
					pruneCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
					defer cancel()
					_, _ = rt.analytics.Prune(pruneCtx, newMax, newAge)
				})
			}
		}
	})
	rt.bus.Subscribe(events.TopicBackupRestored, func(ctx context.Context, payload any) {
		if _, ok := payload.(events.BackupRestoredEvent); !ok {
			return
		}
		if rt.auth != nil {
			rt.auth.InvalidateAuthCache()
			if rt.master != nil {
				wt := ""
				if rt.settings != nil {
					if authMap, ok, _ := rt.settings.GetMap(ctx, repo.SettingsKeyAuth); ok {
						wt, _ = authMap["workerToken"].(string)
					}
				}
				if strings.TrimSpace(wt) != "" {
					rt.master.SetGlobalWorkerToken(strings.TrimSpace(wt))
				} else if strings.TrimSpace(rt.master.WorkerToken()) == "" {
					if tok, err := rt.auth.EnsureWorkerToken(ctx); err == nil {
						rt.master.SetGlobalWorkerToken(tok)
					}
				}
			}
		}
		if rt.master != nil {
			_, _ = rt.SyncMasterProfileBindings(ctx)
		}
	})
}
