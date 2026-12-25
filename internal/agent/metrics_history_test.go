package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestMetricsRingBufferWrapAndDownsample(t *testing.T) {
	rb := newMetricsRingBuffer(5)
	base := time.Now().Add(-30 * time.Second).UnixMilli()
	for i := 0; i < 8; i++ {
		rb.push(protocol.MetricsSample{
			Timestamp:     base + int64(i)*1000,
			CPUPercent:    float64(i * 10),
			RxBytesPerSec: uint64(i * 100),
		})
	}

	got := rb.querySince(0, 10)
	if len(got) != 5 {
		t.Fatalf("expected 5 wrapped points, got %d", len(got))
	}
	if got[0].CPUPercent != 30 || got[4].CPUPercent != 70 {
		t.Fatalf("unexpected ring contents: first=%.1f last=%.1f", got[0].CPUPercent, got[4].CPUPercent)
	}

	ds := rb.querySince(0, 2)
	if len(ds) != 2 {
		t.Fatalf("expected 2 downsampled points, got %d", len(ds))
	}
	if ds[1].Timestamp != got[4].Timestamp {
		t.Fatalf("expected latest timestamp preserved in last bucket")
	}
}

func TestMetricsHistoryPreservesTwoDecimals(t *testing.T) {
	now := time.Now()
	sample := sampleFromHostMetrics(now, &protocol.HostMetrics{
		CPUPercent:    12.34,
		MemUsedBytes:  1,
		MemTotalBytes: 3,
	})
	if sample.CPUPercent != 12.34 {
		t.Fatalf("expected CPUPercent=12.34, got %v", sample.CPUPercent)
	}
	if sample.MemPercent != 33.33 {
		t.Fatalf("expected MemPercent=33.33, got %v", sample.MemPercent)
	}

	src := []protocol.MetricsSample{
		{Timestamp: 1000, CPUPercent: 10.01},
		{Timestamp: 2000, CPUPercent: 10.02},
		{Timestamp: 3000, CPUPercent: 10.02},
		{Timestamp: 4000, CPUPercent: 20.04},
	}
	ds := downsampleMetricsSamples(src, 2)
	if len(ds) != 2 {
		t.Fatalf("expected 2 downsampled points, got %d", len(ds))
	}
	if ds[0].CPUPercent != 10.02 {
		t.Fatalf("expected first bucket CPUPercent=10.02, got %v", ds[0].CPUPercent)
	}
	if ds[1].CPUPercent != 15.03 {
		t.Fatalf("expected second bucket CPUPercent=15.03, got %v", ds[1].CPUPercent)
	}
}

func TestHandleWorkerMetricsHistory(t *testing.T) {
	srv, err := NewMasterServer("test-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	workerID := "w-metrics-1"
	srv.mu.Lock()
	srv.state.Workers[workerID] = &protocol.WorkerInfo{
		ID:   workerID,
		Name: "Tokyo-1",
	}
	now := time.Now()
	srv.recordWorkerMetricsSampleLocked(workerID, now.Add(-10*time.Minute), &protocol.HostMetrics{
		CPUPercent:    12.5,
		MemUsedBytes:  512,
		MemTotalBytes: 1024,
	})
	srv.recordWorkerMetricsSampleLocked(workerID, now.Add(-30*time.Second), &protocol.HostMetrics{
		CPUPercent:     24.0,
		MemUsedBytes:   256,
		MemTotalBytes:  1024,
		RxBytesPerSec:  2048,
		TxBytesPerSec:  1024,
		TCPConnections: 42,
		UDPConnections: 5,
	})
	srv.state.TrafficHistory = map[string][]protocol.TrafficBucket{
		workerID: {{Hour: "2026-12-25 10:00", Up: 1024, Down: 4096}},
	}
	srv.mu.Unlock()

	rec2m := httptest.NewRecorder()
	req2m := httptest.NewRequest(http.MethodGet, "/api/v1/workers/"+workerID+"/metrics-history?window=2m", nil)
	srv.handleWorkerSubroutes(rec2m, req2m)
	if rec2m.Code != http.StatusOK {
		t.Fatalf("expected 200 for 2m history, got %d: %s", rec2m.Code, rec2m.Body.String())
	}
	var resp2m struct {
		Success        bool                       `json:"success"`
		Window         string                     `json:"window"`
		Samples        []protocol.MetricsSample   `json:"samples"`
		TrafficHistory []protocol.TrafficBucket   `json:"trafficHistory"`
		Panel          protocol.PanelRuntimeStats `json:"panel"`
	}
	if err := json.Unmarshal(rec2m.Body.Bytes(), &resp2m); err != nil {
		t.Fatalf("unmarshal 2m response: %v", err)
	}
	if !resp2m.Success || resp2m.Window != "2m" || len(resp2m.Samples) != 1 {
		t.Fatalf("unexpected 2m payload: %+v", resp2m)
	}
	if len(resp2m.TrafficHistory) != 1 || resp2m.TrafficHistory[0].Up != 1024 || resp2m.TrafficHistory[0].Down != 4096 {
		t.Fatalf("unexpected trafficHistory in metrics-history: %+v", resp2m.TrafficHistory)
	}
	if resp2m.Samples[0].MemPercent != 25 || resp2m.Samples[0].TCPConnections != 42 {
		t.Fatalf("unexpected sample values: %+v", resp2m.Samples[0])
	}
	if resp2m.Panel.Goroutines <= 0 {
		t.Fatalf("expected positive panel goroutines, got %+v", resp2m.Panel)
	}

	rec15m := httptest.NewRecorder()
	req15m := httptest.NewRequest(http.MethodGet, "/api/v1/workers/"+workerID+"/metrics-history?window=15m", nil)
	srv.handleWorkerSubroutes(rec15m, req15m)
	if rec15m.Code != http.StatusOK {
		t.Fatalf("expected 200 for 15m history, got %d", rec15m.Code)
	}
	var resp15m struct {
		Samples []protocol.MetricsSample `json:"samples"`
	}
	if err := json.Unmarshal(rec15m.Body.Bytes(), &resp15m); err != nil {
		t.Fatalf("unmarshal 15m response: %v", err)
	}
	if len(resp15m.Samples) != 2 {
		t.Fatalf("expected 2 samples in 15m window, got %d", len(resp15m.Samples))
	}

	stats := srv.readPanelRuntimeStats()
	if stats.MemAllocBytes == 0 || stats.MemSysBytes == 0 || stats.Goroutines <= 0 {
		t.Fatalf("expected positive runtime/metrics stats, got %+v", stats)
	}
}
