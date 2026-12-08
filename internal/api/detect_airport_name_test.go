package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wkwbk/MiHub/internal/netutil"
)

func TestInferAirportRootDomain(t *testing.T) {
	cases := []struct {
		host string
		want string
	}{
		{host: "wkwbk.eu.org", want: "wkwbk.eu.org"},
		{host: "sub.wkwbk.eu.org", want: "wkwbk.eu.org"},
		{host: "wkwbk.eu.org.", want: "wkwbk.eu.org"},
		{host: "eu.org", want: ""},
		{host: "sub.airport.com", want: "airport.com"},
		{host: "a.b.airport.co.uk", want: "airport.co.uk"},
		{host: "sub.co.uk", want: "sub.co.uk"},
		{host: "co.uk", want: ""},
		{host: "sub.demo.us.kg", want: "demo.us.kg"},
		{host: "demo.dpdns.org", want: "demo.dpdns.org"},
		{host: "demo.pages.dev", want: ""},
		{host: "demo.workers.dev", want: ""},
		{host: "raw.githubusercontent.com", want: ""},
		{host: "127.0.0.1", want: ""},
		{host: "::1", want: ""},
		{host: "localhost", want: ""},
		{host: "", want: ""},
	}

	for _, tc := range cases {
		if got := inferAirportRootDomain(tc.host); got != tc.want {
			t.Errorf("inferAirportRootDomain(%q) = %q, want %q", tc.host, got, tc.want)
		}
	}
}

func TestIsNoisyAirportTitle(t *testing.T) {
	rejected := []string{
		"",
		"react-app",
		"React App",
		"Vite + React + TS",
		"Vue App",
		"Create Next App",
		"Document",
		"Untitled",
		"首页",
		"登录",
		"404",
		"404 Not Found",
		"Just a moment...",
		"Welcome to nginx!",
		"https://example.com",
	}
	for _, title := range rejected {
		if !isNoisyAirportTitle(title) {
			t.Errorf("isNoisyAirportTitle(%q) = false, want true", title)
		}
	}

	accepted := []string{
		"Fast & Clean Cloud",
		"HomeCloud 机场",
		"EdgeTunnel",
		"极速云",
		"登录 - 极速云",
	}
	for _, title := range accepted {
		if isNoisyAirportTitle(title) {
			t.Errorf("isNoisyAirportTitle(%q) = true, want false", title)
		}
	}
}

func TestExtractAirportNameFromHTML(t *testing.T) {
	cases := []struct {
		name string
		html string
		want string
	}{
		{
			name: "clean title with html entities",
			html: `<html><head><title>Fast &amp; Clean Cloud</title></head></html>`,
			want: "Fast & Clean Cloud",
		},
		{
			name: "spa boilerplate title without meta",
			html: `<html><head><title>react-app</title></head><body><div id="root"></div></body></html>`,
			want: "",
		},
		{
			name: "spa boilerplate title with og:site_name meta",
			html: `<html><head><title>react-app</title><meta property="og:site_name" content="EdgeCloud"></head></html>`,
			want: "EdgeCloud",
		},
		{
			name: "reversed meta attribute order",
			html: `<html><head><title>Vite App</title><meta content="AppCloud" name="application-name"></head></html>`,
			want: "AppCloud",
		},
		{
			name: "meta priority og:site_name > application-name > og:title",
			html: `<html><head><title>react-app</title><meta property="og:title" content="OG Title"><meta name="application-name" content="App Name"><meta property="og:site_name" content="Site Name"></head></html>`,
			want: "Site Name",
		},
		{
			name: "noisy meta value rejected",
			html: `<html><head><title>Document</title><meta property="og:site_name" content="react-app"></head></html>`,
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractAirportNameFromHTML(tc.html); got != tc.want {
				t.Errorf("extractAirportNameFromHTML() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHandleDetectAirportNameValidation(t *testing.T) {
	rt := &Router{outboundPolicy: netutil.OutboundPolicy{AllowPrivate: true}}

	postDetect := func(targetURL string) (int, map[string]any) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"url": targetURL})
		req := httptest.NewRequest(http.MethodPost, "/api/detect-airport-name", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rt.handleDetectAirportName(rec, req)

		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal response: %v (body=%s)", err, rec.Body.String())
		}
		return rec.Code, out
	}

	spaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>react-app</title></head><body><div id="root"></div></body></html>`))
	}))
	defer spaSrv.Close()

	notFoundSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<html><head><title>Custom Missing Page</title></head></html>`))
	}))
	defer notFoundSrv.Close()

	jsonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"html":"<title>Sneaky</title>"}`))
	}))
	defer jsonSrv.Close()

	metaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>react-app</title><meta property="og:site_name" content="Meta Airport"></head></html>`))
	}))
	defer metaSrv.Close()

	if code, res := postDetect(spaSrv.URL + "/sub"); code != http.StatusOK || res["name"] != "" {
		t.Fatalf("expected SPA title rejected, got %d %+v", code, res)
	}
	if code, res := postDetect(notFoundSrv.URL + "/sub"); code != http.StatusOK || res["name"] != "" {
		t.Fatalf("expected 404 HTML page ignored, got %d %+v", code, res)
	}
	if code, res := postDetect(jsonSrv.URL + "/sub"); code != http.StatusOK || res["name"] != "" {
		t.Fatalf("expected JSON response ignored, got %d %+v", code, res)
	}
	if code, res := postDetect(metaSrv.URL + "/sub"); code != http.StatusOK || res["name"] != "Meta Airport" {
		t.Fatalf("expected meta og:site_name fallback 'Meta Airport', got %d %+v", code, res)
	}
}
