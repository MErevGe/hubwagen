package source_test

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

	"github.com/MErevGe/hubwagen/internal/source"
)

func TestNormalizeChecksum(t *testing.T) {
	valid := "ed9a6aab3a24ed6fcea788a93f5c14edf91a7013986ba8dfa8471a5b60a8dc40"

	for _, in := range []string{valid, "sha256:" + valid, "SHA256:" + valid} {
		got, err := source.NormalizeChecksum(in)
		if err != nil || got != valid {
			t.Errorf("NormalizeChecksum(%q) = %q, %v", in, got, err)
		}
	}

	for _, in := range []string{"", "md5:x", "sha256:zz"} {
		if _, err := source.NormalizeChecksum(in); err == nil {
			t.Errorf("NormalizeChecksum(%q): expected error", in)
		}
	}
}

func TestValidatePathComponent(t *testing.T) {
	for _, bad := range []string{"", "../x", "a/b", "a\\b", ".hidden", "x..y"} {
		if err := source.ValidatePathComponent(bad); err == nil {
			t.Errorf("ValidatePathComponent(%q): expected error", bad)
		}
	}

	for _, ok := range []string{"flux", "cluster-api", "headlamp_flux", "1.2.3-beta"} {
		if err := source.ValidatePathComponent(ok); err != nil {
			t.Errorf("ValidatePathComponent(%q): unexpected error %v", ok, err)
		}
	}
}

func TestDownloadVerifiesChecksum(t *testing.T) {
	content := []byte("plugin archive content")
	sum := sha256.Sum256(content)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(content)
	}))

	defer server.Close()

	dir := t.TempDir()

	good := source.Version{Version: "1.0.0", ArchiveURL: server.URL, Checksum: "sha256:" + hex.EncodeToString(sum[:])}

	result, err := source.Download(context.Background(), "my-plugin", good, dir)
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	if result.FileName != "my-plugin-1.0.0.tar.gz" {
		t.Fatalf("file name: %q", result.FileName)
	}

	data, _ := os.ReadFile(filepath.Join(dir, result.FileName))
	if string(data) != string(content) {
		t.Fatal("content mismatch")
	}

	bad := source.Version{Version: "2.0.0", ArchiveURL: server.URL, Checksum: "sha256:" + hex.EncodeToString(make([]byte, 32))}
	if _, err := source.Download(context.Background(), "my-plugin", bad, t.TempDir()); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
}

func TestDownloadRejectsUnsafeName(t *testing.T) {
	v := source.Version{Version: "1.0.0", ArchiveURL: "https://x"}
	if _, err := source.Download(context.Background(), "../evil", v, t.TempDir()); err == nil {
		t.Fatal("expected unsafe name error")
	}
}

// newOfficialServer serves a fake GitHub releases API and returns a source
// pointed at it plus the plugin archive checksum.
func officialReleasesJSON(archiveURL, digest string) string {
	return fmt.Sprintf(`[
	  {"tag_name": "flux-0.6.0", "assets": [{"name": "headlamp-k8s-flux-0.6.0.tar.gz", "browser_download_url": %q, "digest": %q}]},
	  {"tag_name": "flux-0.5.0", "assets": [{"name": "headlamp-k8s-flux-0.5.0.tar.gz", "browser_download_url": "https://x/f5.tar.gz", "digest": %q}]},
	  {"tag_name": "cluster-api-0.2.0-beta", "assets": [{"name": "cluster-api-0.2.0-beta.tar.gz", "browser_download_url": "https://x/ca.tar.gz", "digest": %q}]},
	  {"tag_name": "v0.1.4", "assets": []}
	]`, archiveURL, digest, digest, digest)
}

func TestOfficialGroupsReleasesByPlugin(t *testing.T) {
	digest := "sha256:ed9a6aab3a24ed6fcea788a93f5c14edf91a7013986ba8dfa8471a5b60a8dc40"
	mux := http.NewServeMux()
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(officialReleasesJSON("https://x/flux.tar.gz", digest)))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
	server := httptest.NewServer(mux)

	defer server.Close()

	src := source.NewOfficialWithAPI(server.URL)

	plugins, err := src.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}

	byName := map[string]source.Plugin{}
	for _, p := range plugins {
		byName[p.Name] = p
	}

	if len(byName) != 2 {
		t.Fatalf("expected flux and cluster-api, got %d: %v", len(byName), plugins)
	}

	flux := byName["flux"]
	if len(flux.Versions) != 2 || flux.Latest().Version != "0.6.0" {
		t.Fatalf("flux versions wrong: %+v", flux.Versions)
	}
	if flux.Latest().Checksum != digest {
		t.Errorf("flux checksum: %q", flux.Latest().Checksum)
	}

	versions, err := src.ListVersions(context.Background(), "flux")
	if err != nil || len(versions) != 2 || versions[0] != "0.6.0" {
		t.Fatalf("ListVersions flux: %v (%v)", versions, err)
	}

	resolved, err := src.Resolve(context.Background(), "flux", "0.6.0")
	if err != nil || resolved.ArchiveURL != "https://x/flux.tar.gz" {
		t.Fatalf("resolve flux: %+v (%v)", resolved, err)
	}

	// A query filters client-side.
	filtered, _ := src.List(context.Background(), "cluster")
	if len(filtered) != 1 || filtered[0].Name != "cluster-api" {
		t.Fatalf("filter failed: %+v", filtered)
	}
}

func TestArtifactHubListAndResolve(t *testing.T) {
	digest := "sha256:ed9a6aab3a24ed6fcea788a93f5c14edf91a7013986ba8dfa8471a5b60a8dc40"
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/packages/search", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("kind") != "21" {
			t.Errorf("kind = %q", r.URL.Query().Get("kind"))
		}
		_, _ = w.Write([]byte(`{"packages": [{
			"name": "headlamp_flux", "normalized_name": "headlamp_flux", "display_name": "Flux",
			"description": "GitOps", "version": "0.6.0", "repository": {"name": "flux-repo"}}]}`))
	})
	mux.HandleFunc("/api/v1/packages/headlamp/flux-repo/headlamp_flux", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"normalized_name": "headlamp_flux", "version": "0.6.0",
			"available_versions": [{"version": "0.6.0"}, {"version": "0.5.0"}]}`))
	})
	mux.HandleFunc("/api/v1/packages/headlamp/flux-repo/headlamp_flux/0.6.0", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"normalized_name": "headlamp_flux", "version": "0.6.0",
			"data": {"headlamp/plugin/archive-url": "https://x/flux.tar.gz",
			"headlamp/plugin/archive-checksum": %q}}`, digest)
	})
	server := httptest.NewServer(mux)

	defer server.Close()

	src := source.NewArtifactHub(server.URL)

	plugins, err := src.List(context.Background(), "flux")
	if err != nil || len(plugins) != 1 || plugins[0].Name != "headlamp_flux" {
		t.Fatalf("list: %+v (%v)", plugins, err)
	}

	versions, err := src.ListVersions(context.Background(), "headlamp_flux")
	if err != nil || len(versions) != 2 {
		t.Fatalf("versions: %v (%v)", versions, err)
	}

	resolved, err := src.Resolve(context.Background(), "headlamp_flux", "0.6.0")
	if err != nil || resolved.ArchiveURL != "https://x/flux.tar.gz" || resolved.Checksum != digest {
		t.Fatalf("resolve: %+v (%v)", resolved, err)
	}
}
