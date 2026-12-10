package stats

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"golang.org/x/net/http2"
)

const (
	defaultXrayAPIAddr   = "127.0.0.1:10085"
	xrayQueryStatsPath   = "/xray.app.stats.command.StatsService/QueryStats"
	xrayGetOnlineIPsPath = "/xray.app.stats.command.StatsService/GetStatsOnlineIpList"
	maxGRPCResponseBytes = 16 << 20
)

// gRPC frame: compressed=0, length=2, protobuf QueryStatsRequest{reset: true} (field 2, varint 1).
var grpcQueryStatsResetReq = []byte{0x00, 0x00, 0x00, 0x00, 0x02, 0x10, 0x01}

var xrayGRPCClient = &http.Client{
	Transport: &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
		ReadIdleTimeout: 30 * time.Second,
		PingTimeout:     5 * time.Second,
	},
}

var (
	xrayLookPathMu    sync.Mutex
	xrayLookPathInput string
	xrayLookPathRes   string
)

type grpcStatusError struct {
	code    string
	message string
}

func (e *grpcStatusError) Error() string {
	if e.message != "" {
		return fmt.Sprintf("grpc status %s: %s", e.code, e.message)
	}
	return fmt.Sprintf("grpc status %s", e.code)
}

var errUnsupportedGRPCCompression = errors.New("unsupported grpc compressed response")

func cachedLookPath(bin string) (string, error) {
	xrayLookPathMu.Lock()
	if bin == xrayLookPathInput && xrayLookPathRes != "" {
		res := xrayLookPathRes
		xrayLookPathMu.Unlock()
		return res, nil
	}
	xrayLookPathMu.Unlock()

	resolved, err := exec.LookPath(bin)
	if err != nil {
		return "", err
	}
	xrayLookPathMu.Lock()
	xrayLookPathInput = bin
	xrayLookPathRes = resolved
	xrayLookPathMu.Unlock()
	return resolved, nil
}

func normalizeXrayAPIAddr(apiServer string) string {
	trimmed := strings.TrimSpace(apiServer)
	if trimmed == "" {
		return defaultXrayAPIAddr
	}
	trimmed = strings.TrimPrefix(trimmed, "http://")
	trimmed = strings.TrimPrefix(trimmed, "https://")
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" {
		return defaultXrayAPIAddr
	}
	return trimmed
}

// QueryXrayStats queries Xray's StatsService/QueryStats (with reset=true) over a pooled
// HTTP/2 (h2c) gRPC connection, avoiding periodic child-process fork/exec overhead.
// It falls back to invoking `xray api statsquery` only when the endpoint does not support gRPC.
func QueryXrayStats(ctx context.Context, xrayBin, apiServer string) (*protocol.TrafficReport, error) {
	rep, err := QueryXrayStatsGRPC(ctx, apiServer)
	if err == nil {
		return rep, nil
	}
	var stErr *grpcStatusError
	if (errors.As(err, &stErr) && stErr.code == "12") || errors.Is(err, errUnsupportedGRPCCompression) {
		return queryXrayStatsCLI(ctx, xrayBin, apiServer)
	}
	return nil, err
}

