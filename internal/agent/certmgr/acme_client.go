package certmgr

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

// DNS01Provider provisions temporary TXT records for ACME DNS-01 challenges.
type DNS01Provider interface {
	PresentTXT(ctx context.Context, domain, fqdn, value string) (cleanup func(context.Context) error, err error)
}

// DNS01RecordName returns the _acme-challenge FQDN for a single or wildcard domain.
func DNS01RecordName(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	d = strings.TrimSuffix(d, ".")
	d = strings.TrimPrefix(d, "*.")
	return "_acme-challenge." + d
}

// DNS01ChallengeValue computes base64url(sha256(token + "." + thumbprint)) per RFC 8555 Section 8.4.
func DNS01ChallengeValue(token, thumbprint string) string {
	keyAuth := token + "." + thumbprint
	sum := sha256.Sum256([]byte(keyAuth))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type acmeDirectory struct {
	NewNonce   string `json:"newNonce"`
	NewAccount string `json:"newAccount"`
	NewOrder   string `json:"newOrder"`
}

type acmeOrder struct {
	Status         string   `json:"status"`
	Authorizations []string `json:"authorizations"`
	Finalize       string   `json:"finalize"`
	Certificate    string   `json:"certificate"`
	Error          any      `json:"error,omitempty"`
}

type acmeAuthz struct {
	Status     string `json:"status"`
	Identifier struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	} `json:"identifier"`
	Challenges []acmeChallenge `json:"challenges"`
}

type acmeChallenge struct {
	Type   string `json:"type"`
	URL    string `json:"url"`
	Token  string `json:"token"`
	Status string `json:"status"`
	Error  any    `json:"error,omitempty"`
}

type acmeClient struct {
	httpClient *http.Client
	acctKey    *ecdsa.PrivateKey
	kid        string
	nonce      string
	dir        acmeDirectory
}

func (m *Manager) loadOrCreateAccountKey() (*ecdsa.PrivateKey, error) {
	if err := os.MkdirAll(m.CertsDir, 0o755); err != nil {
		return nil, err
	}
	acctPath := filepath.Join(m.CertsDir, "_acme_account.pem")
	if raw, err := os.ReadFile(acctPath); err == nil {
		if block, _ := pem.Decode(raw); block != nil {
			if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
				return key, nil
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	tmp := acctPath + ".tmp"
	if err := os.WriteFile(tmp, pemData, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, acctPath); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	return key, nil
}

func jwkMapAndThumbprint(pub *ecdsa.PublicKey) (map[string]string, string) {
	xBytes := make([]byte, 32)
	yBytes := make([]byte, 32)
	pub.X.FillBytes(xBytes)
	pub.Y.FillBytes(yBytes)
	xb := base64.RawURLEncoding.EncodeToString(xBytes)
	yb := base64.RawURLEncoding.EncodeToString(yBytes)
	jwk := map[string]string{
		"crv": "P-256",
		"kty": "EC",
		"x":   xb,
		"y":   yb,
	}
	// RFC 7638 canonical JSON key order: crv, kty, x, y
	canonical := fmt.Sprintf(`{"crv":"P-256","kty":"EC","x":%q,"y":%q}`, xb, yb)
	sum := sha256.Sum256([]byte(canonical))
	return jwk, base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c *acmeClient) refreshNonce(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.dir.NewNonce, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if n := strings.TrimSpace(resp.Header.Get("Replay-Nonce")); n != "" {
		c.nonce = n
		return nil
	}
	return fmt.Errorf("ACME server returned empty Replay-Nonce from %s", c.dir.NewNonce)
}

func (c *acmeClient) postJWS(ctx context.Context, targetURL string, payload any, useJWK bool, out any) (http.Header, int, error) {
	var payloadJSON []byte
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		payloadJSON = b
	}

	for attempt := 0; attempt < 3; attempt++ {
		if c.nonce == "" {
			if err := c.refreshNonce(ctx); err != nil {
				return nil, 0, err
			}
		}

		hdr := map[string]any{
			"alg":   "ES256",
			"nonce": c.nonce,
			"url":   targetURL,
		}
		if useJWK {
			jwk, _ := jwkMapAndThumbprint(&c.acctKey.PublicKey)
			hdr["jwk"] = jwk
		} else {
			hdr["kid"] = c.kid
		}
		hdrRaw, _ := json.Marshal(hdr)
		protB64 := base64.RawURLEncoding.EncodeToString(hdrRaw)
		payB64 := ""
		if len(payloadJSON) > 0 {
			payB64 = base64.RawURLEncoding.EncodeToString(payloadJSON)
		}

		signingInput := protB64 + "." + payB64
		digest := sha256.Sum256([]byte(signingInput))
		r, s, err := ecdsa.Sign(rand.Reader, c.acctKey, digest[:])
		if err != nil {
			return nil, 0, err
		}
		sig := make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])

		envelope, _ := json.Marshal(map[string]string{
			"protected": protB64,
			"payload":   payB64,
			"signature": base64.RawURLEncoding.EncodeToString(sig),
		})

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(envelope))
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Content-Type", "application/jose+json")
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, 0, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		if nextNonce := strings.TrimSpace(resp.Header.Get("Replay-Nonce")); nextNonce != "" {
			c.nonce = nextNonce
		} else {
			c.nonce = ""
		}
		if readErr != nil {
			return nil, 0, readErr
		}

		if resp.StatusCode == http.StatusBadRequest && strings.Contains(string(body), "badNonce") {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return resp.Header, resp.StatusCode, fmt.Errorf("ACME POST %s HTTP %d: %s", targetURL, resp.StatusCode, strings.TrimSpace(string(body)))
		}
		if out != nil && len(body) > 0 {
			if err := json.Unmarshal(body, out); err != nil {
				return resp.Header, resp.StatusCode, fmt.Errorf("decode ACME response from %s: %w", targetURL, err)
			}
		}
		return resp.Header, resp.StatusCode, nil
	}
	return nil, 0, fmt.Errorf("ACME request to %s failed after badNonce retries", targetURL)
}

