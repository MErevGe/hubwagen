package workspace_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MErevGe/hubwagen/internal/workspace"
)

const testChecksum = "sha256:ed9a6aab3a24ed6fcea788a93f5c14edf91a7013986ba8dfa8471a5b60a8dc40"

func addFakePlugin(t *testing.T, ws *workspace.Workspace, name, version string) {
	t.Helper()

	fileName := name + "-" + version + ".tar.gz"
	if err := os.WriteFile(filepath.Join(ws.Dir, fileName), []byte("archive"), 0o644); err != nil {
		t.Fatal(err)
	}

	entry := workspace.Plugin{
		Name:        name,
		DisplayName: strings.ToUpper(name),
		Description: "desc",
		Version:     version,
		File:        fileName,
		Checksum:    testChecksum,
		Homepage:    "https://example.com/" + name,
		Source:      "official",
	}

	if err := ws.Add(entry); err != nil {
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

	entry := workspace.Plugin{
		Name:     "../evil",
		Version:  "1.0.0",
		File:     "../evil-1.0.0.tar.gz",
		Checksum: testChecksum,
	}

	if err := ws.Add(entry); err == nil {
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

func TestMergeIndexPreservesRemoteAndOverridesLocal(t *testing.T) {
	remote := workspace.Index{Plugins: []workspace.IndexEntry{
		{Name: "alpha", Version: "1.0.0", ArchiveURL: "https://n/repo/plugins/alpha/1.0.0/alpha-1.0.0.tar.gz", Checksum: testChecksum},
		{Name: "beta", Version: "2.0.0", ArchiveURL: "https://n/repo/plugins/beta/2.0.0/beta-2.0.0.tar.gz", Checksum: testChecksum},
	}}

	local := []workspace.Plugin{
		{Name: "beta", Version: "3.0.0", File: "beta-3.0.0.tar.gz", Checksum: testChecksum},   // override
		{Name: "gamma", Version: "1.0.0", File: "gamma-1.0.0.tar.gz", Checksum: testChecksum}, // new
	}

	merged, err := workspace.MergeIndex(remote, local, "https://n/repo")
	if err != nil {
		t.Fatal(err)
	}

	var index workspace.Index
	if err := json.Unmarshal(merged, &index); err != nil {
		t.Fatal(err)
	}

	byName := map[string]workspace.IndexEntry{}
	for _, e := range index.Plugins {
		byName[e.Name] = e
	}

	if len(byName) != 3 {
		t.Fatalf("expected 3 plugins (alpha, beta, gamma), got %d: %+v", len(byName), index.Plugins)
	}
	if byName["alpha"].Version != "1.0.0" {
		t.Errorf("remote-only alpha must be preserved, got %q", byName["alpha"].Version)
	}
	if byName["beta"].Version != "3.0.0" {
		t.Errorf("local beta must override remote, got %q", byName["beta"].Version)
	}
	if byName["gamma"].ArchiveURL != "https://n/repo/plugins/gamma/1.0.0/gamma-1.0.0.tar.gz" {
		t.Errorf("new gamma archiveUrl wrong: %q", byName["gamma"].ArchiveURL)
	}
}

func TestParseIndexEmpty(t *testing.T) {
	index, err := workspace.ParseIndex(nil)
	if err != nil || len(index.Plugins) != 0 {
		t.Fatalf("empty parse: %+v (%v)", index, err)
	}
}
