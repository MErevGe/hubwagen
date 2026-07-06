package workspace_test

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/MErevGe/hubwagen/internal/workspace"
)

func TestExportImportRoundTrip(t *testing.T) {
	src, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	addFakePlugin(t, src, "alpha-plugin", "1.0.0")
	addFakePlugin(t, src, "alpha-plugin", "2.0.0")
	addFakePlugin(t, src, "beta-plugin", "1.0.0")

	var buf bytes.Buffer
	if err := src.Export(&buf, []byte(`{"plugins":[]}`)); err != nil {
		t.Fatalf("export: %v", err)
	}

	dst, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	added, err := dst.Import(&buf)
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	if added != 3 {
		t.Fatalf("expected 3 imported plugin versions, got %d", added)
	}

	plugins, _ := dst.Plugins()
	if len(plugins) != 3 {
		t.Fatalf("expected 3 plugins in destination, got %+v", plugins)
	}
}

func TestImportRejectsTamperedArchive(t *testing.T) {
	// A bundle whose metadata declares testChecksum for alpha-plugin but whose
	// archive body does not match must be skipped rather than imported.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	metaEntry, err := zw.Create("hubwagen.json")
	if err != nil {
		t.Fatal(err)
	}

	metadata := `{"plugins":[{"name":"alpha-plugin","version":"1.0.0",` +
		`"file":"alpha-plugin-1.0.0.tar.gz","checksum":"` + testChecksum + `"}]}`
	if _, err := metaEntry.Write([]byte(metadata)); err != nil {
		t.Fatal(err)
	}

	archiveEntry, err := zw.Create("alpha-plugin-1.0.0.tar.gz")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := archiveEntry.Write([]byte("tampered")); err != nil {
		t.Fatal(err)
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	dst, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	added, err := dst.Import(&buf)
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	if added != 0 {
		t.Fatalf("tampered archive must be skipped, imported %d", added)
	}
}
