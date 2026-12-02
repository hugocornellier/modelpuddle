package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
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
	// oldLeft and newLeft count the body lines the current hunk's header still promises. While
	// either is above zero every line is a hunk body line, so a removed line "-- x" (written
	// "--- x") or an added line "++ x" (written "+++ x") is content, never a file header.
	old, paired, hunks := "", false, 0
	oldLeft, newLeft, afterBody := 0, 0, false
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if strings.HasSuffix(line, "\r") {
			return errors.New("CRLF patch rejected")
		}
		if oldLeft > 0 || newLeft > 0 {
			if line == "" {
				return errors.New("invalid hunk line")
			}
			switch line[0] {
			case ' ':
				oldLeft--
				newLeft--
			case '-':
				oldLeft--
			case '+':
				newLeft--
			case '\\':
				// "\ No newline at end of file" counts toward neither side.
				if !afterBody {
					return errors.New("invalid hunk line")
				}
				afterBody = false
				continue
			default:
				return errors.New("invalid hunk line")
			}
			if oldLeft < 0 || newLeft < 0 {
				return errors.New("hunk longer than its header")
			}
			afterBody = true
			continue
		}
		if strings.HasPrefix(line, "\\") {
			// The marker may also follow a hunk's last line.
			if !afterBody {
				return errors.New("invalid hunk line")
			}
			afterBody = false
			continue
		}
		afterBody = false
		if strings.HasPrefix(line, "GIT binary patch") || strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "literal ") || strings.HasPrefix(line, "delta ") || strings.HasPrefix(line, "new file mode ") || strings.HasPrefix(line, "old mode ") || strings.HasPrefix(line, "new mode ") || strings.HasPrefix(line, "deleted file mode ") || strings.HasPrefix(line, "rename ") || strings.HasPrefix(line, "copy ") {
			return errors.New("binary, mode or link patch rejected")
		}
		if strings.HasPrefix(line, "diff --git ") {
			if paired && hunks == 0 {
				return errors.New("patch file without hunk")
			}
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
			if paired && hunks == 0 {
				return errors.New("patch file without hunk")
			}
			var e error
			old, e = patchPathWithin(strings.TrimPrefix(line, "--- "), root)
			if e != nil {
				return e
			}
			paired, hunks = false, 0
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
			var e error
			if oldLeft, newLeft, e = hunkCounts(line); e != nil {
				return e
			}
			hunks++
			continue
		}
		if !paired || hunks == 0 {
			return fmt.Errorf("invalid patch content")
		}
		return errors.New("hunk longer than its header")
	}
	if oldLeft > 0 || newLeft > 0 {
		return errors.New("hunk shorter than its header")
	}
	if old == "" || !paired || hunks == 0 {
		return errors.New("patch has no hunk")
	}
	return nil
}

// hunkHeader matches "@@ -a,b +c,d @@", where a missing count means 1; text after the
// closing @@ (diff -p's function name) is allowed.
var hunkHeader = regexp.MustCompile(`^@@ -[0-9]+(?:,([0-9]+))? \+[0-9]+(?:,([0-9]+))? @@`)

// hunkCounts returns the old and new line counts a hunk header promises.
func hunkCounts(line string) (int, int, error) {
	m := hunkHeader.FindStringSubmatch(line)
	if m == nil {
		return 0, 0, errors.New("invalid hunk header")
	}
	counts := [2]int{1, 1}
	for i, s := range m[1:] {
		if s == "" {
			continue
		}
		n, e := strconv.Atoi(s)
		if e != nil || n > maxPatch {
			return 0, 0, errors.New("invalid hunk header")
		}
		counts[i] = n
	}
	if counts[0] == 0 && counts[1] == 0 {
		return 0, 0, errors.New("empty hunk")
	}
	return counts[0], counts[1], nil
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
