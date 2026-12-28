package gui

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	fynetool "fyne.io/fyne/v2/widget"
	"github.com/2xxn/cli-drunkdeer/driver"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
	"github.com/2xxn/cli-drunkdeer/internal/debuglog"
	"github.com/2xxn/cli-drunkdeer/internal/drunkdeer"
	"github.com/2xxn/cli-drunkdeer/internal/profiles"
)

func runKeyboardCommand(debug bool, input []byte, args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if debug {
		args = append([]string{"--debug"}, args...)
	}
	cmd := exec.Command(self, args...)
	if debug {
		cmd.Env = append(os.Environ(), debuglog.ChildEnv+"=1")
	}
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	start := time.Now()
	if debug {
		log.Printf("Keyboard command start %s: %q", start.Format("15:04:05.000"), args)
	}
	err = cmd.Run()
	if debug {
		log.Printf("Keyboard command end: %q (%s, %v)", args, time.Since(start), err)
	}
	return err
}

type LightProfile struct {
	Enabled     bool              `json:"enabled"`
	Direction   int               `json:"direction"`
	Speed       int               `json:"speed"`
	Brightness  int               `json:"brightness"`
	Sequence    int               `json:"sequence"`
	ColorIndex  int               `json:"colorIndex,omitempty"`
	Color       string            `json:"color"`
	Colors     map[string]string `json:"colors,omitempty"`
	TurboColor string            `json:"colorTurbo,omitempty"`
}

type RapidTriggerProfile struct {
	Enabled           bool    `json:"enabled"`
	DefaultDownstroke float32 `json:"defaultDownstroke"`
	DefaultUpstroke   float32 `json:"defaultUpstroke"`
}

type RemapProfile struct {
	Default map[string]string `json:"Default,omitempty"`
	Fn      map[string]string `json:"Fn,omitempty"`
	Menu    map[string]string `json:"Menu,omitempty"`
}

type Profile struct {
	Model            string              `json:"model"`
	Turbo            bool                `json:"turbo"`
	DefaultActuation float32             `json:"defaultActuation"`
	RapidTrigger     RapidTriggerProfile `json:"rapidTrigger"`
	Light            LightProfile        `json:"light"`
	ActuationPoints  map[string]float32  `json:"actuationPoints,omitempty"`
	RapidTriggers    map[string][2]float32 `json:"rapidTriggers,omitempty"`
	Remap            RemapProfile        `json:"remap,omitempty"`
	PreserveRemap    bool                `json:"preserveRemap,omitempty"`
	// Inherited values are displayed by the editor but do not belong to the file.
	inheritedLight bool
	inheritedTurbo bool
}

func loadProfile(path string) (*Profile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := drunkdeer.DecodeProfile(data)
	if err != nil {
		return nil, err
	}
	cfg.WarnUnknownKeys()
	return profileFromConfig(cfg), nil
}

func profileFromConfig(cfg *drunkdeer.Config) *Profile {
	p := Profile{
		Model:            cfg.Model,
		Turbo:            cfg.TurboEnabled(),
		DefaultActuation: cfg.DefaultActuation,
		RapidTrigger:     RapidTriggerProfile(cfg.RapidTrigger),
		ActuationPoints:  cfg.ActuationPoints,
		RapidTriggers:    cfg.RapidTriggers,
		Remap:            RemapProfile(cfg.Remap),
		PreserveRemap:    cfg.PreserveRemap,
		inheritedLight:   cfg.Light == nil,
		inheritedTurbo:   cfg.Turbo == nil,
	}
	if cfg.Light == nil {
		return &p
	}
	p.Light = LightProfile{
		Enabled:    cfg.Light.Enabled,
		Direction:  cfg.Light.Direction,
		Speed:      cfg.Light.Speed,
		Brightness: cfg.Light.Brightness,
		Sequence:   cfg.Light.Sequence,
		ColorIndex: cfg.Light.ColorIndex,
		Colors:     cfg.Light.Colors,
	}
	if c := cfg.Light.Color; c != nil {
		p.Light.Color = c.Fill
		if c.Index != 0 {
			p.Light.ColorIndex = c.Index
		}
	}
	if c := cfg.Light.TurboColor; c != nil {
		p.Light.TurboColor = c.Fill
	}
	if !p.Light.Enabled {
		p.Light.Sequence = driver.SEQUENCE_OFF
	}
	return &p
}

func (p *Profile) inheritSettings(previous *Profile) {
	if p.inheritedLight {
		p.Light = previous.Light
	}
	if p.inheritedTurbo {
		p.Turbo = previous.Turbo
	}
	if p.PreserveRemap {
		p.Remap = previous.Remap
	}
}

func saveProfile(path string, p *Profile) error {
	// The same serialization is used by Save and the temporary Apply file.
	out := struct {
		*Profile
		Light *LightProfile `json:"light,omitempty"`
		Turbo *bool         `json:"turbo,omitempty"`
	}{Profile: p}
	if !p.inheritedLight {
		out.Light = &p.Light
	}
	if !p.inheritedTurbo {
		out.Turbo = &p.Turbo
	}
	return profiles.WriteJSON(path, out)
}

func scanProfiles(dir string) []string {
	names, err := profiles.Names(dir)
	if err != nil {
		log.Printf("Error reading profile directory: %v", err)
	}
	return names
}

func defaultProfile(model string) *Profile {
	return &Profile{
		Model:            model,
		Turbo:            false,
		DefaultActuation: 2.0,
		RapidTrigger: RapidTriggerProfile{
			Enabled:           false,
			DefaultDownstroke: 2.0,
			DefaultUpstroke:   2.0,
		},
		Light: LightProfile{
			Enabled:    true,
			Direction:  0,
			Speed:      9,
			Brightness: 9,
			Sequence:   19,
			Color:      "#00FF00",
			Colors:     map[string]string{},
		},
		ActuationPoints: map[string]float32{},
		RapidTriggers:   map[string][2]float32{},
		Remap:           RemapProfile{},
	}
}

func displayDigits(precision driver.Precision) int {
	if precision.Scale() == 100 {
		return 2
	}
	return 1
}

