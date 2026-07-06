package ui

import (
	"context"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"github.com/MErevGe/hubwagen/internal/source"
	"github.com/MErevGe/hubwagen/internal/workspace"
)

type localTab struct {
	app     *App
	content fyne.CanvasObject

	plugins []workspace.Plugin

	list         *multiSelectList
	preview      *widget.Entry
	status       *widget.Label
	removeButton *widget.Button
	updateButton *widget.Button
}

func newLocalTab(application *App) *localTab {
	tab := &localTab{app: application}

	tab.status = widget.NewLabel("")
	tab.status.Wrapping = fyne.TextWrapWord

	tab.list = newMultiSelectList(func() { tab.selectionChanged() })

	tab.removeButton = widget.NewButton("Remove selected", func() { tab.removeSelected() })
	tab.removeButton.Disable()

	tab.updateButton = widget.NewButton("Update all to latest", func() { tab.updateAll() })

	exportButton := widget.NewButton("Export…", func() { tab.exportBundle() })
	importButton := widget.NewButton("Import…", func() { tab.importBundle() })

	tab.preview = widget.NewMultiLineEntry()
	tab.preview.Wrapping = fyne.TextWrapOff
	tab.preview.TextStyle = fyne.TextStyle{Monospace: true}

	hint := widget.NewLabel("Downloaded plugins (Ctrl/Shift-click to select several) — " +
		application.workspace.Dir)
	hint.Wrapping = fyne.TextWrapWord

	buttons := container.NewVBox(
		tab.updateButton,
		container.NewGridWithColumns(2, exportButton, importButton),
		tab.removeButton,
	)

	left := container.NewBorder(hint, buttons, nil, nil, tab.list.object())
	right := container.NewBorder(widget.NewLabel("index.json preview"), nil, nil, nil, tab.preview)

	split := container.NewHSplit(left, right)
	split.SetOffset(0.4)

	tab.content = container.NewBorder(nil, tab.status, nil, nil, split)
	tab.refresh()

	return tab
}

// selectionChanged enables the remove button while at least one row is selected.
func (tab *localTab) selectionChanged() {
	if tab.list.selectionCount() > 0 {
		tab.removeButton.Enable()
	} else {
		tab.removeButton.Disable()
	}
}

// refresh reloads the plugin list and regenerates the index preview.
func (tab *localTab) refresh() {
	plugins, err := tab.app.workspace.Plugins()
	if err != nil {
		tab.status.SetText("Error reading workspace: " + err.Error())
		return
	}

	tab.plugins = plugins

	labels := make([]string, len(plugins))
	for i, p := range plugins {
		labels[i] = fmt.Sprintf("%s  (%s)", p.Name, p.Version)
	}

	tab.list.setItems(labels)
	tab.removeButton.Disable()

	baseURL := tab.app.repositoryURL()
	if baseURL == "" {
		baseURL = "https://<nexus>/repository/<repo>"
		tab.status.SetText("Configure the Nexus URL in the upload tab to see final archive URLs.")
	} else {
		tab.status.SetText(fmt.Sprintf("%d plugin version(s) in the local repository.", len(plugins)))
	}

	content, err := workspace.BuildIndex(plugins, baseURL)
	if err != nil {
		tab.preview.SetText("Error building index: " + err.Error())
		return
	}

	tab.preview.SetText(string(content))
}

// updateAll re-downloads every managed plugin whose source offers a newer
// latest version than the newest one on disk.
func (tab *localTab) updateAll() {
	plugins := tab.plugins
	if len(plugins) == 0 {
		return
	}

	tab.updateButton.Disable()
	tab.status.SetText("Checking for updates…")

	go func() {
		listings := map[string]map[string]source.Plugin{}
		updated, skipped, failed := 0, 0, 0
		seen := map[string]bool{}

		for _, local := range plugins {
			if seen[local.Name] {
				continue
			}

			seen[local.Name] = true

			src := tab.app.registry.ByID(local.Source)
			if src == nil {
				skipped++
				continue
			}

			listing, err := tab.sourceListing(listings, src)
			if err != nil {
				failed++
				continue
			}

			remote, ok := listing[local.Name]
			if !ok || tab.hasVersion(local.Name, remote.Latest().Version) {
				continue
			}

			if err := tab.app.storeDownload(context.Background(), src, metaFromPlugin(remote),
				remote.Latest().Version); err != nil {
				failed++
			} else {
				updated++
			}
		}

		fyne.Do(func() {
			tab.updateButton.Enable()
			tab.refresh()
			tab.status.SetText(fmt.Sprintf("Updated %d, skipped %d, failed %d.", updated, skipped, failed))
		})
	}()
}

