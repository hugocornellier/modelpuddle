package challenge

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func safeArchivePath(name string) (string, error) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return "", errors.New("unsafe archive path")
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", errors.New("unsafe archive path")
		}
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("unsafe archive path")
	}
	return clean, nil
}

func safeBundleRoot(rel string) bool {
	if rel == "challenge.yaml" || rel == "description.md" || rel == "repo" || rel == "tests" || rel == "scripts" {
		return true
	}
	if strings.HasPrefix(rel, "repo/") {
		return rel != "repo/node_modules" && !strings.HasPrefix(rel, "repo/node_modules/")
	}
	if strings.HasPrefix(rel, "tests/public/") || strings.HasPrefix(rel, "scripts/") || rel == "tests/public" {
		return true
	}
	for _, kind := range challengeKinds {
		for _, dir := range kind.BundleDirs {
			if rel == dir || strings.HasPrefix(rel, dir+"/") {
				return true
			}
		}
	}
	return false
}

func checkParents(root, rel string) error {
	parts := strings.Split(rel, "/")
	current := root
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			if err := os.Mkdir(current, 0755); err != nil {
				return err
			}
			continue
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsafe archive parent")
		}
	}
	return nil
}

func safeLink(rel, target string) bool {
	if target == "" || strings.HasPrefix(target, "/") || strings.Contains(target, "\\") {
		return false
	}
	resolved := path.Clean(path.Join(path.Dir(rel), target))
	return resolved != ".." && !strings.HasPrefix(resolved, "../") && !strings.HasPrefix(resolved, "/")
}

// extractArchive accepts only regular files and directories in challenge bundles.
// Node archives may also contain relative symlinks confined to the runtime tree.
func extractArchive(archivePath, destination string, maxBytes int64, stripRoot string, nodeLinks bool) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("invalid archive: %w", err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	var total int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("invalid archive: %w", err)
		}
		if hdr.Name == "." || hdr.Name == "./" {
			if hdr.Typeflag == tar.TypeDir {
				continue
			}
			return errors.New("unsafe archive root")
		}
		rel, err := safeArchivePath(hdr.Name)
		if err != nil {
			return err
		}
		if stripRoot != "" {
			if rel == stripRoot {
				if hdr.Typeflag != tar.TypeDir {
					return errors.New("unsafe archive root")
				}
				continue
			}
			if !strings.HasPrefix(rel, stripRoot+"/") {
				return errors.New("unsafe archive root")
			}
			rel = strings.TrimPrefix(rel, stripRoot+"/")
		} else if !safeBundleRoot(rel) {
			return errors.New("unsafe challenge archive entry")
		}
		if err := checkParents(destination, rel); err != nil {
			return err
		}
		dst := filepath.Join(destination, filepath.FromSlash(rel))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if info, err := os.Lstat(dst); err == nil {
				if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					return errors.New("unsafe archive directory")
				}
			} else if !os.IsNotExist(err) {
				return err
			} else if err := os.Mkdir(dst, 0755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > maxBytes-total {
				return errors.New("archive exceeds extraction size limit")
			}
			total += hdr.Size
			mode := os.FileMode(hdr.Mode) & 0777
			mode &^= 06000
			out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.CopyN(out, tr, hdr.Size)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			if !nodeLinks || !safeLink(rel, hdr.Linkname) {
				return errors.New("unsafe archive symlink")
			}
			if err := os.Symlink(hdr.Linkname, dst); err != nil {
				return err
			}
		default:
			return errors.New("unsafe archive entry type")
		}
	}
}
