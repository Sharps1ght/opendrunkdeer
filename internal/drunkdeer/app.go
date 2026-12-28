package drunkdeer

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/2xxn/cli-drunkdeer/driver"
	"github.com/alexflint/go-arg"
	"github.com/fatih/color"
	"github.com/sstallion/go-hid"
)

type App struct {
	keyboardIndex int
	device        *hid.Device
	ledDevice     *hid.Device
	controller    *driver.DrunkDeerController
	profilePath   string
	args          Args
}

// The GUI must not undo an acknowledged checkbox change if only RGB failed.
const ExitTurboLightingFailed = 10

func (a *App) parseArgs() {
	arg.MustParse(&a.args)
	debug = a.args.Debug
}

func (a *App) setupDevice() {
	var err error

	devices := FindDrunkDeerDevices()
	if len(devices) == 0 {
		handleError("Error", fmt.Errorf("no devices found"))
	}
	if a.keyboardIndex >= len(devices) {
		a.keyboardIndex = 0
	}

	a.device, err = hid.OpenPath(devices[a.keyboardIndex].Path)
	handleError("Error opening main device:", err)
	DEBUG("Main device opened: %s", devices[a.keyboardIndex].Path)

	if len(devices) > a.keyboardIndex+1 {
		a.ledDevice, err = hid.OpenPath(devices[a.keyboardIndex+1].Path)
		if err == nil {
			DEBUG("LED device opened: %s", devices[a.keyboardIndex+1].Path)
		}
	}
	if a.ledDevice == nil && a.keyboardIndex > 0 {
		a.ledDevice, err = hid.OpenPath(devices[0].Path)
		if err == nil {
			DEBUG("LED device opened (fallback): %s", devices[0].Path)
		}
	}

	a.controller = driver.NewDrunkDeerController(a.device)
	a.controller.SetDebug(debug)
	identity := a.controller.GetIdentity()
	if identity == nil || identity.KeyboardModel == "" {
		a.cleanup()
		handleError("Error reading keyboard identity", a.controller.ReadError())
		handleError("Error reading keyboard identity", fmt.Errorf("no response or unsupported keyboard model"))
	}
	DEBUG("Created controller")
}

func (a *App) flushSettings() {
	handleError("Keyboard settings not fully applied", a.controller.Flush())
}

func (a *App) sendLEDReport(p []byte) {
	dev := a.ledDevice
	if dev == nil {
		dev = a.device
	}
	report := make([]byte, 64)
	report[0] = driver.KEYBOARD_REPORT_ID
	if len(p) > 63 {
		p = p[:63]
	}
	copy(report[1:], p)
	DEBUG("Sending LED report: %x", report)
	_, err := dev.Write(report)
	if err != nil {
		DEBUG("LED write error: %v", err)
	}
}

func (a *App) cleanup() {
	if a.controller != nil {
		a.controller.Close()
	}
	if a.device != nil {
		a.device.Close()
	}
	if a.ledDevice != nil {
		a.ledDevice.Close()
	}
}

// needsDevice reports whether run has a command that talks to the keyboard.
func (a *App) needsDevice() bool {
	if a.args.Reset || a.args.Load != "" {
		return true
	}
	switch a.args.Command {
	case "preview-light", "sync-turbo", "set":
		return true
	}
	return false
}

func (a *App) run() {
	switch {
	case a.args.Reset:
		a.handleReset()
	case a.args.Load != "":
		a.handleLoadProfile()
	case a.args.Command == "preview-light" || a.args.Command == "sync-turbo":
		var config Config
		handleError("Invalid lighting preview", json.NewDecoder(os.Stdin).Decode(&config))
		identity := a.controller.GetIdentity()
		if config.Model != identity.KeyboardModel {
			handleError("Lighting preview rejected", fmt.Errorf("expected %s, got %s", identity.KeyboardModel, config.Model))
		}
		if a.args.Command == "sync-turbo" {
			// A manual toggle changes Turbo only, not pending profile RT edits.
			a.controller.SendRapidTriggerTurbo(identity.RapidTrigger, config.TurboEnabled())
			handleError("Turbo switch failed", a.controller.Flush())
			if err := a.applyLighting(&config, config.TurboEnabled()); err != nil {
				color.HiRed("Turbo confirmed but lighting failed: %v", err)
				os.Exit(ExitTurboLightingFailed)
			}
			return
		}
		// Ordinary previews never change the physical Turbo or RT switches.
		handleError("Lighting preview failed", a.applyLighting(&config, identity.Turbo))
	case a.args.Command == "set":
		a.handleSet()
	default:
		a.showHelp()
	}
}

