package snimux

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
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

func TestManagerEmptyEOFDoesNotDialFallbackAndHalfCloseTimesOut(t *testing.T) {
	// 1. Immediate EOF (0 bytes) must NOT dial fallback.
	var dialed atomic.Int32
	fbLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen fallback: %v", err)
	}
	defer fbLn.Close()
	go func() {
		for {
			c, err := fbLn.Accept()
			if err != nil {
				return
			}
			dialed.Add(1)
			_ = c.Close()
		}
	}()

	port := pickFreePort(t)
	mgr := NewManager(nil)
	mgr.halfCloseTimeout = 150 * time.Millisecond
	defer mgr.Stop()
	if err := mgr.Apply([]protocol.SniMuxConfig{{
		ListenAddr:   "127.0.0.1",
		ListenPort:   port,
		FallbackAddr: fbLn.Addr().String(),
	}}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	muxAddr := mgr.AddrForPort("127.0.0.1", port)
	c1, err := net.DialTimeout("tcp", muxAddr, time.Second)
	if err != nil {
		t.Fatalf("Dial EOF conn: %v", err)
	}
	_ = c1.Close()
	time.Sleep(60 * time.Millisecond)
	if got := dialed.Load(); got != 0 {
		t.Fatalf("expected 0 fallback dials on empty EOF, got %d", got)
	}

	// 2. Stalled half-closed peer must release goroutines within halfCloseTimeout.
	stalledLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen stalled: %v", err)
	}
	defer stalledLn.Close()
	holdCh := make(chan net.Conn, 1)
	go func() {
		c, err := stalledLn.Accept()
		if err != nil {
			return
		}
		holdCh <- c
	}()

	port2 := pickFreePort(t)
	if err := mgr.Apply([]protocol.SniMuxConfig{{
		ListenAddr:   "127.0.0.1",
		ListenPort:   port2,
		FallbackAddr: stalledLn.Addr().String(),
	}}); err != nil {
		t.Fatalf("Apply 2: %v", err)
	}

	baseGoroutines := runtime.NumGoroutine()
	c2, err := net.DialTimeout("tcp", mgr.AddrForPort("127.0.0.1", port2), time.Second)
	if err != nil {
		t.Fatalf("Dial stalled conn: %v", err)
	}
	defer c2.Close()
	_, _ = io.WriteString(c2, "PING")
	if tcp, ok := c2.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
	}
	// Backend keeps connection open without closing or sending, simulating stalled half-close.
	held := <-holdCh
	defer held.Close()

	// Wait past halfCloseTimeout (150ms) and confirm mux connection read closes/terminates.
	_ = c2.SetReadDeadline(time.Now().Add(time.Second))
	var tmp [16]byte
	_, _ = c2.Read(tmp[:])

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseGoroutines+1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected half-closed mux goroutines to exit after timeout, base=%d now=%d", baseGoroutines, runtime.NumGoroutine())
}

func TestManagerApplyRollsBackNewlyBoundListenersOnError(t *testing.T) {
	p1 := pickFreePort(t)
	busyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen busy: %v", err)
	}
	defer busyLn.Close()
	_, busyPortStr, _ := net.SplitHostPort(busyLn.Addr().String())
	busyPort, _ := strconv.Atoi(busyPortStr)

	mgr := NewManager(nil)
	defer mgr.Stop()

	// Note: Apply iterates map `desired`; whichever order it picks, if p1 binds before busyPort fails,
	// rollback must close p1 so p1 can be re-bound immediately after Apply returns an error.
	err = mgr.Apply([]protocol.SniMuxConfig{
		{ListenAddr: "127.0.0.1", ListenPort: p1, FallbackAddr: "127.0.0.1:443"},
		{ListenAddr: "127.0.0.1", ListenPort: busyPort, FallbackAddr: "127.0.0.1:443"},
	})
	if err == nil {
		t.Fatal("expected Apply to fail when one port is already in use")
	}
	if addr := mgr.AddrForPort("127.0.0.1", p1); addr != "" {
		t.Fatalf("expected rolled back listener on port %d, still found %q", p1, addr)
	}
	rebindLn, rebindErr := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p1)))
	if rebindErr != nil {
		t.Fatalf("expected port %d to be released after Apply rollback: %v", p1, rebindErr)
	}
	_ = rebindLn.Close()
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

func startProxyProtoEchoTLSBackend(t *testing.T, name, banner string, gotHeader chan<- string) string {
	t.Helper()
	cert := testCertFor(t, name)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				br := bufio.NewReader(conn)
				line, err := br.ReadString('\n')
				if err != nil {
					return
				}
				select {
				case gotHeader <- line:
				default:
				}
				tlsConn := tls.Server(&bufferedConn{Conn: conn, r: br}, &tls.Config{
					Certificates: []tls.Certificate{cert},
				})
				if err := tlsConn.Handshake(); err != nil {
					return
				}
				defer tlsConn.Close()
				buf := make([]byte, 16)
				_, _ = tlsConn.Read(buf)
				_, _ = io.WriteString(tlsConn, banner)
			}(raw)
		}
	}()
	return ln.Addr().String()
}

