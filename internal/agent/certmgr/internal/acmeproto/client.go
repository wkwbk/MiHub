package acmeproto

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr/store"
	"github.com/wkwbk/MiHub/internal/netutil"
)

// DefaultLetsEncryptDirectory is the production ACME v2 directory URL for Let's Encrypt.
const DefaultLetsEncryptDirectory = "https://acme-v02.api.letsencrypt.org/directory"

type Directory struct {
	NewNonce   string `json:"newNonce"`
	NewAccount string `json:"newAccount"`
	NewOrder   string `json:"newOrder"`
}

type Order struct {
	Status         string       `json:"status"`
	Authorizations []string     `json:"authorizations"`
	Finalize       string       `json:"finalize"`
	Certificate    string       `json:"certificate"`
	Error          any          `json:"error,omitempty"`
	Identifiers    []Identifier `json:"identifiers,omitempty"`
}

type Identifier struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type Authz struct {
	Status     string      `json:"status"`
	Identifier Identifier  `json:"identifier"`
	Challenges []Challenge `json:"challenges"`
}

type Challenge struct {
	Type  string          `json:"type"`
	URL   string          `json:"url"`
	Token string          `json:"token"`
	Error *acmeProblemDoc `json:"error,omitempty"`
}

type acmeProblemSubproblem struct {
	Type   string `json:"type"`
	Detail string `json:"detail"`
}

type acmeProblemDoc struct {
	Type        string                  `json:"type"`
	Detail      string                  `json:"detail"`
	Status      int                     `json:"status"`
	Subproblems []acmeProblemSubproblem `json:"subproblems,omitempty"`
}

// ACMEError represents a parsed RFC 7807 / RFC 8555 error response from an ACME server.
type ACMEError struct {
	StatusCode int
	Type       string
	Detail     string
	URL        string
	RawBody    string
}

func collapseSingleLine(s string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(s), " ")
	if maxRunes > 0 {
		runes := []rune(collapsed)
		if len(runes) > maxRunes {
			return string(runes[:maxRunes]) + "..."
		}
	}
	return collapsed
}

func shortACMEType(raw string) string {
	t := strings.TrimSpace(raw)
	t = strings.TrimPrefix(t, "urn:ietf:params:acme:error:")
	return collapseSingleLine(t, 80)
}

func parseACMEError(statusCode int, targetURL string, body []byte) *ACMEError {
	raw := collapseSingleLine(string(body), 300)
	ae := &ACMEError{
		StatusCode: statusCode,
		URL:        strings.TrimSpace(targetURL),
		RawBody:    raw,
	}
	var doc acmeProblemDoc
	if len(bytes.TrimSpace(body)) > 0 && json.Unmarshal(body, &doc) == nil && (doc.Type != "" || doc.Detail != "" || len(doc.Subproblems) > 0) {
		if doc.Status > 0 && ae.StatusCode == 0 {
			ae.StatusCode = doc.Status
		}
		ae.Type = shortACMEType(doc.Type)
		detail := collapseSingleLine(doc.Detail, 300)
		if len(doc.Subproblems) > 0 {
			var subs []string
			for _, sp := range doc.Subproblems {
				if d := collapseSingleLine(sp.Detail, 160); d != "" {
					if st := shortACMEType(sp.Type); st != "" {
						subs = append(subs, st+": "+d)
					} else {
						subs = append(subs, d)
					}
				}
			}
			if len(subs) > 0 {
				if detail != "" {
					detail += " (" + strings.Join(subs, "; ") + ")"
				} else {
					detail = strings.Join(subs, "; ")
				}
			}
		}
		ae.Detail = detail
	}
	return ae
}

// Error returns a concise single-line summary of the ACME error.
func (e *ACMEError) Error() string {
	if e == nil {
		return ""
	}
	typePart := ""
	if e.Type != "" {
		typePart = " (" + e.Type + ")"
	}
	msg := e.Detail
	if msg == "" {
		msg = e.RawBody
	}
	if msg == "" {
		return fmt.Sprintf("ACME HTTP %d%s from %s", e.StatusCode, typePart, e.URL)
	}
	return fmt.Sprintf("ACME HTTP %d%s: %s", e.StatusCode, typePart, msg)
}

// IsClientError reports whether the ACME server rejected the request with a 4xx status.
func (e *ACMEError) IsClientError() bool {
	return e != nil && e.StatusCode >= 400 && e.StatusCode < 500
}

// ErrorDetail returns the single-line ACME detail message, falling back to Error().
func (e *ACMEError) ErrorDetail() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return e.Detail
	}
	return e.Error()
}

