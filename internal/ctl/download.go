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
	if body, err := releaseutil.GetBytes(ctx, a.HTTPClient, latestAPI, headers, 1, releaseutil.DefaultMaxGetBytes); err == nil {
		var rel struct {
			TagName string `json:"tag_name"`
		}
		if json.Unmarshal(body, &rel) == nil && strings.TrimSpace(rel.TagName) != "" {
			return strings.TrimSpace(rel.TagName), nil
		}
	}

	if tag := releaseutil.ResolveRedirectTag(ctx, a.HTTPClient, releaseutil.ApplyGitHubProxyPrefix(fmt.Sprintf("https://github.com/%s/releases/latest", a.Cfg.Repo), a.Cfg.GitHubProxy), "mihub-ctl"); tag != "" {
		return tag, nil
	}

	listAPI := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=20", a.Cfg.Repo)
	if body, err := releaseutil.GetBytes(ctx, a.HTTPClient, listAPI, headers, 1, releaseutil.DefaultMaxGetBytes); err == nil {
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

// DownloadAndVerify downloads assetName and checksums.txt, validates SHA-256, and installs atomically to destPath.
func (a *App) DownloadAndVerify(ctx context.Context, tag, assetName, destPath string) error {
	return a.DownloadAndVerifyTo(ctx, tag, assetName, destPath)
}

// DownloadAndVerifyTo downloads assetName and checksums.txt, validates SHA-256, and installs atomically to stagedPath.
func (a *App) DownloadAndVerifyTo(ctx context.Context, tag, assetName, stagedPath string) error {
	tmpDir, err := os.MkdirTemp("", "mihub-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	binURL := releaseutil.ApplyGitHubProxyPrefix(fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", a.Cfg.Repo, tag, assetName), a.Cfg.GitHubProxy)
	checksumURL := releaseutil.ApplyGitHubProxyPrefix(fmt.Sprintf("https://github.com/%s/releases/download/%s/checksums.txt", a.Cfg.Repo, tag), a.Cfg.GitHubProxy)
	dlHeaders := map[string]string{"User-Agent": "mihub-ctl"}

	a.logInfo("正在下载 %s (%s)...", assetName, tag)
	tmpAsset := filepath.Join(tmpDir, assetName)
	if err := releaseutil.DownloadFile(ctx, a.HTTPClient, binURL, tmpAsset, dlHeaders, 3, 0); err != nil {
		return fmt.Errorf("下载 %s 失败 (%s): %w", assetName, binURL, err)
	}

	a.logInfo("正在下载 checksums.txt 并校验 SHA-256...")
	checksumBytes, err := releaseutil.GetBytes(ctx, a.HTTPClient, checksumURL, dlHeaders, 3, releaseutil.DefaultMaxGetBytes)
	if err != nil {
		return fmt.Errorf("下载 checksums.txt 失败 (%s): %w", checksumURL, err)
	}
	expectedHex, err := releaseutil.ParseChecksumsTxt(string(checksumBytes), assetName)
	if err != nil {
		return err
	}
	if err := releaseutil.VerifyFileSHA256(tmpAsset, expectedHex); err != nil {
		return fmt.Errorf("SHA-256 校验失败 (%s)，拒绝安装未验证的二进制文件: %w", assetName, err)
	}
	a.logOK("SHA-256 校验通过: %s", assetName)

	return releaseutil.AtomicInstallFile(tmpAsset, stagedPath, 0o755)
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

	zipURL := releaseutil.ApplyGitHubProxyPrefix("https://github.com/"+releaseutil.RepoXray+"/releases/latest/download/"+asset, a.Cfg.GitHubProxy)
	dgstURL := releaseutil.ApplyGitHubProxyPrefix("https://github.com/"+releaseutil.RepoXray+"/releases/latest/download/"+asset+".dgst", a.Cfg.GitHubProxy)

	a.logInfo("正在下载并安装 xray-core 与 geodata (%s)...", asset)
	zipPath := filepath.Join(tmpDir, asset)
	if err := releaseutil.DownloadFile(ctx, a.HTTPClient, zipURL, zipPath, map[string]string{"User-Agent": "mihub-ctl"}, 3, 0); err != nil {
		return fmt.Errorf("下载 %s 失败: %w", asset, err)
	}

	a.logInfo("正在下载 %s.dgst 并校验 SHA2-256...", asset)
	dgstBytes, err := releaseutil.GetBytes(ctx, a.HTTPClient, dgstURL, map[string]string{"User-Agent": "mihub-ctl"}, 3, releaseutil.DefaultMaxGetBytes)
	if err != nil {
		return fmt.Errorf("下载 %s.dgst 失败: %w", asset, err)
	}
	expectedSHA, err := releaseutil.ParseDgstSHA256(string(dgstBytes))
	if err != nil {
		return fmt.Errorf("%s.dgst 校验失败: %w", asset, err)
	}
	if err := releaseutil.VerifyFileSHA256(zipPath, expectedSHA); err != nil {
		return fmt.Errorf("SHA2-256 校验失败 (%s)，拒绝安装未验证的 Xray 压缩包: %w", asset, err)
	}
	a.logOK("SHA2-256 校验通过: %s", asset)

	if err := releaseutil.ExtractXrayZip(zipPath, a.Cfg.XrayBin, assetDir, !hasBin); err != nil {
		return err
	}
	if !hasBin {
		a.logOK("已安装 %s。", a.Cfg.XrayBin)
	}
	a.logOK("已更新 geodata 资源至 %s。", assetDir)
	return nil
}

// InstallSingbox downloads, verifies SHA-256, and installs sing-box if not already present.
func (a *App) InstallSingbox(ctx context.Context, arch string) error {
	if a.hasExecutable("sing-box", a.Cfg.SingboxBin) {
		a.logInfo("sing-box 内核已存在，跳过安装。")
		return nil
	}

	assetName, dlURL, expectedSHA, err := releaseutil.ResolveLatestSingboxLinuxTar(ctx, a.HTTPClient, arch, a.Cfg.GitHubProxy, "mihub-installer")
	if err != nil {
		return err
	}
	if !releaseutil.IsValidSHA256Hex(expectedSHA) {
		return fmt.Errorf("sing-box Release 元数据缺少 SHA-256 摘要 (%s)，拒绝安装未验证的压缩包", assetName)
	}

	tmpDir, err := os.MkdirTemp("", "mihub-sb-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	a.logInfo("正在下载并安装 sing-box (%s)...", assetName)
	tarPath := filepath.Join(tmpDir, assetName)
	if err := releaseutil.DownloadFile(ctx, a.HTTPClient, releaseutil.ApplyGitHubProxyPrefix(dlURL, a.Cfg.GitHubProxy), tarPath, map[string]string{"User-Agent": "mihub-installer"}, 3, 0); err != nil {
		return fmt.Errorf("下载 sing-box 失败: %w", err)
	}
	if err := releaseutil.VerifyFileSHA256(tarPath, expectedSHA); err != nil {
		return fmt.Errorf("SHA-256 校验失败 (%s)，拒绝安装未验证的 sing-box 压缩包: %w", assetName, err)
	}
	a.logOK("SHA-256 校验通过: %s", assetName)
	if err := releaseutil.ExtractFileFromTarGzAtomic(tarPath, "sing-box", a.Cfg.SingboxBin, 0o755, 0); err != nil {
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
	wrapper := fmt.Sprintf("#!/bin/sh\nexec %s ctl \"$@\"\n", a.Cfg.MasterBin)
	if err := releaseutil.AtomicWriteFile(a.Cfg.CLIBin, []byte(wrapper), 0o755); err != nil {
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
