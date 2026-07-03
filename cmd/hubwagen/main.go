package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/MErevGe/hubwagen/internal/ui"
)

// version is set at build time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

// glFailureWatcher scans Fyne's log output for the window creation error that
// GLFW reports when no usable OpenGL driver exists. Fyne only logs it and
// keeps running headless, which would look like a hang to the user.
type glFailureWatcher struct{}

func (glFailureWatcher) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "window creation error") ||
		strings.Contains(string(p), "APIUnavailable") {
		reportFatal("No usable OpenGL driver found. " +
			"On machines without GPU acceleration (VMs, RDP) use the 'softgl' " +
			"download, which bundles a CPU renderer.")
		os.Exit(1)
	}

	return len(p), nil
}

// ignoreWriteErrors keeps a MultiWriter alive when a sink fails: in GUI mode
// (-H=windowsgui) os.Stderr has no valid handle and every write errors, which
// would otherwise stop MultiWriter before later sinks run.
type ignoreWriteErrors struct{ w io.Writer }

func (i ignoreWriteErrors) Write(p []byte) (int, error) {
	_, _ = i.w.Write(p)

	return len(p), nil
}

func main() {
	prepareRenderer()
	log.SetOutput(io.MultiWriter(glFailureWatcher{}, ignoreWriteErrors{os.Stderr}))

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
