package ui

import (
	"context"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/MErevGe/hubwagen/internal/source"
	"github.com/MErevGe/hubwagen/internal/workspace"
)

type localTab struct {
	app     *App
	content fyne.CanvasObject

	plugins  []workspace.Plugin
	selected int

	list         *widget.List
	preview      *widget.Entry
	status       *widget.Label
	removeButton *widget.Button
	updateButton *widget.Button
}

func newLocalTab(application *App) *localTab {
	tab := &localTab{app: application, selected: -1}

	tab.status = widget.NewLabel("")
	tab.status.Wrapping = fyne.TextWrapWord

	tab.list = widget.NewList(
		func() int { return len(tab.plugins) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, object fyne.CanvasObject) {
			plugin := tab.plugins[id]
			object.(*widget.Label).SetText(fmt.Sprintf("%s  (%s)", plugin.Name, plugin.Version))
		},
	)

	tab.removeButton = widget.NewButton("Remove selected", func() { tab.removeSelected() })
	tab.removeButton.Disable()

	tab.updateButton = widget.NewButton("Update all to latest", func() { tab.updateAll() })

	tab.list.OnSelected = func(id widget.ListItemID) {
		tab.selected = id
		tab.removeButton.Enable()
	}

	tab.preview = widget.NewMultiLineEntry()
	tab.preview.Wrapping = fyne.TextWrapOff
	tab.preview.TextStyle = fyne.TextStyle{Monospace: true}

	left := container.NewBorder(
		widget.NewLabel("Downloaded plugins ("+application.workspace.Dir+")"),
		container.NewVBox(tab.updateButton, tab.removeButton), nil, nil, tab.list,
	)
	right := container.NewBorder(widget.NewLabel("index.json preview"), nil, nil, nil, tab.preview)

	split := container.NewHSplit(left, right)
	split.SetOffset(0.4)

	tab.content = container.NewBorder(nil, tab.status, nil, nil, split)
	tab.refresh()

	return tab
}

// refresh reloads the plugin list and regenerates the index preview.
func (tab *localTab) refresh() {
	plugins, err := tab.app.workspace.Plugins()
	if err != nil {
		tab.status.SetText("Error reading workspace: " + err.Error())
		return
	}

	tab.plugins = plugins
	tab.selected = -1

	tab.removeButton.Disable()
	tab.list.UnselectAll()
	tab.list.Refresh()

	baseURL := tab.app.repositoryURL()
	if baseURL == "" {
		baseURL = "https://<nexus>/repository/<repo>"
		tab.status.SetText("Configure the Nexus URL in the upload tab to see final archive URLs.")
	} else {
		tab.status.SetText(fmt.Sprintf("%d plugins in the local repository.", len(plugins)))
	}

	content, err := workspace.BuildIndex(plugins, baseURL)
	if err != nil {
		tab.preview.SetText("Error building index: " + err.Error())
		return
	}

	tab.preview.SetText(string(content))
}

// updateAll re-downloads every managed plugin whose source offers a newer
// latest version than the one on disk.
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

		for _, local := range plugins {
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
			if !ok || remote.Latest().Version == local.Version {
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
			tab.status.SetText(fmt.Sprintf("Updated %d, up-to-date %d, skipped %d, failed %d.",
				updated, len(plugins)-updated-skipped-failed, skipped, failed))
		})
	}()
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
	if tab.selected < 0 || tab.selected >= len(tab.plugins) {
		return
	}

	name := tab.plugins[tab.selected].Name
	if err := tab.app.workspace.Remove(name); err != nil {
		tab.status.SetText("Remove failed: " + err.Error())
		return
	}

	tab.refresh()
	tab.status.SetText("Removed " + name + ".")
}
