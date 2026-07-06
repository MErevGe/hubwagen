package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestIsNewer(t *testing.T) {
	cases := []struct {
		candidate, current string
		want               bool
	}{
		{"v0.2.0", "v0.1.10", true},
		{"v0.1.11", "v0.1.10", true},
		{"v1.0.0", "v0.9.9", true},
		{"v0.1.10", "v0.1.10", false},
		{"v0.1.9", "v0.1.10", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.2.0", "v0.2.0-beta", true},  // release beats pre-release
		{"v0.2.0-beta", "v0.2.0", false}, // pre-release loses to release
		{"0.2.0", "0.1.0", true},         // tolerate missing v
	}

	for _, c := range cases {
		if got := isNewer(c.candidate, c.current); got != c.want {
			t.Errorf("isNewer(%q, %q) = %v, want %v", c.candidate, c.current, got, c.want)
		}
	}
}

// makeZip builds a zip containing hubwagen.exe with the given content.
func makeZip(t *testing.T, content []byte) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	w, err := zw.Create("hubwagen.exe")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

// makeTarGz builds a tar.gz containing hubwagen with the given content.
func makeTarGz(t *testing.T, content []byte) []byte {
	t.Helper()

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	if err := tw.WriteHeader(&tar.Header{Name: "hubwagen", Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}

	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}

	tw.Close()
	gw.Close()

	return buf.Bytes()
}

func TestCheckFindsNewerReleaseForPlatform(t *testing.T) {
	wanted, ok := assetName()
	if !ok {
		t.Skipf("unsupported platform %s/%s", runtime.GOOS, runtime.GOARCH)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name": "v0.2.0", "assets": [
			{"name": %q, "browser_download_url": "https://x/asset", "digest": "sha256:abc"}
		]}`, wanted)
	}))

	defer server.Close()

	client := &Client{APIURL: server.URL, HTTPClient: server.Client()}

	release, err := client.Check(context.Background(), "v0.1.10")
	if err != nil {
		t.Fatal(err)
	}

	if release == nil || release.Version != "v0.2.0" || release.AssetName != wanted {
		t.Fatalf("unexpected release: %+v", release)
	}

	// Up-to-date and dev builds must not report an update.
	if rel, _ := client.Check(context.Background(), "v0.2.0"); rel != nil {
		t.Error("same version should not update")
	}

	if rel, _ := client.Check(context.Background(), "dev"); rel != nil {
		t.Error("dev build should not update")
	}
}

func TestDownloadExtractsAndVerifies(t *testing.T) {
	content := []byte("new hubwagen binary")
	sum := sha256.Sum256(nil) // placeholder, set per case below

	var archive []byte
	if runtime.GOOS == "windows" {
		archive = makeZip(t, content)
	} else {
		archive = makeTarGz(t, content)
	}

	sum = sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))

	defer server.Close()

	client := &Client{APIURL: "", HTTPClient: server.Client()}

	name := "hubwagen-linux-amd64.tar.gz"
	if runtime.GOOS == "windows" {
		name = "hubwagen-windows-amd64.zip"
	}

	rel := &Release{
		Version:   "v0.2.0",
		AssetURL:  server.URL,
		AssetName: name,
		Checksum:  "sha256:" + hex.EncodeToString(sum[:]),
	}

	binary, err := client.Download(context.Background(), rel)
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	if string(binary) != string(content) {
		t.Fatalf("extracted binary mismatch: %q", binary)
	}

	// A wrong checksum must fail.
	rel.Checksum = "sha256:" + hex.EncodeToString(make([]byte, 32))
	if _, err := client.Download(context.Background(), rel); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
}

func TestApplyReplacesTargetFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "hubwagen-bin")

	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Apply([]byte("brand new binary"), target); err != nil {
		t.Fatalf("apply: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil || string(got) != "brand new binary" {
		t.Fatalf("target after apply: %q (%v)", got, err)
	}
}