// Client implements RFC 8555 ACME v2 JWS requests and badNonce retry handling.
type Client struct {
	httpClient *http.Client
	acctKey    *ecdsa.PrivateKey
	kid        string
	nonce      string
	dir        Directory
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

func (c *Client) refreshNonce(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.dir.NewNonce, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if n := strings.TrimSpace(resp.Header.Get("Replay-Nonce")); n != "" {
		c.nonce = n
		return nil
	}
	return fmt.Errorf("ACME server returned empty Replay-Nonce from %s", c.dir.NewNonce)
}

// PostJWS sends an authenticated ACME request and automatically retries on badNonce.
func (c *Client) PostJWS(ctx context.Context, targetURL string, payload any, useJWK bool, out any) (http.Header, int, error) {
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
		hdrBytes, _ := json.Marshal(hdr)
		protB64 := base64.RawURLEncoding.EncodeToString(hdrBytes)
		payB64 := ""
		if payload != nil {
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
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()

		if nextNonce := strings.TrimSpace(resp.Header.Get("Replay-Nonce")); nextNonce != "" {
			c.nonce = nextNonce
		} else {
			c.nonce = ""
		}
		if readErr != nil {
			return resp.Header, resp.StatusCode, readErr
		}
		if resp.StatusCode == http.StatusBadRequest && strings.Contains(string(body), "badNonce") {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return resp.Header, resp.StatusCode, parseACMEError(resp.StatusCode, targetURL, body)
		}
		if out != nil && len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, out); err != nil {
				return resp.Header, resp.StatusCode, fmt.Errorf("decode ACME response: %w", err)
			}
		}
		return resp.Header, resp.StatusCode, nil
	}
	return nil, 0, fmt.Errorf("ACME request to %s failed after badNonce retries", targetURL)
}

func (c *Client) postRawJWS(ctx context.Context, targetURL string) (http.Header, int, []byte, error) {
	for attempt := 0; attempt < 3; attempt++ {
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
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		if nextNonce := strings.TrimSpace(resp.Header.Get("Replay-Nonce")); nextNonce != "" {
			c.nonce = nextNonce
		} else {
			c.nonce = ""
		}
		if readErr != nil {
			return resp.Header, resp.StatusCode, nil, readErr
		}
		if resp.StatusCode == http.StatusBadRequest && strings.Contains(string(body), "badNonce") {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return resp.Header, resp.StatusCode, nil, parseACMEError(resp.StatusCode, targetURL, body)
		}
		return resp.Header, resp.StatusCode, body, nil
	}
	return nil, 0, nil, fmt.Errorf("ACME certificate request to %s failed after badNonce retries", targetURL)
}

