package drunkdeer

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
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
			a.controller.SendRapidTriggerTurbo(identity.RapidTrigger, config.Turbo)
			handleError("Turbo switch failed", a.controller.Flush())
			if err := a.applyLighting(&config, config.Turbo); err != nil {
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
	if config.Model == "" {
		// Without a model the key names would be placed using the A75 layout,
		// which puts some keys (ESC on the G60, for example) in the wrong slot.
		config.Model = a.controller.GetIdentity().KeyboardModel
	}

	DEBUG("Model: %v | Turbo: %v | RT: %v | Default actuation: %v",
		config.Model, config.Turbo, config.RapidTrigger.Enabled, config.DefaultActuation)

	actuations, downstrokes, upstrokes := a.prepareKeySettings(config)

	DEBUG("prepareKeySettings: %v", time.Since(t0))
	t1 := time.Now()

	a.applySettings(config, actuations, downstrokes, upstrokes)
	DEBUG("applySettings: %v", time.Since(t1))

	// Flush waits for writes, but lighting replies can still be in flight.
	const settle = 40 * time.Millisecond
	DEBUG("Waiting %v for lighting to settle before remapping", settle)
	time.Sleep(settle)
	t2 := time.Now()
	handleError("Profile not fully applied", a.applyRemap(config))
	DEBUG("applyRemap: %v", time.Since(t2))

	color.White("Loaded %s%s%s",
		color.GreenString(a.args.Load),
		color.WhiteString(" for "),
		color.HiBlueString("DrunkDeer %s", config.Model))
	DEBUG("Total load time: %v", time.Since(t0))
}

func (a *App) prepareKeySettings(config *Config) ([]byte, []byte, []byte) {
	actuations := make([]byte, driver.LAYOUT_SIZE)
	downstrokes := make([]byte, driver.LAYOUT_SIZE)
	upstrokes := make([]byte, driver.LAYOUT_SIZE)

	defaultAct := driver.ActuationFloatToByte(config.DefaultActuation)
	defaultDS := driver.ActuationFloatToByte(config.RapidTrigger.DefaultDownstroke)
	defaultUS := driver.ActuationFloatToByte(config.RapidTrigger.DefaultUpstroke)

	for i := range actuations {
		actuations[i] = defaultAct
		downstrokes[i] = defaultDS
		upstrokes[i] = defaultUS
	}

	for key, value := range config.ActuationPoints {
		i := keyIndexOrWarn(key, config.Model, "actuation point")
		if i == -1 {
			continue
		}
		actuations[i] = driver.ActuationFloatToByte(value)
	}

	for key, value := range config.RapidTriggers {
		i := keyIndexOrWarn(key, config.Model, "rapid trigger")
		if i == -1 {
			continue
		}
		downstrokes[i] = driver.ActuationFloatToByte(value[0])
		upstrokes[i] = driver.ActuationFloatToByte(value[1])
	}

	return actuations, downstrokes, upstrokes
}