func (m *Manager) startACMEOrder(ctx context.Context, domain, email string) (*acmeClient, acmeOrder, string, string, error) {
	dirURL := strings.TrimSpace(m.DirectoryURL)
	if dirURL == "" {
		dirURL = DefaultLetsEncryptDirectory
	}
	clientHTTP := m.HTTPClient
	if clientHTTP == nil {
		clientHTTP = &http.Client{Timeout: 30 * time.Second}
	}

	reqDir, err := http.NewRequestWithContext(ctx, http.MethodGet, dirURL, nil)
	if err != nil {
		return nil, acmeOrder{}, "", "", err
	}
	respDir, err := clientHTTP.Do(reqDir)
	if err != nil {
		return nil, acmeOrder{}, "", "", fmt.Errorf("fetch ACME directory %s: %w", dirURL, err)
	}
	var dir acmeDirectory
	err = json.NewDecoder(io.LimitReader(respDir.Body, 1<<20)).Decode(&dir)
	_ = respDir.Body.Close()
	if err != nil || dir.NewNonce == "" || dir.NewAccount == "" || dir.NewOrder == "" {
		return nil, acmeOrder{}, "", "", fmt.Errorf("invalid ACME directory from %s: %v", dirURL, err)
	}

	acctKey, err := m.loadOrCreateAccountKey()
	if err != nil {
		return nil, acmeOrder{}, "", "", err
	}
	ac := &acmeClient{
		httpClient: clientHTTP,
		acctKey:    acctKey,
		dir:        dir,
	}

	acctPayload := map[string]any{
		"termsOfServiceAgreed": true,
	}
	if email != "" {
		acctPayload["contact"] = []string{"mailto:" + email}
	}
	hdr, _, err := ac.postJWS(ctx, dir.NewAccount, acctPayload, true, nil)
	if err != nil {
		return nil, acmeOrder{}, "", "", fmt.Errorf("ACME newAccount: %w", err)
	}
	ac.kid = strings.TrimSpace(hdr.Get("Location"))
	if ac.kid == "" {
		return nil, acmeOrder{}, "", "", fmt.Errorf("ACME newAccount missing Location header")
	}

	orderPayload := map[string]any{
		"identifiers": []map[string]string{{"type": "dns", "value": domain}},
	}
	var order acmeOrder
	orderHdr, _, err := ac.postJWS(ctx, dir.NewOrder, orderPayload, false, &order)
	if err != nil {
		return nil, acmeOrder{}, "", "", fmt.Errorf("ACME newOrder: %w", err)
	}
	orderURL := strings.TrimSpace(orderHdr.Get("Location"))
	_, thumbprint := jwkMapAndThumbprint(&acctKey.PublicKey)
	return ac, order, orderURL, thumbprint, nil
}