// QueryXrayStatsGRPC queries Xray's gRPC StatsService/QueryStats directly over HTTP/2 h2c.
func QueryXrayStatsGRPC(ctx context.Context, apiServer string) (*protocol.TrafficReport, error) {
	addr := normalizeXrayAPIAddr(apiServer)
	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	endpoint := "http://" + addr + xrayQueryStatsPath
	req, err := http.NewRequestWithContext(qCtx, http.MethodPost, endpoint, bytes.NewReader(grpcQueryStatsResetReq))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")

	resp, err := xrayGRPCClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("xray grpc statsquery failed: %w", err)
	}
	defer resp.Body.Close()

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxGRPCResponseBytes+1))
	if readErr != nil {
		return nil, fmt.Errorf("xray grpc statsquery read: %w", readErr)
	}
	if len(raw) > maxGRPCResponseBytes {
		return nil, fmt.Errorf("xray grpc statsquery response exceeds %d bytes", maxGRPCResponseBytes)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("xray grpc statsquery HTTP %d", resp.StatusCode)
	}

	grpcStatus := strings.TrimSpace(resp.Trailer.Get("Grpc-Status"))
	if grpcStatus == "" {
		grpcStatus = strings.TrimSpace(resp.Header.Get("Grpc-Status"))
	}
	if grpcStatus != "" && grpcStatus != "0" {
		grpcMsg := strings.TrimSpace(resp.Trailer.Get("Grpc-Message"))
		if grpcMsg == "" {
			grpcMsg = strings.TrimSpace(resp.Header.Get("Grpc-Message"))
		}
		if decoded, decErr := url.PathUnescape(grpcMsg); decErr == nil && decoded != "" {
			grpcMsg = decoded
		}
		return nil, &grpcStatusError{code: grpcStatus, message: grpcMsg}
	}

	report := &protocol.TrafficReport{
		Users:    make(map[string]protocol.TrafficCounter),
		Inbounds: make(map[string]protocol.TrafficCounter),
	}
	if len(raw) == 0 {
		return report, nil
	}

	// Parse one or more gRPC length-prefixed frames in the response stream.
	rem := raw
	for len(rem) > 0 {
		if len(rem) < 5 {
			return nil, fmt.Errorf("xray grpc truncated frame header (%d bytes)", len(rem))
		}
		compressed := rem[0]
		frameLen := int(binary.BigEndian.Uint32(rem[1:5]))
		rem = rem[5:]
		if compressed != 0 {
			return nil, errUnsupportedGRPCCompression
		}
		if frameLen < 0 || frameLen > len(rem) {
			return nil, fmt.Errorf("xray grpc truncated frame body (want=%d have=%d)", frameLen, len(rem))
		}
		if err := decodeQueryStatsResponse(rem[:frameLen], report); err != nil {
			return nil, err
		}
		rem = rem[frameLen:]
	}
	return report, nil
}

// QueryXrayOnlineIPsGRPC queries Xray's StatsService/GetStatsOnlineIpList for each email
// over HTTP/2 h2c gRPC and returns sorted, normalized unique online client IPs per user.
func QueryXrayOnlineIPsGRPC(ctx context.Context, apiServer string, emails []string) (map[string][]string, error) {
	seen := make(map[string]struct{}, len(emails))
	targets := make([]string, 0, len(emails))
	for _, raw := range emails {
		e := strings.TrimSpace(raw)
		if e == "" {
			continue
		}
		if _, exists := seen[e]; exists {
			continue
		}
		seen[e] = struct{}{}
		targets = append(targets, e)
	}
	if len(targets) == 0 {
		return nil, nil
	}

	addr := normalizeXrayAPIAddr(apiServer)
	endpoint := "http://" + addr + xrayGetOnlineIPsPath
	qCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	out := make(map[string][]string)
	for i, email := range targets {
		frame := encodeGetStatsRequestFrame("user>>>" + email + ">>>online")
		req, err := http.NewRequestWithContext(qCtx, http.MethodPost, endpoint, bytes.NewReader(frame))
		if err != nil {
			return out, err
		}
		req.Header.Set("Content-Type", "application/grpc")
		req.Header.Set("TE", "trailers")

		resp, err := xrayGRPCClient.Do(req)
		if err != nil {
			if i == 0 && len(out) == 0 {
				return nil, fmt.Errorf("xray grpc online ip query failed: %w", err)
			}
			break
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxGRPCResponseBytes+1))
		_ = resp.Body.Close()
		if readErr != nil || len(raw) > maxGRPCResponseBytes || resp.StatusCode != http.StatusOK {
			continue
		}

		grpcStatus := strings.TrimSpace(resp.Trailer.Get("Grpc-Status"))
		if grpcStatus == "" {
			grpcStatus = strings.TrimSpace(resp.Header.Get("Grpc-Status"))
		}
		if grpcStatus == "12" {
			// Unimplemented on older Xray builds without online stats support.
			break
		}
		if grpcStatus == "2" || grpcStatus == "5" {
			// User has no active online IP record yet.
			continue
		}
		if grpcStatus != "" && grpcStatus != "0" {
			continue
		}
		if len(raw) == 0 {
			continue
		}

		ipSet := make(map[string]struct{})
		rem := raw
		for len(rem) >= 5 {
			compressed := rem[0]
			frameLen := int(binary.BigEndian.Uint32(rem[1:5]))
			rem = rem[5:]
			if compressed != 0 || frameLen < 0 || frameLen > len(rem) {
				break
			}
			ips, decErr := decodeGetStatsOnlineIPListResponse(rem[:frameLen])
			rem = rem[frameLen:]
			if decErr == nil {
				for _, ip := range ips {
					ipSet[ip] = struct{}{}
				}
			}
		}
		if len(ipSet) > 0 {
			list := make([]string, 0, len(ipSet))
			for ip := range ipSet {
				list = append(list, ip)
			}
			sort.Strings(list)
			out[email] = list
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func encodeGetStatsRequestFrame(name string) []byte {
	body := make([]byte, 0, 1+10+len(name))
	body = append(body, 0x0a) // field 1 (name), wire type 2 (bytes/string)
	body = binary.AppendUvarint(body, uint64(len(name)))
	body = append(body, name...)

	frame := make([]byte, 5+len(body))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(body)))
	copy(frame[5:], body)
	return frame
}

