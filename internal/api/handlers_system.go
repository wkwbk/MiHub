package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// PanelTLSCertInfo describes parsed X.509 certificate metadata (no private key material).
type PanelTLSCertInfo struct {
	Subject           string   `json:"subject"`
	Issuer            string   `json:"issuer"`
	DNSNames          []string `json:"dnsNames,omitempty"`
	IPAddresses       []string `json:"ipAddresses,omitempty"`
	NotBefore         string   `json:"notBefore"`
	NotAfter          string   `json:"notAfter"`
	DaysLeft          int      `json:"daysLeft"`
	FingerprintSHA256 string   `json:"fingerprintSha256"`
}

// PanelTLSStatus describes the current runtime & persisted Panel HTTPS configuration.
type PanelTLSStatus struct {
	Enabled         bool              `json:"enabled"`
	Active          bool              `json:"active"`
	Source          string            `json:"source"`
	ManagedByEnv    bool              `json:"managedByEnv"`
	DisabledByEnv   bool              `json:"disabledByEnv"`
	DesktopMode     bool              `json:"desktopMode"`
	ListenAddr      string            `json:"listenAddr"`
	CertFile        string            `json:"certFile"`
	KeyFile         string            `json:"keyFile"`
	ActiveCertFile  string            `json:"activeCertFile,omitempty"`
	ActiveKeyFile   string            `json:"activeKeyFile,omitempty"`
	RestartRequired bool              `json:"restartRequired"`
	LastReloadAt    string            `json:"lastReloadAt,omitempty"`
	LastError       string            `json:"lastError,omitempty"`
	CertInfo        *PanelTLSCertInfo `json:"certInfo,omitempty"`
}

// PanelTLSUpdateResult describes the outcome of saving Panel TLS settings.
type PanelTLSUpdateResult struct {
	AppliedImmediately bool           `json:"appliedImmediately"`
	RestartRequired    bool           `json:"restartRequired"`
	Message            string         `json:"message"`
	Status             PanelTLSStatus `json:"status"`
}

// ServerRestartResult describes a scheduled graceful in-process listener restart.
type ServerRestartResult struct {
	Restarting bool   `json:"restarting"`
	NextScheme string `json:"nextScheme"`
	TLSEnabled bool   `json:"tlsEnabled"`
	Message    string `json:"message"`
}

// SystemControlError carries an HTTP status code and user-facing error message from SystemControl.
type SystemControlError struct {
	Status  int
	Message string
}

// Error implements error.
func (e *SystemControlError) Error() string {
	return e.Message
}

// SystemControl decouples HTTP system/TLS endpoints from the application lifecycle implementation.
type SystemControl interface {
	GetPanelTLSStatus(ctx context.Context) PanelTLSStatus
	TestPanelTLS(certFile, keyFile string) (*PanelTLSCertInfo, error)
	SavePanelTLS(ctx context.Context, enabled bool, certFile, keyFile string) (PanelTLSUpdateResult, error)
	ReloadPanelTLS(ctx context.Context) (PanelTLSStatus, error)
	ScheduleServerRestart(ctx context.Context) (ServerRestartResult, error)
}

func writeSystemFail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"success": false,
		"message": msg,
		"error":   msg,
	})
}

func (rt *Router) writeSystemControlErr(w http.ResponseWriter, op string, err error) {
	var scErr *SystemControlError
	if errors.As(err, &scErr) {
		status := scErr.Status
		if status < 400 || status > 599 {
			status = http.StatusBadRequest
		}
		writeSystemFail(w, status, scErr.Message)
		return
	}
	rt.logInternalError(op, err)
	writeSystemFail(w, http.StatusInternalServerError, "系统操作失败，请检查服务日志")
}

func decodeSystemJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	reader := http.MaxBytesReader(w, r.Body, maxSmallBodyBytes)
	defer reader.Close()
	if err := json.NewDecoder(reader).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeSystemFail(w, http.StatusRequestEntityTooLarge, "Request body too large")
			return false
		}
		writeSystemFail(w, http.StatusBadRequest, "请求数据格式错误")
		return false
	}
	return true
}

