package workspace

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"github.com/MErevGe/hubwagen/internal/source"
)

const (
	indexFile       = "index.json"
	maxBundleSize   = 2 << 30   // 2 GiB, the whole bundle
	maxArchiveSize  = 512 << 20 // 512 MiB per plugin archive
	maxMetadataSize = 20 << 20  // 20 MiB for the metadata document
)

// Export writes a zip bundle of every downloaded plugin archive, the metadata
// file and the given index.json to dst. The bundle is meant to be carried into
// an air-gapped environment and read back with Import.
func (w *Workspace) Export(dst io.Writer, indexJSON []byte) error {
	plugins, err := w.Plugins()
	if err != nil {
		return err
	}

	zw := zip.NewWriter(dst)

	metadata, err := json.MarshalIndent(map[string]any{"plugins": plugins}, "", "  ")
	if err != nil {
		return err
	}

	if err := writeZipEntry(zw, metadataFile, metadata); err != nil {
		return err
	}

	if len(indexJSON) > 0 {
		if err := writeZipEntry(zw, indexFile, indexJSON); err != nil {
			return err
		}
	}

	for _, p := range plugins {
		if err := w.exportArchive(zw, p); err != nil {
			return err
		}
	}

	return zw.Close()
}

func (w *Workspace) exportArchive(zw *zip.Writer, p Plugin) error {
	src, err := w.root.Open(filepath.Base(p.File))
	if err != nil {
		return err
	}
	defer src.Close()

	entry, err := zw.Create(p.File)
	if err != nil {
		return err
	}

	_, err = io.Copy(entry, src)

	return err
}

func writeZipEntry(zw *zip.Writer, name string, content []byte) error {
	entry, err := zw.Create(name)
	if err != nil {
		return err
	}

	_, err = entry.Write(content)

	return err
}

// Import reads a bundle produced by Export and adds its plugin archives to the
// workspace. Each archive is verified against the checksum recorded in the
// bundle metadata; mismatched or unsafe entries are skipped. It returns the
// number of plugin versions imported.
func (w *Workspace) Import(src io.Reader) (int, error) {
	data, err := io.ReadAll(io.LimitReader(src, maxBundleSize))
	if err != nil {
		return 0, err
	}

	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, fmt.Errorf("reading bundle: %w", err)
	}

	metaByFile, err := bundleMetadata(reader)
	if err != nil {
		return 0, err
	}

	added := 0

	for _, file := range reader.File {
		if file.Name == metadataFile || file.Name == indexFile {
			continue
		}

		base := filepath.Base(file.Name)
		if base != file.Name {
			continue
		}

		plugin, ok := metaByFile[base]
		if !ok {
			continue
		}

		ok, err := w.importArchive(file, plugin)
		if err != nil {
			return added, err
		}

		if ok {
			added++
		}
	}

	return added, nil
}

// importArchive extracts one archive, verifies its checksum and records it.
// It returns false without an error when the entry is corrupt so the rest of
// the bundle can still be imported.
func (w *Workspace) importArchive(file *zip.File, plugin Plugin) (bool, error) {
	rc, err := file.Open()
	if err != nil {
		return false, err
	}
	defer rc.Close()

	content, err := io.ReadAll(io.LimitReader(rc, maxArchiveSize))
	if err != nil {
		return false, err
	}

	want, err := source.NormalizeChecksum(plugin.Checksum)
	if err != nil {
		return false, nil
	}

	sum := sha256.Sum256(content)
	if hex.EncodeToString(sum[:]) != want {
		return false, nil
	}

	if err := w.root.WriteFile(plugin.File, content, 0o644); err != nil {
		return false, err
	}

	if err := w.Add(plugin); err != nil {
		return false, err
	}

	return true, nil
}

// bundleMetadata reads and validates the plugin metadata from a bundle, keyed
// by archive file name.
func bundleMetadata(reader *zip.Reader) (map[string]Plugin, error) {
	byFile := map[string]Plugin{}

	for _, file := range reader.File {
		if file.Name != metadataFile {
			continue
		}

		rc, err := file.Open()
		if err != nil {
			return nil, err
		}

		content, err := io.ReadAll(io.LimitReader(rc, maxMetadataSize))
		rc.Close()

		if err != nil {
			return nil, err
		}

		var doc struct {
			Plugins []Plugin `json:"plugins"`
		}

		if err := json.Unmarshal(content, &doc); err != nil {
			return nil, fmt.Errorf("reading bundle metadata: %w", err)
		}

		for _, p := range doc.Plugins {
			if p.validate() == nil {
				byFile[p.File] = p
			}
		}

		return byFile, nil
	}

	return nil, fmt.Errorf("bundle is missing %s", metadataFile)
}
