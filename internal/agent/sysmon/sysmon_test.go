package sysmon

import (
	"fmt"
	"math"
	"sync"
	"testing"
)

func TestParseProcStatCPU(t *testing.T) {
	raw1 := "cpu  1000 0 200 8000 500 0 0 0 0 0\ncpu0 500 0 100 4000 250 0 0 0 0 0\n"
	idle1, total1, ok := ParseProcStatCPU(raw1)
	if !ok {
		t.Fatalf("expected ok=true")
	}
	if idle1 != 8500 || total1 != 9700 {
		t.Fatalf("got idle=%d total=%d, want 8500/9700", idle1, total1)
	}

	raw2 := "cpu  1200 0 300 8500 500 0 0 0 0 0\n"
	idle2, total2, ok := ParseProcStatCPU(raw2)
	if !ok {
		t.Fatalf("expected ok=true for second sample")
	}
	if total2 <= total1 {
		t.Fatalf("expected total2 > total1")
	}
	pct := (float64(total2-total1) - float64(idle2-idle1)) / float64(total2-total1) * 100
	if pct < 37.0 || pct > 38.0 {
		t.Fatalf("unexpected delta cpuPercent %.2f, want ~37.5", pct)
	}
}

func TestRoundPercent2(t *testing.T) {
	cases := []struct {
		name string
		in   float64
		want float64
	}{
		{name: "one third", in: 100.0 / 3.0, want: 33.33},
		{name: "two thirds", in: 200.0 / 3.0, want: 66.67},
		{name: "round up half", in: 37.546, want: 37.55},
		{name: "negative", in: -0.5, want: 0},
		{name: "over 100", in: 101.25, want: 100},
		{name: "NaN", in: math.NaN(), want: 0},
		{name: "Inf", in: math.Inf(1), want: 0},
	}
	for _, tc := range cases {
		if got := roundPercent2(tc.in); got != tc.want {
			t.Fatalf("%s: roundPercent2(%v) = %v, want %v", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestParseProcSelfStatCPU(t *testing.T) {
	// Field 2 (comm) intentionally includes spaces and parentheses.
	raw := "12345 (mihub (worker)) S 1 12345 12345 0 -1 4194304 100 0 0 0 250 75 0 0 20 0 8 0 123456\n"
	ticks, ok := ParseProcSelfStatCPU(raw)
	if !ok {
		t.Fatalf("expected ok=true")
	}
	if ticks != 325 {
		t.Fatalf("got ticks=%d, want 325", ticks)
	}
	if _, ok := ParseProcSelfStatCPU("invalid"); ok {
		t.Fatalf("expected ok=false for invalid stat line")
	}
}

func TestParseProcMeminfo(t *testing.T) {
	raw := `MemTotal:        2048000 kB
MemFree:          120000 kB
MemAvailable:    1024000 kB
Buffers:           50000 kB
Cached:           800000 kB
`
	used, total := ParseProcMeminfo(raw)
	if total != 2048000*1024 {
		t.Fatalf("total mismatch: got %d", total)
	}
	if used != 1024000*1024 {
		t.Fatalf("used mismatch: got %d", used)
	}

	// Fallback when MemAvailable is absent
	rawNoAvail := `MemTotal:        1000 kB
MemFree:          200 kB
Buffers:           50 kB
Cached:           150 kB
`
	used2, total2 := ParseProcMeminfo(rawNoAvail)
	if total2 != 1000*1024 || used2 != 600*1024 {
		t.Fatalf("fallback meminfo mismatch: used=%d total=%d", used2, total2)
	}
}

func TestParseProcSwapinfo(t *testing.T) {
	raw := `MemTotal:        2048000 kB
SwapTotal:       1024000 kB
SwapFree:         256000 kB
`
	used, total := ParseProcSwapinfo(raw)
	if total != 1024000*1024 || used != 768000*1024 {
		t.Fatalf("swap mismatch: used=%d total=%d", used, total)
	}

	if u, tot := ParseProcSwapinfo("SwapTotal: 0 kB\nSwapFree: 0 kB\n"); u != 0 || tot != 0 {
		t.Fatalf("expected 0/0 for zero swap, got %d/%d", u, tot)
	}

	if u, tot := ParseProcSwapinfo("SwapTotal: 100 kB\nSwapFree: 150 kB\n"); u != 0 || tot != 100*1024 {
		t.Fatalf("expected clamped used=0 total=%d, got %d/%d", 100*1024, u, tot)
	}
}

func TestCountProcNetEntries(t *testing.T) {
	raw := "  sl  local_address rem_address   st tx_queue rx_queue\n" +
		"   0: 00000000:0016 00000000:0000 0A 00000000:00000000\n" +
		"   1: 0100007F:2765 00000000:0000 0A 00000000:00000000\n\n"
	if got := CountProcNetEntries(raw); got != 2 {
		t.Fatalf("expected 2 connections, got %d", got)
	}
	if got := CountProcNetEntries("  sl  local_address\n"); got != 0 {
		t.Fatalf("expected 0 for header-only, got %d", got)
	}
	if got := CountProcNetEntries(""); got != 0 {
		t.Fatalf("expected 0 for empty, got %d", got)
	}
}

func TestSamplerFallbackNoError(t *testing.T) {
	m := NewSampler().Sample()
	if m == nil {
		t.Fatalf("expected non-nil HostMetrics")
	}
	if m.AgentMemBytes == 0 {
		t.Fatalf("expected non-zero AgentMemBytes from runtime/metrics")
	}
}

func TestParseProcNetSockstat(t *testing.T) {
	raw4 := "sockets: used 210\nTCP: inuse 18 orphan 0 tw 7 alloc 25 mem 3\nUDP: inuse 5 mem 1\nUDPLITE: inuse 2\nRAW: inuse 0\n"
	tcp, udp := ParseProcNetSockstat(raw4)
	if tcp != 25 || udp != 7 {
		t.Fatalf("expected tcp=25 udp=7, got tcp=%d udp=%d", tcp, udp)
	}

	raw6 := "TCP6: inuse 6\nUDP6: inuse 3\nUDPLITE6: inuse 1\nRAW6: inuse 0\n"
	tcp6, udp6 := ParseProcNetSockstat6(raw6)
	if tcp6 != 6 || udp6 != 4 {
		t.Fatalf("expected tcp6=6 udp6=4, got tcp6=%d udp6=%d", tcp6, udp6)
	}

	if t0, u0 := ParseProcNetSockstat(""); t0 != 0 || u0 != 0 {
		t.Fatalf("expected 0/0 on empty sockstat, got %d/%d", t0, u0)
	}
}

func TestParseProcNetDev(t *testing.T) {
	raw := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1000000    1000    0    0    0     0          0         0  1000000    1000    0    0    0     0       0          0
  eth0: 5000000    5000    0    0    0     0          0         0  2000000    2000    0    0    0     0       0          0
 docker0: 250000    200    0    0    0     0          0         0   125000     100    0    0    0     0       0          0
`
	rx, tx := ParseProcNetDev(raw)
	if rx != 5250000 || tx != 2125000 {
		t.Fatalf("net dev mismatch: rx=%d tx=%d", rx, tx)
	}
}

func TestParseProcUptime(t *testing.T) {
	if got := ParseProcUptime("12345.67 9876.54\n"); got != 12345 {
		t.Fatalf("uptime mismatch: got %d", got)
	}
}

func TestRingLogCapacityAndConcurrency(t *testing.T) {
	rl := NewRingLog(50)
	for i := 1; i <= 65; i++ {
		_, _ = fmt.Fprintf(rl, "line %d\n", i)
	}
	lines := rl.Lines()
	if len(lines) != 50 {
		t.Fatalf("expected 50 lines, got %d", len(lines))
	}
	if lines[0] != "line 16" || lines[49] != "line 65" {
		t.Fatalf("unexpected ring bounds: first=%q last=%q", lines[0], lines[49])
	}

	// Partial chunk + concurrent writes
	_, _ = rl.Write([]byte("partial-start "))
	_, _ = rl.Write([]byte("partial-end\r\n"))
	lines = rl.Lines()
	if lines[len(lines)-1] != "partial-start partial-end" {
		t.Fatalf("unexpected partial line join: %q", lines[len(lines)-1])
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				rl.AppendLine(fmt.Sprintf("worker %d-%d", id, j))
			}
		}(g)
	}
	wg.Wait()
	if got := len(rl.Lines()); got != 50 {
		t.Fatalf("expected 50 lines after concurrent appends, got %d", got)
	}
}

func TestParseOSRelease(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "debian 12",
			raw:  "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nNAME=\"Debian GNU/Linux\"\nVERSION_ID=\"12\"\nID=debian\n",
			want: "Debian 12",
		},
		{
			name: "ubuntu 24.04",
			raw:  "NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nID=ubuntu\n",
			want: "Ubuntu 24.04",
		},
		{
			name: "alpine 3.20.3",
			raw:  "NAME=\"Alpine Linux\"\nID=alpine\nVERSION_ID=3.20.3\n",
			want: "Alpine 3.20",
		},
		{
			name: "rocky 9.4",
			raw:  "NAME=\"Rocky Linux\"\nVERSION_ID=\"9.4\"\nID=\"rocky\"\n",
			want: "Rocky 9.4",
		},
		{
			name: "centos stream 9",
			raw:  "NAME=\"CentOS Stream\"\nVERSION_ID=\"9\"\nID=\"centos\"\n",
			want: "CentOS 9",
		},
		{
			name: "arch rolling",
			raw:  "NAME=\"Arch Linux\"\nID=arch\nBUILD_ID=rolling\nVERSION_ID=20241201.0.1\n",
			want: "Arch",
		},
		{
			name: "opensuse tumbleweed",
			raw:  "NAME=\"openSUSE Tumbleweed\"\nID=\"opensuse-tumbleweed\"\nVERSION_ID=\"20241210\"\n",
			want: "openSUSE",
		},
		{
			name: "unknown custom distro",
			raw:  "# comment\nNAME='CustomDistro Linux'\nID=customdistro\nVERSION_ID='1.2.3'\n",
			want: "CustomDistro 1.2",
		},
		{
			name: "empty input",
			raw:  "\n# only comments\n",
			want: "",
		},
	}

	for _, tc := range cases {
		if got := ParseOSRelease(tc.raw); got != tc.want {
			t.Fatalf("%s: ParseOSRelease() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
