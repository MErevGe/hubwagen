package ui

import (
	"context"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/MErevGe/hubwagen/internal/source"
)

type browseTab struct {
	app     *App
	content fyne.CanvasObject

	src      source.Source
	plugins  []source.Plugin
	selected int

	list            *widget.List
	details         *widget.Label
	versionSelect   *widget.Select
	status          *widget.Label
	downloadBtn     *widget.Button
	downloadVersBtn *widget.Button
	downloadAll     *widget.Button
	searchEntry     *widget.Entry
}

func newBrowseTab(application *App) fyne.CanvasObject {
	tab := &browseTab{app: application, selected: -1}
	sources := application.registry.Sources()
	tab.src = sources[0]

	tab.status = widget.NewLabel("")
	tab.status.Wrapping = fyne.TextWrapWord

	tab.details = widget.NewLabel("")
	tab.details.Wrapping = fyne.TextWrapWord

	tab.list = widget.NewList(
		func() int { return len(tab.plugins) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, object fyne.CanvasObject) {
			p := tab.plugins[id]
			object.(*widget.Label).SetText(fmt.Sprintf("%s  (%s)", p.Label(), p.Latest().Version))
		},
	)
	tab.list.OnSelected = tab.onSelect

	tab.versionSelect = widget.NewSelect(nil, nil)
	tab.downloadBtn = widget.NewButton("Download", tab.downloadSelected)
	tab.downloadBtn.Disable()

	tab.downloadVersBtn = widget.NewButton("Download versions…", tab.downloadVersions)
	tab.downloadVersBtn.Disable()

	tab.downloadAll = widget.NewButton("Download all", tab.doDownloadAll)

	// The search entry must exist before the source select, whose SetSelected
	// below fires its callback synchronously and calls doSearch.
	tab.searchEntry = widget.NewEntry()
	tab.searchEntry.SetPlaceHolder("Filter plugins… (empty lists everything)")
	tab.searchEntry.OnSubmitted = func(string) { tab.doSearch() }

	sourceNames := make([]string, len(sources))
	for i, s := range sources {
		sourceNames[i] = s.Label()
	}

	sourceSelect := widget.NewSelect(sourceNames, func(label string) {
		for _, s := range sources {
			if s.Label() == label {
				tab.src = s
				tab.doSearch()

				return
			}
		}
	})
	sourceSelect.SetSelected(tab.src.Label())

	toolbar := container.NewBorder(
		nil, nil,
		sourceSelect,
		container.NewHBox(widget.NewButton("Search", tab.doSearch), tab.downloadAll),
		tab.searchEntry,
	)

	rightControls := container.NewVBox(
		widget.NewLabel("Version:"),
		tab.versionSelect,
		tab.downloadBtn,
		tab.downloadVersBtn,
	)
	right := container.NewBorder(nil, rightControls, nil, nil, container.NewVScroll(tab.details))

	split := container.NewHSplit(tab.list, right)
	split.SetOffset(0.45)

	tab.content = container.NewBorder(toolbar, tab.status, nil, nil, split)

	// The initial listing is already triggered by sourceSelect.SetSelected above.

	return tab.content
}

func (t *browseTab) doSearch() {
	query := t.searchEntry.Text
	t.status.SetText(fmt.Sprintf("Loading %s…", t.src.Label()))

	go func() {
		results, err := t.src.List(context.Background(), query)

		fyne.Do(func() {
			if err != nil {
				t.status.SetText("Load failed: " + err.Error())

				return
			}

			t.plugins = results
			t.selected = -1
			t.downloadBtn.Disable()
			t.downloadVersBtn.Disable()
			t.versionSelect.SetOptions(nil)
			t.details.SetText("")
			t.list.UnselectAll()
			t.list.Refresh()
			t.status.SetText(fmt.Sprintf("%d plugins.", len(results)))
		})
	}()
}

