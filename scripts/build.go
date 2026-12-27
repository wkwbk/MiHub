package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const defaultPlaceholderHTML = `<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>MiHub</title>
  </head>
  <body>
    <div id="app">MiHub WebUI Placeholder (run cd web &amp;&amp; pnpm build before building production binary)</div>
  </body>
</html>
`

type buildOptions struct {
	target             string
	goos               string
	goarch             string
	outDir             string
	version            string
	skipFrontend       bool
	restorePlaceholder bool
	singboxBin         string
	bundleSingbox      bool
	singboxVersion     string
	githubProxy        string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "[build] ERROR: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	rootDir, err := findRepoRoot()
	if err != nil {
		return err
	}

	opts := buildOptions{}
	flag.StringVar(&opts.target, "target", "all", "build target: master, worker, desktop, or all (master + worker)")
	flag.StringVar(&opts.goos, "os", "", "target GOOS (defaults to host OS)")
	flag.StringVar(&opts.goarch, "arch", "", "target GOARCH (defaults to host arch)")
	flag.StringVar(&opts.outDir, "out-dir", "bin", "output directory relative to repo root or absolute")
	flag.StringVar(&opts.version, "version", "", "version string embedded via ldflags and VITE_APP_VERSION (defaults to Git tag)")
	flag.BoolVar(&opts.skipFrontend, "skip-frontend", false, "skip running pnpm build in web/ when building master or desktop")
	flag.BoolVar(&opts.restorePlaceholder, "restore-placeholder", true, "restore placeholder web/dist/index.html after building master or desktop")
	flag.StringVar(&opts.singboxBin, "singbox-bin", "", "optional path to sing-box binary to copy into <out-dir>/bin/ when building desktop")
	flag.BoolVar(&opts.bundleSingbox, "bundle-singbox", false, "download and bundle official sing-box binary into <out-dir>/bin/ when building desktop")
	flag.StringVar(&opts.singboxVersion, "singbox-version", "1.14.7", "sing-box version to download when -bundle-singbox is set")
	flag.StringVar(&opts.githubProxy, "github-proxy", "", "optional GitHub proxy URL prefix for -bundle-singbox")
	flag.Parse()

	opts.target = strings.ToLower(strings.TrimSpace(opts.target))
	if opts.target != "master" && opts.target != "worker" && opts.target != "desktop" && opts.target != "all" {
		return fmt.Errorf("invalid -target=%q (expected master, worker, desktop, or all)", opts.target)
	}
	opts.goos = strings.TrimSpace(opts.goos)
	opts.goarch = strings.TrimSpace(opts.goarch)
	opts.outDir = strings.TrimSpace(opts.outDir)
	if opts.outDir == "" {
		opts.outDir = "bin"
	}
	if strings.TrimSpace(opts.version) == "" {
		opts.version = resolveGitVersion(rootDir)
	}

	outDir := opts.outDir
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(rootDir, outDir)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create output dir %s: %w", outDir, err)
	}

	needsMaster := opts.target == "master" || opts.target == "all"
	needsWorker := opts.target == "worker" || opts.target == "all"
	needsDesktop := opts.target == "desktop"
	needsFrontend := needsMaster || needsDesktop

	webDir := filepath.Join(rootDir, "web")
	distDir := filepath.Join(webDir, "dist")
	indexPath := filepath.Join(distDir, "index.html")

	if needsFrontend {
		placeholderBytes := readPlaceholderOrDefault(indexPath)
		if !opts.skipFrontend {
			fmt.Println("[build] Building Vue frontend in web/ ...")
			if err := runCmd(webDir, []string{"VITE_APP_VERSION=" + opts.version}, "pnpm", "build"); err != nil {
				return fmt.Errorf("pnpm build: %w", err)
			}
			if opts.restorePlaceholder {
				defer func() {
					if restoreErr := restorePlaceholderDist(distDir, placeholderBytes); restoreErr != nil {
						fmt.Fprintf(os.Stderr, "[build] WARN: restore placeholder failed: %v\n", restoreErr)
					} else {
						fmt.Println("[build] Restored placeholder web/dist/index.html.")
					}
				}()
			}
		}
		if _, err := os.Stat(indexPath); err != nil {
			return fmt.Errorf("missing %s (run pnpm build in web/ or restore placeholder)", indexPath)
		}
	}

	if needsMaster {
		if err := buildBinary(rootDir, outDir, "./cmd/master", "mihub-master", "main.masterVersion", opts); err != nil {
			return err
		}
	}
	if needsWorker {
		if err := buildBinary(rootDir, outDir, "./cmd/worker", "mihub-worker", "main.workerVersion", opts); err != nil {
			return err
		}
	}
	if needsDesktop {
		if err := buildBinary(rootDir, outDir, "./cmd/desktop", "mihub-desktop", "main.desktopVersion", opts); err != nil {
			return err
		}
		if err := prepareDesktopSingbox(outDir, opts); err != nil {
			return err
		}
	}

	return nil
}

func findRepoRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found from %s", cwd)
		}
		dir = parent
	}
}

func resolveGitVersion(rootDir string) string {
	for _, args := range [][]string{
		{"describe", "--tags", "--exact-match"},
		{"describe", "--tags", "--always"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = rootDir
		if out, err := cmd.Output(); err == nil {
			if v := strings.TrimPrefix(strings.TrimSpace(string(out)), "v"); v != "" {
				return v
			}
		}
	}
	return "0.0.0-dev"
}

func readPlaceholderOrDefault(indexPath string) []byte {
	data, err := os.ReadFile(indexPath)
	if err == nil && strings.Contains(string(data), "MiHub WebUI Placeholder") {
		return data
	}
	return []byte(defaultPlaceholderHTML)
}

func restorePlaceholderDist(distDir string, placeholder []byte) error {
	if err := os.RemoveAll(distDir); err != nil {
		return err
	}
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(distDir, ".gitkeep"), []byte("\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(distDir, "index.html"), placeholder, 0o644)
}

func resolveBinaryName(baseName, targetOS, targetArch string) string {
	explicitPlatform := targetOS != "" || targetArch != ""
	effectiveOS := targetOS
	if effectiveOS == "" {
		effectiveOS = runtime.GOOS
	}
	effectiveArch := targetArch
	if effectiveArch == "" {
		effectiveArch = runtime.GOARCH
	}
	ext := ""
	if effectiveOS == "windows" {
		ext = ".exe"
	}
	if !explicitPlatform {
		return baseName + ext
	}
	return fmt.Sprintf("%s-%s-%s%s", baseName, effectiveOS, effectiveArch, ext)
}

func buildBinary(rootDir, outDir, pkgPath, baseName, versionSym string, opts buildOptions) error {
	binName := resolveBinaryName(baseName, opts.goos, opts.goarch)
	outPath := filepath.Join(outDir, binName)
	ldflags := fmt.Sprintf("-s -w -X %s=%s", versionSym, opts.version)
	effectiveOS := opts.goos
	if effectiveOS == "" {
		effectiveOS = runtime.GOOS
	}
	if pkgPath == "./cmd/desktop" && effectiveOS == "windows" {
		ldflags += " -H=windowsgui"
	}

	env := []string{"CGO_ENABLED=0"}
	if opts.goos != "" {
		env = append(env, "GOOS="+opts.goos)
	}
	if opts.goarch != "" {
		env = append(env, "GOARCH="+opts.goarch)
	}

	relOut, relErr := filepath.Rel(rootDir, outPath)
	if relErr != nil {
		relOut = outPath
	}
	fmt.Printf("[build] Building %s -> %s\n", pkgPath, filepath.ToSlash(relOut))

	if err := runCmd(rootDir, env, "go", "build", "-trimpath", "-ldflags="+ldflags, "-o", outPath, pkgPath); err != nil {
		return fmt.Errorf("go build %s: %w", pkgPath, err)
	}

	info, err := os.Stat(outPath)
	if err != nil {
		return fmt.Errorf("stat %s: %w", outPath, err)
	}
	fmt.Printf("[build] Built %s: %d bytes (%.2f MiB)\n", binName, info.Size(), float64(info.Size())/(1024*1024))
	return nil
}

func runCmd(dir string, extraEnv []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	return cmd.Run()
}

func prepareDesktopSingbox(outDir string, opts buildOptions) error {
	srcBin := strings.TrimSpace(opts.singboxBin)
	if srcBin == "" && !opts.bundleSingbox {
		return nil
	}

	effectiveOS := opts.goos
	if effectiveOS == "" {
		effectiveOS = runtime.GOOS
	}
	effectiveArch := opts.goarch
	if effectiveArch == "" {
		effectiveArch = runtime.GOARCH
	}

	binName := "sing-box"
	if effectiveOS == "windows" {
		binName = "sing-box.exe"
	}
	dstPath := filepath.Join(outDir, "bin", binName)
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("create desktop bin dir: %w", err)
	}

	if srcBin != "" {
		if err := copyExecutableFile(srcBin, dstPath); err != nil {
			return fmt.Errorf("copy sing-box binary %s: %w", srcBin, err)
		}
		fmt.Printf("[build] Bundled sing-box from %s -> %s\n", srcBin, dstPath)
		return nil
	}

	return downloadOfficialSingbox(effectiveOS, effectiveArch, opts.singboxVersion, opts.githubProxy, binName, dstPath)
}

func copyExecutableFile(srcPath, dstPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func downloadOfficialSingbox(targetOS, targetArch, version, ghProxy, wantBin, dstPath string) error {
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if ver == "" {
		ver = "1.14.7"
	}
	ext := "tar.gz"
	isZip := false
	if targetOS == "windows" {
		ext = "zip"
		isZip = true
	}
	assetName := fmt.Sprintf("sing-box-%s-%s-%s.%s", ver, targetOS, targetArch, ext)
	rawURL := fmt.Sprintf("https://github.com/SagerNet/sing-box/releases/download/v%s/%s", ver, assetName)
	if prefix := strings.TrimSpace(ghProxy); prefix != "" {
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		rawURL = prefix + rawURL
	}

	fmt.Printf("[build] Downloading %s ...\n", rawURL)
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Get(rawURL)
	if err != nil {
		return fmt.Errorf("download sing-box: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download sing-box HTTP %d from %s", resp.StatusCode, rawURL)
	}

	tmpArchive, err := os.CreateTemp("", "mihub-singbox-*")
	if err != nil {
		return err
	}
	tmpPath := tmpArchive.Name()
	defer os.Remove(tmpPath)

	size, err := io.Copy(tmpArchive, io.LimitReader(resp.Body, 256<<20))
	if closeErr := tmpArchive.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("save sing-box archive: %w", err)
	}

	if isZip {
		if err := extractZipBin(tmpPath, size, wantBin, dstPath); err != nil {
			return err
		}
	} else {
		if err := extractTarGzBin(tmpPath, wantBin, dstPath); err != nil {
			return err
		}
	}
	fmt.Printf("[build] Bundled sing-box v%s -> %s\n", ver, dstPath)
	return nil
}

func extractZipBin(archivePath string, size int64, wantBin, dstPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip (%d bytes): %w", size, err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Base(f.Name), wantBin) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 256<<20))
		_ = rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return fmt.Errorf("%s not found in zip archive", wantBin)
}

func extractTarGzBin(archivePath, wantBin, dstPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg || !strings.EqualFold(filepath.Base(hdr.Name), wantBin) {
			continue
		}
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(tr, 256<<20))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return fmt.Errorf("%s not found in tar.gz archive", wantBin)
}
