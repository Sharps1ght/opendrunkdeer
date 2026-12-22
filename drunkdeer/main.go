package main

import (
	"time"

	"github.com/sstallion/go-hid"
)

const (
	defaultProfilePath        = "~/.drunkdeer"
	defaultWaitPerInstruction = 100 * time.Millisecond
)

var debug = false

func main() {
	hid.Init()
	defer hid.Exit()

	app := &App{profilePath: defaultProfilePath}

	app.parseArgs()
	app.setupProfilePath()
	app.handleArgs()

	// Only reset and load talk to the keyboard; anything else just prints the
	// command list, which shouldn't require a keyboard to be plugged in.
	if !app.args.Reset && app.args.Load == "" {
		app.showHelp()
		return
	}

	app.setupDevice()

	defer app.cleanup()

	app.run()
}
