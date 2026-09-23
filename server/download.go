package main

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var releaseVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func (a *app) installScript(w http.ResponseWriter, r *http.Request) {
	b, err := assets.ReadFile("install.sh")
	if err != nil {
		http.Error(w, "Installer unavailable.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(b)
}

func downloadNotFound(w http.ResponseWriter) {
	http.Error(w, "No release is available for that download.", http.StatusNotFound)
}

func releasePlatform(osName, arch string) bool {
	return (osName == "darwin" || osName == "linux") && (arch == "arm64" || arch == "amd64")
}

func (a *app) download(w http.ResponseWriter, r *http.Request) {
	// Encoded path components have no purpose here. Reject them before the mux can
	// clean an encoded slash or parent component into another URL.
	if strings.Contains(r.URL.EscapedPath(), "%") || !strings.HasPrefix(r.URL.Path, "/download/") {
		downloadNotFound(w)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/download/"), "/")
	if len(parts) == 2 && parts[0] == "challenges" {
		a.downloadChallengeBundle(w, r, parts[1])
		return
	}
	var relative, contentType, cache string
	switch len(parts) {
	case 1:
		if parts[0] == "latest.json" {
			relative, contentType = parts[0], "application/json"
		} else if strings.HasPrefix(parts[0], "latest-") && strings.HasSuffix(parts[0], ".txt") {
			platform := strings.TrimSuffix(strings.TrimPrefix(parts[0], "latest-"), ".txt")
			pair := strings.Split(platform, "-")
			if len(pair) == 2 && releasePlatform(pair[0], pair[1]) {
				relative, contentType = parts[0], "text/plain"
			}
		}
		cache = "no-cache"
	case 2:
		if releaseVersion.MatchString(parts[0]) && strings.HasPrefix(parts[1], "puddle-") && strings.HasSuffix(parts[1], ".gz") {
			platform := strings.TrimSuffix(strings.TrimPrefix(parts[1], "puddle-"), ".gz")
			pair := strings.Split(platform, "-")
			if len(pair) == 2 && releasePlatform(pair[0], pair[1]) {
				relative, contentType = filepath.Join(parts[0], parts[1]), "application/gzip"
				cache = "public, max-age=31536000, immutable"
			}
		}
	}
	if relative == "" {
		downloadNotFound(w)
		return
	}
	root := filepath.Join(a.c.dataDir, "releases")
	if !releaseDirectory(root) || len(parts) == 2 && !releaseDirectory(filepath.Join(root, parts[0])) {
		downloadNotFound(w)
		return
	}
	path := filepath.Join(root, relative)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		downloadNotFound(w)
		return
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		downloadNotFound(w)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, parts[len(parts)-1], info.ModTime(), f)
}

func releaseDirectory(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}
