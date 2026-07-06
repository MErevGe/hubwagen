// Package ui contains the Fyne user interface of Hubwagen.
package ui

import (
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"

	"github.com/MErevGe/hubwagen/assets"
	"github.com/MErevGe/hubwagen/internal/source"
	"github.com/MErevGe/hubwagen/internal/workspace"
)

const (
	prefNexusURL       = "nexus.url"
	prefNexusRepo      = "nexus.repository"
	prefNexusUser      = "nexus.username"
	prefNexusPass      = "nexus.password"
	prefNexusAllowHTTP = "nexus.allowHttp"
	prefHubBaseURL     = "artifacthub.url"
	prefSkippedVersion = "update.skippedVersion"
)

// App holds the shared state of the running application.
type App struct {
	fyneApp   fyne.App
	window    fyne.Window
	registry  *source.Registry
	workspace *workspace.Workspace
	version   string

	localTab *localTab
}

// Run opens the main window and blocks until the application exits.
func Run(version string) error {
	fyneApp := app.NewWithID("com.merevge.hubwagen")
	fyneApp.SetIcon(assets.AppIcon)

	workspaceDir := defaultWorkspaceDir()

	ws, err := workspace.Open(workspaceDir)
	if err != nil {
		return err
	}

	application := &App{
		fyneApp:   fyneApp,
		registry:  source.NewRegistry(fyneApp.Preferences().String(prefHubBaseURL)),
		workspace: ws,
		version:   version,
	}

	title := "Hubwagen"
	if version != "" && version != "dev" {
		title += " " + version
	}

	application.window = fyneApp.NewWindow(title)
	application.window.Resize(fyne.NewSize(1000, 640))

	application.localTab = newLocalTab(application)

	tabs := container.NewAppTabs(
		container.NewTabItem("Browse plugins", newBrowseTab(application)),
		container.NewTabItem("Local Repository", application.localTab.content),
		container.NewTabItem("Upload to Nexus", newUploadTab(application)),
	)
	tabs.OnSelected = func(*container.TabItem) { application.localTab.refresh() }

	banner := newUpdateBanner(application)
	application.window.SetContent(container.NewBorder(banner.content, nil, nil, nil, tabs))

	banner.checkInBackground()

	application.window.ShowAndRun()

	return nil
}

func defaultWorkspaceDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}

	return filepath.Join(home, "Hubwagen")
}

func (a *App) prefs() fyne.Preferences {
	return a.fyneApp.Preferences()
}

// repositoryURL derives the public raw repository URL from the saved
// Nexus settings; empty if not configured yet.
func (a *App) repositoryURL() string {
	base := a.prefs().String(prefNexusURL)
	repo := a.prefs().String(prefNexusRepo)

	if base == "" || repo == "" {
		return ""
	}

	for len(base) > 0 && base[len(base)-1] == '/' {
		base = base[:len(base)-1]
	}

	return base + "/repository/" + repo
}
