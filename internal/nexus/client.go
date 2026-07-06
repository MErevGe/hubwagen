// Package nexus uploads files into a Sonatype Nexus raw hosted repository.
package nexus

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxIndexSize = 32 << 20

type Client struct {
	BaseURL    string // e.g. https://nexus.example.com
	Repository string // raw hosted repository name
	Username   string
	Password   string
	HTTP       *http.Client
}

// NewClient validates the settings. Plain http URLs are refused unless
// allowHTTP is set, because Basic auth sends the credentials in cleartext.
func NewClient(baseURL, repository, username, password string, allowHTTP bool) (*Client, error) {
	base := strings.TrimSuffix(strings.TrimSpace(baseURL), "/")

	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid Nexus URL %q", baseURL)
	}

	if u.Scheme == "http" && !allowHTTP {
		return nil, fmt.Errorf(
			"refusing to send credentials over plain http; use https or enable 'Allow insecure HTTP'")
	}

	if repository == "" {
		return nil, fmt.Errorf("repository name must not be empty")
	}

	return &Client{
		BaseURL:    base,
		Repository: repository,
		Username:   username,
		Password:   password,
		HTTP:       &http.Client{Timeout: 10 * time.Minute},
	}, nil
}

// RepositoryURL is the public root URL of the raw repository.
func (c *Client) RepositoryURL() string {
	return fmt.Sprintf("%s/repository/%s", c.BaseURL, c.Repository)
}

// TestConnection checks that the server answers and that the repository
// exists and is reachable with the configured credentials.
func (c *Client) TestConnection(ctx context.Context) error {
	statusURL := c.BaseURL + "/service/rest/v1/status"

	resp, err := c.do(ctx, http.MethodGet, statusURL, nil, 0)
	if err != nil {
		return fmt.Errorf("Nexus not reachable: %w", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Nexus status endpoint returned %d", resp.StatusCode)
	}

	// Listing the repository root verifies name and read access; 404 with a
	// valid server means the repository does not exist.
	listURL := fmt.Sprintf("%s/service/rest/v1/assets?repository=%s", c.BaseURL, url.QueryEscape(c.Repository))

	resp, err = c.do(ctx, http.MethodGet, listURL, nil, 0)
	if err != nil {
		return err
	}
	resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("authentication failed (status %d): check username and password", resp.StatusCode)
	case http.StatusNotFound:
		return fmt.Errorf("repository %q not found", c.Repository)
	default:
		return fmt.Errorf("unexpected status %d checking repository", resp.StatusCode)
	}
}

// FetchIndex downloads the current index.json from the repository. It returns
// nil bytes (no error) when the index does not exist yet.
func (c *Client) FetchIndex(ctx context.Context) ([]byte, error) {
	indexURL := c.RepositoryURL() + "/index.json"

	resp, err := c.do(ctx, http.MethodGet, indexURL, nil, 0)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return io.ReadAll(io.LimitReader(resp.Body, maxIndexSize))
	case http.StatusNotFound:
		return nil, nil
	default:
		return nil, fmt.Errorf("fetching index.json: unexpected status %d", resp.StatusCode)
	}
}

// Exists reports whether an asset already exists at the given path below the
// repository root.
func (c *Client) Exists(ctx context.Context, remotePath string) (bool, error) {
	target := fmt.Sprintf("%s/%s", c.RepositoryURL(), strings.TrimPrefix(remotePath, "/"))

	resp, err := c.do(ctx, http.MethodHead, target, nil, 0)
	if err != nil {
		return false, err
	}
	resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("checking %s: unexpected status %d", remotePath, resp.StatusCode)
	}
}

// UploadFile PUTs a local file to the given path below the repository root.
func (c *Client) UploadFile(ctx context.Context, localPath, remotePath string) error {
	file, err := os.Open(filepath.Clean(localPath))
	if err != nil {
		return err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return err
	}

	return c.put(ctx, remotePath, file, info.Size())
}

// UploadBytes PUTs raw content (e.g. the generated index.json) to the given
// path below the repository root.
func (c *Client) UploadBytes(ctx context.Context, content []byte, remotePath string) error {
	return c.put(ctx, remotePath, bytes.NewReader(content), int64(len(content)))
}

func (c *Client) put(ctx context.Context, remotePath string, body io.Reader, size int64) error {
	target := fmt.Sprintf("%s/%s", c.RepositoryURL(), strings.TrimPrefix(remotePath, "/"))

	resp, err := c.do(ctx, http.MethodPut, target, body, size)
	if err != nil {
		return err
	}
	resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("upload of %s rejected (status %d): check credentials and repository permissions",
			remotePath, resp.StatusCode)
	case http.StatusBadRequest:
		return fmt.Errorf("upload of %s rejected (status 400): is the repository's deployment policy 'Allow redeploy'?",
			remotePath)
	default:
		return fmt.Errorf("upload of %s failed with status %d", remotePath, resp.StatusCode)
	}
}

func (c *Client) do(ctx context.Context, method, rawURL string, body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}

	if size > 0 {
		req.ContentLength = size
	}

	if c.Username != "" {
		req.SetBasicAuth(c.Username, c.Password)
	}

	return c.HTTP.Do(req)
}
