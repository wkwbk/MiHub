package agent

import (
	"math"
	"net/http"
	"runtime"
	"runtime/metrics"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

const (
	metricsRingCapacity      = 1200 // 1 hour at 3s telemetry cadence
	metricsQueryMaxPoints    = 180  // cap returned points for crisp SVG rendering
	metricsWindow2mDuration  = 2 * time.Minute
	metricsWindow15mDuration = 15 * time.Minute
	metricsWindow1hDuration  = 60 * time.Minute
)

type metricsRingBuffer struct {
	buf   []protocol.MetricsSample
	head  int // index of oldest element when full
	count int
}

func newMetricsRingBuffer(capacity int) *metricsRingBuffer {
	if capacity <= 0 {
		capacity = metricsRingCapacity
	}
	return &metricsRingBuffer{
		buf: make([]protocol.MetricsSample, capacity),
	}
}

func (r *metricsRingBuffer) push(sample protocol.MetricsSample) {
	if len(r.buf) == 0 {
		return
	}
	if r.count < len(r.buf) {
		idx := (r.head + r.count) % len(r.buf)
		r.buf[idx] = sample
		r.count++
		return
	}
	r.buf[r.head] = sample
	r.head = (r.head + 1) % len(r.buf)
}

func (r *metricsRingBuffer) snapshotSince(cutoffMs int64) []protocol.MetricsSample {
	if r == nil || r.count == 0 {
		return []protocol.MetricsSample{}
	}
	matchCount := 0
	for i := 0; i < r.count; i++ {
		if r.buf[(r.head+i)%len(r.buf)].Timestamp >= cutoffMs {
			matchCount++
		}
	}
	if matchCount == 0 {
		return []protocol.MetricsSample{}
	}
	matched := make([]protocol.MetricsSample, 0, matchCount)
	for i := 0; i < r.count; i++ {
		pt := r.buf[(r.head+i)%len(r.buf)]
		if pt.Timestamp >= cutoffMs {
			matched = append(matched, pt)
		}
	}
	return matched
}

func (r *metricsRingBuffer) querySince(cutoffMs int64, maxPoints int) []protocol.MetricsSample {
	matched := r.snapshotSince(cutoffMs)
	if maxPoints <= 0 || len(matched) <= maxPoints {
		return matched
	}
	return downsampleMetricsSamples(matched, maxPoints)
}

// downsampleMetricsSamples reduces a dense series into at most targetCount evenly bucketed samples,
// averaging percentages/rates while preserving the latest timestamp per bucket.
func downsampleMetricsSamples(src []protocol.MetricsSample, targetCount int) []protocol.MetricsSample {
	n := len(src)
	if targetCount <= 1 || n <= targetCount {
		return src
	}
	out := make([]protocol.MetricsSample, 0, targetCount)
	step := float64(n) / float64(targetCount)
	for i := 0; i < targetCount; i++ {
		start := int(math.Floor(float64(i) * step))
		end := int(math.Floor(float64(i+1) * step))
		if end <= start {
			end = start + 1
		}
		if end > n {
			end = n
		}
		var (
			cpuSum, memSum, swapSum, diskSum float64
			rxSum, txSum                     uint64
			tcpSum, udpSum                   int
		)
		cnt := end - start
		for j := start; j < end; j++ {
			s := src[j]
			cpuSum += s.CPUPercent
			memSum += s.MemPercent
			swapSum += s.SwapPercent
			diskSum += s.DiskPercent
			rxSum += s.RxBytesPerSec
			txSum += s.TxBytesPerSec
			tcpSum += s.TCPConnections
			udpSum += s.UDPConnections
		}
		fCnt := float64(cnt)
		uCnt := uint64(cnt)
		out = append(out, protocol.MetricsSample{
			Timestamp:      src[end-1].Timestamp,
			CPUPercent:     round2(cpuSum / fCnt),
			MemPercent:     round2(memSum / fCnt),
			SwapPercent:    round2(swapSum / fCnt),
			DiskPercent:    round2(diskSum / fCnt),
			RxBytesPerSec:  rxSum / uCnt,
			TxBytesPerSec:  txSum / uCnt,
			TCPConnections: tcpSum / cnt,
			UDPConnections: udpSum / cnt,
		})
	}
	return out
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return math.Round(v*100) / 100
}

func calcPercent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	pct := (float64(used) / float64(total)) * 100.0
	if pct > 100 {
		pct = 100
	}
	return round2(pct)
}

