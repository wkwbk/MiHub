package releaseutil

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// DefaultMaxExtractFileBytes caps single extracted file sizes to mitigate zip/tar decompression bombs.
const DefaultMaxExtractFileBytes int64 = 256 << 20

func copyWithLimit(dst io.Writer, src io.Reader, maxBytes int64) (int64, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxExtractFileBytes
	}
	n, err := io.Copy(dst, io.LimitReader(src, maxBytes+1))
	if err != nil {
		return n, err
	}
	if n > maxBytes {
		return n, fmt.Errorf("file exceeds max allowed size (%d bytes)", maxBytes)
	}
	return n, nil
}

func archiveBaseName(entryName string) string {
	norm := strings.ReplaceAll(entryName, `\`, "/")
	return path.Base(norm)
}

func writeStreamToFile(dstPath string, src io.Reader, perm os.FileMode, maxFileBytes int64) error {
	outFile, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, copyErr := copyWithLimit(outFile, src, maxFileBytes)
	closeErr := outFile.Close()
	if copyErr != nil {
		_ = os.Remove(dstPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dstPath)
		return closeErr
	}
	return nil
}

// ExtractFileFromZip extracts the entry whose base filename matches wantBaseName (case-insensitively) to dstPath.
func ExtractFileFromZip(zipPath, wantBaseName, dstPath string, perm os.FileMode, maxFileBytes int64) error {
	return ExtractMatchingFileFromZip(zipPath, dstPath, perm, maxFileBytes, func(baseName string) bool {
		return strings.EqualFold(baseName, wantBaseName)
	})
}

// ExtractMatchingFileFromZip extracts the first regular zip entry whose base filename satisfies match to dstPath.
func ExtractMatchingFileFromZip(zipPath, dstPath string, perm os.FileMode, maxFileBytes int64, match func(baseName string) bool) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()

	for _, f := range zr.File {
		if !f.Mode().IsRegular() || !match(archiveBaseName(f.Name)) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		writeErr := writeStreamToFile(dstPath, rc, perm, maxFileBytes)
		_ = rc.Close()
		return writeErr
	}
	return fmt.Errorf("matching entry not found in zip archive")
}

// ExtractSingleGzipFile decompresses a single-file .gz archive directly to dstPath.
func ExtractSingleGzipFile(gzPath, dstPath string, perm os.FileMode, maxFileBytes int64) error {
	f, err := os.Open(gzPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip failed: %w", err)
	}
	defer func() { _ = gzr.Close() }()

	return writeStreamToFile(dstPath, gzr, perm, maxFileBytes)
}

// ExtractFilesFromZipToDir extracts requested base filenames (case-insensitively) into destDir and returns their paths keyed by canonical wantBaseNames entries.
func ExtractFilesFromZipToDir(zipPath, destDir string, wantBaseNames []string, maxFileBytes int64) (map[string]string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = zr.Close() }()

	wantMap := make(map[string]string, len(wantBaseNames))
	for _, name := range wantBaseNames {
		cleanName := archiveBaseName(strings.TrimSpace(name))
		if cleanName != "" && cleanName != "." && cleanName != ".." {
			wantMap[strings.ToLower(cleanName)] = cleanName
		}
	}

	extracted := make(map[string]string, len(wantMap))
	for _, f := range zr.File {
		if !f.Mode().IsRegular() {
			continue
		}
		base := archiveBaseName(f.Name)
		canonical, ok := wantMap[strings.ToLower(base)]
		if !ok {
			continue
		}
		if _, exists := extracted[canonical]; exists {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		outPath := filepath.Join(destDir, canonical)
		writeErr := writeStreamToFile(outPath, rc, 0o600, maxFileBytes)
		_ = rc.Close()
		if writeErr != nil {
			return nil, writeErr
		}
		extracted[canonical] = outPath
	}
	return extracted, nil
}

// ExtractXrayZip extracts xray (optional) and geoip.dat/geosite.dat from zipPath atomically.
func ExtractXrayZip(zipPath, binDest, assetDir string, installBin bool) error {
	tmpDir, err := os.MkdirTemp("", "mihub-xray-ext-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	extracted, err := ExtractFilesFromZipToDir(zipPath, tmpDir, []string{"xray", "geoip.dat", "geosite.dat"}, 0)
	if err != nil {
		return err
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

// ExtractFileFromTarGz extracts the regular file entry whose base filename matches wantBaseName (case-insensitively) to dstPath.
func ExtractFileFromTarGz(tarGzPath, wantBaseName, dstPath string, perm os.FileMode, maxFileBytes int64) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip failed: %w", err)
	}
	defer func() { _ = gzr.Close() }()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry failed: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		if !strings.EqualFold(archiveBaseName(hdr.Name), wantBaseName) {
			continue
		}
		return writeStreamToFile(dstPath, tr, perm, maxFileBytes)
	}
	return fmt.Errorf("%s not found in tar.gz archive", wantBaseName)
}

// ExtractFileFromTarGzAtomic extracts wantBaseName from tarGzPath into a temp directory and atomically installs it to dstPath.
func ExtractFileFromTarGzAtomic(tarGzPath, wantBaseName, dstPath string, perm os.FileMode, maxFileBytes int64) error {
	tmpDir, err := os.MkdirTemp("", "mihub-tgz-ext-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpOut := filepath.Join(tmpDir, path.Base(strings.ReplaceAll(wantBaseName, `\`, "/")))
	if err := ExtractFileFromTarGz(tarGzPath, wantBaseName, tmpOut, 0o600, maxFileBytes); err != nil {
		return err
	}
	return AtomicInstallFile(tmpOut, dstPath, perm)
}