func (a *App) handleReset() {
	color.HiRed("Resetting device to default settings")
	a.controller.WriteDefaults()
	a.controller.SendLEDModeDisable()
	a.flushSettings()
	if err := os.Remove(filepath.Join(a.profilePath, ".state.json")); err != nil && !os.IsNotExist(err) {
		handleError("Keyboard reset but stale .state.json could not be removed", err)
	}
	color.White("Reset complete")
}

func (a *App) handleLoadProfile() {
	t0 := time.Now()
	config := a.getConfig(a.args.Load)
	if config.Model != "" && config.Model != a.controller.GetIdentity().KeyboardModel {
		color.HiRed("Profile model does not match device model (expected %s, got %s)",
			a.controller.GetIdentity().KeyboardModel, config.Model)
		os.Exit(1)
	}

	identity := a.controller.GetIdentity()
	config.Model = identity.KeyboardModel
	if config.Turbo == nil {
		turbo := identity.Turbo
		config.Turbo = &turbo
	}
	DEBUG("Model: %v | Turbo: %v | RT: %v | Default actuation: %v",
		config.Model, config.TurboEnabled(), config.RapidTrigger.Enabled, config.DefaultActuation)
	config.WarnUnknownKeys()
	var previous *Config
	if config.Light == nil || config.PreserveRemap {
		var err error
		previous, err = ReadState(a.profilePath, config.Model)
		if err != nil {
			color.HiYellow("Cannot inherit previous state: %v", err)
		}
		if config.PreserveRemap && previous != nil {
			config.Remap = previous.Remap
		}
	}
	actuations, downstrokes, upstrokes := prepareKeySettings(config, identity.Precision)

	DEBUG("prepareKeySettings: %v", time.Since(t0))
	t1 := time.Now()

	a.applySettings(config, actuations, downstrokes, upstrokes)
	DEBUG("applySettings: %v", time.Since(t1))

	if !config.PreserveRemap {
		// Flush waits for writes, but lighting replies can still be in flight.
		const settle = 40 * time.Millisecond
		DEBUG("Waiting %v for lighting to settle before remapping", settle)
		time.Sleep(settle)
		t2 := time.Now()
		handleError("Profile not fully applied", a.applyRemap(config))
		DEBUG("applyRemap: %v", time.Since(t2))
	}

	// B5 can echo the requested modes even when the firmware retains the
	// previous ones. Verify after all writes settle, before saving state.
	time.Sleep(500 * time.Millisecond)
	id, err := a.controller.RefreshIdentity()
	handleError("Profile verification failed", err)
	if id.Turbo != config.TurboEnabled() || id.RapidTrigger != config.RapidTrigger.Enabled {
		handleError("Profile verification failed", fmt.Errorf("keyboard mode mismatch: requested Turbo=%t RT=%t, read Turbo=%t RT=%t",
			config.TurboEnabled(), config.RapidTrigger.Enabled, id.Turbo, id.RapidTrigger))
	}
	DEBUG("Profile verified: Turbo=%t Rapid Trigger=%t", id.Turbo, id.RapidTrigger)

	// Only the state snapshot inherits lighting. The profile itself must
	// remain light-less through applySettings so no LED packets are sent.
	if config.Light == nil && previous != nil {
		config.Light = previous.Light
	}
	a.saveSetState(config)

	color.White("Loaded %s%s%s",
		color.GreenString(a.args.Load),
		color.WhiteString(" for "),
		color.HiBlueString("DrunkDeer %s", config.Model))
	DEBUG("Total load time: %v", time.Since(t0))
}