// PollStatus polls an ACME authz resource until isDone returns true or it enters status "invalid".
func (c *Client) PollStatus(ctx context.Context, targetURL string, isDone func(string) bool, label string) error {
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		var az Authz
		if _, _, err := c.PostJWS(ctx, targetURL, nil, false, &az); err != nil {
			return fmt.Errorf("poll %s %s: %w", label, targetURL, err)
		}
		if isDone(az.Status) {
			return nil
		}
		if az.Status == "invalid" {
			for _, ch := range az.Challenges {
				if ch.Error != nil && (ch.Error.Detail != "" || ch.Error.Type != "") {
					statusCode := ch.Error.Status
					if statusCode == 0 {
						statusCode = http.StatusBadRequest
					}
					return &ACMEError{
						StatusCode: statusCode,
						Type:       shortACMEType(ch.Error.Type),
						Detail:     collapseSingleLine(ch.Error.Detail, 300),
						URL:        targetURL,
					}
				}
			}
			return fmt.Errorf("ACME %s validation failed (status=invalid)", label)
		}
		timer := time.NewTimer(1200 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return fmt.Errorf("ACME %s polling timed out", label)
}

// StartOrder initializes an ACME Client, registers the account, creates a new order, and returns the order, Location URL, and JWK thumbprint.
func StartOrder(ctx context.Context, st *store.Store, directoryURL string, httpClient *http.Client, domains []string, email string) (*Client, Order, string, string, error) {
	if len(domains) == 0 {
		return nil, Order{}, "", "", fmt.Errorf("at least one domain is required")
	}
	acctKey, err := st.LoadOrCreateAccountKey()
	if err != nil {
		return nil, Order{}, "", "", err
	}
	hc := httpClient
	if hc == nil {
		hc = netutil.NewPooledHTTPClient(30 * time.Second)
	}
	dirURL := strings.TrimSpace(directoryURL)
	if dirURL == "" {
		dirURL = DefaultLetsEncryptDirectory
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dirURL, nil)
	if err != nil {
		return nil, Order{}, "", "", err
	}
	dirResp, err := hc.Do(req)
	if err != nil {
		return nil, Order{}, "", "", fmt.Errorf("fetch ACME directory %s: %w", dirURL, err)
	}
	dirBytes, readErr := io.ReadAll(io.LimitReader(dirResp.Body, 512<<10))
	_ = dirResp.Body.Close()
	if readErr != nil {
		return nil, Order{}, "", "", readErr
	}
	if dirResp.StatusCode < 200 || dirResp.StatusCode >= 300 {
		return nil, Order{}, "", "", fmt.Errorf("ACME directory HTTP %d", dirResp.StatusCode)
	}
	var dir Directory
	if err := json.Unmarshal(dirBytes, &dir); err != nil {
		return nil, Order{}, "", "", fmt.Errorf("parse ACME directory: %w", err)
	}

	ac := &Client{
		httpClient: hc,
		acctKey:    acctKey,
		dir:        dir,
	}
	acctPayload := map[string]any{
		"termsOfServiceAgreed": true,
	}
	if email != "" {
		acctPayload["contact"] = []string{"mailto:" + email}
	}
	hdr, _, err := ac.PostJWS(ctx, dir.NewAccount, acctPayload, true, nil)
	if err != nil {
		return nil, Order{}, "", "", fmt.Errorf("ACME account registration: %w", err)
	}
	ac.kid = strings.TrimSpace(hdr.Get("Location"))
	if ac.kid == "" {
		return nil, Order{}, "", "", fmt.Errorf("ACME newAccount did not return Location KID")
	}

	_, thumbprint := jwkMapAndThumbprint(&acctKey.PublicKey)

	identifiers := make([]Identifier, 0, len(domains))
	for _, dom := range domains {
		identifiers = append(identifiers, Identifier{Type: "dns", Value: dom})
	}
	var order Order
	orderHdr, _, err := ac.PostJWS(ctx, dir.NewOrder, map[string]any{
		"identifiers": identifiers,
	}, false, &order)
	if err != nil {
		return nil, Order{}, "", "", fmt.Errorf("ACME newOrder: %w", err)
	}
	orderURL := strings.TrimSpace(orderHdr.Get("Location"))
	return ac, order, orderURL, thumbprint, nil
}

// FinalizeAndSaveCert submits the CSR, downloads the issued chain, and saves it atomically to st.
func (c *Client) FinalizeAndSaveCert(
	ctx context.Context,
	st *store.Store,
	order Order,
	orderURL string,
	primaryDomain string,
	domains []string,
	keyType string,
	logFn func(string),
) error {
	if len(domains) == 0 {
		domains = []string{primaryDomain}
	}
	leafKey, keyPEM, err := store.GenerateLeafKey(keyType)
	if err != nil {
		return err
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: primaryDomain},
		DNSNames: domains,
	}, leafKey)
	if err != nil {
		return err
	}

	var finOrder Order
	if _, _, err := c.PostJWS(ctx, order.Finalize, map[string]string{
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
			if _, _, err := c.PostJWS(ctx, orderURL, nil, false, &finOrder); err != nil {
				return fmt.Errorf("poll order: %w", err)
			}
			if finOrder.Status == "valid" && finOrder.Certificate != "" {
				break
			}
			if finOrder.Status == "invalid" {
				if rawErr, mErr := json.Marshal(finOrder.Error); mErr == nil && len(rawErr) > 0 && string(rawErr) != "null" {
					return parseACMEError(http.StatusBadRequest, orderURL, rawErr)
				}
				return fmt.Errorf("ACME order invalid (status=invalid)")
			}
			timer := time.NewTimer(1200 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	if finOrder.Certificate == "" {
		return fmt.Errorf("ACME order finished without certificate URL (status=%s)", finOrder.Status)
	}

	_, _, certBytes, err := c.postRawJWS(ctx, finOrder.Certificate)
	if err != nil {
		return fmt.Errorf("download certificate chain: %w", err)
	}

	if err := st.InstallCertPairAtomic(primaryDomain, certBytes, keyPEM); err != nil {
		return err
	}
	certFile, _ := st.CertPaths(primaryDomain)
	if logFn != nil {
		logFn(fmt.Sprintf("certificate saved (%s)", certFile))
	}
	return nil
}