func decodeGetStatsOnlineIPListResponse(data []byte) ([]string, error) {
	ipSet := make(map[string]struct{})
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, fmt.Errorf("xray grpc invalid protobuf tag")
		}
		data = data[n:]
		fieldNum := tag >> 3
		wireType := tag & 0x7

		if fieldNum == 2 && wireType == 2 {
			msgLen, ln := binary.Uvarint(data)
			if ln <= 0 || msgLen > uint64(len(data)-ln) {
				return nil, fmt.Errorf("xray grpc invalid ip map entry length")
			}
			data = data[ln:]
			entryBytes := data[:int(msgLen)]
			data = data[int(msgLen):]

			rawIP, err := decodeMapEntryIP(entryBytes)
			if err != nil {
				return nil, err
			}
			if norm := NormalizeClientIP(rawIP); norm != "" {
				ipSet[norm] = struct{}{}
			}
			continue
		}
		var err error
		data, err = skipProtobufField(data, wireType)
		if err != nil {
			return nil, err
		}
	}
	out := make([]string, 0, len(ipSet))
	for ip := range ipSet {
		out = append(out, ip)
	}
	sort.Strings(out)
	return out, nil
}

func decodeMapEntryIP(data []byte) (string, error) {
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return "", fmt.Errorf("xray grpc invalid map entry tag")
		}
		data = data[n:]
		fieldNum := tag >> 3
		wireType := tag & 0x7
		if fieldNum == 1 && wireType == 2 {
			sLen, ln := binary.Uvarint(data)
			if ln <= 0 || sLen > uint64(len(data)-ln) {
				return "", fmt.Errorf("xray grpc invalid map key length")
			}
			data = data[ln:]
			return string(data[:int(sLen)]), nil
		}
		var err error
		data, err = skipProtobufField(data, wireType)
		if err != nil {
			return "", err
		}
	}
	return "", nil
}

