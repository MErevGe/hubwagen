package main

import (
	"log"

	"github.com/MErevGe/hubwagen/internal/ui"
)

// version is set at build time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

func main() {
	if err := ui.Run(version); err != nil {
		log.Fatal(err)
	}
}