func sampleFromHostMetrics(now time.Time, m *protocol.HostMetrics) protocol.MetricsSample {
	if m == nil {
		return protocol.MetricsSample{Timestamp: now.UnixMilli()}
	}
	return protocol.MetricsSample{
		Timestamp:      now.UnixMilli(),
		CPUPercent:     round2(m.CPUPercent),
		MemPercent:     calcPercent(m.MemUsedBytes, m.MemTotalBytes),
		SwapPercent:    calcPercent(m.SwapUsedBytes, m.SwapTotalBytes),
		DiskPercent:    calcPercent(m.DiskUsedBytes, m.DiskTotalBytes),
		RxBytesPerSec:  m.RxBytesPerSec,
		TxBytesPerSec:  m.TxBytesPerSec,
		TCPConnections: m.TCPConnections,
		UDPConnections: m.UDPConnections,
	}
}

func parseMetricsWindow(raw string) (label string, dur time.Duration) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "15m":
		return "15m", metricsWindow15mDuration
	case "1h", "60m":
		return "1h", metricsWindow1hDuration
	default:
		return "2m", metricsWindow2mDuration
	}
}

type metricsHistoryStore struct {
	mu       sync.RWMutex
	byWorker map[string]*metricsRingBuffer
}

func (h *metricsHistoryStore) Record(workerID string, now time.Time, m *protocol.HostMetrics) {
	if m == nil || strings.TrimSpace(workerID) == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.byWorker == nil {
		h.byWorker = make(map[string]*metricsRingBuffer)
	}
	rb := h.byWorker[workerID]
	if rb == nil {
		rb = newMetricsRingBuffer(metricsRingCapacity)
		h.byWorker[workerID] = rb
	}
	rb.push(sampleFromHostMetrics(now, m))
}

func (h *metricsHistoryStore) SnapshotSince(workerID string, cutoffMs int64) []protocol.MetricsSample {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.byWorker[workerID].snapshotSince(cutoffMs)
}

func (h *metricsHistoryStore) Delete(workerID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.byWorker, workerID)
}

func (h *metricsHistoryStore) PruneExcept(valid map[string]*protocol.WorkerInfo) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pruneWorkerMap(h.byWorker, valid)
}

func (s *MasterServer) recordWorkerMetricsSampleLocked(workerID string, now time.Time, m *protocol.HostMetrics) {
	s.metricsHist.Record(workerID, now, m)
}

func (s *MasterServer) readPanelRuntimeStats() protocol.PanelRuntimeStats {
	samples := [2]metrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/total:bytes"},
	}
	metrics.Read(samples[:])

	var allocBytes, sysBytes uint64
	if samples[0].Value.Kind() == metrics.KindUint64 {
		allocBytes = samples[0].Value.Uint64()
	}
	if samples[1].Value.Kind() == metrics.KindUint64 {
		sysBytes = samples[1].Value.Uint64()
	}

	var uptime uint64
	if !s.startedAt.IsZero() {
		if d := time.Since(s.startedAt); d > 0 {
			uptime = uint64(d.Seconds())
		}
	}
	return protocol.PanelRuntimeStats{
		MemAllocBytes: allocBytes,
		MemSysBytes:   sysBytes,
		Goroutines:    runtime.NumGoroutine(),
		UptimeSec:     uptime,
	}
}

func (s *MasterServer) handleWorkerMetricsHistory(w http.ResponseWriter, r *http.Request, workerID string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	windowLabel, windowDur := parseMetricsWindow(r.URL.Query().Get("window"))
	cutoffMs := time.Now().Add(-windowDur).UnixMilli()

	s.mu.RLock()
	if _, exists := s.state.Workers[workerID]; !exists {
		s.mu.RUnlock()
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	trafficHist := append([]protocol.TrafficBucket(nil), s.state.TrafficHistory[workerID]...)
	s.mu.RUnlock()

	rawSamples := s.metricsHist.SnapshotSince(workerID, cutoffMs)

	samples := rawSamples
	if len(samples) > metricsQueryMaxPoints {
		samples = downsampleMetricsSamples(samples, metricsQueryMaxPoints)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"workerId":       workerID,
		"window":         windowLabel,
		"samples":        samples,
		"trafficHistory": trafficHist,
		"panel":          s.readPanelRuntimeStats(),
	})
}
