package webui

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/web"
)

// AppBootstrapConfig carries server-resolved panel base path settings injected into index.html.
type AppBootstrapConfig struct {
	PanelBasePath      string `json:"panelBasePath,omitempty"`
	HasCustomPanelPath bool   `json:"hasCustomPanelPath"`
}

type appBootstrapContextKey struct{}
type publicBootstrapContextKey struct{}

// WithAppBootstrapConfig attaches AppBootstrapConfig to ctx for index.html injection.
func WithAppBootstrapConfig(ctx context.Context, cfg AppBootstrapConfig) context.Context {
	return context.WithValue(ctx, appBootstrapContextKey{}, cfg)
}

// AppBootstrapConfigFromContext retrieves AppBootstrapConfig from ctx if present.
func AppBootstrapConfigFromContext(ctx context.Context) (AppBootstrapConfig, bool) {
	if ctx == nil {
		return AppBootstrapConfig{}, false
	}
	cfg, ok := ctx.Value(appBootstrapContextKey{}).(AppBootstrapConfig)
	return cfg, ok
}

// WithPublicBootstrapJSON attaches serialized public-page bootstrap JSON to ctx for index.html injection.
func WithPublicBootstrapJSON(ctx context.Context, rawJSON []byte) context.Context {
	return context.WithValue(ctx, publicBootstrapContextKey{}, bytes.Clone(rawJSON))
}

// PublicBootstrapJSONFromContext retrieves serialized public-page bootstrap JSON from ctx if present.
func PublicBootstrapJSONFromContext(ctx context.Context) ([]byte, bool) {
	if ctx == nil {
		return nil, false
	}
	raw, ok := ctx.Value(publicBootstrapContextKey{}).([]byte)
	if !ok || len(raw) == 0 {
		return nil, false
	}
	return raw, true
}

func buildJSONScriptTag(id string, rawJSON []byte) string {
	escapedJSON := strings.ReplaceAll(string(rawJSON), "<", `\u003c`)
	escapedJSON = strings.ReplaceAll(escapedJSON, "-->", `--\u003e`)
	return `<script id="` + id + `" type="application/json">` + escapedJSON + `</script>`
}

func injectBootstrapScriptsHTML(htmlBytes []byte, cfg AppBootstrapConfig, publicBootstrapJSON []byte) []byte {
	rawJSON, err := json.Marshal(cfg)
	if err != nil {
		return htmlBytes
	}
	injection := buildJSONScriptTag("__MIHUB_APP_CONFIG__", rawJSON)
	if len(publicBootstrapJSON) > 0 {
		injection += "\n" + buildJSONScriptTag("__MIHUB_PUBLIC_BOOTSTRAP__", publicBootstrapJSON)
	}

	htmlStr := string(htmlBytes)
	lowerHTML := strings.ToLower(htmlStr)
	if idx := strings.Index(lowerHTML, "</head>"); idx >= 0 {
		return []byte(htmlStr[:idx] + injection + "\n" + htmlStr[idx:])
	}
	if idx := strings.Index(lowerHTML, "</body>"); idx >= 0 {
		return []byte(htmlStr[:idx] + injection + "\n" + htmlStr[idx:])
	}
	return []byte(injection + "\n" + htmlStr)
}

const (
	maxGzipCacheEntries       = 128
	maxStaticReadBytes  int64 = 32 << 20
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return gw
	},
}

func compressGzipPooled(raw []byte) ([]byte, bool) {
	var buf bytes.Buffer
	gw, _ := gzipWriterPool.Get().(*gzip.Writer)
	if gw == nil {
		var err error
		gw, err = gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
		if err != nil {
			return nil, false
		}
	} else {
		gw.Reset(&buf)
	}
	_, wErr := gw.Write(raw)
	cErr := gw.Close()
	gw.Reset(io.Discard)
	gzipWriterPool.Put(gw)
	if wErr != nil || cErr != nil {
		return nil, false
	}
	return bytes.Clone(buf.Bytes()), true
}

type cachedGzipEntry struct {
	size    int64
	modTime time.Time
	data    []byte
}

type gzipCacheStore struct {
	mu       sync.RWMutex
	entries  map[string]cachedGzipEntry
	inflight map[string]*gzipFlight
}

