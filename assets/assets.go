// Package assets holds embedded resources like the application icon.
package assets

import (
	_ "embed"

	"fyne.io/fyne/v2"
)

//go:embed icon.png
var iconPNG []byte

// AppIcon is the Hubwagen application icon.
var AppIcon = fyne.NewStaticResource("hubwagen.png", iconPNG)
