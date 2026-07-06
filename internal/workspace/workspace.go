// Package workspace manages the local download directory: which plugin
// archives exist, their metadata, and the generated index.json.
package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/MErevGe/hubwagen/internal/source"
)

const metadataFile = "hubwagen.json"

// Plugin is one downloaded plugin archive plus its catalog metadata.
type Plugin struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
	File        string `json:"file"`
	Checksum    string `json:"checksum"`
	Homepage    string `json:"homepage,omitempty"`
	LogoURL     string `json:"logoUrl,omitempty"`
	// Source is the id of the source this plugin was downloaded from, used to
	// check for updates later.
	Source string `json:"source,omitempty"`
}

// IndexEntry is one entry of the generated index.json, in the format the
// Headlamp in-cluster plugin manager consumes.
type IndexEntry struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
	ArchiveURL  string `json:"archiveUrl"`
	Checksum    string `json:"checksum"`
	Homepage    string `json:"homepage,omitempty"`
	LogoURL     string `json:"logoUrl,omitempty"`
}

// Index is the generated index.json document.
type Index struct {
	Plugins []IndexEntry `json:"plugins"`
}

// Workspace is a directory holding downloaded archives and hubwagen.json. All
// file access goes through an os.Root bound to Dir, so a tampered file name can
// never escape the workspace directory.
type Workspace struct {
	Dir  string
	root *os.Root
}

func Open(dir string) (*Workspace, error) {
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) || strings.Contains(clean, "..") {
		return nil, fmt.Errorf("invalid workspace directory %q", dir)
	}

	if err := os.MkdirAll(clean, 0o755); err != nil {
		return nil, err
	}

	root, err := os.OpenRoot(clean)
	if err != nil {
		return nil, err
	}

	return &Workspace{Dir: clean, root: root}, nil
}

// Close releases the workspace's directory handle.
func (w *Workspace) Close() error {
	if w.root == nil {
		return nil
	}

	return w.root.Close()
}

// Plugins returns the metadata of all downloaded plugins, sorted by name.
// Entries whose archive file disappeared are skipped.
func (w *Workspace) Plugins() ([]Plugin, error) {
	plugins, err := w.readMetadata()
	if err != nil {
		return nil, err
	}

	existing := plugins[:0]

	for _, p := range plugins {
		if _, err := w.root.Stat(filepath.Base(p.File)); err == nil {
			existing = append(existing, p)
		}
	}

	sort.Slice(existing, func(i, j int) bool {
		if existing[i].Name != existing[j].Name {
			return existing[i].Name < existing[j].Name
		}

		return compareVersions(existing[i].Version, existing[j].Version) > 0
	})

	return existing, nil
}

// validate rejects plugin entries whose fields could escape the workspace
// directory or the upload path, e.g. from a tampered metadata file.
func (p Plugin) validate() error {
	for _, value := range []string{p.Name, p.Version, p.File} {
		if err := source.ValidatePathComponent(value); err != nil {
			return err
		}
	}

	if p.File != filepath.Base(p.File) {
		return fmt.Errorf("unsafe file name %q", p.File)
	}

	return nil
}

// Add records a downloaded plugin. Plugins are keyed by name and version, so
// several versions of the same plugin can coexist; re-adding the same version
// replaces its entry and removes the old archive if the file name changed.
func (w *Workspace) Add(entry Plugin) error {
	plugins, err := w.readMetadata()
	if err != nil {
		return err
	}

	if err := entry.validate(); err != nil {
		return err
	}

	kept := make([]Plugin, 0, len(plugins)+1)

	for _, p := range plugins {
		if p.Name == entry.Name && p.Version == entry.Version {
			if p.File != entry.File {
				w.root.Remove(filepath.Base(p.File))
			}

			continue
		}

		kept = append(kept, p)
	}

	kept = append(kept, entry)

	return w.writeMetadata(kept)
}

// Remove deletes the metadata entry and archive of one plugin version.
func (w *Workspace) Remove(name, version string) error {
	plugins, err := w.readMetadata()
	if err != nil {
		return err
	}

	kept := make([]Plugin, 0, len(plugins))

	for _, p := range plugins {
		if p.Name == name && p.Version == version {
			w.root.Remove(filepath.Base(p.File))
			continue
		}

		kept = append(kept, p)
	}

	return w.writeMetadata(kept)
}

// OpenArchive opens a plugin's archive file for reading, constrained to the
// workspace directory. The caller must close it.
func (w *Workspace) OpenArchive(p Plugin) (*os.File, error) {
	return w.root.Open(filepath.Base(p.File))
}

// RemotePath returns the path of a plugin archive below the Nexus repository
// root, e.g. "plugins/my-plugin/1.0.0/my-plugin-1.0.0.tar.gz".
func RemotePath(p Plugin) string {
	return fmt.Sprintf("plugins/%s/%s/%s", p.Name, p.Version, p.File)
}

