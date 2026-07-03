package main

import (
	"fmt"
	"os"

	"github.com/MErevGe/hubwagen/internal/ui"
)

// version is set at build time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

func main() {
	// The Windows build runs without a console (-H=windowsgui), so startup
	// failures such as a missing OpenGL driver would be invisible otherwise.
	defer func() {
		if r := recover(); r != nil {
			reportFatal(fmt.Sprint(r))
			os.Exit(1)
		}
	}()

	if err := ui.Run(version); err != nil {
		reportFatal(err.Error())
		os.Exit(1)
	}
}
