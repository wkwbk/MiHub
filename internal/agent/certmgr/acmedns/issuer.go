package acmedns

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr/internal/acmeproto"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	store "github.com/wkwbk/MiHub/internal/certstore"
	"github.com/wkwbk/MiHub/internal/netutil"
)

const (
	defaultDNSPropagationTimeout  = 60 * time.Second
	defaultDNSPropagationInterval = 2 * time.Second
	defaultDNSLookupTimeout       = 3 * time.Second
	defaultDNSPropagationSettle   = 1500 * time.Millisecond
)

// DNS01Provider provisions temporary TXT records for ACME DNS-01 challenges.
type DNS01Provider interface {
	PresentTXT(ctx context.Context, domain, fqdn, value string) (cleanup func(context.Context) error, err error)
}

// RecordName returns the _acme-challenge FQDN for a single or wildcard domain.
func RecordName(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	d = strings.TrimPrefix(d, "*.")
	return "_acme-challenge." + d
}

// ChallengeValue computes the base64url(SHA-256(token.thumbprint)) TXT value required by RFC 8555 DNS-01.
func ChallengeValue(token, thumbprint string) string {
	keyAuth := token + "." + thumbprint
	sum := sha256.Sum256([]byte(keyAuth))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Issuer obtains ACME certificates on Master using DNS-01 validation (including wildcard & SAN certs).
type Issuer struct {
	Store                  *store.Store
	DirectoryURL           string
	HTTPClient             *http.Client
	DNSPropagationWait     time.Duration
	DNSPropagationInterval time.Duration
	DNSLookupTXT           func(ctx context.Context, fqdn string) ([]string, error)
}

// NewIssuer constructs a DNS-01 Issuer backed by st.
func NewIssuer(st *store.Store) *Issuer {
	return &Issuer{
		Store:        st,
		DirectoryURL: acmeproto.DefaultLetsEncryptDirectory,
		HTTPClient:   netutil.NewPooledHTTPClient(30 * time.Second),
	}
}

// Issue issues or renews a single or wildcard TLS certificate via ACME DNS-01.
func (i *Issuer) Issue(ctx context.Context, domain, email string, dnsProvider DNS01Provider, logFn func(string)) (*protocol.CertInfo, error) {
	return i.IssueSAN(ctx, []string{domain}, email, dnsProvider, logFn)
}

// IssueSAN issues or renews a single or multi-domain SAN TLS certificate via ACME DNS-01 using the default ECDSA P-256 key type.
func (i *Issuer) IssueSAN(ctx context.Context, rawDomains []string, email string, dnsProvider DNS01Provider, logFn func(string)) (*protocol.CertInfo, error) {
	return i.IssueSANWithKeyType(ctx, rawDomains, email, store.KeyTypeECDSAP256, dnsProvider, logFn)
}

// IssueSANWithKeyType issues or renews a single or multi-domain SAN TLS certificate via ACME DNS-01 with the specified leaf key type.
func (i *Issuer) IssueSANWithKeyType(ctx context.Context, rawDomains []string, email, keyType string, dnsProvider DNS01Provider, logFn func(string)) (*protocol.CertInfo, error) {
	if i == nil || i.Store == nil {
		return nil, fmt.Errorf("certificate store unavailable")
	}
	domains, err := store.NormalizeCertDomains(rawDomains)
	if err != nil {
		return nil, err
	}
	normKeyType, err := store.NormalizeKeyType(keyType)
	if err != nil {
		return nil, err
	}
	primaryDomain := domains[0]
	if dnsProvider == nil {
		return nil, fmt.Errorf("dnsProvider is required for DNS-01 issuance")
	}
	if logFn == nil {
		logFn = func(string) {}
	}
	logFn(fmt.Sprintf("issuing cert via acme dns-01 (%s, key_type=%s)", strings.Join(domains, ", "), normKeyType))

	ac, order, orderURL, thumbprint, err := acmeproto.StartOrder(ctx, i.Store, i.DirectoryURL, i.HTTPClient, domains, strings.TrimSpace(email))
	if err != nil {
		return nil, err
	}

	type pendingDNSAuthz struct {
		authzURL string
		chalURL  string
		ident    string
		fqdn     string
		txtVal   string
	}
	pending := make([]pendingDNSAuthz, 0, len(order.Authorizations))
	for _, authzURL := range order.Authorizations {
		var az acmeproto.Authz
		if _, _, err := ac.PostJWS(ctx, authzURL, nil, false, &az); err != nil {
			return nil, fmt.Errorf("fetch authz %s: %w", authzURL, err)
		}
		if az.Status == "valid" {
			continue
		}
		var dnsChal *acmeproto.Challenge
		for idx := range az.Challenges {
			if az.Challenges[idx].Type == "dns-01" {
				dnsChal = &az.Challenges[idx]
				break
			}
		}
		if dnsChal == nil {
			return nil, fmt.Errorf("no dns-01 challenge offered in %s", authzURL)
		}

		ident := strings.TrimSpace(az.Identifier.Value)
		if ident == "" {
			ident = primaryDomain
		}
		pending = append(pending, pendingDNSAuthz{
			authzURL: authzURL,
			chalURL:  dnsChal.URL,
			ident:    ident,
			fqdn:     RecordName(ident),
			txtVal:   ChallengeValue(dnsChal.Token, thumbprint),
		})
	}

	var cleanups []func()
	defer func() {
		for idx := len(cleanups) - 1; idx >= 0; idx-- {
			cleanups[idx]()
		}
	}()

	expectedByFQDN := make(map[string][]string, len(pending))
	fqdnOrder := make([]string, 0, len(pending))
	for _, item := range pending {
		cleanup, err := dnsProvider.PresentTXT(ctx, item.ident, item.fqdn, item.txtVal)
		if err != nil {
			return nil, fmt.Errorf("create DNS-01 TXT record %s: %w", item.fqdn, err)
		}
		logFn(fmt.Sprintf("dns-01 txt record created (%s)", item.fqdn))
		if cleanup != nil {
			fqdn := item.fqdn
			fn := cleanup
			cleanups = append(cleanups, func() {
				cleanCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if cErr := fn(cleanCtx); cErr != nil {
					logFn(fmt.Sprintf("dns-01 txt cleanup failed (%s): %v", fqdn, cErr))
				} else {
					logFn(fmt.Sprintf("dns-01 txt record cleaned (%s)", fqdn))
				}
			})
		}
		if _, exists := expectedByFQDN[item.fqdn]; !exists {
			fqdnOrder = append(fqdnOrder, item.fqdn)
		}
		expectedByFQDN[item.fqdn] = append(expectedByFQDN[item.fqdn], item.txtVal)
	}

	for _, fqdn := range fqdnOrder {
		if err := i.waitForDNSPropagationAll(ctx, fqdn, expectedByFQDN[fqdn], logFn); err != nil {
			return nil, err
		}
	}

	for _, item := range pending {
		if _, _, err := ac.PostJWS(ctx, item.chalURL, map[string]any{}, false, nil); err != nil {
			return nil, fmt.Errorf("trigger dns-01 challenge: %w", err)
		}
		if err := ac.PollStatus(ctx, item.authzURL, func(s string) bool { return s == "valid" }, "authz"); err != nil {
			return nil, err
		}
	}

	if err := ac.FinalizeAndSaveCert(ctx, i.Store, order, orderURL, primaryDomain, domains, normKeyType, logFn); err != nil {
		return nil, err
	}
	return i.Store.ReadCertInfo(primaryDomain)
}

func (i *Issuer) lookupTXTRecords(ctx context.Context, fqdn string) ([]string, error) {
	if i.DNSLookupTXT != nil {
		return i.DNSLookupTXT(ctx, fqdn)
	}
	var collected []string
	var lastErr error
	dialer := &net.Dialer{Timeout: defaultDNSLookupTimeout}
	for _, resolverAddr := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		addr := resolverAddr
		res := &net.Resolver{
			PreferGo: true,
			Dial: func(dialCtx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(dialCtx, "udp", addr)
			},
		}
		probeCtx, cancel := context.WithTimeout(ctx, defaultDNSLookupTimeout)
		recs, err := res.LookupTXT(probeCtx, fqdn)
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		collected = append(collected, recs...)
	}
	if len(collected) > 0 {
		return collected, nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, defaultDNSLookupTimeout)
	defer cancel()
	recs, err := net.DefaultResolver.LookupTXT(probeCtx, fqdn)
	if err != nil {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, err
	}
	return recs, nil
}

