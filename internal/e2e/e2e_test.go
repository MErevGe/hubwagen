//go:build e2e

// End-to-end test against the real official plugins repo (GitHub) and a real
// Nexus instance. Run with:
//
//	go test -tags e2e ./internal/e2e -v \
//	  -nexus-url=http://nexus:8081 -nexus-repo=headlamp-plugins \
//	  -nexus-user=user -nexus-pass=secret
package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"io"
	"net/http"
	"testing"

	"github.com/MErevGe/hubwagen/internal/nexus"
	"github.com/MErevGe/hubwagen/internal/source"
	"github.com/MErevGe/hubwagen/internal/workspace"
)

var (
	nexusURL  = flag.String("nexus-url", "", "Nexus base URL")
	nexusRepo = flag.String("nexus-repo", "headlamp-plugins", "raw hosted repository")
	nexusUser = flag.String("nexus-user", "", "Nexus username")
	nexusPass = flag.String("nexus-pass", "", "Nexus password")
)

// downloadFirst downloads one plugin from the official source into a fresh
// workspace and returns the workspace and the downloaded plugin.
func downloadFirst(t *testing.T, src *source.Official, pluginName string) (*workspace.Workspace, workspace.Plugin) {
	t.Helper()
	ctx := context.Background()

	plugins, err := src.List(ctx, pluginName)
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	var chosen source.Plugin
	for _, p := range plugins {
		if p.Name == pluginName {
			chosen = p
		}
	}
	if chosen.Name == "" {
		t.Fatalf("plugin %q not found among %d results", pluginName, len(plugins))
	}

	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	version := chosen.Latest()
	result, err := source.Download(ctx, chosen.Name, version, ws.Dir)
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	entry := workspace.Plugin{
		Name:     chosen.Name,
		Version:  version.Version,
		File:     result.FileName,
		Checksum: result.Checksum,
		Homepage: chosen.Homepage,
		Source:   src.ID(),
	}
	if err := ws.Add(entry); err != nil {
		t.Fatal(err)
	}

	return ws, entry
}

// syncPush replicates the UI's sync-before-push: fetch remote index, upload
// missing archives, upload the merged index.
func syncPush(t *testing.T, client *nexus.Client, ws *workspace.Workspace, plugins []workspace.Plugin) {
	t.Helper()
	ctx := context.Background()

	remoteBytes, err := client.FetchIndex(ctx)
	if err != nil {
		t.Fatalf("fetch index: %v", err)
	}

	remote, err := workspace.ParseIndex(remoteBytes)
	if err != nil {
		t.Fatal(err)
	}

	for _, p := range plugins {
		remotePath := workspace.RemotePath(p)

		exists, err := client.Exists(ctx, remotePath)
		if err != nil {
			t.Fatalf("exists: %v", err)
		}
		if exists {
			continue
		}
		f, err := ws.OpenArchive(p)
		if err != nil {
			t.Fatalf("open archive: %v", err)
		}
		info, _ := f.Stat()
		if err := client.Upload(ctx, f, info.Size(), remotePath); err != nil {
			f.Close()
			t.Fatalf("upload archive: %v", err)
		}
		f.Close()
	}

	merged, err := workspace.MergeIndex(remote, plugins, client.RepositoryURL())
	if err != nil {
		t.Fatal(err)
	}
	if err := client.UploadBytes(ctx, merged, "index.json"); err != nil {
		t.Fatalf("upload index: %v", err)
	}
}

func TestOfficialToNexusWithConcurrentSync(t *testing.T) {
	if *nexusURL == "" {
		t.Skip("no -nexus-url given")
	}

	src := source.NewOfficial()

	client, err := nexus.NewClient(*nexusURL, *nexusRepo, *nexusUser, *nexusPass, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.TestConnection(context.Background()); err != nil {
		t.Fatalf("nexus connection: %v", err)
	}

	// User A downloads flux and pushes.
	wsA, fluxPlugin := downloadFirst(t, src, "flux")
	syncPush(t, client, wsA, []workspace.Plugin{fluxPlugin})

	// User B — a separate workspace, unaware of A — downloads prometheus and
	// pushes. Sync-before-push must keep flux in the index.
	wsB, promPlugin := downloadFirst(t, src, "prometheus")
	syncPush(t, client, wsB, []workspace.Plugin{promPlugin})

	// The served index must now contain BOTH plugins.
	indexBytes := fetchAnonymously(t, client.RepositoryURL()+"/index.json")
	index, err := workspace.ParseIndex(indexBytes)
	if err != nil {
		t.Fatal(err)
	}

	names := map[string]workspace.IndexEntry{}
	for _, e := range index.Plugins {
		names[e.Name] = e
	}
	if _, ok := names["flux"]; !ok {
		t.Error("flux was clobbered by the concurrent push")
	}
	if _, ok := names["prometheus"]; !ok {
		t.Error("prometheus missing from the index")
	}

	// The served flux archive must match its recorded checksum.
	archive := fetchAnonymously(t, names["flux"].ArchiveURL)
	wantSum, err := source.NormalizeChecksum(names["flux"].Checksum)
	if err != nil {
		t.Fatal(err)
	}
	gotSum := sha256.Sum256(archive)
	if hex.EncodeToString(gotSum[:]) != wantSum {
		t.Fatal("served flux archive checksum mismatch")
	}

	t.Logf("index served with %d plugins including flux and prometheus", len(index.Plugins))
}

func fetchAnonymously(t *testing.T, url string) []byte {
	t.Helper()

	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d", url, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return body
}
