package webui

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestWebUIGzipCompressionAndFallback(t *testing.T) {
	now := time.Unix(1700000000, 0)
	jsBody := "export const hello = () => 'mihub-webui-gzip-test';\n"
	cssBody := "body { background: #08090a; color: #f7f8f8; }\n"
	htmlBody := "<!doctype html><html><body><div id=\"app\"></div></body></html>"
	svgBody := "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 10 10\"></svg>"
	jsonBody := "{\"ok\":true,\"items\":[1,2,3]}"
	pngBody := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}

	staticFS := fstest.MapFS{
		"index.html":               {Data: []byte(htmlBody), ModTime: now},
		"assets/js/app-123.js":     {Data: []byte(jsBody), ModTime: now},
		"assets/css/style-123.css": {Data: []byte(cssBody), ModTime: now},
		"assets/img/icon-123.svg":  {Data: []byte(svgBody), ModTime: now},
		"manifest.json":            {Data: []byte(jsonBody), ModTime: now},
		"logo.png":                 {Data: pngBody, ModTime: now},
	}

	handler := NewHandler(staticFS, "")

	compressibleCases := []struct {
		path        string
		wantBody    string
		wantCTParts []string
	}{
		{path: "/", wantBody: htmlBody, wantCTParts: []string{"text/html"}},
		{path: "/panel", wantBody: htmlBody, wantCTParts: []string{"text/html"}},
		{path: "/assets/js/app-123.js", wantBody: jsBody, wantCTParts: []string{"javascript"}},
		{path: "/assets/css/style-123.css", wantBody: cssBody, wantCTParts: []string{"text/css"}},
		{path: "/assets/img/icon-123.svg", wantBody: svgBody, wantCTParts: []string{"image/svg+xml"}},
		{path: "/manifest.json", wantBody: jsonBody, wantCTParts: []string{"application/json"}},
	}

	for _, tc := range compressibleCases {
		t.Run("gzip_"+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Accept-Encoding", "deflate, gzip, br")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
			}
			if ce := rec.Header().Get("Content-Encoding"); ce != "gzip" {
				t.Fatalf("GET %s Content-Encoding = %q, want gzip", tc.path, ce)
			}
			if vary := rec.Header().Get("Vary"); !strings.Contains(strings.ToLower(vary), "accept-encoding") {
				t.Fatalf("GET %s Vary = %q, want Accept-Encoding", tc.path, vary)
			}
			ct := strings.ToLower(rec.Header().Get("Content-Type"))
			for _, part := range tc.wantCTParts {
				if !strings.Contains(ct, part) {
					t.Fatalf("GET %s Content-Type = %q, want contains %q", tc.path, ct, part)
				}
			}

			gr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
			if err != nil {
				t.Fatalf("GET %s invalid gzip payload: %v", tc.path, err)
			}
			plain, err := io.ReadAll(gr)
			_ = gr.Close()
			if err != nil {
				t.Fatalf("GET %s gzip read failed: %v", tc.path, err)
			}
			if string(plain) != tc.wantBody {
				t.Fatalf("GET %s decompressed body = %q, want %q", tc.path, string(plain), tc.wantBody)
			}
		})

		t.Run("plain_without_accept_encoding_"+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
			}
			if ce := rec.Header().Get("Content-Encoding"); ce != "" {
				t.Fatalf("GET %s unexpected Content-Encoding = %q", tc.path, ce)
			}
			if vary := rec.Header().Get("Vary"); !strings.Contains(strings.ToLower(vary), "accept-encoding") {
				t.Fatalf("GET %s Vary = %q, want Accept-Encoding", tc.path, vary)
			}
			if rec.Body.String() != tc.wantBody {
				t.Fatalf("GET %s body = %q, want %q", tc.path, rec.Body.String(), tc.wantBody)
			}
		})
	}

	t.Run("plain_when_gzip_q_zero", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/js/app-123.js", nil)
		req.Header.Set("Accept-Encoding", "gzip;q=0, identity")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ce := rec.Header().Get("Content-Encoding"); ce != "" {
			t.Fatalf("unexpected Content-Encoding = %q when q=0", ce)
		}
		if vary := rec.Header().Get("Vary"); !strings.Contains(strings.ToLower(vary), "accept-encoding") {
			t.Fatalf("Vary = %q, want Accept-Encoding", vary)
		}
		if rec.Body.String() != jsBody {
			t.Fatalf("body = %q, want %q", rec.Body.String(), jsBody)
		}
	})

	t.Run("binary_png_not_gzipped", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/logo.png", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ce := rec.Header().Get("Content-Encoding"); ce != "" {
			t.Fatalf("unexpected Content-Encoding = %q on PNG", ce)
		}
		if !bytes.Equal(rec.Body.Bytes(), pngBody) {
			t.Fatalf("PNG body mismatch")
		}
	})
}

