//go:build e2e

// End-to-end test against the real Artifact Hub and a real Nexus instance.
// Run with:
//
//	go test -tags e2e ./internal/e2e -v \
//	  -nexus-url=http://nexus:8081 -nexus-repo=headlamp-plugins \
//	  -nexus-user=user -nexus-pass=secret
package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"testing"

	"github.com/MErevGe/hubwagen/internal/hub"
	"github.com/MErevGe/hubwagen/internal/nexus"
	"github.com/MErevGe/hubwagen/internal/workspace"
)

var (
	nexusURL  = flag.String("nexus-url", "", "Nexus base URL")
	nexusRepo = flag.String("nexus-repo", "headlamp-plugins", "raw hosted repository")
	nexusUser = flag.String("nexus-user", "", "Nexus username")
	nexusPass = flag.String("nexus-pass", "", "Nexus password")
)

func TestHubToNexusRoundTrip(t *testing.T) {
	if *nexusURL == "" {
		t.Skip("no -nexus-url given")
	}

	ctx := context.Background()

	// 1. Browse Artifact Hub and pick a real plugin.
	client := hub.NewClient("")

	packages, err := client.Search(ctx, "kubescape", 0, 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	if len(packages) == 0 {
		t.Fatal("no packages found on Artifact Hub")
	}

	pkg := packages[0]

	// 2. Resolve and download with checksum verification.
	release, err := client.Resolve(ctx, pkg.RepoName, pkg.Name)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}

	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	fileName, err := client.Download(ctx, release, ws.Dir)
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	if err := ws.Add(release, fileName); err != nil {
		t.Fatal(err)
	}

	// 3. Upload archive and generated index to the real Nexus.
	nexusClient, err := nexus.NewClient(*nexusURL, *nexusRepo, *nexusUser, *nexusPass, true)
	if err != nil {
		t.Fatal(err)
	}

	if err := nexusClient.TestConnection(ctx); err != nil {
		t.Fatalf("nexus connection: %v", err)
	}

	plugins, err := ws.Plugins()
	if err != nil || len(plugins) != 1 {
		t.Fatalf("workspace plugins: %+v (%v)", plugins, err)
	}

	plugin := plugins[0]

	if err := nexusClient.UploadFile(ctx, ws.ArchivePath(plugin), workspace.RemotePath(plugin)); err != nil {
		t.Fatalf("upload archive: %v", err)
	}

	index, err := workspace.BuildIndex(plugins, nexusClient.RepositoryURL())
	if err != nil {
		t.Fatal(err)
	}

	if err := nexusClient.UploadBytes(ctx, index, "index.json"); err != nil {
		t.Fatalf("upload index: %v", err)
	}

	// 4. Fetch everything back anonymously, exactly like the Headlamp
	// in-cluster plugin manager would.
	fetched := fetchAnonymously(t, nexusClient.RepositoryURL()+"/index.json")

	var parsed workspace.Index
	if err := json.Unmarshal(fetched, &parsed); err != nil {
		t.Fatalf("parsing served index: %v", err)
	}

	if len(parsed.Plugins) != 1 {
		t.Fatalf("served index has %d plugins", len(parsed.Plugins))
	}

	entry := parsed.Plugins[0]
	archive := fetchAnonymously(t, entry.ArchiveURL)

	wantSum, err := hub.NormalizeChecksum(entry.Checksum)
	if err != nil {
		t.Fatal(err)
	}

	gotSum := sha256.Sum256(archive)
	if hex.EncodeToString(gotSum[:]) != wantSum {
		t.Fatalf("served archive checksum mismatch")
	}

	t.Logf("round trip OK: %s %s served at %s (%d bytes)",
		entry.Name, entry.Version, entry.ArchiveURL, len(archive))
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
