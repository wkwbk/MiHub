package store

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func generateTestCertPEM(t *testing.T, domains []string, keyType string, daysValid int) ([]byte, []byte) {
	t.Helper()
	signer, keyPEM, err := GenerateLeafKey(keyType)
	if err != nil {
		t.Fatalf("GenerateLeafKey(%s): %v", keyType, err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: domains[0]},
		Issuer:       pkix.Name{CommonName: "MiHub Test CA"},
		DNSNames:     domains,
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Duration(daysValid) * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, signer.Public(), signer)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return certPEM, keyPEM
}

func TestValidateDomain(t *testing.T) {
	for _, valid := range []string{"example.com", "a.b.example.org", "node-1.test.io"} {
		if err := ValidateDomain(valid); err != nil {
			t.Fatalf("expected %q valid, got %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "localhost", "1.2.3.4", "*.example.com", "-bad.example.com", "bad-.example.com", "a..b.com", "bad/path.com"} {
		if err := ValidateDomain(invalid); err == nil {
			t.Fatalf("expected %q invalid", invalid)
		}
	}
}

func TestWildcardDomainAndInstallCertPEM(t *testing.T) {
	if err := ValidateCertDomain("*.example.com"); err != nil {
		t.Fatalf("expected wildcard domain valid, got %v", err)
	}
	if err := ValidateCertDomain("*.localhost"); err == nil {
		t.Fatalf("expected *.localhost invalid")
	}
	if got := SafeDomainDir("*.Example.COM"); got != "_wildcard.example.com" {
		t.Fatalf("SafeDomainDir = %q", got)
	}
	if got := DomainFromDirName("_wildcard.example.com"); got != "*.example.com" {
		t.Fatalf("DomainFromDirName = %q", got)
	}

	st := New(t.TempDir())
	certPEM, keyPEM := generateTestCertPEM(t, []string{"*.example.com", "example.com"}, KeyTypeECDSAP256, 60)
	info, err := st.InstallCertPEM("*.example.com", certPEM, keyPEM)
	if err != nil {
		t.Fatalf("InstallCertPEM wildcard: %v", err)
	}
	if info.Domain != "*.example.com" || !st.IsMasterManaged("*.example.com") {
		t.Fatalf("unexpected wildcard CertInfo: %+v", info)
	}
	readCert, readKey, err := st.ReadCertPEM("*.example.com")
	if err != nil || len(readCert) == 0 || len(readKey) == 0 {
		t.Fatalf("ReadCertPEM wildcard failed: %v", err)
	}

	// Mismatched key must fail
	_, otherKeyPEM := generateTestCertPEM(t, []string{"*.example.com"}, KeyTypeECDSAP256, 60)
	if _, err := st.InstallCertPEM("*.example.com", certPEM, otherKeyPEM); err == nil {
		t.Fatalf("expected key mismatch error")
	}
}

func TestListCertsCachingAndInvalidation(t *testing.T) {
	st := New(t.TempDir())
	c1, k1 := generateTestCertPEM(t, []string{"a.example.com"}, KeyTypeECDSAP256, 45)
	if _, err := st.InstallCertPEM("a.example.com", c1, k1); err != nil {
		t.Fatalf("InstallCertPEM a: %v", err)
	}
	list := st.ListCerts()
	if len(list) != 1 || list[0].Domain != "a.example.com" {
		t.Fatalf("unexpected first ListCerts: %+v", list)
	}

	// Delete file directly on disk; cache should still return cached entry until invalidated.
	cPath, _ := st.CertPaths("a.example.com")
	_ = os.Remove(cPath)
	cachedList := st.ListCerts()
	if len(cachedList) != 1 {
		t.Fatalf("expected cached entry before InvalidateCache, got %d", len(cachedList))
	}

	st.InvalidateCache()
	if got := st.ListCerts(); len(got) != 0 {
		t.Fatalf("expected empty list after InvalidateCache, got %+v", got)
	}
}

func TestCustomCertValidationParseDeleteAndSAN(t *testing.T) {
	st := New(t.TempDir())
	certPEM, keyPEM := generateTestCertPEM(t, []string{"Primary.Example.COM", "*.Wild.Example.com", "Primary.Example.COM"}, KeyTypeECDSAP384, 90)
	primary, sans, err := ParsePrimaryDomainFromPEM(certPEM)
	if err != nil {
		t.Fatalf("ParsePrimaryDomainFromPEM: %v", err)
	}
	if primary != "primary.example.com" {
		t.Fatalf("unexpected primary %q", primary)
	}
	if !slices.Equal(sans, []string{"primary.example.com", "*.wild.example.com"}) {
		t.Fatalf("unexpected SANs %v", sans)
	}

	if _, err := st.InstallCertPEM("primary.example.com", certPEM, keyPEM); err != nil {
		t.Fatalf("InstallCertPEM: %v", err)
	}
	info, err := st.ReadCertInfo("primary.example.com")
	if err != nil || info.KeyType != KeyTypeECDSAP384 {
		t.Fatalf("ReadCertInfo = %+v, err=%v", info, err)
	}
	if err := st.DeleteCert("primary.example.com"); err != nil {
		t.Fatalf("DeleteCert: %v", err)
	}
	if _, err := os.Stat(filepath.Join(st.CertDir("primary.example.com"), "fullchain.pem")); !os.IsNotExist(err) {
		t.Fatalf("expected cert files removed, stat err=%v", err)
	}
}

func TestNormalizeKeyTypeAndDetectCertKeyType(t *testing.T) {
	for input, want := range map[string]string{
		"":           KeyTypeECDSAP256,
		"ECDSA256":   KeyTypeECDSAP256,
		"ecdsa384":   KeyTypeECDSAP384,
		"rsa2048":    KeyTypeRSA2048,
	} {
		got, err := NormalizeKeyType(input)
		if err != nil || got != want {
			t.Fatalf("NormalizeKeyType(%q) = (%q, %v), want %q", input, got, err, want)
		}
	}
	if _, err := NormalizeKeyType("rsa1024"); err == nil {
		t.Fatalf("expected unsupported key type error")
	}

	ec256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ec384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	rsaK, _ := rsa.GenerateKey(rand.Reader, 2048)

	if got := DetectCertKeyType(&x509.Certificate{PublicKey: &ec256.PublicKey}); got != KeyTypeECDSAP256 {
		t.Fatalf("got %q want %q", got, KeyTypeECDSAP256)
	}
	if got := DetectCertKeyType(&x509.Certificate{PublicKey: &ec384.PublicKey}); got != KeyTypeECDSAP384 {
		t.Fatalf("got %q want %q", got, KeyTypeECDSAP384)
	}
	if got := DetectCertKeyType(&x509.Certificate{PublicKey: &rsaK.PublicKey}); got != KeyTypeRSA2048 {
		t.Fatalf("got %q want %q", got, KeyTypeRSA2048)
	}
}

func TestNormalizeCertDomainsWildcardRedundancy(t *testing.T) {
	for _, redundant := range [][]string{
		{"no.cusa.ijg.cc", "*.cusa.ijg.cc"},
		{"*.cusa.ijg.cc", "no.cusa.ijg.cc"},
		{"a.b.cusa.ijg.cc", "*.b.cusa.ijg.cc"},
	} {
		if _, err := NormalizeCertDomains(redundant); err == nil {
			t.Fatalf("expected redundant wildcard combination %v to fail", redundant)
		}
	}

	for _, valid := range [][]string{
		{"cusa.ijg.cc", "*.cusa.ijg.cc"},
		{"*.cusa.ijg.cc", "cusa.ijg.cc"},
		{"a.b.cusa.ijg.cc", "*.cusa.ijg.cc"},
		{"no.cusa.ijg.cc", "no.cusa.ijg.cc"},
	} {
		if _, err := NormalizeCertDomains(valid); err != nil {
			t.Fatalf("expected valid domain combination %v to pass, got %v", valid, err)
		}
	}
}

func TestFormatCertIssuer(t *testing.T) {
	cases := []struct {
		name string
		in   pkix.Name
		want string
	}{
		{
			name: "lets encrypt intermediate YE2",
			in:   pkix.Name{Organization: []string{"Let's Encrypt"}, CommonName: "YE2"},
			want: "Let's Encrypt (YE2)",
		},
		{
			name: "google trust services WE1",
			in:   pkix.Name{Organization: []string{"Google Trust Services"}, CommonName: "WE1"},
			want: "Google Trust Services (WE1)",
		},
		{
			name: "zerossl cn includes org",
			in:   pkix.Name{Organization: []string{"ZeroSSL"}, CommonName: "ZeroSSL ECC Domain Secure Site CA"},
			want: "ZeroSSL ECC Domain Secure Site CA",
		},
		{
			name: "digicert first word match",
			in:   pkix.Name{Organization: []string{"DigiCert Inc"}, CommonName: "DigiCert Global G2 TLS RSA SHA256 2020 CA1"},
			want: "DigiCert Global G2 TLS RSA SHA256 2020 CA1",
		},
		{
			name: "cloudflare punctuation in org",
			in:   pkix.Name{Organization: []string{"Cloudflare, Inc."}, CommonName: "Cloudflare Inc ECC CA-3"},
			want: "Cloudflare Inc ECC CA-3",
		},
		{
			name: "cn only",
			in:   pkix.Name{CommonName: "MiHub Test CA"},
			want: "MiHub Test CA",
		},
		{
			name: "org only",
			in:   pkix.Name{Organization: []string{"Self Org"}},
			want: "Self Org",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatCertIssuer(tc.in); got != tc.want {
				t.Fatalf("FormatCertIssuer(%+v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
