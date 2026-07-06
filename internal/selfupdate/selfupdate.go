// Package selfupdate checks the GitHub releases of Hubwagen for a newer
// version and replaces the running executable with it.
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/minio/selfupdate"
)

const (
	releasesAPI    = "https://api.github.com/repos/MErevGe/hubwagen/releases/latest"
	httpTimeout    = 30 * time.Second
	maxAssetSize   = 128 << 20
	maxJSONSize    = 4 << 20
	binarybasename = "hubwagen"
)

// Release is a downloadable Hubwagen release for the current platform.
type Release struct {
	Version   string // e.g. "v0.2.0"
	AssetURL  string
	AssetName string
	Checksum  string // "sha256:<hex>", may be empty
}

// Client checks and applies updates. The httpClient and API URL are injectable
// for tests.
type Client struct {
	APIURL     string
	HTTPClient *http.Client
}

// NewClient returns a client against the real GitHub API.
func NewClient() *Client {
	return &Client{APIURL: releasesAPI, HTTPClient: &http.Client{Timeout: httpTimeout}}
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name        string `json:"name"`
		DownloadURL string `json:"browser_download_url"`
		Digest      string `json:"digest"`
	} `json:"assets"`
}

// assetName returns the release asset that carries the binary for the current
// platform.
func assetName() (string, bool) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "hubwagen-windows-amd64.zip", true
	case "linux/amd64":
		return "hubwagen-linux-amd64.tar.gz", true
	default:
		return "", false
	}
}

// Check returns a newer release than currentVersion, or nil when up to date,
// on an unsupported platform, or when running a dev build.
func (c *Client) Check(ctx context.Context, currentVersion string) (*Release, error) {
	if currentVersion == "" || currentVersion == "dev" {
		return nil, nil
	}

	wanted, ok := assetName()
	if !ok {
		return nil, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.APIURL, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("checking for updates: status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONSize))
	if err != nil {
		return nil, err
	}

	var latest githubRelease
	if err := json.Unmarshal(body, &latest); err != nil {
		return nil, err
	}

	if !isNewer(latest.TagName, currentVersion) {
		return nil, nil
	}

	for _, asset := range latest.Assets {
		if asset.Name != wanted {
			continue
		}

		checksum := ""
		if strings.HasPrefix(asset.Digest, "sha256:") {
			checksum = asset.Digest
		}

		return &Release{
			Version:   latest.TagName,
			AssetURL:  asset.DownloadURL,
			AssetName: wanted,
			Checksum:  checksum,
		}, nil
	}

	return nil, nil
}

// Download fetches the release asset, verifies its checksum and extracts the
// Hubwagen binary.
func (c *Client) Download(ctx context.Context, rel *Release) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.AssetURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading update: status %d", resp.StatusCode)
	}

	asset, err := io.ReadAll(io.LimitReader(resp.Body, maxAssetSize))
	if err != nil {
		return nil, err
	}

	if rel.Checksum != "" {
		want := strings.TrimPrefix(rel.Checksum, "sha256:")
		got := sha256.Sum256(asset)

		if hex.EncodeToString(got[:]) != want {
			return nil, fmt.Errorf("update checksum mismatch")
		}
	}

	if strings.HasSuffix(rel.AssetName, ".zip") {
		return binaryFromZip(asset)
	}

	return binaryFromTarGz(asset)
}

// Apply atomically replaces the executable at path with the new binary.
func Apply(binary []byte, path string) error {
	return selfupdate.Apply(bytes.NewReader(binary), selfupdate.Options{TargetPath: path})
}

func binaryFromZip(data []byte) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}

	for _, file := range reader.File {
		if file.Name != binarybasename+".exe" {
			continue
		}

		rc, err := file.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()

		return io.ReadAll(io.LimitReader(rc, maxAssetSize))
	}

	return nil, fmt.Errorf("no %s.exe in update archive", binarybasename)
}

func binaryFromTarGz(data []byte) ([]byte, error) {
	gzReader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gzReader.Close()

	tarReader := tar.NewReader(gzReader)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}

		if err != nil {
			return nil, err
		}

		if header.Name == binarybasename {
			return io.ReadAll(io.LimitReader(tarReader, maxAssetSize))
		}
	}

	return nil, fmt.Errorf("no %s in update archive", binarybasename)
}

// isNewer reports whether candidate is a strictly newer version than current.
// Versions are "vMAJOR.MINOR.PATCH" with an optional pre-release suffix; a
// pre-release of the same core is considered older than the release.
func isNewer(candidate, current string) bool {
	cand, candPre := parseVersion(candidate)
	cur, curPre := parseVersion(current)

	for i := 0; i < 3; i++ {
		if cand[i] != cur[i] {
			return cand[i] > cur[i]
		}
	}

	// Same core version: a release (no pre-release) beats a pre-release.
	if candPre == "" && curPre != "" {
		return true
	}

	return false
}

// parseVersion returns the [major, minor, patch] ints and the pre-release
// suffix of a version string. Missing or non-numeric parts are treated as 0.
func parseVersion(v string) ([3]int, string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")

	pre := ""
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		pre = v[idx+1:]
		v = v[:idx]
	}

	var nums [3]int

	for i, part := range strings.SplitN(v, ".", 3) {
		if i > 2 {
			break
		}

		nums[i], _ = strconv.Atoi(part)
	}

	return nums, pre
}
