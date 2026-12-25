package netdiag

import (
	"context"
	"net"
	"slices"
	"testing"
)

func TestClassifyBackboneRouteAndParseHops(t *testing.T) {
	sample := `traceroute to gd.189.cn (113.108.1.1), 15 hops max, 60 byte packets
 1  10.0.0.1  0.412 ms
 2  192.168.1.1  1.120 ms
 3  59.43.130.1  2.345 ms
 4  59.43.246.10  15.100 ms
 5  113.108.1.1  38.200 ms
`
	hops := ParseTracerouteHops(sample)
	want := []string{"59.43.130.1", "59.43.246.10", "113.108.1.1"}
	if !slices.Equal(hops, want) {
		t.Fatalf("ParseTracerouteHops got %v, want %v", hops, want)
	}

	cases := []struct {
		hops []string
		want string
	}{
		{[]string{"59.43.130.1", "113.108.1.1"}, "电信 CN2 GIA"},
		{[]string{"202.97.33.1", "59.43.10.1"}, "电信 CN2 GT"},
		{[]string{"202.97.33.1"}, "电信 163"},
		{[]string{"218.105.2.1"}, "联通 9929"},
		{[]string{"219.158.3.1"}, "联通 4837"},
		{[]string{"223.120.2.1"}, "移动 CMIN2"},
		{[]string{"223.119.1.1"}, "移动 CMI"},
		{[]string{"1.1.1.1"}, "直连 / 未识别"},
	}
	for _, tc := range cases {
		if got := ClassifyBackboneRoute(tc.hops); got != tc.want {
			t.Fatalf("ClassifyBackboneRoute(%v) = %q, want %q", tc.hops, got, tc.want)
		}
	}
}

func TestProbeTCPLoopback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	avgMs, lossPct, errMsg := ProbeTCP(context.Background(), ln.Addr().String(), 3)
	if errMsg != "" || lossPct != 0 || avgMs <= 0 {
		t.Fatalf("unexpected ProbeTCP result: avgMs=%d loss=%v err=%q", avgMs, lossPct, errMsg)
	}
}

func TestDefaultTargetsAndNormalizeTargets(t *testing.T) {
	defs := DefaultTargets()
	if len(defs) != 3 {
		t.Fatalf("expected 3 default targets, got %d", len(defs))
	}
	if defs[0].Addr != "gd-ct-v4.ip.zstaticcdn.com:80" ||
		defs[1].Addr != "sh-cu-v4.ip.zstaticcdn.com:80" ||
		defs[2].Addr != "bj-cm-v4.ip.zstaticcdn.com:80" {
		t.Fatalf("unexpected default targets: %+v", defs)
	}

	if norm, err := NormalizeTargets(nil); err != nil || len(norm) != 0 {
		t.Fatalf("expected empty slice reset to pass, got norm=%+v err=%v", norm, err)
	}

	valid, err := NormalizeTargets([]Target{
		{Carrier: " ct ", Name: " 电信 ", Addr: " 1.1.1.1:80 "},
		{Carrier: "cu_99", Name: "", Addr: "example.com:443"},
	})
	if err != nil {
		t.Fatalf("NormalizeTargets valid failed: %v", err)
	}
	if valid[0].Carrier != "CT" || valid[0].Name != "电信" || valid[0].Addr != "1.1.1.1:80" {
		t.Fatalf("unexpected normalized target[0]: %+v", valid[0])
	}
	if valid[1].Carrier != "CU_99" || valid[1].Name != "CU_99" {
		t.Fatalf("expected empty name to fall back to carrier, got %+v", valid[1])
	}

	invalidCases := [][]Target{
		{{Carrier: "CT", Addr: "1.1.1.1:80"}, {Carrier: "ct", Addr: "2.2.2.2:80"}},
		{{Carrier: "bad carrier!", Addr: "1.1.1.1:80"}},
		{{Carrier: "CT", Addr: "1.1.1.1"}},
		{{Carrier: "CT", Addr: "1.1.1.1:99999"}},
		make([]Target, MaxTargets+1),
	}
	for i, tc := range invalidCases {
		if _, err := NormalizeTargets(tc); err == nil {
			t.Fatalf("expected invalid case #%d to fail", i)
		}
	}
}

func TestRunLatencyDiagLoopback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	rep := RunLatencyDiag(context.Background(), []Target{
		{Name: "Local", Carrier: "CT", Addr: ln.Addr().String()},
	})
	if rep == nil || rep.Mode != ModeLatency || len(rep.Results) != 1 {
		t.Fatalf("unexpected latency report: %+v", rep)
	}
	item := rep.Results[0]
	if item.Error != "" || item.LossPct != 0 || item.AvgMs <= 0 || len(item.Hops) != 0 || item.Route != "" {
		t.Fatalf("unexpected latency item: %+v", item)
	}
}