func TestWebUIPrecompressedGzAndCacheHeaders(t *testing.T) {
	now := time.Unix(1700000000, 0)
	rawJS := "console.log('raw');"
	precompressedMarker := "console.log('precompressed-gz');"

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write([]byte(precompressedMarker)); err != nil {
		t.Fatalf("write gzip: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}

	placeholderHTML := "<!doctype html><html><body><div id=\"app\">MiHub WebUI Placeholder</div></body></html>"
	staticFS := fstest.MapFS{
		"index.html":               {Data: []byte(placeholderHTML), ModTime: now},
		"assets/js/main-abc.js":    {Data: []byte(rawJS), ModTime: now},
		"assets/js/main-abc.js.gz": {Data: gzBuf.Bytes(), ModTime: now},
	}

	handler := NewHandler(staticFS, "")

	t.Run("serves_precompressed_gz_with_immutable_cache", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/js/main-abc.js", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ce := rec.Header().Get("Content-Encoding"); ce != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", ce)
		}
		if vary := rec.Header().Get("Vary"); !strings.Contains(strings.ToLower(vary), "accept-encoding") {
			t.Fatalf("Vary = %q, want Accept-Encoding", vary)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Fatalf("Cache-Control = %q, want public, max-age=31536000, immutable", cc)
		}
		if ct := strings.ToLower(rec.Header().Get("Content-Type")); !strings.Contains(ct, "javascript") {
			t.Fatalf("Content-Type = %q, want javascript", ct)
		}

		gr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		got, err := io.ReadAll(gr)
		_ = gr.Close()
		if err != nil {
			t.Fatalf("gzip read: %v", err)
		}
		if string(got) != precompressedMarker {
			t.Fatalf("got %q, want %q", string(got), precompressedMarker)
		}
	})

	t.Run("index_and_spa_placeholder_have_no_cache", func(t *testing.T) {
		for _, p := range []string{"/", "/panel"} {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", p, rec.Code)
			}
			cc := rec.Header().Get("Cache-Control")
			if !strings.Contains(cc, "no-cache") || !strings.Contains(cc, "no-store") {
				t.Fatalf("GET %s Cache-Control = %q, want contains no-cache and no-store", p, cc)
			}
			if !strings.Contains(rec.Body.String(), "MiHub WebUI Placeholder") {
				t.Fatalf("GET %s missing placeholder content", p)
			}
		}
	})
}

func TestWebUIIconsWebpCacheAndMissing404(t *testing.T) {
	now := time.Unix(1700000000, 0)
	webpBody := []byte("RIFF\x00\x00\x00\x00WEBP")

	staticFS := fstest.MapFS{
		"index.html":               {Data: []byte("<!doctype html><html></html>"), ModTime: now},
		"icons/clients/surge.webp": {Data: webpBody, ModTime: now},
		"icons/clients/stash.webp": {Data: webpBody, ModTime: now},
	}

	handler := NewHandler(staticFS, "")

	t.Run("direct_webp", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/icons/clients/surge.webp", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET /icons/clients/surge.webp status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "image/webp" {
			t.Fatalf("GET /icons/clients/surge.webp Content-Type = %q, want image/webp", ct)
		}
		if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "public, max-age=604800") {
			t.Fatalf("GET /icons/clients/surge.webp Cache-Control = %q, want contains public, max-age=604800", cc)
		}
		if ce := rec.Header().Get("Content-Encoding"); ce != "" {
			t.Fatalf("GET /icons/clients/surge.webp unexpected Content-Encoding = %q", ce)
		}
		if !bytes.Equal(rec.Body.Bytes(), webpBody) {
			t.Fatalf("GET /icons/clients/surge.webp body mismatch")
		}
	})

	for _, missingPath := range []string{
		"/icons/clients/surge.png",
		"/icons/clients/stash.jpg",
		"/missing.png",
	} {
		t.Run("missing_"+missingPath, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, missingPath, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("GET %s status = %d, want 404", missingPath, rec.Code)
			}
		})
	}
}

