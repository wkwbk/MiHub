package agent

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/logging"
)

const (
	maxAgentJSONBodyBytes   int64 = 2 << 20
	maxAgentImportBodyBytes int64 = 16 << 20
)

var masterVersionVal atomic.Value

func init() {
	masterVersionVal.Store("0.0.0-dev")
}

// GetMasterVersion returns the current Master version string safely.
func GetMasterVersion() string {
	if v, ok := masterVersionVal.Load().(string); ok && v != "" {
		return v
	}
	return "0.0.0-dev"
}

// SetMasterVersion updates the reported Master version string.
func SetMasterVersion(v string) {
	if trimmed := strings.TrimSpace(v); trimmed != "" {
		masterVersionVal.Store(trimmed)
	}
}

func constantTimeTokenEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (s *MasterServer) verifyWorkerToken(workerID, candidate string) bool {
	s.mu.RLock()
	globalToken := strings.TrimSpace(s.workerToken)
	perWorkerToken := ""
	if wk := s.state.Workers[workerID]; wk != nil {
		perWorkerToken = strings.TrimSpace(wk.Token)
	}
	s.mu.RUnlock()

	if perWorkerToken != "" {
		return constantTimeTokenEqual(candidate, perWorkerToken)
	}
	if globalToken == "" {
		return true
	}
	return constantTimeTokenEqual(candidate, globalToken)
}

func (s *MasterServer) verifyAnyWorkerToken(r *http.Request) bool {
	got := auth.ExtractBearer(r)
	if wid := strings.TrimSpace(r.Header.Get("X-MiHub-Worker-ID")); wid != "" {
		return s.verifyWorkerToken(wid, got)
	}

	s.mu.RLock()
	globalToken := strings.TrimSpace(s.workerToken)
	tokens := make([]string, 0, len(s.state.Workers))
	for _, wk := range s.state.Workers {
		if wk != nil {
			if tok := strings.TrimSpace(wk.Token); tok != "" {
				tokens = append(tokens, tok)
			}
		}
	}
	s.mu.RUnlock()

	if globalToken != "" && constantTimeTokenEqual(got, globalToken) {
		return true
	}
	for _, tok := range tokens {
		if constantTimeTokenEqual(got, tok) {
			return true
		}
	}
	return globalToken == "" && len(tokens) == 0
}

