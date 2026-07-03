package main

import (
	"log"

	"github.com/MErevGe/hubwagen/internal/ui"
)

func main() {
	if err := ui.Run(); err != nil {
		log.Fatal(err)
	}
}
