package sysmon

import (
	"io"
	"math"
	"os"
	"runtime"
	"runtime/metrics"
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
	memSamples     []metrics.Sample
	readBuf        []byte
}

// NewSampler creates a new stateful host metrics sampler.
func NewSampler() *Sampler {
	return &Sampler{
		startTime: time.Now(),
		memSamples: []metrics.Sample{
			{Name: "/memory/classes/heap/objects:bytes"},
			{Name: "/memory/classes/total:bytes"},
		},
		readBuf: make([]byte, 0, 8192),
	}
}

func (s *Sampler) readRuntimeMem() (heapObjects, totalSys uint64) {
	if len(s.memSamples) != 2 {
		s.memSamples = []metrics.Sample{
			{Name: "/memory/classes/heap/objects:bytes"},
			{Name: "/memory/classes/total:bytes"},
		}
	}
	metrics.Read(s.memSamples)
	if s.memSamples[0].Value.Kind() == metrics.KindUint64 {
		heapObjects = s.memSamples[0].Value.Uint64()
	}
	if s.memSamples[1].Value.Kind() == metrics.KindUint64 {
		totalSys = s.memSamples[1].Value.Uint64()
	}
	return heapObjects, totalSys
}

func (s *Sampler) readProcFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if cap(s.readBuf) < 8192 {
		s.readBuf = make([]byte, 0, 8192)
	}
	buf := s.readBuf[:0]
	for {
		if len(buf) == cap(buf) {
			next := make([]byte, len(buf), cap(buf)*2)
			copy(next, buf)
			buf = next
		}
		n, readErr := f.Read(buf[len(buf):cap(buf)])
		if n > 0 {
			buf = buf[:len(buf)+n]
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			s.readBuf = buf[:0]
			return "", readErr
		}
	}
	s.readBuf = buf
	return string(buf), nil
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

	heapObj, _ := s.readRuntimeMem()
	m.AgentMemBytes = heapObj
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
		if raw, err := s.readProcFile("/proc/cpuinfo"); err == nil {
			cores, freq := ParseProcCPUInfo(raw)
			if cores > 0 {
				s.cpuCores = cores
			}
			s.cpuFreqMHz = freq
		}
	}
	m.CPUCores = s.cpuCores
	m.CPUFreqMHz = s.cpuFreqMHz

	if raw, err := s.readProcFile("/proc/loadavg"); err == nil {
		m.Load1 = ParseProcLoadAvg(raw)
	}

	var totalCPUDelta uint64
	if raw, err := s.readProcFile("/proc/stat"); err == nil {
		if idle, total, ok := ParseProcStatCPU(raw); ok {
			if s.hasPrevCPU && total > s.prevTotal {
				totalCPUDelta = total - s.prevTotal
				totalDelta := float64(totalCPUDelta)
				var idleDelta float64
				if idle >= s.prevIdle {
					idleDelta = float64(idle - s.prevIdle)
				}
				pct := ((totalDelta - idleDelta) / totalDelta) * 100.0
				m.CPUPercent = roundPercent2(pct)
			}
			s.prevIdle = idle
			s.prevTotal = total
			s.hasPrevCPU = true
		}
	}

	if raw, err := s.readProcFile("/proc/self/stat"); err == nil {
		if procTicks, ok := ParseProcSelfStatCPU(raw); ok {
			if s.hasPrevProcCPU && totalCPUDelta > 0 && procTicks >= s.prevProcCPU {
				pct := (float64(procTicks-s.prevProcCPU) / float64(totalCPUDelta)) * 100.0
				rounded := roundPercent2(pct)
				m.AgentCPUPercent = &rounded
			}
			s.prevProcCPU = procTicks
			s.hasPrevProcCPU = true
		}
	}

	if raw, err := s.readProcFile("/proc/meminfo"); err == nil {
		used, total, swapUsed, swapTotal := parseProcMemAndSwap(raw)
		m.MemUsedBytes = used
		m.MemTotalBytes = total
		m.SwapUsedBytes = swapUsed
		m.SwapTotalBytes = swapTotal
	}

	m.DiskUsedBytes, m.DiskTotalBytes = readRootDiskUsage()
	if raw, err := s.readProcFile("/proc/net/sockstat"); err == nil {
		tcp, udp := ParseProcNetSockstat(raw)
		if raw6, err6 := s.readProcFile("/proc/net/sockstat6"); err6 == nil {
			tcp6, udp6 := ParseProcNetSockstat6(raw6)
			tcp += tcp6
			udp += udp6
		}
		m.TCPConnections = tcp
		m.UDPConnections = udp
	} else {
		m.TCPConnections = countProcNetFile("/proc/net/tcp") + countProcNetFile("/proc/net/tcp6")
		m.UDPConnections = countProcNetFile("/proc/net/udp") + countProcNetFile("/proc/net/udp6")
	}

	if raw, err := s.readProcFile("/proc/uptime"); err == nil {
		m.UptimeSec = ParseProcUptime(raw)
	} else {
		m.UptimeSec = uint64(now.Sub(s.startTime).Seconds())
	}

	if raw, err := s.readProcFile("/proc/net/dev"); err == nil {
		rx, tx := ParseProcNetDev(raw)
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
	heapObj, totalSys := s.readRuntimeMem()
	uptime := uint64(0)
	if d := now.Sub(s.startTime); d > 0 {
		uptime = uint64(d.Seconds())
	}
	return &protocol.HostMetrics{
		CPUPercent:    0,
		CPUCores:      runtime.NumCPU(),
		MemUsedBytes:  heapObj,
		MemTotalBytes: totalSys,
		UptimeSec:     uptime,
		RxBytesPerSec: 0,
		TxBytesPerSec: 0,
	}
}