func decodeQueryStatsResponse(data []byte, report *protocol.TrafficReport) error {
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return fmt.Errorf("xray grpc invalid protobuf tag")
		}
		data = data[n:]
		fieldNum := tag >> 3
		wireType := tag & 0x7

		if fieldNum == 1 && wireType == 2 {
			msgLen, ln := binary.Uvarint(data)
			if ln <= 0 || msgLen > uint64(len(data)-ln) {
				return fmt.Errorf("xray grpc invalid Stat length")
			}
			data = data[ln:]
			statBytes := data[:int(msgLen)]
			data = data[int(msgLen):]

			name, val, err := decodeStatMessage(statBytes)
			if err != nil {
				return err
			}
			if val > 0 && name != "" {
				applyStatEntry(report, name, val)
			}
			continue
		}
		var err error
		data, err = skipProtobufField(data, wireType)
		if err != nil {
			return err
		}
	}
	return nil
}

func decodeStatMessage(data []byte) (name string, value int64, err error) {
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			return "", 0, fmt.Errorf("xray grpc invalid Stat tag")
		}
		data = data[n:]
		fieldNum := tag >> 3
		wireType := tag & 0x7

		switch {
		case fieldNum == 1 && wireType == 2:
			sLen, ln := binary.Uvarint(data)
			if ln <= 0 || sLen > uint64(len(data)-ln) {
				return "", 0, fmt.Errorf("xray grpc invalid Stat.name length")
			}
			data = data[ln:]
			name = string(data[:int(sLen)])
			data = data[int(sLen):]
		case fieldNum == 2 && wireType == 0:
			uv, vn := binary.Uvarint(data)
			if vn <= 0 {
				return "", 0, fmt.Errorf("xray grpc invalid Stat.value varint")
			}
			data = data[vn:]
			value = int64(uv)
		default:
			data, err = skipProtobufField(data, wireType)
			if err != nil {
				return "", 0, err
			}
		}
	}
	return name, value, nil
}

func skipProtobufField(data []byte, wireType uint64) ([]byte, error) {
	switch wireType {
	case 0: // varint
		_, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, fmt.Errorf("xray grpc invalid varint")
		}
		return data[n:], nil
	case 1: // 64-bit
		if len(data) < 8 {
			return nil, fmt.Errorf("xray grpc truncated fixed64")
		}
		return data[8:], nil
	case 2: // length-delimited
		l, n := binary.Uvarint(data)
		if n <= 0 || l > uint64(len(data)-n) {
			return nil, fmt.Errorf("xray grpc invalid length-delimited field")
		}
		return data[n+int(l):], nil
	case 5: // 32-bit
		if len(data) < 4 {
			return nil, fmt.Errorf("xray grpc truncated fixed32")
		}
		return data[4:], nil
	default:
		return nil, fmt.Errorf("xray grpc unsupported wire type %d", wireType)
	}
}

func queryXrayStatsCLI(ctx context.Context, xrayBin, apiServer string) (*protocol.TrafficReport, error) {
	addr := normalizeXrayAPIAddr(apiServer)
	binPath, err := cachedLookPath(xrayBin)
	if err != nil {
		return nil, err
	}

	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(qCtx, binPath, "api", "statsquery", "--server="+addr, "-pattern", "", "-reset")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("xray api statsquery failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return ParseStatsOutput(out)
}

type jsonStatEntry struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
}

type jsonStatsPayload struct {
	Stat []jsonStatEntry `json:"stat"`
}

var legacyStatBlockRe = regexp.MustCompile(`name:\s*"([^"]+)"\s*value:\s*(\d+)`)

// ParseStatsOutput parses both Xray's modern JSON output and legacy protobuf text output.
func ParseStatsOutput(raw []byte) (*protocol.TrafficReport, error) {
	report := &protocol.TrafficReport{
		Users:    make(map[string]protocol.TrafficCounter),
		Inbounds: make(map[string]protocol.TrafficCounter),
	}

	trimmedBytes := bytes.TrimSpace(raw)
	if len(trimmedBytes) == 0 || bytes.Equal(trimmedBytes, []byte("{}")) {
		return report, nil
	}

	// 1. Try JSON format (Xray-core v1.8+ / v25+ / v26+)
	if trimmedBytes[0] == '{' {
		var payload jsonStatsPayload
		if err := json.Unmarshal(trimmedBytes, &payload); err == nil {
			for _, item := range payload.Stat {
				val, ok := parseInt64Any(item.Value)
				if !ok || val <= 0 {
					continue
				}
				applyStatEntry(report, item.Name, val)
			}
			return report, nil
		}
	}

	// 2. Fallback: legacy protobuf text format (`stat: < name: "..." value: 123 >`)
	matches := legacyStatBlockRe.FindAllStringSubmatch(string(trimmedBytes), -1)
	for _, m := range matches {
		if len(m) != 3 {
			continue
		}
		val, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil || val <= 0 {
			continue
		}
		applyStatEntry(report, m[1], val)
	}

	return report, nil
}