func (p *Profile) keySettings(precision driver.Precision) ([]byte, []byte, []byte) {
	cfg := drunkdeer.Config{
		Model:            p.Model,
		DefaultActuation: p.DefaultActuation,
		RapidTrigger:     drunkdeer.RapidTriggerSettings(p.RapidTrigger),
		ActuationPoints:  p.ActuationPoints,
		RapidTriggers:    p.RapidTriggers,
	}
	return cfg.EffectiveKeySettings(precision)
}

func (p *Profile) keyDetails(precision driver.Precision) []kbwidget.KeyDetails {
	act, down, up := p.keySettings(precision)
	digits, scale := displayDigits(precision), float64(precision.Scale())
	mm := func(v byte) string {
		return strconv.FormatFloat(float64(v)/scale, 'f', digits, 64)
	}
	details := make([]kbwidget.KeyDetails, len(act))
	for i := range act {
		details[i].Actuation = mm(act[i])
		if p.RapidTrigger.Enabled {
			details[i].Down = mm(down[i])
			details[i].Up = mm(up[i])
		}
	}
	return details
}

func (p *Profile) rtValues(name string) [2]float32 {
	if values, ok := p.RapidTriggers[name]; ok && name != "" {
		return values
	}
	return [2]float32{p.RapidTrigger.DefaultDownstroke, p.RapidTrigger.DefaultUpstroke}
}

func (p *Profile) rtSelection(keys []int, precision driver.Precision) ([2]float32, float64) {
	name := ""
	actuation := p.DefaultActuation
	if len(keys) > 0 {
		name = driver.GetKeyByIndex(keys[0], p.Model)
		// A group edit must fit the remaining travel of every selected key.
		actuation = 0
		for _, idx := range keys {
			key := driver.GetKeyByIndex(idx, p.Model)
			value, ok := p.ActuationPoints[key]
			if !ok {
				value = p.DefaultActuation
			}
			actuation = max(actuation, value)
		}
	}
	limit := precision.DownLimit(precision.EncodeActuation(actuation))
	return p.rtValues(name), float64(limit) / float64(precision.Scale())
}

func resolveColorMap(colors map[string]string, model string) map[int]string {
	result := make(map[int]string)
	for name, hex := range colors {
		idx := driver.GetIndexByKey(name, model)
		if idx >= 0 {
			result[idx] = hex
		}
	}
	return result
}

// Turbo overrides the displayed effect without replacing the saved normal effect.
func (p *Profile) lightingSequence() int {
	if p.Turbo {
		return driver.SEQUENCE_CUSTOM
	}
	if !p.Light.Enabled || p.Light.Sequence < 0 || p.Light.Sequence > driver.SEQUENCE_CUSTOM {
		return driver.SEQUENCE_OFF
	}
	return p.Light.Sequence
}

// 0: no preset selector, 1: presets and rainbow, 2: solid presets only.
func sequenceColorType(model string, seq int) int {
	if model == driver.KEYBOARD_A75 {
		switch seq {
		case 2:
			return 2
		case 4, 5, 7, 10, 17:
			return 1
		}
	} else {
		switch seq {
		case 8:
			return 2
		case 2, 4, 7, 9, 12, 18:
			return 1
		}
	}
	return 0
}

var colorOptions = []struct {
	Name        string
	FirmwareIdx byte
	DisplayHex  string
}{
	{"Rainbow", 0, ""},
	{"Red", 1, "#FF0000"},
	{"Green", 2, "#00FF00"},
	{"Blue", 3, "#0000FF"},
	{"Yellow", 4, "#FFFF00"},
	{"Magenta", 5, "#FF00FF"},
	{"Cyan", 6, "#00FFFF"},
	{"White", 7, "#FFFFFF"},
}

func buildRainbowColors(model string) map[int]string {
	layout := kbwidget.GetLayoutDef(model)
	colors := make(map[int]string)
	for ri, row := range layout.Rows {
		for ci, key := range row {
			hue := float64(ri*len(layout.Rows[0]) + ci) * 15.0
			for hue >= 360 {
				hue -= 360
			}
			r, g, b := hsvToRGB(hue, 1.0, 1.0)
			colors[key.Value] = fmt.Sprintf("#%02x%02x%02x", r, g, b)
		}
	}
	return colors
}

func hsvToRGB(h, s, v float64) (uint8, uint8, uint8) {
	h = float64(int(h) % 360)
	c := v * s
	x := c * (1 - absFloat64(float64(int(h/60)%2)-1))
	m := v - c
	var r, g, b float64
	switch int(h / 60) {
	case 0:
		r, g, b = c, x, 0
	case 1:
		r, g, b = x, c, 0
	case 2:
		r, g, b = 0, c, x
	case 3:
		r, g, b = 0, x, c
	case 4:
		r, g, b = x, 0, c
	case 5:
		r, g, b = c, 0, x
	}
	return uint8((r + m) * 255), uint8((g + m) * 255), uint8((b + m) * 255)
}

