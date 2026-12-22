//go:build wayland && !windows

package gui

import (
	"log"
	"os"
)

func checkDisplay() {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		log.Fatal("Wayland build requires a Wayland compositor")
	}
}
