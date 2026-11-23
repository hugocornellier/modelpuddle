package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

type challengeListing struct {
	Tags        []string `json:"tags"`
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Difficulty  string   `json:"difficulty"`
	NodeVersion string   `json:"node_version"`
	Bundle      string   `json:"bundle"`
	SHA256      string   `json:"sha256"`
	Size        int64    `json:"size"`
	// ContextWindow is the model context window the challenge runs with, in tokens.
	ContextWindow int `json:"context_window"`
	// Kind is "webdev" or "decompile".
	Kind string `json:"kind"`
}

var bundleFileName = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{0,63})-([0-9a-f]{16})\.tar\.gz$`)
var bundleDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func challengeListError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": strings.ReplaceAll(code, "_", " ")}})
}

func (a *app) listChallenges(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	tags, err := loadChallengeTags(r.Context(), a.db, "")
	if err != nil {
		challengeListError(w, 500, "server_error")
		return
	}
	// Older CLIs only know Node challenges, so other kinds appear only when asked for:
	// ?kinds=webdev,decompile or ?kinds=all.
	wanted := map[string]bool{defaultChallengeKind: true}
	if kinds := r.URL.Query().Get("kinds"); kinds != "" {
		wanted = map[string]bool{}
		for _, k := range strings.Split(kinds, ",") {
			wanted[strings.TrimSpace(k)] = true
		}
	}
	rows, err := a.db.QueryContext(r.Context(), "SELECT id,title,difficulty,node_version,bundle_sha256,bundle_size,context_window,kind FROM challenges ORDER BY id")
	if err != nil {
		challengeListError(w, 500, "server_error")
		return
	}
	defer rows.Close()
	list := make([]challengeListing, 0)
	for rows.Next() {
		var v challengeListing
		var version, digest sql.NullString
		var size sql.NullInt64
		if err = rows.Scan(&v.ID, &v.Title, &v.Difficulty, &version, &digest, &size, &v.ContextWindow, &v.Kind); err != nil {
			challengeListError(w, 500, "server_error")
			return
		}
		if !version.Valid || !digest.Valid || !bundleDigest.MatchString(digest.String) || !size.Valid || size.Int64 <= 0 {
			challengeListError(w, 503, "bundles_unavailable")
			return
		}
		if !wanted["all"] && !wanted[v.Kind] {
			continue
		}
		v.NodeVersion, v.SHA256, v.Size = version.String, digest.String, size.Int64
		if v.ContextWindow <= 0 {
			v.ContextWindow = defaultContextWindow
		}
		v.Bundle = "/download/challenges/" + v.ID + "-" + v.SHA256[:16] + ".tar.gz"
		v.Tags = challengeTagIDs(tags[v.ID])
		list = append(list, v)
	}
	if rows.Err() != nil {
		challengeListError(w, 500, "server_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Challenges []challengeListing `json:"challenges"`
	}{list})
}

func (a *app) downloadChallengeBundle(w http.ResponseWriter, r *http.Request, name string) {
	match := bundleFileName.FindStringSubmatch(name)
	if match == nil || !safeID.MatchString(match[1]) {
		downloadNotFound(w)
		return
	}
	var digest string
	var size int64
	if err := a.db.QueryRowContext(r.Context(), "SELECT bundle_sha256,bundle_size FROM challenges WHERE id=?", match[1]).Scan(&digest, &size); err != nil || !bundleDigest.MatchString(digest) || !strings.HasPrefix(digest, match[2]) {
		downloadNotFound(w)
		return
	}
	root := filepath.Join(a.c.dataDir, "bundles")
	if !releaseDirectory(root) {
		downloadNotFound(w)
		return
	}
	path := filepath.Join(root, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		downloadNotFound(w)
		return
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		downloadNotFound(w)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, name, info.ModTime(), f)
}
