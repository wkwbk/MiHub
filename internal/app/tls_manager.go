package app

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/repo"
)

const defaultCertReloadInterval = 5 * time.Second

// PanelTLSConfig is persisted under repo.SettingsKeyPanelTLS ("panel_tls").
type PanelTLSConfig struct {
	Enabled  bool   `json:"enabled"`
	CertFile string `json:"certFile"`
	KeyFile  string `json:"keyFile"`
}

func statRegularFile(kind, rawPath string) (string, os.FileInfo, error) {
	cleaned := strings.TrimSpace(rawPath)
	if cleaned == "" {
		return "", nil, &api.SystemControlError{
			Status:  http.StatusBadRequest,
			Message: fmt.Sprintf("%s file path is required", kind),
		}
	}
	if strings.ContainsRune(cleaned, 0) {
		return "", nil, &api.SystemControlError{
			Status:  http.StatusBadRequest,
			Message: fmt.Sprintf("%s file path contains invalid null byte", kind),
		}
	}
	info, err := os.Stat(cleaned)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return "", nil, &api.SystemControlError{
				Status:  http.StatusBadRequest,
				Message: fmt.Sprintf("%s file not found: %s", kind, cleaned),
			}
		case errors.Is(err, os.ErrPermission):
			return "", nil, &api.SystemControlError{
				Status:  http.StatusBadRequest,
				Message: fmt.Sprintf("permission denied reading %s file: %s", kind, cleaned),
			}
		default:
			return "", nil, &api.SystemControlError{
				Status:  http.StatusBadRequest,
				Message: fmt.Sprintf("cannot access %s file %s: %v", kind, cleaned, err),
			}
		}
	}
	if info.IsDir() {
		return "", nil, &api.SystemControlError{
			Status:  http.StatusBadRequest,
			Message: fmt.Sprintf("%s path is a directory, expected PEM file: %s", kind, cleaned),
		}
	}
	return cleaned, info, nil
}

func formatSHA256Fingerprint(raw []byte) string {
	sum := sha256.Sum256(raw)
	hexStr := strings.ToUpper(hex.EncodeToString(sum[:]))
	var b strings.Builder
	b.Grow(len(hexStr) + len(sum) - 1)
	for i := 0; i < len(hexStr); i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(hexStr[i : i+2])
	}
	return b.String()
}

func extractCertInfo(leaf *x509.Certificate) *api.PanelTLSCertInfo {
	if leaf == nil {
		return nil
	}
	subject := strings.TrimSpace(leaf.Subject.CommonName)
	if subject == "" {
		subject = strings.TrimSpace(leaf.Subject.String())
	}
	if subject == "" && len(leaf.DNSNames) > 0 {
		subject = leaf.DNSNames[0]
	}

	issuer := strings.TrimSpace(leaf.Issuer.CommonName)
	if issuer == "" && len(leaf.Issuer.Organization) > 0 {
		issuer = strings.TrimSpace(strings.Join(leaf.Issuer.Organization, ", "))
	}
	if issuer == "" {
		issuer = strings.TrimSpace(leaf.Issuer.String())
	}

	dnsNames := append([]string(nil), leaf.DNSNames...)
	ipAddrs := make([]string, 0, len(leaf.IPAddresses))
	for _, ip := range leaf.IPAddresses {
		ipAddrs = append(ipAddrs, ip.String())
	}

	return &api.PanelTLSCertInfo{
		Subject:           subject,
		Issuer:            issuer,
		DNSNames:          dnsNames,
		IPAddresses:       ipAddrs,
		NotBefore:         leaf.NotBefore.UTC().Format(time.RFC3339),
		NotAfter:          leaf.NotAfter.UTC().Format(time.RFC3339),
		DaysLeft:          int(time.Until(leaf.NotAfter).Hours() / 24),
		FingerprintSHA256: formatSHA256Fingerprint(leaf.Raw),
	}
}

