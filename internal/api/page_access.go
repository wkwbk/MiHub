package api

import (
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/repo"
)

func resolveDisguiseRedirectTarget(r *http.Request, disguise map[string]any) string {
	if disguise == nil {
		return ""
	}
	raw := trimmedStr(disguise, "redirectUrl")
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "/") {
		if base := buildFullRequestURL(r); base != "" {
			if bu, err := url.Parse(base); err == nil {
				if ref, err := url.Parse(raw); err == nil {
					return bu.ResolveReference(ref).String()
				}
			}
		}
		return raw
	}
	if !strings.Contains(raw, "://") {
		candidate := "https://" + raw
		if repo.IsValidHTTPURL(candidate) {
			return candidate
		}
		return ""
	}
	if repo.IsValidHTTPURL(raw) {
		return raw
	}
	return ""
}

func isSameRedirectURL(r *http.Request, target string) bool {
	if r == nil || target == "" {
		return false
	}
	if target == r.URL.String() {
		return true
	}
	full := buildFullRequestURL(r)
	if full == "" {
		return false
	}
	tu, err1 := url.Parse(target)
	fu, err2 := url.Parse(full)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(tu.Scheme, fu.Scheme) &&
		strings.EqualFold(tu.Host, fu.Host) &&
		tu.Path == fu.Path &&
		tu.RawQuery == fu.RawQuery
}

// PanelAdminSubRoutes enumerates every authenticated admin route suffix relative to panelBasePath.
// Must stay synchronized with frontend PANEL_ADMIN_SUB_ROUTES in web/src/utils/panel-path.ts.
var PanelAdminSubRoutes = []string{"", "/nodes", "/groups", "/subscriptions", "/agents", "/logs", "/settings"}

func normalizeRequestPathname(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return "/"
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	cleaned := strings.TrimRight(trimmed, "/")
	if cleaned == "" {
		return "/"
	}
	return cleaned
}

func isWithinPanelBasePath(pathname, panelBase string) bool {
	cleanPath := normalizeRequestPathname(pathname)
	cleanBase := auth.NormalizePanelBasePath(panelBase)
	return cleanPath == cleanBase || strings.HasPrefix(cleanPath, cleanBase+"/")
}

func isKnownPanelAdminRoute(pathname, panelBase string) bool {
	cleanPath := normalizeRequestPathname(pathname)
	cleanBase := auth.NormalizePanelBasePath(panelBase)
	for _, sub := range PanelAdminSubRoutes {
		if cleanPath == cleanBase+sub {
			return true
		}
	}
	return false
}

func resolveLegacyDashboardRedirect(pathname, rawQuery, panelBase string) (string, bool) {
	cleanPath := normalizeRequestPathname(pathname)
	cleanBase := auth.NormalizePanelBasePath(panelBase)
	var target string
	if cleanPath == "/dashboard" {
		target = cleanBase
	} else if strings.HasPrefix(cleanPath, "/dashboard/") {
		suffix := strings.TrimPrefix(cleanPath, "/dashboard")
		for _, sub := range PanelAdminSubRoutes {
			if sub != "" && suffix == sub {
				target = cleanBase + sub
				break
			}
		}
	}
	if target == "" {
		return "", false
	}
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	return target, true
}

// EvaluatePageAccess returns true if the SPA request is permitted, or false if the disguise 404/302 blocker should respond.
func EvaluatePageAccess(r *http.Request, settingsMain map[string]any, authenticated bool) bool {
	rawPath := "/"
	if r != nil && r.URL != nil && r.URL.Path != "" {
		rawPath = r.URL.Path
	}
	cleanPath := normalizeRequestPathname(rawPath)
	panelBase := auth.ResolvePanelBasePath(settingsMain)
	hasCustomPanelPath := auth.IsCustomPanelBasePath(panelBase)
	loginPath := auth.PanelLoginPath(panelBase)

	// 1. Active login path is always allowed so the admin cannot lock themselves out.
	if cleanPath == loginPath {
		return true
	}

	// 2. When a custom stealth panel base path is active, visiting its root directly is allowed
	// so old bookmarks work and the SPA can smoothly guide unauthenticated users to {panelBase}/login.
	if hasCustomPanelPath && cleanPath == panelBase {
		return true
	}

	// 3. Public landing pages: / and /explore.
	if cleanPath == "/" || cleanPath == "/explore" {
		if parseBoolOrDefault(settingsMain, "enablePublicPage", true) {
			return true
		}
		return authenticated
	}

	// 4. Known Admin SPA routes under {panelBase}.
	if isKnownPanelAdminRoute(cleanPath, panelBase) {
		return authenticated
	}

	// 5. All other routes (including legacy /login, /dashboard/*, and default /panel/* when customized) are blocked.
	return false
}

// WriteDisguiseBlockedResponse serves either a 302 redirect (if pageType=="redirect" with valid URL)
// or a non-cacheable 404 HTML disguise page.
func WriteDisguiseBlockedResponse(w http.ResponseWriter, r *http.Request, disguise map[string]any) {
	if disguise != nil && strVal(disguise, "pageType") == "redirect" {
		if target := resolveDisguiseRedirectTarget(r, disguise); target != "" && !isSameRedirectURL(r, target) {
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
			w.Header().Set("CDN-Cache-Control", "no-store")
			w.Header().Set("Surrogate-Control", "no-store")
			w.Header().Set("Pragma", "no-cache")
			w.Header().Set("Expires", "0")
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
	}

	homeLink := ""
	if disguise != nil && strVal(disguise, "pageType") == "redirect" {
		if homeHref := resolveDisguiseRedirectTarget(r, disguise); homeHref != "" {
			homeLink = `<a href="` + html.EscapeString(homeHref) + `" class="home-link">返回首页</a>`
		}
	}

	body := `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>404 Not Found</title>
<style>
*{margin:0;padding:0;box-sizing:border-box}
:root{color-scheme:light dark;--bg:#fafafa;--surface:#fff;--border:#e4e4e7;--fg:#18181b;--fg-muted:#71717a;--btn-bg:#18181b;--btn-fg:#fafafa}
@media(prefers-color-scheme:dark){:root{--bg:#131515;--surface:#171717;--border:#27272a;--fg:#f4f4f5;--fg-muted:#a1a1aa;--btn-bg:#f4f4f5;--btn-fg:#18181b}}
body{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;background:var(--bg);min-height:100vh;display:flex;align-items:center;justify-content:center;color:var(--fg)}
.card{background:var(--surface);border:1px solid var(--border);border-radius:6px;padding:2.5rem;max-width:32rem;width:90%;text-align:center}
.error-code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:4.5rem;font-weight:700;line-height:1;margin-bottom:1rem}
h1{font-size:1.25rem;font-weight:600;margin-bottom:.75rem}
p{font-size:.875rem;color:var(--fg-muted);line-height:1.625;margin-bottom:2rem}
.home-link{display:inline-flex;align-items:center;justify-content:center;padding:.625rem 1.5rem;background:var(--btn-bg);color:var(--btn-fg);border-radius:6px;text-decoration:none;font-size:.875rem;font-weight:500}
</style>
</head>
<body>
<div class="card">
<div class="error-code">404</div>
<h1>页面未找到</h1>
<p>您访问的页面不存在或已被移除，请检查访问地址是否正确。</p>
` + homeLink + `
</div>
</body>
</html>`

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	w.Header().Set("CDN-Cache-Control", "no-store")
	w.Header().Set("Surrogate-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(body))
}
