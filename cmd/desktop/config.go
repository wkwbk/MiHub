package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/wkwbk/MiHub/internal/app"
)

const defaultDesktopFallbackDir = "./data/desktop"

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

// newDesktopAppOptions builds app.Options for the local desktop MasterApp instance.
func newDesktopAppOptions(dataDir, devProxy, desktopToken, probeCoreBin, probeXrayBin, version string) app.Options {
	return app.Options{
		DataDir:      dataDir,
		CertsDir:     filepath.Join(dataDir, "certs"),
		DisableTLS:   true,
		ListenAddr:   "127.0.0.1:0",
		AuthMode:     app.AuthModeDual,
		DesktopToken: desktopToken,
		DevProxyURL:  strings.TrimRight(strings.TrimSpace(devProxy), "/"),
		ProbeCoreBin: strings.TrimSpace(probeCoreBin),
		ProbeXrayBin: strings.TrimSpace(probeXrayBin),
		Version:      version,
	}
}
