//go:build !wayland && !windows

package gui

import (
	"log"
	"os"
)

func checkDisplay() {
	if os.Getenv("DISPLAY") == "" {
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			log.Fatal("Wayland session detected. Rebuild with Wayland support:\n  GO_TAGS=wayland make\nOr run with: export DISPLAY=:0 && ./drunkdeer gui")
		}
		log.Fatal("No display server found")
	}
}