func cloneCertInfo(src *api.PanelTLSCertInfo) *api.PanelTLSCertInfo {
	if src == nil {
		return nil
	}
	cp := *src
	if len(src.DNSNames) > 0 {
		cp.DNSNames = append([]string(nil), src.DNSNames...)
	}
	if len(src.IPAddresses) > 0 {
		cp.IPAddresses = append([]string(nil), src.IPAddresses...)
	}
	return &cp
}

// ValidateCertKeyFiles verifies that certFile and keyFile are readable PEM files forming a matching X.509 keypair.
func ValidateCertKeyFiles(certFile, keyFile string) (*tls.Certificate, *api.PanelTLSCertInfo, error) {
	cPath, _, err := statRegularFile("certificate", certFile)
	if err != nil {
		return nil, nil, err
	}
	kPath, _, err := statRegularFile("private key", keyFile)
	if err != nil {
		return nil, nil, err
	}

	pair, err := tls.LoadX509KeyPair(cPath, kPath)
	if err != nil {
		return nil, nil, &api.SystemControlError{
			Status:  http.StatusBadRequest,
			Message: fmt.Sprintf("invalid TLS certificate or private key: %v", err),
		}
	}
	if len(pair.Certificate) == 0 {
		return nil, nil, &api.SystemControlError{
			Status:  http.StatusBadRequest,
			Message: "certificate file does not contain any X.509 certificate",
		}
	}
	leaf := pair.Leaf
	if leaf == nil {
		parsed, parseErr := x509.ParseCertificate(pair.Certificate[0])
		if parseErr != nil {
			return nil, nil, &api.SystemControlError{
				Status:  http.StatusBadRequest,
				Message: fmt.Sprintf("failed to parse X.509 certificate: %v", parseErr),
			}
		}
		pair.Leaf = parsed
		leaf = parsed
	}
	return &pair, extractCertInfo(leaf), nil
}

// CertReloader caches a parsed TLS keypair and automatically reloads it when cert/key mtime or size changes.
type CertReloader struct {
	mu             sync.RWMutex
	certFile       string
	keyFile        string
	cachedCert     *tls.Certificate
	certInfo       *api.PanelTLSCertInfo
	certMod        time.Time
	keyMod         time.Time
	certSize       int64
	keySize        int64
	lastCheckAt    time.Time
	lastReloadAt   time.Time
	lastError      string
	reloadInterval time.Duration
	checking       bool
	logger         *log.Logger
	logMgr         *logging.Manager
}

// SetLogManager attaches a structured logging.Manager for TLS reload events.
func (r *CertReloader) SetLogManager(mgr *logging.Manager) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.logMgr = mgr
	r.mu.Unlock()
}

func (r *CertReloader) tlsLog() *slog.Logger {
	if r != nil && r.logMgr != nil {
		return r.logMgr.Module("cert")
	}
	return logging.Module("cert")
}

// NewCertReloader creates a CertReloader and eagerly validates/caches the initial certificate pair.
func NewCertReloader(certFile, keyFile string, reloadInterval time.Duration, logger *log.Logger) (*CertReloader, error) {
	if reloadInterval <= 0 {
		reloadInterval = defaultCertReloadInterval
	}
	r := &CertReloader{
		reloadInterval: reloadInterval,
		logger:         logger,
	}
	if _, err := r.SetPathsAndLoad(certFile, keyFile); err != nil {
		return nil, err
	}
	return r, nil
}

// TLSConfig builds a TLS server configuration using dynamic certificate loading and HTTP/2 ALPN.
func (r *CertReloader) TLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		NextProtos:     []string{"h2", "http/1.1"},
		GetCertificate: r.GetCertificate,
	}
}

