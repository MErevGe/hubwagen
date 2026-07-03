// Package hub is a minimal Artifact Hub API client for Headlamp plugins
// (repository kind 21).
package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://artifacthub.io"
	headlampKind   = "21"

	httpTimeout     = 30 * time.Second
	downloadTimeout = 10 * time.Minute
	maxResponseSize = 20 << 20
	maxArchiveSize  = 512 << 20
)

// Package is one Headlamp plugin as listed by Artifact Hub.
type Package struct {
	Name        string
	DisplayName string
	Description string
	Version     string
	RepoName    string
	HomeURL     string
	LogoURL     string
}

// Release is a resolved, downloadable plugin version.
type Release struct {
	Package
	ArchiveURL string
	Checksum   string // "sha256:<hex>"
}

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}

	return &Client{
		BaseURL: strings.TrimSuffix(baseURL, "/"),
		HTTP:    &http.Client{Timeout: httpTimeout},
	}
}

type searchResponse struct {
	Packages []packageJSON `json:"packages"`
}

type packageJSON struct {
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
	Data map[string]any `json:"data"`
}

func (p packageJSON) toPackage(baseURL string) Package {
	pkg := Package{
		Name:        p.NormalizedName,
		DisplayName: p.DisplayName,
		Description: p.Description,
		Version:     p.Version,
		RepoName:    p.Repository.Name,
		HomeURL:     p.HomeURL,
	}
	if pkg.Name == "" {
		pkg.Name = p.Name
	}

	if p.LogoImageID != "" {
		pkg.LogoURL = baseURL + "/image/" + p.LogoImageID
	}

	return pkg
}

// Search lists Headlamp plugins matching the query. An empty query lists all.
func (c *Client) Search(ctx context.Context, query string, offset, limit int) ([]Package, error) {
	searchURL := fmt.Sprintf("%s/api/v1/packages/search?kind=%s&limit=%d&offset=%d&facets=false",
		c.BaseURL, headlampKind, limit, offset)
	if query != "" {
		searchURL += "&ts_query_web=" + url.QueryEscape(query)
	}

	var result searchResponse
	if err := c.getJSON(ctx, searchURL, &result); err != nil {
		return nil, err
	}

	packages := make([]Package, 0, len(result.Packages))
	for _, p := range result.Packages {
		packages = append(packages, p.toPackage(c.BaseURL))
	}

	return packages, nil
}

// Resolve fetches the downloadable release for a package (latest version).
func (c *Client) Resolve(ctx context.Context, repoName, name string) (*Release, error) {
	pkgURL := fmt.Sprintf("%s/api/v1/packages/headlamp/%s/%s",
		c.BaseURL, url.PathEscape(repoName), url.PathEscape(name))

	var p packageJSON
	if err := c.getJSON(ctx, pkgURL, &p); err != nil {
		return nil, err
	}

	archiveURL, _ := p.Data["headlamp/plugin/archive-url"].(string)
	checksum, _ := p.Data["headlamp/plugin/archive-checksum"].(string)

	if archiveURL == "" || checksum == "" {
		return nil, fmt.Errorf("package %q has no archive-url/archive-checksum metadata", name)
	}

	// Name and version end up in file system and upload paths, so remotely
	// controlled values must never contain path separators or dot segments.
	if err := ValidatePathComponent(p.NormalizedName); err != nil {
		return nil, err
	}

	if err := ValidatePathComponent(p.Version); err != nil {
		return nil, err
	}

	normalized, err := NormalizeChecksum(checksum)
	if err != nil {
		return nil, err
	}

	pkg := p.toPackage(c.BaseURL)
	if pkg.RepoName == "" {
		pkg.RepoName = repoName
	}

	return &Release{
		Package:    pkg,
		ArchiveURL: archiveURL,
		Checksum:   "sha256:" + normalized,
	}, nil
}

// Download fetches the release archive into dir, verifies the checksum and
// returns the file name.
func (c *Client) Download(ctx context.Context, release *Release, dir string) (string, error) {
	if err := ValidatePathComponent(release.Name); err != nil {
		return "", err
	}

	if err := ValidatePathComponent(release.Version); err != nil {
		return "", err
	}

	wantSum, err := NormalizeChecksum(release.Checksum)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, release.ArchiveURL, nil)
	if err != nil {
		return "", err
	}

	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("downloading %s: status %d", release.ArchiveURL, resp.StatusCode)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	fileName := fmt.Sprintf("%s-%s.tar.gz", release.Name, release.Version)
	tmpPath := filepath.Join(dir, fileName+".part")

	out, err := os.Create(tmpPath)
	if err != nil {
		return "", err
	}

	hasher := sha256.New()

	_, err = io.Copy(io.MultiWriter(out, hasher), io.LimitReader(resp.Body, maxArchiveSize))
	closeErr := out.Close()

	if err == nil {
		err = closeErr
	}

	if err != nil {
		os.Remove(tmpPath)
		return "", err
	}

	gotSum := hex.EncodeToString(hasher.Sum(nil))
	if gotSum != wantSum {
		os.Remove(tmpPath)
		return "", fmt.Errorf("checksum mismatch for %s: expected %s, got %s", fileName, wantSum, gotSum)
	}

	if err := os.Rename(tmpPath, filepath.Join(dir, fileName)); err != nil {
		os.Remove(tmpPath)
		return "", err
	}

	return fileName, nil
}

func (c *Client) getJSON(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}

	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: status %d", rawURL, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return err
	}

	return json.Unmarshal(body, out)
}

// ValidatePathComponent rejects values that could escape a directory when
// used as part of a file or upload path.
func ValidatePathComponent(value string) error {
	if value == "" || strings.HasPrefix(value, ".") ||
		strings.ContainsAny(value, `/\`) || strings.Contains(value, "..") {
		return fmt.Errorf("unsafe name or version %q", value)
	}

	return nil
}

var checksumRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// NormalizeChecksum accepts "sha256:<hex>", "SHA256:<hex>" or bare hex and
// returns the lower-case hex digest.
func NormalizeChecksum(checksum string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(checksum))
	c = strings.TrimPrefix(c, "sha256:")

	if !checksumRe.MatchString(c) {
		return "", fmt.Errorf("invalid sha256 checksum %q", checksum)
	}

	return c, nil
}
