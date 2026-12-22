package main

import (
	"os"
	"runtime"

	"github.com/2xxn/cli-drunkdeer/internal/drunkdeer"
	"github.com/2xxn/cli-drunkdeer/gui"
)

func main() {
	// Accept the debug flag before the GUI command as well as after it.
	if len(os.Args) > 1 && (os.Args[1] == "--debug" || os.Args[1] == "-d") {
		if len(os.Args) > 2 && os.Args[2] == "gui" {
			os.Args[1], os.Args[2] = os.Args[2], os.Args[1]
		} else if len(os.Args) == 2 && runtime.GOOS == "windows" {
			os.Args = []string{os.Args[0], "gui", os.Args[1]}
		}
	}
	launchGUI := false
	if len(os.Args) > 1 && os.Args[1] == "gui" {
		launchGUI = true
		os.Args = append(os.Args[:1], os.Args[2:]...)
	} else if len(os.Args) == 1 && runtime.GOOS == "windows" {
		launchGUI = true
	}

	if launchGUI {
		gui.Run()
	} else {
		drunkdeer.Run()
	}
}