func TestWebUIAppBootstrapConfigInjectionPlainAndGzip(t *testing.T) {
	now := time.Unix(1700000000, 0)
	baseHTML := "<!doctype html><html><head><title>MiHub</title></head><body><div id=\"app\"></div></body></html>"
	staticFS := fstest.MapFS{
		"index.html": {Data: []byte(baseHTML), ModTime: now},
	}
	handler := NewHandler(staticFS, "")

	cfg := AppBootstrapConfig{
		PanelBasePath:      "/m-alpha",
		HasCustomPanelPath: true,
	}

	// Plain response with context config injects __MIHUB_APP_CONFIG__.
	reqPlain := httptest.NewRequest(http.MethodGet, "/m-alpha/login", nil)
	reqPlain = reqPlain.WithContext(WithAppBootstrapConfig(reqPlain.Context(), cfg))
	recPlain := httptest.NewRecorder()
	handler.ServeHTTP(recPlain, reqPlain)
	if recPlain.Code != http.StatusOK {
		t.Fatalf("plain status = %d, want 200", recPlain.Code)
	}
	if !strings.Contains(recPlain.Body.String(), `<script id="__MIHUB_APP_CONFIG__" type="application/json">{"panelBasePath":"/m-alpha","hasCustomPanelPath":true}</script>`) {
		t.Fatalf("missing injected config in plain HTML:\n%s", recPlain.Body.String())
	}

	// Gzipped response with context config compresses the injected HTML dynamically.
	reqGzip := httptest.NewRequest(http.MethodGet, "/m-alpha/login", nil)
	reqGzip.Header.Set("Accept-Encoding", "gzip")
	reqGzip = reqGzip.WithContext(WithAppBootstrapConfig(reqGzip.Context(), cfg))
	recGzip := httptest.NewRecorder()
	handler.ServeHTTP(recGzip, reqGzip)
	if recGzip.Code != http.StatusOK || recGzip.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip status=%d ce=%q", recGzip.Code, recGzip.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(bytes.NewReader(recGzip.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	gunzipped, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil {
		t.Fatalf("read gunzipped body: %v", err)
	}
	if !strings.Contains(string(gunzipped), `<script id="__MIHUB_APP_CONFIG__" type="application/json">{"panelBasePath":"/m-alpha","hasCustomPanelPath":true}</script>`) {
		t.Fatalf("missing injected config in gunzipped HTML:\n%s", string(gunzipped))
	}

	// Requests without context config leave index.html untouched.
	reqNoCfg := httptest.NewRequest(http.MethodGet, "/", nil)
	recNoCfg := httptest.NewRecorder()
	handler.ServeHTTP(recNoCfg, reqNoCfg)
	if recNoCfg.Body.String() != baseHTML {
		t.Fatalf("expected untouched HTML without context config, got:\n%s", recNoCfg.Body.String())
	}

	// Updating AppBootstrapConfig must invalidate injected index cache immediately.
	cfg2 := AppBootstrapConfig{
		PanelBasePath:      "/m-beta",
		HasCustomPanelPath: true,
	}
	reqGzip2 := httptest.NewRequest(http.MethodGet, "/m-beta/login", nil)
	reqGzip2.Header.Set("Accept-Encoding", "gzip")
	reqGzip2 = reqGzip2.WithContext(WithAppBootstrapConfig(reqGzip2.Context(), cfg2))
	recGzip2 := httptest.NewRecorder()
	handler.ServeHTTP(recGzip2, reqGzip2)
	if recGzip2.Code != http.StatusOK || recGzip2.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip2 status=%d ce=%q", recGzip2.Code, recGzip2.Header().Get("Content-Encoding"))
	}
	gr2, err := gzip.NewReader(bytes.NewReader(recGzip2.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip2.NewReader: %v", err)
	}
	gunzipped2, err := io.ReadAll(gr2)
	_ = gr2.Close()
	if err != nil {
		t.Fatalf("read gunzipped2 body: %v", err)
	}
	if !strings.Contains(string(gunzipped2), `"/m-beta"`) {
		t.Fatalf("expected updated config /m-beta in cached injected HTML:\n%s", string(gunzipped2))
	}

	// Dynamic public bootstrap injection must include both scripts, escape XSS sequences,
	// and bypass the single-slot idxCache so auth/data updates never serve stale HTML.
	pubPayload1 := []byte(`{"authenticated":false,"marker":"</script><script>alert(1)</script><!--"}`)
	reqPub1 := httptest.NewRequest(http.MethodGet, "/", nil)
	reqPub1.Header.Set("Accept-Encoding", "gzip")
	ctx1 := WithAppBootstrapConfig(reqPub1.Context(), cfg)
	ctx1 = WithPublicBootstrapJSON(ctx1, pubPayload1)
	reqPub1 = reqPub1.WithContext(ctx1)
	recPub1 := httptest.NewRecorder()
	handler.ServeHTTP(recPub1, reqPub1)
	if recPub1.Code != http.StatusOK || recPub1.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("pub1 status=%d ce=%q", recPub1.Code, recPub1.Header().Get("Content-Encoding"))
	}
	grPub1, err := gzip.NewReader(bytes.NewReader(recPub1.Body.Bytes()))
	if err != nil {
		t.Fatalf("pub1 gzip.NewReader: %v", err)
	}
	gunzippedPub1, err := io.ReadAll(grPub1)
	_ = grPub1.Close()
	if err != nil {
		t.Fatalf("pub1 gunzip: %v", err)
	}
	pubHTML1 := string(gunzippedPub1)
	if !strings.Contains(pubHTML1, `<script id="__MIHUB_APP_CONFIG__" type="application/json">`) {
		t.Fatalf("pub1 missing __MIHUB_APP_CONFIG__:\n%s", pubHTML1)
	}
	if !strings.Contains(pubHTML1, `<script id="__MIHUB_PUBLIC_BOOTSTRAP__" type="application/json">`) {
		t.Fatalf("pub1 missing __MIHUB_PUBLIC_BOOTSTRAP__:\n%s", pubHTML1)
	}
	if strings.Contains(pubHTML1, `<script>alert(1)</script>`) || strings.Contains(pubHTML1, `<!--`) {
		t.Fatalf("pub1 failed to escape script/comment breakout:\n%s", pubHTML1)
	}
	if !strings.Contains(pubHTML1, `\u003c/script>`) || !strings.Contains(pubHTML1, `\u003c!--`) {
		t.Fatalf("pub1 missing expected escaped sequences:\n%s", pubHTML1)
	}

	pubPayload2 := []byte(`{"authenticated":true,"marker":"updated-public-payload"}`)
	reqPub2 := httptest.NewRequest(http.MethodGet, "/", nil)
	ctx2 := WithAppBootstrapConfig(reqPub2.Context(), cfg)
	ctx2 = WithPublicBootstrapJSON(ctx2, pubPayload2)
	reqPub2 = reqPub2.WithContext(ctx2)
	recPub2 := httptest.NewRecorder()
	handler.ServeHTTP(recPub2, reqPub2)
	if recPub2.Code != http.StatusOK {
		t.Fatalf("pub2 status=%d, want 200", recPub2.Code)
	}
	if !strings.Contains(recPub2.Body.String(), `"authenticated":true`) || !strings.Contains(recPub2.Body.String(), `"updated-public-payload"`) {
		t.Fatalf("pub2 served stale cached HTML instead of latest public bootstrap:\n%s", recPub2.Body.String())
	}

	// Non-public request without public bootstrap must still hit idxCache cleanly and never contain public script.
	reqPlainAfter := httptest.NewRequest(http.MethodGet, "/m-alpha/login", nil)
	reqPlainAfter = reqPlainAfter.WithContext(WithAppBootstrapConfig(reqPlainAfter.Context(), cfg))
	recPlainAfter := httptest.NewRecorder()
	handler.ServeHTTP(recPlainAfter, reqPlainAfter)
	if strings.Contains(recPlainAfter.Body.String(), `__MIHUB_PUBLIC_BOOTSTRAP__`) {
		t.Fatalf("non-public route unexpectedly inherited __MIHUB_PUBLIC_BOOTSTRAP__:\n%s", recPlainAfter.Body.String())
	}
}

