package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/logging"
)

func extractBearerHeader(authHeader string) string {
	parts := strings.Fields(strings.TrimSpace(authHeader))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return strings.TrimSpace(parts[1])
	}
	return ""
}

func (w *workerRuntime) buildListenHandler(rootCtx context.Context) (http.Handler, func()) {
	wsPath := strings.TrimSpace(w.cfg.WSPath)
	if wsPath == "" {
		wsPath = "/ws"
	}
	if !strings.HasPrefix(wsPath, "/") {
		wsPath = "/" + wsPath
	}
	expectedToken := strings.TrimSpace(w.cfg.Token)

	var (
		sessionMu    sync.Mutex
		activeCancel context.CancelFunc
		activeDone   chan struct{}
	)

	stopActiveSession := func() {
		sessionMu.Lock()
		prevCancel := activeCancel
		prevDone := activeDone
		sessionMu.Unlock()
		if prevCancel != nil {
			prevCancel()
		}
		if prevDone != nil {
			select {
			case <-prevDone:
			case <-time.After(3 * time.Second):
			}
		}
	}

	handler := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		// Anti-probing: return plain 404 for wrong path, non-GET, missing Upgrade, or bad token.
		if r.Method != http.MethodGet ||
			r.URL.Path != wsPath ||
			!strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
			http.NotFound(rw, r)
			return
		}
		got := extractBearerHeader(r.Header.Get("Authorization"))
		if expectedToken == "" || len(got) != len(expectedToken) || subtle.ConstantTimeCompare([]byte(got), []byte(expectedToken)) != 1 {
			http.NotFound(rw, r)
			return
		}

		rc := http.NewResponseController(rw)
		_ = rc.SetReadDeadline(time.Time{})
		_ = rc.SetWriteDeadline(time.Time{})

		conn, err := websocket.Accept(rw, r, &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		})
		if err != nil {
			return
		}

		sessCtx, sessCancel := context.WithCancel(rootCtx)
		done := make(chan struct{})

		sessionMu.Lock()
		prevCancel := activeCancel
		prevDone := activeDone
		activeCancel = sessCancel
		activeDone = done
		sessionMu.Unlock()

		defer func() {
			sessCancel()
			close(done)
			sessionMu.Lock()
			if activeDone == done {
				activeCancel = nil
				activeDone = nil
			}
			sessionMu.Unlock()
		}()

		if prevCancel != nil {
			prevCancel()
		}
		if prevDone != nil {
			prevWaitTimer := time.NewTimer(3 * time.Second)
			select {
			case <-prevDone:
			case <-sessCtx.Done():
				prevWaitTimer.Stop()
				_ = conn.CloseNow()
				return
			case <-prevWaitTimer.C:
			}
			prevWaitTimer.Stop()
		}
		if sessCtx.Err() != nil {
			_ = conn.CloseNow()
			return
		}

		if err := w.runSession(sessCtx, conn, nil); err != nil && !errors.Is(err, context.Canceled) && rootCtx.Err() == nil {
			logging.L(sessCtx, "worker").WarnContext(sessCtx, "worker listen ws session closed", "op", "worker.ws_listen_close", "err", err.Error())
		}
	})

	return handler, stopActiveSession
}

func (w *workerRuntime) runListenServer(ctx context.Context) error {
	listenAddr := strings.TrimSpace(w.cfg.ListenAddr)
	if listenAddr == "" {
		return fmt.Errorf("listen address is required in listen mode")
	}
	certFile := strings.TrimSpace(w.cfg.TLSCert)
	keyFile := strings.TrimSpace(w.cfg.TLSKey)
	if (certFile == "") != (keyFile == "") {
		return fmt.Errorf("both --tls-cert and --tls-key must be provided together")
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", listenAddr, err)
	}
	return w.runListenOnListener(ctx, ln)
}

