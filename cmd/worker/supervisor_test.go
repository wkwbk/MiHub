package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/releaseutil"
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
	sup := newXraySupervisor(os.Args[0], cfgPath, "", "", "", false, sysmon.NewRingLog(50))
	sup.startupGrace = 150 * time.Millisecond
	sup.commandFn = makeHelperCommandFn(t)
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
	sup := newSingboxSupervisor(os.Args[0], cfgPath, certsDir, "", "", false, sysmon.NewRingLog(50))
	sup.startupGrace = 150 * time.Millisecond
	sup.commandFn = makeHelperCommandFn(t)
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
		gotSuffix, gotZip, err := releaseutil.SingboxAssetSuffix(tc.goos, tc.goarch, releaseutil.SingboxAssetOptions{})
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

	var calls atomic.Int32
	cmdFn := func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		calls.Add(1)
		return makeHelperCommandFn(t)(ctx, "", args...)
	}

	xSup := newXraySupervisor(tmpBin, "", "", "", "", false, nil)
	xSup.commandFn = cmdFn
	defer xSup.Stop()

	// Installed() is non-blocking on the hot path and converges via async probe.
	ok1, v1 := xSup.Installed()
	if !ok1 {
		t.Fatal("expected Installed()=true")
	}
	if v1 != "" && v1 != "v26.11.9" {
		t.Fatalf("unexpected initial version %q", v1)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		ok2, v2 := xSup.Installed()
		if ok2 && v2 == "v26.11.9" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for async xray version probe, got (%v,%q)", ok2, v2)
		}
		time.Sleep(15 * time.Millisecond)
	}
	// Subsequent calls hit verified cache without spawning more probes.
	for i := 0; i < 3; i++ {
		if ok, ver := xSup.Installed(); !ok || ver != "v26.11.9" {
			t.Fatalf("expected cached v26.11.9, got (%v,%q)", ok, ver)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected XraySupervisor version cached after 1 fork, got %d forks", got)
	}

	// ModTime change invalidates fingerprint and triggers re-probe.
	t1 := t0.Add(5 * time.Second)
	if err := os.Chtimes(tmpBin, t1, t1); err != nil {
		t.Fatalf("Chtimes t1: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		_, v3 := xSup.Installed()
		if v3 == "v26.11.9" && calls.Load() == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected XraySupervisor cache invalidated on ModTime change (calls=%d, ver=%q)", calls.Load(), v3)
		}
		time.Sleep(15 * time.Millisecond)
	}

	var sbCalls atomic.Int32
	sbSup := newSingboxSupervisor(tmpBin, "", "", "", "", false, nil)
	sbSup.commandFn = func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		sbCalls.Add(1)
		return makeHelperCommandFn(t)(ctx, "", args...)
	}
	defer sbSup.Stop()
	deadline = time.Now().Add(5 * time.Second)
	for {
		if ok, sbV := sbSup.Installed(); ok && sbV == "v26.11.9" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for SingboxSupervisor async probe")
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, sbV2 := sbSup.Installed(); sbV2 != "v26.11.9" || sbCalls.Load() != 1 {
		t.Fatalf("expected SingboxSupervisor version cached after 1 fork, got calls=%d v2=%q", sbCalls.Load(), sbV2)
	}

	// Probe failure must NOT permanently cache "unknown"; it backs off and recovers once probe succeeds.
	var retryCalls atomic.Int32
	var shouldSucceed atomic.Bool
	var fakeClockMu atomic.Int64
	baseTime := time.Now()
	fakeClockMu.Store(baseTime.UnixNano())

	retrySup := newXraySupervisor(tmpBin, "", "", "", "", false, sysmon.NewRingLog(20))
	retrySup.probeBaseBackoff = 5 * time.Second
	retrySup.nowFn = func() time.Time { return time.Unix(0, fakeClockMu.Load()) }
	retrySup.commandFn = func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		retryCalls.Add(1)
		if shouldSucceed.Load() {
			return makeHelperCommandFn(t)(ctx, "", args...)
		}
		return exec.CommandContext(ctx, os.Args[0], "-nonexistent-flag-for-unknown-version")
	}
	defer retrySup.Stop()

	uOk1, uV1 := retrySup.Installed()
	if !uOk1 || uV1 != "" {
		t.Fatalf("expected installed=true with empty pending version on first probe, got (%v,%q)", uOk1, uV1)
	}
	deadline = time.Now().Add(5 * time.Second)
	for retryCalls.Load() < 1 {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for failed probe attempt")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Wait until probeInFlight clears (probeNextRetry set).
	deadline = time.Now().Add(5 * time.Second)
	for {
		retrySup.mu.Lock()
		inFlight := retrySup.probeInFlight
		fails := retrySup.probeFailCount
		retrySup.mu.Unlock()
		if !inFlight && fails == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for probe failure state")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Calling Installed() inside backoff window must NOT fork again or return "unknown".
	if ok, ver := retrySup.Installed(); !ok || ver != "" || retryCalls.Load() != 1 {
		t.Fatalf("expected backoff to suppress immediate re-fork and never return 'unknown', got ok=%v ver=%q calls=%d", ok, ver, retryCalls.Load())
	}

	// Advance clock past 5s backoff and make command succeed -> automatic self-healing recovery!
	shouldSucceed.Store(true)
	fakeClockMu.Store(baseTime.Add(6 * time.Second).UnixNano())
	deadline = time.Now().Add(5 * time.Second)
	for {
		if ok, ver := retrySup.Installed(); ok && ver == "v26.11.9" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("expected async probe to self-heal after backoff")
		}
		time.Sleep(15 * time.Millisecond)
	}
	if retryCalls.Load() != 2 {
		t.Fatalf("expected 2 total probe attempts across recovery, got %d", retryCalls.Load())
	}

	// Passive banner sniffer populates verified version without extra `version` fork and ignores non-banner lines.
	if got := parseCoreBannerVersion("xray", "2026/12/16 15:56:45 [Warning] core: Xray 26.11.9 started"); got != "" {
		t.Fatalf("expected non-banner log line ignored, got %q", got)
	}
	if got := parseCoreBannerVersion("sing-box", "INFO[0000] sing-box started 1.2.3"); got != "" {
		t.Fatalf("expected non-banner sing-box log line ignored, got %q", got)
	}
	if got := parseCoreBannerVersion("sing-box", "sing-box version 1.14.9"); got != "v1.14.9" {
		t.Fatalf("expected sing-box banner v1.14.9, got %q", got)
	}

	var passiveCalls atomic.Int32
	passiveSup := newXraySupervisor(tmpBin, "", "", "", "", false, nil)
	passiveSup.commandFn = func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		passiveCalls.Add(1)
		return makeHelperCommandFn(t)(ctx, "", args...)
	}
	defer passiveSup.Stop()
	sniffer := newBannerVersionSniffer("xray", func(ver string) {
		passiveSup.observeVersion(tmpBin, ver)
	})
	_, _ = sniffer.Write([]byte("Xray 26.11.9 (Xray, Penetrates Everything.) 676eaf6\nA unified platform\n"))
	if ok, ver := passiveSup.Installed(); !ok || ver != "v26.11.9" {
		t.Fatalf("expected passive sniffer to populate v26.11.9, got (%v,%q)", ok, ver)
	}
	if passiveCalls.Load() != 0 {
		t.Fatalf("expected zero version forks after passive banner capture, got %d", passiveCalls.Load())
	}

	// Missing binary hits negative cache cleanly without error.
	missingSup := newXraySupervisor(filepath.Join(t.TempDir(), "nonexistent-core"), "", "", "", "", false, nil)
	defer missingSup.Stop()
	if mOk, mV := missingSup.Installed(); mOk || mV != "" {
		t.Fatalf("expected missing binary false, got (%v,%q)", mOk, mV)
	}
	if mOk, mV := missingSup.Installed(); mOk || mV != "" {
		t.Fatalf("expected cached missing binary false, got (%v,%q)", mOk, mV)
	}
}