func TestWebUIMissingIndexPlaceholderAndDotfileBlocked(t *testing.T) {
	staticFS := fstest.MapFS{
		".gitkeep": {Data: []byte("")},
	}
	handler := NewHandler(staticFS, "")

	reqKeep := httptest.NewRequest(http.MethodGet, "/.gitkeep", nil)
	recKeep := httptest.NewRecorder()
	handler.ServeHTTP(recKeep, reqKeep)
	if recKeep.Code != http.StatusNotFound {
		t.Fatalf("GET /.gitkeep status = %d, want 404", recKeep.Code)
	}

	reqRoot := httptest.NewRequest(http.MethodGet, "/", nil)
	recRoot := httptest.NewRecorder()
	handler.ServeHTTP(recRoot, reqRoot)
	if recRoot.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", recRoot.Code)
	}
	if !strings.Contains(recRoot.Body.String(), "MiHub WebUI Placeholder") {
		t.Fatalf("GET / missing inline placeholder content, got:\n%s", recRoot.Body.String())
	}
	cc := recRoot.Header().Get("Cache-Control")
	if !strings.Contains(cc, "no-store") {
		t.Fatalf("GET / Cache-Control = %q, want no-store", cc)
	}
}

type failingGzOpenFS struct {
	fstest.MapFS
	failName string
}

