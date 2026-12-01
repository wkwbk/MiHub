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

	"github.com/wkwbk/MiSub-Go/internal/agent/sysmon"
)

func workerBinaryAssetName(goos, goarch string) (string, error) {
	switch goos {
	case "linux":
		switch goarch {
		case "amd64":
			return "misub-worker-linux-amd64", nil
		case "arm64":
			return "misub-worker-linux-arm64", nil
		}
	case "windows":
		switch goarch {
		case "amd64":
			return "misub-worker-windows-amd64.exe", nil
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

// UpgradeWorker downloads the latest agent-v* release binary matching the host OS/arch,
// strictly verifies its SHA256 against checksums.txt, and atomically replaces the running binary.
func UpgradeWorker(ctx context.Context, repo, proxyPrefix, masterBase, workerToken string, logs *sysmon.RingLog) (string, error) {
	cleanRepo := strings.Trim(strings.TrimSpace(repo), "/")
	if cleanRepo == "" {
		cleanRepo = "wkwbk/MiSub-Go"
	}
	assetName, err := workerBinaryAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	client := &http.Client{Timeout: 90 * time.Second}
	releasesURL := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=20", cleanRepo)
	req, err := newDownloadRequest(ctx, releasesURL, proxyPrefix, masterBase, workerToken)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch releases for %s failed: %w", cleanRepo, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("fetch releases HTTP %d", resp.StatusCode)
	}

	var releases []struct {
		TagName string `json:"tag_name"`
		Draft   bool   `json:"draft"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return "", fmt.Errorf("decode releases JSON failed: %w", err)
	}

	var tagName, binURL, checksumsURL string
	for _, rel := range releases {
		if rel.Draft || !(strings.HasPrefix(rel.TagName, "v") || strings.HasPrefix(rel.TagName, "agent-v")) {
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
			tagName = rel.TagName
			binURL = matchedBin
			checksumsURL = matchedSum
			break
		}
	}
	if tagName == "" || binURL == "" || checksumsURL == "" {
		return "", fmt.Errorf("no agent-v* release containing %s and checksums.txt in %s", assetName, cleanRepo)
	}

	if logs != nil {
		logs.AppendLine(fmt.Sprintf("[worker] downloading %s (%s)...", assetName, tagName))
	}

	sumReq, err := newDownloadRequest(ctx, checksumsURL, proxyPrefix, masterBase, workerToken)
	if err != nil {
		return "", err
	}
	sumResp, err := client.Do(sumReq)
	if err != nil {
		return "", fmt.Errorf("download checksums.txt failed: %w", err)
	}
	sumBytes, sumReadErr := io.ReadAll(sumResp.Body)
	_ = sumResp.Body.Close()
	if sumResp.StatusCode < 200 || sumResp.StatusCode >= 300 || sumReadErr != nil {
		return "", fmt.Errorf("download checksums.txt HTTP %d (%v)", sumResp.StatusCode, sumReadErr)
	}

	expectedHash := parseChecksumForAsset(string(sumBytes), assetName)
	if expectedHash == "" {
		return "", fmt.Errorf("checksum entry for %s missing in checksums.txt", assetName)
	}

	exePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}

	binReq, err := newDownloadRequest(ctx, binURL, proxyPrefix, masterBase, workerToken)
	if err != nil {
		return "", err
	}
	binResp, err := client.Do(binReq)
	if err != nil {
		return "", fmt.Errorf("download %s failed: %w", assetName, err)
	}
	defer binResp.Body.Close()
	if binResp.StatusCode < 200 || binResp.StatusCode >= 300 {
		return "", fmt.Errorf("download %s HTTP %d", assetName, binResp.StatusCode)
	}

	tmpPath := exePath + ".new"
	outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", fmt.Errorf("create staged binary %s failed: %w", tmpPath, err)
	}
	_, copyErr := io.Copy(outFile, binResp.Body)
	closeErr := outFile.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("write staged binary failed: %v / %v", copyErr, closeErr)
	}

	if err := verifyFileSHA256(tmpPath, expectedHash); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	if runtime.GOOS == "windows" {
		oldPath := exePath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exePath, oldPath); err != nil {
			_ = os.Remove(tmpPath)
			return "", fmt.Errorf("rotate running executable failed: %w", err)
		}
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("replace worker executable failed: %w", err)
	}

	if logs != nil {
		logs.AppendLine(fmt.Sprintf("[worker] verified SHA256 and staged %s (%s) at %s", assetName, tagName, exePath))
	}
	return tagName, nil
}