func TestXraySupervisorUpgradeVerifiesDgst(t *testing.T) {
	assetName, err := releaseutil.XrayZipAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skipf("unsupported host platform %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
	}
	wantBin := "xray"
	if runtime.GOOS == "windows" {
		wantBin = "xray.exe"
	}

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for name, body := range map[string]string{
		wantBin:       "upgraded-xray-bin",
		"geoip.dat":   "geoip-new",
		"geosite.dat": "geosite-new",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipBytes := zipBuf.Bytes()
	sum := sha256.Sum256(zipBytes)
	validHash := hex.EncodeToString(sum[:])

	dgstMode := "missing"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repos/XTLS/Xray-core/releases/latest"):
			fmt.Fprintf(w, `{"tag_name":"v26.1.1","assets":[{"name":%q,"browser_download_url":"https://github.com/XTLS/Xray-core/releases/download/v26.1.1/%s"},{"name":%q,"browser_download_url":"https://github.com/XTLS/Xray-core/releases/download/v26.1.1/%s.dgst"}]}`,
				assetName, assetName, assetName+".dgst", assetName)
		case strings.HasSuffix(r.URL.Path, "/"+assetName):
			_, _ = w.Write(zipBytes)
		case strings.HasSuffix(r.URL.Path, "/"+assetName+".dgst"):
			switch dgstMode {
			case "missing":
				w.WriteHeader(http.StatusNotFound)
			case "mismatch":
				fmt.Fprintf(w, "SHA2-256= %s\n", strings.Repeat("0", 64))
			case "valid":
				fmt.Fprintf(w, "MD5= 1234\nSHA2-256= %s\n", validHash)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	binPath := filepath.Join(dir, "bin", wantBin)
	if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binPath, []byte("old-xray"), 0o755); err != nil {
		t.Fatal(err)
	}
	assetDir := filepath.Join(dir, "assets")
	t.Setenv("XRAY_LOCATION_ASSET", assetDir)

	sup := newXraySupervisor(binPath, filepath.Join(dir, "xray.json"), "", "", "", true, sysmon.NewRingLog(50))
	sup.commandFn = makeHelperCommandFn(t)

	// 1. Missing .dgst must abort and preserve old binary.
	dgstMode = "missing"
	if _, err := sup.UpgradeXray(context.Background(), srv.URL); err == nil {
		t.Fatal("expected error when .dgst is missing")
	}
	if got, _ := os.ReadFile(binPath); string(got) != "old-xray" {
		t.Fatalf("binary modified on missing .dgst: %q", string(got))
	}

	// 2. Mismatched SHA2-256 in .dgst must abort and preserve old binary.
	dgstMode = "mismatch"
	if _, err := sup.UpgradeXray(context.Background(), srv.URL); err == nil {
		t.Fatal("expected error when .dgst SHA2-256 mismatches")
	}
	if got, _ := os.ReadFile(binPath); string(got) != "old-xray" {
		t.Fatalf("binary modified on mismatched .dgst: %q", string(got))
	}

	// 3. Valid .dgst installs binary and geodata.
	dgstMode = "valid"
	ver, err := sup.UpgradeXray(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("UpgradeXray with valid .dgst failed: %v", err)
	}
	if ver == "" {
		t.Fatal("expected non-empty upgraded version")
	}
	if got, _ := os.ReadFile(binPath); string(got) != "upgraded-xray-bin" {
		t.Fatalf("unexpected upgraded binary: %q", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(assetDir, "geoip.dat")); string(got) != "geoip-new" {
		t.Fatalf("unexpected geoip.dat: %q", string(got))
	}
	if got, _ := os.ReadFile(filepath.Join(assetDir, "geosite.dat")); string(got) != "geosite-new" {
		t.Fatalf("unexpected geosite.dat: %q", string(got))
	}
}

func TestApplyConfigValidationDoesNotBlockStatus(t *testing.T) {
	dir := t.TempDir()
	binName := "xray"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	fakeBin := filepath.Join(dir, binName)
	if err := os.WriteFile(fakeBin, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	inVal := make(chan struct{})
	releaseVal := make(chan struct{})
	sup := newXraySupervisor(fakeBin, filepath.Join(dir, "xray.json"), "", "", "", false, sysmon.NewRingLog(20))
	sup.validateFn = func(binPath, cfgPath string) error {
		close(inVal)
		<-releaseVal
		return fmt.Errorf("validation rejected")
	}

	applyDone := make(chan error, 1)
	go func() {
		applyDone <- sup.ApplyConfig(`{"inbounds":[]}`)
	}()

	<-inVal
	statusDone := make(chan struct{})
	go func() {
		_, _ = sup.Status()
		close(statusDone)
	}()

	select {
	case <-statusDone:
	case <-time.After(200 * time.Millisecond):
		close(releaseVal)
		t.Fatal("Status() blocked while ApplyConfig was running validation")
	}

	close(releaseVal)
	if err := <-applyDone; err == nil {
		t.Fatal("expected validation error")
	}
}

func TestSanitizedChildEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/local/bin:/usr/bin",
		"GOMEMLIMIT=48MiB",
		"gogc=50",
		"GODEBUG=gctrace=1",
		"GOMAXPROCS=1",
		"XRAY_LOCATION_ASSET=/usr/local/share/xray",
		"TZ=Asia/Shanghai",
	}
	got := sanitizedChildEnv(base)
	joined := strings.Join(got, "\n")
	for _, want := range []string{"PATH=/usr/local/bin:/usr/bin", "XRAY_LOCATION_ASSET=/usr/local/share/xray", "TZ=Asia/Shanghai"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q preserved, got:\n%s", want, joined)
		}
	}
	for _, forbidden := range []string{"GOMEMLIMIT=", "gogc=", "GODEBUG=", "GOMAXPROCS="} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("expected %q stripped, got:\n%s", forbidden, joined)
		}
	}
}

