package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image/color"
	"net"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/wkwbk/MiHub/internal/app"
)

const (
	defaultDesktopFallbackDir = "./data/desktop"
	// defaultDesktopListenAddr keeps a stable loopback origin across restarts so
	// WebView2 localStorage preferences (locale, theme, UI state) persist.
	defaultDesktopListenAddr = "127.0.0.1:18992"
	// desktopTitleBarHeight matches the desktop App Shell titlebar height (h-12 = 48px)
	// so native window controls align cleanly with the integrated top bar.
	desktopTitleBarHeight = 48
)

const desktopPreloadScript = `(() => {
  window.__MIHUB_DESKTOP__ = true;
  const markDesktop = () => {
    if (document.documentElement) {
      document.documentElement.classList.add('desktop-app');
    }
  };
  markDesktop();
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', markDesktop, { once: true });
  }
})();`

// resolveDataDir chooses the persistent desktop data directory in precedence order:
// --data-dir flag > MIHUB_DATA_DIR env > <os.UserConfigDir()>/MiHub > ./data/desktop.
func resolveDataDir(flagValue, envValue string, userConfigDir func() (string, error)) string {
	if trimmed := strings.TrimSpace(flagValue); trimmed != "" {
		return filepath.Clean(trimmed)
	}
	if trimmed := strings.TrimSpace(envValue); trimmed != "" {
		return filepath.Clean(trimmed)
	}
	if userConfigDir != nil {
		if cfgDir, err := userConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
			return filepath.Join(strings.TrimSpace(cfgDir), "MiHub")
		}
	}
	return defaultDesktopFallbackDir
}

// generateDesktopToken generates a 32-byte cryptographically random hex token.
func generateDesktopToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate desktop token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// buildBootstrapURL builds the loopback-only auto-login bootstrap URL using a one-time nonce.
func buildBootstrapURL(baseURL, nonce string) string {
	return strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/_desktop/bootstrap?nonce=" + url.QueryEscape(nonce)
}

// resolveDesktopListenAddr prefers a stable loopback address so the WebView
// origin stays constant across restarts, falling back to an ephemeral port
// ("127.0.0.1:0") if the preferred port is already occupied.
func resolveDesktopListenAddr(preferredAddr string) string {
	addr := strings.TrimSpace(preferredAddr)
	if addr == "" || strings.HasSuffix(addr, ":0") {
		return "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "127.0.0.1:0"
	}
	_ = ln.Close()
	return addr
}

// isExternalWebURL reports whether rawURL points to an http/https origin
// different from the local desktop server baseURL.
func isExternalWebURL(rawURL, baseURL string) bool {
	target, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || target.Host == "" {
		return false
	}
	scheme := strings.ToLower(target.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Host == "" {
		return true
	}
	return !strings.EqualFold(target.Scheme, base.Scheme) || !strings.EqualFold(target.Host, base.Host)
}

// themeSourceForColor maps a page theme-color value to the matching native
// window button theme so Windows caption glyphs stay legible in both modes.
func themeSourceForColor(c color.NRGBA) mygo.ThemeSource {
	luma := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
	if luma < 128 {
		return mygo.ThemeDark
	}
	return mygo.ThemeLight
}

// newDesktopAppOptions builds app.Options for the local desktop MasterApp instance.
func newDesktopAppOptions(dataDir, devProxy, desktopToken, probeCoreBin, probeXrayBin, version string) app.Options {
	return app.Options{
		Mode:               app.AppModeDesktop,
		DataDir:            dataDir,
		CertsDir:           filepath.Join(dataDir, "certs"),
		DisableTLS:         true,
		ListenAddr:         resolveDesktopListenAddr(defaultDesktopListenAddr),
		FallbackListenAddr: "127.0.0.1:0",
		AuthMode:           app.AuthModeDual,
		DesktopToken:       desktopToken,
		DevProxyURL:        strings.TrimRight(strings.TrimSpace(devProxy), "/"),
		ProbeCoreBin:       strings.TrimSpace(probeCoreBin),
		ProbeXrayBin:       strings.TrimSpace(probeXrayBin),
		Version:            version,
	}
}