// hasVersion reports whether the local repository already holds a given version
// of a plugin.
func (tab *localTab) hasVersion(name, version string) bool {
	for _, p := range tab.plugins {
		if p.Name == name && p.Version == version {
			return true
		}
	}

	return false
}

// sourceListing lists a source once and caches it by plugin name.
func (tab *localTab) sourceListing(cache map[string]map[string]source.Plugin,
	src source.Source,
) (map[string]source.Plugin, error) {
	if listing, ok := cache[src.ID()]; ok {
		return listing, nil
	}

	plugins, err := src.List(context.Background(), "")
	if err != nil {
		return nil, err
	}

	listing := make(map[string]source.Plugin, len(plugins))
	for _, p := range plugins {
		listing[p.Name] = p
	}

	cache[src.ID()] = listing

	return listing, nil
}

func (tab *localTab) removeSelected() {
	indices := tab.list.selectedIndices()
	if len(indices) == 0 {
		return
	}

	removed := 0

	for _, i := range indices {
		if i < 0 || i >= len(tab.plugins) {
			continue
		}

		p := tab.plugins[i]
		if err := tab.app.workspace.Remove(p.Name, p.Version); err != nil {
			tab.refresh()
			tab.status.SetText("Remove failed: " + err.Error())

			return
		}

		removed++
	}

	tab.refresh()
	tab.status.SetText(fmt.Sprintf("Removed %d plugin version(s).", removed))
}

// exportBundle writes all downloaded plugins, their metadata and the generated
// index.json to a single zip the user can carry to an offline environment.
func (tab *localTab) exportBundle() {
	if len(tab.plugins) == 0 {
		tab.status.SetText("Nothing to export: the local repository is empty.")
		return
	}

	save := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
		if err != nil || writer == nil {
			return
		}

		name := writer.URI().Name()

		go func() {
			baseURL := tab.app.repositoryURL()
			if baseURL == "" {
				baseURL = "https://<nexus>/repository/<repo>"
			}

			indexJSON, _ := workspace.BuildIndex(tab.plugins, baseURL)
			exportErr := tab.app.workspace.Export(writer, indexJSON)
			closeErr := writer.Close()

			fyne.Do(func() {
				if exportErr != nil {
					tab.status.SetText("Export failed: " + exportErr.Error())
					return
				}

				if closeErr != nil {
					tab.status.SetText("Export failed while closing: " + closeErr.Error())
					return
				}

				tab.status.SetText(fmt.Sprintf("Exported %d plugin version(s) to %s.", len(tab.plugins), name))
			})
		}()
	}, tab.app.window)

	save.SetFileName("hubwagen-plugins.zip")
	save.Show()
}

// importBundle reads a bundle produced by Export and adds its plugins to the
// local repository.
func (tab *localTab) importBundle() {
	open := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		if err != nil || reader == nil {
			return
		}

		go func() {
			added, importErr := tab.app.workspace.Import(reader)
			reader.Close()

			fyne.Do(func() {
				if importErr != nil {
					tab.status.SetText("Import failed: " + importErr.Error())
					return
				}

				tab.refresh()
				tab.status.SetText(fmt.Sprintf("Imported %d plugin version(s).", added))
			})
		}()
	}, tab.app.window)

	open.SetFilter(storage.NewExtensionFileFilter([]string{".zip"}))
	open.Show()
}