func TestPrepareAndCommitSinglePassValidation(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "xray-config.json")
	sup := newXraySupervisor(os.Args[0], cfgPath, "", "", "", false, sysmon.NewRingLog(50))
	sup.startupGrace = 150 * time.Millisecond
	sup.commandFn = makeHelperCommandFn(t)
	defer sup.Stop()

	var valCount int
	sup.validateFn = func(binPath, cfg string) error {
		valCount++
		return nil
	}

	cfg1 := `{"mode":"ok","inbounds":[{"port":10001}]}`
	sc1, err := sup.PrepareConfig(cfg1)
	if err != nil {
		t.Fatalf("PrepareConfig 1: %v", err)
	}
	if err := sup.CommitPreparedConfig(sc1); err != nil {
		t.Fatalf("CommitPreparedConfig 1: %v", err)
	}
	if valCount != 1 {
		t.Fatalf("expected single validation during Prepare+Commit, got %d", valCount)
	}

	// Identical config while running must skip validation and restart.
	sc2, err := sup.PrepareConfig(cfg1)
	if err != nil {
		t.Fatalf("PrepareConfig 2: %v", err)
	}
	if !sc2.unchanged {
		t.Fatal("expected unchanged=true for identical running config")
	}
	if err := sup.CommitPreparedConfig(sc2); err != nil {
		t.Fatalf("CommitPreparedConfig 2: %v", err)
	}
	if valCount != 1 {
		t.Fatalf("expected 0 extra validations for unchanged config, got %d", valCount)
	}
}

