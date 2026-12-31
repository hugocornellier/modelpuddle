package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// The challenge page's Codebase tab shows the files the model sees, read-only.
//
// What the model sees: the CLI downloads the challenge's bundle (buildChallengeBundle) and
// copies everything under its repo/ folder into the run's workspace, leaving out node_modules
// (cli/internal/challenge CreateRun). The model's tools (list_files, read_file, search) are
// rooted at that workspace and skip node_modules, and its first message lists the same files
// (challenge.Tree). Nothing else of the bundle is in the workspace: not challenge.yaml, not
// description.md (the model gets that as its ticket), not scripts/, not the public tests
// (run_tests runs them from outside the workspace) and not a kind's extra folders such as
// decompile's runner/. The grading tests and secret/ (with the reference solution) are never in
// the bundle at all.
//
// So the rule here: a file is shown when it is a regular file under repo/ in the stored
// bundle, its path is taken relative to repo/, and no part of that path is node_modules. As a
// second guard, a path with a part named secret, or one that the bundle check would refuse,
// is never shown. Folders appear only as the parents of shown files, so empty folders are not
// shown.

const codeViewLimit = 256 << 10 // a file's text is shown up to this many bytes

type codeFile struct {
	Path   string
	Size   int64
	Binary bool
	Cut    bool
	Text   string
	Lines  int
}

type codeListing struct {
	Files   []codeFile
	License *codeLicense // nil unless the bundle has a LICENSE
	index   map[string]int
	First   string
}

var errNoCode = errors.New("challenge code unavailable")

// codeListingFromBundle reads a challenge bundle (.tar.gz) and keeps the files the model sees.
func codeListingFromBundle(body []byte) (*codeListing, error) {
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(zr)
	l := &codeListing{index: map[string]int{}}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if err := l.readLicense(h.Name, tr); err != nil {
			return nil, err
		}
		rel, ok := strings.CutPrefix(h.Name, "repo/")
		if !ok || !modelVisiblePath(rel) {
			continue
		}
		if _, seen := l.index[rel]; seen {
			return nil, fmt.Errorf("duplicate bundle entry: %s", h.Name)
		}
		head, err := io.ReadAll(io.LimitReader(tr, codeViewLimit))
		if err != nil {
			return nil, err
		}
		f := codeFile{Path: rel, Size: h.Size, Cut: h.Size > codeViewLimit}
		if f.Cut {
			// Never end the shown text in the middle of a character.
			for i := 0; i < utf8.UTFMax && len(head) > 0 && !utf8.Valid(head); i++ {
				head = head[:len(head)-1]
			}
		}
		if bytes.IndexByte(head, 0) >= 0 || !utf8.Valid(head) {
			f.Binary, f.Cut = true, false
		} else {
			f.Text = strings.ReplaceAll(string(head), "\r\n", "\n")
			f.Lines = lineCount(f.Text)
		}
		l.index[rel] = len(l.Files)
		l.Files = append(l.Files, f)
	}
	l.sortFiles()
	l.First = l.firstFile()
	return l, nil
}

// modelVisiblePath is the path rule above for a path relative to repo/.
func modelVisiblePath(rel string) bool {
	if !safeBundlePath(rel) {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "node_modules" || part == "secret" {
			return false
		}
	}
	return true
}

func lineCount(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
}

// sortFiles puts the files in tree order: at each level folders first, then files, each by
// name. index follows.
func (l *codeListing) sortFiles() {
	sort.SliceStable(l.Files, func(i, j int) bool { return treeLess(l.Files[i].Path, l.Files[j].Path) })
	for i, f := range l.Files {
		l.index[f.Path] = i
	}
}

func treeLess(a, b string) bool {
	pa, pb := strings.Split(a, "/"), strings.Split(b, "/")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		aDir, bDir := i < len(pa)-1, i < len(pb)-1
		if aDir != bDir {
			return aDir
		}
		return pa[i] < pb[i]
	}
	return len(pa) < len(pb)
}

// firstFile is the file the Codebase tab opens with: a README at the top of the workspace if
// there is one, otherwise the first text file in tree order (folders come first, so that is
// the first source file, such as src/... or lib/...), otherwise the first file.
func (l *codeListing) firstFile() string {
	for _, f := range l.Files {
		name := strings.ToLower(f.Path)
		if !strings.Contains(name, "/") && (name == "readme" || strings.HasPrefix(name, "readme.")) {
			return f.Path
		}
	}
	for _, f := range l.Files {
		if !f.Binary {
			return f.Path
		}
	}
	if len(l.Files) > 0 {
		return l.Files[0].Path
	}
	return ""
}

func (l *codeListing) file(p string) (codeFile, bool) {
	i, ok := l.index[p]
	if !ok {
		return codeFile{}, false
	}
	return l.Files[i], true
}

// The listings are built once per bundle and kept in memory. A bundle never changes under the
// same digest, so the cache needs no invalidation; it is only emptied when it grows large.
var codeListings = struct {
	sync.Mutex
	m map[string]*codeListing
}{m: map[string]*codeListing{}}

