// Package update upgrades the running spring-create binary to the latest
// GitHub release.
package update

import (
	"archive/tar"
	"archive/zip"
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
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	releasesAPI = "https://api.github.com/repos/Atishay-j-a-in/spring-initializr-cli/releases/latest"
	maxDownload = 100 << 20
	httpTimeout = 60 * time.Second
)

var (
	// ErrNetwork reports a failure to reach the release service.
	ErrNetwork = errors.New("update network error")
	// ErrUpdate reports a failure to verify or install the release.
	ErrUpdate = errors.New("update failed")
)

type release struct {
	TagName string         `json:"tag_name"`
	Assets  []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Run checks for the latest release and, when a newer one exists, verifies
// and installs it over the running executable.
func Run(ctx context.Context, currentVersion string, out io.Writer) error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("%w: cannot locate executable: %v", ErrUpdate, err)
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	return run(ctx, currentVersion, out, releasesAPI, exePath, runtime.GOOS, runtime.GOARCH)
}

func run(ctx context.Context, currentVersion string, out io.Writer, apiURL, exePath, goos, goarch string) error {
	_ = os.Remove(exePath + ".old")

	fmt.Fprintf(out, "Checking for updates (current %s)...\n", currentVersion)
	rel, err := fetchRelease(ctx, apiURL, currentVersion)
	if err != nil {
		return err
	}
	latest := strings.TrimPrefix(rel.TagName, "v")
	if CompareVersions(currentVersion, latest) >= 0 {
		fmt.Fprintf(out, "Already up to date (%s).\n", latest)
		return nil
	}
	asset, checksumsURL, err := pickAsset(rel.Assets, latest, goos, goarch)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Downloading %s...\n", asset.Name)
	archive, err := fetch(ctx, asset.URL, userAgent(currentVersion), "")
	if err != nil {
		return err
	}
	checksums, err := fetch(ctx, checksumsURL, userAgent(currentVersion), "")
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Verifying checksum...")
	if err := verifyChecksum(checksums, asset.Name, archive); err != nil {
		return err
	}
	binary, err := extractBinary(asset.Name, archive)
	if err != nil {
		return err
	}
	if err := install(exePath, binary); err != nil {
		return err
	}
	fmt.Fprintf(out, "Updated spring-create %s -> %s.\n", currentVersion, latest)
	fmt.Fprintln(out, "Run spring-create again to use the new version.")
	return nil
}

func userAgent(version string) string { return "spring-create/" + version }

func fetchRelease(ctx context.Context, apiURL, currentVersion string) (release, error) {
	data, err := fetch(ctx, apiURL, userAgent(currentVersion), "application/vnd.github+json")
	if err != nil {
		return release{}, err
	}
	var rel release
	if err := json.Unmarshal(data, &rel); err != nil {
		return release{}, fmt.Errorf("%w: invalid release metadata: %v", ErrNetwork, err)
	}
	if rel.TagName == "" {
		return release{}, fmt.Errorf("%w: release metadata is missing a tag", ErrNetwork)
	}
	return rel, nil
}

