package drunkdeer

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/2xxn/cli-drunkdeer/internal/profiles"
	"github.com/fatih/color"
)

// Set by the Makefile for tagged builds.
var version = "devel"

func (a *App) handleArgs() {
	if a.args.Debug {
		debug = true
		DEBUG("DEBUG ENABLED")
	}

	switch a.args.Command {
	case "load":
		if len(a.args.CmdValue) > 0 {
			a.args.Load = a.args.CmdValue[0]
		}
	case "save":
		if len(a.args.CmdValue) > 0 {
			a.args.Save = a.args.CmdValue[0]
		}
	case "reset":
		a.args.Reset = true
	case "import":
		if len(a.args.CmdValue) > 0 {
			a.args.Import = a.args.CmdValue[0]
		}
	case "version":
		a.showVersion()
	case "list":
		displayDeviceList()
	case "profiles":
		a.displayProfiles()
	}

	switch {
	case a.args.Version:
		a.showVersion()
	case a.args.List:
		displayDeviceList()
	case a.args.Profiles:
		a.displayProfiles()
	case a.args.Import != "":
		a.storeProfile(a.args.Import, true)
	case a.args.Save != "":
		a.storeProfile(a.args.Save, false)
	}

	a.keyboardIndex = a.args.Index
	if a.keyboardIndex < 0 {
		a.keyboardIndex = 0
	}
}

func (a *App) showVersion() {
	fmt.Fprintln(color.Output, "Version", version)
	os.Exit(0)
}

func (a *App) storeProfile(source string, importing bool) {
	name := filepath.Base(source)
	if isURL(source) {
		u, err := url.Parse(source)
		handleError("Invalid profile URL", err)
		name = filepath.Base(u.Path)
	}
	if name == "" || strings.HasPrefix(name, ".") || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		handleError("Invalid profile name", fmt.Errorf("%q", name))
	}
	fileName := ensureJSONExtension(name)
	targetPath := filepath.Join(a.profilePath, fileName)
	if _, err := os.Stat(targetPath); err == nil && !importing {
		color.HiRed("Error: %s already exists\n", targetPath)
		os.Exit(1)
	}

	cfg := readConfig(source)
	cfg.WarnUnknownKeys()
	handleError("Error saving profile", profiles.WriteJSON(targetPath, cfg))
	if importing {
		color.HiGreen("Profile imported to %s\n", targetPath)
		fmt.Fprint(color.Output, "Use: ")
		color.HiBlue("drunkdeer load %s\n", strings.TrimSuffix(fileName, ".json"))
	} else {
		color.HiGreen("Profile saved to %s\n", targetPath)
	}
	os.Exit(0)
}

func (a *App) displayProfiles() {
	names, err := profiles.Names(a.profilePath)
	if err != nil {
		color.HiRed("Error reading profile directory: %v", err)
		os.Exit(1)
	}

	if len(names) == 0 {
		color.HiRed("No profiles found")
		os.Exit(0)
	}

	color.HiGreen("Available profiles:")
	for _, name := range names {
		color.White("%s", name)
	}
	os.Exit(0)
}

func displayDeviceList() {
	devices := FindDrunkDeerDevices()
	if len(devices) == 0 {
		color.HiRed("No devices found")
		os.Exit(0)
	}

	color.HiGreen("Connected devices:")
	for i, device := range devices {
		identity, err := grabDeviceIdentity(&device, debug)
		if err != nil {
			color.HiRed("Error reading identity for device %d: %v\n", i, err)
			continue
		}

		firmware := color.RGB(0x80, 0x80, 0x80).Sprintf(
			"(firmware version: v%v)",
			identity.FirmwareVersion,
		)
		fmt.Fprintf(color.Output, "%v: %v %v\n",
			color.WhiteString("%d", i),
			color.HiBlueString("DrunkDeer "+identity.KeyboardModel),
			firmware,
		)
	}
	os.Exit(0)
}

func ensureJSONExtension(filename string) string {
	if !strings.HasSuffix(filename, ".json") {
		return filename + ".json"
	}
	return filename
}
