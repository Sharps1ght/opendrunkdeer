package drunkdeer

import (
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
	app.handleArgs()
	app.setupDevice()

	defer app.cleanup()

	app.run()
}
