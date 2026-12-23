package drunkdeer

import (
	"github.com/2xxn/cli-drunkdeer/internal/debuglog"
	"github.com/2xxn/cli-drunkdeer/internal/profiles"
	"github.com/sstallion/go-hid"
)

var debug = false

func Run() {
	hid.Init()
	defer hid.Exit()

	app := &App{}

	app.parseArgs()
	dir, err := profiles.Dir()
	handleError("Error locating profile directory", err)
	app.profilePath = dir
	if app.args.Debug {
		debuglog.Enable(dir)
	}
	app.handleArgs()

	// Print the command list without opening the keyboard, so a missing or
	// mistyped command still shows help when no keyboard is plugged in.
	if !app.needsDevice() {
		app.showHelp()
		return
	}

	app.setupDevice()

	defer app.cleanup()

	app.run()
}
