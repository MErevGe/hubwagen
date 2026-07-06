package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/MErevGe/hubwagen/internal/selfupdate"
)

type updateBanner struct {
	app     *App
	client  *selfupdate.Client
	content *fyne.Container

	label   *widget.Label
	buttons *fyne.Container
}

func newUpdateBanner(application *App) *updateBanner {
	banner := &updateBanner{
		app:    application,
		client: selfupdate.NewClient(),
		label:  widget.NewLabel(""),
	}

	banner.buttons = container.NewHBox()
	banner.content = container.NewVBox(container.NewBorder(nil, nil, banner.label, banner.buttons))
	banner.content.Hide()

	return banner
}

// checkInBackground looks for a newer release once at startup and shows the
// banner if one is found and not skipped.
func (b *updateBanner) checkInBackground() {
	go func() {
		release, err := b.client.Check(context.Background(), b.app.version)
		if err != nil || release == nil {
			return
		}

		if release.Version == b.app.prefs().String(prefSkippedVersion) {
			return
		}

		fyne.Do(func() { b.show(release) })
	}()
}

func (b *updateBanner) show(release *selfupdate.Release) {
	b.label.SetText(fmt.Sprintf("Update available: %s (current %s)", release.Version, b.app.version))

	updateBtn := widget.NewButton("Update now", func() { b.doUpdate(release) })
	updateBtn.Importance = widget.HighImportance

	b.buttons.RemoveAll()
	b.buttons.Add(updateBtn)
	b.buttons.Add(widget.NewButton("Skip this version", func() {
		b.app.prefs().SetString(prefSkippedVersion, release.Version)
		b.content.Hide()
	}))
	b.buttons.Add(widget.NewButton("Ignore", func() { b.content.Hide() }))

	b.content.Show()
	b.content.Refresh()
}

func (b *updateBanner) doUpdate(release *selfupdate.Release) {
	b.label.SetText("Downloading " + release.Version + "…")
	b.buttons.Hide()

	go func() {
		err := b.applyUpdate(release)

		fyne.Do(func() {
			if err != nil {
				b.label.SetText("Update failed: " + err.Error())
				b.buttons.Show()

				return
			}

			b.label.SetText("Updated to " + release.Version + " — restarting…")
		})
	}()
}

// applyUpdate downloads, verifies and installs the new binary, then relaunches
// the application.
func (b *updateBanner) applyUpdate(release *selfupdate.Release) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}

	binary, err := b.client.Download(context.Background(), release)
	if err != nil {
		return err
	}

	if err := selfupdate.Apply(binary, exe); err != nil {
		return err
	}

	// Relaunch the freshly installed binary and quit this instance.
	cmd := exec.Command(exe)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr

	if err := cmd.Start(); err != nil {
		return err
	}

	fyne.Do(func() { b.app.fyneApp.Quit() })
	os.Exit(0)

	return nil
}
