package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/wkwbk/MiHub/internal/repo"
)

const maxPublicIconBytes = 200 * 1024

var (
	validPublicIconHashPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
	unsafeSVGPattern           = regexp.MustCompile(`(?i)(<\s*(script|foreignobject|iframe|embed|object)\b|javascript:|\bon[a-z]+\s*=)`)
)

func detectAndValidatePublicIcon(declaredContentType string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("Icon payload is empty")
	}
	if len(data) > maxPublicIconBytes {
		return "", errors.New("Icon image is too large (max 200KB)")
	}

	declared := strings.ToLower(strings.TrimSpace(strings.Split(declaredContentType, ";")[0]))
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	lowerPrefix := bytes.ToLower(trimmed)

	isSVGPayload := bytes.HasPrefix(lowerPrefix, []byte("<svg")) ||
		(bytes.HasPrefix(lowerPrefix, []byte("<?xml")) && bytes.Contains(lowerPrefix, []byte("<svg")))
	if declared == "image/svg+xml" || isSVGPayload {
		if !bytes.Contains(lowerPrefix, []byte("<svg")) {
			return "", errors.New("Invalid SVG icon payload")
		}
		if unsafeSVGPattern.Match(data) {
			return "", errors.New("SVG icon contains disallowed scripting content")
		}
		return "image/svg+xml", nil
	}

	if len(data) >= 4 && data[0] == 0 && data[1] == 0 && (data[2] == 1 || data[2] == 2) && data[3] == 0 {
		return "image/x-icon", nil
	}

	switch detected := http.DetectContentType(data); detected {
	case "image/webp", "image/png", "image/jpeg", "image/gif":
		return detected, nil
	default:
		return "", errors.New("Unsupported image format")
	}
}

// validatePublicCollectionIcon enforces a positive allowlist for collection icon values:
// empty, safe app-relative path (/...), valid http(s) URL, or short emoji/glyph text (<= 16 runes).
func validatePublicCollectionIcon(raw string) error {
	icon := strings.TrimSpace(raw)
	if icon == "" {
		return nil
	}
	if strings.ContainsAny(icon, "\r\n\t") {
		return errors.New("Invalid icon value")
	}
	if strings.HasPrefix(icon, "/") {
		if strings.HasPrefix(icon, "//") || strings.Contains(icon, "..") || strings.ContainsAny(icon, " ") || len(icon) > 512 {
			return errors.New("Invalid icon path")
		}
		return nil
	}
	lower := strings.ToLower(icon)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if len(icon) > 2048 {
			return errors.New("Icon URL is too long")
		}
		u, err := url.Parse(icon)
		if err != nil || u.Host == "" {
			return errors.New("Invalid icon URL")
		}
		return nil
	}
	if strings.ContainsAny(icon, ":/") || utf8.RuneCountInString(icon) > 16 {
		return errors.New("Invalid icon: must be an uploaded/http(s) image URL or a short emoji")
	}
	return nil
}

func (rt *Router) handlePublicIcons(w http.ResponseWriter, r *http.Request) {
	if rt.publicIcons == nil {
		writeStandardError(w, http.StatusServiceUnavailable, "Public icon store unavailable", "INTERNAL_ERROR")
		return
	}

	switch r.Method {
	case http.MethodGet, http.MethodHead:
		if !strings.HasPrefix(r.URL.Path, repo.PublicIconURLPrefix) {
			http.NotFound(w, r)
			return
		}
		hash := strings.TrimPrefix(r.URL.Path, repo.PublicIconURLPrefix)
		if !validPublicIconHashPattern.MatchString(hash) {
			http.NotFound(w, r)
			return
		}
		rec, found, err := rt.publicIcons.Get(r.Context(), hash)
		if err != nil {
			rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "public_icons.get", err, "Failed to load icon", "INTERNAL_ERROR")
			return
		}
		if !found || rec == nil {
			http.NotFound(w, r)
			return
		}

		etag := `"` + rec.Hash + `"`
		h := w.Header()
		h.Set("Content-Type", rec.Mime)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		h.Set("CDN-Cache-Control", "public, max-age=31536000, immutable")
		h.Set("ETag", etag)

		if ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(rec.Data)
		}

	case http.MethodPost:
		if r.URL.Path != "/api/public/icons" {
			http.NotFound(w, r)
			return
		}
		authRes := authenticateRequestCached(rt.auth, r)
		if !authRes.Authenticated {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Unauthorized"})
			return
		}

		data, err := io.ReadAll(io.LimitReader(r.Body, maxPublicIconBytes+1))
		if err != nil {
			writeStandardError(w, http.StatusBadRequest, "Failed to read icon payload", "BAD_REQUEST")
			return
		}
		if len(data) == 0 {
			writeStandardError(w, http.StatusBadRequest, "Icon payload is empty", "BAD_REQUEST")
			return
		}
		if len(data) > maxPublicIconBytes {
			writeStandardError(w, http.StatusBadRequest, "Icon image is too large (max 200KB)", "BAD_REQUEST")
			return
		}

		mime, err := detectAndValidatePublicIcon(r.Header.Get("Content-Type"), data)
		if err != nil {
			writeStandardError(w, http.StatusBadRequest, err.Error(), "INVALID_ICON")
			return
		}

		hash, err := rt.publicIcons.Put(r.Context(), mime, data)
		if err != nil {
			rt.writeInternalStandardError(w, r, http.StatusInternalServerError, "public_icons.put", err, "Failed to store icon", "INTERNAL_ERROR")
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"data": map[string]any{
				"hash": hash,
				"url":  repo.PublicIconURLPrefix + hash,
				"mime": mime,
				"size": len(data),
			},
		})

	default:
		writeStandardError(w, http.StatusMethodNotAllowed, "Method Not Allowed", "METHOD_NOT_ALLOWED")
	}
}

func (rt *Router) gcUnusedPublicIcons(ctx context.Context) {
	if rt == nil || rt.publicIcons == nil || rt.settings == nil {
		return
	}
	referenced := make(map[string]struct{})
	specs := []publicCollectionSpec{
		clientsCollectionSpec,
		publicCoresCollectionSpec,
		publicLinksCollectionSpec,
	}
	for _, spec := range specs {
		var raw any
		found, err := rt.settings.GetJSON(ctx, spec.storageKey, &raw)
		if err != nil || !found {
			continue
		}
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		collectIconHashes(m["items"], referenced)
	}
	_, _ = rt.publicIcons.DeleteUnused(ctx, referenced)
}

func collectIconHashes(rawItems any, dst map[string]struct{}) {
	items, ok := rawItems.([]any)
	if !ok {
		return
	}
	for _, el := range items {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		icon := strings.TrimSpace(strVal(m, "icon"))
		if !strings.HasPrefix(icon, repo.PublicIconURLPrefix) {
			continue
		}
		hash := strings.TrimPrefix(icon, repo.PublicIconURLPrefix)
		if validPublicIconHashPattern.MatchString(hash) {
			dst[hash] = struct{}{}
		}
	}
}
