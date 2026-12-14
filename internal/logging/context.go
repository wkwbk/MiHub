package logging

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

type reqIDContextKey struct{}
type managerContextKey struct{}

// WithReqID attaches a request correlation ID to ctx.
func WithReqID(ctx context.Context, reqID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(reqID)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, reqIDContextKey{}, trimmed)
}

// ReqIDFromContext extracts the request correlation ID from ctx, if present.
func ReqIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(reqIDContextKey{}).(string); ok {
		return v
	}
	return ""
}

// WithManager attaches a logging Manager to ctx.
func WithManager(ctx context.Context, mgr *Manager) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if mgr == nil {
		return ctx
	}
	return context.WithValue(ctx, managerContextKey{}, mgr)
}

// ManagerFromContext retrieves the logging Manager from ctx, if present.
func ManagerFromContext(ctx context.Context) *Manager {
	if ctx == nil {
		return nil
	}
	if mgr, ok := ctx.Value(managerContextKey{}).(*Manager); ok {
		return mgr
	}
	return nil
}

// NewReqID generates a compact 12-character lowercase hex request ID.
func NewReqID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%012x", time.Now().UnixNano()&0xffffffffffff)
}

func normalizeModule(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "system"
	}
	return trimmed
}

// L returns a structured slog.Logger tagged with module, preferring the Manager attached to ctx
// and falling back to slog.Default() when ctx does not carry one.
func L(ctx context.Context, module string) *slog.Logger {
	mod := normalizeModule(module)
	if mgr := ManagerFromContext(ctx); mgr != nil {
		return mgr.Module(mod)
	}
	return slog.Default().With("module", mod)
}

// Module returns a structured slog.Logger tagged with module using slog.Default().
func Module(module string) *slog.Logger {
	return L(context.Background(), module)
}