func TestFormatProxyProtocolV1Header(t *testing.T) {
	cases := []struct {
		name   string
		remote net.Addr
		local  net.Addr
		want   string
	}{
		{
			name:   "ipv4",
			remote: &net.TCPAddr{IP: net.ParseIP("203.0.113.5"), Port: 54321},
			local:  &net.TCPAddr{IP: net.ParseIP("198.51.100.2"), Port: 443},
			want:   "PROXY TCP4 203.0.113.5 198.51.100.2 54321 443\r\n",
		},
		{
			name:   "ipv4_mapped_with_dualstack_local",
			remote: &net.TCPAddr{IP: net.ParseIP("::ffff:203.0.113.9"), Port: 40001},
			local:  &net.TCPAddr{IP: net.IPv6unspecified, Port: 443},
			want:   "PROXY TCP4 203.0.113.9 127.0.0.1 40001 443\r\n",
		},
		{
			name:   "ipv6",
			remote: &net.TCPAddr{IP: net.ParseIP("2001:db8::10"), Port: 51234},
			local:  &net.TCPAddr{IP: net.ParseIP("2001:db8::1"), Port: 443},
			want:   "PROXY TCP6 2001:db8::10 2001:db8::1 51234 443\r\n",
		},
		{
			name:   "unknown_non_ip",
			remote: &net.UnixAddr{Name: "/tmp/client.sock", Net: "unix"},
			local:  &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 443},
			want:   "PROXY UNKNOWN\r\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(formatProxyProtocolV1Header(tc.remote, tc.local)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestManagerProxyProtocolV1ForwardsClientIPBeforeClientHello(t *testing.T) {
	headerCh := make(chan string, 4)
	addrA := startProxyProtoEchoTLSBackend(t, "alpha.example.com", "PP-ALPHA", headerCh)

	port := pickFreePort(t)
	mgr := NewManager(nil)
	defer mgr.Stop()

	if err := mgr.Apply([]protocol.SniMuxConfig{{
		ListenAddr:    "127.0.0.1",
		ListenPort:    port,
		ProxyProtocol: true,
		Routes: []protocol.SniMuxRoute{
			{ServerName: "alpha.example.com", TargetAddr: addrA},
		},
	}}); err != nil {
		t.Fatalf("Apply v4: %v", err)
	}

	muxAddr := mgr.AddrForPort("127.0.0.1", port)
	if got := dialMuxAndRead(t, muxAddr, "alpha.example.com"); got != "PP-ALPHA" {
		t.Fatalf("alpha proxy-proto route got %q, want PP-ALPHA", got)
	}
	select {
	case hdr := <-headerCh:
		if !strings.HasPrefix(hdr, "PROXY TCP4 127.0.0.1 127.0.0.1 ") || !strings.HasSuffix(hdr, " "+strconv.Itoa(port)+"\r\n") {
			t.Fatalf("unexpected PROXY v1 IPv4 header: %q", hdr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PROXY v1 IPv4 header")
	}

	// Optional IPv6 loopback check when host supports ::1.
	if ln6, err := net.Listen("tcp", "[::1]:0"); err == nil {
		_, p6Str, _ := net.SplitHostPort(ln6.Addr().String())
		_ = ln6.Close()
		port6, _ := strconv.Atoi(p6Str)
		headerCh6 := make(chan string, 4)
		addrB := startProxyProtoEchoTLSBackend(t, "beta.example.com", "PP-BETA", headerCh6)
		if err := mgr.Apply([]protocol.SniMuxConfig{{
			ListenAddr:    "::1",
			ListenPort:    port6,
			ProxyProtocol: true,
			Routes: []protocol.SniMuxRoute{
				{ServerName: "beta.example.com", TargetAddr: addrB},
			},
		}}); err != nil {
			t.Fatalf("Apply v6: %v", err)
		}
		if got := dialMuxAndRead(t, mgr.AddrForPort("::1", port6), "beta.example.com"); got != "PP-BETA" {
			t.Fatalf("beta proxy-proto v6 route got %q, want PP-BETA", got)
		}
		select {
		case hdr := <-headerCh6:
			if !strings.HasPrefix(hdr, "PROXY TCP6 ::1 ::1 ") || !strings.HasSuffix(hdr, " "+strconv.Itoa(port6)+"\r\n") {
				t.Fatalf("unexpected PROXY v1 IPv6 header: %q", hdr)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for PROXY v1 IPv6 header")
		}
	}
}
