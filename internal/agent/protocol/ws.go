package protocol

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

const (
	// WSReadLimit raises coder/websocket's default 32 KiB limit to support full rendered configs, certs, and logs.
	WSReadLimit int64 = 16 << 20
	// WSPingInterval is the keepalive ping interval on active Master <-> Worker WebSocket sessions.
	WSPingInterval = 20 * time.Second
	// WSPingTimeout bounds how long a peer may take to answer a WebSocket ping.
	WSPingTimeout = 10 * time.Second
	// WSWriteTimeout bounds single WebSocket control/data frame writes when the caller context has no shorter deadline.
	WSWriteTimeout = 15 * time.Second
)

// WSMessageType identifies a WebSocket frame payload type between Master and Worker.
type WSMessageType string

const (
	// Worker -> Master messages
	WSMsgRegister      WSMessageType = "register"
	WSMsgTelemetry     WSMessageType = "telemetry"
	WSMsgConfigAck     WSMessageType = "config_ack"
	WSMsgCommandResult WSMessageType = "command_result"
	WSMsgLogs          WSMessageType = "logs"
	WSMsgNetDiag       WSMessageType = "netdiag"

	// Master -> Worker messages
	WSMsgRegisterAck   WSMessageType = "register_ack"
	WSMsgConfigPush    WSMessageType = "config_push"
	WSMsgCommand       WSMessageType = "command"
	WSMsgRequestLogs   WSMessageType = "request_logs"
	WSMsgNetDiagConfig WSMessageType = "netdiag_config"
)