func (m *Manager) finalizeAndSaveCert(ctx context.Context, ac *acmeClient, order acmeOrder, orderURL, domain string, logFn func(string)) error {
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: domain},
		DNSNames: []string{domain},
	}, leafKey)
	if err != nil {
		return err
	}

	var finOrder acmeOrder
	if _, _, err := ac.postJWS(ctx, order.Finalize, map[string]string{
		"csr": base64.RawURLEncoding.EncodeToString(csrDER),
	}, false, &finOrder); err != nil {
		return fmt.Errorf("ACME finalize: %w", err)
	}

	if finOrder.Status != "valid" || finOrder.Certificate == "" {
		if orderURL == "" {
			return fmt.Errorf("ACME order pending without Location header")
		}
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			if _, _, err := ac.postJWS(ctx, orderURL, nil, false, &finOrder); err != nil {
				return fmt.Errorf("poll order: %w", err)
			}
			if finOrder.Status == "valid" && finOrder.Certificate != "" {
				break
			}
			if finOrder.Status == "invalid" {
				return fmt.Errorf("ACME order invalid: %v", finOrder.Error)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(1200 * time.Millisecond):
			}
		}
	}
	if finOrder.Certificate == "" {
		return fmt.Errorf("ACME order finished without certificate URL (status=%s)", finOrder.Status)
	}

	_, _, certBytes, err := ac.postRawJWS(ctx, finOrder.Certificate)
	if err != nil {
		return fmt.Errorf("download certificate chain: %w", err)
	}

	leafDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		return err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: leafDER})

	certFile, keyFile := m.CertPaths(domain)
	if err := atomicWriteFile(keyFile, keyPEM, 0o600); err != nil {
		return err
	}
	if err := atomicWriteFile(certFile, certBytes, 0o644); err != nil {
		return err
	}
	m.InvalidateCache()
	logFn(fmt.Sprintf("[certmgr] issued certificate saved to %s", certFile))
	return nil
}

func (m *Manager) issueBuiltinACME(ctx context.Context, domain, email string, logFn func(string)) error {
	ac, order, orderURL, thumbprint, err := m.startACMEOrder(ctx, domain, email)
	if err != nil {
		return err
	}

	// Start temporary HTTP-01 challenge listener only for the authorization phase
	var challengesMu sync.RWMutex
	challenges := make(map[string]string)
	ln, err := net.Listen("tcp", m.HTTPAddr)
	if err != nil {
		return fmt.Errorf("failed to bind HTTP-01 challenge listener on %s (ensure port 80 is free/permitted): %w", m.HTTPAddr, err)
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
		var az acmeAuthz
		if _, _, err := ac.postJWS(ctx, authzURL, nil, false, &az); err != nil {
			return fmt.Errorf("fetch authz %s: %w", authzURL, err)
		}
		if az.Status == "valid" {
			continue
		}
		var httpChal *acmeChallenge
		for i := range az.Challenges {
			if az.Challenges[i].Type == "http-01" {
				httpChal = &az.Challenges[i]
				break
			}
		}
		if httpChal == nil {
			return fmt.Errorf("no http-01 challenge offered in %s", authzURL)
		}
		challengesMu.Lock()
		challenges[httpChal.Token] = httpChal.Token + "." + thumbprint
		challengesMu.Unlock()

		if _, _, err := ac.postJWS(ctx, httpChal.URL, map[string]any{}, false, nil); err != nil {
			return fmt.Errorf("trigger http-01 challenge: %w", err)
		}

		if err := ac.pollStatus(ctx, authzURL, func(s string) bool { return s == "valid" }, "authz"); err != nil {
			return err
		}
	}

	return m.finalizeAndSaveCert(ctx, ac, order, orderURL, domain, logFn)
}

