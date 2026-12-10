package singboxcfg

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func sanitizeDomain(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	if d == "" {
		return "bing.com"
	}
	var b strings.Builder
	for _, r := range d {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" || strings.Contains(out, "..") {
		return "bing.com"
	}
	return out
}

// SelfSignedPaths returns canonical relative self-signed certificate and key paths for a domain.
func SelfSignedPaths(domain string) (certPath, keyPath string) {
	safe := sanitizeDomain(domain)
	return fmt.Sprintf("%s%s/cert.pem", SelfSignedPrefix, safe), fmt.Sprintf("%s%s/key.pem", SelfSignedPrefix, safe)
}

// EnsureSelfSignedCert loads an existing valid self-signed ECDSA P-256 cert or creates one in certsDir/selfsigned/<domain>.
func EnsureSelfSignedCert(certsDir, domain string) (certFile, keyFile string, err error) {
	safe := sanitizeDomain(domain)
	dir := filepath.Join(certsDir, "selfsigned", safe)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("create selfsigned dir: %w", err)
	}
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")

	if certPEM, err := os.ReadFile(certFile); err == nil {
		if _, err := os.Stat(keyFile); err == nil {
			if block, _ := pem.Decode(certPEM); block != nil {
				if parsed, err := x509.ParseCertificate(block.Bytes); err == nil {
					if time.Now().Add(24 * time.Hour).Before(parsed.NotAfter) {
						return certFile, keyFile, nil
					}
				}
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate ECDSA key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", fmt.Errorf("generate serial: %w", err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: safe},
		NotBefore:    now.Add(-1 * time.Hour),
		NotAfter:     now.Add(3650 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{safe},
	}
	if ip := net.ParseIP(safe); ip != nil {
		tmpl.DNSNames = nil
		tmpl.IPAddresses = []net.IP{ip}
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", fmt.Errorf("create self-signed certificate: %w", err)
	}
	keyBytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", "", fmt.Errorf("marshal PKCS8 private key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes})
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return "", "", fmt.Errorf("write selfsigned cert: %w", err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return "", "", fmt.Errorf("write selfsigned key: %w", err)
	}
	return certFile, keyFile, nil
}

