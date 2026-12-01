package netdiag

import (
	"context"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

// Target defines a carrier endpoint used for latency & backbone return-route diagnostics.
type Target struct {
	Name    string
	Carrier string
	Addr    string
}

// DefaultTargets returns the standard 3-carrier diagnostic probes (China Telecom / Unicom / Mobile).
func DefaultTargets() []Target {
	return []Target{
		{Name: "广东电信", Carrier: "CT", Addr: "gd.189.cn:443"},
		{Name: "上海联通", Carrier: "CU", Addr: "sh.10010.com:443"},
		{Name: "北京移动", Carrier: "CM", Addr: "bj.10086.cn:443"},
	}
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
	if attempts <= 0 {
		attempts = 4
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
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		_ = conn.Close()
		sumMs += maxInt64(1, time.Since(start).Milliseconds())
		okCount++
	}
	if okCount == 0 {
		return 0, 100, lastErr
	}
	loss := float64(attempts-okCount) * 100.0 / float64(attempts)
	return sumMs / int64(okCount), loss, ""
}

func runTraceroute(ctx context.Context, host string) []string {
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
	return &protocol.NetDiagReport{
		TestedAt: time.Now().UTC().Format(time.RFC3339),
		Results:  results,
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
