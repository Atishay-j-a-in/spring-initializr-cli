package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.2.0", -1},
		{"0.2.0", "0.2.0", 0},
		{"0.10.0", "0.9.0", 1},
		{"0.2", "0.2.1", -1},
		{"v0.3.0", "0.3.0", 0},
		{"dev", "0.1.0", -1},
		{"0.2.1-beta", "0.2.1", 0},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func buildAsset(t *testing.T, goos string, binary []byte) (name string, data []byte) {
	t.Helper()
	if goos == "windows" {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("spring-create.exe")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(binary); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return "spring-create.exe.zip", buf.Bytes()
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{Name: "spring-create", Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return "spring-create", buf.Bytes()
}

func assetName(version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("spring-create_%s_%s_%s%s", version, goos, goarch, ext)
}

func releaseServer(t *testing.T, tag, name string, archive []byte, checksumLine string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q,"assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`,
			tag, name, srv.URL+"/asset", srv.URL+"/checksums")
	})
	mux.HandleFunc("/asset", func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	})
	mux.HandleFunc("/checksums", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, checksumLine)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func fakeExe(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spring-create.exe")
	if err := os.WriteFile(path, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunUpdatesBinary(t *testing.T) {
	name := assetName("0.2.0", runtime.GOOS, runtime.GOARCH)
	_, archive := buildAsset(t, runtime.GOOS, []byte("NEW BINARY"))
	sum := sha256.Sum256(archive)
	checksum := fmt.Sprintf("%x  %s", sum, name)
	srv := releaseServer(t, "v0.2.0", name, archive, checksum)
	exePath := fakeExe(t)

	var out bytes.Buffer
	err := run(context.Background(), "0.1.0", &out, srv.URL+"/release", exePath, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "NEW BINARY" {
		t.Fatalf("binary not replaced: %q", data)
	}
	if !strings.Contains(out.String(), "Updated spring-create 0.1.0 -> 0.2.0.") {
		t.Fatalf("unexpected output: %q", out.String())
	}
}

func TestRunUpToDate(t *testing.T) {
	srv := releaseServer(t, "v0.1.0", "unused", nil, "")
	exePath := fakeExe(t)

	var out bytes.Buffer
	err := run(context.Background(), "0.1.0", &out, srv.URL+"/release", exePath, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "OLD" {
		t.Fatalf("binary should be untouched: %q", data)
	}
	if !strings.Contains(out.String(), "Already up to date (0.1.0).") {
		t.Fatalf("unexpected output: %q", out.String())
	}
}

func TestRunChecksumMismatch(t *testing.T) {
	name := assetName("0.2.0", runtime.GOOS, runtime.GOARCH)
	_, archive := buildAsset(t, runtime.GOOS, []byte("NEW BINARY"))
	srv := releaseServer(t, "v0.2.0", name, archive, fmt.Sprintf("%064x  %s", 0, name))
	exePath := fakeExe(t)

	err := run(context.Background(), "0.1.0", &bytes.Buffer{}, srv.URL+"/release", exePath, runtime.GOOS, runtime.GOARCH)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum error, got %v", err)
	}
	data, _ := os.ReadFile(exePath)
	if string(data) != "OLD" {
		t.Fatalf("binary should be untouched: %q", data)
	}
}

func TestRunMissingPlatformBinary(t *testing.T) {
	name := assetName("0.2.0", runtime.GOOS, runtime.GOARCH)
	_, archive := buildAsset(t, runtime.GOOS, []byte("NEW BINARY"))
	sum := sha256.Sum256(archive)
	srv := releaseServer(t, "v0.2.0", name, archive, fmt.Sprintf("%x  %s", sum, name))
	exePath := fakeExe(t)

	err := run(context.Background(), "0.1.0", &bytes.Buffer{}, srv.URL+"/release", exePath, "plan9", "mips")
	if err == nil || !strings.Contains(err.Error(), "no binary for plan9/mips") {
		t.Fatalf("expected missing platform error, got %v", err)
	}
	data, _ := os.ReadFile(exePath)
	if string(data) != "OLD" {
		t.Fatalf("binary should be untouched: %q", data)
	}
}

func TestRunNetworkError(t *testing.T) {
	srv := releaseServer(t, "v0.2.0", "unused", nil, "")
	apiURL := srv.URL + "/release"
	srv.Close()

	err := run(context.Background(), "0.1.0", &bytes.Buffer{}, apiURL, fakeExe(t), runtime.GOOS, runtime.GOARCH)
	if err == nil || !strings.Contains(err.Error(), ErrNetwork.Error()) {
		t.Fatalf("expected network error, got %v", err)
	}
}
