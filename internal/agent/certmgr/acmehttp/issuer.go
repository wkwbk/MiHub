package acmehttp

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr/internal/acmeproto"
	"github.com/wkwbk/MiHub/internal/agent/certmgr/store"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/netutil"
)

// Issuer obtains and renews TLS certificates on Workers via HTTP-01 (acme.sh or built-in ACME client).
type Issuer struct {
	Store        *store.Store
	ACMEBin      string
	DirectoryURL string
	HTTPAddr     string
	HTTPClient   *http.Client
}

// NewIssuer returns an HTTP-01 Issuer backed by st.
func NewIssuer(st *store.Store, httpAddr string) *Issuer {
	addr := strings.TrimSpace(httpAddr)
	if addr == "" {
		addr = ":80"
	}
	return &Issuer{
		Store:        st,
		DirectoryURL: acmeproto.DefaultLetsEncryptDirectory,
		HTTPAddr:     addr,
		HTTPClient:   netutil.NewPooledHTTPClient(30 * time.Second),
	}
}

func (i *Issuer) findAcmeSh() string {
	if strings.TrimSpace(i.ACMEBin) != "" {
		if p, err := exec.LookPath(i.ACMEBin); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("acme.sh"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidate := filepath.Join(home, ".acme.sh", "acme.sh")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func acmeShKeyLength(keyType string) string {
	switch keyType {
	case store.KeyTypeECDSAP384:
		return "ec-384"
	case store.KeyTypeRSA2048:
		return "2048"
	default:
		return "ec-256"
	}
}

func isECDSAKeyType(keyType string) bool {
	return keyType == store.KeyTypeECDSAP256 || keyType == store.KeyTypeECDSAP384
}

// Issue issues or renews a TLS certificate for domain using the default ECDSA P-256 key type.
func (i *Issuer) Issue(ctx context.Context, domain, email string, logFn func(string)) (*protocol.CertInfo, error) {
	return i.IssueWithKeyType(ctx, domain, email, store.KeyTypeECDSAP256, logFn)
}

// IssueWithKeyType issues or renews a TLS certificate for domain using acme.sh if present,
// or falls back to the built-in pure-Go RFC 8555 ACME HTTP-01 standalone client.
func (i *Issuer) IssueWithKeyType(ctx context.Context, domain, email, keyType string, logFn func(string)) (*protocol.CertInfo, error) {
	if i == nil || i.Store == nil {
		return nil, fmt.Errorf("certificate store unavailable")
	}
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := store.ValidateDomain(d); err != nil {
		return nil, err
	}
	normKeyType, err := store.NormalizeKeyType(keyType)
	if err != nil {
		return nil, err
	}
	if logFn == nil {
		logFn = func(string) {}
	}
	certFile, keyFile := i.Store.CertPaths(d)
	if err := os.MkdirAll(filepath.Dir(certFile), 0o755); err != nil {
		return nil, err
	}

	existingInfo, readErr := i.Store.ReadCertInfo(d)
	forceKeyChange := readErr == nil && existingInfo != nil && existingInfo.KeyType != "" && existingInfo.KeyType != normKeyType

	if acmeBin := i.findAcmeSh(); acmeBin != "" {
		logFn(fmt.Sprintf("[certmgr] issuing %s via acme.sh (%s, keyType=%s)", d, acmeBin, normKeyType))
		if err := i.issueWithAcmeSh(ctx, acmeBin, d, strings.TrimSpace(email), normKeyType, forceKeyChange, certFile, keyFile, logFn); err == nil {
			i.Store.ClearMasterManagedMarker(d)
			i.Store.InvalidateCache()
			return i.Store.ReadCertInfo(d)
		} else {
			logFn(fmt.Sprintf("[certmgr] acme.sh failed (%v); falling back to built-in ACME HTTP-01 client", err))
		}
	}

	logFn(fmt.Sprintf("[certmgr] issuing %s via built-in ACME v2 HTTP-01 (%s, keyType=%s)", d, i.DirectoryURL, normKeyType))
	if err := i.issueBuiltinHTTP01(ctx, d, strings.TrimSpace(email), normKeyType, logFn); err != nil {
		return nil, err
	}
	i.Store.ClearMasterManagedMarker(d)
	i.Store.InvalidateCache()
	return i.Store.ReadCertInfo(d)
}

func (i *Issuer) issueWithAcmeSh(ctx context.Context, acmeBin, domain, email, keyType string, forceKeyChange bool, certFile, keyFile string, logFn func(string)) error {
	issueCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	args := []string{"--issue", "-d", domain, "--standalone", "--server", "letsencrypt", "--keylength", acmeShKeyLength(keyType)}
	if forceKeyChange {
		args = append(args, "--force")
	}
	if email != "" {
		args = append(args, "--accountemail", email)
	}
	cmd := exec.CommandContext(issueCtx, acmeBin, args...)
	out, err := cmd.CombinedOutput()
	if len(out) > 0 {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if t := strings.TrimSpace(line); t != "" {
				logFn("[acme.sh] " + t)
			}
		}
	}
	// Exit code 2 means cert is already valid and skipped; still install/sync files
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 2 {
			return fmt.Errorf("acme.sh --issue: %w", err)
		}
	}

	installArgs := []string{"--install-cert", "-d", domain}
	if isECDSAKeyType(keyType) {
		installArgs = append(installArgs, "--ecc")
	}
	installArgs = append(installArgs,
		"--fullchain-file", certFile,
		"--key-file", keyFile,
	)
	installCmd := exec.CommandContext(issueCtx, acmeBin, installArgs...)
	iOut, iErr := installCmd.CombinedOutput()
	if len(iOut) > 0 {
		for _, line := range strings.Split(strings.TrimSpace(string(iOut)), "\n") {
			if t := strings.TrimSpace(line); t != "" {
				logFn("[acme.sh] " + t)
			}
		}
	}
	if iErr != nil {
		return fmt.Errorf("acme.sh --install-cert: %w", iErr)
	}
	return nil
}

func (i *Issuer) issueBuiltinHTTP01(ctx context.Context, domain, email, keyType string, logFn func(string)) error {
	ac, order, orderURL, thumbprint, err := acmeproto.StartOrder(ctx, i.Store, i.DirectoryURL, i.HTTPClient, []string{domain}, email)
	if err != nil {
		return err
	}

	var challengesMu sync.RWMutex
	challenges := make(map[string]string)
	addr := i.HTTPAddr
	if strings.TrimSpace(addr) == "" {
		addr = ":80"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to bind HTTP-01 challenge listener on %s (ensure port 80 is free/permitted): %w", addr, err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/acme-challenge/", func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.URL.Path, "/.well-known/acme-challenge/")
		challengesMu.RLock()
		val, ok := challenges[tok]
		challengesMu.RUnlock()
		if ok {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, val)
			return
		}
		http.NotFound(w, r)
	})
	challengeSrv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		_ = challengeSrv.Serve(ln)
	}()
	defer func() {
		_ = challengeSrv.Close()
	}()
	logFn(fmt.Sprintf("[certmgr] HTTP-01 challenge server listening on %s", ln.Addr().String()))

	for _, authzURL := range order.Authorizations {
		var az acmeproto.Authz
		if _, _, err := ac.PostJWS(ctx, authzURL, nil, false, &az); err != nil {
			return fmt.Errorf("fetch authz %s: %w", authzURL, err)
		}
		if az.Status == "valid" {
			continue
		}
		var httpChal *acmeproto.Challenge
		for idx := range az.Challenges {
			if az.Challenges[idx].Type == "http-01" {
				httpChal = &az.Challenges[idx]
				break
			}
		}
		if httpChal == nil {
			return fmt.Errorf("no http-01 challenge offered in %s", authzURL)
		}
		challengesMu.Lock()
		challenges[httpChal.Token] = httpChal.Token + "." + thumbprint
		challengesMu.Unlock()

		if _, _, err := ac.PostJWS(ctx, httpChal.URL, map[string]any{}, false, nil); err != nil {
			return fmt.Errorf("trigger http-01 challenge: %w", err)
		}

		if err := ac.PollStatus(ctx, authzURL, func(s string) bool { return s == "valid" }, "authz"); err != nil {
			return err
		}
	}

	return ac.FinalizeAndSaveCert(ctx, i.Store, order, orderURL, domain, []string{domain}, keyType, logFn)
}

// RenewDueCerts checks all managed certificates and renews any with DaysLeft <= thresholdDays.
func (i *Issuer) RenewDueCerts(ctx context.Context, thresholdDays int, logFn func(string)) (int, []error) {
	if i == nil || i.Store == nil {
		return 0, nil
	}
	if thresholdDays <= 0 {
		thresholdDays = 30
	}
	i.Store.InvalidateCache()
	certs := i.Store.ListCerts()
	renewed := 0
	var errs []error
	for _, c := range certs {
		if c.DaysLeft > thresholdDays {
			continue
		}
		if i.Store.IsMasterManaged(c.Domain) {
			if logFn != nil {
				logFn(fmt.Sprintf("[certmgr] skipping master-managed/wildcard cert %s during worker HTTP-01 auto-renew", c.Domain))
			}
			continue
		}
		keyType, normErr := store.NormalizeKeyType(c.KeyType)
		if normErr != nil {
			keyType = store.KeyTypeECDSAP256
		}
		if _, err := i.IssueWithKeyType(ctx, c.Domain, "", keyType, logFn); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Domain, err))
			continue
		}
		renewed++
	}
	if renewed > 0 {
		i.Store.InvalidateCache()
	}
	return renewed, errs
}
