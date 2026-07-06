package nexus_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/MErevGe/hubwagen/internal/nexus"
)

func newNexusStub(t *testing.T, uploads map[string][]byte) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()

	mux.HandleFunc("/service/rest/v1/status", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/service/rest/v1/assets", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("repository") != "headlamp-plugins" {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		io.WriteString(w, `{"items": []}`)
	})

	mux.HandleFunc("/repository/headlamp-plugins/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		user, pass, ok := r.BasicAuth()
		if !ok || user != "jan" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		body, _ := io.ReadAll(r.Body)
		uploads[r.URL.Path] = body
		w.WriteHeader(http.StatusCreated)
	})

	return httptest.NewServer(mux)
}

func TestTestConnection(t *testing.T) {
	server := newNexusStub(t, map[string][]byte{})
	defer server.Close()

	client, err := nexus.NewClient(server.URL, "headlamp-plugins", "jan", "secret", true)
	if err != nil {
		t.Fatal(err)
	}

	if err := client.TestConnection(context.Background()); err != nil {
		t.Fatalf("expected success, got %v", err)
	}

	wrongRepo, _ := nexus.NewClient(server.URL, "does-not-exist", "jan", "secret", true)
	if err := wrongRepo.TestConnection(context.Background()); err == nil {
		t.Fatal("expected error for unknown repository")
	}
}

func TestUploadFileAndBytes(t *testing.T) {
	uploads := map[string][]byte{}
	server := newNexusStub(t, uploads)
	defer server.Close()

	client, err := nexus.NewClient(server.URL+"/", "headlamp-plugins", "jan", "secret", true)
	if err != nil {
		t.Fatal(err)
	}

	localFile := filepath.Join(t.TempDir(), "plugin.tar.gz")
	if err := os.WriteFile(localFile, []byte("archive-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	if err := client.UploadFile(ctx, localFile, "plugins/p/1.0.0/plugin.tar.gz"); err != nil {
		t.Fatalf("upload file: %v", err)
	}

	if err := client.UploadBytes(ctx, []byte(`{"plugins":[]}`), "index.json"); err != nil {
		t.Fatalf("upload bytes: %v", err)
	}

	if string(uploads["/repository/headlamp-plugins/plugins/p/1.0.0/plugin.tar.gz"]) != "archive-bytes" {
		t.Fatalf("archive upload missing or wrong: %v", uploads)
	}

	if string(uploads["/repository/headlamp-plugins/index.json"]) != `{"plugins":[]}` {
		t.Fatalf("index upload missing or wrong: %v", uploads)
	}
}

func TestUploadReportsAuthError(t *testing.T) {
	server := newNexusStub(t, map[string][]byte{})
	defer server.Close()

	client, err := nexus.NewClient(server.URL, "headlamp-plugins", "jan", "wrong-password", true)
	if err != nil {
		t.Fatal(err)
	}

	err = client.UploadBytes(context.Background(), []byte("x"), "index.json")
	if err == nil {
		t.Fatal("expected auth error")
	}
}

func TestNewClientValidatesURL(t *testing.T) {
	for _, bad := range []string{"", "ftp://x", "not a url"} {
		if _, err := nexus.NewClient(bad, "repo", "", "", true); err == nil {
			t.Errorf("NewClient(%q): expected error", bad)
		}
	}

	if _, err := nexus.NewClient("https://nexus.example.com", "", "", "", true); err == nil {
		t.Error("expected error for empty repository")
	}
}

func TestNewClientRefusesPlainHTTPWithoutOptIn(t *testing.T) {
	if _, err := nexus.NewClient("http://nexus.example.com", "repo", "u", "p", false); err == nil {
		t.Fatal("expected error for http without opt-in")
	}

	if _, err := nexus.NewClient("http://nexus.example.com", "repo", "u", "p", true); err != nil {
		t.Fatalf("http with opt-in should work: %v", err)
	}

	if _, err := nexus.NewClient("https://nexus.example.com", "repo", "u", "p", false); err != nil {
		t.Fatalf("https must not need the opt-in: %v", err)
	}
}

func TestFetchIndexAndExists(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/service/rest/v1/status", func(w http.ResponseWriter, _ *http.Request) {})
	mux.HandleFunc("/repository/headlamp-plugins/index.json", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"plugins": [{"name": "x"}]}`)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	})
	mux.HandleFunc("/repository/headlamp-plugins/plugins/present/1.0.0/present-1.0.0.tar.gz",
		func(w http.ResponseWriter, _ *http.Request) {})
	// Everything else 404s (e.g. the missing archive and a missing index).
	server := httptest.NewServer(mux)
	defer server.Close()

	client, err := nexus.NewClient(server.URL, "headlamp-plugins", "", "", true)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	index, err := client.FetchIndex(ctx)
	if err != nil || string(index) != `{"plugins": [{"name": "x"}]}` {
		t.Fatalf("fetch index: %q (%v)", index, err)
	}

	exists, err := client.Exists(ctx, "plugins/present/1.0.0/present-1.0.0.tar.gz")
	if err != nil || !exists {
		t.Fatalf("present archive: exists=%v err=%v", exists, err)
	}

	missing, err := client.Exists(ctx, "plugins/absent/1.0.0/absent-1.0.0.tar.gz")
	if err != nil || missing {
		t.Fatalf("absent archive: exists=%v err=%v", missing, err)
	}
}

func TestFetchIndexMissingReturnsNil(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client, _ := nexus.NewClient(server.URL, "headlamp-plugins", "", "", true)

	index, err := client.FetchIndex(context.Background())
	if err != nil || index != nil {
		t.Fatalf("missing index should be nil,nil; got %q (%v)", index, err)
	}
}
