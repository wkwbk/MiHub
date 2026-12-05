package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/wkwbk/MiHub/internal/app"
)

const (
	defaultDesktopFallbackDir = "./data/desktop"
	// defaultDesktopListenAddr keeps a stable loopback origin across restarts so
	// WebView2 localStorage preferences (locale, theme, UI state) persist.
	defaultDesktopListenAddr = "127.0.0.1:18992"
)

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

// newDesktopAppOptions builds app.Options for the local desktop MasterApp instance.
func newDesktopAppOptions(dataDir, devProxy, desktopToken, probeCoreBin, probeXrayBin, version string) app.Options {
	return app.Options{
		DataDir:      dataDir,
		CertsDir:     filepath.Join(dataDir, "certs"),
		DisableTLS:   true,
		ListenAddr:   resolveDesktopListenAddr(defaultDesktopListenAddr),
		AuthMode:     app.AuthModeDual,
		DesktopToken: desktopToken,
		DevProxyURL:  strings.TrimRight(strings.TrimSpace(devProxy), "/"),
		ProbeCoreBin: strings.TrimSpace(probeCoreBin),
		ProbeXrayBin: strings.TrimSpace(probeXrayBin),
		Version:      version,
	}
}