type failingReadFile struct {
	info fs.FileInfo
}

func (f failingReadFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f failingReadFile) Read([]byte) (int, error)   { return 0, errors.New("read failed") }
func (f failingReadFile) Close() error               { return nil }

func (f failingGzOpenFS) Open(name string) (fs.File, error) {
	if name == f.failName {
		info, err := fs.Stat(f.MapFS, name)
		if err != nil {
			return nil, err
		}
		return failingReadFile{info: info}, nil
	}
	return f.MapFS.Open(name)
}

func TestWebUIPrecompressedGzipReadFailureDoesNotLeakHeader(t *testing.T) {
	now := time.Unix(1700000000, 0)
	plainJS := "console.log('fallback-plain');\n"
	sfs := failingGzOpenFS{
		MapFS: fstest.MapFS{
			"index.html":              {Data: []byte("<html><body>ok</body></html>"), ModTime: now},
			"assets/js/app-123.js":    {Data: []byte(plainJS), ModTime: now},
			"assets/js/app-123.js.gz": {Data: []byte("corrupt"), ModTime: now},
		},
		failName: "assets/js/app-123.js.gz",
	}

	req := httptest.NewRequest(http.MethodGet, "/assets/js/app-123.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	if served := servePrecompressed(rec, req, sfs, "assets/js/app-123.js", ".gz", "gzip"); served {
		t.Fatalf("expected servePrecompressed to return false on read failure")
	}
	if ce := rec.Header().Get("Content-Encoding"); ce != "" {
		t.Fatalf("expected empty Content-Encoding on precompressed read failure, got %q", ce)
	}

	// Full handler still falls back cleanly and serves compressed plainJS.
	handler := NewHandler(sfs, "")
	recFull := httptest.NewRecorder()
	handler.ServeHTTP(recFull, req)
	if recFull.Code != http.StatusOK {
		t.Fatalf("expected 200 fallback, got %d", recFull.Code)
	}
	gr, err := gzip.NewReader(bytes.NewReader(recFull.Body.Bytes()))
	if err != nil {
		t.Fatalf("expected valid gzip fallback body: %v", err)
	}
	got, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil || string(got) != plainJS {
		t.Fatalf("expected plain JS body %q, got %q (err=%v)", plainJS, string(got), err)
	}
}