// GetCertificate satisfies tls.Config.GetCertificate with throttled stat-based hot reload.
// Disk stat/read/parse runs outside r.mu so concurrent TLS handshakes are never blocked by I/O.
func (r *CertReloader) GetCertificate(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.RLock()
	if r.cachedCert != nil && (time.Since(r.lastCheckAt) < r.reloadInterval || r.checking) {
		cert := r.cachedCert
		r.mu.RUnlock()
		return cert, nil
	}
	r.mu.RUnlock()

	r.mu.Lock()
	if r.cachedCert != nil && (time.Since(r.lastCheckAt) < r.reloadInterval || r.checking) {
		cert := r.cachedCert
		r.mu.Unlock()
		return cert, nil
	}
	r.checking = true
	certFile := r.certFile
	keyFile := r.keyFile
	hasCached := r.cachedCert != nil
	prevCertMod := r.certMod
	prevKeyMod := r.keyMod
	prevCertSize := r.certSize
	prevKeySize := r.keySize
	r.mu.Unlock()

	changed, pair, info, cStat, kStat, loadErr := loadPanelCertIfChanged(
		certFile, keyFile, false, hasCached, prevCertMod, prevKeyMod, prevCertSize, prevKeySize,
	)

	r.mu.Lock()
	defer r.mu.Unlock()
	r.checking = false
	now := time.Now()
	r.lastCheckAt = now
	if r.certFile != certFile || r.keyFile != keyFile {
		if r.cachedCert != nil {
			return r.cachedCert, nil
		}
		if loadErr != nil {
			return nil, loadErr
		}
		return pair, nil
	}
	if loadErr != nil {
		r.lastError = loadErr.Error()
		r.tlsLog().Warn("panel tls auto-reload failed", "op", "tls.auto_reload", "err", loadErr.Error())
		if r.cachedCert != nil {
			return r.cachedCert, nil
		}
		return nil, loadErr
	}
	if changed {
		r.cachedCert = pair
		r.certInfo = info
		r.certMod = cStat.ModTime()
		r.keyMod = kStat.ModTime()
		r.certSize = cStat.Size()
		r.keySize = kStat.Size()
		r.lastReloadAt = now.UTC()
		r.lastError = ""
		r.tlsLog().Info("panel tls certificate reloaded", "op", "tls.auto_reload", "subject", info.Subject, "not_after", info.NotAfter)
	}
	return r.cachedCert, nil
}

// ForceReload immediately reads cert/key files from disk and replaces the cached certificate on success.
func (r *CertReloader) ForceReload() (*api.PanelTLSCertInfo, error) {
	r.mu.RLock()
	certFile := r.certFile
	keyFile := r.keyFile
	hasCached := r.cachedCert != nil
	prevCertMod := r.certMod
	prevKeyMod := r.keyMod
	prevCertSize := r.certSize
	prevKeySize := r.keySize
	r.mu.RUnlock()

	_, pair, info, cStat, kStat, loadErr := loadPanelCertIfChanged(
		certFile, keyFile, true, hasCached, prevCertMod, prevKeyMod, prevCertSize, prevKeySize,
	)

	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.lastCheckAt = now
	if r.certFile != certFile || r.keyFile != keyFile {
		return cloneCertInfo(r.certInfo), nil
	}
	if loadErr != nil {
		r.lastError = loadErr.Error()
		return nil, loadErr
	}
	r.cachedCert = pair
	r.certInfo = info
	r.certMod = cStat.ModTime()
	r.keyMod = kStat.ModTime()
	r.certSize = cStat.Size()
	r.keySize = kStat.Size()
	r.lastReloadAt = now.UTC()
	r.lastError = ""
	r.tlsLog().Info("panel tls certificate force-reloaded", "op", "tls.force_reload", "subject", info.Subject, "not_after", info.NotAfter)
	return cloneCertInfo(r.certInfo), nil
}

