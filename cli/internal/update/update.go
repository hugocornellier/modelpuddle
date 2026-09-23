package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const InstallCommand = "curl -fsSL https://modelpuddle.com/install.sh | sh"

var semver = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Build struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type Manifest struct {
	Version string           `json:"version"`
	Builds  map[string]Build `json:"builds"`
}

type Updater struct {
	Version    string
	Server     string
	Client     *http.Client
	Executable string
	OS         string
	Arch       string
	Now        func() time.Time
}

func (u Updater) client() *http.Client {
	if u.Client != nil {
		return u.Client
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (u Updater) checkVersion() error {
	if u.Version == "dev" {
		return fmt.Errorf("This is a development build; install a release with: %s", InstallCommand)
	}
	if _, err := parseVersion(u.Version); err != nil {
		return errors.New("This build has an invalid version and cannot update.")
	}
	return nil
}

func parseVersion(v string) ([3]uint64, error) {
	var result [3]uint64
	parts := semver.FindStringSubmatch(v)
	if parts == nil {
		return result, errors.New("invalid version")
	}
	for i := range result {
		n, err := strconv.ParseUint(parts[i+1], 10, 64)
		if err != nil {
			return result, errors.New("invalid version")
		}
		result[i] = n
	}
	return result, nil
}

func compare(a, b string) (int, error) {
	x, err := parseVersion(a)
	if err != nil {
		return 0, err
	}
	y, err := parseVersion(b)
	if err != nil {
		return 0, err
	}
	for i := range x {
		if x[i] < y[i] {
			return -1, nil
		}
		if x[i] > y[i] {
			return 1, nil
		}
	}
	return 0, nil
}

func (u Updater) get(ctx context.Context, path string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(u.Server, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := u.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("download is too large")
	}
	return b, nil
}

func (u Updater) latest(ctx context.Context) (Manifest, error) {
	b, err := u.get(ctx, "/download/latest.json", 1<<20)
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&manifest) != nil || dec.Decode(new(any)) != io.EOF {
		return Manifest{}, errors.New("invalid update manifest")
	}
	if _, err := parseVersion(manifest.Version); err != nil || len(manifest.Builds) == 0 {
		return Manifest{}, errors.New("invalid update manifest")
	}
	return manifest, nil
}

func (u Updater) platform() (string, error) {
	osName, arch := u.OS, u.Arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	key := osName + "-" + arch
	if osName != "darwin" && osName != "linux" || arch != "amd64" && arch != "arm64" {
		return "", fmt.Errorf("This platform (%s) is not supported by puddle update.", key)
	}
	return key, nil
}

func (u Updater) build(m Manifest) (Build, error) {
	key, err := u.platform()
	if err != nil {
		return Build{}, err
	}
	b, ok := m.Builds[key]
	if !ok || b.File != m.Version+"/puddle-"+key+".gz" || b.Size <= 0 || b.Size > 128<<20 || !digestPattern.MatchString(b.SHA256) {
		return Build{}, errors.New("invalid update manifest")
	}
	return b, nil
}

// Run checks for a newer release and optionally replaces the executable.
func (u Updater) Run(ctx context.Context, checkOnly bool) (string, error) {
	if err := u.checkVersion(); err != nil {
		return "", err
	}
	if _, err := u.platform(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	m, err := u.latest(ctx)
	if err != nil {
		return "", fmt.Errorf("Could not check for updates: %v.", err)
	}
	order, err := compare(m.Version, u.Version)
	if err != nil {
		return "", errors.New("The update manifest has an invalid version.")
	}
	if order <= 0 {
		return fmt.Sprintf("puddle %s is up to date.", u.Version), nil
	}
	b, err := u.build(m)
	if err != nil {
		return "", err
	}
	if checkOnly {
		return fmt.Sprintf("puddle %s is available. Run: puddle update", m.Version), nil
	}
	compressed, err := u.get(ctx, "/download/"+b.File, b.Size)
	if err != nil {
		return "", fmt.Errorf("Could not download the update: %v.", err)
	}
	hash := sha256.Sum256(compressed)
	if int64(len(compressed)) != b.Size || hex.EncodeToString(hash[:]) != b.SHA256 {
		return "", errors.New("The update download did not match its size and checksum.")
	}
	zr, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return "", errors.New("The update archive is invalid.")
	}
	data, readErr := io.ReadAll(io.LimitReader(zr, 256<<20+1))
	closeErr := zr.Close()
	if readErr != nil || closeErr != nil || len(data) == 0 || len(data) > 256<<20 {
		return "", errors.New("The update archive is invalid or empty.")
	}
	executable := u.Executable
	if executable == "" {
		executable, err = os.Executable()
		if err != nil {
			return "", errors.New("Could not find the puddle executable.")
		}
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return "", errors.New("Could not find the puddle executable.")
	}
	dir := filepath.Dir(executable)
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm()&0222 == 0 {
		return "", fmt.Errorf("The puddle install directory is not writable; re-run the install command: %s", InstallCommand)
	}
	tmp, err := os.CreateTemp(dir, ".puddle-update-*")
	if err != nil {
		return "", fmt.Errorf("The puddle install directory is not writable; re-run the install command: %s", InstallCommand)
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(0755)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", errors.New("Could not write the update; the installed puddle was left unchanged.")
	}
	if err := os.Rename(tmp.Name(), executable); err != nil {
		return "", errors.New("Could not install the update; the installed puddle was left unchanged.")
	}
	return fmt.Sprintf("Updated puddle %s -> %s.", u.Version, m.Version), nil
}
