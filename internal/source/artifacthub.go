package source

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

const (
	artifactHubDefaultURL = "https://artifacthub.io"
	headlampKind          = "21"
	artifactHubListLimit  = 60
)

// ArtifactHub browses Headlamp plugins on an Artifact Hub instance.
type ArtifactHub struct {
	baseURL string
	client  *http.Client

	mu    sync.Mutex
	repos map[string]string // plugin name -> repository name, cached from List
}

// NewArtifactHub creates an Artifact Hub source. An empty URL uses artifacthub.io.
func NewArtifactHub(baseURL string) *ArtifactHub {
	if baseURL == "" {
		baseURL = artifactHubDefaultURL
	}

	return &ArtifactHub{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		client:  &http.Client{Timeout: httpTimeout},
		repos:   map[string]string{},
	}
}

func (a *ArtifactHub) ID() string    { return "artifacthub" }
func (a *ArtifactHub) Label() string { return "Artifact Hub" }

type artifactHubPackage struct {
	Name           string `json:"name"`
	NormalizedName string `json:"normalized_name"`
	DisplayName    string `json:"display_name"`
	Description    string `json:"description"`
	Version        string `json:"version"`
	LogoImageID    string `json:"logo_image_id"`
	HomeURL        string `json:"home_url"`
	Repository     struct {
		Name string `json:"name"`
	} `json:"repository"`
	AvailableVersions []struct {
		Version string `json:"version"`
	} `json:"available_versions"`
	Data map[string]any `json:"data"`
}

func (a *ArtifactHub) rememberRepo(name, repo string) {
	a.mu.Lock()
	a.repos[name] = repo
	a.mu.Unlock()
}

func (a *ArtifactHub) repoFor(name string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	repo, ok := a.repos[name]

	return repo, ok
}

// List searches Artifact Hub. Each plugin carries only its latest version;
// call ListVersions for the full list.
func (a *ArtifactHub) List(ctx context.Context, query string) ([]Plugin, error) {
	searchURL := fmt.Sprintf("%s/api/v1/packages/search?kind=%s&limit=%d&offset=0&facets=false",
		a.baseURL, headlampKind, artifactHubListLimit)
	if query != "" {
		searchURL += "&ts_query_web=" + url.QueryEscape(query)
	}

	var result struct {
		Packages []artifactHubPackage `json:"packages"`
	}

	if err := getJSON(ctx, a.client, searchURL, &result); err != nil {
		return nil, err
	}

	plugins := make([]Plugin, 0, len(result.Packages))

	for _, pkg := range result.Packages {
		name := pkg.NormalizedName
		if name == "" {
			name = pkg.Name
		}

		a.rememberRepo(name, pkg.Repository.Name)

		plugin := Plugin{
			Name:        name,
			DisplayName: pkg.DisplayName,
			Description: pkg.Description,
			Homepage: fmt.Sprintf("%s/packages/headlamp/%s/%s",
				a.baseURL, pkg.Repository.Name, name),
			Versions: []Version{{Version: pkg.Version}},
		}
		if pkg.LogoImageID != "" {
			plugin.LogoURL = a.baseURL + "/image/" + pkg.LogoImageID
		}

		plugins = append(plugins, plugin)
	}

	return plugins, nil
}

func (a *ArtifactHub) detail(ctx context.Context, pluginName, version string) (*artifactHubPackage, error) {
	repo, ok := a.repoFor(pluginName)
	if !ok {
		return nil, fmt.Errorf("unknown plugin %q; list the catalog first", pluginName)
	}

	detailURL := fmt.Sprintf("%s/api/v1/packages/headlamp/%s/%s",
		a.baseURL, url.PathEscape(repo), url.PathEscape(pluginName))
	if version != "" {
		detailURL += "/" + url.PathEscape(version)
	}

	var pkg artifactHubPackage
	if err := getJSON(ctx, a.client, detailURL, &pkg); err != nil {
		return nil, err
	}

	return &pkg, nil
}

// ListVersions returns all available version strings, newest first.
func (a *ArtifactHub) ListVersions(ctx context.Context, pluginName string) ([]string, error) {
	pkg, err := a.detail(ctx, pluginName, "")
	if err != nil {
		return nil, err
	}

	versions := make([]string, 0, len(pkg.AvailableVersions))
	for _, v := range pkg.AvailableVersions {
		versions = append(versions, v.Version)
	}

	if len(versions) == 0 {
		versions = append(versions, pkg.Version)
	}

	return versions, nil
}

// Resolve fetches the archive URL and checksum for a specific version.
func (a *ArtifactHub) Resolve(ctx context.Context, pluginName, version string) (Version, error) {
	pkg, err := a.detail(ctx, pluginName, version)
	if err != nil {
		return Version{}, err
	}

	archiveURL, _ := pkg.Data["headlamp/plugin/archive-url"].(string)
	checksum, _ := pkg.Data["headlamp/plugin/archive-checksum"].(string)

	if archiveURL == "" || checksum == "" {
		return Version{}, fmt.Errorf("plugin %q has no archive-url/archive-checksum metadata", pluginName)
	}

	normalized, err := NormalizeChecksum(checksum)
	if err != nil {
		return Version{}, err
	}

	return Version{
		Version:    pkg.Version,
		ArchiveURL: archiveURL,
		Checksum:   "sha256:" + normalized,
	}, nil
}