func parseInt64Any(v any) (int64, bool) {
	switch val := v.(type) {
	case float64:
		return int64(val), true
	case int64:
		return val, true
	case json.Number:
		n, err := val.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func applyStatEntry(report *protocol.TrafficReport, name string, value int64) {
	// Format:
	//   user>>>{email}>>>traffic>>>uplink|downlink
	//   inbound>>>{tag}>>>traffic>>>uplink|downlink
	const sep = ">>>"
	i1 := strings.Index(name, sep)
	if i1 <= 0 {
		return
	}
	kind := name[:i1]
	rest := name[i1+len(sep):]

	i2 := strings.Index(rest, sep)
	if i2 <= 0 {
		return
	}
	key := rest[:i2]
	rest = rest[i2+len(sep):]

	i3 := strings.Index(rest, sep)
	if i3 <= 0 || rest[:i3] != "traffic" {
		return
	}
	dir := rest[i3+len(sep):]
	if strings.Contains(dir, sep) {
		return
	}

	switch kind {
	case "user":
		cur := report.Users[key]
		if dir == "uplink" {
			cur.Up += value
		} else if dir == "downlink" {
			cur.Down += value
		}
		report.Users[key] = cur
	case "inbound":
		cur := report.Inbounds[key]
		if dir == "uplink" {
			cur.Up += value
		} else if dir == "downlink" {
			cur.Down += value
		}
		report.Inbounds[key] = cur
	}
}

// IsEmpty returns true when there are no non-zero traffic counters in the report.
func IsEmpty(r *protocol.TrafficReport) bool {
	if r == nil {
		return true
	}
	for _, c := range r.Users {
		if c.Up > 0 || c.Down > 0 {
			return false
		}
	}
	for _, c := range r.Inbounds {
		if c.Up > 0 || c.Down > 0 {
			return false
		}
	}
	return true
}

// DeltaBuffer safely accumulates traffic deltas across failed telemetry push attempts so no traffic is lost.
type DeltaBuffer struct {
	mu       sync.Mutex
	users    map[string]protocol.TrafficCounter
	inbounds map[string]protocol.TrafficCounter
}

func NewDeltaBuffer() *DeltaBuffer {
	return &DeltaBuffer{
		users:    make(map[string]protocol.TrafficCounter),
		inbounds: make(map[string]protocol.TrafficCounter),
	}
}

// Add merges a newly collected report into the buffer.
func (b *DeltaBuffer) Add(r *protocol.TrafficReport) {
	if IsEmpty(r) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, v := range r.Users {
		cur := b.users[k]
		cur.Up += v.Up
		cur.Down += v.Down
		b.users[k] = cur
	}
	for k, v := range r.Inbounds {
		cur := b.inbounds[k]
		cur.Up += v.Up
		cur.Down += v.Down
		b.inbounds[k] = cur
	}
}

// Take atomically extracts and clears all pending deltas. Returns nil if empty.
func (b *DeltaBuffer) Take() *protocol.TrafficReport {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.users) == 0 && len(b.inbounds) == 0 {
		return nil
	}
	out := &protocol.TrafficReport{
		Users:    b.users,
		Inbounds: b.inbounds,
	}
	b.users = make(map[string]protocol.TrafficCounter)
	b.inbounds = make(map[string]protocol.TrafficCounter)
	return out
}
