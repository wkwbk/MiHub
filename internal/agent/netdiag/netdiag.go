package netdiag

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

const (
	// MaxTargets caps the number of carrier probe endpoints configured globally.
	MaxTargets = 6
	// ModeFull identifies a diagnostic run that performs TCP probing and traceroute return-route analysis.
	ModeFull = "full"
	// ModeLatency identifies a lightweight periodic TCP latency & packet-loss probe without traceroute.
	ModeLatency = "latency"
)

// Target defines a carrier endpoint used for latency & backbone return-route diagnostics.
type Target = protocol.NetDiagTarget

var carrierRe = regexp.MustCompile(`^[A-Z0-9_-]{1,12}$`)

// DefaultTargets returns the standard 3-carrier diagnostic probes (China Telecom / Unicom / Mobile).
func DefaultTargets() []Target {
	return []Target{
		{Name: "广东电信", Carrier: "CT", Addr: "gd-ct-v4.ip.zstaticcdn.com:80"},
		{Name: "上海联通", Carrier: "CU", Addr: "sh-cu-v4.ip.zstaticcdn.com:80"},
		{Name: "北京移动", Carrier: "CM", Addr: "bj-cm-v4.ip.zstaticcdn.com:80"},
	}
}

// NormalizeTargets validates and normalizes a list of diagnostic targets.
// An empty slice returns (nil, nil), which callers treat as resetting to defaults.
func NormalizeTargets(targets []Target) ([]Target, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	if len(targets) > MaxTargets {
		return nil, fmt.Errorf("at most %d netdiag targets are allowed", MaxTargets)
	}
	seen := make(map[string]bool, len(targets))
	out := make([]Target, 0, len(targets))
	for i, raw := range targets {
		carrier := strings.ToUpper(strings.TrimSpace(raw.Carrier))
		if !carrierRe.MatchString(carrier) {
			return nil, fmt.Errorf("target #%d: carrier must be 1-12 chars of A-Z, 0-9, _ or -", i+1)
		}
		if seen[carrier] {
			return nil, fmt.Errorf("duplicate carrier %q", carrier)
		}
		seen[carrier] = true

		name := strings.TrimSpace(raw.Name)
		if name == "" {
			name = carrier
		}
		if utf8.RuneCountInString(name) > 32 {
			return nil, fmt.Errorf("target %s: name exceeds 32 characters", carrier)
		}

		addr := strings.TrimSpace(raw.Addr)
		if addr == "" || strings.ContainsAny(addr, " \t\r\n") {
			return nil, fmt.Errorf("target %s: invalid address %q", carrier, raw.Addr)
		}
		host, portStr, err := net.SplitHostPort(addr)
		if err != nil || strings.TrimSpace(host) == "" {
			return nil, fmt.Errorf("target %s: addr must be host:port", carrier)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("target %s: port must be between 1 and 65535", carrier)
		}
		out = append(out, Target{
			Name:    name,
			Carrier: carrier,
			Addr:    net.JoinHostPort(strings.TrimSpace(host), strconv.Itoa(port)),
		})
	}
	return out, nil
}

var ipv4TokenRe = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)

// ParseTracerouteHops extracts ordered unique non-private IPv4 hop addresses from traceroute/tracepath/tracert output.
func ParseTracerouteHops(output string) []string {
	seen := make(map[string]bool)
	var hops []string
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		// Skip header line ("traceroute to ...")
		if strings.HasPrefix(lower, "traceroute ") || strings.HasPrefix(lower, "tracing route ") {
			continue
		}
		matches := ipv4TokenRe.FindAllString(trimmed, -1)
		for _, m := range matches {
			ip := net.ParseIP(m)
			if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() {
				continue
			}
			s := ip.String()
			if !seen[s] {
				seen[s] = true
				hops = append(hops, s)
			}
			break // take primary hop IP per line
		}
	}
	return hops
}

// ClassifyBackboneRoute identifies well-known Chinese carrier backbones from hop IP prefixes.
func ClassifyBackboneRoute(hops []string) string {
	var has5943, has20297, has9929, has4837, hasCMIN2, hasCMI bool
	for _, h := range hops {
		switch {
		case strings.HasPrefix(h, "59.43."):
			has5943 = true
		case strings.HasPrefix(h, "202.97."):
			has20297 = true
		case strings.HasPrefix(h, "218.105.") || strings.HasPrefix(h, "210.51."):
			has9929 = true
		case strings.HasPrefix(h, "219.158."):
			has4837 = true
		case strings.HasPrefix(h, "223.120.") || strings.HasPrefix(h, "223.118."):
			hasCMIN2 = true
		case strings.HasPrefix(h, "223.119.") || strings.HasPrefix(h, "223.121."):
			hasCMI = true
		}
	}
	switch {
	case has5943 && !has20297:
		return "电信 CN2 GIA"
	case has5943 && has20297:
		return "电信 CN2 GT"
	case has20297:
		return "电信 163"
	case has9929:
		return "联通 9929"
	case has4837:
		return "联通 4837"
	case hasCMIN2:
		return "移动 CMIN2"
	case hasCMI:
		return "移动 CMI"
	default:
		return "直连 / 未识别"
	}
}

