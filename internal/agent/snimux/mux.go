package snimux

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

type prefixConn struct {
	net.Conn
	r io.Reader
}

func (c *prefixConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

type routeTable struct {
	mu       sync.RWMutex
	routes   map[string]string
	fallback string
}

func (rt *routeTable) update(routes map[string]string, fallback string) {
	rt.mu.Lock()
	rt.routes = routes
	rt.fallback = fallback
	rt.mu.Unlock()
}

func (rt *routeTable) resolve(sni string) string {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	if sni != "" {
		if target, ok := rt.routes[strings.ToLower(sni)]; ok && target != "" {
			return target
		}
	}
	return rt.fallback
}

type muxListener struct {
	addr   string
	ln     net.Listener
	table  *routeTable
	closed chan struct{}
	once   sync.Once
}

func (m *muxListener) close() {
	m.once.Do(func() {
		close(m.closed)
		_ = m.ln.Close()
	})
}

// Manager supervises local TCP SNI multiplexer listeners keyed by listenAddr:port.
// Route tables are swapped atomically without closing active listeners or connections.
type Manager struct {
	mu        sync.Mutex
	logs      *sysmon.RingLog
	listeners map[string]*muxListener
}

func NewManager(logs *sysmon.RingLog) *Manager {
	return &Manager{
		logs:      logs,
		listeners: make(map[string]*muxListener),
	}
}

func (m *Manager) logf(format string, args ...any) {
	if m.logs != nil {
		m.logs.AppendLine(fmt.Sprintf(format, args...))
	}
}

// ReleaseRemoved closes any active SNI mux listeners not present in configs so cores can reclaim direct ports.
func (m *Manager) ReleaseRemoved(configs []protocol.SniMuxConfig) {
	desired := make(map[string]bool, len(configs))
	for _, cfg := range configs {
		if cfg.ListenPort <= 0 {
			continue
		}
		addr := strings.TrimSpace(cfg.ListenAddr)
		if addr == "" {
			addr = "0.0.0.0"
		}
		desired[net.JoinHostPort(addr, strconv.Itoa(cfg.ListenPort))] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, ml := range m.listeners {
		if !desired[key] {
			ml.close()
			delete(m.listeners, key)
			m.logf("[snimux] released multiplexer on %s", key)
		}
	}
}

// Apply reconciles active SNI mux listeners against configs.
func (m *Manager) Apply(configs []protocol.SniMuxConfig) error {
	desired := make(map[string]protocol.SniMuxConfig, len(configs))
	for _, cfg := range configs {
		addr := strings.TrimSpace(cfg.ListenAddr)
		if addr == "" {
			addr = "0.0.0.0"
		}
		if cfg.ListenPort <= 0 {
			continue
		}
		key := net.JoinHostPort(addr, strconv.Itoa(cfg.ListenPort))
		desired[key] = cfg
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for key, ml := range m.listeners {
		if _, keep := desired[key]; !keep {
			ml.close()
			delete(m.listeners, key)
			m.logf("[snimux] stopped multiplexer on %s", key)
		}
	}

	for key, cfg := range desired {
		routes := make(map[string]string, len(cfg.Routes))
		for _, r := range cfg.Routes {
			name := strings.ToLower(strings.TrimSpace(r.ServerName))
			target := strings.TrimSpace(r.TargetAddr)
			if name != "" && target != "" {
				routes[name] = target
			}
		}
		fallback := strings.TrimSpace(cfg.FallbackAddr)

		if existing, ok := m.listeners[key]; ok {
			existing.table.update(routes, fallback)
			continue
		}

		ln, err := net.Listen("tcp", key)
		if err != nil {
			m.logf("[snimux] listen %s failed: %v", key, err)
			return fmt.Errorf("snimux listen %s: %w", key, err)
		}
		rt := &routeTable{}
		rt.update(routes, fallback)
		ml := &muxListener{
			addr:   key,
			ln:     ln,
			table:  rt,
			closed: make(chan struct{}),
		}
		m.listeners[key] = ml
		m.logf("[snimux] listening on %s (%d SNI route(s))", key, len(routes))
		go m.serve(ml)
	}
	return nil
}

// AddrForPort returns the bound listener address for a port (useful in tests with port=0 or fixed ports).
func (m *Manager) AddrForPort(listenAddr string, port int) string {
	addr := strings.TrimSpace(listenAddr)
	if addr == "" {
		addr = "0.0.0.0"
	}
	key := net.JoinHostPort(addr, strconv.Itoa(port))
	m.mu.Lock()
	defer m.mu.Unlock()
	if ml, ok := m.listeners[key]; ok {
		return ml.ln.Addr().String()
	}
	return ""
}

// Stop closes all active SNI mux listeners cleanly.
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, ml := range m.listeners {
		ml.close()
		delete(m.listeners, key)
	}
}

func (m *Manager) serve(ml *muxListener) {
	for {
		conn, err := ml.ln.Accept()
		if err != nil {
			select {
			case <-ml.closed:
				return
			default:
				time.Sleep(25 * time.Millisecond)
				continue
			}
		}
		go m.handleConn(conn, ml.table)
	}
}

type closeWriter interface {
	CloseWrite() error
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(closeWriter); ok {
		_ = cw.CloseWrite()
	}
}

func (m *Manager) handleConn(client net.Conn, table *routeTable) {
	defer client.Close()

	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	sni, peeked, _ := ExtractClientHelloSNI(client)
	_ = client.SetReadDeadline(time.Time{})

	target := table.resolve(sni)
	if target == "" {
		return
	}

	upstream, err := net.DialTimeout("tcp", target, 5*time.Second)
	if err != nil {
		return
	}
	defer upstream.Close()

	var reader net.Conn = client
	if len(peeked) > 0 {
		reader = &prefixConn{
			Conn: client,
			r:    io.MultiReader(bytes.NewReader(peeked), client),
		}
	}

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, reader)
		closeWrite(upstream)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, upstream)
		closeWrite(client)
		done <- struct{}{}
	}()
	<-done
	<-done
}