func (rt *Router) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeSystemFail(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

type panelTLSRequest struct {
	Enabled           bool   `json:"enabled"`
	CertFile          string `json:"certFile"`
	KeyFile           string `json:"keyFile"`
	ManagedCertDomain string `json:"managedCertDomain,omitempty"`
}

func (rt *Router) resolvePanelTLSPaths(req panelTLSRequest) (string, string, int, string) {
	if dom := strings.TrimSpace(req.ManagedCertDomain); dom != "" {
		if rt.master == nil {
			return "", "", http.StatusServiceUnavailable, "Agent Master 尚未就绪，无法解析托管证书"
		}
		cf, kf, ok := rt.master.ResolveManagedCertPaths(dom)
		if !ok {
			return "", "", http.StatusNotFound, "Master 托管证书不存在或文件缺失"
		}
		return cf, kf, 0, ""
	}
	return strings.TrimSpace(req.CertFile), strings.TrimSpace(req.KeyFile), 0, ""
}

func (rt *Router) handleSystemTLS(w http.ResponseWriter, r *http.Request) {
	if rt.system == nil {
		writeSystemFail(w, http.StatusServiceUnavailable, "System control is unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Cache-Control", "no-store")
		status := rt.system.GetPanelTLSStatus(r.Context())
		managedCerts := make([]any, 0)
		if rt.master != nil {
			for _, item := range rt.master.ListManagedCertsForPanelTLS() {
				managedCerts = append(managedCerts, item)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success":      true,
			"tls":          status,
			"managedCerts": managedCerts,
		})
	case http.MethodPut, http.MethodPost:
		var req panelTLSRequest
		if !decodeSystemJSON(w, r, &req) {
			return
		}
		certFile, keyFile, code, errMsg := rt.resolvePanelTLSPaths(req)
		if errMsg != "" {
			writeSystemFail(w, code, errMsg)
			return
		}
		res, err := rt.system.SavePanelTLS(
			r.Context(),
			req.Enabled,
			certFile,
			keyFile,
		)
		if err != nil {
			rt.writeSystemControlErr(w, "system.tls.save", err)
			return
		}
		rt.recordAudit(r, "system", "tls.update", "panel", "success", map[string]any{
			"enabled":           req.Enabled,
			"managedCertDomain": strings.TrimSpace(req.ManagedCertDomain),
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"success":            true,
			"appliedImmediately": res.AppliedImmediately,
			"restartRequired":    res.RestartRequired,
			"message":            res.Message,
			"tls":                res.Status,
		})
	default:
		writeSystemFail(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	}
}

func (rt *Router) handleSystemTLSTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeSystemFail(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if rt.system == nil {
		writeSystemFail(w, http.StatusServiceUnavailable, "System control is unavailable")
		return
	}
	var req panelTLSRequest
	if !decodeSystemJSON(w, r, &req) {
		return
	}
	certFile, keyFile, code, errMsg := rt.resolvePanelTLSPaths(req)
	if errMsg != "" {
		writeSystemFail(w, code, errMsg)
		return
	}
	info, err := rt.system.TestPanelTLS(certFile, keyFile)
	if err != nil {
		rt.writeSystemControlErr(w, "system.tls.test", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":  true,
		"certInfo": info,
	})
}

func (rt *Router) handleSystemTLSReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeSystemFail(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if rt.system == nil {
		writeSystemFail(w, http.StatusServiceUnavailable, "System control is unavailable")
		return
	}
	status, err := rt.system.ReloadPanelTLS(r.Context())
	if err != nil {
		rt.writeSystemControlErr(w, "system.tls.reload", err)
		return
	}
	rt.recordAudit(r, "system", "tls.reload", "panel", "success", nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"tls":     status,
	})
}

func (rt *Router) handleSystemRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeSystemFail(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if rt.system == nil {
		writeSystemFail(w, http.StatusServiceUnavailable, "System control is unavailable")
		return
	}
	res, err := rt.system.ScheduleServerRestart(r.Context())
	if err != nil {
		rt.writeSystemControlErr(w, "system.restart", err)
		return
	}
	rt.recordAudit(r, "system", "system.restart", "master", "success", map[string]any{"nextScheme": res.NextScheme})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "close")
	writeJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"restarting": res.Restarting,
		"nextScheme": res.NextScheme,
		"tlsEnabled": res.TLSEnabled,
		"message":    res.Message,
	})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}
