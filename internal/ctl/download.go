package ctl

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	sha256HexRe       = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	releaseTagVerRe   = regexp.MustCompile(`^v[0-9]`)
	singboxReleaseRe  = regexp.MustCompile(`https://github\.com/SagerNet/sing-box/releases/download/[^"]+linux-(amd64|arm64)\.tar\.gz`)
	singboxExcludeRe  = regexp.MustCompile(`fips|musl|legacy|with-lwip`)
	releaseRedirectRe = regexp.MustCompile(`/releases/tag/([^/?#]+)`)
)

func (a *App) httpGetBytes(ctx context.Context, rawURL string, headers map[string]string, retries int) ([]byte, error) {
	if retries < 1 {
		retries = 1
	}
	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := a.HTTPClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && readErr == nil {
			return body, nil
		}
		if readErr != nil {
			lastErr = readErr
		} else {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
		}
	}
	return nil, lastErr
}

func (a *App) httpDownloadFile(ctx context.Context, rawURL, destPath string, retries int) error {
	if retries < 1 {
		retries = 1
	}
	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "mihub-ctl")
		resp, err := a.HTTPClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			_ = resp.Body.Close()
			return err
		}
		_, copyErr := io.Copy(f, resp.Body)
		closeErr := f.Close()
		_ = resp.Body.Close()
		if copyErr != nil {
			lastErr = copyErr
			continue
		}
		if closeErr != nil {
			lastErr = closeErr
			continue
		}
		return nil
	}
	return lastErr
}

func (a *App) resolveRedirectTag(ctx context.Context, targetURL string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, targetURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "mihub-ctl")
	resp, err := a.HTTPClient.Do(req)
	if err != nil {
		return ""
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		if m := releaseRedirectRe.FindStringSubmatch(resp.Request.URL.Path); len(m) == 2 {
			return m[1]
		}
	}
	return ""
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
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		sum := strings.TrimSpace(fields[0])
		file := strings.TrimPrefix(fields[1], "*")
		if path.Base(file) == assetName && sha256HexRe.MatchString(sum) {
			return strings.ToLower(sum), nil
		}
	}
	return "", fmt.Errorf("checksums.txt 中未找到 %s 的 SHA-256 摘要", assetName)
}

// VerifyFileSHA256 verifies that filePath matches expectedHex.
func VerifyFileSHA256(filePath, expectedHex string) error {
	if !sha256HexRe.MatchString(expectedHex) {
		return fmt.Errorf("无效的 SHA-256 摘要格式: %q", expectedHex)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, expectedHex) {
		return fmt.Errorf("SHA-256 校验失败: got %s, want %s", actual, strings.ToLower(expectedHex))
	}
	return nil
}

// AtomicInstallFile copies srcPath to a staging file next to destPath and renames it atomically.
func AtomicInstallFile(srcPath, destPath string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	tmpDest := destPath + ".new." + strconv.Itoa(os.Getpid())
	out, err := os.OpenFile(tmpDest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpDest)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDest)
		return err
	}
	if err := os.Chmod(tmpDest, perm); err != nil {
		_ = os.Remove(tmpDest)
		return err
	}
	if err := os.Rename(tmpDest, destPath); err != nil {
		_ = os.Remove(tmpDest)
		return err
	}
	return nil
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
	i := strings.TrimPrefix(strings.TrimSpace(installed), "v")
	t := strings.TrimPrefix(strings.TrimSpace(targetTag), "v")
	if i == "" || t == "" || strings.Contains(i, "-dev") {
		return false
	}
	return i == t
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
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "sha2-256") && !strings.Contains(lower, "sha256") {
			continue
		}
		for _, field := range strings.Fields(line) {
			if idx := strings.LastIndexByte(field, '='); idx >= 0 {
				field = field[idx+1:]
			}
			if sha256HexRe.MatchString(field) {
				return strings.ToLower(field), nil
			}
		}
	}
	return "", fmt.Errorf(".dgst 中未找到有效的 SHA2-256 摘要")
}

