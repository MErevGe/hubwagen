// Package source browses upstream Headlamp plugin sources (Artifact Hub and
// the official headlamp-k8s/plugins GitHub releases) and downloads their
// archives with checksum verification.
package source

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// Version is one downloadable version of a plugin. ArchiveURL and Checksum may
// be empty when only the version string is known; call Source.Resolve to fill
// them before downloading.
type Version struct {
	Version    string
	ArchiveURL string
	Checksum   string // "sha256:<hex>"
}

// Plugin is a plugin as listed by a source, with at least its latest version.
type Plugin struct {
	Name        string
	DisplayName string
	Description string
	Homepage    string
	LogoURL     string
	Versions    []Version // newest first, never empty
}

// Latest returns the newest version of the plugin.
func (p Plugin) Latest() Version {
	return p.Versions[0]
}

// Label returns the plugin's display name, falling back to its name.
func (p Plugin) Label() string {
	if p.DisplayName != "" {
		return p.DisplayName
	}

	return p.Name
}

// Source is one place plugins can be browsed and downloaded from.
type Source interface {
	// ID is a short stable identifier persisted with downloaded plugins.
	ID() string
	// Label is the human-readable source name.
	Label() string
	// List returns plugins matching query (empty lists everything). Each
	// returned plugin has at least its latest version populated.
	List(ctx context.Context, query string) ([]Plugin, error)
	// ListVersions returns all version strings of a plugin, newest first.
	ListVersions(ctx context.Context, pluginName string) ([]string, error)
	// Resolve returns a downloadable Version (archive URL and checksum) for a
	// specific plugin version.
	Resolve(ctx context.Context, pluginName, version string) (Version, error)
}

// Registry is the ordered set of sources offered in the UI.
type Registry struct {
	sources []Source
}

// NewRegistry builds the default registry: Artifact Hub and the official repo.
func NewRegistry(artifactHubURL string) *Registry {
	return &Registry{
		sources: []Source{
			NewArtifactHub(artifactHubURL),
			NewOfficial(),
		},
	}
}

// Sources returns the registered sources in display order.
func (r *Registry) Sources() []Source {
	return r.sources
}

// ByID returns the source with the given ID, or nil.
func (r *Registry) ByID(id string) Source {
	for _, s := range r.sources {
		if s.ID() == id {
			return s
		}
	}

	return nil
}

var nameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// ValidatePathComponent rejects values that could escape a directory when used
// as part of a file or upload path.
func ValidatePathComponent(value string) error {
	if value == "" || strings.HasPrefix(value, ".") ||
		strings.ContainsAny(value, `/\`) || strings.Contains(value, "..") {
		return fmt.Errorf("unsafe name or version %q", value)
	}

	return nil
}

var checksumRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// NormalizeChecksum accepts "sha256:<hex>", "SHA256:<hex>" or a bare hex digest
// and returns the lower-case hex digest.
func NormalizeChecksum(checksum string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(checksum))
	c = strings.TrimPrefix(c, "sha256:")

	if !checksumRe.MatchString(c) {
		return "", fmt.Errorf("invalid sha256 checksum %q", checksum)
	}

	return c, nil
}

// matchesQuery reports whether any field contains the query, case-insensitively.
func matchesQuery(query string, fields ...string) bool {
	if query == "" {
		return true
	}

	q := strings.ToLower(query)

	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}

	return false
}