func prepareKeySettings(config *Config, precision driver.Precision) ([]byte, []byte, []byte) {
	actuations, downstrokes, upstrokes := config.EffectiveKeySettings(precision)
	defaultAct := precision.EncodeActuation(config.DefaultActuation)
	defaultDS := precision.EncodeRT(config.RapidTrigger.DefaultDownstroke)
	defaultUS := precision.EncodeRT(config.RapidTrigger.DefaultUpstroke)
	effectiveDS := min(defaultDS, precision.DownLimit(defaultAct))
	DEBUG("B6 defaults: actuation=%d RT Down=%d RT Up=%d (x%d)", defaultAct, effectiveDS, defaultUS, precision.Scale())
	for i, act := range actuations {
		if act != defaultAct || downstrokes[i] != effectiveDS || upstrokes[i] != defaultUS {
			DEBUG("B6 key %d: actuation=%d RT Down=%d RT Up=%d", i, act, downstrokes[i], upstrokes[i])
		}
	}
	return actuations, downstrokes, upstrokes
}

// EffectiveKeySettings resolves profile overrides and travel limits in firmware
// units for both the keyboard preview and the B6 reports.
func (config *Config) EffectiveKeySettings(precision driver.Precision) ([]byte, []byte, []byte) {
	actuations := make([]byte, driver.LAYOUT_SIZE)
	downstrokes := make([]byte, driver.LAYOUT_SIZE)
	upstrokes := make([]byte, driver.LAYOUT_SIZE)
	defaultAct := precision.EncodeActuation(config.DefaultActuation)
	defaultDS := precision.EncodeRT(config.RapidTrigger.DefaultDownstroke)
	defaultUS := precision.EncodeRT(config.RapidTrigger.DefaultUpstroke)

	for i := range actuations {
		actuations[i] = defaultAct
		downstrokes[i] = defaultDS
		upstrokes[i] = defaultUS
	}

	for key, value := range config.ActuationPoints {
		if i, ok := driver.ResolveKeyToIndex(key, config.Model); ok {
			actuations[i] = precision.EncodeActuation(value)
		}
	}

	for key, value := range config.RapidTriggers {
		if i, ok := driver.ResolveKeyToIndex(key, config.Model); ok {
			downstrokes[i] = precision.EncodeRT(value[0])
			upstrokes[i] = precision.EncodeRT(value[1])
		}
	}
	for i, act := range actuations {
		downstrokes[i] = min(downstrokes[i], precision.DownLimit(act))
	}

	return actuations, downstrokes, upstrokes
}

func parseHexColor(s string) [3]byte {
	var rgb [3]byte
	s = strings.TrimPrefix(s, "#")
	if len(s) == 6 {
		b, err := hex.DecodeString(s)
		if err == nil && len(b) == 3 {
			rgb = [3]byte{b[0], b[1], b[2]}
		}
	}
	return rgb
}

func profileLighting(config *Config) driver.DDLight {
	colors := make(map[int][3]byte)
	for keyName, hexStr := range config.Light.Colors {
		idx := driver.GetIndexByKey(keyName, config.Model)
		if idx != -1 {
			colors[idx] = parseHexColor(hexStr)
		}
	}

	defaultCol := [3]byte{0, 0, 0}
	var colIdx byte
	if config.Light.Color != nil {
		if config.Light.Color.Fill != "" {
			defaultCol = parseHexColor(config.Light.Color.Fill)
		}
		if config.Light.Color.Index != 0 {
			colIdx = byte(config.Light.Color.Index)
		}
	}
	if colIdx == 0 && config.Light.ColorIndex != 0 {
		colIdx = byte(config.Light.ColorIndex)
	}

	turboDefaultCol := defaultCol
	if config.Light.TurboColor != nil {
		if config.Light.TurboColor.Fill != "" {
			turboDefaultCol = parseHexColor(config.Light.TurboColor.Fill)
		}
	}

	seq := config.Light.Sequence
	if config.TurboEnabled() {
		// The stored effect belongs to normal mode, including when it is Off.
		seq = driver.SEQUENCE_CUSTOM
	} else if !config.Light.Enabled {
		seq = driver.SEQUENCE_OFF
	} else if seq > driver.SEQUENCE_CUSTOM || seq < 0 {
		seq = driver.SEQUENCE_WAVE
	}
	return driver.DDLight{
		Sequence:     byte(seq),
		Speed:        byte(config.Light.Speed),
		Direction:    byte(config.Light.Direction),
		Brightness:   byte(config.Light.Brightness),
		Color:        colIdx,
		Colors:       colors,
		DefaultColor: defaultCol,

		TurboDefaultColor: turboDefaultCol,
	}
}