type gzipFlight struct {
	done chan struct{}
	data []byte
	ok   bool
}

type injectedIndexCache struct {
	mu      sync.RWMutex
	valid   bool
	relPath string
	size    int64
	modTime time.Time
	cfg     AppBootstrapConfig
	plain   []byte
	gz      []byte
}

// DistFS returns the embedded Vue frontend dist filesystem rooted at dist/.
func DistFS() fs.FS {
	sub, err := fs.Sub(web.DistFS, "dist")
	if err != nil {
		return web.DistFS
	}
	return sub
}

// IsPublicStaticAssetRequest matches hot-path static asset requests that require zero SQLite queries.
func IsPublicStaticAssetRequest(method, urlPath string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	if strings.HasPrefix(urlPath, "/api/") {
		return false
	}
	if strings.HasPrefix(urlPath, "/assets/") || strings.HasPrefix(urlPath, "/icons/") {
		return true
	}
	ext := strings.ToLower(path.Ext(urlPath))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".svg", ".webp", ".ico", ".woff2", ".woff", ".ttf", ".eot", ".css", ".js", ".map":
		return true
	default:
		return false
	}
}

// NewHandler serves embedded static assets (or proxies to Vite when devProxyURL is set) with SPA History fallback.
func NewHandler(staticFS fs.FS, devProxyURL string) http.Handler {
	if strings.TrimSpace(devProxyURL) != "" {
		if target, err := url.Parse(strings.TrimSpace(devProxyURL)); err == nil {
			proxy := httputil.NewSingleHostReverseProxy(target)
			return proxy
		}
	}
	if staticFS == nil {
		staticFS = DistFS()
	}

	gzStore := &gzipCacheStore{
		entries:  make(map[string]cachedGzipEntry),
		inflight: make(map[string]*gzipFlight),
	}
	idxCache := &injectedIndexCache{}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}

		cleanPath := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(path.Base(cleanPath), ".") {
			http.NotFound(w, r)
			return
		}
		relPath := strings.TrimPrefix(cleanPath, "/")
		if relPath == "" {
			relPath = "index.html"
		}

		if serveFileIfExists(w, r, staticFS, relPath, cleanPath, gzStore, idxCache) {
			return
		}

		// Do not SPA-fallback missing files with extensions (e.g. /assets/missing.js or /favicon.ico).
		if path.Ext(cleanPath) != "" {
			http.NotFound(w, r)
			return
		}

		if serveFileIfExists(w, r, staticFS, "index.html", "/", gzStore, idxCache) {
			return
		}
		servePlaceholderHTML(w, r)
	})
}

const unbuiltPlaceholderHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>MiHub</title>
</head>
<body>
  <div id="app">MiHub WebUI Placeholder (run <code>cd web &amp;&amp; pnpm build</code> before building production binary)</div>
