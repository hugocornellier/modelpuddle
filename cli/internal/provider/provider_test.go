package provider

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
)

func TestMissingModelDriveNeverCreatesFallback(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "external", "models")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	cfg, err := InitStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Dir(path), filepath.Join(home, "unmounted")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateStore(cfg); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("expected a missing-drive error, got %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("created a fallback folder after drive disappeared: %v", err)
	}
}

func TestUnmountedMacVolumeIsRejectedBeforeCreatingModels(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS volume layout")
	}
	path := "/Volumes/puddle-test-unmounted-volume-83147/models"
	if _, err := InitStore(path); err == nil || !strings.Contains(err.Error(), "not mounted") {
		t.Fatalf("expected mount check, got %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("created a folder on the internal disk: %v", err)
	}
}

func TestModelStoreMarkerRejectsDifferentFolder(t *testing.T) {
	cfg, err := InitStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.StoreID = "another-drive"
	if err := ValidateStore(cfg); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("expected marker mismatch, got %v", err)
	}
}

func TestArchiveCannotEscapeEngineFolder(t *testing.T) {
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "../outside", Mode: 0755, Size: 1, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := extractEngine(&data, "engine.tgz", root); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected unsafe path rejection, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "outside")); !os.IsNotExist(err) {
		t.Fatalf("archive escaped engine folder: %v", err)
	}
}

func TestNoninteractiveWithoutChoiceUsesStandaloneDefault(t *testing.T) {
	s, err := Ensure(context.Background(), t.TempDir(), "", strings.NewReader(""), &bytes.Buffer{}, false, true)
	if err != nil || s.URL != DefaultURL() {
		t.Fatalf("noninteractive default = %+v, %v", s, err)
	}
	if _, err := Load(t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

func TestSavedExternalProviderReusesServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"models":[{"name":"existing","capabilities":["tools"]}]}`)
	}))
	defer server.Close()
	home := t.TempDir()
	if err := Save(home, Config{Kind: "external", URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	session, err := Ensure(context.Background(), home, "", strings.NewReader(""), &bytes.Buffer{}, false, true)
	if err != nil || session.URL != server.URL || session.stop != nil {
		t.Fatalf("external provider was changed: %+v, %v", session, err)
	}
}

func TestSetupAdoptsExistingOllamaWithoutDownloading(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/api/tags" {
			t.Fatalf("unexpected request to existing Ollama: %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"models":[{"name":"already-here","capabilities":["tools"]}]}`)
	}))
	defer server.Close()
	home := t.TempDir()
	session, err := Configure(context.Background(), home, server.URL, strings.NewReader("\n"), &bytes.Buffer{}, true)
	if err != nil || session.URL != server.URL || session.stop != nil {
		t.Fatalf("existing Ollama not adopted: %+v, %v", session, err)
	}
	cfg, err := Load(home)
	if err != nil || cfg.Kind != "external" || cfg.URL != server.URL || requests != 1 {
		t.Fatalf("existing provider settings: %+v, requests %d, error %v", cfg, requests, err)
	}
}

