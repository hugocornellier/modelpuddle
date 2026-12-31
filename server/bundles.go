package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// safeBundlePath accepts slash-separated, relative challenge paths only.
func safeBundlePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00\r\n") || path.Clean(p) != p {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

type bundleEntry struct {
	name   string
	source string // the file in the challenge folder, when it has another name there
	dir    bool
}

// A challenge with code under its own license has a LICENSE and, usually, a NOTICE.md at the
// top of its folder. The license has to travel with the code, so both go into the bundle. They
// go under scripts/ because every CLI released so far refuses a top level entry it does not
// know, and accepts any file under scripts/. The model does not see them: only repo/ is copied
// into its workspace. A challenge without these files gets the same bundle as before.
var bundleLicenseFiles = []struct{ source, name string }{
	{"LICENSE", "scripts/LICENSE"},
	{"NOTICE.md", "scripts/NOTICE.md"},
}

func buildChallengeBundle(root string, meta challengeMeta) ([]byte, string, error) {
	for _, dir := range []string{root, filepath.Join(root, "tests")} {
		info, err := os.Lstat(dir)
		if err != nil {
			return nil, "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("bundle requires real directory: %s", dir)
		}
	}
	var entries []bundleEntry
	addFile := func(name string) error {
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("bundle requires regular file: %s", name)
		}
		entries = append(entries, bundleEntry{name: name})
		return nil
	}
	for _, name := range []string{"challenge.yaml", "description.md", "scripts/run-tests.sh"} {
		if err := addFile(name); err != nil {
			return nil, "", err
		}
	}
	for _, f := range bundleLicenseFiles {
		info, err := os.Lstat(filepath.Join(root, f.source))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		if !info.Mode().IsRegular() {
			return nil, "", fmt.Errorf("bundle requires regular file: %s", f.source)
		}
		entries = append(entries, bundleEntry{name: f.name, source: f.source})
	}
	kind, err := lookupChallengeKind(meta.Kind)
	if err != nil {
		return nil, "", err
	}
	tops := append([]string{"repo", "tests/public"}, kind.BundleDirs...)
	for _, top := range tops {
		full := filepath.Join(root, filepath.FromSlash(top))
		info, err := os.Lstat(full)
		if err != nil {
			return nil, "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("bundle requires directory: %s", top)
		}
		if err := filepath.WalkDir(full, func(file string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			if top == "repo" && d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "dist") {
				return filepath.SkipDir
			}
			if d.IsDir() {
				entries = append(entries, bundleEntry{name: name + "/", dir: true})
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("nonregular bundle entry: %s", name)
			}
			entries = append(entries, bundleEntry{name: name})
			return nil
		}); err != nil {
			return nil, "", err
		}
	}
	// Other scripts stay out of the archive, but unsafe entries in this tree
	// still make the source invalid rather than being silently ignored.
	scripts := filepath.Join(root, "scripts")
	info, err := os.Lstat(scripts)
	if err != nil {
		return nil, "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("bundle requires real scripts directory")
	}
	if err := filepath.WalkDir(scripts, func(file string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
			if part == "secret" {
				return fmt.Errorf("secret path in scripts: %s", rel)
			}
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("nonregular script entry: %s", rel)
		}
		return nil
	}); err != nil {
		return nil, "", err
	}
	entries = append(entries, bundleEntry{name: "scripts/", dir: true}, bundleEntry{name: "tests/", dir: true})
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.name, "/")
		for _, part := range strings.Split(name, "/") {
			if part == "secret" {
				return nil, "", fmt.Errorf("secret path would enter bundle: %s", name)
			}
		}
		for _, grade := range meta.GradeTests {
			if name == grade || strings.HasPrefix(name, grade+"/") || !entry.dir && strings.HasPrefix(grade, name+"/") {
				return nil, "", fmt.Errorf("grade_tests path would enter bundle: %s", grade)
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	gz.Header.ModTime = time.Unix(0, 0)
	gz.Header.OS = 255
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		source := filepath.Join(root, filepath.FromSlash(entry.name))
		if entry.source != "" {
			source = filepath.Join(root, entry.source)
		}
		h := &tar.Header{Name: entry.name, Uid: 0, Gid: 0, ModTime: time.Unix(0, 0), Format: tar.FormatUSTAR}
		if entry.dir {
			h.Typeflag, h.Mode = tar.TypeDir, 0755
		} else {
			h.Typeflag, h.Mode = tar.TypeReg, 0644
			if entry.name == "scripts/run-tests.sh" {
				h.Mode = 0755
			}
			info, err := os.Lstat(source)
			if err != nil || !info.Mode().IsRegular() {
				return nil, "", fmt.Errorf("bundle source changed: %s", entry.name)
			}
			h.Size = info.Size()
		}
		if err := tw.WriteHeader(h); err != nil {
			return nil, "", err
		}
		if !entry.dir {
			f, err := os.Open(source)
			if err != nil {
				return nil, "", err
			}
			_, copyErr := io.Copy(tw, f)
			closeErr := f.Close()
			if copyErr != nil {
				return nil, "", copyErr
			}
			if closeErr != nil {
				return nil, "", closeErr
			}
		}
	}
	if err := tw.Close(); err != nil {
		return nil, "", err
	}
	if err := gz.Close(); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:]), nil
}

func storeChallengeBundle(dataDir, id, digest string, body []byte) (string, error) {
	root := filepath.Join(dataDir, "bundles")
	if err := os.MkdirAll(root, 0770); err != nil {
		return "", err
	}
	name := id + "-" + digest[:16] + ".tar.gz"
	dst := filepath.Join(root, name)
	if info, err := os.Lstat(dst); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("nonregular bundle destination: %s", name)
		}
		stored, err := os.ReadFile(dst)
		if err != nil || !bytes.Equal(stored, body) {
			return "", errors.New("existing bundle content differs")
		}
		return dst, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	tmp, err := os.CreateTemp(root, ".bundle-")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(0640); err == nil {
		_, err = tmp.Write(body)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", err
	}
	return dst, nil
}

func buildPublishedBundles(ctx context.Context, c config, db *sql.DB, apply bool, out io.Writer) error {
	rows, err := db.QueryContext(ctx, "SELECT id,content_hash FROM challenges ORDER BY id")
	if err != nil {
		return err
	}
	type item struct{ id, contentHash string }
	var list []item
	for rows.Next() {
		var v item
		if err := rows.Scan(&v.id, &v.contentHash); err != nil {
			rows.Close()
			return err
		}
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, v := range list {
		root := filepath.Join(c.dataDir, "challenges", v.id)
		files, err := releaseFiles(root)
		if err != nil {
			return err
		}
		sum, err := challengeHash(root, files)
		if err != nil || sum != v.contentHash {
			return fmt.Errorf("published challenge content hash differs: %s", v.id)
		}
		meta, err := readChallenge(root)
		if err != nil {
			return err
		}
		body, digest, err := buildChallengeBundle(root, meta)
		if err != nil {
			return fmt.Errorf("bundle %s: %w", v.id, err)
		}
		if apply {
			if _, err = storeChallengeBundle(c.dataDir, v.id, digest, body); err != nil {
				return err
			}
			_, err = db.ExecContext(ctx, "UPDATE challenges SET node_version=?,bundle_sha256=?,bundle_size=? WHERE id=? AND content_hash=?", meta.NodeVersion, digest, len(body), v.id, v.contentHash)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "%s bundle ready: %s (%d bytes)\n", v.id, digest, len(body))
		} else {
			fmt.Fprintf(out, "%s would build bundle: %s (%d bytes)\n", v.id, digest, len(body))
		}
	}
	return nil
}
