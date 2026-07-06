package ui

import (
	"context"

	"github.com/MErevGe/hubwagen/internal/source"
	"github.com/MErevGe/hubwagen/internal/workspace"
)

// storeDownload resolves, downloads and records one plugin version. meta
// carries the display metadata (name, description, …); the version, file name,
// checksum and source id are filled from the download.
func (a *App) storeDownload(ctx context.Context, src source.Source, meta workspace.Plugin, version string) error {
	resolved, err := src.Resolve(ctx, meta.Name, version)
	if err != nil {
		return err
	}

	result, err := source.Download(ctx, meta.Name, resolved, a.workspace.Dir)
	if err != nil {
		return err
	}

	meta.Version = resolved.Version
	meta.File = result.FileName
	meta.Checksum = result.Checksum
	meta.Source = src.ID()

	return a.workspace.Add(meta)
}

// metaFromPlugin builds workspace metadata from a source plugin listing.
func metaFromPlugin(p source.Plugin) workspace.Plugin {
	return workspace.Plugin{
		Name:        p.Name,
		DisplayName: p.DisplayName,
		Description: p.Description,
		Homepage:    p.Homepage,
		LogoURL:     p.LogoURL,
	}
}
