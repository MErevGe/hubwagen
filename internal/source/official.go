package source

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const (
	officialRepo       = "headlamp-k8s/plugins"
	officialAPIBase    = "https://api.github.com/repos/headlamp-k8s/plugins"
	officialReleaseCap = 500
)

// tagRe splits a release tag "<name>-<version>" where the version starts with
// a semver core, e.g. "cluster-api-0.2.0-beta" -> name "cluster-api".
var tagRe = regexp.MustCompile(`^(.+?)-(\d+\.\d+\.\d+.*)$`)

// Official browses the official headlamp-k8s/plugins GitHub releases, where
// each plugin version is a release with a prebuilt .tar.gz asset.
type Official struct {
	apiBase string
	client  *http.Client

	mu    sync.Mutex
	cache map[string]Plugin // by plugin name, filled by List
}

// NewOfficial creates a source for the official plugins repository.
func NewOfficial() *Official {
	return NewOfficialWithAPI(officialAPIBase)
}

// NewOfficialWithAPI creates a source against a custom GitHub API base URL,
// used in tests.
func NewOfficialWithAPI(apiBase string) *Official {
	return &Official{
		apiBase: apiBase,
		client:  &http.Client{Timeout: httpTimeout},
		cache:   map[string]Plugin{},
	}
}

func (o *Official) ID() string    { return "official" }
func (o *Official) Label() string { return "Official Headlamp plugins" }

type githubRelease struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	Assets  []struct {
		Name        string `json:"name"`
		DownloadURL string `json:"browser_download_url"`
		Digest      string `json:"digest"`
	} `json:"assets"`
}

// fetchReleases pages through the repository releases.
func (o *Official) fetchReleases(ctx context.Context) ([]githubRelease, error) {
	all := make([]githubRelease, 0, 128)

	for page := 1; len(all) < officialReleaseCap; page++ {
		var releases []githubRelease

		pageURL := fmt.Sprintf("%s/releases?per_page=100&page=%d", o.apiBase, page)
		if err := getJSON(ctx, o.client, pageURL, &releases); err != nil {
			return nil, err
		}

		all = append(all, releases...)

		if len(releases) < 100 {
			break
		}
	}

	return all, nil
}

// tarballAsset returns the URL and sha256 checksum of a release's .tar.gz.
func tarballAsset(release githubRelease) (archiveURL, checksum string, ok bool) {
	for _, asset := range release.Assets {
		if !strings.HasSuffix(asset.Name, ".tar.gz") {
			continue
		}

		checksum = ""
		if strings.HasPrefix(asset.Digest, "sha256:") {
			checksum = asset.Digest
		}

		return asset.DownloadURL, checksum, true
	}

	return "", "", false
}

// rebuild groups releases into plugins keyed by name, newest version first.
func (o *Official) rebuild(releases []githubRelease) map[string]Plugin {
	plugins := map[string]Plugin{}

	for _, release := range releases {
		match := tagRe.FindStringSubmatch(release.TagName)
		if match == nil {
			continue
		}

		name, version := match[1], match[2]
		if ValidatePathComponent(name) != nil || ValidatePathComponent(version) != nil {
			continue
		}

		archiveURL, checksum, ok := tarballAsset(release)
		if !ok {
			continue
		}

		plugin := plugins[name]
		plugin.Name = name

		if plugin.DisplayName == "" {
			plugin.DisplayName = displayName(name)
		}

		if plugin.Homepage == "" {
			plugin.Homepage = "https://github.com/" + officialRepo + "/releases/tag/" + release.TagName
		}

		plugin.Versions = append(plugin.Versions, Version{
			Version:    version,
			ArchiveURL: archiveURL,
			Checksum:   checksum,
		})
		plugins[name] = plugin
	}

	return plugins
}

// displayName turns "cluster-api" into "Cluster Api" for a friendlier label.
func displayName(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' })
	for i, word := range words {
		if word != "" {
			words[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}

	return strings.Join(words, " ")
}

// List fetches the releases and returns the plugins matching query.
func (o *Official) List(ctx context.Context, query string) ([]Plugin, error) {
	releases, err := o.fetchReleases(ctx)
	if err != nil {
		return nil, err
	}

	grouped := o.rebuild(releases)

	o.mu.Lock()
	o.cache = grouped
	o.mu.Unlock()

	plugins := make([]Plugin, 0, len(grouped))
	for _, plugin := range grouped {
		if matchesQuery(query, plugin.Name, plugin.DisplayName, plugin.Description) {
			plugins = append(plugins, plugin)
		}
	}

	sort.Slice(plugins, func(i, j int) bool { return plugins[i].Name < plugins[j].Name })

	return plugins, nil
}

func (o *Official) cached(pluginName string) (Plugin, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	plugin, ok := o.cache[pluginName]

	return plugin, ok
}

// ListVersions returns the cached version strings, newest first.
func (o *Official) ListVersions(_ context.Context, pluginName string) ([]string, error) {
	plugin, ok := o.cached(pluginName)
	if !ok {
		return nil, fmt.Errorf("unknown plugin %q; list the catalog first", pluginName)
	}

	versions := make([]string, 0, len(plugin.Versions))
	for _, v := range plugin.Versions {
		versions = append(versions, v.Version)
	}

	return versions, nil
}

// Resolve returns the cached downloadable version.
func (o *Official) Resolve(_ context.Context, pluginName, version string) (Version, error) {
	plugin, ok := o.cached(pluginName)
	if !ok {
		return Version{}, fmt.Errorf("unknown plugin %q; list the catalog first", pluginName)
	}

	for _, v := range plugin.Versions {
		if v.Version == version {
			return v, nil
		}
	}

	return Version{}, fmt.Errorf("plugin %q has no version %q", pluginName, version)
}