func (t *browseTab) onSelect(id widget.ListItemID) {
	if id < 0 || id >= len(t.plugins) {
		return
	}

	t.selected = id
	p := t.plugins[id]
	t.details.SetText(fmt.Sprintf("%s\n%s\n\n%s", p.Label(), p.Homepage, p.Description))
	t.downloadBtn.Enable()
	t.downloadVersBtn.Enable()

	// Show the versions we already have, then load the full list in the
	// background (Artifact Hub only ships the latest version in the listing).
	known := make([]string, 0, len(p.Versions))
	for _, v := range p.Versions {
		known = append(known, v.Version)
	}

	t.versionSelect.SetOptions(known)
	t.versionSelect.SetSelected(p.Latest().Version)

	go func() {
		versions, err := t.src.ListVersions(context.Background(), p.Name)
		if err != nil || len(versions) == 0 {
			return
		}

		fyne.Do(func() {
			if t.selected != id {
				return
			}

			selected := t.versionSelect.Selected
			t.versionSelect.SetOptions(versions)
			t.versionSelect.SetSelected(selected)
		})
	}()
}

func (t *browseTab) downloadSelected() {
	if t.selected < 0 || t.selected >= len(t.plugins) {
		return
	}

	p := t.plugins[t.selected]

	version := t.versionSelect.Selected
	if version == "" {
		version = p.Latest().Version
	}

	t.status.SetText(fmt.Sprintf("Downloading %s %s…", p.Name, version))
	t.downloadBtn.Disable()

	go func() {
		err := t.app.storeDownload(context.Background(), t.src, metaFromPlugin(p), version)

		fyne.Do(func() {
			t.downloadBtn.Enable()

			if err != nil {
				t.status.SetText("Download failed: " + err.Error())

				return
			}

			t.status.SetText(fmt.Sprintf("Downloaded %s %s ✓", p.Name, version))
			t.app.localTab.refresh()
		})
	}()
}

// downloadVersions opens a dialog listing every known version of the selected
// plugin so several can be downloaded at once.
func (t *browseTab) downloadVersions() {
	if t.selected < 0 || t.selected >= len(t.plugins) {
		return
	}

	p := t.plugins[t.selected]

	versions := t.versionSelect.Options
	if len(versions) == 0 {
		versions = []string{p.Latest().Version}
	}

	check := widget.NewCheckGroup(versions, nil)
	if t.versionSelect.Selected != "" {
		check.SetSelected([]string{t.versionSelect.Selected})
	}

	scroll := container.NewVScroll(check)
	scroll.SetMinSize(fyne.NewSize(280, 320))

	confirm := dialog.NewCustomConfirm("Versions of "+p.Name, "Download", "Cancel", scroll,
		func(ok bool) {
			if !ok || len(check.Selected) == 0 {
				return
			}

			t.downloadMany(p, check.Selected)
		}, t.app.window)

	confirm.Show()
}

// downloadMany downloads several versions of one plugin sequentially.
func (t *browseTab) downloadMany(p source.Plugin, versions []string) {
	t.downloadBtn.Disable()
	t.downloadVersBtn.Disable()
	t.downloadAll.Disable()

	go func() {
		var failures int

		for i, version := range versions {
			progress := fmt.Sprintf("Downloading %d/%d: %s %s…", i+1, len(versions), p.Name, version)
			fyne.Do(func() { t.status.SetText(progress) })

			if err := t.app.storeDownload(context.Background(), t.src, metaFromPlugin(p), version); err != nil {
				failures++
			}
		}

		fyne.Do(func() {
			t.downloadBtn.Enable()
			t.downloadVersBtn.Enable()
			t.downloadAll.Enable()
			t.status.SetText(fmt.Sprintf("Downloaded %d/%d versions of %s (%d failed).",
				len(versions)-failures, len(versions), p.Name, failures))
			t.app.localTab.refresh()
		})
	}()
}

func (t *browseTab) doDownloadAll() {
	if len(t.plugins) == 0 {
		return
	}

	plugins := t.plugins
	t.downloadAll.Disable()
	t.downloadBtn.Disable()

	go func() {
		var failures int

		for i, p := range plugins {
			version := p.Latest().Version

			progress := fmt.Sprintf("Downloading %d/%d: %s %s…", i+1, len(plugins), p.Name, version)
			fyne.Do(func() { t.status.SetText(progress) })

			if err := t.app.storeDownload(context.Background(), t.src, metaFromPlugin(p), version); err != nil {
				failures++
			}
		}

		fyne.Do(func() {
			t.downloadAll.Enable()
			t.downloadBtn.Enable()
			t.status.SetText(fmt.Sprintf("Downloaded %d/%d plugins (%d failed).",
				len(plugins)-failures, len(plugins), failures))
			t.app.localTab.refresh()
		})
	}()
}