// SetPathsAndLoad validates new certFile/keyFile paths before switching and caches the loaded certificate.
func (r *CertReloader) SetPathsAndLoad(certFile, keyFile string) (*api.PanelTLSCertInfo, error) {
	cPath, cStat, err := statRegularFile("certificate", certFile)
	if err != nil {
		return nil, err
	}
	kPath, kStat, err := statRegularFile("private key", keyFile)
	if err != nil {
		return nil, err
	}
	pair, info, err := ValidateCertKeyFiles(cPath, kPath)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	r.mu.Lock()
	r.certFile = cPath
	r.keyFile = kPath
	r.cachedCert = pair
	r.certInfo = info
	r.certMod = cStat.ModTime()
	r.keyMod = kStat.ModTime()
	r.certSize = cStat.Size()
	r.keySize = kStat.Size()
	r.lastCheckAt = now
	r.lastReloadAt = now
	r.lastError = ""
	r.mu.Unlock()

	return cloneCertInfo(info), nil
}

// Snapshot returns a thread-safe copy of the reloader's current state.
func (r *CertReloader) Snapshot() (certFile, keyFile, lastReloadAt, lastError string, info *api.PanelTLSCertInfo) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var reloadStr string
	if !r.lastReloadAt.IsZero() {
		reloadStr = r.lastReloadAt.UTC().Format(time.RFC3339)
	}
	return r.certFile, r.keyFile, reloadStr, r.lastError, cloneCertInfo(r.certInfo)
}

func loadPanelCertIfChanged(
	certFile, keyFile string,
	force bool,
	hasCached bool,
	prevCertMod, prevKeyMod time.Time,
	prevCertSize, prevKeySize int64,
) (changed bool, pair *tls.Certificate, info *api.PanelTLSCertInfo, cStat, kStat os.FileInfo, err error) {
	cPath, cStat, err := statRegularFile("certificate", certFile)
	if err != nil {
		return false, nil, nil, nil, nil, err
	}
	kPath, kStat, err := statRegularFile("private key", keyFile)
	if err != nil {
		return false, nil, nil, nil, nil, err
	}

	unchanged := hasCached &&
		cStat.ModTime().Equal(prevCertMod) && cStat.Size() == prevCertSize &&
		kStat.ModTime().Equal(prevKeyMod) && kStat.Size() == prevKeySize
	if !force && unchanged {
		return false, nil, nil, cStat, kStat, nil
	}

	pair, info, err = ValidateCertKeyFiles(cPath, kPath)
	if err != nil {
		return false, nil, nil, cStat, kStat, err
	}
	return true, pair, info, cStat, kStat, nil
}

// acceptPump decouples the underlying TCP listener from http.Server generations so HTTP <-> HTTPS swaps
// never rebind the port or drop queued TCP connections.
type acceptPump struct {
	baseLn   net.Listener
	connCh   chan net.Conn
	stopCh   chan struct{}
	stopOnce sync.Once
	doneCh   chan struct{}
}

func newAcceptPump(baseLn net.Listener) *acceptPump {
	p := &acceptPump{
		baseLn: baseLn,
		connCh: make(chan net.Conn),
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
	go p.run()
	return p
}

func (p *acceptPump) run() {
	defer close(p.doneCh)
	defer close(p.connCh)
	for {
		conn, err := p.baseLn.Accept()
		if err != nil {
			select {
			case <-p.stopCh:
				return
			default:
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				select {
				case <-time.After(10 * time.Millisecond):
					continue
				case <-p.stopCh:
					return
				}
			}
			return
		}
		select {
		case p.connCh <- conn:
		case <-p.stopCh:
			_ = conn.Close()
			return
		}
	}
}

func (p *acceptPump) newListener(tlsCfg *tls.Config) *channelListener {
	return &channelListener{
		addr:   p.baseLn.Addr(),
		connCh: p.connCh,
		stopCh: p.stopCh,
		tlsCfg: tlsCfg,
		done:   make(chan struct{}),
	}
}

func (p *acceptPump) Stop() {
	p.stopOnce.Do(func() {
		close(p.stopCh)
		_ = p.baseLn.Close()
	})
	<-p.doneCh
}

type channelListener struct {
	addr   net.Addr
	connCh <-chan net.Conn
	stopCh <-chan struct{}
	tlsCfg *tls.Config
	done   chan struct{}
	once   sync.Once
}

func (l *channelListener) Accept() (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed
	case <-l.stopCh:
		return nil, net.ErrClosed
	case conn, ok := <-l.connCh:
		if !ok {
			return nil, net.ErrClosed
		}
		if l.tlsCfg != nil {
			return tls.Server(conn, l.tlsCfg), nil
		}
		return conn, nil
	}
}