func (a *App) applySettings(config *Config, actuations, downstrokes, upstrokes []byte) {
	a.controller.LoadActuations(actuations)
	a.controller.LoadDownstrokes(downstrokes)
	a.controller.LoadUpstrokes(upstrokes)
	a.flushSettings()

	// G60 firmware 0.020 can still be processing the last B6 row after
	// the write queue drains. Sending B5 too early loses mode changes.
	DEBUG("Waiting 100ms for B6 settings to settle before B5")
	time.Sleep(100 * time.Millisecond)
	a.controller.SendRapidTriggerTurbo(config.RapidTrigger.Enabled, config.TurboEnabled())
	a.flushSettings()

	handleError("Profile lighting failed", a.applyLighting(config, config.TurboEnabled()))
}

func (a *App) applyLighting(config *Config, turboBank bool) error {
	if config.Light == nil {
		return nil
	}
	light := profileLighting(config)
	// Only custom color chunks carry the Turbo bank flag, never mode selection.
	switch light.Sequence {
	case driver.SEQUENCE_OFF:
		a.controller.SendLEDModeDisable()
	case driver.SEQUENCE_CUSTOM:

		// webdriver sends mode select (byte[7]=0xFF = "data follows") before color chunks
		a.controller.SendLEDModeSelect(0, driver.SEQUENCE_CUSTOM, light.Speed, light.Brightness, 0xFF)
		if err := a.controller.Flush(); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)

		if config.TurboEnabled() {
			DEBUG("Sending turbo custom color data (uniform, fill %02x%02x%02x)",
				light.TurboDefaultColor[0], light.TurboDefaultColor[1], light.TurboDefaultColor[2])
			a.controller.SendCustomColorData(
				make(map[int][3]byte),
				light.Brightness,
				light.TurboDefaultColor,
				turboBank,
			)
		} else {
			DEBUG("Sending custom color data (%d keys, default fill %02x%02x%02x)",
				len(light.Colors),
				light.DefaultColor[0], light.DefaultColor[1], light.DefaultColor[2])
			a.controller.SendCustomColorData(light.Colors, light.Brightness, light.DefaultColor, turboBank)
		}
		return a.controller.Flush()
	default:
		a.controller.SendLEDModeSelect(light.Direction, light.Sequence, light.Speed, light.Brightness, light.Color)
	}
	if err := a.controller.Flush(); err != nil {
		return err
	}
	time.Sleep(10 * time.Millisecond)
	return nil
}

func (a *App) applyRemap(config *Config) error {
	model := a.controller.GetIdentity().KeyboardModel

	layers := []struct {
		layer    byte
		entries  map[string]string
		defaults map[int]string
	}{
		{1, config.Remap.Default, driver.DefaultBaseActions(model)},
		{2, config.Remap.Fn, driver.DefaultFnActions(model)},
		{3, config.Remap.Menu, driver.DefaultMenuActions(model)},
	}

	for _, l := range layers {
		keys := make(map[int]*driver.RemapKey)

		for idx, defAction := range l.defaults {
			if rk, ok := driver.GetDefaultRemapAction(defAction); ok {
				keys[idx] = &rk
			}
		}

		for physKey, action := range l.entries {
			idx := driver.GetRemapIndexByKey(physKey, model)
			if idx == -1 {
				DEBUG("Remap: unknown physical key %q (layer %d)", physKey, l.layer)
				continue
			}
			if action == "" {
				delete(keys, idx)
				continue
			}
			rk, ok := driver.GetRemapAction(action)
			if !ok {
				DEBUG("Remap: unknown action %q", action)
				continue
			}
			keys[idx] = &rk
			DEBUG("Remap: %s(%d) -> %s (cmd=%02x code=%02x type=%d)", physKey, idx, action, rk.KeyCmd, rk.KeyCode, rk.KeyType)
		}

		// Send even an empty layer so the previous profile's mappings can be replaced.
		if err := a.controller.SendRemapData(keys, l.layer); err != nil {
			return err
		}
	}
	return nil
}

