package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

// QueryXrayStats invokes `xray api statsquery --server=<addr> -pattern "" -reset`
// to atomically pull and reset incremental traffic counters without external gRPC dependencies.
func QueryXrayStats(ctx context.Context, xrayBin, apiServer string) (*protocol.TrafficReport, error) {
	if strings.TrimSpace(apiServer) == "" {
		apiServer = "127.0.0.1:10085"
	}
	binPath, err := exec.LookPath(xrayBin)
	if err != nil {
		return nil, err
	}

	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(qCtx, binPath, "api", "statsquery", "--server="+apiServer, "-pattern", "", "-reset")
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

	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "{}" {
		return report, nil
	}

	// 1. Try JSON format (Xray-core v1.8+ / v25+ / v26+)
	if strings.HasPrefix(trimmed, "{") {
		var payload jsonStatsPayload
		if err := json.Unmarshal([]byte(trimmed), &payload); err == nil {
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
	matches := legacyStatBlockRe.FindAllStringSubmatch(trimmed, -1)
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
	parts := strings.Split(name, ">>>")
	if len(parts) != 4 || parts[2] != "traffic" {
		return
	}
	kind, key, dir := parts[0], parts[1], parts[3]
	if key == "" {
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