func (l *channelListener) Close() error {
	l.once.Do(func() {
		close(l.done)
	})
	return nil
}

func (l *channelListener) Addr() net.Addr {
	return l.addr
}

// GetPanelTLSStatus returns current runtime & persisted Panel HTTPS configuration and active certificate metadata.
func (a *MasterApp) GetPanelTLSStatus(ctx context.Context) api.PanelTLSStatus {
	a.mu.Lock()
	desktopMode := strings.TrimSpace(a.opts.DesktopToken) != ""
	disabledByEnv := a.opts.DisableTLS
	envCert := strings.TrimSpace(a.opts.TLSCertFile)
	envKey := strings.TrimSpace(a.opts.TLSKeyFile)
	managedByEnv := !desktopMode && !disabledByEnv && envCert != "" && envKey != ""
	tlsActive := a.tlsActive
	activeCert := a.activeCertFile
	activeKey := a.activeKeyFile
	reloader := a.certReloader
	settingsRepo := a.settingsRepo
	listenAddr := a.opts.ListenAddr
	if a.baseListener != nil {
		listenAddr = a.baseListener.Addr().String()
	}
	a.mu.Unlock()

	status := api.PanelTLSStatus{
		Active:         tlsActive,
		Source:         "none",
		ManagedByEnv:   managedByEnv,
		DisabledByEnv:  disabledByEnv,
		DesktopMode:    desktopMode,
		ListenAddr:     listenAddr,
		ActiveCertFile: activeCert,
		ActiveKeyFile:  activeKey,
	}

	var stored PanelTLSConfig
	if settingsRepo != nil {
		_, _ = settingsRepo.GetJSON(ctx, repo.SettingsKeyPanelTLS, &stored)
	}
	stored.CertFile = strings.TrimSpace(stored.CertFile)
	stored.KeyFile = strings.TrimSpace(stored.KeyFile)

	switch {
	case desktopMode:
		status.Source = "desktop"
		status.Enabled = false
	case disabledByEnv:
		status.Source = "disabled_by_env"
		status.Enabled = stored.Enabled
		status.CertFile = stored.CertFile
		status.KeyFile = stored.KeyFile
	case managedByEnv:
		status.Source = "env"
		status.Enabled = true
		status.CertFile = envCert
		status.KeyFile = envKey
	default:
		status.Enabled = stored.Enabled
		status.CertFile = stored.CertFile
		status.KeyFile = stored.KeyFile
		if stored.Enabled {
			status.Source = "db"
		} else {
			status.Source = "none"
		}
		status.RestartRequired = (stored.Enabled != tlsActive) ||
			(tlsActive && (stored.CertFile != activeCert || stored.KeyFile != activeKey))
	}

	if reloader != nil {
		_, _, lastReloadAt, lastErr, info := reloader.Snapshot()
		status.LastReloadAt = lastReloadAt
		status.LastError = lastErr
		status.CertInfo = info
	}
	return status
}