// challengeBundleDigest is the challenge's stored bundle digest, or "" when it has none.
func (a *app) challengeBundleDigest(id string) (string, error) {
	var digest sql.NullString
	if err := a.db.QueryRow("SELECT bundle_sha256 FROM challenges WHERE id=?", id).Scan(&digest); err != nil {
		return "", err
	}
	if !digest.Valid || !bundleDigest.MatchString(digest.String) {
		return "", nil
	}
	return digest.String, nil
}

// challengeCode returns the listing of a challenge's stored bundle.
func (a *app) challengeCode(id string) (*codeListing, string, error) {
	digest, err := a.challengeBundleDigest(id)
	if err != nil {
		return nil, "", err
	}
	if digest == "" {
		return nil, "", errNoCode
	}
	codeListings.Lock()
	l := codeListings.m[digest]
	codeListings.Unlock()
	if l != nil {
		return l, digest, nil
	}
	body, err := a.readStoredBundle(id, digest)
	if err != nil {
		return nil, "", errNoCode
	}
	if l, err = codeListingFromBundle(body); err != nil {
		return nil, "", errNoCode
	}
	codeListings.Lock()
	if len(codeListings.m) >= 64 {
		codeListings.m = map[string]*codeListing{}
	}
	codeListings.m[digest] = l
	codeListings.Unlock()
	return l, digest, nil
}

// readStoredBundle reads the bundle the CLI downloads, with the same checks as
// downloadChallengeBundle, and checks its digest.
func (a *app) readStoredBundle(id, digest string) ([]byte, error) {
	root := filepath.Join(a.c.dataDir, "bundles")
	if !releaseDirectory(root) {
		return nil, errNoCode
	}
	p := filepath.Join(root, id+"-"+digest[:16]+".tar.gz")
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errNoCode
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, errors.New("stored bundle digest differs")
	}
	return body, nil
}

// codeTreeNode is a folder (with Children) or a file of the tree in the sidebar.
type codeTreeNode struct {
	Name, Path, URL string
	Dir             bool
	Current         bool
	Children        []*codeTreeNode
}

func (l *codeListing) tree(id, current string) []*codeTreeNode {
	root := &codeTreeNode{Dir: true}
	for _, f := range l.Files {
		parent := root
		parts := strings.Split(f.Path, "/")
		for i, part := range parts[:len(parts)-1] {
			var next *codeTreeNode
			for _, c := range parent.Children {
				if c.Dir && c.Name == part {
					next = c
				}
			}
			if next == nil {
				next = &codeTreeNode{Name: part, Path: strings.Join(parts[:i+1], "/"), Dir: true}
				parent.Children = append(parent.Children, next)
			}
			parent = next
		}
		parent.Children = append(parent.Children, &codeTreeNode{Name: parts[len(parts)-1], Path: f.Path, URL: codeFileURL(id, f.Path), Current: f.Path == current})
	}
	return root.Children
}

func formatFileSize(n int64) string {
	switch {
	case n < 1024:
		if n == 1 {
			return "1 byte"
		}
		return strconv.FormatInt(n, 10) + " bytes"
	case n < 1024*1024:
		return strconv.FormatFloat(float64(n)/1024, 'f', 1, 64) + " KB"
	default:
		return strconv.FormatFloat(float64(n)/(1024*1024), 'f', 1, 64) + " MB"
	}
}

func lineNumbers(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		b.WriteString(strconv.Itoa(i))
	}
	return b.String()
}

// codeViewBody is the Codebase tab's content: the tree and the open file, in the frame that a
// click on a file navigates. The sidebar is permanent across those clicks, so its scroll and
// its folded folders stay; theme.js moves the open-file mark.
const codeViewBody = `{{define "codetree"}}<ul>{{range .}}{{if .Dir}}<li><details open><summary>{{.Name}}</summary>{{template "codetree" .Children}}</details></li>{{else}}<li><a href="{{.URL}}" data-file="{{.Path}}" rel="nofollow"{{if .Current}} aria-current="page"{{end}}>{{.Name}}</a></li>{{end}}{{end}}</ul>{{end}}<turbo-frame id="challenge-code" data-turbo-prefetch="false"><div class="code-view" data-code-file="{{.File.Path}}"><div class="code-side" id="code-side-{{.Digest}}" data-turbo-permanent><button type="button" class="button code-files-toggle" data-code-files aria-expanded="false">Files</button><nav class="code-tree" aria-label="Files">{{template "codetree" .Tree}}</nav></div><div class="code-file"><div class="code-file-head"><span class="code-path">{{.File.Path}}</span><small>{{if not .File.Binary}}{{.File.Lines}} {{if eq .File.Lines 1}}line{{else}}lines{{end}} · {{end}}{{.Size}}</small></div>{{with .License}}<p class="code-note">This challenge contains code under <a href="{{$.LicenseURL}}" target="_top" data-turbo="false">{{.Name}}</a>.</p>{{end}}{{if .File.Binary}}<p class="code-note">binary file, {{.File.Size}} bytes</p>{{else}}{{if .File.Cut}}<p class="code-note">This file is {{.Size}}. Only the first 256 KB are shown.</p>{{end}}{{if .File.Lines}}<div class="code-scroll" tabindex="0" role="region" aria-label="{{.File.Path}}"><div class="code-lines"><pre class="code-gutter" aria-hidden="true">{{.Numbers}}</pre><pre class="code-text"><code>{{.Code}}</code></pre></div></div>{{else}}<p class="code-note">empty file</p>{{end}}{{end}}</div></div></turbo-frame>`