func TestWebUIPrecompressedBrotliPreferenceAndFallback(t *testing.T) {
	now := time.Unix(1700000000, 0)
	rawJS := "console.log('raw-plain-js');"
	brPayload := []byte("BROTLI-PRECOMPRESSED-BYTES")
	noBrCSS := "body{color:#fff}"

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write([]byte("console.log('gz-precompressed');")); err != nil {
		t.Fatalf("write gzip: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}

	sfs := failingGzOpenFS{
		MapFS: fstest.MapFS{
			"index.html":               {Data: []byte("<html><body>ok</body></html>"), ModTime: now},
			"assets/js/app-123.js":     {Data: []byte(rawJS), ModTime: now},
			"assets/js/app-123.js.gz":  {Data: gzBuf.Bytes(), ModTime: now},
			"assets/js/app-123.js.br":  {Data: brPayload, ModTime: now},
			"assets/js/fail-123.js":    {Data: []byte(rawJS), ModTime: now},
			"assets/js/fail-123.js.gz": {Data: gzBuf.Bytes(), ModTime: now},
			"assets/js/fail-123.js.br": {Data: []byte("bad"), ModTime: now},
			"assets/css/only-plain.css": {
				Data: []byte(noBrCSS), ModTime: now,
			},
		},
		failName: "assets/js/fail-123.js.br",
	}
	handler := NewHandler(sfs, "")

	t.Run("prefers_br_when_accepted", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/js/app-123.js", nil)
		req.Header.Set("Accept-Encoding", "gzip, deflate, br")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ce := rec.Header().Get("Content-Encoding"); ce != "br" {
			t.Fatalf("Content-Encoding = %q, want br", ce)
		}
		if vary := rec.Header().Get("Vary"); !strings.Contains(strings.ToLower(vary), "accept-encoding") {
			t.Fatalf("Vary = %q, want Accept-Encoding", vary)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Fatalf("Cache-Control = %q, want immutable", cc)
		}
		if ct := strings.ToLower(rec.Header().Get("Content-Type")); !strings.Contains(ct, "javascript") {
			t.Fatalf("Content-Type = %q, want javascript", ct)
		}
		if !bytes.Equal(rec.Body.Bytes(), brPayload) {
			t.Fatalf("body = %q, want %q", rec.Body.Bytes(), brPayload)
		}
	})

	t.Run("falls_back_to_gzip_when_br_q_zero", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/js/app-123.js", nil)
		req.Header.Set("Accept-Encoding", "br;q=0, gzip")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if ce := rec.Header().Get("Content-Encoding"); ce != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", ce)
		}
	})

	t.Run("serves_gzip_when_only_gzip_accepted", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/js/app-123.js", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if ce := rec.Header().Get("Content-Encoding"); ce != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", ce)
		}
	})

	t.Run("serves_plain_when_only_br_accepted_and_br_missing", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/css/only-plain.css", nil)
		req.Header.Set("Accept-Encoding", "br")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if ce := rec.Header().Get("Content-Encoding"); ce != "" {
			t.Fatalf("Content-Encoding = %q, want empty", ce)
		}
		if rec.Body.String() != noBrCSS {
			t.Fatalf("body = %q, want %q", rec.Body.String(), noBrCSS)
		}
	})

	t.Run("unreadable_br_does_not_leak_header_and_falls_back_to_gz", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/js/fail-123.js", nil)
		req.Header.Set("Accept-Encoding", "br, gzip")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ce := rec.Header().Get("Content-Encoding"); ce != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip fallback", ce)
		}
	})
}
