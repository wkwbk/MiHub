package snimux

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func testCertFor(t *testing.T, name string) tls.Certificate {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
}

func startEchoTLSBackend(t *testing.T, name, banner string) string {
	t.Helper()
	cert := testCertFor(t, name)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 16)
				_, _ = conn.Read(buf)
				_, _ = io.WriteString(conn, banner)
			}(c)
		}
	}()
	return ln.Addr().String()
}

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pickFreePort: %v", err)
	}
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	p, _ := strconv.Atoi(portStr)
	return p
}

func dialMuxAndRead(t *testing.T, muxAddr, sni string) string {
	t.Helper()
	conn, err := tls.Dial("tcp", muxAddr, &tls.Config{
		ServerName:         sni,
		InsecureSkipVerify: true,
	})
	if err != nil {
		t.Fatalf("tls.Dial(%s): %v", sni, err)
	}
	defer conn.Close()
	_, _ = io.WriteString(conn, "ping")
	out, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("ReadAll(%s): %v", sni, err)
	}
	return string(out)
}

func TestManagerRoutesMultipleSNIsAndUpdatesInPlace(t *testing.T) {
	addrA := startEchoTLSBackend(t, "alpha.example.com", "BACKEND-ALPHA")
	addrB := startEchoTLSBackend(t, "beta.example.com", "BACKEND-BETA")
	addrFallback := startEchoTLSBackend(t, "fallback.example.com", "BACKEND-FALLBACK")

	port := pickFreePort(t)
	mgr := NewManager(nil)
	defer mgr.Stop()

	if err := mgr.Apply([]protocol.SniMuxConfig{{
		ListenAddr:   "127.0.0.1",
		ListenPort:   port,
		FallbackAddr: addrFallback,
		Routes: []protocol.SniMuxRoute{
			{ServerName: "Alpha.example.com", TargetAddr: addrA},
			{ServerName: "beta.example.com", TargetAddr: addrB},
		},
	}}); err != nil {
		t.Fatalf("Apply 1: %v", err)
	}

	muxAddr := mgr.AddrForPort("127.0.0.1", port)
	if got := dialMuxAndRead(t, muxAddr, "alpha.example.com"); got != "BACKEND-ALPHA" {
		t.Fatalf("alpha route got %q, want BACKEND-ALPHA", got)
	}
	if got := dialMuxAndRead(t, muxAddr, "beta.example.com"); got != "BACKEND-BETA" {
		t.Fatalf("beta route got %q, want BACKEND-BETA", got)
	}
	if got := dialMuxAndRead(t, muxAddr, "unknown.example.com"); got != "BACKEND-FALLBACK" {
		t.Fatalf("fallback route got %q, want BACKEND-FALLBACK", got)
	}

	// Update routes in-place (swap beta -> addrA) without tearing down listener
	if err := mgr.Apply([]protocol.SniMuxConfig{{
		ListenAddr:   "127.0.0.1",
		ListenPort:   port,
		FallbackAddr: addrFallback,
		Routes: []protocol.SniMuxRoute{
			{ServerName: "beta.example.com", TargetAddr: addrA},
		},
	}}); err != nil {
		t.Fatalf("Apply 2: %v", err)
	}
	if got := dialMuxAndRead(t, muxAddr, "beta.example.com"); got != "BACKEND-ALPHA" {
		t.Fatalf("updated beta route got %q, want BACKEND-ALPHA", got)
	}
}

func TestManagerHalfClosePreservesDownlink(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()

	const reqPayload = "HELLO-HALF-CLOSE"
	const respPayload = "DOWNLINK-AFTER-CLIENT-FIN"
	backendErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			backendErr <- err
			return
		}
		defer conn.Close()
		gotReq, err := io.ReadAll(conn)
		if err != nil {
			backendErr <- err
			return
		}
		if string(gotReq) != reqPayload {
			backendErr <- io.ErrUnexpectedEOF
			return
		}
		// Delay response after receiving client FIN to ensure mux keeps downlink open.
		time.Sleep(50 * time.Millisecond)
		if _, err := io.WriteString(conn, respPayload); err != nil {
			backendErr <- err
			return
		}
		backendErr <- nil
	}()

	port := pickFreePort(t)
	mgr := NewManager(nil)
	defer mgr.Stop()
	if err := mgr.Apply([]protocol.SniMuxConfig{{
		ListenAddr:   "127.0.0.1",
		ListenPort:   port,
		FallbackAddr: ln.Addr().String(),
	}}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	muxAddr := mgr.AddrForPort("127.0.0.1", port)
	rawConn, err := net.DialTimeout("tcp", muxAddr, 2*time.Second)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer rawConn.Close()
	_ = rawConn.SetDeadline(time.Now().Add(3 * time.Second))

	if _, err := io.WriteString(rawConn, reqPayload); err != nil {
		t.Fatalf("write request: %v", err)
	}
	if tcpConn, ok := rawConn.(*net.TCPConn); ok {
		if err := tcpConn.CloseWrite(); err != nil {
			t.Fatalf("CloseWrite: %v", err)
		}
	} else {
		t.Fatalf("expected *net.TCPConn, got %T", rawConn)
	}

	gotResp, err := io.ReadAll(rawConn)
	if err != nil {
		t.Fatalf("ReadAll downlink: %v", err)
	}
	if string(gotResp) != respPayload {
		t.Fatalf("downlink truncated: got %q, want %q", string(gotResp), respPayload)
	}
	if err := <-backendErr; err != nil {
		t.Fatalf("backend error: %v", err)
	}
}
