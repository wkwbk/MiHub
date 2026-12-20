package releaseutil

import (
	"fmt"
	"strings"
)

const (
	RepoMiHub         = "wkwbk/MiHub"
	RepoXray          = "XTLS/Xray-core"
	RepoSingBox       = "SagerNet/sing-box"
	RepoMihomo        = "MetaCubeX/mihomo"
	RepoV2RayRulesDat = "Loyalsoldier/v2ray-rules-dat"
)

// SingboxAssetOptions controls platform-specific asset naming options for sing-box releases.
type SingboxAssetOptions struct {
	UseMusl bool
}

// ApplyGitHubProxyPrefix prefixes rawURL with proxyPrefix when configured.
func ApplyGitHubProxyPrefix(rawURL, proxyPrefix string) string {
	prefix := strings.TrimSpace(proxyPrefix)
	if prefix == "" {
		return rawURL
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix + rawURL
}

// NormalizeVersion strips leading/trailing whitespace and an optional leading "v" prefix.
func NormalizeVersion(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

// VersionsMatch reports whether an installed version matches targetTag (ignoring leading "v" and rejecting "-dev" builds).
func VersionsMatch(installed, targetTag string) bool {
	i := NormalizeVersion(installed)
	t := NormalizeVersion(targetTag)
	if i == "" || t == "" || strings.Contains(i, "-dev") {
		return false
	}
	return i == t
}

// WorkerBinaryAssetName returns the official MiHub Worker release binary filename for goos/goarch.
func WorkerBinaryAssetName(goos, goarch string) (string, error) {
	switch goos {
	case "linux":
		switch goarch {
		case "amd64":
			return "mihub-worker-linux-amd64", nil
		case "arm64":
			return "mihub-worker-linux-arm64", nil
		}
	case "windows":
		switch goarch {
		case "amd64":
			return "mihub-worker-windows-amd64.exe", nil
		}
	}
	return "", fmt.Errorf("unsupported platform %s/%s for worker self-upgrade", goos, goarch)
}

// XrayZipAssetName returns the XTLS/Xray-core release zip filename for goos/goarch.
func XrayZipAssetName(goos, goarch string) (string, error) {
	switch goos {
	case "linux":
		switch goarch {
		case "amd64":
			return "Xray-linux-64.zip", nil
		case "arm64":
			return "Xray-linux-arm64-v8a.zip", nil
		case "386":
			return "Xray-linux-32.zip", nil
		case "arm":
			return "Xray-linux-arm32-v7a.zip", nil
		}
	case "windows":
		switch goarch {
		case "amd64":
			return "Xray-windows-64.zip", nil
		case "arm64":
			return "Xray-windows-arm64-v8a.zip", nil
		}
	case "darwin":
		switch goarch {
		case "amd64":
			return "Xray-macos-64.zip", nil
		case "arm64":
			return "Xray-macos-arm64-v8a.zip", nil
		}
	}
	return "", fmt.Errorf("unsupported platform %s/%s for Xray", goos, goarch)
}

// SingboxAssetSuffix returns the platform archive suffix and whether it is a zip archive.
func SingboxAssetSuffix(goos, goarch string, opts SingboxAssetOptions) (suffix string, isZip bool, err error) {
	switch goos {
	case "linux":
		if goarch != "amd64" && goarch != "arm64" {
			return "", false, fmt.Errorf("unsupported platform %s/%s for sing-box", goos, goarch)
		}
		if opts.UseMusl {
			return "linux-" + goarch + "-musl.tar.gz", false, nil
		}
		return "linux-" + goarch + ".tar.gz", false, nil
	case "windows":
		if goarch != "amd64" && goarch != "arm64" {
			return "", false, fmt.Errorf("unsupported platform %s/%s for sing-box", goos, goarch)
		}
		return "windows-" + goarch + ".zip", true, nil
	case "darwin":
		if goarch != "amd64" && goarch != "arm64" {
			return "", false, fmt.Errorf("unsupported platform %s/%s for sing-box", goos, goarch)
		}
		return "darwin-" + goarch + ".tar.gz", false, nil
	default:
		return "", false, fmt.Errorf("unsupported platform %s/%s for sing-box", goos, goarch)
	}
}

// SingboxReleaseAssetName returns the full SagerNet/sing-box release archive name for version and goos/goarch.
func SingboxReleaseAssetName(version, goos, goarch string, opts SingboxAssetOptions) (asset string, isZip bool, err error) {
	suffix, isZip, err := SingboxAssetSuffix(goos, goarch, opts)
	if err != nil {
		return "", false, err
	}
	return fmt.Sprintf("sing-box-%s-%s", NormalizeVersion(version), suffix), isZip, nil
}

// MihomoReleaseAssetName returns the MetaCubeX/mihomo release archive name and archive kind ("gz" or "zip").
func MihomoReleaseAssetName(version, goos, goarch string) (asset string, archiveKind string, err error) {
	vTag := "v" + NormalizeVersion(version)
	switch goos {
	case "linux":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("mihomo-linux-amd64-compatible-%s.gz", vTag), "gz", nil
		case "arm64":
			return fmt.Sprintf("mihomo-linux-arm64-%s.gz", vTag), "gz", nil
		}
	case "windows":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("mihomo-windows-amd64-compatible-%s.zip", vTag), "zip", nil
		case "arm64":
			return fmt.Sprintf("mihomo-windows-arm64-%s.zip", vTag), "zip", nil
		}
	case "darwin":
		switch goarch {
		case "amd64":
			return fmt.Sprintf("mihomo-darwin-amd64-compatible-%s.gz", vTag), "gz", nil
		case "arm64":
			return fmt.Sprintf("mihomo-darwin-arm64-%s.gz", vTag), "gz", nil
		}
	}
	return "", "", fmt.Errorf("unsupported platform %s/%s for mihomo", goos, goarch)
}