func TestAutomaticConnectionToRunningEngineNeedsNoInput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"models":[{"name":"already-here","capabilities":["tools"]}]}`)
	}))
	defer server.Close()
	var output bytes.Buffer
	session, models, ok, err := connectStandalone(context.Background(), server.URL, &output)
	if err != nil || !ok || session.URL != server.URL || len(Suitable(models)) != 1 || session.stop != nil {
		t.Fatalf("running engine was not reused: %+v, %+v, %v, %v", session, models, ok, err)
	}
	if strings.Contains(output.String(), "?") || strings.Contains(output.String(), "[Y/n]") {
		t.Fatalf("automatic connection prompted for a choice: %q", output.String())
	}
}

func TestMissingExistingModelDriveHasActionableError(t *testing.T) {
	home := t.TempDir()
	store := filepath.Join(home, ".ollama", "models")
	if err := os.MkdirAll(filepath.Dir(store), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "unplugged-drive", "models")
	if err := os.Symlink(target, store); err != nil {
		t.Fatal(err)
	}
	err := missingStandaloneStoreAt(home)
	if err == nil || !strings.Contains(err.Error(), target) || !strings.Contains(err.Error(), "Reconnect") {
		t.Fatalf("missing drive guidance: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("created a fallback model folder: %v", err)
	}
}

func TestUnavailableExternalProviderDoesNotSwitch(t *testing.T) {
	home := t.TempDir()
	if err := Save(home, Config{Kind: "external", URL: "http://127.0.0.1:1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(context.Background(), home, "", strings.NewReader(""), &bytes.Buffer{}, false, true); err == nil || !strings.Contains(err.Error(), "puddle setup") {
		t.Fatalf("missing setup guidance: %v", err)
	}
	cfg, err := Load(home)
	if err != nil || cfg.Kind != "external" {
		t.Fatalf("provider changed after connection failure: %+v, %v", cfg, err)
	}
}

func TestManagedEngineDropsPlayerEngineSettings(t *testing.T) {
	player := []string{"PATH=/usr/bin:/bin", "HOME=/home/player", "OLLAMA_FLASH_ATTENTION=1", "OLLAMA_KV_CACHE_TYPE=q4_0", "OLLAMA_HOST=0.0.0.0:11434", "OLLAMA_MODELS=/elsewhere", "OLLAMA_NO_CLOUD=0", "LLAMA_ARG_FLASH_ATTN=on", "LLAMA_ARG_CACHE_TYPE_K=q4_0", "LLAMA_CACHE=/cache", "MY_OLLAMA_NOTE=kept", "CUDA_VISIBLE_DEVICES=0"}
	got := managedEnv(player, "127.0.0.1:43210", "/models")
	want := []string{"PATH=/usr/bin:/bin", "HOME=/home/player", "LLAMA_CACHE=/cache", "MY_OLLAMA_NOTE=kept", "CUDA_VISIBLE_DEVICES=0", "OLLAMA_HOST=127.0.0.1:43210", "OLLAMA_MODELS=/models", "OLLAMA_NO_CLOUD=1"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("managed engine environment:\n%s", strings.Join(got, "\n"))
	}
	if strings.Contains(strings.Join(player, " "), "127.0.0.1:43210") {
		t.Fatal("player environment was changed")
	}
}

func TestSuitableRequiresReportedTools(t *testing.T) {
	var models []api.ListModelResponse
	if err := json.Unmarshal([]byte(`[{"name":"tool","capabilities":["completion","tools"]},{"name":"plain","capabilities":["completion"]}]`), &models); err != nil {
		t.Fatal(err)
	}
	got := Suitable(models)
	if len(got) != 1 || got[0].Name != "tool" {
		t.Fatalf("suitable models: %+v", got)
	}
}

func TestProbeUsesShowForOlderOllamaModelLists(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"older:latest"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"capabilities":["completion","tools"]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	models, err := Probe(context.Background(), server.URL)
	if err != nil || len(Suitable(models)) != 1 {
		t.Fatalf("older Ollama tool model was missed: %+v, %v", models, err)
	}
}

func TestMissingModelFolderIsTypedForTheApp(t *testing.T) {
	home := t.TempDir()
	store := filepath.Join(home, ".ollama", "models")
	if err := os.MkdirAll(filepath.Dir(store), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, "unplugged-drive", "models")
	if err := os.Symlink(target, store); err != nil {
		t.Fatal(err)
	}
	var unavailable *FolderUnavailableError
	if err := missingStandaloneStoreAt(home); !errors.As(err, &unavailable) || unavailable.Path != target || !strings.Contains(unavailable.Warning(), "new model folder") {
		t.Fatalf("standalone folder error: %v", err)
	}
	puddleHome := t.TempDir()
	cfg := Config{Kind: "managed", ModelDir: filepath.Join(home, "gone", "models"), StoreID: "x"}
	if err := Save(puddleHome, cfg); err != nil {
		t.Fatal(err)
	}
	_, err := Ensure(context.Background(), puddleHome, "", strings.NewReader(""), &bytes.Buffer{}, true, true)
	if !errors.As(err, &unavailable) || unavailable.Path != cfg.ModelDir {
		t.Fatalf("managed folder error: %v", err)
	}
}

func TestSetupOffersNewFolderWhenModelFolderIsMissing(t *testing.T) {
	// Setup reuses any engine on the default port, so the test needs the port free. A busy
	// engine can take longer to list its models than Probe waits and still answer setup's
	// own probe a moment later, so a port that takes a connection counts as taken too.
	if conn, err := net.DialTimeout("tcp", strings.TrimPrefix(defaultURL, "http://"), time.Second); err == nil {
		conn.Close()
		t.Skip("an engine is listening on the default port")
	}
	if _, err := Probe(context.Background(), defaultURL); err == nil {
		t.Skip("an engine is running on the default port")
	}
	home := t.TempDir()
	store := filepath.Join(home, ".ollama", "models")
	if err := os.MkdirAll(filepath.Dir(store), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "unplugged-drive", "models"), store); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ollama"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	puddleHome := t.TempDir()
	for _, saved := range []Config{{Kind: "external", URL: defaultURL}, {Kind: "managed", ModelDir: filepath.Join(home, "gone"), StoreID: "x"}} {
		if err := Save(puddleHome, saved); err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		// Decline Puddle's own folder, then give no path: setup must reach the folder question.
		_, err := Configure(context.Background(), puddleHome, "", strings.NewReader("n\n\n"), &output, true)
		if err == nil || err.Error() != "model folder is required" {
			t.Fatalf("%s: setup did not reach the folder choice: %v\n%s", saved.Kind, err, output.String())
		}
		if !strings.Contains(output.String(), "model folder is unavailable") || strings.Contains(output.String(), "Keep your current model folder") {
			t.Fatalf("%s: setup output: %q", saved.Kind, output.String())
		}
	}
}
