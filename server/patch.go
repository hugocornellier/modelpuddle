package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func patchPath(header string) (string, error) {
	return patchPathWithin(header, "src/")
}

func patchPathWithin(header, root string) (string, error) {
	name := strings.Fields(header)
	if len(name) == 0 {
		return "", errors.New("missing patch path")
	}
	p := name[0]
	if p == "/dev/null" {
		return p, nil
	}
	if !strings.HasPrefix(p, "a/") && !strings.HasPrefix(p, "b/") {
		return "", errors.New("patch path must use a/ or b/ prefix")
	}
	p = p[2:]
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.ContainsRune(p, 0) {
		return "", errors.New("unsafe patch path")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." || seg == "" {
			return "", errors.New("unsafe patch segment")
		}
	}
	if path.Clean(p) != p || !strings.HasPrefix(p, root) {
		return "", fmt.Errorf("patch touches path outside %s", root)
	}
	return p, nil
}
func validatePatch(b []byte, repo string) error {
	return validatePatchForKind(b, repo, defaultChallengeKind)
}

func validatePatchForKind(b []byte, repo, kind string) error {
	definition, e := lookupChallengeKind(kind)
	if e != nil {
		return e
	}
	root := definition.editRoot()
	if len(b) > maxPatch || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return errors.New("invalid patch encoding or size")
	}
	if len(b) == 0 {
		return nil
	}
	if !bytes.HasSuffix(b, []byte("\n")) {
		return errors.New("patch must end in newline")
	}
	old, paired, hunks := "", false, 0
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if strings.HasSuffix(line, "\r") {
			return errors.New("CRLF patch rejected")
		}
		if strings.HasPrefix(line, "GIT binary patch") || strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "literal ") || strings.HasPrefix(line, "delta ") || strings.HasPrefix(line, "new file mode ") || strings.HasPrefix(line, "old mode ") || strings.HasPrefix(line, "new mode ") || strings.HasPrefix(line, "deleted file mode ") || strings.HasPrefix(line, "rename ") || strings.HasPrefix(line, "copy ") {
			return errors.New("binary, mode or link patch rejected")
		}
		if strings.HasPrefix(line, "diff --git ") {
			f := strings.Fields(line)
			if len(f) != 4 {
				return errors.New("invalid git patch header")
			}
			a, e := patchPathWithin(f[2], root)
			if e != nil {
				return e
			}
			z, e := patchPathWithin(f[3], root)
			if e != nil || a != z {
				return errors.New("invalid git patch paths")
			}
			continue
		}
		if strings.HasPrefix(line, "index ") {
			continue
		}
		if strings.HasPrefix(line, "--- ") {
			var e error
			old, e = patchPathWithin(strings.TrimPrefix(line, "--- "), root)
			if e != nil {
				return e
			}
			paired = false
			continue
		}
		if strings.HasPrefix(line, "+++ ") {
			if old == "" || paired {
				return errors.New("unpaired patch header")
			}
			newPath, e := patchPathWithin(strings.TrimPrefix(line, "+++ "), root)
			if e != nil {
				return e
			}
			if old == "/dev/null" && newPath == "/dev/null" || old != "/dev/null" && newPath != "/dev/null" && old != newPath {
				return errors.New("patch header paths differ")
			}
			target := newPath
			if target == "/dev/null" {
				target = old
			}
			if e = checkPatchTarget(repo, target); e != nil {
				return e
			}
			paired = true
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			if !paired {
				return errors.New("hunk without file header")
			}
			hunks++
			continue
		}
		if !paired || hunks == 0 {
			return fmt.Errorf("invalid patch content")
		}
		if line == "\\ No newline at end of file" {
			continue
		}
		if line == "" || !strings.ContainsAny(line[:1], " +-\\") {
			return errors.New("invalid hunk line")
		}
	}
	if old == "" || !paired || hunks == 0 {
		return errors.New("patch has no hunk")
	}
	return nil
}
func checkPatchTarget(repo, rel string) error {
	full := filepath.Join(repo, filepath.FromSlash(rel))
	base, e := filepath.Abs(repo)
	if e != nil {
		return e
	}
	full, e = filepath.Abs(full)
	if e != nil {
		return e
	}
	if !strings.HasPrefix(full, base+string(os.PathSeparator)) {
		return errors.New("patch escapes repo")
	}
	for p := full; p != base; p = filepath.Dir(p) {
		st, e := os.Lstat(p)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return errors.New("patch targets symlink")
		}
	}
	return nil
}
