package hub_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/MErevGe/hubwagen/internal/hub"
)

func newTestServer(t *testing.T, archive []byte) *httptest.Server {
	t.Helper()

	sum := sha256.Sum256(archive)
	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/packages/search", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("kind"); got != "21" {
			t.Errorf("expected kind=21, got %q", got)
		}

		fmt.Fprint(w, `{"packages": [{
			"name": "my_plugin", "normalized_name": "my_plugin", "display_name": "My Plugin",
			"description": "Does things", "version": "1.2.3",
			"repository": {"name": "my-repo"}
		}]}`)
	})

	mux.HandleFunc("/api/v1/packages/headlamp/my-repo/my_plugin", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{
			"normalized_name": "my_plugin", "version": "1.2.3",
			"repository": {"name": "my-repo"},
			"data": {
				"headlamp/plugin/archive-url": "SERVER/files/my_plugin.tar.gz",
				"headlamp/plugin/archive-checksum": "SHA256:%s"
			}
		}`, hex.EncodeToString(sum[:]))
	})

	mux.HandleFunc("/files/my_plugin.tar.gz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write(archive)
	})

	return httptest.NewServer(mux)
}

func TestSearchResolveDownload(t *testing.T) {
	archive := []byte("fake tar.gz content")
	server := newTestServer(t, archive)
	defer server.Close()

	client := hub.NewClient(server.URL)
	ctx := context.Background()

	packages, err := client.Search(ctx, "my", 0, 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	if len(packages) != 1 || packages[0].Name != "my_plugin" || packages[0].RepoName != "my-repo" {
		t.Fatalf("unexpected search result: %+v", packages)
	}

	release, err := client.Resolve(ctx, "my-repo", "my_plugin")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}

	// The test package metadata cannot know the server URL in advance.
	release.ArchiveURL = server.URL + "/files/my_plugin.tar.gz"

	dir := t.TempDir()

	fileName, err := client.Download(ctx, release, dir)
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	if fileName != "my_plugin-1.2.3.tar.gz" {
		t.Fatalf("unexpected file name %q", fileName)
	}

	content, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil || string(content) != string(archive) {
		t.Fatalf("archive content mismatch: %v", err)
	}
}

func TestDownloadRejectsChecksumMismatch(t *testing.T) {
	server := newTestServer(t, []byte("real content"))
	defer server.Close()

	client := hub.NewClient(server.URL)

	release := &hub.Release{
		Package:    hub.Package{Name: "my_plugin", Version: "1.2.3"},
		ArchiveURL: server.URL + "/files/my_plugin.tar.gz",
		Checksum:   "sha256:" + hex.EncodeToString(make([]byte, 32)),
	}

	dir := t.TempDir()

	if _, err := client.Download(context.Background(), release, dir); err == nil {
		t.Fatal("expected checksum error")
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("expected empty dir after failed download, got %v", entries)
	}
}

func TestNormalizeChecksum(t *testing.T) {
	valid := "ed9a6aab3a24ed6fcea788a93f5c14edf91a7013986ba8dfa8471a5b60a8dc40"

	for _, input := range []string{valid, "sha256:" + valid, "SHA256:" + valid} {
		got, err := hub.NormalizeChecksum(input)
		if err != nil || got != valid {
			t.Errorf("NormalizeChecksum(%q) = %q, %v", input, got, err)
		}
	}

	for _, input := range []string{"", "md5:abc", "sha256:zz"} {
		if _, err := hub.NormalizeChecksum(input); err == nil {
			t.Errorf("NormalizeChecksum(%q): expected error", input)
		}
	}
}

func TestDownloadRejectsUnsafeNameAndVersion(t *testing.T) {
	client := hub.NewClient("")

	for _, release := range []*hub.Release{
		{Package: hub.Package{Name: "../evil", Version: "1.0.0"}},
		{Package: hub.Package{Name: "ok", Version: "../1.0.0"}},
		{Package: hub.Package{Name: "a\\b", Version: "1.0.0"}},
		{Package: hub.Package{Name: ".hidden", Version: "1.0.0"}},
	} {
		dir := t.TempDir()

		if _, err := client.Download(context.Background(), release, dir); err == nil {
			t.Errorf("Download with name=%q version=%q: expected error",
				release.Name, release.Version)
		}

		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("unexpected files written for %q", release.Name)
		}
	}
}
