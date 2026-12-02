package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

func workerBinaryAssetName(goos, goarch string) (string, error) {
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

func parseChecksumForAsset(checksumsText, assetName string) string {
	for _, line := range strings.Split(checksumsText, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if filepath.Base(name) == assetName && len(hash) == 64 {
			return hash
		}
	}
	return ""
}

func verifyFileSHA256(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if got != want {
		return fmt.Errorf("sha256 mismatch: got %s, want %s", got, want)
	}
	return nil
}

type ghReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type ghReleaseEntry struct {
	TagName    string           `json:"tag_name"`
	Draft      bool             `json:"draft"`
	Prerelease bool             `json:"prerelease"`
	Assets     []ghReleaseAsset `json:"assets"`
}

func selectWorkerRelease(releases []ghReleaseEntry, assetName string) (tagName, binURL, checksumsURL string, ok bool) {
	for _, rel := range releases {
		if rel.Draft || rel.Prerelease || !strings.HasPrefix(rel.TagName, "v") {
			continue
		}
		var matchedBin, matchedSum string
		for _, a := range rel.Assets {
			if a.Name == assetName {
				matchedBin = a.BrowserDownloadURL
			} else if a.Name == "checksums.txt" {
				matchedSum = a.BrowserDownloadURL
			}
		}
		if matchedBin != "" && matchedSum != "" {
			return rel.TagName, matchedBin, matchedSum, true
		}
	}
	return "", "", "", false
}

func normalizeReleaseVer(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

func replaceExecutableFile(tmpPath, exePath, goos string) error {
	if goos == "windows" {
		oldPath := exePath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exePath, oldPath); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("rotate running executable failed: %w", err)
		}
		if err := os.Rename(tmpPath, exePath); err != nil {
			_ = os.Remove(tmpPath)
			if rbErr := os.Rename(oldPath, exePath); rbErr != nil {
				return fmt.Errorf("replace worker executable failed: %w (rollback also failed: %v)", err, rbErr)
			}
			return fmt.Errorf("replace worker executable failed (rolled back): %w", err)
		}
		return nil
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace worker executable failed: %w", err)
	}
	return nil
}

// UpgradeWorker downloads the latest stable v* release binary matching the host OS/arch,
// strictly verifies its SHA256 against checksums.txt, and atomically replaces the running binary.
func UpgradeWorker(ctx context.Context, repo, proxyPrefix, masterBase, workerToken string, logs *sysmon.RingLog) (string, bool, error) {
	cleanRepo := strings.Trim(strings.TrimSpace(repo), "/")
	if cleanRepo == "" {
		cleanRepo = "wkwbk/MiHub"
	}
	assetName, err := workerBinaryAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", false, err
	}

	client := &http.Client{Timeout: 90 * time.Second}
	releasesURL := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=20", cleanRepo)
	req, err := newDownloadRequest(ctx, releasesURL, proxyPrefix, masterBase, workerToken)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("fetch releases for %s failed: %w", cleanRepo, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", false, fmt.Errorf("fetch releases HTTP %d", resp.StatusCode)
	}

	var releases []ghReleaseEntry
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases); err != nil {
		return "", false, fmt.Errorf("decode releases JSON failed: %w", err)
	}

	tagName, binURL, checksumsURL, ok := selectWorkerRelease(releases, assetName)
	if !ok {
		return "", false, fmt.Errorf("no stable v* release containing %s and checksums.txt in %s", assetName, cleanRepo)
	}

	if normalizeReleaseVer(tagName) != "" && normalizeReleaseVer(tagName) == normalizeReleaseVer(workerVersion) {
		if logs != nil {
			logs.AppendLine(fmt.Sprintf("[worker] already running latest version %s", tagName))
		}
		return tagName, false, nil
	}

	if logs != nil {
		logs.AppendLine(fmt.Sprintf("[worker] downloading %s (%s)...", assetName, tagName))
	}

	sumReq, err := newDownloadRequest(ctx, checksumsURL, proxyPrefix, masterBase, workerToken)
	if err != nil {
		return "", false, err
	}
	sumResp, err := client.Do(sumReq)
	if err != nil {
		return "", false, fmt.Errorf("download checksums.txt failed: %w", err)
	}
	sumBytes, sumReadErr := io.ReadAll(io.LimitReader(sumResp.Body, 1<<20))
	_ = sumResp.Body.Close()
	if sumResp.StatusCode < 200 || sumResp.StatusCode >= 300 || sumReadErr != nil {
		return "", false, fmt.Errorf("download checksums.txt HTTP %d (%v)", sumResp.StatusCode, sumReadErr)
	}

	expectedHash := parseChecksumForAsset(string(sumBytes), assetName)
	if expectedHash == "" {
		return "", false, fmt.Errorf("checksum entry for %s missing in checksums.txt", assetName)
	}

	exePath, err := os.Executable()
	if err != nil {
		return "", false, fmt.Errorf("resolve executable path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}

	binReq, err := newDownloadRequest(ctx, binURL, proxyPrefix, masterBase, workerToken)
	if err != nil {
		return "", false, err
	}
	binResp, err := client.Do(binReq)
	if err != nil {
		return "", false, fmt.Errorf("download %s failed: %w", assetName, err)
	}
	defer binResp.Body.Close()
	if binResp.StatusCode < 200 || binResp.StatusCode >= 300 {
		return "", false, fmt.Errorf("download %s HTTP %d", assetName, binResp.StatusCode)
	}

	tmpPath := exePath + ".new"
	outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", false, fmt.Errorf("create staged binary %s failed: %w", tmpPath, err)
	}
	_, copyErr := io.Copy(outFile, io.LimitReader(binResp.Body, 256<<20))
	closeErr := outFile.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", false, fmt.Errorf("write staged binary failed: %v / %v", copyErr, closeErr)
	}

	if err := verifyFileSHA256(tmpPath, expectedHash); err != nil {
		_ = os.Remove(tmpPath)
		return "", false, err
	}

	if err := replaceExecutableFile(tmpPath, exePath, runtime.GOOS); err != nil {
		return "", false, err
	}

	if logs != nil {
		logs.AppendLine(fmt.Sprintf("[worker] verified SHA256 and staged %s (%s) at %s", assetName, tagName, exePath))
	}
	return tagName, true, nil
}
