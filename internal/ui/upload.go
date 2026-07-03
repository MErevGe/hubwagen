package ui

import (
	"context"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/MErevGe/hubwagen/internal/nexus"
	"github.com/MErevGe/hubwagen/internal/workspace"
)

func newUploadTab(application *App) fyne.CanvasObject {
	prefs := application.prefs()

	urlEntry := widget.NewEntry()
	urlEntry.SetPlaceHolder("https://nexus.example.com")
	urlEntry.SetText(prefs.String(prefNexusURL))

	repoEntry := widget.NewEntry()
	repoEntry.SetPlaceHolder("headlamp-plugins (raw hosted repository)")
	repoEntry.SetText(prefs.String(prefNexusRepo))

	userEntry := widget.NewEntry()
	userEntry.SetText(prefs.String(prefNexusUser))

	passEntry := widget.NewPasswordEntry()
	passEntry.SetText(prefs.String(prefNexusPass))

	// The preferences file is plain JSON, so persisting the password is a
	// deliberate opt-in and off by default.
	rememberPass := widget.NewCheck("Remember password (stored unencrypted)", nil)
	rememberPass.SetChecked(prefs.String(prefNexusPass) != "")

	allowHTTP := widget.NewCheck("Allow insecure HTTP (credentials sent in cleartext)", nil)
	allowHTTP.SetChecked(prefs.Bool(prefNexusAllowHTTP))

	logView := widget.NewMultiLineEntry()
	logView.Wrapping = fyne.TextWrapOff
	logView.TextStyle = fyne.TextStyle{Monospace: true}

	progress := widget.NewProgressBar()

	appendLog := func(line string) {
		logView.SetText(logView.Text + line + "\n")
		logView.CursorRow = len(logView.Text)
	}

	saveSettings := func() {
		prefs.SetString(prefNexusURL, urlEntry.Text)
		prefs.SetString(prefNexusRepo, repoEntry.Text)
		prefs.SetString(prefNexusUser, userEntry.Text)
		prefs.SetBool(prefNexusAllowHTTP, allowHTTP.Checked)

		if rememberPass.Checked {
			prefs.SetString(prefNexusPass, passEntry.Text)
		} else {
			prefs.RemoveValue(prefNexusPass)
		}
	}

	newClient := func() (*nexus.Client, error) {
		saveSettings()
		application.localTab.refresh()

		return nexus.NewClient(urlEntry.Text, repoEntry.Text, userEntry.Text, passEntry.Text,
			allowHTTP.Checked)
	}

	testButton := widget.NewButton("Test connection", func() {
		client, err := newClient()
		if err != nil {
			appendLog("✗ " + err.Error())
			return
		}

		appendLog("Testing " + client.RepositoryURL() + " …")

		go func() {
			err := client.TestConnection(context.Background())

			fyne.Do(func() {
				if err != nil {
					appendLog("✗ " + err.Error())
				} else {
					appendLog("✓ Connection and repository OK.")
				}
			})
		}()
	})

	var uploadButton *widget.Button

	uploadButton = widget.NewButton("Upload plugins + index.json", func() {
		client, err := newClient()
		if err != nil {
			appendLog("✗ " + err.Error())
			return
		}

		plugins, err := application.workspace.Plugins()
		if err != nil {
			appendLog("✗ " + err.Error())
			return
		}

		if len(plugins) == 0 {
			appendLog("Nothing to upload: the local repository is empty.")
			return
		}

		uploadButton.Disable()
		progress.SetValue(0)
		appendLog(fmt.Sprintf("Uploading %d plugins to %s …", len(plugins), client.RepositoryURL()))

		go func() {
			err := uploadAll(application, client, plugins, func(done, total int, message string) {
				fyne.Do(func() {
					progress.SetValue(float64(done) / float64(total))
					appendLog(message)
				})
			})

			fyne.Do(func() {
				uploadButton.Enable()

				if err != nil {
					appendLog("✗ Upload aborted: " + err.Error())
					return
				}

				progress.SetValue(1)
				appendLog("✓ Done. Catalog URL for Headlamp: " + client.RepositoryURL() + "/index.json")
			})
		}()
	})

	form := widget.NewForm(
		widget.NewFormItem("Nexus URL", urlEntry),
		widget.NewFormItem("Repository", repoEntry),
		widget.NewFormItem("Username", userEntry),
		widget.NewFormItem("Password", passEntry),
		widget.NewFormItem("", rememberPass),
		widget.NewFormItem("", allowHTTP),
	)

	buttons := container.NewHBox(testButton, uploadButton)
	top := container.NewVBox(form, buttons, progress)

	return container.NewBorder(top, nil, nil, nil, logView)
}

type progressFunc func(done, total int, message string)

// uploadAll pushes every archive and finally the generated index.json.
func uploadAll(application *App, client *nexus.Client, plugins []workspace.Plugin, report progressFunc) error {
	ctx := context.Background()
	total := len(plugins) + 1

	for i, plugin := range plugins {
		remotePath := workspace.RemotePath(plugin)

		if err := client.UploadFile(ctx, application.workspace.ArchivePath(plugin), remotePath); err != nil {
			return err
		}

		report(i+1, total, fmt.Sprintf("  %s %s → %s", plugin.Name, plugin.Version, remotePath))
	}

	content, err := workspace.BuildIndex(plugins, client.RepositoryURL())
	if err != nil {
		return err
	}

	if err := client.UploadBytes(ctx, content, "index.json"); err != nil {
		return err
	}

	report(total, total, "  index.json → index.json")

	return nil
}
