package webui

import (
	"embed"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"path/filepath"
	"strings"
)

//go:embed all:dist
var embeddedDist embed.FS

// DistFS returns the embedded Vue frontend dist filesystem rooted at dist/.
func DistFS() fs.FS {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return embeddedDist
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

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}

		cleanPath := path.Clean("/" + r.URL.Path)
		relPath := strings.TrimPrefix(cleanPath, "/")
		if relPath == "" {
			relPath = "index.html"
		}

		if serveFileIfExists(w, r, staticFS, relPath, cleanPath) {
			return
		}

		// Do not SPA-fallback missing files with extensions (e.g. /assets/missing.js or /favicon.ico).
		if path.Ext(cleanPath) != "" {
			http.NotFound(w, r)
			return
		}

		if serveFileIfExists(w, r, staticFS, "index.html", "/") {
			return
		}
		http.NotFound(w, r)
	})
}

func serveFileIfExists(w http.ResponseWriter, r *http.Request, staticFS fs.FS, relPath, reqPath string) bool {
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

	f, err := staticFS.Open(relPath)
	if err != nil {
		return false
	}
	defer f.Close()

	ext := strings.ToLower(filepath.Ext(relPath))
	if ext == ".html" || ext == ".htm" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		applyNoStoreHeaders(w.Header())
	} else {
		if ct := mime.TypeByExtension(ext); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		applyAssetCacheHeaders(w.Header(), reqPath)
	}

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
