package provider

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// Engine releases are pinned and verified before extraction. Updating this table
// is a separate, reviewable release change, not a silent runtime upgrade.
const engineVersion = "v0.40.18"

//go:embed OLLAMA_LICENSE
var ollamaLicense []byte

type asset struct {
	name, sha256 string
}

func engineAsset() (asset, error) {
	switch runtime.GOOS + "-" + runtime.GOARCH {
	case "darwin-arm64", "darwin-amd64":
		return asset{"ollama-darwin.tgz", "015261f434d31d7f0781f8ba6b59cc8e1f70ecb562a4e6db44dfdd5e02f7e562"}, nil
	case "linux-amd64":
		return asset{"ollama-linux-amd64.tar.zst", "b82649006cb5b54ed1237fa2d1a26a7f939a4fd03150033759acbff7ff315adf"}, nil
	case "linux-arm64":
		return asset{"ollama-linux-arm64.tar.zst", "63f01dae3b65641866991e75e2aecb7aed8a4041f4c2c3c7d92862c5a47ebed6"}, nil
	default:
		return asset{}, fmt.Errorf("Puddle-managed models are not available on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
}

func EnsureBinary(ctx context.Context, home string, progress func(string)) (string, error) {
	a, err := engineAsset()
	if err != nil {
		return "", err
	}
	base := filepath.Join(home, "engine", engineVersion)
	for _, candidate := range []string{filepath.Join(base, "ollama"), filepath.Join(base, "bin", "ollama")} {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0 {
			if err := os.WriteFile(filepath.Join(base, "OLLAMA_LICENSE"), ollamaLicense, 0644); err != nil {
				return "", err
			}
			return candidate, nil
		}
	}
	parent := filepath.Dir(base)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	minimumFree := uint64(1_000_000_000)
	if runtime.GOOS == "linux" {
		minimumFree = 6_000_000_000
	}
	if available, err := freeBytes(parent); err == nil && available < minimumFree {
		return "", fmt.Errorf("not enough free space for the local model engine: need about %.0f GB in %s", float64(minimumFree)/1e9, parent)
	}
	staging, err := os.MkdirTemp(parent, ".engine-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	archive, err := os.CreateTemp(parent, ".engine-download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	address := "https://github.com/ollama/ollama/releases/download/" + engineVersion + "/" + a.name
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download Puddle's model engine: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download model engine: HTTP %d", resp.StatusCode)
	}
	if progress != nil {
		progress("Downloading local model engine…")
	}
	hash := sha256.New()
	copied, err := io.Copy(io.MultiWriter(archive, hash), &progressReader{reader: resp.Body, total: resp.ContentLength, emit: progress})
	if err != nil {
		return "", err
	}
	if resp.ContentLength >= 0 && copied != resp.ContentLength {
		return "", errors.New("model engine download was incomplete")
	}
	if hex.EncodeToString(hash.Sum(nil)) != a.sha256 {
		return "", errors.New("model engine download checksum did not match")
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if err := extractEngine(archive, a.name, staging); err != nil {
		return "", err
	}
	var binary string
	for _, candidate := range []string{filepath.Join(staging, "ollama"), filepath.Join(staging, "bin", "ollama")} {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0 {
			binary = candidate
			break
		}
	}
	if binary == "" {
		return "", errors.New("model engine archive has no runnable Ollama binary")
	}
	if err := os.WriteFile(filepath.Join(staging, "OLLAMA_LICENSE"), ollamaLicense, 0644); err != nil {
		return "", err
	}
	if err := os.Rename(staging, base); err != nil {
		return "", fmt.Errorf("install model engine: %w", err)
	}
	return filepath.Join(base, strings.TrimPrefix(binary, staging+string(filepath.Separator))), nil
}

type progressReader struct {
	reader io.Reader
	total  int64
	seen   int64
	last   int
	emit   func(string)
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.seen += int64(n)
	if r.emit != nil && r.total > 0 {
		percent := int(r.seen * 100 / r.total)
		if percent != r.last {
			r.last = percent
			r.emit(fmt.Sprintf("Downloading local model engine: %d%%", percent))
		}
	}
	return n, err
}

func extractEngine(src io.Reader, name, root string) error {
	var reader io.Reader = src
	if strings.HasSuffix(name, ".tgz") {
		gz, err := gzip.NewReader(src)
		if err != nil {
			return err
		}
		defer gz.Close()
		reader = gz
	} else if strings.HasSuffix(name, ".tar.zst") {
		z, err := zstd.NewReader(src)
		if err != nil {
			return err
		}
		defer z.Close()
		reader = z
	} else {
		return fmt.Errorf("unsupported model engine archive: %s", name)
	}
	tr := tar.NewReader(reader)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		clean := filepath.Clean(h.Name)
		if clean == "." {
			continue
		}
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("unsafe model engine archive path %q", h.Name)
		}
		target := filepath.Join(root, clean)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, os.FileMode(h.Mode)&0777)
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
		case tar.TypeSymlink:
			link := filepath.Clean(h.Linkname)
			if filepath.IsAbs(link) {
				return fmt.Errorf("unsafe model engine symlink %q", h.Name)
			}
			resolved := filepath.Join(filepath.Dir(target), link)
			if resolved != root && !strings.HasPrefix(resolved, root+string(filepath.Separator)) {
				return fmt.Errorf("unsafe model engine symlink %q", h.Name)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			if err := os.Symlink(h.Linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			link := filepath.Clean(h.Linkname)
			if filepath.IsAbs(link) || link == ".." || strings.HasPrefix(link, ".."+string(filepath.Separator)) {
				return fmt.Errorf("unsafe model engine hard link %q", h.Name)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			if err := os.Link(filepath.Join(root, link), target); err != nil {
				return err
			}
		case tar.TypeXGlobalHeader, tar.TypeXHeader:
			continue
		default:
			// A signed release should not contain device nodes.
			return fmt.Errorf("unsupported model engine archive entry %q (%d)", h.Name, h.Typeflag)
		}
	}
}
