package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

type testAppOpts struct {
	dataDir              string
	withStaticFS         bool
	allowPrivateOutbound bool
	closeIdle            bool
	cronSecret           string
	desktopToken         string
	noDesktopToken       bool
	noAdminPassword      bool
	checkShutdownErr     bool
}

func startTestApp(t *testing.T, opts testAppOpts) *app.MasterApp {
	t.Helper()
	dataDir := opts.dataDir
	if dataDir == "" {
		dataDir = t.TempDir()
	}
	desktopToken := opts.desktopToken
	if !opts.noDesktopToken && desktopToken == "" {
		desktopToken = "test-desktop-token"
	}
	appOpts := app.Options{
		Mode:         app.AppModeServer,
		DataDir:      dataDir,
		ListenAddr:   "127.0.0.1:0",
		AuthMode:     app.AuthModeDual,
		DesktopToken: desktopToken,
		WorkerToken:  "test-worker-token",
		CronSecret:   opts.cronSecret,
	}
	if desktopToken != "" {
		appOpts.Mode = app.AppModeDesktop
	}
	if !opts.noAdminPassword {
		appOpts.AdminPassword = "test-admin-password"
	}
	if opts.withStaticFS {
		appOpts.StaticFS = fstest.MapFS{
			"index.html": {Data: []byte(`<!DOCTYPE html><html><head><title>MiHub</title></head><body><div id="app">SPA</div></body></html>`)},
		}
	}
	instance := app.New(appOpts)
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	if opts.allowPrivateOutbound {
		instance.Router().ConfigureTestNetwork(api.NetworkTestConfig{
			Outbound: netutil.OutboundPolicy{AllowPrivate: true},
		})
	}
	t.Cleanup(func() {
		if opts.closeIdle {
			http.DefaultClient.CloseIdleConnections()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := instance.Shutdown(ctx)
		if opts.checkShutdownErr && err != nil {
			t.Errorf("app.Shutdown: %v", err)
		}
	})
	return instance
}

func startTestMaster(t *testing.T) *app.MasterApp {
	t.Helper()
	return startTestApp(t, testAppOpts{})
}

func startBatch2App(t *testing.T) *app.MasterApp {
	t.Helper()
	return startTestApp(t, testAppOpts{withStaticFS: true})
}

func startBatch3App(t *testing.T) *app.MasterApp {
	t.Helper()
	return startTestApp(t, testAppOpts{
		withStaticFS:         true,
		allowPrivateOutbound: true,
		closeIdle:            true,
	})
}

func startBatch4App(t *testing.T, cronSecret string) *app.MasterApp {
	t.Helper()
	return startTestApp(t, testAppOpts{
		withStaticFS:         true,
		allowPrivateOutbound: true,
		closeIdle:            true,
		cronSecret:           cronSecret,
	})
}

func startBootstrapTestApp(t *testing.T, desktopToken string) *app.MasterApp {
	t.Helper()
	return startTestApp(t, testAppOpts{
		desktopToken:     desktopToken,
		noDesktopToken:   desktopToken == "",
		noAdminPassword:  true,
		closeIdle:        true,
		checkShutdownErr: true,
	})
}

func startTestMasterWithRepo(t *testing.T) (*app.MasterApp, *repo.DataRepo) {
	t.Helper()
	dataDir := t.TempDir()
	instance := startTestApp(t, testAppOpts{dataDir: dataDir})
	database, err := db.Open(context.Background(), filepath.Join(dataDir, db.DefaultFilename))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	// Registered after startTestApp's Cleanup so LIFO closes database before Shutdown.
	t.Cleanup(func() { _ = database.Close() })
	return instance, repo.NewDataRepo(database)
}

func doAdminJSON(t *testing.T, baseURL, method, path string, body any, headers ...[2]string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req, err := http.NewRequest(method, baseURL+path, &buf)
	if err != nil {
		t.Fatalf("NewRequest %s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer test-desktop-token")
	req.Header.Set("Content-Type", "application/json")
	for _, kv := range headers {
		req.Header.Set(kv[0], kv[1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out := make(map[string]any)
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}
