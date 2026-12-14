package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/releaseutil"
	"github.com/wkwbk/MiHub/internal/workerinstall"
)

type workerRoundTripFunc func(*http.Request) (*http.Response, error)

func (f workerRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeWorkerRunner struct {
	available map[string]bool
	outputs   map[string]string
	calls     [][]string
}

func (f *fakeWorkerRunner) Run(name string, args ...string) error {
	f.calls = append(f.calls, append([]string{name}, args...))
	return nil
}

func (f *fakeWorkerRunner) Output(name string, args ...string) ([]byte, error) {
	if f.outputs != nil {
		if out, ok := f.outputs[name]; ok {
			return []byte(out), nil
		}
	}
	return nil, fmt.Errorf("no output configured for %s", name)
}

func (f *fakeWorkerRunner) LookPath(file string) (string, error) {
	if f.available != nil {
		if ok, exists := f.available[file]; exists && !ok {
			return "", fmt.Errorf("not found: %s", file)
		}
	}
	return "/usr/bin/" + file, nil
}

func newTestWorkerCLI(t *testing.T, runner workerCmdRunner) (*workerCLI, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	tmp := t.TempDir()
	var out, errOut bytes.Buffer
	cli := &workerCLI{
		Out:        &out,
		ErrOut:     &errOut,
		HTTPClient: &http.Client{},
		Runner:     runner,
		IsRoot:     func() bool { return true },
		GOOS:       "linux",
		GOARCH:     "amd64",
		LookupEnv:  func(string) (string, bool) { return "", false },
		Paths: workerinstall.Paths{
			WorkerBin:    filepath.Join(tmp, "bin", "mihub-worker"),
			WorkerEtcDir: filepath.Join(tmp, "etc-worker"),
			SystemdDir:   filepath.Join(tmp, "systemd"),
			XrayBin:      filepath.Join(tmp, "bin", "xray"),
			XrayAssetDir: filepath.Join(tmp, "share", "xray"),
			SingboxBin:   filepath.Join(tmp, "bin", "sing-box"),
		},
	}
	return cli, &out, &errOut
}

func TestParseWorkerInstallOptionsAndNonLinux(t *testing.T) {
	env := map[string]string{
		"MIHUB_MASTER_URL":   "https://env.example.com",
		"MIHUB_WORKER_TOKEN": "env-tok",
	}
	lookup := func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}

	opts, err := parseWorkerInstallOptions([]string{
		"--master=https://panel.example.com",
		"--token", "cli-tok",
		"--name", "JP-01",
		"--region", "JP",
		"--public-host", "1.2.3.4",
		"--with-singbox",
		"--skip-xray",
		"--dry-run",
		"--repo", "wkwbk/MiHub",
		"--github-proxy", "https://ghproxy.example/",
	}, lookup, "fallback-host")
	if err != nil {
		t.Fatalf("parseWorkerInstallOptions failed: %v", err)
	}
	if opts.MasterURL != "https://panel.example.com" || opts.Token != "cli-tok" ||
		opts.Name != "JP-01" || opts.Region != "JP" || opts.PublicHost != "1.2.3.4" ||
		!opts.WithSingbox || !opts.SkipXray || !opts.DryRun ||
		opts.Repo != "wkwbk/MiHub" ||
		opts.GitHubProxy != "https://ghproxy.example/" {
		t.Fatalf("unexpected parsed options: %+v", opts)
	}

	// Missing --master/--token error inside cmdInstall.
	cli, _, _ := newTestWorkerCLI(t, &fakeWorkerRunner{available: map[string]bool{"systemctl": true}})
	if err := cli.cmdInstall([]string{"--name", "only-name"}); err == nil || !strings.Contains(err.Error(), "--master") {
		t.Fatalf("expected missing --master/--token error, got %v", err)
	}

	// Non-Linux environment yields clear Chinese error.
	cli.GOOS = "windows"
	if err := cli.cmdInstall(nil); err == nil || !strings.Contains(err.Error(), "仅支持 Linux") {
		t.Fatalf("expected clear non-Linux error, got %v", err)
	}
}

