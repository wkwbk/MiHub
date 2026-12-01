package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wkwbk/MiSub-Go/internal/agent/sysmon"
)

func TestComputeXrayClientDiffAndZeroRestartApply(t *testing.T) {
	oldCfg := `{
  "inbounds": [
    {"tag":"api","listen":"127.0.0.1","port":10085,"protocol":"dokodemo-door","settings":{"address":"127.0.0.1"}},
    {"tag":"vless-443","listen":"0.0.0.0","port":443,"protocol":"vless","settings":{"decryption":"none","clients":[{"id":"u1","email":"alice@test"}]}}
  ],
  "outbounds": [{"tag":"direct","protocol":"freedom"}]
}`
	newCfgClientChange := `{
  "inbounds": [
    {"tag":"api","listen":"127.0.0.1","port":10085,"protocol":"dokodemo-door","settings":{"address":"127.0.0.1"}},
    {"tag":"vless-443","listen":"0.0.0.0","port":443,"protocol":"vless","settings":{"decryption":"none","clients":[{"id":"u1","email":"alice@test"},{"id":"u2","email":"bob@test"}]}}
  ],
  "outbounds": [{"tag":"direct","protocol":"freedom"}]
}`
	ops, ok := ComputeXrayClientDiff(oldCfg, newCfgClientChange)
	if !ok || len(ops) != 1 || ops[0].Action != "add" || ops[0].Email != "bob@test" {
		t.Fatalf("expected 1 add op for bob@test, got ok=%v ops=%+v", ok, ops)
	}

	// Port change must force full restart (canHotDiff=false)
	newCfgPortChange := `{
  "inbounds": [
    {"tag":"api","listen":"127.0.0.1","port":10085,"protocol":"dokodemo-door","settings":{"address":"127.0.0.1"}},
    {"tag":"vless-443","listen":"0.0.0.0","port":8443,"protocol":"vless","settings":{"decryption":"none","clients":[{"id":"u1","email":"alice@test"}]}}
  ],
  "outbounds": [{"tag":"direct","protocol":"freedom"}]
}`
	if _, ok := ComputeXrayClientDiff(oldCfg, newCfgPortChange); ok {
		t.Fatal("expected canHotDiff=false when port changes")
	}

	// Zero-restart ApplyConfig when supervisor is already running
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "xray-config.json")
	if err := os.WriteFile(cfgPath, []byte(oldCfg), 0o600); err != nil {
		t.Fatalf("write oldCfg: %v", err)
	}
	var hotCalled int
	sup := &XraySupervisor{
		xrayBin:    "sh", // resolvable cross-platform placeholder? Better test with validateFn/commandFn or existing go binary
		configPath: cfgPath,
		xrayAPI:    "127.0.0.1:10085",
		running:    true,
		logs:       sysmon.NewRingLog(50),
		hotDiffFn: func(binPath, apiAddr string, gotOps []XrayClientDiffOp) error {
			hotCalled++
			if len(gotOps) != 1 || gotOps[0].Email != "bob@test" {
				t.Fatalf("unexpected hotOps: %+v", gotOps)
			}
			return nil
		},
	}
	// Provide own executable as resolveBinary target so LookPath always succeeds
	exe, _ := os.Executable()
	sup.xrayBin = exe

	if err := sup.ApplyConfig(newCfgClientChange); err != nil {
		t.Fatalf("ApplyConfig hot diff failed: %v", err)
	}
	if hotCalled != 1 {
		t.Fatalf("expected hotDiffFn called once without restart, got %d", hotCalled)
	}
	disk, _ := os.ReadFile(cfgPath)
	if string(disk) != newCfgClientChange {
		t.Fatal("expected updated config written to disk after hot diff")
	}
}
