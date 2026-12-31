package ctl

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStripANSIAndDisplayWidth(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"ascii", "MiHub v1.2.3", 12},
		{"cjk", "中文对齐测试", 12},
		{"fullwidth_punct", "（测试）：甲、乙！", 18},
		{"status_dots", "● 运行中  ○ 未安装  ─", 21},
		{"mixed_cjk_ascii", "安装 / 升级 Master", 18},
		{"nested_ansi", "\033[1m\033[0;32m● 运行中\033[0m  \033[2m(v1.2.0)\033[0m", 18},
		{"empty", "", 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := displayWidth(tc.in); got != tc.want {
				t.Fatalf("displayWidth(%q) = %d, want %d (stripped=%q)", tc.in, got, tc.want, stripANSI(tc.in))
			}
		})
	}

	colored := "\033[1m\033[0;36mhttps://panel.example.com/login\033[0m"
	if got := stripANSI(colored); got != "https://panel.example.com/login" {
		t.Fatalf("stripANSI(%q) = %q", colored, got)
	}
}

func TestRenderBoxAlignment(t *testing.T) {
	lines := []string{
		"\033[1mMiHub\033[0m  \033[2mv2.4.0\033[0m",
		boxDivider,
		"Master  \033[0;32m● 运行中\033[0m    Worker  \033[2m○ 未安装\033[0m",
		"HTTPS   \033[0;36mhttps://panel.example.com\033[0m",
		"说明（中文）：全角标点、ASCII 与颜色混排",
	}

	for _, unicode := range []bool{true, false} {
		rendered := renderBoxWithStyle(64, lines, unicode, "\033[2m", "\033[0m")
		rows := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
		if len(rows) != len(lines)+2 {
			t.Fatalf("unicode=%v row count = %d, want %d", unicode, len(rows), len(lines)+2)
		}
		wantW := displayWidth(rows[0])
		if wantW != 64 {
			t.Fatalf("unicode=%v width = %d, want 64", unicode, wantW)
		}
		for i, row := range rows {
			if gotW := displayWidth(row); gotW != wantW {
				t.Fatalf("unicode=%v row %d width = %d, want %d\nrow=%q\nrendered:\n%s",
					unicode, i, gotW, wantW, row, rendered)
			}
		}
	}

	// Auto-expand when a line exceeds requested width.
	longLine := "https://very-long-subdomain.example.com/very-long-login-path-token-1234567890"
	expanded := renderBoxWithStyle(40, []string{longLine}, true, "", "")
	rows := strings.Split(strings.TrimSuffix(expanded, "\n"), "\n")
	wantW := displayWidth(longLine) + 6
	for i, row := range rows {
		if gotW := displayWidth(row); gotW != wantW {
			t.Fatalf("expanded row %d width = %d, want %d", i, gotW, wantW)
		}
	}
}

func TestNoColorAndNonTTY(t *testing.T) {
	if detectColorEnabledWithTTY(false, func(string) (string, bool) { return "", false }) {
		t.Fatal("expected non-TTY to disable color")
	}
	if detectColorEnabledWithTTY(true, func(k string) (string, bool) {
		if k == "NO_COLOR" {
			return "1", true
		}
		return "", false
	}) {
		t.Fatal("expected NO_COLOR=1 to disable color")
	}
	if detectColorEnabledWithTTY(true, func(k string) (string, bool) {
		if k == "TERM" {
			return "dumb", true
		}
		return "", false
	}) {
		t.Fatal("expected TERM=dumb to disable color")
	}
	if !detectColorEnabledWithTTY(true, func(string) (string, bool) { return "", false }) {
		t.Fatal("expected color enabled on TTY without NO_COLOR/TERM=dumb")
	}

	t.Setenv("NO_COLOR", "1")
	var out, errOut bytes.Buffer
	app := NewApp(Options{
		Version: "1.2.3",
		Out:     &out,
		ErrOut:  &errOut,
		Runner:  &fakeRunner{available: map[string]bool{}},
		IsTTY:   func() bool { return false },
	})
	if app.ColorEnabled {
		t.Fatal("expected App.ColorEnabled=false in non-TTY + NO_COLOR=1")
	}

	app.logInfo("info %s", "msg")
	app.logOK("ok %s", "msg")
	app.logWarn("warn %s", "msg")
	app.logErr("err %s", "msg")
	_ = app.cmdStatus(nil)
	out.WriteString(app.renderMainMenu())
	out.WriteString(app.renderSecurityMenu())

	combined := out.String() + errOut.String()
	if strings.Contains(combined, "\x1b") {
		t.Fatalf("expected zero ANSI escapes in NO_COLOR/non-TTY output, got:\n%q", combined)
	}
	if strings.Contains(combined, "\x1b[?1049h") || strings.Contains(combined, "\x1b[2J") {
		t.Fatal("expected inline output with no alternate screen or clear-screen escapes")
	}
}

