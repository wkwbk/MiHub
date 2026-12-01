package stats

import (
	"testing"
)

func TestParseStatsOutputJSONAndLegacy(t *testing.T) {
	jsonRaw := []byte(`{
		"stat": [
			{"name": "user>>>alice>>>traffic>>>uplink", "value": "1024"},
			{"name": "user>>>alice>>>traffic>>>downlink", "value": 4096},
			{"name": "inbound>>>vless-443>>>traffic>>>uplink", "value": 1024},
			{"name": "inbound>>>vless-443>>>traffic>>>downlink", "value": "4096"},
			{"name": "outbound>>>direct>>>traffic>>>uplink", "value": 9999}
		]
	}`)

	rep, err := ParseStatsOutput(jsonRaw)
	if err != nil {
		t.Fatalf("ParseStatsOutput JSON failed: %v", err)
	}
	if rep.Users["alice"].Up != 1024 || rep.Users["alice"].Down != 4096 {
		t.Fatalf("unexpected user alice traffic: %+v", rep.Users["alice"])
	}
	if rep.Inbounds["vless-443"].Up != 1024 || rep.Inbounds["vless-443"].Down != 4096 {
		t.Fatalf("unexpected inbound traffic: %+v", rep.Inbounds["vless-443"])
	}

	legacyRaw := []byte(`
stat: <
  name: "user>>>bob>>>traffic>>>uplink"
  value: 500
>
stat: <
  name: "user>>>bob>>>traffic>>>downlink"
  value: 1500
>
`)
	rep2, err := ParseStatsOutput(legacyRaw)
	if err != nil {
		t.Fatalf("ParseStatsOutput legacy failed: %v", err)
	}
	if rep2.Users["bob"].Up != 500 || rep2.Users["bob"].Down != 1500 {
		t.Fatalf("unexpected legacy user bob traffic: %+v", rep2.Users["bob"])
	}
}

func TestDeltaBufferMergeBackOnFailure(t *testing.T) {
	buf := NewDeltaBuffer()
	rep1, _ := ParseStatsOutput([]byte(`{"stat":[{"name":"user>>>u1>>>traffic>>>uplink","value":100}]}`))
	rep2, _ := ParseStatsOutput([]byte(`{"stat":[{"name":"user>>>u1>>>traffic>>>uplink","value":250},{"name":"user>>>u1>>>traffic>>>downlink","value":500}]}`))

	buf.Add(rep1)
	taken := buf.Take()
	if taken == nil || taken.Users["u1"].Up != 100 {
		t.Fatalf("expected 100 up, got %+v", taken)
	}

	// Simulate failed heartbeat -> merge back + new delta arrives
	buf.Add(taken)
	buf.Add(rep2)

	merged := buf.Take()
	if merged == nil || merged.Users["u1"].Up != 350 || merged.Users["u1"].Down != 500 {
		t.Fatalf("expected merged 350 up / 500 down, got %+v", merged)
	}
	if buf.Take() != nil {
		t.Fatal("expected empty buffer after Take()")
	}
}
