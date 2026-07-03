//go:build windows

package main

import (
	"os"
	"path/filepath"
)

// prepareRenderer forces Mesa's llvmpipe backend when the bundled Mesa DLL
// sits next to the exe (the softgl build). Mesa's WGL driver otherwise tries
// its Direct3D 12 backend first, which crashes natively on display-only
// adapters such as VMs without GPU acceleration.
func prepareRenderer() {
	exe, err := os.Executable()
	if err != nil {
		return
	}

	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "opengl32.dll")); err != nil {
		return
	}

	if os.Getenv("GALLIUM_DRIVER") == "" {
		os.Setenv("GALLIUM_DRIVER", "llvmpipe")
	}
}