func newTestMenuApp(t *testing.T, input string, runner *fakeRunner) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	sub := t.TempDir()
	cfg := DefaultConfig()
	cfg.CLIBin = filepath.Join(sub, "usr-local-bin", "mihub")
	cfg.CLIDir = filepath.Join(sub, "etc", "mihub")
	cfg.MasterBin = filepath.Join(sub, "usr-local-bin", "mihub-master")
	cfg.WorkerBin = filepath.Join(sub, "usr-local-bin", "mihub-worker")
	cfg.SystemdDir = filepath.Join(sub, "systemd")
	cfg.WorkerEtcDir = filepath.Join(sub, "etc", "mihub-worker")
	cfg.Caddyfile = filepath.Join(sub, "caddy", "Caddyfile")
	cfg.CaddySnippetDir = filepath.Join(sub, "caddy", "mihub.d")
	cfg.MasterDataDir = filepath.Join(sub, "var-lib", "mihub")

	var out, errOut bytes.Buffer
	noColor := false
	unicodeOn := true
	app := NewApp(Options{
		Version:        "1.5.0",
		Cfg:            cfg,
		In:             strings.NewReader(input),
		Out:            &out,
		ErrOut:         &errOut,
		Runner:         runner,
		GOOS:           "linux",
		GOARCH:         "amd64",
		IsRoot:         func() bool { return true },
		IsTTY:          func() bool { return false },
		ColorEnabled:   &noColor,
		UnicodeEnabled: &unicodeOn,
	})
	return app, &out, &errOut
}