func TestValidateConfigTransientClassification(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "xray-config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"mode":"ok"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Timeout -> transient error with "timed out" message.
	slowSup := newXraySupervisor(os.Args[0], cfgPath, "", "", "", false, nil)
	slowSup.validateTimeout = 60 * time.Millisecond
	slowSup.commandFn = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return makeHelperCommandFn(t)(ctx, "", "run", "-c", cfgPath)
	}
	err := slowSup.validateConfig(os.Args[0], cfgPath)
	if err == nil || !isTransientConfigError(err) || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected transient timed out error, got %v", err)
	}

	// Deterministic invalid config exit -> non-transient error.
	badCfgPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badCfgPath, []byte(`{"mode":"invalid"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	badSup := newXraySupervisor(os.Args[0], badCfgPath, "", "", "", false, nil)
	badSup.commandFn = makeHelperCommandFn(t)
	err2 := badSup.validateConfig(os.Args[0], badCfgPath)
	if err2 == nil || isTransientConfigError(err2) {
		t.Fatalf("expected non-transient validation error, got %v (transient=%v)", err2, isTransientConfigError(err2))
	}
}

func TestXraySupervisorApplyConfigWithSelfSigned(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "xray-config.json")
	certsDir := filepath.Join(dir, "custom-certs")
	sup := newXraySupervisor(os.Args[0], cfgPath, "", "", "", false, sysmon.NewRingLog(50))
	sup.SetCertsDir(certsDir)
	sup.startupGrace = 150 * time.Millisecond
	sup.commandFn = makeHelperCommandFn(t)
	defer sup.Stop()

	rawCfg := `{"mode":"ok","inbounds":[{"streamSettings":{"tlsSettings":{"certificates":[{"certificateFile":"` +
		selfsigned.CertPlaceholder("xray.local.test") + `","keyFile":"` + selfsigned.KeyPlaceholder("xray.local.test") + `"}]}}}]}`
	if err := sup.ApplyConfigWithSelfSigned(rawCfg, []string{"xray.local.test"}); err != nil {
		t.Fatalf("ApplyConfigWithSelfSigned failed: %v", err)
	}

	diskBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read written xray config: %v", err)
	}
	if strings.Contains(string(diskBytes), "{{MIHUB_SELFSIGNED_") {
		t.Fatalf("expected bound cert paths on disk, got:\n%s", string(diskBytes))
	}
	var doc struct {
		Inbounds []struct {
			StreamSettings struct {
				TLSSettings struct {
					Certificates []struct {
						CertificateFile string `json:"certificateFile"`
						KeyFile         string `json:"keyFile"`
					} `json:"certificates"`
				} `json:"tlsSettings"`
			} `json:"streamSettings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(diskBytes, &doc); err != nil {
		t.Fatalf("unmarshal bound xray config: %v", err)
	}
	pair := doc.Inbounds[0].StreamSettings.TLSSettings.Certificates[0]
	if _, err := tls.LoadX509KeyPair(pair.CertificateFile, pair.KeyFile); err != nil {
		t.Fatalf("expected valid self-signed cert pair on disk (%q, %q): %v", pair.CertificateFile, pair.KeyFile, err)
	}
}