</body>
</html>
`

func servePlaceholderHTML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	applyNoStoreHeaders(w.Header())
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, unbuiltPlaceholderHTML)
	}
}

func serveFileIfExists(w http.ResponseWriter, r *http.Request, staticFS fs.FS, relPath, reqPath string, gzStore *gzipCacheStore, idxCache *injectedIndexCache) bool {
	info, err := fs.Stat(staticFS, relPath)
	if err != nil {
		return false
	}
	if info.IsDir() {
		relPath = path.Join(relPath, "index.html")
		info, err = fs.Stat(staticFS, relPath)
		if err != nil || info.IsDir() {
			return false
		}
	}

	if relPath == "index.html" {
		if cfg, ok := AppBootstrapConfigFromContext(r.Context()); ok {
			return serveInjectedIndexHTML(w, r, staticFS, relPath, info, cfg, idxCache)
		}
	}

	ext := strings.ToLower(filepath.Ext(relPath))
	if ext == ".html" || ext == ".htm" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		applyNoStoreHeaders(w.Header())
	} else {
		if ct := contentTypeForExt(ext); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		applyAssetCacheHeaders(w.Header(), reqPath)
	}

	compressible := isCompressibleExt(ext)
	if compressible {
		ensureVaryAcceptEncoding(w.Header())
	}

	if compressible && r.Header.Get("Range") == "" {
		if acceptsEncoding(r, "br") && servePrecompressed(w, r, staticFS, relPath, ".br", "br") {
			return true
		}
		if acceptsEncoding(r, "gzip") {
			if servePrecompressed(w, r, staticFS, relPath, ".gz", "gzip") {
				return true
			}
			if gzBytes, ok := getOrCompressGzip(staticFS, relPath, info, gzStore); ok {
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Del("Content-Length")
				http.ServeContent(w, r, path.Base(relPath), info.ModTime(), bytes.NewReader(gzBytes))
				return true
			}
		}
	}

	f, err := staticFS.Open(relPath)
	if err != nil {
		return false
	}
	defer f.Close()

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, path.Base(relPath), info.ModTime(), rs)
		return true
	}

	data, readErr := io.ReadAll(f)
	if readErr != nil {
		return false
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return true
}

func serveInjectedIndexHTML(w http.ResponseWriter, r *http.Request, staticFS fs.FS, relPath string, info fs.FileInfo, cfg AppBootstrapConfig, idxCache *injectedIndexCache) bool {
	var injected, gzBytes []byte
	wantGzip := acceptsEncoding(r, "gzip") && r.Header.Get("Range") == ""
	pubJSON, hasPubBootstrap := PublicBootstrapJSONFromContext(r.Context())

	if !hasPubBootstrap && idxCache != nil {
		idxCache.mu.RLock()
		if idxCache.valid && idxCache.relPath == relPath && idxCache.size == info.Size() && idxCache.modTime.Equal(info.ModTime()) && idxCache.cfg == cfg {
			injected = idxCache.plain
			gzBytes = idxCache.gz
		}
		idxCache.mu.RUnlock()
	}

	if injected == nil {
		f, err := staticFS.Open(relPath)
		if err != nil {
			return false
		}
		raw, readErr := io.ReadAll(f)
		_ = f.Close()
		if readErr != nil {
			return false
		}
		injected = injectBootstrapScriptsHTML(raw, cfg, pubJSON)
		if wantGzip {
			gzBytes, _ = compressGzipPooled(injected)
		}
		if !hasPubBootstrap && idxCache != nil {
			idxCache.mu.Lock()
			idxCache.valid = true
			idxCache.relPath = relPath
			idxCache.size = info.Size()
			idxCache.modTime = info.ModTime()
			idxCache.cfg = cfg
			idxCache.plain = injected
			idxCache.gz = gzBytes
			idxCache.mu.Unlock()
		}
	} else if !hasPubBootstrap && wantGzip && gzBytes == nil {
		gzBytes, _ = compressGzipPooled(injected)
		if idxCache != nil && gzBytes != nil {
			idxCache.mu.Lock()
			if idxCache.valid && idxCache.relPath == relPath && idxCache.size == info.Size() && idxCache.modTime.Equal(info.ModTime()) && idxCache.cfg == cfg && idxCache.gz == nil {
				idxCache.gz = gzBytes
			}
			idxCache.mu.Unlock()
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	applyNoStoreHeaders(w.Header())
	ensureVaryAcceptEncoding(w.Header())

	if wantGzip && len(gzBytes) > 0 {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(gzBytes)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(gzBytes)
		}
		return true
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(injected)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(injected)
	}
	return true
}

func servePrecompressed(w http.ResponseWriter, r *http.Request, staticFS fs.FS, relPath, ext, encoding string) bool {
	compPath := relPath + ext
	compInfo, err := fs.Stat(staticFS, compPath)
	if err != nil || compInfo.IsDir() {
		return false
	}
	compFile, err := staticFS.Open(compPath)
	if err != nil {
		return false
	}
	defer compFile.Close()

	if rs, ok := compFile.(io.ReadSeeker); ok {
		w.Header().Set("Content-Encoding", encoding)
		w.Header().Del("Content-Length")
		http.ServeContent(w, r, path.Base(relPath), compInfo.ModTime(), rs)
		return true
	}
	data, readErr := io.ReadAll(io.LimitReader(compFile, maxStaticReadBytes+1))
	if readErr != nil || int64(len(data)) > maxStaticReadBytes {
		return false
	}
	w.Header().Set("Content-Encoding", encoding)
	w.Header().Del("Content-Length")
	http.ServeContent(w, r, path.Base(relPath), compInfo.ModTime(), bytes.NewReader(data))
	return true
}

func getOrCompressGzip(staticFS fs.FS, relPath string, info fs.FileInfo, gzStore *gzipCacheStore) ([]byte, bool) {
	if gzStore != nil {
		gzStore.mu.RLock()
		if entry, ok := gzStore.entries[relPath]; ok && entry.size == info.Size() && entry.modTime.Equal(info.ModTime()) {
			gzStore.mu.RUnlock()
			return entry.data, true
		}
		gzStore.mu.RUnlock()

		gzStore.mu.Lock()
		if entry, ok := gzStore.entries[relPath]; ok && entry.size == info.Size() && entry.modTime.Equal(info.ModTime()) {
			gzStore.mu.Unlock()
			return entry.data, true
		}
		if fl, busy := gzStore.inflight[relPath]; busy {
			gzStore.mu.Unlock()
			<-fl.done
			return fl.data, fl.ok
		}
		fl := &gzipFlight{done: make(chan struct{})}
		gzStore.inflight[relPath] = fl
		gzStore.mu.Unlock()

		defer func() {
			gzStore.mu.Lock()
			delete(gzStore.inflight, relPath)
			gzStore.mu.Unlock()
			close(fl.done)
		}()

		f, err := staticFS.Open(relPath)
		if err != nil {
			return nil, false
		}
		raw, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			return nil, false
		}
		gzBytes, ok := compressGzipPooled(raw)
		if !ok {
			return nil, false
		}
		fl.data = gzBytes
		fl.ok = true

		gzStore.mu.Lock()
		if len(gzStore.entries) < maxGzipCacheEntries {
			gzStore.entries[relPath] = cachedGzipEntry{
				size:    info.Size(),
				modTime: info.ModTime(),
				data:    gzBytes,
			}
		}
		gzStore.mu.Unlock()
		return gzBytes, true
	}

	f, err := staticFS.Open(relPath)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, false
	}
	return compressGzipPooled(raw)
}

func contentTypeForExt(ext string) string {
	switch ext {
	case ".webp":
		return "image/webp"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json; charset=utf-8"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return ""
}

func isCompressibleExt(ext string) bool {
	switch ext {
	case ".js", ".css", ".html", ".htm", ".svg", ".json":
		return true
	default:
		return false
	}
}

func ensureVaryAcceptEncoding(h http.Header) {
	for _, v := range h.Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

func acceptsEncoding(r *http.Request, target string) bool {
	if r == nil {
		return false
	}
	for _, headerVal := range r.Header.Values("Accept-Encoding") {
		for _, token := range strings.Split(headerVal, ",") {
			parts := strings.Split(strings.TrimSpace(token), ";")
			encoding := strings.ToLower(strings.TrimSpace(parts[0]))
			if encoding != target {
				continue
			}
			allowed := true
			for _, param := range parts[1:] {
				kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
				if len(kv) != 2 || strings.ToLower(strings.TrimSpace(kv[0])) != "q" {
					continue
				}
				if q, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64); err == nil && q <= 0 {
					allowed = false
				}
			}
			if allowed {
				return true
			}
		}
	}
	return false
}

func applyNoStoreHeaders(h http.Header) {
	h.Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	h.Set("CDN-Cache-Control", "no-store, no-cache, must-revalidate")
	h.Set("Surrogate-Control", "no-store, no-cache, must-revalidate")
	h.Set("Pragma", "no-cache")
	h.Set("Expires", "0")
}

func applyAssetCacheHeaders(h http.Header, pathname string) {
	if strings.HasPrefix(pathname, "/assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		h.Set("CDN-Cache-Control", "public, max-age=31536000, immutable")
		return
	}
	ext := strings.ToLower(path.Ext(pathname))
	if strings.HasPrefix(pathname, "/icons/") ||
		ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".svg" ||
		ext == ".webp" || ext == ".ico" || ext == ".woff2" || ext == ".woff" ||
		ext == ".ttf" || ext == ".eot" {
		h.Set("Cache-Control", "public, max-age=604800, stale-while-revalidate=86400")
		h.Set("CDN-Cache-Control", "public, max-age=604800, stale-while-revalidate=86400")
	}
}
