package workspace_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MErevGe/hubwagen/internal/hub"
	"github.com/MErevGe/hubwagen/internal/workspace"
)

func addFakePlugin(t *testing.T, ws *workspace.Workspace, name, version string) {
	t.Helper()

	fileName := name + "-" + version + ".tar.gz"
	if err := os.WriteFile(filepath.Join(ws.Dir, fileName), []byte("archive"), 0o644); err != nil {
		t.Fatal(err)
	}

	release := &hub.Release{
		Package: hub.Package{
			Name:        name,
			DisplayName: strings.ToUpper(name),
			Description: "desc",
			Version:     version,
			HomeURL:     "https://example.com/" + name,
		},
		Checksum: "sha256:ed9a6aab3a24ed6fcea788a93f5c14edf91a7013986ba8dfa8471a5b60a8dc40",
	}

	if err := ws.Add(release, fileName); err != nil {
		t.Fatal(err)
	}
}

func TestAddListRemove(t *testing.T) {
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	addFakePlugin(t, ws, "beta-plugin", "2.0.0")
	addFakePlugin(t, ws, "alpha-plugin", "1.0.0")

	plugins, err := ws.Plugins()
	if err != nil {
		t.Fatal(err)
	}

	if len(plugins) != 2 || plugins[0].Name != "alpha-plugin" || plugins[1].Name != "beta-plugin" {
		t.Fatalf("unexpected plugins: %+v", plugins)
	}

	if err := ws.Remove("alpha-plugin"); err != nil {
		t.Fatal(err)
	}

	plugins, _ = ws.Plugins()
	if len(plugins) != 1 || plugins[0].Name != "beta-plugin" {
		t.Fatalf("unexpected plugins after remove: %+v", plugins)
	}

	if _, err := os.Stat(filepath.Join(ws.Dir, "alpha-plugin-1.0.0.tar.gz")); !os.IsNotExist(err) {
		t.Fatal("archive of removed plugin still exists")
	}
}

func TestAddReplacesOldVersion(t *testing.T) {
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	addFakePlugin(t, ws, "my-plugin", "1.0.0")
	addFakePlugin(t, ws, "my-plugin", "2.0.0")

	plugins, _ := ws.Plugins()
	if len(plugins) != 1 || plugins[0].Version != "2.0.0" {
		t.Fatalf("unexpected plugins: %+v", plugins)
	}

	if _, err := os.Stat(filepath.Join(ws.Dir, "my-plugin-1.0.0.tar.gz")); !os.IsNotExist(err) {
		t.Fatal("old archive still exists after version replace")
	}
}

func TestPluginsSkipsMissingFiles(t *testing.T) {
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	addFakePlugin(t, ws, "my-plugin", "1.0.0")
	os.Remove(filepath.Join(ws.Dir, "my-plugin-1.0.0.tar.gz"))

	plugins, err := ws.Plugins()
	if err != nil || len(plugins) != 0 {
		t.Fatalf("expected no plugins, got %+v (%v)", plugins, err)
	}
}

func TestBuildIndex(t *testing.T) {
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	addFakePlugin(t, ws, "my-plugin", "1.0.0")

	plugins, _ := ws.Plugins()

	content, err := workspace.BuildIndex(plugins, "https://nexus.example.com/repository/headlamp-plugins/")
	if err != nil {
		t.Fatal(err)
	}

	var index workspace.Index
	if err := json.Unmarshal(content, &index); err != nil {
		t.Fatal(err)
	}

	if len(index.Plugins) != 1 {
		t.Fatalf("unexpected index: %+v", index)
	}

	entry := index.Plugins[0]
	wantURL := "https://nexus.example.com/repository/headlamp-plugins/plugins/my-plugin/1.0.0/my-plugin-1.0.0.tar.gz"

	if entry.ArchiveURL != wantURL {
		t.Fatalf("archiveUrl = %q, want %q", entry.ArchiveURL, wantURL)
	}

	if entry.Checksum == "" || entry.Version != "1.0.0" {
		t.Fatalf("incomplete entry: %+v", entry)
	}
}

func TestAddRejectsUnsafeEntries(t *testing.T) {
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	release := &hub.Release{
		Package:  hub.Package{Name: "../evil", Version: "1.0.0"},
		Checksum: "sha256:ed9a6aab3a24ed6fcea788a93f5c14edf91a7013986ba8dfa8471a5b60a8dc40",
	}

	if err := ws.Add(release, "../evil-1.0.0.tar.gz"); err == nil {
		t.Fatal("expected error for unsafe entry")
	}
}

func TestPluginsSkipsTamperedMetadata(t *testing.T) {
	dir := t.TempDir()
	metadata := `{"plugins": [{"name": "../evil", "version": "1.0.0", "file": "../../evil.tar.gz", "checksum": "x"}]}`

	if err := os.WriteFile(filepath.Join(dir, "hubwagen.json"), []byte(metadata), 0o644); err != nil {
		t.Fatal(err)
	}

	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	plugins, err := ws.Plugins()
	if err != nil || len(plugins) != 0 {
		t.Fatalf("tampered entry must be skipped, got %+v (%v)", plugins, err)
	}
}
