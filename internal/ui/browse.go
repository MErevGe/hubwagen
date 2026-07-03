package ui

import (
	"context"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/MErevGe/hubwagen/internal/hub"
)

const searchPageSize = 50

func newBrowseTab(application *App) fyne.CanvasObject {
	var packages []hub.Package

	selected := -1

	status := widget.NewLabel("Search Artifact Hub for Headlamp plugins.")
	status.Wrapping = fyne.TextWrapWord

	details := widget.NewLabel("")
	details.Wrapping = fyne.TextWrapWord

	list := widget.NewList(
		func() int { return len(packages) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, object fyne.CanvasObject) {
			pkg := packages[id]
			label := pkg.DisplayName
			if label == "" {
				label = pkg.Name
			}

			object.(*widget.Label).SetText(fmt.Sprintf("%s  (%s)", label, pkg.Version))
		},
	)

	downloadButton := widget.NewButton("Download", nil)
	downloadButton.Disable()

	list.OnSelected = func(id widget.ListItemID) {
		selected = id
		pkg := packages[id]
		details.SetText(fmt.Sprintf("%s %s\nRepository: %s\n\n%s",
			pkg.Name, pkg.Version, pkg.RepoName, pkg.Description))
		downloadButton.Enable()
	}

	searchEntry := widget.NewEntry()
	searchEntry.SetPlaceHolder("Search plugins… (empty lists everything)")

	doSearch := func() {
		query := searchEntry.Text
		status.SetText("Searching…")

		go func() {
			results, err := application.hubClient.Search(context.Background(), query, 0, searchPageSize)

			fyne.Do(func() {
				if err != nil {
					status.SetText("Search failed: " + err.Error())
					return
				}

				packages = results
				selected = -1

				downloadButton.Disable()
				list.UnselectAll()
				list.Refresh()
				details.SetText("")
				status.SetText(fmt.Sprintf("%d plugins found.", len(results)))
			})
		}()
	}

	searchEntry.OnSubmitted = func(string) { doSearch() }

	downloadButton.OnTapped = func() {
		if selected < 0 || selected >= len(packages) {
			return
		}

		pkg := packages[selected]
		status.SetText("Downloading " + pkg.Name + "…")
		downloadButton.Disable()

		go func() {
			err := downloadPackage(application, pkg)

			fyne.Do(func() {
				downloadButton.Enable()

				if err != nil {
					status.SetText("Download failed: " + err.Error())
					return
				}

				status.SetText(fmt.Sprintf("Downloaded %s %s ✓ (see Local Repository tab)",
					pkg.Name, pkg.Version))
				application.localTab.refresh()
			})
		}()
	}

	searchBar := container.NewBorder(nil, nil, nil, widget.NewButton("Search", doSearch), searchEntry)
	right := container.NewBorder(nil, downloadButton, nil, nil, container.NewVScroll(details))
	split := container.NewHSplit(list, right)
	split.SetOffset(0.45)

	go func() { fyne.Do(doSearch) }()

	return container.NewBorder(searchBar, status, nil, nil, split)
}

func downloadPackage(application *App, pkg hub.Package) error {
	ctx := context.Background()

	release, err := application.hubClient.Resolve(ctx, pkg.RepoName, pkg.Name)
	if err != nil {
		return err
	}

	fileName, err := application.hubClient.Download(ctx, release, application.workspace.Dir)
	if err != nil {
		return err
	}

	return application.workspace.Add(release, fileName)
}