func parseDistance(value string) float32 {
	mm, err := strconv.ParseFloat(value, 32)
	if err != nil || math.IsNaN(mm) || math.IsInf(mm, 0) || mm < 0 {
		handleError("Invalid distance", fmt.Errorf("expected a non-negative number of millimeters, got %q", value))
	}
	return float32(mm)
}

func (a *App) handleSet() {
	args := a.args.CmdValue
	if len(args) < 2 {
		color.HiRed("Usage: drunkdeer set <section> <key> [value...]")
		os.Exit(1)
	}

	section := args[0]
	key := args[1]
	values := args[2:]
	model := a.controller.GetIdentity().KeyboardModel
	state := a.loadSetState()
	precision := a.controller.GetIdentity().Precision

	switch section {
	case "turbo":
		v := strings.ToLower(key) == "true" || key == "1"
		state.Turbo = &v
		a.controller.SendRapidTriggerTurbo(a.controller.GetIdentity().RapidTrigger, v)
		a.flushSettings()
		color.HiGreen("Turbo = %v", v)

	case "defaultActuation":
		b := precision.EncodeActuation(parseDistance(key))
		state.DefaultActuation = float32(b) / float32(precision.Scale())
		actuations, _, _ := prepareKeySettings(state, precision)
		a.controller.LoadActuations(actuations)
		a.flushSettings()
		color.HiGreen("Default actuation = %.2fmm", float64(b)/float64(precision.Scale()))

	case "light":
		if state.Light == nil {
			state.Light = &LightSettings{Enabled: true, Sequence: driver.SEQUENCE_CUSTOM, Brightness: 9, Speed: 9}
		}
		switch key {
		case "colorIndex":
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set light colorIndex <0-8>")
				os.Exit(1)
			}
			v, err := strconv.Atoi(values[0])
			if err != nil || v < 0 || v > 8 {
				color.HiRed("Invalid color index (0-8): %s", values[0])
				os.Exit(1)
			}
			state.Light.ColorIndex = v
			br := byte(state.Light.Brightness)
			if br == 0 {
				br = 9
			}
			a.controller.SendLEDModeSelect(0x00, byte(state.Light.Sequence), byte(state.Light.Speed), br, byte(v))
			a.flushSettings()
			color.HiGreen("Light color index = %d", v)

		case "colorTurbo":
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set light colorTurbo <hex>")
				os.Exit(1)
			}
			rgb := parseHexColor(values[0])
			a.controller.Light.TurboDefaultColor = rgb
			state.Light.TurboColor = &ColorSetting{Fill: values[0]}
			br := setDefaultBrightness(a.controller)
			a.controller.SendCustomColorData(
				make(map[int][3]byte), br, rgb, true,
			)
			a.flushSettings()
			color.HiGreen("Turbo light color = %s", values[0])

		case "brightness":
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set light brightness <0-9>")
				os.Exit(1)
			}
			v, err := strconv.Atoi(values[0])
			if err != nil || v < 0 || v > 9 {
				color.HiRed("Invalid brightness (0-9): %s", values[0])
				os.Exit(1)
			}
			state.Light.Brightness = v
			a.controller.SendLEDModeSelect(0x00, byte(state.Light.Sequence), byte(state.Light.Speed), byte(v), byte(state.Light.ColorIndex))
			a.flushSettings()
			color.HiGreen("Brightness = %d", v)

		case "sequence":
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set light sequence <0-19>")
				os.Exit(1)
			}
			v, err := strconv.Atoi(values[0])
			if err != nil || v < 0 || v > 19 {
				color.HiRed("Invalid sequence (0-19): %s", values[0])
				os.Exit(1)
			}
			state.Light.Sequence = v
			state.Light.Enabled = v != driver.SEQUENCE_OFF
			br := byte(state.Light.Brightness)
			if br == 0 {
				br = 9
			}
			a.controller.SendLEDModeSelect(0x00, byte(v), byte(state.Light.Speed), br, byte(state.Light.ColorIndex))
			a.flushSettings()
			color.HiGreen("Light sequence = %d", v)

		case "speed":
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set light speed <0-9>")
				os.Exit(1)
			}
			v, err := strconv.Atoi(values[0])
			if err != nil || v < 0 || v > 9 {
				color.HiRed("Invalid speed (0-9): %s", values[0])
				os.Exit(1)
			}
			state.Light.Speed = v
			br := byte(state.Light.Brightness)
			if br == 0 {
				br = 9
			}
			a.controller.SendLEDModeSelect(0x00, byte(state.Light.Sequence), byte(v), br, byte(state.Light.ColorIndex))
			a.flushSettings()
			color.HiGreen("Light speed = %d", v)

		default:
			color.HiRed("Unknown light field: %s", key)
			color.White("Valid fields: colorIndex, colorTurbo, brightness, sequence, speed")
			os.Exit(1)
		}

	case "actuationPoints":
		if len(values) < 1 {
			color.HiRed("Usage: drunkdeer set actuationPoints <key> <value>")
			os.Exit(1)
		}
		v := parseDistance(values[0])
		for _, name := range splitKeys(key) {
			state.ActuationPoints[strings.TrimSpace(name)] = v
		}
		b := precision.EncodeActuation(v)
		actuations, _, _ := prepareKeySettings(state, precision)
		var rows [3]bool
		for _, name := range splitKeys(key) {
			name = strings.TrimSpace(name)
			idx, ok := driver.ResolveKeyToIndex(name, model)
			if !ok {
				color.HiRed("Unknown key: %s", name)
				os.Exit(1)
			}
			rows[idx/driver.KEYS_PER_ROW] = true
		}
		for r := uint8(0); r < 3; r++ {
			if rows[r] {
				start := int(r) * driver.KEYS_PER_ROW
				end := min(start+driver.KEYS_PER_ROW, driver.LAYOUT_SIZE)
				a.controller.SendModifyRow(r, actuations[start:end])
			}
		}
		a.flushSettings()
		color.HiGreen("Actuation %s = %.2fmm", key, float64(b)/float64(precision.Scale()))

	case "rapidTrigger":
		if key == "enabled" {
			v := len(values) > 0 && (strings.ToLower(values[0]) == "true" || values[0] == "1")
			state.RapidTrigger.Enabled = v
			actuations, downstrokes, upstrokes := prepareKeySettings(state, precision)
			a.controller.LoadActuations(actuations)
			a.controller.LoadDownstrokes(downstrokes)
			a.controller.LoadUpstrokes(upstrokes)
			a.controller.SendRapidTriggerTurbo(v, a.controller.GetIdentity().Turbo)
			a.flushSettings()
			color.HiGreen("Rapid Trigger = %v", v)
		} else if key == "defaultDownstroke" {
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set rapidTrigger defaultDownstroke <value>")
				os.Exit(1)
			}
			state.RapidTrigger.DefaultDownstroke = parseDistance(values[0])
			_, downstrokes, _ := prepareKeySettings(state, precision)
			a.controller.LoadDownstrokes(downstrokes)
			a.flushSettings()
			limit := precision.DownLimit(precision.EncodeActuation(state.DefaultActuation))
			effective := min(limit, precision.EncodeRT(state.RapidTrigger.DefaultDownstroke))
			color.HiGreen("Rapid trigger default downstroke = %.2fmm", float64(effective)/float64(precision.Scale()))
		} else if key == "defaultUpstroke" {
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set rapidTrigger defaultUpstroke <value>")
				os.Exit(1)
			}
			state.RapidTrigger.DefaultUpstroke = parseDistance(values[0])
			_, _, upstrokes := prepareKeySettings(state, precision)
			a.controller.LoadUpstrokes(upstrokes)
			a.flushSettings()
			effective := precision.EncodeRT(state.RapidTrigger.DefaultUpstroke)
			color.HiGreen("Rapid trigger default upstroke = %.2fmm", float64(effective)/float64(precision.Scale()))
		} else {
			if len(values) < 2 {
				color.HiRed("Usage: drunkdeer set rapidTrigger <key> <downstroke> <upstroke>")
				os.Exit(1)
			}
			rt := [2]float32{parseDistance(values[0]), parseDistance(values[1])}
			names := splitKeys(key)
			var rows [3]bool
			indices := make([]int, len(names))
			for i, name := range names {
				name = strings.TrimSpace(name)
				idx, ok := driver.ResolveKeyToIndex(name, model)
				if !ok {
					color.HiRed("Unknown key: %s", name)
					os.Exit(1)
				}
				state.RapidTriggers[name] = rt
				indices[i] = idx
				rows[idx/driver.KEYS_PER_ROW] = true
			}
			_, downstrokes, upstrokes := prepareKeySettings(state, precision)
			for r := uint8(0); r < 3; r++ {
				if rows[r] {
					start := int(r) * driver.KEYS_PER_ROW
					end := min(start+driver.KEYS_PER_ROW, driver.LAYOUT_SIZE)
					a.controller.SendDownstrokes(r, downstrokes[start:end])
					a.controller.SendUpstrokes(r, upstrokes[start:end])
				}
			}
			a.flushSettings()
			scale := float64(precision.Scale())
			for i, idx := range indices {
				color.HiGreen("Rapid Trigger %s = %.2fmm / %.2fmm", names[i], float64(downstrokes[idx])/scale, float64(upstrokes[idx])/scale)
			}
		}

	case "remap":
		state.PreserveRemap = false
		if len(values) < 1 {
			color.HiRed("Usage: drunkdeer set remap <key> <action>")
			os.Exit(1)
		}
		if state.Remap.Default == nil {
			state.Remap.Default = map[string]string{}
		}
		for _, name := range splitKeys(key) {
			state.Remap.Default[strings.TrimSpace(name)] = values[0]
		}
		rk, ok := driver.GetRemapAction(values[0])
		if !ok {
			color.HiRed("Unknown action: %s", values[0])
			os.Exit(1)
		}
		keys := make(map[int]*driver.RemapKey)
		for _, name := range splitKeys(key) {
			name = strings.TrimSpace(name)
			idx, ok := driver.ResolveKeyToIndex(name, model)
			if !ok {
				color.HiRed("Unknown key: %s", name)
				os.Exit(1)
			}
			keys[idx] = &rk
		}
		handleError("Remap failed", a.controller.SendRemapData(keys, 1))
		color.HiGreen("Remap %s -> %s", key, values[0])

	default:
		color.HiRed("Unknown section: %s", section)
		color.White("Valid sections: turbo, defaultActuation, light, actuationPoints, rapidTrigger, remap")
		os.Exit(1)
	}

	a.saveSetState(state)
}

func splitKeys(s string) []string {
	return strings.Split(s, ",")
}

func setDefaultBrightness(c *driver.DrunkDeerController) byte {
	if c.Light.Brightness == 0 {
		return 9
	}
	return c.Light.Brightness
}

func (a *App) showHelp() {
	if a.args.Command != "" {
		color.HiRed("Unknown command: %s\n", color.HiWhiteString(a.args.Command))
	}

	color.HiBlue("List of commands")
	color.White("For descriptions, run: drunkdeer --help")
	color.HiWhite("  - drunkdeer import <url/path>")
	color.HiWhite("  - drunkdeer load <profile>")
	color.HiWhite("  - drunkdeer save <profile>")
	color.HiWhite("  - drunkdeer set <section> <key> [value...]")
	color.HiWhite("  - drunkdeer profiles")
	color.HiWhite("  - drunkdeer reset")
	color.HiWhite("  - drunkdeer list")
	color.HiWhite("  - drunkdeer version")
}
