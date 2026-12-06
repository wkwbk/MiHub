package sysmon

import (
	"bufio"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

// Sampler collects host CPU, memory, uptime, and network throughput metrics.
type Sampler struct {
	mu             sync.Mutex
	startTime      time.Time
	cpuInfoChecked bool
	cpuCores       int
	cpuFreqMHz     float64
	hasPrevCPU     bool
	prevIdle       uint64
	prevTotal      uint64
	hasPrevProcCPU bool
	prevProcCPU    uint64
	hasPrevNet     bool
	prevSampleAt   time.Time
	prevRx         uint64
	prevTx         uint64
}

// NewSampler creates a new stateful host metrics sampler.
func NewSampler() *Sampler {
	return &Sampler{
		startTime: time.Now(),
	}
}

// Sample reads current host metrics and computes delta CPU% and rx/tx rates.
func (s *Sampler) Sample() *protocol.HostMetrics {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	var m *protocol.HostMetrics
	if runtime.GOOS == "linux" {
		m = s.sampleLinux(now)
	} else {
		m = s.sampleFallback(now)
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	m.AgentMemBytes = ms.Alloc
	m.AgentGoroutines = runtime.NumGoroutine()
	if d := now.Sub(s.startTime); d > 0 {
		m.AgentUptimeSec = uint64(d.Seconds())
	}
	return m
}

func (s *Sampler) sampleLinux(now time.Time) *protocol.HostMetrics {
	m := &protocol.HostMetrics{}

	if !s.cpuInfoChecked {
		s.cpuInfoChecked = true
		s.cpuCores = runtime.NumCPU()
		if raw, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			cores, freq := ParseProcCPUInfo(string(raw))
			if cores > 0 {
				s.cpuCores = cores
			}
			s.cpuFreqMHz = freq
		}
	}
	m.CPUCores = s.cpuCores
	m.CPUFreqMHz = s.cpuFreqMHz

	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		m.Load1 = ParseProcLoadAvg(string(raw))
	}

	var totalCPUDelta uint64
	if raw, err := os.ReadFile("/proc/stat"); err == nil {
		if idle, total, ok := ParseProcStatCPU(string(raw)); ok {
			if s.hasPrevCPU && total > s.prevTotal {
				totalCPUDelta = total - s.prevTotal
				totalDelta := float64(totalCPUDelta)
				var idleDelta float64
				if idle >= s.prevIdle {
					idleDelta = float64(idle - s.prevIdle)
				}
				pct := ((totalDelta - idleDelta) / totalDelta) * 100.0
				if pct < 0 {
					pct = 0
				} else if pct > 100 {
					pct = 100
				}
				m.CPUPercent = math.Round(pct*10) / 10
			}
			s.prevIdle = idle
			s.prevTotal = total
			s.hasPrevCPU = true
		}
	}

	if raw, err := os.ReadFile("/proc/self/stat"); err == nil {
		if procTicks, ok := ParseProcSelfStatCPU(string(raw)); ok {
			if s.hasPrevProcCPU && totalCPUDelta > 0 && procTicks >= s.prevProcCPU {
				pct := (float64(procTicks-s.prevProcCPU) / float64(totalCPUDelta)) * 100.0
				if pct < 0 {
					pct = 0
				} else if pct > 100 {
					pct = 100
				}
				rounded := math.Round(pct*10) / 10
				m.AgentCPUPercent = &rounded
			}
			s.prevProcCPU = procTicks
			s.hasPrevProcCPU = true
		}
	}

	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		rawText := string(raw)
		used, total := ParseProcMeminfo(rawText)
		m.MemUsedBytes = used
		m.MemTotalBytes = total
		swapUsed, swapTotal := ParseProcSwapinfo(rawText)
		m.SwapUsedBytes = swapUsed
		m.SwapTotalBytes = swapTotal
	}

	m.DiskUsedBytes, m.DiskTotalBytes = readRootDiskUsage()
	m.TCPConnections = countProcNetFile("/proc/net/tcp") + countProcNetFile("/proc/net/tcp6")
	m.UDPConnections = countProcNetFile("/proc/net/udp") + countProcNetFile("/proc/net/udp6")

	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		m.UptimeSec = ParseProcUptime(string(raw))
	} else {
		m.UptimeSec = uint64(now.Sub(s.startTime).Seconds())
	}

	if raw, err := os.ReadFile("/proc/net/dev"); err == nil {
		rx, tx := ParseProcNetDev(string(raw))
		m.RxTotalBytes = rx
		m.TxTotalBytes = tx
		if s.hasPrevNet {
			dt := now.Sub(s.prevSampleAt).Seconds()
			if dt > 0.05 {
				if rx >= s.prevRx {
					m.RxBytesPerSec = uint64(float64(rx-s.prevRx) / dt)
				}
				if tx >= s.prevTx {
					m.TxBytesPerSec = uint64(float64(tx-s.prevTx) / dt)
				}
			}
		}
		s.prevRx = rx
		s.prevTx = tx
		s.prevSampleAt = now
		s.hasPrevNet = true
	}

	return m
}