func TestMainMenuAndSecuritySubmenuRouting(t *testing.T) {
	// 1. Enter security submenu (6) -> cancel disable 2FA (3 -> n) -> cancel disable TLS (4 -> n) -> back (0) -> quit (q).
	runner1 := &fakeRunner{
		available:      map[string]bool{"systemctl": true},
		activeServices: map[string]bool{"mihub-master": true},
	}
	input1 := strings.Join([]string{
		"6",
		"3", "n", "",
		"4", "n", "",
		"0",
		"q",
	}, "\n") + "\n"
	app1, out1, errOut1 := newTestMenuApp(t, input1, runner1)
	if err := os.MkdirAll(filepath.Dir(app1.Cfg.MasterServicePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app1.Cfg.MasterServicePath(), []byte("[Unit]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := app1.cmdMenu(); err != nil {
		t.Fatalf("cmdMenu failed: %v (stderr=%s)", err, errOut1.String())
	}
	got1 := out1.String()
	for _, want := range []string{
		"安全与应急恢复",
		"重置管理员密码",
		"重置登录路径",
		"关闭 2FA",
		"关闭原生 TLS",
		"已取消关闭 2FA。",
		"已取消关闭原生 TLS。",
		"● 运行中",
		"○ 未安装",
		"输入选项 [1-7, 0/q 退出] ›",
	} {
		if !strings.Contains(got1, want) {
			t.Fatalf("expected %q in menu output:\n%s", want, got1)
		}
	}
	if strings.Contains(got1, "====") || strings.Contains(got1, "----") || strings.Contains(got1, "[mihub]") {
		t.Fatalf("found legacy Bash formatting in output:\n%s", got1)
	}

	// Verify rendered main menu card lines are strictly aligned.
	menuLines := strings.Split(strings.TrimSuffix(app1.renderMainMenu(), "\n"), "\n")
	cardTopW := displayWidth(menuLines[0])
	for i := 0; i < len(menuLines); i++ {
		if strings.HasPrefix(menuLines[i], "╭") || strings.HasPrefix(menuLines[i], "├") ||
			strings.HasPrefix(menuLines[i], "│") || strings.HasPrefix(menuLines[i], "╰") {
			if w := displayWidth(menuLines[i]); w != cardTopW {
				t.Fatalf("main menu card row %d width = %d, want %d\n%s", i, w, cardTopW, menuLines[i])
			}
		}
	}

	// 2. Exit directly with 0.
	app2, _, _ := newTestMenuApp(t, "0\n", &fakeRunner{available: map[string]bool{"systemctl": true}})
	if err := app2.cmdMenu(); err != nil {
		t.Fatalf("cmdMenu exit with 0 failed: %v", err)
	}

	// 3. Residual Caddy config (Master absent) shows warning and option 7 self-cleans and exits immediately.
	runner3 := &fakeRunner{
		available:      map[string]bool{"caddy": true, "systemctl": true},
		activeServices: map[string]bool{"caddy": true},
	}
	app3, out3, errOut3 := newTestMenuApp(t, "7\ny\ny\n", runner3)
	if err := os.MkdirAll(filepath.Dir(app3.Cfg.CaddySnippetFile()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app3.Cfg.CaddySnippetFile(), []byte("panel.example.com {\n    reverse_proxy 127.0.0.1:18080\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app3.cmdMenu(); err != nil {
		t.Fatalf("cmdMenu residual uninstall failed: %v (stderr=%s)", err, errOut3.String())
	}
	got3 := out3.String()
	if !strings.Contains(got3, "残留反代配置，Master 未安装") {
		t.Fatalf("expected residual caddy warning in top card:\n%s", got3)
	}
	if !strings.Contains(got3, "已清理完成并退出菜单。") {
		t.Fatalf("expected immediate exit after residual cleanup:\n%s", got3)
	}
	if _, err := os.Stat(app3.Cfg.CLIBin); !os.IsNotExist(err) {
		t.Fatalf("expected CLIBin %s to be deleted", app3.Cfg.CLIBin)
	}
}

type silentIDRunner struct {
	fakeRunner
	out io.Writer
}

func (s *silentIDRunner) Run(name string, args ...string) error {
	if name == "id" {
		_, _ = s.out.Write([]byte("998\n"))
	}
	return s.fakeRunner.Run(name, args...)
}

func TestHasMihubUserSilentAndRenderInitCredentials(t *testing.T) {
	var out, errOut bytes.Buffer
	runner := &silentIDRunner{out: &out}
	noColor := false
	app := NewApp(Options{
		Out:          &out,
		ErrOut:       &errOut,
		Runner:       runner,
		ColorEnabled: &noColor,
	})

	if !app.hasMihubUser() {
		t.Fatal("expected hasMihubUser() to return true")
	}
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Fatalf("expected hasMihubUser() to produce zero stdout/stderr output, got out=%q err=%q", out.String(), errOut.String())
	}
	if len(runner.calls) != 1 || runner.calls[0].name != "id" {
		t.Fatalf("expected CombinedOutput call to id, got %+v", runner.calls)
	}

	var initOut bytes.Buffer
	RenderInitCredentials(&initOut, "/var/lib/mihub", "/m-vu8a49q5", "NesasayTB6x8Rk8A", "126428239d04a04fa24604a22f3372308ec247aa60247cfc57db7ed8f5120c3e")
	got := initOut.String()
	if strings.Contains(got, "====") {
		t.Fatalf("expected no legacy ==== borders in init output:\n%s", got)
	}
	if strings.Contains(got, "\x1b") {
		t.Fatalf("expected zero ANSI escapes for non-TTY buffer:\n%q", got)
	}
	if strings.Contains(got, "Subscription Token") {
		t.Fatalf("did not expect deprecated Subscription Token in RenderInitCredentials output:\n%s", got)
	}
	for _, want := range []string{
		"Data Dir",
		"/var/lib/mihub",
		"Panel Path",
		"/m-vu8a49q5",
		"Login Path",
		"Admin Password",
		"NesasayTB6x8Rk8A",
		"Worker Token",
		"126428239d04a04fa24604a22f3372308ec247aa60247cfc57db7ed8f5120c3e",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in RenderInitCredentials output:\n%s", want, got)
		}
	}
}

type noisySystemctlRunner struct {
	fakeRunner
	errOut io.Writer
}

func (n *noisySystemctlRunner) Run(name string, args ...string) error {
	if name == "systemctl" && len(args) > 0 && (args[0] == "reset-failed" || args[0] == "stop" || args[0] == "disable") {
		_, _ = n.errOut.Write([]byte("Failed to reset failed state of unit: not loaded.\n"))
	}
	return n.fakeRunner.Run(name, args...)
}

func TestMasterStateWithOnlyBootstrapBinaryAndSilentUninstall(t *testing.T) {
	runner := &fakeRunner{
		available:      map[string]bool{"systemctl": true},
		activeServices: map[string]bool{},
	}
	app, _, _ := newTestMenuApp(t, "", runner)
	if err := os.MkdirAll(filepath.Dir(app.Cfg.MasterBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.Cfg.MasterBin, []byte("bootstrap-bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	if app.IsMasterInstalled() {
		t.Fatal("expected IsMasterInstalled()=false when only MasterBin exists without systemd unit")
	}
	gotLabel := app.ServiceStateLabel("mihub-master", app.Cfg.MasterServicePath(), app.Cfg.MasterBin)
	if !strings.Contains(gotLabel, "○ 未安装") || strings.Contains(gotLabel, "已停止") {
		t.Fatalf("expected ○ 未安装 when only MasterBin exists, got %q", gotLabel)
	}

	if err := os.MkdirAll(filepath.Dir(app.Cfg.MasterServicePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.Cfg.MasterServicePath(), []byte("[Unit]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !app.IsMasterInstalled() {
		t.Fatal("expected IsMasterInstalled()=true when MasterServicePath() exists")
	}
	gotStopped := app.ServiceStateLabel("mihub-master", app.Cfg.MasterServicePath(), app.Cfg.MasterBin)
	if !strings.Contains(gotStopped, "● 已停止") {
		t.Fatalf("expected ● 已停止 when unit exists and service inactive, got %q", gotStopped)
	}

	// Verify cmdUninstall uses CombinedOutput for systemctl stop/disable/daemon-reload/reset-failed
	// and leaks zero stderr noise.
	var out, errOut bytes.Buffer
	noisy := &noisySystemctlRunner{
		fakeRunner: fakeRunner{available: map[string]bool{"systemctl": true}},
		errOut:     &errOut,
	}
	noColor := false
	app2 := NewApp(Options{
		Cfg:          app.Cfg,
		Out:          &out,
		ErrOut:       &errOut,
		Runner:       noisy,
		GOOS:         "linux",
		GOARCH:       "amd64",
		IsRoot:       func() bool { return true },
		IsTTY:        func() bool { return false },
		ColorEnabled: &noColor,
	})
	if err := app2.cmdUninstall([]string{"master"}); err != nil {
		t.Fatalf("cmdUninstall failed: %v", err)
	}
	if errOut.Len() != 0 {
		t.Fatalf("expected zero stderr noise from systemctl during uninstall, got:\n%s", errOut.String())
	}
}
