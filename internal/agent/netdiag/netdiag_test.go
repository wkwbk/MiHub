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