// TestPanelTLS validates certificate and key paths on disk without persisting or modifying active TLS state.
func (a *MasterApp) TestPanelTLS(certFile, keyFile string) (*api.PanelTLSCertInfo, error) {
	_, info, err := ValidateCertKeyFiles(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	return info, nil
}

// SavePanelTLS validates and persists Panel TLS settings, hot-swapping active certs when already in HTTPS mode.
func (a *MasterApp) SavePanelTLS(ctx context.Context, enabled bool, certFile, keyFile string) (api.PanelTLSUpdateResult, error) {
	a.mu.Lock()
	if !a.started || a.settingsRepo == nil {
		a.mu.Unlock()
		return api.PanelTLSUpdateResult{}, &api.SystemControlError{
			Status:  http.StatusServiceUnavailable,
			Message: "面板服务尚未完成初始化",
		}
	}
	if strings.TrimSpace(a.opts.DesktopToken) != "" {
		a.mu.Unlock()
		return api.PanelTLSUpdateResult{}, &api.SystemControlError{
			Status:  http.StatusBadRequest,
			Message: "桌面客户端模式下不支持配置面板 HTTPS 证书",
		}
	}
	if a.opts.DisableTLS {
		a.mu.Unlock()
		return api.PanelTLSUpdateResult{}, &api.SystemControlError{
			Status:  http.StatusConflict,
			Message: "当前通过环境变量 MIHUB_DISABLE_TLS=true 强制禁用面板 TLS，请先移除该参数",
		}
	}
	if strings.TrimSpace(a.opts.TLSCertFile) != "" && strings.TrimSpace(a.opts.TLSKeyFile) != "" {
		a.mu.Unlock()
		return api.PanelTLSUpdateResult{}, &api.SystemControlError{
			Status:  http.StatusConflict,
			Message: "当前面板证书由环境变量 MIHUB_TLS_CERT / MIHUB_TLS_KEY 托管，请在容器或启动配置中修改",
		}
	}
	settingsRepo := a.settingsRepo
	tlsActive := a.tlsActive
	reloader := a.certReloader
	a.mu.Unlock()

	certPath := strings.TrimSpace(certFile)
	keyPath := strings.TrimSpace(keyFile)
	if enabled {
		if _, _, err := ValidateCertKeyFiles(certPath, keyPath); err != nil {
			return api.PanelTLSUpdateResult{}, err
		}
	}

	cfg := PanelTLSConfig{
		Enabled:  enabled,
		CertFile: certPath,
		KeyFile:  keyPath,
	}
	if err := settingsRepo.PutJSON(ctx, repo.SettingsKeyPanelTLS, cfg); err != nil {
		return api.PanelTLSUpdateResult{}, fmt.Errorf("persist panel TLS config: %w", err)
	}

	if tlsActive && enabled && reloader != nil {
		if _, err := reloader.SetPathsAndLoad(certPath, keyPath); err != nil {
			return api.PanelTLSUpdateResult{}, err
		}
		a.mu.Lock()
		if a.certReloader == reloader {
			a.activeCertFile = certPath
			a.activeKeyFile = keyPath
		}
		a.mu.Unlock()
		return api.PanelTLSUpdateResult{
			AppliedImmediately: true,
			RestartRequired:    false,
			Message:            "证书配置已保存并立即热重载生效",
			Status:             a.GetPanelTLSStatus(ctx),
		}, nil
	}

	if tlsActive != enabled {
		msg := "面板 HTTPS 配置已保存，请点击“重启面板服务”启用 HTTPS"
		if !enabled {
			msg = "面板 TLS 已关闭并保存，请点击“重启面板服务”切回 HTTP 模式"
		}
		return api.PanelTLSUpdateResult{
			AppliedImmediately: false,
			RestartRequired:    true,
			Message:            msg,
			Status:             a.GetPanelTLSStatus(ctx),
		}, nil
	}

	return api.PanelTLSUpdateResult{
		AppliedImmediately: true,
		RestartRequired:    false,
		Message:            "面板 TLS 路径已保存（当前仍为 HTTP 模式）",
		Status:             a.GetPanelTLSStatus(ctx),
	}, nil
}

// ReloadPanelTLS immediately reloads the active TLS certificate pair from disk.
func (a *MasterApp) ReloadPanelTLS(ctx context.Context) (api.PanelTLSStatus, error) {
	a.mu.Lock()
	reloader := a.certReloader
	tlsActive := a.tlsActive
	a.mu.Unlock()

	if !tlsActive || reloader == nil {
		return a.GetPanelTLSStatus(ctx), &api.SystemControlError{
			Status:  http.StatusBadRequest,
			Message: "当前面板未处于原生 HTTPS 模式，无需热重载证书",
		}
	}
	if _, err := reloader.ForceReload(); err != nil {
		return a.GetPanelTLSStatus(ctx), err
	}
	return a.GetPanelTLSStatus(ctx), nil
}

// ScheduleServerRestart triggers a graceful in-process HTTP/HTTPS listener restart after returning to the caller.
func (a *MasterApp) ScheduleServerRestart(ctx context.Context) (api.ServerRestartResult, error) {
	a.mu.Lock()
	if !a.started || a.shuttingDown || a.settingsRepo == nil || a.pump == nil {
		a.mu.Unlock()
		return api.ServerRestartResult{}, &api.SystemControlError{
			Status:  http.StatusConflict,
			Message: "面板服务正在停止或尚未启动",
		}
	}
	if strings.TrimSpace(a.opts.DesktopToken) != "" {
		a.mu.Unlock()
		return api.ServerRestartResult{}, &api.SystemControlError{
			Status:  http.StatusBadRequest,
			Message: "桌面客户端模式下不支持重启面板服务",
		}
	}
	if a.restarting {
		a.mu.Unlock()
		return api.ServerRestartResult{}, &api.SystemControlError{
			Status:  http.StatusConflict,
			Message: "面板服务正在重启中，请稍候",
		}
	}
	a.restarting = true
	settingsRepo := a.settingsRepo
	disabledByEnv := a.opts.DisableTLS
	envCert := strings.TrimSpace(a.opts.TLSCertFile)
	envKey := strings.TrimSpace(a.opts.TLSKeyFile)
	managedByEnv := !disabledByEnv && envCert != "" && envKey != ""
	reloadInterval := a.opts.TLSReloadInterval
	runCtx := a.runCtx
	logMgr := a.logMgr
	a.mu.Unlock()

	clearRestarting := func() {
		a.mu.Lock()
		a.restarting = false
		a.mu.Unlock()
	}

	var (
		targetEnabled bool
		targetCert    string
		targetKey     string
		reloader      *CertReloader
	)

	switch {
	case disabledByEnv:
		targetEnabled = false
	case managedByEnv:
		targetEnabled = true
		targetCert = envCert
		targetKey = envKey
	default:
		var stored PanelTLSConfig
		found, err := settingsRepo.GetJSON(ctx, repo.SettingsKeyPanelTLS, &stored)
		if err != nil {
			clearRestarting()
			return api.ServerRestartResult{}, fmt.Errorf("read panel TLS config before restart: %w", err)
		}
		if found && stored.Enabled {
			targetEnabled = true
			targetCert = strings.TrimSpace(stored.CertFile)
			targetKey = strings.TrimSpace(stored.KeyFile)
		}
	}

	if targetEnabled {
		r, err := NewCertReloader(targetCert, targetKey, reloadInterval, a.opts.Logger)
		if err != nil {
			clearRestarting()
			return api.ServerRestartResult{}, err
		}
		r.SetLogManager(logMgr)
		reloader = r
	}

	nextScheme := "http"
	if targetEnabled {
		nextScheme = "https"
	}

	a.mu.Lock()
	if !a.started || a.shuttingDown || a.pump == nil {
		a.restarting = false
		a.mu.Unlock()
		return api.ServerRestartResult{}, &api.SystemControlError{
			Status:  http.StatusConflict,
			Message: "面板服务正在停止或尚未启动",
		}
	}
	runCtx = a.runCtx
	a.restartWG.Add(1)
	a.mu.Unlock()

	go func() {
		defer a.restartWG.Done()
		select {
		case <-time.After(250 * time.Millisecond):
		case <-runCtx.Done():
			clearRestarting()
			return
		}
		a.swapHTTPServer(runCtx, targetEnabled, targetCert, targetKey, reloader)
	}()

	return api.ServerRestartResult{
		Restarting: true,
		NextScheme: nextScheme,
		TLSEnabled: targetEnabled,
		Message:    fmt.Sprintf("面板监听服务正在无缝重启并切换至 %s 模式", strings.ToUpper(nextScheme)),
	}, nil
}

func (a *MasterApp) swapHTTPServer(
	runCtx context.Context,
	targetEnabled bool,
	targetCert string,
	targetKey string,
	reloader *CertReloader,
) {
	a.mu.Lock()
	if !a.started || a.shuttingDown || a.pump == nil {
		a.restarting = false
		a.mu.Unlock()
		return
	}

	oldSrv := a.server
	oldChanLn := a.chanLn
	a.serverGen++
	if oldChanLn != nil {
		_ = oldChanLn.Close()
	}

	var tlsCfg *tls.Config
	if targetEnabled && reloader != nil {
		tlsCfg = reloader.TLSConfig()
		a.certReloader = reloader
		a.activeCertFile = targetCert
		a.activeKeyFile = targetKey
	} else {
		a.certReloader = nil
		a.activeCertFile = ""
		a.activeKeyFile = ""
	}
	a.tlsActive = targetEnabled
	a.startHTTPGenerationLocked(tlsCfg)
	a.restarting = false
	logMgr := a.logMgr
	a.mu.Unlock()

	mode := "http"
	if targetEnabled {
		mode = "https"
	}
	if logMgr != nil {
		logMgr.Module("cert").Info("http listener restarted", "op", "tls.listener_restart", "mode", mode)
	} else {
		logging.Module("cert").Info("http listener restarted", "op", "tls.listener_restart", "mode", mode)
	}

	if oldSrv != nil {
		oldSrv.SetKeepAlivesEnabled(false)
		drainCtx, cancel := context.WithTimeout(runCtx, 5*time.Second)
		defer cancel()
		if err := oldSrv.Shutdown(drainCtx); err != nil {
			_ = oldSrv.Close()
		}
	}
}

func canonicalPanelTLSPath(raw string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return ""
	}
	abs, err := filepath.Abs(cleaned)
	if err == nil {
		cleaned = abs
	}
	cleaned = filepath.Clean(cleaned)
	if resolved, rErr := filepath.EvalSymlinks(cleaned); rErr == nil && strings.TrimSpace(resolved) != "" {
		return filepath.Clean(resolved)
	}
	return cleaned
}