// keyIndexOrWarn returns the firmware index of a key name for the model, or
// -1 with a warning if the name is not part of that model's layout.
func keyIndexOrWarn(key, model, setting string) int {
	i := driver.GetIndexByKey(key, model)
	if i == -1 {
		color.HiYellow("Skipping %s for unknown key %q", setting, key)
	}
	return i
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
	if config.Turbo {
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
	a.controller.SendRapidTriggerTurbo(config.RapidTrigger.Enabled, config.Turbo)
	a.flushSettings()

	handleError("Profile lighting failed", a.applyLighting(config, config.Turbo))
}

func (a *App) applyLighting(config *Config, turboBank bool) error {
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

		if config.Turbo {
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

func (a *App) loadSetState() *Config {
	path := filepath.Join(a.profilePath, ".state.json")
	data, err := os.ReadFile(path)
	if err != nil {
		model := a.controller.GetIdentity().KeyboardModel
		return &Config{
			Model:            model,
			DefaultActuation: 2.0,
			RapidTrigger: RapidTriggerSettings{
				DefaultDownstroke: 2.0,
				DefaultUpstroke:   2.0,
			},
			Light: LightSettings{
				Enabled:    true,
				Sequence:   driver.SEQUENCE_CUSTOM,
				Brightness: 9,
				Speed:      9,
				Colors:     map[string]string{},
			},
			ActuationPoints: map[string]float32{},
			RapidTriggers:   map[string][2]float32{},
			Remap:           RemapSettings{},
		}
	}
	var cfg Config
	json.Unmarshal(data, &cfg)
	if cfg.Light.Colors == nil {
		cfg.Light.Colors = map[string]string{}
	}
	if cfg.ActuationPoints == nil {
		cfg.ActuationPoints = map[string]float32{}
	}
	if cfg.RapidTriggers == nil {
		cfg.RapidTriggers = map[string][2]float32{}
	}
	return &cfg
}

func (a *App) saveSetState(cfg *Config) {
	path := filepath.Join(a.profilePath, ".state.json")
	data, _ := json.MarshalIndent(cfg, "", "    ")
	os.WriteFile(path, data, 0644)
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

	switch section {
	case "turbo":
		v := strings.ToLower(key) == "true" || key == "1"
		state.Turbo = v
		a.controller.SendRapidTriggerTurbo(a.controller.GetIdentity().RapidTrigger, v)
		a.flushSettings()
		color.HiGreen("Turbo = %v", v)

	case "defaultActuation":
		v, err := strconv.ParseFloat(key, 32)
		if err != nil {
			color.HiRed("Invalid actuation value: %s", key)
			os.Exit(1)
		}
		state.DefaultActuation = float32(v)
		b := driver.ActuationFloatToByte(float32(v))
		for row := uint8(0); row < 3; row++ {
			keys := make([]byte, 59)
			for i := range keys {
				keys[i] = b
			}
			a.controller.SendModifyRow(row, keys)
		}
		a.flushSettings()
		color.HiGreen("Default actuation = %.1fmm", v)

	case "light":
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
		v, err := strconv.ParseFloat(values[0], 32)
		if err != nil {
			color.HiRed("Invalid actuation value: %s", values[0])
			os.Exit(1)
		}
		for _, name := range splitKeys(key) {
			state.ActuationPoints[strings.TrimSpace(name)] = float32(v)
		}
		b := driver.ActuationFloatToByte(float32(v))
		rows := [3][]byte{{}, {}, {}}
		for _, name := range splitKeys(key) {
			name = strings.TrimSpace(name)
			idx, ok := driver.ResolveKeyToIndex(name, model)
			if !ok {
				color.HiRed("Unknown key: %s", name)
				os.Exit(1)
			}
			row := idx / 59
			col := idx % 59
			if rows[row] == nil {
				rows[row] = make([]byte, 59)
			}
			rows[row][col] = b
		}
		for r := uint8(0); r < 3; r++ {
			if rows[r] != nil {
				a.controller.SendModifyRow(r, rows[r])
			}
		}
		a.flushSettings()
		color.HiGreen("Actuation %s = %.1fmm", key, v)

	case "rapidTrigger":
		if key == "enabled" {
			v := len(values) > 0 && (strings.ToLower(values[0]) == "true" || values[0] == "1")
			state.RapidTrigger.Enabled = v
			enabled := v
			actuations := make([]byte, driver.LAYOUT_SIZE)
			downstrokes := make([]byte, driver.LAYOUT_SIZE)
			upstrokes := make([]byte, driver.LAYOUT_SIZE)
			defAct := driver.ActuationFloatToByte(state.DefaultActuation)
			defDS := driver.ActuationFloatToByte(state.RapidTrigger.DefaultDownstroke)
			defUS := driver.ActuationFloatToByte(state.RapidTrigger.DefaultUpstroke)
			for i := range actuations {
				actuations[i] = defAct
				downstrokes[i] = defDS
				upstrokes[i] = defUS
			}
			for key, val := range state.ActuationPoints {
				i := keyIndexOrWarn(key, model, "actuation point")
				if i == -1 {
					continue
				}
				actuations[i] = driver.ActuationFloatToByte(val)
			}
			for key, val := range state.RapidTriggers {
				i := keyIndexOrWarn(key, model, "rapid trigger")
				if i == -1 {
					continue
				}
				downstrokes[i] = driver.ActuationFloatToByte(val[0])
				upstrokes[i] = driver.ActuationFloatToByte(val[1])
			}
			a.controller.LoadActuations(actuations)
			a.controller.LoadDownstrokes(downstrokes)
			a.controller.LoadUpstrokes(upstrokes)
			a.controller.SendRapidTriggerTurbo(enabled, a.controller.GetIdentity().Turbo)
			a.flushSettings()
			color.HiGreen("Rapid Trigger = %v", v)
		} else if key == "defaultDownstroke" {
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set rapidTrigger defaultDownstroke <value>")
				os.Exit(1)
			}
			v, err := strconv.ParseFloat(values[0], 32)
			if err != nil {
				color.HiRed("Invalid defaultDownstroke value: %s", values[0])
				os.Exit(1)
			}
			state.RapidTrigger.DefaultDownstroke = float32(v)
			downstrokes := make([]byte, driver.LAYOUT_SIZE)
			def := driver.ActuationFloatToByte(float32(v))
			for i := range downstrokes {
				downstrokes[i] = def
			}
			for key, val := range state.RapidTriggers {
				i := keyIndexOrWarn(key, model, "rapid trigger")
				if i == -1 {
					continue
				}
				downstrokes[i] = driver.ActuationFloatToByte(val[0])
			}
			a.controller.LoadDownstrokes(downstrokes)
			a.flushSettings()
			color.HiGreen("Rapid trigger default downstroke = %.1fmm", v)
		} else if key == "defaultUpstroke" {
			if len(values) < 1 {
				color.HiRed("Usage: drunkdeer set rapidTrigger defaultUpstroke <value>")
				os.Exit(1)
			}
			v, err := strconv.ParseFloat(values[0], 32)
			if err != nil {
				color.HiRed("Invalid defaultUpstroke value: %s", values[0])
				os.Exit(1)
			}
			state.RapidTrigger.DefaultUpstroke = float32(v)
			upstrokes := make([]byte, driver.LAYOUT_SIZE)
			def := driver.ActuationFloatToByte(float32(v))
			for i := range upstrokes {
				upstrokes[i] = def
			}
			for key, val := range state.RapidTriggers {
				i := keyIndexOrWarn(key, model, "rapid trigger")
				if i == -1 {
					continue
				}
				upstrokes[i] = driver.ActuationFloatToByte(val[1])
			}
			a.controller.LoadUpstrokes(upstrokes)
			a.flushSettings()
			color.HiGreen("Rapid trigger default upstroke = %.1fmm", v)
		} else {
			if len(values) < 2 {
				color.HiRed("Usage: drunkdeer set rapidTrigger <key> <downstroke> <upstroke>")
				os.Exit(1)
			}
			down, err1 := strconv.ParseFloat(values[0], 32)
			up, err2 := strconv.ParseFloat(values[1], 32)
			if err1 != nil || err2 != nil {
				color.HiRed("Invalid rapid trigger values: %s %s", values[0], values[1])
				os.Exit(1)
			}
			for _, name := range splitKeys(key) {
				state.RapidTriggers[strings.TrimSpace(name)] = [2]float32{float32(down), float32(up)}
			}
			ds := driver.ActuationFloatToByte(float32(down))
			us := driver.ActuationFloatToByte(float32(up))
			rows := [3][2][]byte{{}, {}, {}}
			for _, name := range splitKeys(key) {
				name = strings.TrimSpace(name)
				idx, ok := driver.ResolveKeyToIndex(name, model)
				if !ok {
					color.HiRed("Unknown key: %s", name)
					os.Exit(1)
				}
				row := idx / 59
				col := idx % 59
				if rows[row][0] == nil {
					rows[row][0] = make([]byte, 59)
					rows[row][1] = make([]byte, 59)
				}
				rows[row][0][col] = ds
				rows[row][1][col] = us
			}
			for r := uint8(0); r < 3; r++ {
				if rows[r][0] != nil {
					a.controller.SendDownstrokes(r, rows[r][0])
					a.controller.SendUpstrokes(r, rows[r][1])
				}
			}
			a.flushSettings()
			color.HiGreen("Rapid Trigger %s = %.1fmm / %.1fmm", key, down, up)
		}

	case "remap":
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
