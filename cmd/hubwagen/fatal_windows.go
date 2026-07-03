//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// reportFatal writes the error to hubwagen-error.log next to the exe and
// shows a native message box, since the GUI subsystem has no console.
func reportFatal(message string) {
	logPath := "hubwagen-error.log"
	if exe, err := os.Executable(); err == nil {
		logPath = filepath.Join(filepath.Dir(exe), "hubwagen-error.log")
	}

	entry := fmt.Sprintf("[%s] %s\n", time.Now().Format(time.RFC3339), message)
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		_, _ = f.WriteString(entry)
		_ = f.Close()
	}

	text := fmt.Sprintf("Hubwagen failed to start:\n\n%s\n\n"+
		"Details were written to %s.\n\n"+
		"If this mentions OpenGL/GLFW and the machine has no GPU acceleration "+
		"(VM, RDP), use the 'softgl' download, which bundles a CPU renderer.",
		message, logPath)

	textPtr, _ := windows.UTF16PtrFromString(text)
	captionPtr, _ := windows.UTF16PtrFromString("Hubwagen")
	_, _ = windows.MessageBox(0, textPtr, captionPtr, windows.MB_OK|windows.MB_ICONERROR)
}
