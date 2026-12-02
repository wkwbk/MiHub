package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

// TestHelperCoreProcess acts as a deterministic mock xray/sing-box subprocess during unit tests.
func TestHelperCoreProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}

	args := os.Args
	sep := -1
	for i, a := range args {
		if a == "--" {
			sep = i
			break
		}
	}
	if sep < 0 || sep+1 >= len(args) {
		os.Exit(2)
	}
	cmdArgs := args[sep+1:]

	isTestMode := false
	cfgPath := ""
	for i := 0; i < len(cmdArgs); i++ {
		switch cmdArgs[i] {
		case "-test", "check":
			isTestMode = true
		case "-c":
			if i+1 < len(cmdArgs) {
				cfgPath = cmdArgs[i+1]
				i++
			}
		case "version":
			fmt.Println("Xray 26.11.9 (test-helper)")
			os.Exit(0)
		}
	}

	if !strings.HasSuffix(strings.ToLower(cfgPath), ".json") {
		fmt.Fprintf(os.Stderr, "core: Failed to get format of %s\n", cfgPath)
		os.Exit(23)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to open config %s: %v\n", cfgPath, err)
		os.Exit(23)
	}

	var doc struct {
		Mode string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		fmt.Fprintf(os.Stderr, "invalid json config: %v\n", err)
		os.Exit(23)
	}

	if isTestMode {
		if doc.Mode == "invalid" {
			fmt.Fprintln(os.Stderr, "validation error: invalid mode")
			os.Exit(23)
		}
		os.Exit(0)
	}

	if doc.Mode == "crash" || doc.Mode == "invalid" {
		fmt.Fprintln(os.Stderr, "startup error: failed to bind listener")
		os.Exit(23)
	}

	// Simulate a healthy running core until killed by the supervisor.
	time.Sleep(30 * time.Second)
	os.Exit(0)
}

func makeHelperCommandFn(t *testing.T) func(ctx context.Context, _ string, args ...string) *exec.Cmd {
	t.Helper()
	exe := os.Args[0]
	return func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		fullArgs := append([]string{"-test.run=^TestHelperCoreProcess$", "--"}, args...)
		var cmd *exec.Cmd
		if ctx != nil {
			cmd = exec.CommandContext(ctx, exe, fullArgs...)
		} else {
			cmd = exec.Command(exe, fullArgs...)
		}
		cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
		return cmd
	}
}

func TestXraySupervisorPreflightAndRollback(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "xray-config.json")
	sup := &XraySupervisor{
		xrayBin:      os.Args[0],
		configPath:   cfgPath,
		logs:         sysmon.NewRingLog(50),
		startupGrace: 150 * time.Millisecond,
		commandFn:    makeHelperCommandFn(t),
	}
	defer sup.Stop()

	goodCfg := `{"mode":"ok","version":1}`
	if err := sup.ApplyConfig(goodCfg); err != nil {
		t.Fatalf("initial ApplyConfig failed: %v", err)
	}
	running, lastErr := sup.Status()
	if !running || lastErr != "" {
		t.Fatalf("expected running xray with no error, got running=%v err=%q", running, lastErr)
	}

	// 1. Pre-flight check failure keeps active config & process untouched.
	badSyntaxCfg := `{"mode":"invalid"}`
	if err := sup.ApplyConfig(badSyntaxCfg); err == nil {
		t.Fatalf("expected pre-flight validation failure for invalid config")
	}
	running, lastErr = sup.Status()
	if !running || !strings.Contains(lastErr, "validation failed") {
		t.Fatalf("expected xray still running and validation error recorded, got running=%v err=%q", running, lastErr)
	}
	diskCfg, err := os.ReadFile(cfgPath)
	if err != nil || string(diskCfg) != goodCfg {
		t.Fatalf("expected config file untouched (%q), got %q (err=%v)", goodCfg, string(diskCfg), err)
	}

	// 2. Startup crash passes pre-flight but crashes within grace period -> rolls back to last-good.
	crashCfg := `{"mode":"crash","version":2}`
	if err := sup.ApplyConfig(crashCfg); err == nil {
		t.Fatalf("expected startup crash error to be returned")
	}
	running, lastErr = sup.Status()
	if !running || !strings.Contains(lastErr, "rolled back to last-known-good") {
		t.Fatalf("expected rollback to restore running state and record reason, got running=%v err=%q", running, lastErr)
	}
	diskCfg, err = os.ReadFile(cfgPath)
	if err != nil || string(diskCfg) != goodCfg {
		t.Fatalf("expected config file rolled back to %q, got %q (err=%v)", goodCfg, string(diskCfg), err)
	}
}