func TestInstallWorkerXrayDgstAndZip(t *testing.T) {
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for name, body := range map[string]string{
		"xray":        "xray-binary-content",
		"geoip.dat":   "geoip-data",
		"geosite.dat": "geosite-data",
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

	tamperDgst := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Xray-linux-64.zip"):
			_, _ = w.Write(zipBytes)
		case strings.HasSuffix(r.URL.Path, "/Xray-linux-64.zip.dgst"):
			if tamperDgst {
				fmt.Fprintf(w, "SHA2-256= %s\n", strings.Repeat("0", 64))
				return
			}
			fmt.Fprintf(w, "MD5= 1234\nSHA2-256= %s\n", validHash)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli, _, _ := newTestWorkerCLI(t, &fakeWorkerRunner{available: map[string]bool{"xray": false}})
	cli.HTTPClient = srv.Client()

	// Tampered digest must abort without installing xray.
	tamperDgst = true
	if err := cli.installWorkerXray(context.Background(), "amd64", srv.URL); err == nil || !strings.Contains(err.Error(), "SHA2-256") {
		t.Fatalf("expected SHA2-256 rejection, got %v", err)
	}
	if _, err := os.Stat(cli.Paths.XrayBin); !os.IsNotExist(err) {
		t.Fatal("xray binary must not exist after failed digest check")
	}

	// Valid digest extracts xray, geoip.dat, and geosite.dat.
	tamperDgst = false
	if err := cli.installWorkerXray(context.Background(), "amd64", srv.URL); err != nil {
		t.Fatalf("installWorkerXray failed: %v", err)
	}
	if b, err := os.ReadFile(cli.Paths.XrayBin); err != nil || string(b) != "xray-binary-content" {
		t.Fatalf("xray binary mismatch: %q, %v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(cli.Paths.XrayAssetDir, "geoip.dat")); err != nil || string(b) != "geoip-data" {
		t.Fatalf("geoip.dat mismatch: %q, %v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(cli.Paths.XrayAssetDir, "geosite.dat")); err != nil || string(b) != "geosite-data" {
		t.Fatalf("geosite.dat mismatch: %q, %v", string(b), err)
	}
}

func TestInstallWorkerSingboxProxyFallbackAndTarGz(t *testing.T) {
	var tarBuf bytes.Buffer
	gw := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gw)
	sbContent := []byte("sing-box-binary")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "sing-box-1.11.0-linux-amd64/sing-box",
		Mode:     0o755,
		Size:     int64(len(sbContent)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(sbContent); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gw.Close()
	tarBytes := tarBuf.Bytes()

	// Test 302 redirect fallback when API calls are mocked to fail / 404.
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/https://github.com/SagerNet/sing-box/releases/latest":
			http.Redirect(w, r, srv.URL+"/SagerNet/sing-box/releases/tag/v1.11.0", http.StatusFound)
		case "/SagerNet/sing-box/releases/tag/v1.11.0":
			w.WriteHeader(http.StatusOK)
		case "/https://github.com/SagerNet/sing-box/releases/download/v1.11.0/sing-box-1.11.0-linux-amd64.tar.gz":
			_, _ = w.Write(tarBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli, _, _ := newTestWorkerCLI(t, &fakeWorkerRunner{available: map[string]bool{"sing-box": false}})
	cli.HTTPClient = srv.Client()

	// Verify API-via-proxy URL resolution too.
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/repos/SagerNet/sing-box/releases/latest") {
			fmt.Fprint(w, `{"assets":[{"browser_download_url":"https://github.com/SagerNet/sing-box/releases/download/v1.11.0/sing-box-1.11.0-linux-amd64-fips.tar.gz"},{"browser_download_url":"https://github.com/SagerNet/sing-box/releases/download/v1.11.0/sing-box-1.11.0-linux-amd64.tar.gz"}]}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "sing-box-1.11.0-linux-amd64.tar.gz") {
			_, _ = w.Write(tarBytes)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer apiSrv.Close()

	// Test API-via-proxy URL resolution (excluding fips/musl variants) offline.
	cli.HTTPClient = &http.Client{
		Transport: workerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "api.github.com" {
				return nil, fmt.Errorf("offline test blocks direct api.github.com")
			}
			return http.DefaultTransport.RoundTrip(req)
		}),
	}
	apiURL, err := releaseutil.ResolveLatestSingboxLinuxTarURL(context.Background(), cli.HTTPClient, "amd64", apiSrv.URL, "mihub-worker-installer")
	if err != nil {
		t.Fatalf("ResolveLatestSingboxLinuxTarURL API proxy fallback failed: %v", err)
	}
	wantURL := "https://github.com/SagerNet/sing-box/releases/download/v1.11.0/sing-box-1.11.0-linux-amd64.tar.gz"
	if apiURL != wantURL {
		t.Fatalf("resolveSingboxDownloadURL (API proxy) = %q, want %q", apiURL, wantURL)
	}

	// Test direct tar.gz extraction via 302 redirect fallback server.
	dlURL, err := releaseutil.ResolveLatestSingboxLinuxTarURL(context.Background(), cli.HTTPClient, "amd64", srv.URL, "mihub-worker-installer")
	if err != nil {
		t.Fatalf("ResolveLatestSingboxLinuxTarURL redirect fallback failed: %v", err)
	}
	if dlURL != wantURL {
		t.Fatalf("ResolveLatestSingboxLinuxTarURL = %q, want %q", dlURL, wantURL)
	}
	tarPath := filepath.Join(t.TempDir(), "sb.tar.gz")
	if err := os.WriteFile(tarPath, tarBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := releaseutil.ExtractFileFromTarGzAtomic(tarPath, "sing-box", cli.Paths.SingboxBin, 0o755, 0); err != nil {
		t.Fatalf("ExtractFileFromTarGzAtomic failed: %v", err)
	}
	if b, err := os.ReadFile(cli.Paths.SingboxBin); err != nil || string(b) != "sing-box-binary" {
		t.Fatalf("sing-box binary mismatch: %q, %v", string(b), err)
	}
}

func TestWorkerInstallConfigRenderAndIDReuse(t *testing.T) {
	runner := &fakeWorkerRunner{available: map[string]bool{
		"systemctl": true,
		"xray":      true,
		"sing-box":  true,
	}}
	cli, _, _ := newTestWorkerCLI(t, runner)

	if err := os.MkdirAll(cli.Paths.WorkerEtcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cli.Paths.WorkerEtcDir, "worker.env"), []byte("MIHUB_WORKER_ID=worker-existing-123456\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := cli.cmdInstall([]string{
		"--master", "https://panel.example.com",
		"--token", "tok-secret",
		"--name", "JP-Edge",
		"--region", "JP",
		"--public-host", "1.1.1.1",
		"--skip-xray",
	}); err != nil {
		t.Fatalf("cmdInstall failed: %v", err)
	}

	envPath := filepath.Join(cli.Paths.WorkerEtcDir, "worker.env")
	if gotID := workerinstall.ReadEnvValueTrimmed(envPath, "MIHUB_WORKER_ID"); gotID != "worker-existing-123456" {
		t.Fatalf("expected existing MIHUB_WORKER_ID reused, got %q", gotID)
	}
	if gotMaster := workerinstall.ReadEnvValueTrimmed(envPath, "MIHUB_MASTER_URL"); gotMaster != "https://panel.example.com" {
		t.Fatalf("MIHUB_MASTER_URL = %q", gotMaster)
	}
	if runtime.GOOS == "linux" {
		info, err := os.Stat(envPath)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("expected worker.env perm 0600, got %v (%v)", info.Mode().Perm(), err)
		}
	}

	unitBytes, err := os.ReadFile(filepath.Join(cli.Paths.SystemdDir, "mihub-worker.service"))
	if err != nil {
		t.Fatal(err)
	}
	unit := string(unitBytes)
	for _, want := range []string{
		"EnvironmentFile=" + cli.Paths.WorkerEtcDir + "/worker.env",
		"ExecStart=" + cli.Paths.WorkerBin,
		"PrivateTmp=true",
		"ProtectHome=true",
		"RestrictSUIDSGID=true",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("worker unit missing %q:\n%s", want, unit)
		}
	}

	id1 := workerinstall.BuildDefaultWorkerIDWithMachineID("Node 01!", "host", "1.1.1.1", "m1")
	id2 := workerinstall.BuildDefaultWorkerIDWithMachineID("Node 01!", "host", "1.1.1.1", "m2")
	if id1 == id2 || !strings.HasPrefix(id1, "worker-node-01-") {
		t.Fatalf("unexpected generated worker IDs: %q vs %q", id1, id2)
	}
}

func TestWorkerInstallListenModeWithoutMaster(t *testing.T) {
	runner := &fakeWorkerRunner{available: map[string]bool{
		"systemctl": true,
		"xray":      true,
	}}
	cli, _, _ := newTestWorkerCLI(t, runner)

	if err := cli.cmdInstall([]string{
		"--mode", "listen",
		"--listen", "127.0.0.1:18443",
		"--ws-path", "/ws/secret-edge",
		"--token", "edge-tok",
		"--name", "US-Listen",
		"--region", "US",
		"--public-host", "us.example.com",
		"--skip-xray",
	}); err != nil {
		t.Fatalf("cmdInstall listen mode failed: %v", err)
	}

	envPath := filepath.Join(cli.Paths.WorkerEtcDir, "worker.env")
	if got := workerinstall.ReadEnvValueTrimmed(envPath, "MIHUB_WORKER_MODE"); got != "listen" {
		t.Fatalf("expected MIHUB_WORKER_MODE=listen, got %q", got)
	}
	if got := workerinstall.ReadEnvValueTrimmed(envPath, "MIHUB_WORKER_LISTEN"); got != "127.0.0.1:18443" {
		t.Fatalf("expected MIHUB_WORKER_LISTEN=127.0.0.1:18443, got %q", got)
	}
	if got := workerinstall.ReadEnvValueTrimmed(envPath, "MIHUB_WORKER_WS_PATH"); got != "/ws/secret-edge" {
		t.Fatalf("expected MIHUB_WORKER_WS_PATH=/ws/secret-edge, got %q", got)
	}
}

func TestWorkerUninstallAndPurgeGuard(t *testing.T) {
	for _, bad := range []string{"", "relative", "/", "/etc", "/var", "/usr", "/usr/local/bin"} {
		if _, err := workerinstall.ValidateSafePurgePath(bad, "test"); err == nil {
			t.Fatalf("expected %q to be rejected by purge guard", bad)
		}
	}

	runner := &fakeWorkerRunner{available: map[string]bool{"systemctl": true}}
	cli, _, _ := newTestWorkerCLI(t, runner)

	setupFiles := func() {
		_ = os.MkdirAll(filepath.Dir(cli.Paths.WorkerBin), 0o755)
		_ = os.MkdirAll(cli.Paths.WorkerEtcDir, 0o700)
		_ = os.MkdirAll(cli.Paths.SystemdDir, 0o755)
		_ = os.WriteFile(cli.Paths.WorkerBin, []byte("bin"), 0o755)
		_ = os.WriteFile(cli.Paths.WorkerBin+".new.12", []byte("tmp"), 0o755)
		_ = os.WriteFile(filepath.Join(cli.Paths.WorkerEtcDir, "worker.env"), []byte("env"), 0o600)
		_ = os.WriteFile(filepath.Join(cli.Paths.WorkerEtcDir, "worker.env.tmp.12"), []byte("tmp"), 0o600)
		_ = os.WriteFile(filepath.Join(cli.Paths.SystemdDir, "mihub-worker.service"), []byte("unit"), 0o644)
		_ = os.WriteFile(cli.Paths.XrayBin, []byte("shared-xray"), 0o755)
		_ = os.WriteFile(cli.Paths.SingboxBin, []byte("shared-singbox"), 0o755)
	}

	// Normal uninstall keeps worker.env and shared kernels.
	setupFiles()
	if err := cli.cmdUninstall(nil); err != nil {
		t.Fatalf("cmdUninstall failed: %v", err)
	}
	if _, err := os.Stat(cli.Paths.WorkerBin); !os.IsNotExist(err) {
		t.Fatal("expected worker binary removed")
	}
	if _, err := os.Stat(filepath.Join(cli.Paths.SystemdDir, "mihub-worker.service")); !os.IsNotExist(err) {
		t.Fatal("expected worker unit removed")
	}
	if _, err := os.Stat(filepath.Join(cli.Paths.WorkerEtcDir, "worker.env")); err != nil {
		t.Fatal("expected worker.env preserved on non-purge uninstall")
	}
	if _, err := os.Stat(cli.Paths.XrayBin); err != nil {
		t.Fatal("shared xray must NEVER be removed")
	}
	if _, err := os.Stat(cli.Paths.SingboxBin); err != nil {
		t.Fatal("shared sing-box must NEVER be removed")
	}

	// --purge removes WorkerEtcDir while preserving shared kernels.
	setupFiles()
	if err := cli.cmdUninstall([]string{"--purge"}); err != nil {
		t.Fatalf("cmdUninstall --purge failed: %v", err)
	}
	if _, err := os.Stat(cli.Paths.WorkerEtcDir); !os.IsNotExist(err) {
		t.Fatal("expected WorkerEtcDir removed with --purge")
	}
	if _, err := os.Stat(cli.Paths.XrayBin); err != nil {
		t.Fatal("shared xray must NEVER be removed even with --purge")
	}
	if _, err := os.Stat(cli.Paths.SingboxBin); err != nil {
		t.Fatal("shared sing-box must NEVER be removed even with --purge")
	}
}

func TestWorkerInstallTLSOptionsAndProtectHome(t *testing.T) {
	opts, err := parseWorkerInstallOptions([]string{
		"--mode", "listen",
		"--listen", "0.0.0.0:18443",
		"--ws-path", "/ws/abc",
		"--token", "tok-1",
		"--tls-self-signed",
		"--tls-domain", "edge.example.com",
	}, func(string) (string, bool) { return "", false }, "node-1")
	if err != nil {
		t.Fatalf("parseWorkerInstallOptions: %v", err)
	}
	if !opts.TLSSelfSigned || opts.TLSDomain != "edge.example.com" {
		t.Fatalf("unexpected TLS options: %+v", opts)
	}

	env := workerinstall.RenderWorkerEnv(workerinstall.EnvSpec{
		MasterURL:     opts.MasterURL,
		Token:         opts.Token,
		Mode:          opts.Mode,
		ListenAddr:    opts.ListenAddr,
		WSPath:        opts.WSPath,
		TLSCert:       opts.TLSCert,
		TLSKey:        opts.TLSKey,
		TLSDomain:     opts.TLSDomain,
		TLSSelfSigned: opts.TLSSelfSigned,
		ProxyURL:      opts.ProxyURL,
		TLSInsecure:   opts.TLSInsecure,
		WorkerID:      "wk-1",
		WorkerName:    opts.Name,
		Region:        opts.Region,
		PublicHost:    "1.2.3.4",
		GitHubProxy:   opts.GitHubProxy,
		Repo:          opts.Repo,
		DryRun:        opts.DryRun,
		Paths: workerinstall.Paths{
			WorkerEtcDir: "/etc/mihub-worker",
			XrayBin:      "/usr/local/bin/xray",
			XrayAssetDir: "/usr/local/share/xray",
			SingboxBin:   "/usr/local/bin/sing-box",
		},
	})
	if !strings.Contains(env, "MIHUB_WORKER_TLS_SELF_SIGNED=true") || !strings.Contains(env, "MIHUB_WORKER_TLS_DOMAIN=edge.example.com") {
		t.Fatalf("missing TLS env vars in worker.env:\n%s", env)
	}

	if !workerinstall.PathUnderHomeDir("/root/cert/example/fullchain.pem") {
		t.Fatal("expected /root/cert/... to be detected under home dir")
	}
	if !workerinstall.PathUnderHomeDir("/home/ubuntu/certs/key.pem") {
		t.Fatal("expected /home/... to be detected under home dir")
	}
	if workerinstall.PathUnderHomeDir("/etc/mihub-worker/certs/fullchain.pem") {
		t.Fatal("expected /etc/mihub-worker/certs/... NOT to be under home dir")
	}

	strictUnit := workerinstall.RenderWorkerServiceUnit("/etc/mihub-worker", "/usr/local/bin/mihub-worker", false)
	if !strings.Contains(strictUnit, "ProtectHome=true") {
		t.Fatalf("expected ProtectHome=true by default:\n%s", strictUnit)
	}
	roUnit := workerinstall.RenderWorkerServiceUnit("/etc/mihub-worker", "/usr/local/bin/mihub-worker", true)
	if !strings.Contains(roUnit, "ProtectHome=read-only") {
		t.Fatalf("expected ProtectHome=read-only when cert is under /root or /home:\n%s", roUnit)
	}
}

func TestInstallPreflightHintsNTPAndFirewall(t *testing.T) {
	runner := &fakeWorkerRunner{
		available: map[string]bool{
			"nft":          true,
			"iptables":     false,
			"timedatectl":  true,
			"ufw":          true,
			"firewall-cmd": false,
		},
		outputs: map[string]string{
			"timedatectl": "no\n",
			"ufw":         "Status: active\n",
		},
	}
	cli, out, _ := newTestWorkerCLI(t, runner)
	cli.runInstallPreflightHints(context.Background(), workerInstallOptions{
		Mode:       "listen",
		ListenAddr: "0.0.0.0:18443",
		DryRun:     true,
	})
	output := out.String()
	if !strings.Contains(output, "NTPSynchronized=no") {
		t.Fatalf("expected NTP sync hint in output, got:\n%s", output)
	}
	if !strings.Contains(output, "UFW 防火墙处于开启状态") || !strings.Contains(output, "0.0.0.0:18443") {
		t.Fatalf("expected UFW firewall listen hint in output, got:\n%s", output)
	}

	// firewalld branch when ufw is unavailable
	runner2 := &fakeWorkerRunner{
		available: map[string]bool{
			"nft":          false,
			"iptables":     false,
			"timedatectl":  false,
			"ufw":          false,
			"firewall-cmd": true,
		},
		outputs: map[string]string{
			"firewall-cmd": "running\n",
		},
	}
	cli2, out2, _ := newTestWorkerCLI(t, runner2)
	cli2.runInstallPreflightHints(context.Background(), workerInstallOptions{DryRun: true})
	output2 := out2.String()
	if !strings.Contains(output2, "nftables") || !strings.Contains(output2, "firewalld 防火墙运行中") {
		t.Fatalf("expected nftables and firewalld hints in output, got:\n%s", output2)
	}
}