// entryFor turns a local plugin into an index entry with an absolute archive URL.
func entryFor(p Plugin, base string) IndexEntry {
	return IndexEntry{
		Name:        p.Name,
		DisplayName: p.DisplayName,
		Description: p.Description,
		Version:     p.Version,
		ArchiveURL:  base + "/" + RemotePath(p),
		Checksum:    p.Checksum,
		Homepage:    p.Homepage,
		LogoURL:     p.LogoURL,
	}
}

// BuildIndex generates the index.json content. baseURL is the URL under which
// the repository root will be reachable, e.g.
// "https://nexus.example.com/repository/headlamp-plugins".
func BuildIndex(plugins []Plugin, baseURL string) ([]byte, error) {
	base := strings.TrimSuffix(baseURL, "/")
	latest := latestPerName(plugins)
	index := Index{Plugins: make([]IndexEntry, 0, len(latest))}

	for _, p := range latest {
		index.Plugins = append(index.Plugins, entryFor(p, base))
	}

	return json.MarshalIndent(index, "", "  ")
}

// latestPerName reduces plugins to the newest version of each name, sorted by
// name. The Headlamp static index is keyed by name, so when the local
// repository holds several versions of a plugin only the newest is published.
func latestPerName(plugins []Plugin) []Plugin {
	best := map[string]Plugin{}
	order := make([]string, 0, len(plugins))

	for _, p := range plugins {
		cur, ok := best[p.Name]
		if !ok {
			order = append(order, p.Name)
			best[p.Name] = p

			continue
		}

		if compareVersions(p.Version, cur.Version) > 0 {
			best[p.Name] = p
		}
	}

	sort.Strings(order)

	out := make([]Plugin, 0, len(order))
	for _, name := range order {
		out = append(out, best[name])
	}

	return out
}

// compareVersions returns a positive number if version a is newer than b, zero
// if they are equal and a negative number otherwise. Dotted numeric components
// are compared first, with a lexical fallback for anything non-numeric.
func compareVersions(a, b string) int {
	ap, bp := versionParts(a), versionParts(b)

	for i := 0; i < len(ap) || i < len(bp); i++ {
		var x, y int

		if i < len(ap) {
			x = ap[i]
		}

		if i < len(bp) {
			y = bp[i]
		}

		if x != y {
			return x - y
		}
	}

	return strings.Compare(a, b)
}

func versionParts(v string) []int {
	v = strings.TrimPrefix(v, "v")

	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}

	fields := strings.Split(v, ".")
	parts := make([]int, 0, len(fields))

	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			break
		}

		parts = append(parts, n)
	}

	return parts
}

// ParseIndex decodes an index.json document; empty input yields an empty index.
func ParseIndex(data []byte) (Index, error) {
	index := Index{}

	if len(strings.TrimSpace(string(data))) == 0 {
		return index, nil
	}

	if err := json.Unmarshal(data, &index); err != nil {
		return index, fmt.Errorf("parsing remote index.json: %w", err)
	}

	return index, nil
}

// MergeIndex merges the local plugins onto a remote index and returns the
// combined index.json. Entries are keyed by plugin name; local entries add to
// or override remote ones, while remote-only entries (published by others) are
// preserved. This lets several Hubwagen users share one repository without
// clobbering each other's plugins.
func MergeIndex(remote Index, localPlugins []Plugin, baseURL string) ([]byte, error) {
	base := strings.TrimSuffix(baseURL, "/")
	byName := map[string]IndexEntry{}
	order := make([]string, 0, len(remote.Plugins)+len(localPlugins))

	appendEntry := func(entry IndexEntry) {
		if _, seen := byName[entry.Name]; !seen {
			order = append(order, entry.Name)
		}

		byName[entry.Name] = entry
	}

	for _, entry := range remote.Plugins {
		appendEntry(entry)
	}

	for _, p := range latestPerName(localPlugins) {
		appendEntry(entryFor(p, base))
	}

	sort.Strings(order)

	merged := Index{Plugins: make([]IndexEntry, 0, len(order))}
	for _, name := range order {
		merged.Plugins = append(merged.Plugins, byName[name])
	}

	return json.MarshalIndent(merged, "", "  ")
}

func (w *Workspace) readMetadata() ([]Plugin, error) {
	content, err := w.root.ReadFile(metadataFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, err
	}

	var doc struct {
		Plugins []Plugin `json:"plugins"`
	}

	if err := json.Unmarshal(content, &doc); err != nil {
		return nil, fmt.Errorf("reading %s: %w", metadataFile, err)
	}

	safe := doc.Plugins[:0]

	for _, p := range doc.Plugins {
		if p.validate() == nil {
			safe = append(safe, p)
		}
	}

	return safe, nil
}

func (w *Workspace) writeMetadata(plugins []Plugin) error {
	sort.Slice(plugins, func(i, j int) bool { return plugins[i].Name < plugins[j].Name })

	content, err := json.MarshalIndent(map[string]any{"plugins": plugins}, "", "  ")
	if err != nil {
		return err
	}

	return w.root.WriteFile(metadataFile, content, 0o644)
}