func (i *Issuer) waitForDNSPropagation(ctx context.Context, fqdn, expectedVal string, logFn func(string)) error {
	return i.waitForDNSPropagationAll(ctx, fqdn, []string{expectedVal}, logFn)
}

func (i *Issuer) waitForDNSPropagationAll(ctx context.Context, fqdn string, expectedVals []string, logFn func(string)) error {
	if i.DNSPropagationWait < 0 || len(expectedVals) == 0 {
		return nil
	}
	timeout := i.DNSPropagationWait
	if timeout == 0 {
		timeout = defaultDNSPropagationTimeout
	}
	interval := i.DNSPropagationInterval
	if interval <= 0 {
		interval = defaultDNSPropagationInterval
	}

	startedAt := time.Now()
	deadline := startedAt.Add(timeout)
	logFn(fmt.Sprintf("waiting for dns-01 txt propagation (%s, count=%d, timeout=%s)", fqdn, len(expectedVals), timeout))

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		recs, err := i.lookupTXTRecords(ctx, fqdn)
		if err == nil {
			seen := make(map[string]struct{}, len(recs))
			for _, rec := range recs {
				seen[strings.TrimSpace(rec)] = struct{}{}
			}
			allFound := true
			for _, want := range expectedVals {
				if _, ok := seen[want]; !ok {
					allFound = false
					break
				}
			}
			if allFound {
				logFn(fmt.Sprintf("dns-01 txt record propagated (%s, count=%d, elapsed=%s)", fqdn, len(expectedVals), time.Since(startedAt).Round(time.Millisecond)))
				if i.DNSLookupTXT == nil {
					settleTimer := time.NewTimer(defaultDNSPropagationSettle)
					select {
					case <-ctx.Done():
						settleTimer.Stop()
						return ctx.Err()
					case <-settleTimer.C:
					}
				}
				return nil
			}
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		sleepDur := interval
		if sleepDur > remaining {
			sleepDur = remaining
		}
		timer := time.NewTimer(sleepDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}
	logFn(fmt.Sprintf("dns-01 txt propagation timed out (%s, timeout=%s), proceeding with validation", fqdn, timeout))
	return nil
}