func TestSingboxSupervisorPreflightAndRollback(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "singbox-config.json")
	certsDir := filepath.Join(dir, "certs")
	sup := &SingboxSupervisor{
		bin:          os.Args[0],
		configPath:   cfgPath,
		certsDir:     certsDir,
		logs:         sysmon.NewRingLog(50),
		startupGrace: 150 * time.Millisecond,
		commandFn:    makeHelperCommandFn(t),
	}
	defer sup.Stop()

	goodCfg := `{"mode":"ok","inbounds":[]}`
	if err := sup.ApplyConfig(goodCfg); err != nil {
		t.Fatalf("initial sing-box ApplyConfig failed: %v", err)
	}
	running, lastErr := sup.Status()
	if !running || lastErr != "" {
		t.Fatalf("expected running sing-box with no error, got running=%v err=%q", running, lastErr)
	}

	// 1. Pre-flight check failure keeps active config & process untouched.
	if err := sup.ApplyConfig(`{"mode":"invalid"}`); err == nil {
		t.Fatalf("expected pre-flight validation failure for invalid sing-box config")
	}
	running, lastErr = sup.Status()
	if !running || !strings.Contains(lastErr, "validation failed") {
		t.Fatalf("expected sing-box still running and validation error recorded, got running=%v err=%q", running, lastErr)
	}
	diskCfg, err := os.ReadFile(cfgPath)
	if err != nil || string(diskCfg) != goodCfg {
		t.Fatalf("expected sing-box config untouched (%q), got %q (err=%v)", goodCfg, string(diskCfg), err)
	}

	// 2. Startup crash rolls back to last-known-good.
	if err := sup.ApplyConfig(`{"mode":"crash","inbounds":[]}`); err == nil {
		t.Fatalf("expected startup crash error for sing-box")
	}
	running, lastErr = sup.Status()
	if !running || !strings.Contains(lastErr, "rolled back to last-known-good") {
		t.Fatalf("expected sing-box rollback to restore running state, got running=%v err=%q", running, lastErr)
	}
	diskCfg, err = os.ReadFile(cfgPath)
	if err != nil || string(diskCfg) != goodCfg {
		t.Fatalf("expected sing-box config rolled back to %q, got %q (err=%v)", goodCfg, string(diskCfg), err)
	}

	// 3. Empty config stops sing-box and cleans config + last-good backup.
	if err := sup.ApplyConfig(""); err != nil {
		t.Fatalf("empty sing-box ApplyConfig failed: %v", err)
	}
	running, _ = sup.Status()
	if running {
		t.Fatalf("expected sing-box stopped when config is cleared")
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("expected config file removed when cleared")
	}
	if _, err := os.Stat(sup.lastGoodPath()); !os.IsNotExist(err) {
		t.Fatalf("expected last-good file removed when cleared")
	}
}

func TestSingboxAssetSuffix(t *testing.T) {
	cases := []struct {
		goos, goarch string
		wantSuffix   string
		wantZip      bool
		wantErr      bool
	}{
		{"linux", "amd64", "linux-amd64.tar.gz", false, false},
		{"linux", "arm64", "linux-arm64.tar.gz", false, false},
		{"windows", "amd64", "windows-amd64.zip", true, false},
		{"darwin", "arm64", "darwin-arm64.tar.gz", false, false},
		{"freebsd", "amd64", "", false, true},
	}
	for _, tc := range cases {
		gotSuffix, gotZip, err := singboxAssetSuffix(tc.goos, tc.goarch)
		if (err != nil) != tc.wantErr {
			t.Fatalf("%s/%s err=%v wantErr=%v", tc.goos, tc.goarch, err, tc.wantErr)
		}
		if gotSuffix != tc.wantSuffix || gotZip != tc.wantZip {
			t.Fatalf("%s/%s got (%q, %v), want (%q, %v)", tc.goos, tc.goarch, gotSuffix, gotZip, tc.wantSuffix, tc.wantZip)
		}
	}
}

func TestSupervisorInstalledVersionCaching(t *testing.T) {
	binName := "fake-core"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	tmpBin := filepath.Join(t.TempDir(), binName)
	if err := os.WriteFile(tmpBin, []byte("stub"), 0o755); err != nil {
		t.Fatalf("write stub binary: %v", err)
	}
	t0 := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	if err := os.Chtimes(tmpBin, t0, t0); err != nil {
		t.Fatalf("Chtimes t0: %v", err)
	}

	calls := 0
	cmdFn := func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		calls++
		return makeHelperCommandFn(t)(ctx, "", args...)
	}

	xSup := &XraySupervisor{xrayBin: tmpBin, commandFn: cmdFn}
	ok1, v1 := xSup.Installed()
	ok2, v2 := xSup.Installed()
	if !ok1 || !ok2 || v1 != "v26.11.9" || v2 != "v26.11.9" {
		t.Fatalf("unexpected XraySupervisor Installed results: (%v,%q) (%v,%q)", ok1, v1, ok2, v2)
	}
	if calls != 1 {
		t.Fatalf("expected XraySupervisor version cached after 1 fork, got %d forks", calls)
	}

	t1 := t0.Add(5 * time.Second)
	if err := os.Chtimes(tmpBin, t1, t1); err != nil {
		t.Fatalf("Chtimes t1: %v", err)
	}
	_, v3 := xSup.Installed()
	if v3 != "v26.11.9" || calls != 2 {
		t.Fatalf("expected XraySupervisor cache invalidated on ModTime change (calls=%d, ver=%q)", calls, v3)
	}

	sbCalls := 0
	sbSup := &SingboxSupervisor{
		bin: tmpBin,
		commandFn: func(ctx context.Context, _ string, args ...string) *exec.Cmd {
			sbCalls++
			return makeHelperCommandFn(t)(ctx, "", args...)
		},
	}
	_, sbV1 := sbSup.Installed()
	_, sbV2 := sbSup.Installed()
	if sbV1 != "v26.11.9" || sbV2 != "v26.11.9" || sbCalls != 1 {
		t.Fatalf("expected SingboxSupervisor version cached after 1 fork, got calls=%d v1=%q v2=%q", sbCalls, sbV1, sbV2)
	}
}