// ProbeTCP performs attempts TCP connects to addr, returning average RTT (ms) and packet loss (%).
func ProbeTCP(ctx context.Context, addr string, attempts int) (avgMs int64, lossPct float64, errMsg string) {
	return probeTCPWithTimeout(ctx, addr, attempts, 3*time.Second)
}

func probeTCPWithTimeout(ctx context.Context, addr string, attempts int, timeout time.Duration) (avgMs int64, lossPct float64, errMsg string) {
	if attempts <= 0 {
		attempts = 4
	}
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	var sumMs int64
	var okCount int
	var lastErr string
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err().Error()
			break
		}
		start := time.Now()
		d := net.Dialer{Timeout: timeout}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		_ = conn.Close()
		sumMs += max(1, time.Since(start).Milliseconds())
		okCount++
	}
	if okCount == 0 {
		return 0, 100, lastErr
	}
	loss := float64(attempts-okCount) * 100.0 / float64(attempts)
	return sumMs / int64(okCount), loss, ""
}

func runTraceroute(ctx context.Context, host string) []string {
	if ip := net.ParseIP(strings.TrimSpace(host)); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified()) {
		return nil
	}
	tCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		if bin, err := exec.LookPath("tracert"); err == nil {
			cmd = exec.CommandContext(tCtx, bin, "-d", "-w", "1000", "-h", "15", host)
		}
	} else {
		if bin, err := exec.LookPath("traceroute"); err == nil {
			cmd = exec.CommandContext(tCtx, bin, "-n", "-w", "1", "-q", "1", "-m", "15", host)
		} else if bin, err := exec.LookPath("tracepath"); err == nil {
			cmd = exec.CommandContext(tCtx, bin, "-n", "-m", "15", host)
		}
	}
	if cmd == nil {
		return nil
	}
	out, _ := cmd.CombinedOutput()
	return ParseTracerouteHops(string(out))
}

// RunLatencyDiag probes all targets concurrently with lightweight TCP handshakes (no traceroute).
func RunLatencyDiag(ctx context.Context, targets []Target) *protocol.NetDiagReport {
	if len(targets) == 0 {
		targets = DefaultTargets()
	}
	results := make([]protocol.NetDiagItem, len(targets))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t Target) {
			defer wg.Done()
			avgMs, lossPct, errMsg := probeTCPWithTimeout(ctx, t.Addr, 2, 2500*time.Millisecond)
			results[idx] = protocol.NetDiagItem{
				Name:    t.Name,
				Carrier: t.Carrier,
				Target:  t.Addr,
				AvgMs:   avgMs,
				LossPct: lossPct,
				Error:   errMsg,
			}
		}(i, tgt)
	}
	wg.Wait()
	return &protocol.NetDiagReport{
		TestedAt: time.Now().UTC().Format(time.RFC3339),
		Mode:     ModeLatency,
		Results:  results,
	}
}

// RunFullDiag probes all carrier targets concurrently and returns a structured NetDiagReport.
func RunFullDiag(ctx context.Context, targets []Target) *protocol.NetDiagReport {
	if len(targets) == 0 {
		targets = DefaultTargets()
	}
	results := make([]protocol.NetDiagItem, len(targets))
	var wg sync.WaitGroup
	for i, tgt := range targets {
		wg.Add(1)
		go func(idx int, t Target) {
			defer wg.Done()
			avgMs, lossPct, errMsg := ProbeTCP(ctx, t.Addr, 4)
			host, _, err := net.SplitHostPort(t.Addr)
			if err != nil {
				host = t.Addr
			}
			hops := runTraceroute(ctx, host)
			route := ClassifyBackboneRoute(hops)
			results[idx] = protocol.NetDiagItem{
				Name:    t.Name,
				Carrier: t.Carrier,
				Target:  t.Addr,
				AvgMs:   avgMs,
				LossPct: lossPct,
				Route:   route,
				Hops:    hops,
				Error:   errMsg,
			}
		}(i, tgt)
	}
	wg.Wait()
	nowStr := time.Now().UTC().Format(time.RFC3339)
	return &protocol.NetDiagReport{
		TestedAt:      nowStr,
		Mode:          ModeFull,
		RouteTestedAt: nowStr,
		Results:       results,
	}
}