var codeViewTemplate = template.Must(template.New("code").Parse(codeViewBody))

func codeFileURL(id, file string) string {
	return "/c/" + id + "/code?file=" + url.QueryEscape(file)
}

// renderCodeView is the Codebase tab for one file of the listing.
func renderCodeView(id, digest string, l *codeListing, f codeFile) (template.HTML, error) {
	var b strings.Builder
	err := codeViewTemplate.Execute(&b, map[string]any{"License": l.License, "LicenseURL": licenseURL(id), "Digest": digest[:16], "Tree": l.tree(id, f.Path), "File": f, "Size": formatFileSize(f.Size), "Numbers": lineNumbers(f.Lines), "Code": colourCode(f.Path, f.Text)})
	return template.HTML(b.String()), err
}

// The ETag names the bundle, the file, the frame or not, and this server process (a new
// deploy can change the markup for the same bundle).
var codeETagSalt = strconv.FormatInt(time.Now().UnixNano(), 36)

// challengeCodePage is GET /c/{id}/code?file=<path>: the Codebase tab's frame for one file of
// the listing (the first file without ?file). The path is only ever looked up in the listing,
// never opened on disk. Outside a Turbo frame it sends the reader to the challenge page with
// the dialog open on that file.
func (a *app) challengeCodePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Add("Vary", "Turbo-Frame")
	id := r.PathValue("id")
	if !safeID.MatchString(id) {
		a.notFound(w, r)
		return
	}
	l, digest, err := a.challengeCode(id)
	if err == sql.ErrNoRows || err == errNoCode {
		a.notFound(w, r)
		return
	}
	if err != nil {
		fail(w, 500, "code unavailable")
		return
	}
	name := r.URL.Query().Get("file")
	if !r.URL.Query().Has("file") {
		name = l.First
	}
	f, ok := l.file(name)
	if !ok {
		a.notFound(w, r)
		return
	}
	frame := r.Header.Get("Turbo-Frame") == "challenge-code"
	sum := sha256.Sum256([]byte(f.Path))
	kind := "p"
	if frame {
		kind = "f"
	}
	etag := `"` + digest[:16] + "-" + hex.EncodeToString(sum[:8]) + "-" + codeETagSalt + "-" + kind + `"`
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if !frame {
		http.Redirect(w, r, "/c/"+id+"?view=code&file="+url.QueryEscape(f.Path), http.StatusSeeOther)
		return
	}
	body, err := renderCodeView(id, digest, l, f)
	if err != nil {
		fail(w, 500, "code unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, string(body))
}

// codeDialogState is what the challenge page needs for the dialog: which tab the address
// opens (?view=details or ?view=code, with &file=), the links that keep the board's own query
// parameters (sort, size, preset, prompt; old ones such as ?model= are dropped, as the board's
// tabs drop them), and the Codebase tab when the page opens on it.
func (a *app) codeDialogState(r *http.Request, id string, data map[string]any) (bool, error) {
	q := r.URL.Query()
	view := q.Get("view")
	if view != "details" && view != "code" {
		view = ""
	}
	file, hasFile := q.Get("file"), q.Has("file")
	with := func(v string) string {
		qq := url.Values{}
		for _, k := range []string{"sort", "size", "preset", "prompt"} {
			if q.Has(k) {
				qq.Set(k, q.Get(k))
			}
		}
		if v != "" {
			qq.Set("view", v)
		}
		if s := qq.Encode(); s != "" {
			return "/c/" + id + "?" + s
		}
		return "/c/" + id
	}
	data["View"], data["CloseURL"], data["DetailsURL"], data["CodeURL"] = view, with(""), with("details"), with("code")
	data["CodeSrc"] = "/c/" + id + "/code"
	digest, err := a.challengeBundleDigest(id)
	if err != nil {
		return false, err
	}
	data["HasCode"] = digest != ""
	if view != "code" || digest == "" {
		return true, nil
	}
	l, digest, err := a.challengeCode(id)
	if err == errNoCode {
		data["HasCode"] = false
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !hasFile {
		file = l.First
	}
	f, ok := l.file(file)
	if !ok {
		return false, nil
	}
	body, err := renderCodeView(id, digest, l, f)
	if err != nil {
		return false, err
	}
	data["Code"] = body
	return true, nil
}
