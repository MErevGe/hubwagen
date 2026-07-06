package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	httpTimeout     = 30 * time.Second
	downloadTimeout = 10 * time.Minute
	maxResponseSize = 20 << 20
	maxArchiveSize  = 512 << 20
)

// DownloadResult reports where an archive landed and its verified checksum.
type DownloadResult struct {
	FileName string
	Checksum string // "sha256:<hex>"
}

// Download fetches a version's archive into dir, verifying the checksum when
// the version carries one, and returns the file name and checksum. Name and
// version are validated so they cannot escape dir.
func Download(ctx context.Context, name string, v Version, dir string) (*DownloadResult, error) {
	if err := ValidatePathComponent(name); err != nil {
		return nil, err
	}

	if err := ValidatePathComponent(v.Version); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.ArchiveURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: status %d", v.ArchiveURL, resp.StatusCode)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	fileName := fmt.Sprintf("%s-%s.tar.gz", name, v.Version)
	tmpPath := filepath.Join(dir, fileName+".part")

	gotSum, err := writeAndHash(tmpPath, resp.Body)
	if err != nil {
		os.Remove(tmpPath)
		return nil, err
	}

	if v.Checksum != "" {
		wantSum, err := NormalizeChecksum(v.Checksum)
		if err != nil {
			os.Remove(tmpPath)
			return nil, err
		}

		if gotSum != wantSum {
			os.Remove(tmpPath)
			return nil, fmt.Errorf("checksum mismatch for %s: expected %s, got %s", fileName, wantSum, gotSum)
		}
	}

	if err := os.Rename(tmpPath, filepath.Join(dir, fileName)); err != nil {
		os.Remove(tmpPath)
		return nil, err
	}

	return &DownloadResult{FileName: fileName, Checksum: "sha256:" + gotSum}, nil
}

// writeAndHash streams body to path and returns the hex sha256 of the content.
func writeAndHash(path string, body io.Reader) (string, error) {
	out, err := os.Create(path)
	if err != nil {
		return "", err
	}

	hasher := sha256.New()

	_, copyErr := io.Copy(io.MultiWriter(out, hasher), io.LimitReader(body, maxArchiveSize))
	closeErr := out.Close()

	if copyErr != nil {
		return "", copyErr
	}

	if closeErr != nil {
		return "", closeErr
	}

	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// getJSON fetches and decodes a JSON document with a size limit.
func getJSON(ctx context.Context, client *http.Client, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}

	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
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