// ExtractXrayZip extracts xray (optional) and geoip.dat/geosite.dat from zipPath atomically.
func ExtractXrayZip(zipPath, binDest, assetDir string, installBin bool) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()

	tmpDir, err := os.MkdirTemp("", "mihub-xray-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	extracted := make(map[string]string)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := path.Base(f.Name)
		if base != "xray" && base != "geoip.dat" && base != "geosite.dat" {
			continue
		}
		if _, exists := extracted[base]; exists {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		outPath := filepath.Join(tmpDir, base)
		outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(outFile, rc)
		closeErr := outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		extracted[base] = outPath
	}

	if installBin {
		binSrc, ok := extracted["xray"]
		if !ok {
			return fmt.Errorf("压缩包中未找到 xray 二进制文件")
		}
		if err := AtomicInstallFile(binSrc, binDest, 0o755); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return err
	}
	for _, datName := range []string{"geoip.dat", "geosite.dat"} {
		if datSrc, ok := extracted[datName]; ok {
			if err := AtomicInstallFile(datSrc, filepath.Join(assetDir, datName), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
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

	var asset string
	switch arch {
	case "amd64":
		asset = "Xray-linux-64.zip"
	case "arm64":
		asset = "Xray-linux-arm64-v8a.zip"
	default:
		return fmt.Errorf("不支持的 Xray 架构: %s", arch)
	}

	tmpDir, err := os.MkdirTemp("", "mihub-xray-dl-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	zipURL := a.Cfg.GitHubURL("https://github.com/XTLS/Xray-core/releases/latest/download/" + asset)
	dgstURL := a.Cfg.GitHubURL("https://github.com/XTLS/Xray-core/releases/latest/download/" + asset + ".dgst")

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
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()

	tmpDir, err := os.MkdirTemp("", "mihub-sb-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if path.Base(hdr.Name) != "sing-box" {
			continue
		}
		outPath := filepath.Join(tmpDir, "sing-box")
		outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(outFile, tr)
		closeErr := outFile.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		return AtomicInstallFile(outPath, binDest, 0o755)
	}
	return fmt.Errorf("压缩包中未找到 sing-box 二进制文件")
}

// InstallSingbox downloads and installs sing-box if not already present.
func (a *App) InstallSingbox(ctx context.Context, arch string) error {
	if a.hasExecutable("sing-box", a.Cfg.SingboxBin) {
		a.logInfo("sing-box 内核已存在，跳过安装。")
		return nil
	}

	apiURL := "https://api.github.com/repos/SagerNet/sing-box/releases/latest"
	candidates := []string{apiURL}
	if proxied := a.Cfg.GitHubURL(apiURL); proxied != apiURL {
		candidates = append(candidates, proxied)
	}
	headers := map[string]string{
		"Accept":     "application/vnd.github+json",
		"User-Agent": "mihub-installer",
	}

	var dlURL string
	for _, candidate := range candidates {
		body, err := a.httpGetBytes(ctx, candidate, headers, 1)
		if err != nil {
			continue
		}
		matches := singboxReleaseRe.FindAllStringSubmatch(string(body), -1)
		for _, m := range matches {
			if len(m) >= 2 && m[1] == arch && !singboxExcludeRe.MatchString(m[0]) {
				dlURL = m[0]
				break
			}
		}
		if dlURL != "" {
			break
		}
	}

	if dlURL == "" {
		if tag := a.resolveRedirectTag(ctx, a.Cfg.GitHubURL("https://github.com/SagerNet/sing-box/releases/latest")); tag != "" {
			ver := strings.TrimPrefix(tag, "v")
			dlURL = fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/%s/sing-box-%s-linux-%s.tar.gz", tag, ver, arch)
		}
	}
	if dlURL == "" {
		return fmt.Errorf("未能解析 sing-box linux-%s.tar.gz 下载地址", arch)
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