func absFloat64(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func applyKeyboardColors(kb *kbwidget.KeyboardWidget, profile *Profile, model string) {
	seq := profile.lightingSequence()
	if seq == driver.SEQUENCE_OFF {
		kb.SetColors("#000000", nil)
		return
	}
	if seq != driver.SEQUENCE_CUSTOM {
		ct := sequenceColorType(model, seq)
		if ct == 0 || (ct == 1 && profile.Light.ColorIndex == 0) {
			kb.SetColors("", buildRainbowColors(model))
			return
		}
		if ct > 0 {
			for _, opt := range colorOptions {
				if opt.FirmwareIdx == byte(profile.Light.ColorIndex) {
					if opt.DisplayHex != "" {
						kb.SetColors(opt.DisplayHex, nil)
					} else {
						kb.SetColors("", buildRainbowColors(model))
					}
					return
				}
			}
		}
		kb.SetColors("", nil)
		return
	}
	if profile.Turbo {
		tc := profile.Light.TurboColor
		if tc == "" {
			tc = profile.Light.Color
		}
		kb.SetColors(tc, nil)
	} else {
		kb.SetColors(profile.Light.Color, resolveColorMap(profile.Light.Colors, model))
	}
}

type floatSliderOpts struct {
	label     string
	initial   float64
	min, max  float64
	step      float64
	digits    int
	onChanged func(v float64)
}

func newFloatSlider(opts floatSliderOpts) (sl *fynetool.Slider, entry *fynetool.Entry, box *fyne.Container) {
	l := fynetool.NewLabel(opts.label)
	l.Alignment = fyne.TextAlignCenter

	sl = fynetool.NewSlider(opts.min, opts.max)
	sl.Step = opts.step
	sl.Value = max(opts.min, min(opts.max, opts.initial))
	sl.Orientation = fynetool.Vertical

	entry = fynetool.NewEntry()
	entry.SetText(fmt.Sprintf("%.*fmm", opts.digits, sl.Value))

	var updating bool
	sl.OnChanged = func(v float64) {
		if updating {
			return
		}
		updating = true
		entry.SetText(fmt.Sprintf("%.*fmm", opts.digits, v))
		if opts.onChanged != nil {
			opts.onChanged(v)
		}
		updating = false
	}

	entry.OnChanged = func(s string) {
		if updating {
			return
		}
		s = strings.TrimSuffix(s, "mm")
		s = strings.TrimSpace(s)
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || v < sl.Min || v > sl.Max {
			return
		}
		if math.Abs(v/sl.Step-math.Round(v/sl.Step)) > 1e-6 {
			return
		}
		updating = true
		sl.Value = v
		sl.Refresh()
		if opts.onChanged != nil {
			opts.onChanged(v)
		}
		updating = false
	}
	entry.OnSubmitted = func(string) {
		updating = true
		entry.SetText(fmt.Sprintf("%.*fmm", opts.digits, sl.Value))
		updating = false
	}

	wrapped := kbwidget.NewMinSizeWrap(sl, fyne.NewSize(80, 0))
	box = container.NewBorder(l, entry, nil, nil, wrapped)
	return
}

type intSliderOpts struct {
	label     string
	initial   int
	min, max  int
	onChanged func(v int)
}

func newIntSlider(opts intSliderOpts) (sl *fynetool.Slider, entry *fynetool.Entry, box *fyne.Container) {
	l := fynetool.NewLabel(opts.label)
	l.Alignment = fyne.TextAlignCenter

	sl = fynetool.NewSlider(float64(opts.min), float64(opts.max))
	sl.Step = 1
	sl.Value = float64(opts.initial)
	sl.Orientation = fynetool.Vertical

	entry = fynetool.NewEntry()
	entry.SetText(strconv.Itoa(opts.initial))

	var updating bool
	sl.OnChanged = func(v float64) {
		if updating {
			return
		}
		updating = true
		iv := int(math.Round(v))
		entry.SetText(strconv.Itoa(iv))
		if opts.onChanged != nil {
			opts.onChanged(iv)
		}
		updating = false
	}

	entry.OnChanged = func(s string) {
		if updating {
			return
		}
		s = strings.TrimSpace(s)
		v, err := strconv.Atoi(s)
		if err != nil || v < opts.min || v > opts.max {
			return
		}
		updating = true
		sl.Value = float64(v)
		sl.Refresh()
		if opts.onChanged != nil {
			opts.onChanged(v)
		}
		updating = false
	}

	wrapped := kbwidget.NewMinSizeWrap(sl, fyne.NewSize(80, 0))
	box = container.NewBorder(l, entry, nil, nil, wrapped)
	return
}

func supportedModel(model string) bool {
	switch model {
	case driver.KEYBOARD_G60, driver.KEYBOARD_G65, driver.KEYBOARD_G75, driver.KEYBOARD_A75:
		return true
	default:
		return false
	}
}

func Run() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "start a fresh debug.log in the profile directory")
	flag.BoolVar(&debug, "d", false, "alias for --debug")
	modelFlag := flag.String("model", "", "override the detected keyboard model (G60, G65, G75, A75)")
	flag.Parse()
	dir, err := profiles.Dir()
	if err != nil {
		log.Fatalf("Error locating profile directory: %v", err)
	}
	if debug {
		debuglog.Enable(dir)
		log.Print("GUI debug logging enabled")
	}
	checkDisplay()
	identity, err := drunkdeer.ConnectedKeyboard(debug)
	if err != nil {
		log.Printf("Error detecting keyboard model: %v", err)
	}

	a := app.NewWithID("drunkdeer-config")
	applyAppTheme(a, preferredTheme(a))

	w := a.NewWindow("DrunkDeer Config")
	writes := newKeyboardWrites(debug)
	defer writes.cancelPending()
	setupWindow(w, dir, identity, *modelFlag, debug, writes)
	w.ShowAndRun()
}

func keySelectionBar(kb *kbwidget.KeyboardWidget, model string) *fyne.Container {
	var wasd, all, characters, numerals, functional []int
	for _, row := range kbwidget.GetLayoutDef(model).Rows {
		for _, key := range row {
			all = append(all, key.Value)
			name := key.Name
			switch {
			case len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z':
				characters = append(characters, key.Value)
				if strings.Contains("WASD", name) {
					wasd = append(wasd, key.Value)
				}
			case len(name) == 1 && name[0] >= '0' && name[0] <= '9':
				numerals = append(numerals, key.Value)
			case len(name) > 1: // Named controls, F-keys and UTF-8 arrows.
				functional = append(functional, key.Value)
			}
		}
	}
	group := func(label string, keys []int) *fynetool.Button {
		return fynetool.NewButton(label, func() { kb.ToggleKeys(keys) })
	}
	return container.NewHBox(
		group("WASD", wasd), group("All keys", all), group("Characters", characters),
		group("Numerals", numerals), group("Functional", functional),
		layout.NewSpacer(), fynetool.NewButton("Clear", kb.ClearSelection),
	)
}