func fetch(ctx context.Context, url, userAgent, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	req.Header.Set("User-Agent", userAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	client := &http.Client{Timeout: httpTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s returned %s", ErrNetwork, url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNetwork, err)
	}
	if int64(len(data)) > maxDownload {
		return nil, fmt.Errorf("%w: response from %s exceeds %d bytes", ErrNetwork, url, maxDownload)
	}
	return data, nil
}

// CompareVersions compares dotted numeric versions and returns -1, 0, or 1.
// Unknown or missing segments compare as zero, so "dev" sorts below any
// release and pre-release suffixes are ignored.
func CompareVersions(a, b string) int {
	pa, pb := parseVersion(a), parseVersion(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parseVersion(value string) [3]int {
	value = strings.TrimPrefix(strings.TrimSpace(value), "v")
	if i := strings.IndexAny(value, "-+"); i >= 0 {
		value = value[:i]
	}
	var out [3]int
	for i, part := range strings.Split(value, ".") {
		if i >= 3 {
			break
		}
		out[i], _ = strconv.Atoi(part)
	}
	return out
}

func pickAsset(assets []releaseAsset, version, goos, goarch string) (releaseAsset, string, error) {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	want := fmt.Sprintf("spring-create_%s_%s_%s%s", version, goos, goarch, ext)
	var asset *releaseAsset
	var checksumsURL string
	for i, a := range assets {
		switch {
		case a.Name == want:
			asset = &assets[i]
		case a.Name == "checksums.txt":
			checksumsURL = a.URL
		}
	}
	if asset == nil {
		return releaseAsset{}, "", fmt.Errorf("%w: release v%s has no binary for %s/%s", ErrUpdate, version, goos, goarch)
	}
	if checksumsURL == "" {
		return releaseAsset{}, "", fmt.Errorf("%w: release v%s is missing checksums.txt", ErrUpdate, version)
	}
	return *asset, checksumsURL, nil
}

func verifyChecksum(checksums []byte, assetName string, data []byte) error {
	want := ""
	for _, line := range strings.Split(string(checksums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && (fields[1] == assetName || strings.TrimPrefix(fields[1], "*") == assetName) {
			want = fields[0]
			break
		}
	}
	if want == "" {
		return fmt.Errorf("%w: no checksum published for %s", ErrUpdate, assetName)
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), want) {
		return fmt.Errorf("%w: checksum mismatch for %s", ErrUpdate, assetName)
	}
	return nil
}

func extractBinary(archiveName string, data []byte) ([]byte, error) {
	binaryName := "spring-create"
	if strings.HasSuffix(archiveName, ".zip") {
		binaryName += ".exe"
		return extractZip(data, binaryName)
	}
	if strings.HasSuffix(archiveName, ".tar.gz") {
		return extractTarGz(data, binaryName)
	}
	return nil, fmt.Errorf("%w: unsupported archive %q", ErrUpdate, archiveName)
}

func extractZip(data []byte, binaryName string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid zip archive: %v", ErrUpdate, err)
	}
	for _, file := range zr.File {
		if file.FileInfo().IsDir() || filepath.Base(file.Name) != binaryName {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("%w: cannot read %s: %v", ErrUpdate, file.Name, err)
		}
		binary, err := readLimited(rc, maxDownload)
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%w: cannot read %s: %v", ErrUpdate, file.Name, err)
		}
		return binary, nil
	}
	return nil, fmt.Errorf("%w: %s not found in archive", ErrUpdate, binaryName)
}

func extractTarGz(data []byte, binaryName string) ([]byte, error) {
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid gzip stream: %v", ErrUpdate, err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: invalid tar archive: %v", ErrUpdate, err)
		}
		if header.Typeflag != tar.TypeReg || filepath.Base(header.Name) != binaryName {
			continue
		}
		binary, err := readLimited(tr, maxDownload)
		if err != nil {
			return nil, fmt.Errorf("%w: cannot read %s: %v", ErrUpdate, header.Name, err)
		}
		return binary, nil
	}
	return nil, fmt.Errorf("%w: %s not found in archive", ErrUpdate, binaryName)
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("content exceeds %d bytes", limit)
	}
	return data, nil
}

// install replaces the executable at exePath with the new binary. The old
// binary is renamed to exePath+".old" first so the replacement works on
// Windows, where a running executable cannot be overwritten; the leftover
// ".old" file is removed on the next update run.
func install(exePath string, binary []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(exePath), ".spring-create-update-*")
	if err != nil {
		return fmt.Errorf("%w: cannot write to %s: %v", ErrUpdate, filepath.Dir(exePath), err)
	}
	tmpPath := tmp.Name()
	_, writeErr := tmp.Write(binary)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		os.Remove(tmpPath)
		if writeErr != nil {
			return fmt.Errorf("%w: cannot write update: %v", ErrUpdate, writeErr)
		}
		return fmt.Errorf("%w: cannot write update: %v", ErrUpdate, closeErr)
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("%w: cannot make update executable: %v", ErrUpdate, err)
	}
	backup := exePath + ".old"
	_ = os.Remove(backup)
	if err := os.Rename(exePath, backup); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("%w: cannot replace %s: %v", ErrUpdate, exePath, err)
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Rename(backup, exePath)
		os.Remove(tmpPath)
		return fmt.Errorf("%w: cannot move update into place: %v", ErrUpdate, err)
	}
	_ = os.Remove(backup)
	return nil
}
