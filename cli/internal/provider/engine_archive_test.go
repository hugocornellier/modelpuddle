package provider

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// The managed engine is Ollama v0.40.26, and its darwin archive's layout extracts as is: the
// binaries at the top, versioned dylibs with relative symlink chains (libggml-base.dylib ->
// libggml-base.1.dylib -> libggml-base.1.3.0.dylib), the mlx_metal_v3/v4 folders and the
// AppleDouble ._ entries the archive carries there.
func TestEngineArchiveLayoutV04026(t *testing.T) {
	if engineVersion != "v0.40.26" {
		t.Fatalf("engine %s", engineVersion)
	}
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	file := func(name string, mode int64, body string) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	link := func(name, target string) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Linkname: target, Mode: 0755, Typeflag: tar.TypeSymlink}); err != nil {
			t.Fatal(err)
		}
	}
	file("ollama", 0755, "engine")
	file("llama-server", 0755, "runner")
	file("libggml-cpu-x64.so", 0644, "cpu")
	file("libggml-base.1.3.0.dylib", 0755, "ggml-base")
	link("libggml-base.1.dylib", "libggml-base.1.3.0.dylib")
	link("libggml-base.dylib", "libggml-base.1.dylib")
	file("libmtmd.1.2.0.dylib", 0755, "mtmd")
	link("libmtmd.1.dylib", "libmtmd.1.2.0.dylib")
	link("libmtmd.dylib", "libmtmd.1.dylib")
	file("MLX_LICENSE", 0644, "license")
	if err := tw.WriteHeader(&tar.Header{Name: "mlx_metal_v4/", Mode: 0755, Typeflag: tar.TypeDir}); err != nil {
		t.Fatal(err)
	}
	file("mlx_metal_v4/._mlx.metallib", 0644, "appledouble")
	file("mlx_metal_v4/mlx.metallib", 0644, "metal")
	file("mlx_metal_v4/libmlx.dylib", 0755, "mlx")
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := extractEngine(&data, "ollama-darwin.tgz", root); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, "ollama")); err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		t.Fatalf("ollama: %v %v", info, err)
	}
	for name, want := range map[string]string{"libggml-base.dylib": "ggml-base", "libmtmd.dylib": "mtmd", "mlx_metal_v4/libmlx.dylib": "mlx", "mlx_metal_v4/mlx.metallib": "metal"} {
		if b, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(b) != want {
			t.Fatalf("%s: %q %v", name, b, err)
		}
	}
	if target, err := os.Readlink(filepath.Join(root, "libggml-base.dylib")); err != nil || target != "libggml-base.1.dylib" {
		t.Fatalf("libggml-base.dylib -> %q %v", target, err)
	}
}
