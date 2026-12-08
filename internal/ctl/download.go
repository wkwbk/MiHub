package ctl

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wkwbk/MiHub/internal/releaseutil"
)

var releaseTagVerRe = regexp.MustCompile(`^v[0-9]`)

func (a *App) httpGetBytes(ctx context.Context, rawURL string, headers map[string]string, retries int) ([]byte, error) {
	return releaseutil.GetBytes(ctx, a.HTTPClient, rawURL, headers, retries, releaseutil.DefaultMaxGetBytes)
}

func (a *App) httpDownloadFile(ctx context.Context, rawURL, destPath string, retries int) error {
	return releaseutil.DownloadFile(ctx, a.HTTPClient, rawURL, destPath, map[string]string{"User-Agent": "mihub-ctl"}, retries, 0)
}

func (a *App) resolveRedirectTag(ctx context.Context, targetURL string) string {
	return releaseutil.ResolveRedirectTag(ctx, a.HTTPClient, targetURL, "mihub-ctl")
}

// ResolveReleaseTag resolves the target release tag from Version or GitHub Releases.
func (a *App) ResolveReleaseTag(ctx context.Context) (string, error) {
	if v := strings.TrimSpace(a.Cfg.Version); v != "" && v != "latest" {
		return v, nil
	}

	headers := map[string]string{
		"Accept":     "application/vnd.github+json",
		"User-Agent": "mihub-installer",
	}

	latestAPI := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", a.Cfg.Repo)
	if body, err := a.httpGetBytes(ctx, latestAPI, headers, 1); err == nil {
		var rel struct {
			TagName string `json:"tag_name"`
		}
		if json.Unmarshal(body, &rel) == nil && strings.TrimSpace(rel.TagName) != "" {
			return strings.TrimSpace(rel.TagName), nil
		}
	}

	if tag := a.resolveRedirectTag(ctx, a.Cfg.GitHubURL(fmt.Sprintf("https://github.com/%s/releases/latest", a.Cfg.Repo))); tag != "" {
		return tag, nil
	}

	listAPI := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=20", a.Cfg.Repo)
	if body, err := a.httpGetBytes(ctx, listAPI, headers, 1); err == nil {
		var rels []struct {
			TagName string `json:"tag_name"`
		}
		if json.Unmarshal(body, &rels) == nil {
			for _, r := range rels {
				t := strings.TrimSpace(r.TagName)
				if releaseTagVerRe.MatchString(t) {
					return t, nil
				}
			}
		}
	}

	return "", fmt.Errorf("无法从 %s 获取 Release 标签；请检查网络或通过 --version <vX.Y.Z> 指定版本", a.Cfg.Repo)
}

// ParseChecksum extracts the expected 64-char SHA-256 hex digest for assetName from checksums.txt.
func ParseChecksum(content, assetName string) (string, error) {
	return releaseutil.ParseChecksumsTxt(content, assetName)
}

// VerifyFileSHA256 verifies that filePath matches expectedHex.
func VerifyFileSHA256(filePath, expectedHex string) error {
	return releaseutil.VerifyFileSHA256(filePath, expectedHex)
}

// AtomicInstallFile copies srcPath to a staging file next to destPath and renames it atomically.
func AtomicInstallFile(srcPath, destPath string, perm os.FileMode) error {
	return releaseutil.AtomicInstallFile(srcPath, destPath, perm)
}

// DownloadAndVerify downloads assetName and checksums.txt, validates SHA-256, and installs atomically.
func (a *App) DownloadAndVerify(ctx context.Context, tag, assetName, destPath string) error {
	tmpDir, err := os.MkdirTemp("", "mihub-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	binURL := a.Cfg.GitHubURL(fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", a.Cfg.Repo, tag, assetName))
	checksumURL := a.Cfg.GitHubURL(fmt.Sprintf("https://github.com/%s/releases/download/%s/checksums.txt", a.Cfg.Repo, tag))

	a.logInfo("正在下载 %s (%s)...", assetName, tag)
	tmpAsset := filepath.Join(tmpDir, assetName)
	if err := a.httpDownloadFile(ctx, binURL, tmpAsset, 3); err != nil {
		return fmt.Errorf("下载 %s 失败 (%s): %w", assetName, binURL, err)
	}

	a.logInfo("正在下载 checksums.txt 并校验 SHA-256...")
	checksumBytes, err := a.httpGetBytes(ctx, checksumURL, map[string]string{"User-Agent": "mihub-ctl"}, 3)
	if err != nil {
		return fmt.Errorf("下载 checksums.txt 失败 (%s): %w", checksumURL, err)
	}
	expectedHex, err := ParseChecksum(string(checksumBytes), assetName)
	if err != nil {
		return err
	}
	if err := VerifyFileSHA256(tmpAsset, expectedHex); err != nil {
		return fmt.Errorf("SHA-256 校验失败 (%s)，拒绝安装未验证的二进制文件: %w", assetName, err)
	}
	a.logOK("SHA-256 校验通过: %s", assetName)

	return AtomicInstallFile(tmpAsset, destPath, 0o755)
}

// VersionsMatch compares an installed binary version string against a release tag.
func VersionsMatch(installed, targetTag string) bool {
	return releaseutil.VersionsMatch(installed, targetTag)
}