func setupWindow(w fyne.Window, dir string, identity *driver.DDKeyboardIdentity, modelOverride string, debug bool, writes *keyboardWrites) {
	var detectedModel string
	if identity != nil {
		detectedModel = identity.KeyboardModel
	}
	profileNames := scanProfiles(dir)
	if len(profileNames) == 0 {
		profileNames = []string{"default"}
	}

	currentProfile := profileNames[0]
	profilePath := filepath.Join(dir, currentProfile+".json")
	profile, err := loadProfile(profilePath)
	model := detectedModel
	if modelOverride != "" {
		if override := strings.ToUpper(modelOverride); supportedModel(override) {
			model = override
		} else {
			log.Printf("Unknown model override %q; using automatic selection", modelOverride)
		}
	}
	if model == "" {
		model = driver.KEYBOARD_G60
		if profile != nil && supportedModel(profile.Model) {
			model = profile.Model
		}
	}
	log.Printf("Using keyboard model: %s", model)
	canWriteKeyboard := detectedModel == model
	var precision driver.Precision
	if canWriteKeyboard {
		precision = identity.Precision
	}
	digits := displayDigits(precision)
	syncingProfile := true
	if err != nil {
		log.Printf("No existing profile, using defaults: %v", err)
		profile = defaultProfile(model)
	}
	if profile.Model != "" && profile.Model != model {
		for _, name := range profileNames[1:] {
			candidate, err := loadProfile(filepath.Join(dir, name+".json"))
			if err == nil && (candidate.Model == model || candidate.Model == "") {
				currentProfile, profile = name, candidate
				break
			}
		}
	}
	initialMismatch := profile.Model != "" && profile.Model != model
	if initialMismatch {
		profile = defaultProfile(model)
	} else if profile.Model == "" {
		profile.Model = model
	}
	if profile.inheritedLight || profile.inheritedTurbo || profile.PreserveRemap {
		previous := defaultProfile(model)
		if state, err := drunkdeer.ReadState(dir, model); err != nil {
			log.Printf("Cannot inherit saved settings: %v", err)
		} else if state != nil {
			saved := profileFromConfig(state)
			saved.inheritSettings(previous)
			previous = saved
		}
		if canWriteKeyboard {
			previous.Turbo = identity.Turbo
		}
		profile.inheritSettings(previous)
	}

	mismatch := initialMismatch
	apply := fynetool.NewButton("Apply", nil)
	var busy, closing, edited bool
	var resetApplied *time.Timer
	var previewDue time.Time
	clearApplied := func() {
		if resetApplied != nil {
			resetApplied.Stop()
			resetApplied = nil
			apply.SetText("Apply")
		}
	}
	markEdited := func() {
		edited = true
		clearApplied()
	}
	previewLighting := func() {
		if syncingProfile || mismatch {
			return
		}
		markEdited()
		profile.inheritedLight = false
		if canWriteKeyboard {
			if busy {
				// Wait for the confirmed Turbo bank, preserving the original debounce.
				previewDue = time.Now().Add(time.Second)
				return
			}
			if debug {
				log.Printf("Lighting preview scheduled: Turbo=%t effect=%d brightness=%d", profile.Turbo, profile.lightingSequence(), profile.Light.Brightness)
			}
			writes.preview(profile)
		}
	}
	kb := kbwidget.NewKeyboardWidget(model)
	applyKeyboardColors(kb, profile, model)
	refreshDetails := func() {
		markEdited()
		kb.SetKeyDetails(profile.keyDetails(precision))
	}
	refreshDetails()

	var refreshRT func()
	var refreshingRT, remapActive bool
	actuationSlider, actuationValue, actuationBox := newFloatSlider(floatSliderOpts{
		label:   "Key\nDown",
		initial: float64(precision.EncodeActuation(profile.DefaultActuation)) / float64(precision.Scale()),
		min:     driver.MinActuation,
		max:     precision.MaxActuation(),
		step:    precision.Step(),
		digits:  digits,
		onChanged: func(v float64) {
			if syncingProfile {
				return
			}
			profile.DefaultActuation = float32(v)
			refreshRT()
			refreshDetails()
		},
	})

	changeRT := func(axis int) func(float64) {
		return func(v float64) {
			if syncingProfile || refreshingRT {
				return
			}
			defer refreshDetails()
			sel := kb.SelectedKeys()
			if len(sel) == 0 {
				if axis == 0 {
					profile.RapidTrigger.DefaultDownstroke = float32(v)
				} else {
					profile.RapidTrigger.DefaultUpstroke = float32(v)
				}
				return
			}
			if profile.RapidTriggers == nil {
				profile.RapidTriggers = make(map[string][2]float32)
			}
			for _, idx := range sel {
				if name := driver.GetKeyByIndex(idx, model); name != "" {
					vals := profile.rtValues(name)
					vals[axis] = float32(v)
					profile.RapidTriggers[name] = vals
				}
			}
		}
	}
	rtDownSlider, rtDownValue, rtDownBox := newFloatSlider(floatSliderOpts{
		label: "RT\nDown", max: precision.MaxRT(), step: precision.Step(), digits: digits,
		onChanged: changeRT(0),
	})
	rtUpSlider, rtUpValue, rtUpBox := newFloatSlider(floatSliderOpts{
		label: "RT\nUp", max: precision.MaxRT(), step: precision.Step(), digits: digits,
		onChanged: changeRT(1),
	})

	brSlider, brValue, brBox := newIntSlider(intSliderOpts{
		label:   "Light\nLevel",
		initial: profile.Light.Brightness + 1,
		min:     1,
		max:     10,
		onChanged: func(v int) {
			if syncingProfile || profile.Light.Brightness == v-1 {
				return
			}
			profile.Light.Brightness = v - 1
			previewLighting()
		},
	})

	spSlider, spValue, spBox := newIntSlider(intSliderOpts{
		label:   "Anim\nSpeed",
		initial: profile.Light.Speed + 1,
		min:     1,
		max:     10,
		onChanged: func(v int) {
			if syncingProfile || profile.Turbo || profile.Light.Speed == v-1 {
				return
			}
			profile.Light.Speed = v - 1
			previewLighting()
		},
	})

	refreshRT = func() {
		refreshingRT = true
		defer func() { refreshingRT = false }()
		keys := kb.SelectedKeys()
		slices.Sort(keys)
		values, limit := profile.rtSelection(keys, precision)
		// Avoid a zero-width range in Fyne when no down travel remains.
		rtDownSlider.Max = max(limit, precision.Step())
		rtDownSlider.Value = min(limit, float64(precision.EncodeRT(values[0]))/float64(precision.Scale()))
		rtUpSlider.Value = float64(precision.EncodeRT(values[1])) / float64(precision.Scale())
		rtDownSlider.Refresh()
		rtUpSlider.Refresh()
		rtDownValue.SetText(fmt.Sprintf("%.*fmm", digits, rtDownSlider.Value))
		rtUpValue.SetText(fmt.Sprintf("%.*fmm", digits, rtUpSlider.Value))
		en := profile.RapidTrigger.Enabled && !remapActive && !mismatch
		if en && limit > 0 {
			rtDownSlider.Enable()
			rtDownValue.Enable()
		} else {
			rtDownSlider.Disable()
			rtDownValue.Disable()
		}
		if en {
			rtUpSlider.Enable()
			rtUpValue.Enable()
		} else {
			rtUpSlider.Disable()
			rtUpValue.Disable()
		}
	}

	rightPanel := container.NewHBox(actuationBox, rtDownBox, rtUpBox)
	leftPanel := container.NewHBox(brBox, spBox)

	var pickingColor bool
	var pickerChanged bool
	var colorBtn *fynetool.Button
	var currentPicker *kbwidget.ColorPicker
	var savedSelAtOpen []int
	var savedColorsAtOpen map[string]string
	var inheritedLightAtOpen bool
	var pickerPopUp *dismissPopUp
	var remapPopUp *dismissPopUp

	donePicking := func() {
		pickingColor = false
		currentPicker = nil
	}

	cancelColor := func() {
		if pickingColor {
			donePicking()
		}
		profile.Light.Colors = savedColorsAtOpen
		applyKeyboardColors(kb, profile, model)
		if pickerChanged {
			previewLighting()
			profile.inheritedLight = inheritedLightAtOpen
		}
		kb.SelectKeys(savedSelAtOpen)
		colorBtn.Enable()
		if pickerPopUp != nil {
			pickerPopUp.Hide()
			pickerPopUp = nil
		}
	}

	colorBtn = fynetool.NewButton("Color...", func() {
		if pickingColor {
			if pickerPopUp != nil {
				pickerPopUp.Hide()
				pickerPopUp = nil
			}
			donePicking()
			return
		}

		savedSelAtOpen = kb.SelectedKeys()
		if len(savedSelAtOpen) == 0 {
			return
		}

		savedColorsAtOpen = make(map[string]string)
		inheritedLightAtOpen = profile.inheritedLight
		for k, v := range profile.Light.Colors {
			savedColorsAtOpen[k] = v
		}

		initialHex := profile.Light.Color
		for k, v := range profile.Light.Colors {
			if driver.GetIndexByKey(k, model) == savedSelAtOpen[0] {
				initialHex = v
				break
			}
		}

		pickingColor = true
		pickerChanged = false
		kb.ClearSelection()

		currentPicker = kbwidget.NewColorPicker(initialHex,
			func(hex string) {
				pickerChanged = true
				for _, val := range savedSelAtOpen {
					kb.SetIndividualColor(val, hex)
					name := driver.GetKeyByIndex(val, model)
					if name != "" {
						if profile.Light.Colors == nil {
							profile.Light.Colors = make(map[string]string)
						}
						profile.Light.Colors[name] = hex
					}
				}
				previewLighting()
			},
			func(hex string) {
				pickingColor = false
				kb.SelectKeys(savedSelAtOpen)
				colorBtn.Enable()
				if pickerPopUp != nil {
					pickerPopUp.Hide()
					pickerPopUp = nil
				}
			},
			cancelColor,
		)
		currentPicker.Destroy = func() {
			pickingColor = false
		}

		pickerPopUp = &dismissPopUp{
			PopUp:     fynetool.PopUp{Content: currentPicker.Content, Canvas: w.Canvas()},
			onDismiss: cancelColor,
		}
		pickerPopUp.ExtendBaseWidget(pickerPopUp)
		pickerPopUp.ShowAtRelativePosition(
			fyne.NewPos(colorBtn.Size().Width, 0), colorBtn)
	})
	colorBtn.Disable()

	var sequenceLabels []string
	switch model {
	case driver.KEYBOARD_A75:
		sequenceLabels = []string{
			"Off", "Rotate Marquee", "Always On", "Cycle", "Breath",
			"Press", "Stars", "Wave", "Surf Center", "Surf Down",
			"Ripple", "Fish", "Fountain", "Traffic", "Snake Game",
			"Surf Left/Right", "Surf Cross", "Laser", "Random Fountain", "Custom Light",
		}
	default:
		sequenceLabels = []string{
			"Off", "Rotate Marquee", "Wave", "Surf Right", "Breath",
			"Surf Center", "Cycle", "Ripple", "Always On", "Press",
			"Snake", "Fountain", "Laser", "Fish", "Surf Cross",
			"Heart", "Traffic", "Snake Game", "Raindrop", "Custom Light",
		}
	}
	var updateColorBtnState func()
	var updateColorSelectState func()
	turboHexEntry := fynetool.NewEntry()

	sequenceSelect := fynetool.NewSelect(sequenceLabels, func(label string) {
		if syncingProfile || profile.Turbo || mismatch || label == sequenceLabels[profile.lightingSequence()] {
			return
		}
		for i, l := range sequenceLabels {
			if l == label {
				profile.Light.Sequence = i
				profile.Light.Enabled = i != driver.SEQUENCE_OFF
				break
			}
		}
		updateColorSelectState()
		updateColorBtnState()
		applyKeyboardColors(kb, profile, model)
		previewLighting()
	})

	var remapBtn *fynetool.Button

	updateColorBtnState = func() {
		if pickingColor {
			return
		}
		sel := len(kb.SelectedKeys()) > 0
		if remapActive {
			colorBtn.Disable()
		} else if profile.Light.Sequence != driver.SEQUENCE_CUSTOM || profile.Turbo {
			colorBtn.Disable()
		} else if sel {
			colorBtn.Enable()
		} else {
			colorBtn.Disable()
		}
		if sel {
			if remapBtn != nil {
				remapBtn.Enable()
			}
		} else {
			if remapBtn != nil {
				remapBtn.Disable()
			}
		}
	}
	remapActive = false

	colorLabels := make([]string, len(colorOptions))
	for i, opt := range colorOptions {
		colorLabels[i] = opt.Name
	}
	colorIndexSelect := fynetool.NewSelect(colorLabels, func(label string) {
		if syncingProfile || profile.Turbo || mismatch {
			return
		}
		for i, l := range colorLabels {
			if l == label {
				if profile.Light.ColorIndex == int(colorOptions[i].FirmwareIdx) {
					return
				}
				profile.Light.ColorIndex = int(colorOptions[i].FirmwareIdx)
				break
			}
		}
		applyKeyboardColors(kb, profile, model)
		previewLighting()
	})

	updateColorSelectState = func() {
		// Refresh display values without invoking user-edit callbacks.
		seq := profile.lightingSequence()
		sequenceSelect.Selected = sequenceLabels[seq]
		sequenceSelect.Refresh()
		if mismatch || profile.Turbo {
			sequenceSelect.Disable()
			spSlider.Disable()
			spValue.Disable()
		} else {
			sequenceSelect.Enable()
			spSlider.Enable()
			spValue.Enable()
		}
		if profile.Turbo && !mismatch {
			turboHexEntry.Enable()
		} else {
			turboHexEntry.Disable()
		}
		ct := sequenceColorType(model, seq)
		if ct == 0 || mismatch {
			colorIndexSelect.Selected = ""
			colorIndexSelect.Refresh()
			colorIndexSelect.Disable()
			return
		}
		var opts []int
		if ct == 2 {
			opts = []int{1, 2, 3, 4, 5, 6, 7} // exclude Rainbow (0)
		} else {
			opts = []int{0, 1, 2, 3, 4, 5, 6, 7}
		}
		optLabels := make([]string, len(opts))
		for i, idx := range opts {
			optLabels[i] = colorLabels[idx]
		}
		colorIndexSelect.Options = optLabels

		sel := ""
		for i, idx := range opts {
			if colorOptions[idx].FirmwareIdx == byte(profile.Light.ColorIndex) {
				sel = optLabels[i]
				break
			}
		}
		if sel == "" {
			sel = optLabels[0]
			profile.Light.ColorIndex = int(colorOptions[opts[0]].FirmwareIdx)
		}
		colorIndexSelect.Selected = sel
		colorIndexSelect.Enable()
		colorIndexSelect.Refresh()
	}

	kb.SetOnSelectionChanged(func() {
		updateColorBtnState()
		refreshRT()
	})

	saveBtn := fynetool.NewButton("Save", func() {
		if err := saveProfile(filepath.Join(dir, currentProfile+".json"), profile); err != nil {
			log.Printf("Error saving profile: %v", err)
			dialog.ShowError(err, w)
		}
	})

	modelMismatchLabel := fynetool.NewLabel("Keyboard model mismatch")
	modelMismatchLabel.Importance = fynetool.WarningImportance
	modelMismatchLabel.Hide()
	connectionLabel := fynetool.NewLabel("No keyboard detected")
	connectionLabel.Importance = fynetool.DangerImportance
	if canWriteKeyboard {
		connectionLabel.Hide()
	}
	if detectedModel != "" && !canWriteKeyboard {
		connectionLabel.SetText(fmt.Sprintf("Connected: %s (editing %s)", detectedModel, model))
	}
	themeDropdown := newThemeDropdown(w)
	requestClose := func() {
		closing = true
		if busy {
			apply.SetText("Closing…")
			return
		}
		clearApplied()
		w.Close()
	}
	w.SetCloseIntercept(requestClose)
	closeBtn := fynetool.NewButton("Close", requestClose)
	testBtn := fynetool.NewButton("Test keys", func() {
		showKeyTester(w, profile, precision, canWriteKeyboard, writes)
	})
	bottomBar := container.NewBorder(nil, nil,
		container.NewHBox(sequenceSelect, colorIndexSelect, colorBtn),
		container.NewHBox(apply, saveBtn, closeBtn),
		container.NewCenter(testBtn),
	)

	profileOptions := append(profileNames, "New...")
	var selecting bool
	var profileSelect *fynetool.Select
	var setMismatchUI func(bool)
	var rtCheck, turboCheck *fynetool.Check
	var turboHexUpdating bool

	syncProfileUI := func() {
		syncingProfile = true
		defer func() { syncingProfile = false }()
		updateColorBtnState()
		updateColorSelectState()
		applyKeyboardColors(kb, profile, model)
		actuationSlider.Value = float64(precision.EncodeActuation(profile.DefaultActuation)) / float64(precision.Scale())
		actuationSlider.Refresh()
		actuationValue.SetText(fmt.Sprintf("%.*fmm", digits, actuationSlider.Value))
		brSlider.Value = float64(profile.Light.Brightness + 1)
		brSlider.Refresh()
		brValue.SetText(strconv.Itoa(profile.Light.Brightness + 1))
		spSlider.Value = float64(profile.Light.Speed + 1)
		spSlider.Refresh()
		spValue.SetText(strconv.Itoa(profile.Light.Speed + 1))
		if rtCheck != nil {
			rtCheck.SetChecked(profile.RapidTrigger.Enabled)
		}
		refreshRT()
		refreshDetails()
		if turboCheck != nil {
			turboCheck.SetChecked(profile.Turbo)
		}
		turboHexUpdating = true
		if profile.Light.TurboColor != "" {
			turboHexEntry.SetText(profile.Light.TurboColor)
		} else {
			turboHexEntry.SetText(profile.Light.Color)
		}
		turboHexUpdating = false
	}

	profileSelect = fynetool.NewSelect(profileOptions, func(name string) {
		if selecting || name == currentProfile {
			return
		}
		selecting = true
		defer func() { selecting = false }()
		log.Printf("Selected profile %q", name)

		if name == "New..." {
			nameEntry := fynetool.NewEntry()
			dialog.ShowCustomConfirm("New Profile", "Save", "Cancel",
				container.NewVBox(
					fynetool.NewLabel("Profile name:"),
					nameEntry,
				),
				func(ok bool) {
					if !ok || nameEntry.Text == "" {
						profileSelect.SetSelected(currentProfile)
						return
					}
					name := strings.TrimSpace(nameEntry.Text)
					path := filepath.Join(dir, name+".json")
					if _, err := os.Stat(path); err == nil {
						log.Printf("Profile %s already exists", name)
						profileSelect.SetSelected(currentProfile)
						return
					}
					p := defaultProfile(model)
					p.inheritedLight = true
					p.inheritedTurbo = true
					if err := saveProfile(path, p); err != nil {
						log.Printf("Error creating profile: %v", err)
						profileSelect.SetSelected(currentProfile)
						return
					}
					newNames := scanProfiles(dir)
					profileSelect.Options = append(newNames, "New...")
					profileSelect.SetSelected(name)
				},
				w,
			)
			return
		}
		path := filepath.Join(dir, name+".json")
		p, err := loadProfile(path)
		if err != nil {
			log.Printf("Error loading profile: %v", err)
			profileSelect.SetSelected(currentProfile)
			dialog.ShowError(err, w)
			return
		}
		currentProfile = name
		mismatch = p.Model != "" && p.Model != model
		if mismatch || !p.inheritedLight {
			writes.cancelPending()
		}
		if mismatch {
			setMismatchUI(true)
			p = defaultProfile(model)
		} else {
			p.Model = model
			p.inheritSettings(profile)
			setMismatchUI(false)
		}
		*profile = *p
		syncProfileUI()
		if !profile.inheritedLight {
			previewLighting()
		}
	})
	deleteBtn := fynetool.NewButton("Delete", func() {
		if len(profileSelect.Options) <= 2 {
			return
		}
		name := currentProfile
		path := filepath.Join(dir, name+".json")
		os.Remove(path)
		newNames := scanProfiles(dir)
		if len(newNames) == 0 {
			newNames = []string{"default"}
			saveProfile(filepath.Join(dir, "default.json"), defaultProfile(model))
		}
		profileSelect.Options = append(newNames, "New...")
		profileSelect.Refresh()

		currentProfile = ""
		profileSelect.SetSelected(newNames[0])
	})

	// Only the worker touches the device. All control state, including the
	// completion callback, stays on Fyne's UI thread.
	startWrite := func(label string, work func(*Profile) error, finish func(error) error) {
		clearApplied()
		busy, edited = true, false
		locked := []fyne.Disableable{apply, testBtn, turboCheck, profileSelect, deleteBtn}
		for _, control := range locked {
			control.Disable()
		}
		apply.SetText(label)
		writes.start(profile, work, func(err error) {
			busy = false
			if closing {
				if err != nil {
					log.Printf("Keyboard write failed during close: %v", err)
				}
				w.Close()
				return
			}
			for _, control := range locked {
				control.Enable()
			}
			apply.SetText("Apply")
			err = finish(err)
			if !previewDue.IsZero() {
				writes.previewAfter(profile, time.Until(previewDue))
				previewDue = time.Time{}
			}
			if err != nil {
				dialog.ShowError(err, w)
			}
		})
	}
	apply.OnTapped = func() {
		if busy || closing || mismatch || !canWriteKeyboard {
			return
		}
		log.Printf("Applying profile %q", currentProfile)
		startWrite("Applying…", func(snapshot *Profile) error {
			return writes.apply(snapshot, dir)
		}, func(err error) error {
			if err == nil && !edited {
				apply.SetText("Applied ✓")
				var timer *time.Timer
				timer = time.AfterFunc(2*time.Second, func() {
					fyne.Do(func() {
						if resetApplied == timer {
							clearApplied()
						}
					})
				})
				resetApplied = timer
			}
			return err
		})
	}

	rtCheck = fynetool.NewCheck("Rapid Trigger", func(checked bool) {
		profile.RapidTrigger.Enabled = checked
		refreshRT()
		refreshDetails()
	})
	rtCheck.SetChecked(profile.RapidTrigger.Enabled)
	refreshRT()

	if profile.Light.TurboColor != "" {
		turboHexEntry.SetText(profile.Light.TurboColor)
	} else {
		turboHexEntry.SetText(profile.Light.Color)
	}
	turboHexEntry.SetPlaceHolder("#RRGGBB")
	turboHexEntry.OnChanged = func(s string) {
		if turboHexUpdating || syncingProfile || !profile.Turbo || s == profile.Light.TurboColor {
			return
		}
		if matched, _ := regexp.MatchString("^#[0-9a-fA-F]{6}$", s); matched {
			profile.Light.TurboColor = s
			applyKeyboardColors(kb, profile, model)
			previewLighting()
		}
	}
	turboHexWrapped := kbwidget.NewMinSizeWrap(turboHexEntry, fyne.NewSize(108, 38))

	refreshTurbo := func() {
		updateColorSelectState()
		applyKeyboardColors(kb, profile, model)
		updateColorBtnState()
	}
	turboCheck = fynetool.NewCheck("Turbo", func(checked bool) {
		if syncingProfile || mismatch || busy || closing || profile.Turbo == checked {
			return
		}
		inherited := profile.inheritedTurbo
		profile.Turbo = checked
		profile.inheritedTurbo = false
		refreshTurbo()
		if debug {
			log.Printf("Turbo checkbox: enabled=%t normal effect=%d active effect=%d", checked, profile.Light.Sequence, profile.lightingSequence())
		}
		if canWriteKeyboard {
			startWrite("Switching…", writes.syncTurbo, func(err error) error {
				if err == nil {
					return nil
				}
				if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == drunkdeer.ExitTurboLightingFailed {
					return fmt.Errorf("Turbo changed, but the lighting update failed")
				}
				profile.Turbo, profile.inheritedTurbo = !checked, inherited
				turboCheck.SetChecked(profile.Turbo)
				refreshTurbo()
				return fmt.Errorf("Keyboard did not confirm the Turbo change: %w", err)
			})
		}
	})
	turboCheck.SetChecked(profile.Turbo)

	buildRemapKeys := func(mode string) (map[int]bool, map[int]string) {
		if mode == "" {
			return nil, nil
		}
		var defaults map[int]bool
		var defActions map[int]string
		var entries map[string]string
		switch mode {
		case "Off":
			entries = profile.Remap.Default
			if len(entries) == 0 {
				return nil, nil
			}
		case "Fn":
			defaults = driver.DefaultFnKeys(model)
			defActions = driver.DefaultFnActions(model)
			entries = profile.Remap.Fn
		case "Menu":
			defaults = driver.DefaultMenuKeys(model)
			defActions = driver.DefaultMenuActions(model)
			entries = profile.Remap.Menu
		}
		keys := make(map[int]bool)
		names := make(map[int]string)
		if defaults != nil {
			for k := range defaults {
				keys[k] = true
				if a, ok := defActions[k]; ok {
					names[k] = driver.ActionDisplayName(a)
				}
			}
		}
		for name, action := range entries {
			idx := driver.GetIndexByKey(name, model)
			if idx < 0 {
				continue
			}
			if action == "" {
				delete(keys, idx)
				delete(names, idx)
				continue
			}
			keys[idx] = true
			names[idx] = driver.ActionDisplayName(action)
		}
		return keys, names
	}

	remapRadio := fynetool.NewRadioGroup([]string{"Off", "Fn", "Menu"}, func(s string) {
		keys, names := buildRemapKeys(s)
		kb.SetRemapMode(s, keys, names)
		remapActive = s != "Off"
		if s == "Off" {
			sequenceSelect.Enable()
		} else {
			sequenceSelect.Disable()
		}
		refreshRT()
		updateColorBtnState()
	})
	remapRadio.Horizontal = true
	remapRadio.Required = true
	remapRadio.SetSelected("Off")

	remapBtn = fynetool.NewButton("Remap...", func() {
		savedSelAtOpen = kb.SelectedKeys()
		if len(savedSelAtOpen) == 0 {
			return
		}

		kb.ClearSelection()

		finishRemap := func() {
			markEdited()
			profile.PreserveRemap = false
			mode := remapRadio.Selected
			keys, names := buildRemapKeys(mode)
			kb.SetRemapMode(mode, keys, names)
			if remapPopUp != nil {
				remapPopUp.Hide()
				remapPopUp = nil
			}
		}
		getEntries := func() map[string]string {
			mode := remapRadio.Selected
			switch mode {
			case "Off":
				if profile.Remap.Default == nil {
					profile.Remap.Default = make(map[string]string)
				}
				return profile.Remap.Default
			case "Fn":
				if profile.Remap.Fn == nil {
					profile.Remap.Fn = make(map[string]string)
				}
				return profile.Remap.Fn
			case "Menu":
				if profile.Remap.Menu == nil {
					profile.Remap.Menu = make(map[string]string)
				}
				return profile.Remap.Menu
			}
			return nil
		}

		remapPicker := kbwidget.NewActionPicker(
			func(action string) {
				entries := getEntries()
				for _, val := range savedSelAtOpen {
					name := driver.GetKeyByIndex(val, model)
					if name == "" {
						continue
					}
					entries[name] = action
				}
				finishRemap()
			},
			func() {
				entries := getEntries()
				for _, val := range savedSelAtOpen {
					name := driver.GetKeyByIndex(val, model)
					if name == "" {
						continue
					}
					delete(entries, name)
				}
				finishRemap()
			},
			func() {
				entries := getEntries()
				for _, val := range savedSelAtOpen {
					name := driver.GetKeyByIndex(val, model)
					if name == "" {
						continue
					}
					entries[name] = ""
				}
				finishRemap()
			},
			func() {
				if remapPopUp != nil {
					remapPopUp.Hide()
					remapPopUp = nil
				}
			},
		)
		remapPicker.Destroy = func() {}

		remapPopUp = &dismissPopUp{
			PopUp:     fynetool.PopUp{Content: remapPicker.Content, Canvas: w.Canvas()},
			onDismiss: func() {},
		}
		remapPopUp.ExtendBaseWidget(remapPopUp)

		canvasSize := w.Canvas().Size()
		popupW := canvasSize.Width * 0.75
		popupH := canvasSize.Height * 0.75
		popupSize := fyne.NewSize(popupW, popupH)
		remapPicker.SetContentMinSize(popupSize)
		remapPopUp.ShowAtPosition(fyne.NewPos(
			(canvasSize.Width-popupSize.Width)/2,
			(canvasSize.Height-popupSize.Height)/2,
		))
	})
	remapBtn.Disable()

	disableWidgets := func(dis bool) {
		widgets := []fyne.Disableable{
			saveBtn, deleteBtn,
			colorBtn, colorIndexSelect,
			actuationSlider, actuationValue,
			rtDownSlider, rtDownValue, rtUpSlider, rtUpValue,
			rtCheck, turboCheck, turboHexEntry,
			brSlider, brValue, spSlider, spValue,
		}
		for _, w := range widgets {
			if dis {
				w.Disable()
			} else {
				w.Enable()
			}
		}
		if dis {
			remapBtn.Disable()
		} else {
			updateColorBtnState()
			updateColorSelectState()
		}
	}
	setMismatchUI = func(mismatch bool) {
		if mismatch {
			modelMismatchLabel.Show()
		} else {
			modelMismatchLabel.Hide()
		}
		disableWidgets(mismatch)
		if mismatch || !canWriteKeyboard {
			apply.Disable()
		} else {
			apply.Enable()
		}
	}
	if initialMismatch {
		setMismatchUI(true)
	} else if !canWriteKeyboard {
		apply.Disable()
	}
	selecting = true
	profileSelect.SetSelected(currentProfile)
	selecting = false
	topBar := container.NewBorder(nil, nil,
		container.NewHBox(profileSelect, deleteBtn, rtCheck, turboCheck, turboHexWrapped, remapRadio, remapBtn),
		container.NewHBox(container.NewVBox(modelMismatchLabel, connectionLabel), themeDropdown),
	)

	kbCentered := container.NewCenter(container.NewVBox(keySelectionBar(kb, model), kb))

	content := container.NewBorder(topBar, bottomBar, leftPanel, rightPanel, kbCentered)
	w.SetContent(content)

	pad := float32(96)
	butH := bottomBar.MinSize().Height
	panelW := float32(360)
	updateColorSelectState()
	applyKeyboardColors(kb, profile, model)
	syncingProfile = false
	w.Resize(fyne.NewSize(
		kb.MinSize().Width+pad+panelW,
		kb.MinSize().Height+pad+butH+float32(60),
	))
	w.CenterOnScreen()
}

type dismissPopUp struct {
	fynetool.PopUp
	onDismiss func()
}

func (p *dismissPopUp) Tapped(e *fyne.PointEvent) {
	cPos := p.Content.Position()
	cSize := p.Content.Size()
	if e.Position.X < cPos.X || e.Position.X > cPos.X+cSize.Width ||
		e.Position.Y < cPos.Y || e.Position.Y > cPos.Y+cSize.Height {
		if p.onDismiss != nil {
			p.onDismiss()
		}
		p.Hide()
		return
	}
}

func (p *dismissPopUp) TappedSecondary(e *fyne.PointEvent) {
	p.Tapped(e)
}
