package storage

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/klauspost/compress/zstd"
	"github.com/nicebrowser/fingerprint-browser/internal/core"
)

type exportedManifest struct {
	SchemaVersion int          `json:"schema_version"`
	ExportedAt    time.Time    `json:"exported_at"`
	Profile       core.Profile `json:"profile"`
}

// ExportProfileBundle packs profile metadata and browser_data into a single encrypted tar.zst archive.
func ExportProfileBundle(p *core.Profile, destFile string, c *Cipher) error {
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)

	// Scrub host-specific paths & runtime status before export.
	portable := *p
	portable.StorageDir = ""
	portable.Status = core.StatusStopped
	portable.LastError = ""
	portable.LeaseOwner = ""
	portable.LeaseExpiresAt = nil

	manifestBytes, err := json.MarshalIndent(exportedManifest{
		SchemaVersion: 1,
		ExportedAt:    time.Now().UTC(),
		Profile:       portable,
	}, "", "  ")
	if err != nil {
		_ = tw.Close()
		_ = zw.Close()
		return err
	}

	if err := tw.WriteHeader(&tar.Header{
		Name: "profile.json",
		Mode: 0o600,
		Size: int64(len(manifestBytes)),
	}); err != nil {
		_ = tw.Close()
		_ = zw.Close()
		return err
	}
	if _, err := tw.Write(manifestBytes); err != nil {
		_ = tw.Close()
		_ = zw.Close()
		return err
	}

	browserDataDir := filepath.Join(p.StorageDir, "browser_data")
	if _, statErr := os.Stat(browserDataDir); statErr == nil {
		if err := filepath.Walk(browserDataDir, func(path string, info os.FileInfo, walkErr error) error {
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
			hdr.Name = "browser_data/" + filepath.ToSlash(rel)
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			if info.Mode().IsRegular() {
				f, err := os.Open(path)
				if err != nil {
					return err
				}
				_, copyErr := io.Copy(tw, f)
				_ = f.Close()
				return copyErr
			}
			return nil
		}); err != nil {
			_ = tw.Close()
			_ = zw.Close()
			return err
		}
	}

	if err := tw.Close(); err != nil {
		_ = zw.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}

	payload := buf.Bytes()
	if c != nil {
		payload, err = c.EncryptBytes(payload)
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(destFile), 0o755); err != nil {
		return err
	}
	return os.WriteFile(destFile, payload, 0o600)
}

// ImportProfileBundle decrypts a .nbprofile archive and unpacks it into a fresh local profile directory.
func ImportProfileBundle(bundleBytes []byte, profilesRoot string, c *Cipher) (*core.Profile, error) {
	payload := bundleBytes
	if c != nil {
		if decrypted, err := c.DecryptBytes(bundleBytes); err == nil {
			payload = decrypted
		}
	}

	zr, err := zstd.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("read zstd bundle: %w", err)
	}
	defer zr.Close()

	newID := uuid.NewString()
	storageDir := filepath.Join(profilesRoot, newID)
	browserDataDir := filepath.Join(storageDir, "browser_data")
	if err := os.MkdirAll(browserDataDir, 0o755); err != nil {
		return nil, err
	}

	var manifest *exportedManifest
	tr := tar.NewReader(zr)
	cleanTarget := filepath.Clean(browserDataDir) + string(os.PathSeparator)

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = os.RemoveAll(storageDir)
			return nil, err
		}

		if hdr.Name == "profile.json" {
			raw, err := io.ReadAll(io.LimitReader(tr, 2*1024*1024))
			if err != nil {
				_ = os.RemoveAll(storageDir)
				return nil, err
			}
			var m exportedManifest
			if err := json.Unmarshal(raw, &m); err != nil {
				_ = os.RemoveAll(storageDir)
				return nil, err
			}
			manifest = &m
			continue
		}

		if strings.HasPrefix(hdr.Name, "browser_data/") {
			rel := strings.TrimPrefix(hdr.Name, "browser_data/")
			dest := filepath.Join(browserDataDir, filepath.FromSlash(rel))
			if !strings.HasPrefix(filepath.Clean(dest)+string(os.PathSeparator), cleanTarget) &&
				filepath.Clean(dest) != filepath.Clean(browserDataDir) {
				_ = os.RemoveAll(storageDir)
				return nil, fmt.Errorf("unsafe archive entry: %s", hdr.Name)
			}
			switch hdr.Typeflag {
			case tar.TypeDir:
				if err := os.MkdirAll(dest, 0o755); err != nil {
					return nil, err
				}
			case tar.TypeReg:
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					return nil, err
				}
				f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode))
				if err != nil {
					return nil, err
				}
				_, copyErr := io.Copy(f, tr)
				_ = f.Close()
				if copyErr != nil {
					return nil, copyErr
				}
			}
		}
	}

	if manifest == nil {
		_ = os.RemoveAll(storageDir)
		return nil, fmt.Errorf("bundle missing profile.json manifest")
	}

	p := manifest.Profile
	p.ID = newID
	p.StorageDir = storageDir
	p.Status = core.StatusStopped
	p.LastError = ""
	return &p, nil
}