// WSEnvelope wraps all JSON messages sent over Master <-> Worker WebSocket connections.
type WSEnvelope struct {
	Type    WSMessageType   `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// WorkerRegisterAck acknowledges Worker registration on a newly opened WebSocket session.
type WorkerRegisterAck struct {
	OK             bool            `json:"ok"`
	WorkerID       string          `json:"workerId,omitempty"`
	ConfigHash     string          `json:"configHash,omitempty"`
	NetDiagTargets []NetDiagTarget `json:"netDiagTargets,omitempty"`
	Error          string          `json:"error,omitempty"`
}

// WorkerConfigPush pushes rendered proxy configurations from Master to Worker in real time.
type WorkerConfigPush struct {
	ConfigHash        string         `json:"configHash"`
	XrayConfig        string         `json:"xrayConfig,omitempty"`
	SingboxConfig     string         `json:"singboxConfig,omitempty"`
	PortHopping       []PortHopRule  `json:"portHopping,omitempty"`
	SniMux            []SniMuxConfig `json:"sniMux,omitempty"`
	SelfSignedDomains []string       `json:"selfSignedDomains,omitempty"`
}

// WorkerConfigAck reports the result of applying a pushed configuration on a Worker.
type WorkerConfigAck struct {
	ID          string            `json:"id,omitempty"`
	ConfigHash  string            `json:"configHash"`
	AppliedHash string            `json:"appliedHash"`
	ConfigSync  *ConfigSyncStatus `json:"configSync,omitempty"`
	OK          bool              `json:"ok"`
	Error       string            `json:"error,omitempty"`
}

// WorkerLogsRequest asks a connected Worker to immediately stream back recent ring logs.
type WorkerLogsRequest struct {
	Limit int `json:"limit,omitempty"`
}

type wsWriteEnvelope struct {
	Type    WSMessageType `json:"type"`
	Payload any           `json:"payload,omitempty"`
}

// WriteWSMessage marshals payload into a WSEnvelope and writes it as a text WebSocket frame.
func WriteWSMessage(ctx context.Context, conn *websocket.Conn, msgType WSMessageType, payload any) error {
	if conn == nil {
		return fmt.Errorf("websocket connection is nil")
	}
	frame, err := json.Marshal(wsWriteEnvelope{
		Type:    msgType,
		Payload: payload,
	})
	if err != nil {
		return err
	}
	writeCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		writeCtx, cancel = context.WithTimeout(ctx, WSWriteTimeout)
		defer cancel()
	}
	return conn.Write(writeCtx, websocket.MessageText, frame)
}

// ReadWSMessage reads one WebSocket frame and decodes its WSEnvelope.
func ReadWSMessage(ctx context.Context, conn *websocket.Conn) (WSEnvelope, error) {
	if conn == nil {
		return WSEnvelope{}, fmt.Errorf("websocket connection is nil")
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		return WSEnvelope{}, err
	}
	var env WSEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return WSEnvelope{}, fmt.Errorf("decode websocket envelope: %w", err)
	}
	return env, nil
}

// HTTPToWSURL converts an HTTP(S) or WS(S) URL into a normalized ws:// or wss:// WebSocket URL.
// When appendPath is true (Pull mode), defaultPath (e.g. "/api/v1/worker/ws") is appended unless already present.
// When appendPath is false (Dial mode), custom paths are preserved and defaultPath is used only if path is empty or "/".
func HTTPToWSURL(rawURL, defaultPath string, appendPath bool) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", fmt.Errorf("URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	if strings.TrimSpace(u.Host) == "" || strings.TrimSpace(u.Hostname()) == "" {
		return "", fmt.Errorf("URL host is required")
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
		u.Scheme = strings.ToLower(u.Scheme)
	default:
		return "", fmt.Errorf("unsupported URL scheme %q (expected http, https, ws, or wss)", u.Scheme)
	}
	if defaultPath != "" && !strings.HasPrefix(defaultPath, "/") {
		defaultPath = "/" + defaultPath
	}
	if appendPath {
		cleanPath := strings.TrimRight(u.Path, "/")
		if defaultPath != "" && !strings.HasSuffix(cleanPath, defaultPath) {
			u.Path = cleanPath + defaultPath
		} else {
			u.Path = cleanPath
		}
	} else {
		if strings.TrimSpace(u.Path) == "" || u.Path == "/" {
			if defaultPath != "" {
				u.Path = defaultPath
			}
		}
	}
	u.Fragment = ""
	return u.String(), nil
}

// WSToHTTPBaseURL converts a Master ws(s)/http(s) URL back to its HTTP(S) base URL without the /api/v1/worker/ws suffix.
func WSToHTTPBaseURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || strings.TrimSpace(u.Host) == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	case "http", "https":
		u.Scheme = strings.ToLower(u.Scheme)
	default:
		return ""
	}
	p := strings.TrimRight(u.Path, "/")
	p = strings.TrimSuffix(p, "/api/v1/worker/ws")
	u.Path = strings.TrimRight(p, "/")
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

// ValidateProxyURL validates an optional HTTP/HTTPS/SOCKS5 proxy URL and normalizes socks5h to socks5.
func ValidateProxyURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy URL: %w", err)
	}
	if strings.TrimSpace(u.Host) == "" || strings.TrimSpace(u.Hostname()) == "" {
		return nil, fmt.Errorf("proxy URL host is required")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5":
		u.Scheme = strings.ToLower(u.Scheme)
	case "socks5h":
		// Go's net/http Transport resolves hostnames remotely over socks5://.
		u.Scheme = "socks5"
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q (expected http, https, socks5, or socks5h)", u.Scheme)
	}
	return u, nil
}

// BuildWSHTTPClient builds an *http.Client suitable for WebSocket dialing (Timeout is strictly 0
// so hijacked connections are never aborted; dial timeouts must be enforced via context).
func BuildWSHTTPClient(proxyURL string, insecureSkipVerify bool) (*http.Client, error) {
	parsedProxy, err := ValidateProxyURL(proxyURL)
	if err != nil {
		return nil, err
	}
	proxyFn := http.ProxyFromEnvironment
	if parsedProxy != nil {
		proxyFn = http.ProxyURL(parsedProxy)
	}
	tr := &http.Transport{
		Proxy: proxyFn,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout: 15 * time.Second,
		ForceAttemptHTTP2:   false,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: insecureSkipVerify,
			MinVersion:         tls.VersionTLS12,
			NextProtos:         []string{"http/1.1"},
		},
	}
	return &http.Client{
		Timeout:   0,
		Transport: tr,
	}, nil
}

// RedactProxyURL masks embedded proxy credentials while preserving scheme and host for safe export/logging.
func RedactProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	if u.User != nil {
		u.User = url.User(u.User.Username())
	}
	return u.String()
}