func (s *Sampler) sampleFallback(now time.Time) *protocol.HostMetrics {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	uptime := uint64(0)
	if d := now.Sub(s.startTime); d > 0 {
		uptime = uint64(d.Seconds())
	}
	return &protocol.HostMetrics{
		CPUPercent:    0,
		CPUCores:      runtime.NumCPU(),
		MemUsedBytes:  ms.Alloc,
		MemTotalBytes: ms.Sys,
		UptimeSec:     uptime,
		RxBytesPerSec: 0,
		TxBytesPerSec: 0,
	}
}

// ParseProcSelfStatCPU parses utime + stime (fields 14 and 15) from /proc/self/stat.
func ParseProcSelfStatCPU(raw string) (uint64, bool) {
	idx := strings.LastIndexByte(raw, ')')
	if idx < 0 || idx+1 >= len(raw) {
		return 0, false
	}
	fields := strings.Fields(raw[idx+1:])
	// After "(comm)", fields[0] is field 3 (state), so field 14 (utime) is fields[11] and field 15 (stime) is fields[12].
	if len(fields) < 13 {
		return 0, false
	}
	utime, err1 := strconv.ParseUint(fields[11], 10, 64)
	stime, err2 := strconv.ParseUint(fields[12], 10, 64)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return utime + stime, true
}

// ParseProcStatCPU parses the aggregate "cpu ..." line from /proc/stat.
func ParseProcStatCPU(raw string) (idle, total uint64, ok bool) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, 0, false
		}
		var sum uint64
		var idleVal uint64
		for i := 1; i < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return 0, 0, false
			}
			sum += v
			// fields[4] = idle, fields[5] = iowait
			if i == 4 || i == 5 {
				idleVal += v
			}
		}
		return idleVal, sum, true
	}
	return 0, 0, false
}

// ParseProcMeminfo extracts used and total physical memory in bytes from /proc/meminfo.
func ParseProcMeminfo(raw string) (used, total uint64) {
	var memTotalKB, memAvailKB, memFreeKB, buffersKB, cachedKB uint64
	var hasAvail bool

	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "MemTotal":
			memTotalKB = val
		case "MemAvailable":
			memAvailKB = val
			hasAvail = true
		case "MemFree":
			memFreeKB = val
		case "Buffers":
			buffersKB = val
		case "Cached":
			cachedKB = val
		}
	}

	if memTotalKB == 0 {
		return 0, 0
	}
	availKB := memAvailKB
	if !hasAvail {
		availKB = memFreeKB + buffersKB + cachedKB
	}
	if availKB > memTotalKB {
		availKB = memTotalKB
	}
	usedKB := memTotalKB - availKB
	return usedKB * 1024, memTotalKB * 1024
}

// ParseProcSwapinfo extracts used and total swap space in bytes from /proc/meminfo.
func ParseProcSwapinfo(raw string) (used, total uint64) {
	var swapTotalKB, swapFreeKB uint64
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "SwapTotal":
			swapTotalKB = val
		case "SwapFree":
			swapFreeKB = val
		}
	}
	if swapTotalKB == 0 {
		return 0, 0
	}
	if swapFreeKB > swapTotalKB {
		swapFreeKB = swapTotalKB
	}
	return (swapTotalKB - swapFreeKB) * 1024, swapTotalKB * 1024
}

// CountProcNetEntries counts socket entries in a /proc/net/{tcp,udp}[6] snapshot,
// excluding the column header line.
func CountProcNetEntries(raw string) int {
	n := 0
	for _, line := range strings.Split(raw, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	if n > 1 {
		return n - 1
	}
	return 0
}

func countProcNetFile(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			n++
		}
	}
	if n > 1 {
		return n - 1
	}
	return 0
}

// ParseProcNetDev sums receive and transmit bytes across all non-loopback interfaces.
func ParseProcNetDev(raw string) (rxBytes, txBytes uint64) {
	for _, line := range strings.Split(raw, "\n") {
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colon])
		if iface == "" || iface == "lo" {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 10 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 == nil {
			rxBytes += rx
		}
		if err2 == nil {
			txBytes += tx
		}
	}
	return rxBytes, txBytes
}

// ParseProcUptime parses host uptime seconds from /proc/uptime.
func ParseProcUptime(raw string) uint64 {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || f < 0 {
		return 0
	}
	return uint64(f)
}

// ParseProcCPUInfo extracts logical processor count and representative clock speed in MHz from /proc/cpuinfo.
func ParseProcCPUInfo(raw string) (cores int, freqMHz float64) {
	for _, line := range strings.Split(raw, "\n") {
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		val := strings.TrimSpace(line[colon+1:])
		switch key {
		case "processor":
			cores++
		case "cpu MHz":
			if freqMHz == 0 {
				if f, err := strconv.ParseFloat(val, 64); err == nil && f > 0 {
					freqMHz = math.Round(f)
				}
			}
		}
	}
	return cores, freqMHz
}

// ParseProcLoadAvg extracts the 1-minute load average from /proc/loadavg.
func ParseProcLoadAvg(raw string) float64 {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || f < 0 {
		return 0
	}
	return math.Round(f*100) / 100
}