// IsPanelTLSUsingPaths reports whether either active/env Panel TLS or persisted settings references certFile/keyFile.
func (a *MasterApp) IsPanelTLSUsingPaths(certFile, keyFile string) (bool, string) {
	if a == nil {
		return false, ""
	}
	targetCert := canonicalPanelTLSPath(certFile)
	targetKey := canonicalPanelTLSPath(keyFile)
	if targetCert == "" && targetKey == "" {
		return false, ""
	}
	matchesPair := func(c, k string) bool {
		cc := canonicalPanelTLSPath(c)
		kk := canonicalPanelTLSPath(k)
		return (targetCert != "" && cc == targetCert) || (targetKey != "" && kk == targetKey)
	}

	a.mu.Lock()
	tlsActive := a.tlsActive
	activeCert := a.activeCertFile
	activeKey := a.activeKeyFile
	envCert := a.opts.TLSCertFile
	envKey := a.opts.TLSKeyFile
	settingsRepo := a.settingsRepo
	a.mu.Unlock()

	if (tlsActive && matchesPair(activeCert, activeKey)) ||
		(strings.TrimSpace(envCert) != "" && strings.TrimSpace(envKey) != "" && matchesPair(envCert, envKey)) {
		return true, "当前运行中"
	}

	if settingsRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var stored PanelTLSConfig
		if found, err := settingsRepo.GetJSON(ctx, repo.SettingsKeyPanelTLS, &stored); err == nil && found && stored.Enabled {
			if matchesPair(stored.CertFile, stored.KeyFile) {
				return true, "已持久化为面板下次启动配置"
			}
		}
	}
	return false, ""
}