func (w *workerRuntime) resolveListenTLS(ctx context.Context) (tlsCfg *tls.Config, tlsMode string, fingerprint string, err error) {
	certFile := strings.TrimSpace(w.cfg.TLSCert)
	keyFile := strings.TrimSpace(w.cfg.TLSKey)
	if (certFile == "") != (keyFile == "") {
		return nil, "", "", fmt.Errorf("both --tls-cert and --tls-key must be provided together")
	}
	if certFile != "" {
		cfg, fp, loadErr := newReloadingTLSConfig(certFile, keyFile)
		if loadErr != nil {
			return nil, "", "", loadErr
		}
		return cfg, "file", fp, nil
	}

	if domain := strings.TrimSpace(w.cfg.TLSDomain); domain != "" {
		if w.certStore == nil || w.certIssuer == nil {
			return nil, "", "", fmt.Errorf("--tls-domain requires certificate manager")
		}
		info, readErr := w.certStore.ReadCertInfo(domain)
		if readErr != nil || info == nil || info.DaysLeft <= 30 {
			w.logf("[worker] issuing/renewing ACME TLS certificate for %s...", domain)
			issueCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			_, issueErr := w.certIssuer.Issue(issueCtx, domain, "", w.ringLog.AppendLine)
			cancel()
			if issueErr != nil {
				return nil, "", "", fmt.Errorf("auto-issue TLS cert for %s: %w", domain, issueErr)
			}
		}
		cPath, kPath := w.certStore.CertPaths(domain)
		cfg, fp, loadErr := newReloadingTLSConfig(cPath, kPath)
		if loadErr != nil {
			return nil, "", "", fmt.Errorf("load ACME cert for %s: %w", domain, loadErr)
		}
		return cfg, "acme(" + domain + ")", fp, nil
	}

	if w.cfg.TLSSelfSigned {
		cPath, kPath, _, genErr := ensureSelfSignedWSCert(w.cfg.CertsDir, w.cfg.PublicHost)
		if genErr != nil {
			return nil, "", "", genErr
		}
		cfg, fp, loadErr := newReloadingTLSConfig(cPath, kPath)
		if loadErr != nil {
			return nil, "", "", loadErr
		}
		return cfg, "self-signed", fp, nil
	}

	return nil, "none", "", nil
}

func (w *workerRuntime) runListenOnListener(ctx context.Context, ln net.Listener) error {
	if strings.TrimSpace(w.cfg.Token) == "" {
		_ = ln.Close()
		return errors.New("worker listen mode requires a non-empty token (MIHUB_WORKER_TOKEN)")
	}
	tlsCfg, tlsMode, fp, err := w.resolveListenTLS(ctx)
	if err != nil {
		_ = ln.Close()
		return err
	}

	handler, stopActiveSession := w.buildListenHandler(ctx)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       0,
		WriteTimeout:      0,
		TLSConfig:         tlsCfg,
	}

	if w.listenReadyCh != nil {
		select {
		case w.listenReadyCh <- ln.Addr().String():
		default:
		}
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if tlsCfg != nil {
			serveErrCh <- srv.Serve(tls.NewListener(ln, tlsCfg))
		} else {
			serveErrCh <- srv.Serve(ln)
		}
	}()

	wsPath := strings.TrimSpace(w.cfg.WSPath)
	if wsPath == "" {
		wsPath = "/ws"
	}
	if !strings.HasPrefix(wsPath, "/") {
		wsPath = "/" + wsPath
	}
	if fp != "" {
		logging.L(ctx, "worker").InfoContext(ctx, "worker listen ws started", "op", "worker.ws_listen", "addr", ln.Addr().String(), "path", wsPath, "tls", tlsMode, "sha256", fp)
	} else {
		logging.L(ctx, "worker").InfoContext(ctx, "worker listen ws started", "op", "worker.ws_listen", "addr", ln.Addr().String(), "path", wsPath, "tls", tlsMode)
	}

	select {
	case <-ctx.Done():
		stopActiveSession()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(shutCtx)
		cancel()
		_ = srv.Close()
		<-serveErrCh
		return nil
	case err := <-serveErrCh:
		stopActiveSession()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