func roundPercent2(pct float64) float64 {
	if math.IsNaN(pct) || math.IsInf(pct, 0) || pct <= 0 {
		return 0
	}
	if pct >= 100 {
		return 100
	}
	return math.Round(pct*100) / 100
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
	for rem := raw; rem != ""; {
		var line string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = ""
		}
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

func parseProcMemAndSwap(raw string) (memUsed, memTotal, swapUsed, swapTotal uint64) {
	var memTotalKB, memAvailKB, memFreeKB, buffersKB, cachedKB uint64
	var swapTotalKB, swapFreeKB uint64
	var hasAvail bool

	for rem := raw; rem != ""; {
		var line string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = ""
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		key := line[:colon]
		switch key {
		case "MemTotal", "MemAvailable", "MemFree", "Buffers", "Cached", "SwapTotal", "SwapFree":
		default:
			continue
		}
		rest := strings.TrimSpace(line[colon+1:])
		if sp := strings.IndexAny(rest, " \t"); sp > 0 {
			rest = rest[:sp]
		}
		val, err := strconv.ParseUint(rest, 10, 64)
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
		case "SwapTotal":
			swapTotalKB = val
		case "SwapFree":
			swapFreeKB = val
		}
	}

	if memTotalKB > 0 {
		availKB := memAvailKB
		if !hasAvail {
			availKB = memFreeKB + buffersKB + cachedKB
		}
		if availKB > memTotalKB {
			availKB = memTotalKB
		}
		memUsed = (memTotalKB - availKB) * 1024
		memTotal = memTotalKB * 1024
	}
	if swapTotalKB > 0 {
		if swapFreeKB > swapTotalKB {
			swapFreeKB = swapTotalKB
		}
		swapUsed = (swapTotalKB - swapFreeKB) * 1024
		swapTotal = swapTotalKB * 1024
	}
	return memUsed, memTotal, swapUsed, swapTotal
}

// ParseProcMeminfo extracts used and total physical memory in bytes from /proc/meminfo.
func ParseProcMeminfo(raw string) (used, total uint64) {
	used, total, _, _ = parseProcMemAndSwap(raw)
	return used, total
}

// ParseProcSwapinfo extracts used and total swap space in bytes from /proc/meminfo.
func ParseProcSwapinfo(raw string) (used, total uint64) {
	_, _, used, total = parseProcMemAndSwap(raw)
	return used, total
}

func parseSockstatField(rest, key string) int {
	fields := strings.Fields(rest)
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i] == key {
			if n, err := strconv.Atoi(fields[i+1]); err == nil && n > 0 {
				return n
			}
			return 0
		}
	}
	return 0
}

// ParseProcNetSockstat extracts TCP (inuse + tw) and UDP/UDPLITE (inuse) socket counts from /proc/net/sockstat.
func ParseProcNetSockstat(raw string) (tcp, udp int) {
	for rem := raw; rem != ""; {
		var line string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = ""
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		proto := strings.TrimSpace(line[:colon])
		rest := line[colon+1:]
		switch proto {
		case "TCP":
			tcp += parseSockstatField(rest, "inuse") + parseSockstatField(rest, "tw")
		case "UDP", "UDPLITE":
			udp += parseSockstatField(rest, "inuse")
		}
	}
	return tcp, udp
}

// ParseProcNetSockstat6 extracts IPv6 TCP and UDP/UDPLITE socket counts from /proc/net/sockstat6.
func ParseProcNetSockstat6(raw string) (tcp6, udp6 int) {
	for rem := raw; rem != ""; {
		var line string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = ""
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		proto := strings.TrimSpace(line[:colon])
		rest := line[colon+1:]
		switch proto {
		case "TCP6":
			tcp6 += parseSockstatField(rest, "inuse")
		case "UDP6", "UDPLITE6":
			udp6 += parseSockstatField(rest, "inuse")
		}
	}
	return tcp6, udp6
}

// CountProcNetEntries counts socket entries in a /proc/net/{tcp,udp}[6] snapshot,
// excluding the column header line.
func CountProcNetEntries(raw string) int {
	n := 0
	for rem := raw; rem != ""; {
		var line string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = ""
		}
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

	var buf [4096]byte
	lines := 0
	hasNonWS := false
	for {
		n, readErr := f.Read(buf[:])
		for i := 0; i < n; i++ {
			b := buf[i]
			if b == '\n' {
				if hasNonWS {
					lines++
					hasNonWS = false
				}
			} else if b != ' ' && b != '\t' && b != '\r' {
				hasNonWS = true
			}
		}
		if readErr != nil {
			break
		}
	}
	if hasNonWS {
		lines++
	}
	if lines > 1 {
		return lines - 1
	}
	return 0
}

// ParseProcNetDev sums receive and transmit bytes across all non-loopback interfaces.
func ParseProcNetDev(raw string) (rxBytes, txBytes uint64) {
	for rem := raw; rem != ""; {
		var line string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = ""
		}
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
	for rem := raw; rem != ""; {
		var line string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = ""
		}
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
