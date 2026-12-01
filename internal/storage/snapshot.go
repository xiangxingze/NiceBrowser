package storage

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
)

var excludedSnapshotPrefixes = []string{
	"cache2",
	"startupCache",
	"shader-cache",
	"thumbnails",
	".lock",
}

func shouldExcludeFromSnapshot(relPath string) bool {
	norm := filepath.ToSlash(relPath)
	for _, prefix := range excludedSnapshotPrefixes {
		if norm == prefix || strings.HasPrefix(norm, prefix+"/") {
			return true
		}
	}
	return false
}

// PackEncryptedSnapshot compresses browserDataDir with tar+zstd (excluding caches),
// optionally encrypts with AES-256-GCM, writes to destFile, and returns size & SHA-256.
func PackEncryptedSnapshot(browserDataDir, destFile string, c *Cipher) (int64, string, error) {
	var compressed bytes.Buffer
	zw, err := zstd.NewWriter(&compressed)
	if err != nil {
		return 0, "", err
	}
	tw := tar.NewWriter(zw)

	err = filepath.Walk(browserDataDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(browserDataDir, path)
		if err != nil {
			return err
		}
		if rel == "." || shouldExcludeFromSnapshot(rel) {
			if info.IsDir() && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}

		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(tw, f)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
		return nil
	})
	if err != nil {
		_ = tw.Close()
		_ = zw.Close()
		return 0, "", err
	}
	if err := tw.Close(); err != nil {
		_ = zw.Close()
		return 0, "", err
	}
	if err := zw.Close(); err != nil {
		return 0, "", err
	}

	payload := compressed.Bytes()
	if c != nil {
		payload, err = c.EncryptBytes(payload)
		if err != nil {
			return 0, "", err
		}
	}

	if err := os.MkdirAll(filepath.Dir(destFile), 0o755); err != nil {
		return 0, "", err
	}
	if err := os.WriteFile(destFile, payload, 0o600); err != nil {
		return 0, "", err
	}

	sum := sha256.Sum256(payload)
	return int64(len(payload)), hex.EncodeToString(sum[:]), nil
}

// RestoreEncryptedSnapshot decrypts and unpacks a snapshot archive into targetDir.
func RestoreEncryptedSnapshot(snapshotFile, targetDir string, c *Cipher) error {
	payload, err := os.ReadFile(snapshotFile)
	if err != nil {
		return err
	}
	if c != nil {
		payload, err = c.DecryptBytes(payload)
		if err != nil {
			return fmt.Errorf("decrypt snapshot: %w", err)
		}
	}

	zr, err := zstd.NewReader(bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer zr.Close()

	if err := os.RemoveAll(targetDir); err != nil {
		return err
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}

	tr := tar.NewReader(zr)
	cleanTarget := filepath.Clean(targetDir) + string(os.PathSeparator)

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		destPath := filepath.Join(targetDir, filepath.FromSlash(hdr.Name))
		if !strings.HasPrefix(filepath.Clean(destPath)+string(os.PathSeparator), cleanTarget) &&
			filepath.Clean(destPath) != filepath.Clean(targetDir) {
			return fmt.Errorf("unsafe tar entry path: %s", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destPath, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode))
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, tr)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
	return nil
}