func (s *MasterServer) ghProxyAuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.verifyAnyWorkerToken(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	httpx.WriteJSON(w, status, payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	httpx.WriteFailMessage(w, status, msg)
}

func writeInternalError(w http.ResponseWriter, r *http.Request, status int, module, op string, err error, clientMsg string, extraAttrs ...any) {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	attrs := make([]any, 0, 4+len(extraAttrs))
	attrs = append(attrs, "op", op, "status", status)
	if err != nil {
		attrs = append(attrs, "err", err.Error())
	}
	attrs = append(attrs, extraAttrs...)
	logging.L(ctx, module).ErrorContext(ctx, "request failed", attrs...)
	if strings.TrimSpace(clientMsg) == "" {
		clientMsg = "internal server error"
	}
	writeError(w, status, clientMsg)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeJSONWithLimit(w, r, dst, maxAgentJSONBodyBytes)
}

func decodeJSONWithLimit(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	if maxBytes <= 0 {
		maxBytes = maxAgentJSONBodyBytes
	}
	reader := http.MaxBytesReader(w, r.Body, maxBytes)
	defer reader.Close()
	if err := json.NewDecoder(reader).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	return json.NewDecoder(io.LimitReader(r.Body, maxAgentJSONBodyBytes)).Decode(dst)
}

func (s *MasterServer) registerPanelHandlers(mux *http.ServeMux, wrap func(http.HandlerFunc) http.HandlerFunc) {
	if wrap == nil {
		wrap = func(next http.HandlerFunc) http.HandlerFunc { return next }
	}
	mux.HandleFunc("/api/v1/health", wrap(s.handleHealth))
	mux.HandleFunc("/api/v1/events/ws", wrap(s.handleEventsWS))
	mux.HandleFunc("/api/v1/workers", wrap(s.handleWorkers))
	mux.HandleFunc("/api/v1/workers/", wrap(s.handleWorkerSubroutes))
	mux.HandleFunc("/api/v1/worker-groups", wrap(s.handleWorkerGroups))
	mux.HandleFunc("/api/v1/inbounds", wrap(s.handleInbounds))
	mux.HandleFunc("/api/v1/inbounds/", wrap(s.handleInboundSubroutes))
	mux.HandleFunc("/api/v1/users", wrap(s.handleUsers))
	mux.HandleFunc("/api/v1/users/", wrap(s.handleUserSubroutes))
	mux.HandleFunc("/api/v1/hosts", wrap(s.handleHosts))
	mux.HandleFunc("/api/v1/hosts/", wrap(s.handleHostSubroutes))
	mux.HandleFunc("/api/v1/outbounds", wrap(s.handleGlobalOutbounds))
	mux.HandleFunc("/api/v1/outbounds/", wrap(s.handleGlobalOutboundSubroutes))
	mux.HandleFunc("/api/v1/routing-profiles", wrap(s.handleRoutingProfiles))
	mux.HandleFunc("/api/v1/routing-profiles/", wrap(s.handleRoutingProfileSubroutes))
	mux.HandleFunc("/api/v1/balancers", wrap(s.handleBalancers))
	mux.HandleFunc("/api/v1/balancers/", wrap(s.handleBalancerSubroutes))
	mux.HandleFunc("/api/v1/observatory", wrap(s.handleObservatory))
	mux.HandleFunc("/api/v1/routing/test", wrap(s.handleRoutingTest))
	mux.HandleFunc("/api/v1/xray/reality-keypair", wrap(s.handleRealityKeyPair))
	mux.HandleFunc("/api/v1/xray/reality-scan", wrap(s.handleRealityScan))
	mux.HandleFunc("/api/v1/xray/wireguard-keypair", wrap(s.handleWireguardKeyPair))
	mux.HandleFunc("/api/v1/xray/vless-encryption-keypair", wrap(s.handleVLESSEncryptionKeyPair))
	mux.HandleFunc("/api/v1/xray/uuid", wrap(s.handleUUID))
	mux.HandleFunc("/api/v1/cores/capabilities", wrap(s.handleCoreCapabilities))
	mux.HandleFunc("/api/v1/probe", wrap(s.handleProbe))
	mux.HandleFunc("/api/v1/probe/cores", wrap(s.handleProbeCores))
	mux.HandleFunc("/api/v1/probe/cores/", wrap(s.handleProbeCoreSubroutes))
	mux.HandleFunc("/api/v1/state/export", wrap(s.handleStateExport))
	mux.HandleFunc("/api/v1/state/import", wrap(s.handleStateImport))
	mux.HandleFunc("/api/v1/dns/zones", wrap(s.handleCloudflareZones))
	mux.HandleFunc("/api/v1/dns/zones/", wrap(s.handleCloudflareZoneSubroutes))
	mux.HandleFunc("/api/v1/dns-providers", wrap(s.handleDNSProviders))
	mux.HandleFunc("/api/v1/dns-providers/", wrap(s.handleDNSProviderSubroutes))
	mux.HandleFunc("/api/v1/certs", wrap(s.handleMasterCerts))
	mux.HandleFunc("/api/v1/certs/", wrap(s.handleMasterCertSubroutes))
}

// RegisterWorkerRoutes mounts /api/v1/worker/ws and /api/v1/worker/gh-proxy/* protected by per-worker or global workerToken Bearer auth.
func (s *MasterServer) RegisterWorkerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/worker/ws", s.handleWorkerWS)
	mux.HandleFunc("/api/v1/worker/gh-proxy/", s.ghProxyAuthMiddleware(s.handleWorkerGitHubProxy))
}

// ServeInProcessPanel serves an already-authenticated panel request whose URL path is rewritten to /api/v1/*.
func (s *MasterServer) ServeInProcessPanel(w http.ResponseWriter, r *http.Request) {
	s.inProcessOnce.Do(func() {
		mux := http.NewServeMux()
		s.registerPanelHandlers(mux, nil)
		s.inProcessMux = mux
	})
	s.inProcessMux.ServeHTTP(w, r)
}

// ServeInProcessPanelWithSync serves an in-process panel request and returns the request-scoped node sync counts.
func (s *MasterServer) ServeInProcessPanelWithSync(w http.ResponseWriter, r *http.Request) NodeSyncResult {
	res := &NodeSyncResult{}
	reqWithSync := r.WithContext(context.WithValue(r.Context(), nodeSyncResultCtxKey{}, res))
	s.ServeInProcessPanel(w, reqWithSync)
	return *res
}