// IssueCertDNS01 issues or renews a single or wildcard TLS certificate via ACME DNS-01.
func (m *Manager) IssueCertDNS01(ctx context.Context, domain, email string, dnsProvider DNS01Provider, logFn func(string)) (*protocol.CertInfo, error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return nil, err
	}
	if dnsProvider == nil {
		return nil, fmt.Errorf("dnsProvider is required for DNS-01 issuance")
	}
	if logFn == nil {
		logFn = func(string) {}
	}
	logFn(fmt.Sprintf("[certmgr] issuing %s via ACME v2 DNS-01", d))

	ac, order, orderURL, thumbprint, err := m.startACMEOrder(ctx, d, strings.TrimSpace(email))
	if err != nil {
		return nil, err
	}

	waitDur := m.DNSPropagationWait
	if waitDur == 0 {
		waitDur = 15 * time.Second
	}

	for _, authzURL := range order.Authorizations {
		var az acmeAuthz
		if _, _, err := ac.postJWS(ctx, authzURL, nil, false, &az); err != nil {
			return nil, fmt.Errorf("fetch authz %s: %w", authzURL, err)
		}
		if az.Status == "valid" {
			continue
		}
		var dnsChal *acmeChallenge
		for i := range az.Challenges {
			if az.Challenges[i].Type == "dns-01" {
				dnsChal = &az.Challenges[i]
				break
			}
		}
		if dnsChal == nil {
			return nil, fmt.Errorf("no dns-01 challenge offered in %s", authzURL)
		}

		ident := strings.TrimSpace(az.Identifier.Value)
		if ident == "" {
			ident = d
		}
		fqdn := DNS01RecordName(ident)
		txtVal := DNS01ChallengeValue(dnsChal.Token, thumbprint)

		cleanup, err := dnsProvider.PresentTXT(ctx, ident, fqdn, txtVal)
		if err != nil {
			return nil, fmt.Errorf("create DNS-01 TXT record %s: %w", fqdn, err)
		}
		logFn(fmt.Sprintf("[certmgr] created DNS-01 TXT %s", fqdn))

		if err := func() error {
			if cleanup != nil {
				defer func() {
					cleanCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					if cErr := cleanup(cleanCtx); cErr != nil {
						logFn(fmt.Sprintf("[certmgr] warn: failed to clean DNS-01 TXT %s: %v", fqdn, cErr))
					} else {
						logFn(fmt.Sprintf("[certmgr] cleaned DNS-01 TXT %s", fqdn))
					}
				}()
			}

			if waitDur > 0 {
				logFn(fmt.Sprintf("[certmgr] waiting %s for DNS propagation...", waitDur))
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(waitDur):
				}
			}

			if _, _, err := ac.postJWS(ctx, dnsChal.URL, map[string]any{}, false, nil); err != nil {
				return fmt.Errorf("trigger dns-01 challenge: %w", err)
			}

			return ac.pollStatus(ctx, authzURL, func(s string) bool { return s == "valid" }, "authz")
		}(); err != nil {
			return nil, err
		}
	}

	if err := m.finalizeAndSaveCert(ctx, ac, order, orderURL, d, logFn); err != nil {
		return nil, err
	}
	return m.ReadCertInfo(d)
}

func (c *acmeClient) pollStatus(ctx context.Context, targetURL string, isDone func(string) bool, label string) error {
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		var az acmeAuthz
		if _, _, err := c.postJWS(ctx, targetURL, nil, false, &az); err != nil {
			return fmt.Errorf("poll %s %s: %w", label, targetURL, err)
		}
		if isDone(az.Status) {
			return nil
		}
		if az.Status == "invalid" {
			return fmt.Errorf("ACME %s failed validation (status=invalid)", label)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1200 * time.Millisecond):
		}
	}
	return fmt.Errorf("ACME %s polling timed out", label)
}

func (c *acmeClient) postRawJWS(ctx context.Context, targetURL string) (http.Header, int, []byte, error) {
	if c.nonce == "" {
		if err := c.refreshNonce(ctx); err != nil {
			return nil, 0, nil, err
		}
	}
	hdr, _ := json.Marshal(map[string]any{
		"alg":   "ES256",
		"nonce": c.nonce,
		"url":   targetURL,
		"kid":   c.kid,
	})
	protB64 := base64.RawURLEncoding.EncodeToString(hdr)
	digest := sha256.Sum256([]byte(protB64 + "."))
	r, s, err := ecdsa.Sign(rand.Reader, c.acctKey, digest[:])
	if err != nil {
		return nil, 0, nil, err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	envelope, _ := json.Marshal(map[string]string{
		"protected": protB64,
		"payload":   "",
		"signature": base64.RawURLEncoding.EncodeToString(sig),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(envelope))
	if err != nil {
		return nil, 0, nil, err
	}
	req.Header.Set("Content-Type", "application/jose+json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if nextNonce := strings.TrimSpace(resp.Header.Get("Replay-Nonce")); nextNonce != "" {
		c.nonce = nextNonce
	}
	if err != nil {
		return resp.Header, resp.StatusCode, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.Header, resp.StatusCode, nil, fmt.Errorf("HTTP %d downloading certificate: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return resp.Header, resp.StatusCode, body, nil
}

func atomicWriteFile(path string, content []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, content, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