func (a *App) installedBinaryVersion(binPath string) string {
	info, err := os.Stat(binPath)
	if err != nil || info.IsDir() {
		return ""
	}
	out, err := a.Runner.Output(binPath, "--version")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// ParseDgstSHA256 extracts the SHA2-256 digest from an Xray .dgst file.
func ParseDgstSHA256(content string) (string, error) {
	return releaseutil.ParseDgstSHA256(content)
}

// ExtractXrayZip extracts xray (optional) and geoip.dat/geosite.dat from zipPath atomically.
func ExtractXrayZip(zipPath, binDest, assetDir string, installBin bool) error {
	return releaseutil.ExtractXrayZip(zipPath, binDest, assetDir, installBin)
}

// InstallXray downloads, verifies, and installs xray-core and geodata if missing.
func (a *App) InstallXray(ctx context.Context, arch string) error {
	assetDir := a.Cfg.XrayAssetDir
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return err
	}

	hasBin := a.hasExecutable("xray", a.Cfg.XrayBin)
	hasGeo := fileNonEmpty(filepath.Join(assetDir, "geoip.dat")) && fileNonEmpty(filepath.Join(assetDir, "geosite.dat"))
	if hasBin && hasGeo {
		a.logInfo("Xray 内核与 geodata 资源已就绪，跳过安装。")
		return nil
	}

	asset, err := releaseutil.XrayZipAssetName("linux", arch)
	if err != nil {
		return fmt.Errorf("不支持的 Xray 架构: %s", arch)
	}

	tmpDir, err := os.MkdirTemp("", "mihub-xray-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	zipURL := a.Cfg.GitHubURL("https://github.com/" + releaseutil.RepoXray + "/releases/latest/download/" + asset)
	dgstURL := a.Cfg.GitHubURL("https://github.com/" + releaseutil.RepoXray + "/releases/latest/download/" + asset + ".dgst")

	a.logInfo("正在下载并安装 xray-core 与 geodata (%s)...", asset)
	zipPath := filepath.Join(tmpDir, asset)
	if err := a.httpDownloadFile(ctx, zipURL, zipPath, 3); err != nil {
		return fmt.Errorf("下载 %s 失败: %w", asset, err)
	}

	a.logInfo("正在下载 %s.dgst 并校验 SHA2-256...", asset)
	dgstBytes, err := a.httpGetBytes(ctx, dgstURL, map[string]string{"User-Agent": "mihub-ctl"}, 3)
	if err != nil {
		return fmt.Errorf("下载 %s.dgst 失败: %w", asset, err)
	}
	expectedSHA, err := ParseDgstSHA256(string(dgstBytes))
	if err != nil {
		return fmt.Errorf("%s.dgst 校验失败: %w", asset, err)
	}
	if err := VerifyFileSHA256(zipPath, expectedSHA); err != nil {
		return fmt.Errorf("SHA2-256 校验失败 (%s)，拒绝安装未验证的 Xray 压缩包: %w", asset, err)
	}
	a.logOK("SHA2-256 校验通过: %s", asset)

	if err := ExtractXrayZip(zipPath, a.Cfg.XrayBin, assetDir, !hasBin); err != nil {
		return err
	}
	if !hasBin {
		a.logOK("已安装 %s。", a.Cfg.XrayBin)
	}
	a.logOK("已更新 geodata 资源至 %s。", assetDir)
	return nil
}

// ExtractSingboxTarGz extracts the sing-box binary from tarGzPath atomically.
func ExtractSingboxTarGz(tarGzPath, binDest string) error {
	return releaseutil.ExtractFileFromTarGzAtomic(tarGzPath, "sing-box", binDest, 0o755, 0)
}

// InstallSingbox downloads and installs sing-box if not already present.
func (a *App) InstallSingbox(ctx context.Context, arch string) error {
	if a.hasExecutable("sing-box", a.Cfg.SingboxBin) {
		a.logInfo("sing-box 内核已存在，跳过安装。")
		return nil
	}

	dlURL, err := releaseutil.ResolveLatestSingboxLinuxTarURL(ctx, a.HTTPClient, arch, a.Cfg.GitHubProxy, "mihub-installer")
	if err != nil {
		return err
	}

	tmpDir, err := os.MkdirTemp("", "mihub-sb-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	a.logInfo("正在下载并安装 sing-box (%s)...", arch)
	tarPath := filepath.Join(tmpDir, "sing-box.tar.gz")
	if err := a.httpDownloadFile(ctx, a.Cfg.GitHubURL(dlURL), tarPath, 3); err != nil {
		return fmt.Errorf("下载 sing-box 失败: %w", err)
	}
	if err := ExtractSingboxTarGz(tarPath, a.Cfg.SingboxBin); err != nil {
		return err
	}
	a.logOK("已安装 %s。", a.Cfg.SingboxBin)
	return nil
}

// EnsureCLIWrapper writes the thin `/usr/local/bin/mihub` wrapper script and persists cli.env.
func (a *App) EnsureCLIWrapper() error {
	if !a.IsRoot() {
		return nil
	}
	tmpDir, err := os.MkdirTemp("", "mihub-cli-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	wrapper := fmt.Sprintf("#!/bin/sh\nexec %s ctl \"$@\"\n", a.Cfg.MasterBin)
	tmpFile := filepath.Join(tmpDir, "mihub")
	if err := os.WriteFile(tmpFile, []byte(wrapper), 0o755); err != nil {
		return err
	}
	if err := AtomicInstallFile(tmpFile, a.Cfg.CLIBin, 0o755); err != nil {
		return err
	}
	return a.Cfg.SaveCLIEnv(true)
}

func (a *App) hasExecutable(cmdName, fallbackPath string) bool {
	if _, err := a.Runner.LookPath(cmdName); err == nil {
		return true
	}
	info, err := os.Stat(fallbackPath)
	return err == nil && !info.IsDir()
}

func fileNonEmpty(pathStr string) bool {
	info, err := os.Stat(pathStr)
	return err == nil && !info.IsDir() && info.Size() > 0
}