// ResolveSelfSignedInConfig ensures any self-signed placeholder paths inside a sing-box JSON config exist under certsDir and rewrites them to resolved paths.
func ResolveSelfSignedInConfig(configJSON, certsDir string) (string, error) {
	if strings.TrimSpace(configJSON) == "" {
		return "", nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(configJSON), &root); err != nil {
		return "", err
	}
	modified := false
	for _, sectionKey := range []string{"inbounds", "endpoints"} {
		items, _ := root[sectionKey].([]any)
		for _, item := range items {
			ibMap, ok := item.(map[string]any)
			if !ok {
				continue
			}
			tlsMap, ok := ibMap["tls"].(map[string]any)
			if !ok {
				continue
			}
			certPath, _ := tlsMap["certificate_path"].(string)
			if strings.HasPrefix(certPath, SelfSignedPrefix) {
				rest := strings.TrimPrefix(certPath, SelfSignedPrefix)
				domain := strings.Split(rest, "/")[0]
				resolvedCert, resolvedKey, err := EnsureSelfSignedCert(certsDir, domain)
				if err != nil {
					return "", err
				}
				tlsMap["certificate_path"] = resolvedCert
				tlsMap["key_path"] = resolvedKey
				modified = true
			}
		}
	}
	if !modified {
		return configJSON, nil
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}

func buildSingboxTLSForProto(tls *protocol.TLSSettings, proto string) map[string]any {
	sni := "bing.com"
	alpn := []string{"h2", "http/1.1"}
	if strings.EqualFold(proto, "hysteria2") || strings.EqualFold(proto, "tuic") {
		alpn = []string{"h3"}
	}
	var certFile, keyFile, certPEM, keyPEM string
	if tls != nil {
		if strings.TrimSpace(tls.ServerName) != "" {
			sni = strings.TrimSpace(tls.ServerName)
		}
		if len(tls.ALPN) > 0 {
			alpn = tls.ALPN
		}
		certFile = strings.TrimSpace(tls.CertFile)
		keyFile = strings.TrimSpace(tls.KeyFile)
		certPEM = strings.TrimSpace(tls.CertPEM)
		keyPEM = strings.TrimSpace(tls.KeyPEM)
	}
	out := map[string]any{
		"enabled": true,
		"alpn":    alpn,
	}
	if certPEM != "" && keyPEM != "" {
		out["certificate"] = strings.Split(certPEM, "\n")
		out["key"] = strings.Split(keyPEM, "\n")
	} else {
		if certFile == "" || keyFile == "" {
			certFile, keyFile = SelfSignedPaths(sni)
		}
		out["certificate_path"] = certFile
		out["key_path"] = keyFile
	}
	if sni != "" {
		out["server_name"] = sni
	}
	if tls != nil {
		if v := strings.TrimSpace(tls.MinVersion); v != "" {
			out["min_version"] = v
		}
		if v := strings.TrimSpace(tls.MaxVersion); v != "" {
			out["max_version"] = v
		}
	}
	return out
}

func buildSingboxInboundSecurity(stream protocol.StreamSettings, proto string) map[string]any {
	sec := strings.ToLower(strings.TrimSpace(stream.Security))
	switch sec {
	case "tls":
		return buildSingboxTLSForProto(stream.TLSSettings, proto)
	case "reality":
		r := stream.RealitySettings
		if r == nil {
			return nil
		}
		serverName := ""
		if len(r.ServerNames) > 0 {
			serverName = strings.TrimSpace(r.ServerNames[0])
		}
		destHost := serverName
		destPort := 443
		if dest := strings.TrimSpace(r.Dest); dest != "" {
			if h, pStr, err := net.SplitHostPort(dest); err == nil {
				destHost = h
				if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
					destPort = p
				}
			} else {
				destHost = dest
			}
		}
		if destHost == "" {
			destHost = "www.microsoft.com"
		}
		if serverName == "" {
			serverName = destHost
		}
		shortIDs := make([]string, 0, len(r.ShortIds))
		for _, sid := range r.ShortIds {
			if s := strings.TrimSpace(sid); s != "" {
				shortIDs = append(shortIDs, s)
			}
		}
		if len(shortIDs) == 0 {
			shortIDs = []string{""}
		}
		realityObj := map[string]any{
			"enabled": true,
			"handshake": map[string]any{
				"server":      destHost,
				"server_port": destPort,
			},
			"private_key": strings.TrimSpace(r.PrivateKey),
			"short_id":    shortIDs,
		}
		if r.MaxTimeDiff > 0 {
			realityObj["max_time_difference"] = fmt.Sprintf("%dms", r.MaxTimeDiff)
		}
		return map[string]any{
			"enabled":     true,
			"server_name": serverName,
			"reality":     realityObj,
		}
	default:
		return nil
	}
}

func buildSingboxInboundTransport(stream protocol.StreamSettings) map[string]any {
	netType := strings.ToLower(strings.TrimSpace(stream.Network))
	switch netType {
	case "ws":
		path := "/"
		var headers map[string]any
		if stream.WSSettings != nil {
			if strings.TrimSpace(stream.WSSettings.Path) != "" {
				path = strings.TrimSpace(stream.WSSettings.Path)
			}
			if len(stream.WSSettings.Headers) > 0 || strings.TrimSpace(stream.WSSettings.Host) != "" {
				headers = make(map[string]any)
				for k, v := range stream.WSSettings.Headers {
					headers[k] = v
				}
				if strings.TrimSpace(stream.WSSettings.Host) != "" {
					headers["Host"] = strings.TrimSpace(stream.WSSettings.Host)
				}
			}
		}
		t := map[string]any{"type": "ws", "path": path}
		if len(headers) > 0 {
			t["headers"] = headers
		}
		return t
	case "grpc":
		svc := "grpc"
		if stream.GRPCSettings != nil && strings.TrimSpace(stream.GRPCSettings.ServiceName) != "" {
			svc = strings.TrimSpace(stream.GRPCSettings.ServiceName)
		}
		return map[string]any{
			"type":         "grpc",
			"service_name": svc,
		}
	case "httpupgrade":
		path := "/"
		host := ""
		if stream.HTTPUpgradeSettings != nil {
			if strings.TrimSpace(stream.HTTPUpgradeSettings.Path) != "" {
				path = strings.TrimSpace(stream.HTTPUpgradeSettings.Path)
			}
			host = strings.TrimSpace(stream.HTTPUpgradeSettings.Host)
		}
		t := map[string]any{
			"type": "httpupgrade",
			"path": path,
		}
		if host != "" {
			t["host"] = host
		}
		return t
	default:
		return nil
	}
}

