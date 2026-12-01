package kernel

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nicebrowser/fingerprint-browser/internal/core"
)

const defaultCamoufoxReleaseAPI = "https://api.github.com/repos/daijro/camoufox/releases/latest"

// InstallRequest configures online or offline Camoufox installation.
type InstallRequest struct {
	ArchivePath string `json:"archive_path,omitempty"` // Local .zip or .tar.gz for offline/air-gapped installation
	DownloadURL string `json:"download_url,omitempty"` // Optional override URL
	Version     string `json:"version,omitempty"`      // Optional explicit version label
}

// InstallCamoufox installs the Camoufox binary into binDir from a local archive or GitHub release.
func InstallCamoufox(ctx context.Context, binDir string, req InstallRequest, progressFn func(stage string, pct int)) (core.KernelStatus, error) {
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return core.KernelStatus{}, err
	}

	emit := func(stage string, pct int) {
		if progressFn != nil {
			progressFn(stage, pct)
		}
	}

	archivePath := strings.TrimSpace(req.ArchivePath)
	version := strings.TrimSpace(req.Version)
	cleanupTmp := false

	if archivePath == "" {
		emit("resolving_release", 10)
		dlURL, tag, err := resolveDownloadURL(ctx, req.DownloadURL)
		if err != nil {
			return core.KernelStatus{}, err
		}
		if version == "" {
			version = tag
		}

		tmpExt := ".zip"
		if strings.HasSuffix(strings.ToLower(dlURL), ".tar.gz") || strings.HasSuffix(strings.ToLower(dlURL), ".tgz") {
			tmpExt = ".tar.gz"
		}
		tmpFile, err := os.CreateTemp("", "camoufox-dl-*"+tmpExt)
		if err != nil {
			return core.KernelStatus{}, err
		}
		archivePath = tmpFile.Name()
		_ = tmpFile.Close()
		cleanupTmp = true

		emit("downloading", 25)
		if err := downloadFile(ctx, dlURL, archivePath); err != nil {
			_ = os.Remove(archivePath)
			return core.KernelStatus{}, fmt.Errorf("download camoufox: %w", err)
		}
	}

	if cleanupTmp {
		defer os.Remove(archivePath)
	}

	emit("extracting", 70)
	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		if err := extractZip(archivePath, binDir); err != nil {
			return core.KernelStatus{}, err
		}
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		if err := extractTarGz(archivePath, binDir); err != nil {
			return core.KernelStatus{}, err
		}
	default:
		return core.KernelStatus{}, fmt.Errorf("unsupported archive format: %s (expected .zip or .tar.gz)", archivePath)
	}

	if version == "" {
		version = "local-import-" + time.Now().UTC().Format("20060102")
	}
	_ = os.WriteFile(filepath.Join(binDir, "version.txt"), []byte(version+"\n"), 0o644)

	emit("verifying", 95)
	drv := NewCamoufoxDriver(binDir)
	st := drv.Status()
	if !st.Installed {
		return st, fmt.Errorf("archive extracted to %s, but expected binary %s was not found", binDir, st.ExecPath)
	}
	emit("completed", 100)
	return st, nil
}

func resolveDownloadURL(ctx context.Context, overrideURL string) (string, string, error) {
	if strings.TrimSpace(overrideURL) != "" {
		return strings.TrimSpace(overrideURL), "custom", nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, defaultCamoufoxReleaseAPI, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "NiceBrowser/2.0")

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("release lookup returned status %s", resp.Status)
	}

	var release struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return "", "", err
	}

	osToken, archToken := platformMatchTokens()
	for _, a := range release.Assets {
		name := strings.ToLower(a.Name)
		if strings.Contains(name, osToken) && strings.Contains(name, archToken) &&
			(strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tar.gz")) {
			return a.BrowserDownloadURL, release.TagName, nil
		}
	}
	return "", "", fmt.Errorf("no matching camoufox asset for %s/%s in release %s", runtime.GOOS, runtime.GOARCH, release.TagName)
}

func platformMatchTokens() (string, string) {
	osToken := "lin"
	switch runtime.GOOS {
	case "windows":
		osToken = "win"
	case "darwin":
		osToken = "mac"
	}
	archToken := "x86_64"
	if runtime.GOARCH == "arm64" {
		archToken = "arm64"
	}
	return osToken, archToken
}

func downloadFile(ctx context.Context, url, destPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "NiceBrowser/2.0")

	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned status %s", resp.Status)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, resp.Body)
	return err
}

func extractZip(srcZip, destDir string) error {
	r, err := zip.OpenReader(srcZip)
	if err != nil {
		return err
	}
	defer r.Close()

	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for _, f := range r.File {
		target := filepath.Join(destDir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDest) &&
			filepath.Clean(target) != filepath.Clean(destDir) {
			return fmt.Errorf("unsafe zip entry path: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, f.Mode())
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		_ = rc.Close()
		_ = out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func extractTarGz(srcArchive, destDir string) error {
	f, err := os.Open(srcArchive)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	cleanDest := filepath.Clean(destDir) + string(os.PathSeparator)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target := filepath.Join(destDir, filepath.FromSlash(hdr.Name))
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDest) &&
			filepath.Clean(target) != filepath.Clean(destDir) {
			return fmt.Errorf("unsafe tar entry path: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode))
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			_ = out.Close()
			if copyErr != nil {
				return copyErr
			}
		}
	}
	return nil
}
