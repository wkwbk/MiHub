package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/repo"
)

func resolveAuditActor(r *http.Request) string {
	if r == nil {
		return "system"
	}
	res := authenticateRequestCached(nil, r)
	if !res.Authenticated {
		// Check context directly if cached by RequireAdmin or SessionRenewalMiddleware.
		if cached, ok := r.Context().Value(authContextKey{}).(auth.AuthResult); ok && cached.Authenticated {
			res = cached
		}
	}
	if res.Authenticated {
		if strings.TrimSpace(res.Method) != "" {
			return res.Method
		}
		return "admin"
	}
	return "anonymous"
}

func (rt *Router) recordAudit(r *http.Request, category, action, target, status string, detail map[string]any) {
	if rt == nil {
		return
	}
	var ctx context.Context
	var ip, actor, reqID string
	if r != nil {
		ctx = r.Context()
		ip = auth.ClientIP(r)
		reqID = logging.ReqIDFromContext(ctx)
		if cached, ok := ctx.Value(authContextKey{}).(auth.AuthResult); ok && cached.Authenticated {
			if strings.TrimSpace(cached.Method) != "" {
				actor = cached.Method
			} else {
				actor = "admin"
			}
		} else if rt.auth != nil {
			res := rt.auth.AuthenticateRequest(ctx, r)
			if res.Authenticated {
				if strings.TrimSpace(res.Method) != "" {
					actor = res.Method
				} else {
					actor = "admin"
				}
			} else {
				actor = "anonymous"
			}
		} else {
			actor = "admin"
		}
	} else {
		ctx = context.Background()
		actor = "system"
	}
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
	if rt.auditLogs != nil {
		_ = rt.auditLogs.Append(ctx, repo.AuditLogEntry{
			Timestamp: time.Now().UnixMilli(),
			Action:    action,
			Category:  category,
			Actor:     actor,
			IP:        ip,
			ReqID:     reqID,
			Target:    target,
			Status:    status,
			Detail:    detail,
		})
	}
	if rt.logMgr != nil {
		attrs := []any{
			"category", category,
			"action", action,
			"actor", actor,
			"ip", ip,
			"status", status,
		}
		if strings.TrimSpace(target) != "" {
			attrs = append(attrs, "target", target)
		}
		if len(detail) > 0 {
			for k, v := range detail {
				attrs = append(attrs, k, v)
			}
		}
		logger := rt.logMgr.Module("audit")
		if strings.EqualFold(status, "failure") {
			logger.WarnContext(ctx, "audit event", attrs...)
		} else {
			logger.InfoContext(ctx, "audit event", attrs...)
		}
	}
}