// BuildClientShareLink formats a standard hysteria2://, tuic:// or anytls:// share URI.
func BuildClientShareLink(ib protocol.InboundSpec, client protocol.ClientSpec, publicHost string) string {
	host := strings.TrimSpace(ib.ShareHost)
	if host == "" {
		host = strings.TrimSpace(publicHost)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	port := ib.SharePort
	if port <= 0 {
		port = ib.Port
	}
	hostPort := net.JoinHostPort(host, strconv.Itoa(port))
	remark := strings.TrimSpace(ib.Remark)
	if client.Email != "" && client.Email != remark {
		if remark == "" {
			remark = client.Email
		} else {
			remark = remark + "-" + client.Email
		}
	}
	if remark == "" {
		remark = ib.Tag
	}

	sni := host
	allowInsecure := false
	alpn := []string{"h3"}
	if tls := ib.StreamSettings.TLSSettings; tls != nil {
		if strings.TrimSpace(tls.ServerName) != "" {
			sni = strings.TrimSpace(tls.ServerName)
		}
		allowInsecure = tls.AllowInsecure
		if len(tls.ALPN) > 0 {
			alpn = tls.ALPN
		}
	}

	switch strings.ToLower(strings.TrimSpace(ib.Protocol)) {
	case "hysteria2":
		q := url.Values{}
		if sni != "" {
			q.Set("sni", sni)
		}
		if allowInsecure {
			q.Set("insecure", "1")
		} else {
			q.Set("insecure", "0")
		}
		if hy2 := ib.Hysteria2Settings; hy2 != nil {
			if strings.EqualFold(hy2.ObfsType, "salamander") && strings.TrimSpace(hy2.ObfsPassword) != "" {
				q.Set("obfs", "salamander")
				q.Set("obfs-password", hy2.ObfsPassword)
			}
			if mport := strings.TrimSpace(hy2.PortHopping); mport != "" {
				q.Set("mport", mport)
			}
		}
		u := url.URL{
			Scheme:   "hysteria2",
			User:     url.User(client.Password),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case "tuic":
		cc := "bbr"
		if t := ib.TuicSettings; t != nil && strings.TrimSpace(t.CongestionControl) != "" {
			cc = strings.ToLower(strings.TrimSpace(t.CongestionControl))
		}
		q := url.Values{}
		q.Set("congestion_control", cc)
		q.Set("alpn", strings.Join(alpn, ","))
		if sni != "" {
			q.Set("sni", sni)
		}
		if allowInsecure {
			q.Set("allow_insecure", "1")
		} else {
			q.Set("allow_insecure", "0")
		}
		u := url.URL{
			Scheme:   "tuic",
			User:     url.UserPassword(client.UUID, client.Password),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case "anytls":
		q := url.Values{}
		if sni != "" {
			q.Set("sni", sni)
		}
		if allowInsecure {
			q.Set("insecure", "1")
		} else {
			q.Set("insecure", "0")
		}
		u := url.URL{
			Scheme:   "anytls",
			User:     url.User(client.Password),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case "naive":
		scheme := "naive+https"
		if strings.EqualFold(protocol.MapStr(ib.ProtocolSettings, "network"), "udp") {
			scheme = "naive+quic"
		}
		u := url.URL{
			Scheme:   scheme,
			User:     url.UserPassword(client.Email, client.Password),
			Host:     hostPort,
			Fragment: remark,
		}
		return u.String()

	case "snell":
		psk := protocol.MapStr(ib.ProtocolSettings, "psk")
		if psk == "" {
			psk = client.Password
		}
		ver := protocol.MapInt(ib.ProtocolSettings, "version")
		if ver != 5 && ver != 6 {
			ver = 5
		}
		q := url.Values{}
		q.Set("version", strconv.Itoa(ver))
		if ver == 5 {
			if obfs := protocol.MapStr(ib.ProtocolSettings, "obfsMode"); obfs != "" && obfs != "none" {
				q.Set("obfs", obfs)
			}
		} else if mode := protocol.MapStr(ib.ProtocolSettings, "v6Mode"); mode != "" && mode != "default" {
			q.Set("mode", mode)
		}
		u := url.URL{
			Scheme:   "snell",
			User:     url.User(psk),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case "shadowtls":
		q := url.Values{}
		if hs := protocol.MapStr(ib.ProtocolSettings, "handshakeServer"); hs != "" {
			q.Set("sni", hs)
		}
		if ver := protocol.MapInt(ib.ProtocolSettings, "version"); ver > 0 {
			q.Set("version", strconv.Itoa(ver))
		}
		u := url.URL{
			Scheme:   "shadowtls",
			User:     url.User(client.Password),
			Host:     hostPort,
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()
	default:
		return ""
	}
}
