package drunkdeer

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/2xxn/cli-drunkdeer/driver"
	"github.com/fatih/color"
)

type DDConfigKey struct {
	Keyname    string  `json:"keyname"`
	Actuation  float32 `json:"action_point"`
	Downstroke float32 `json:"downstroke"`
	Upstroke   float32 `json:"upstroke"`
}

type DDConfig struct {
	StorageName string        `json:"storagename"`
	Showname    string        `json:"showname"`
	Keys        []DDConfigKey `json:"keys_array"`
}

func (c *DDConfig) mostUsedValues() (actuation, downstroke, upstroke float32) {
	countsAct := make(map[float32]int)
	countsDS := make(map[float32]int)
	countsUS := make(map[float32]int)
	var maxAct, maxDS, maxUS int
	for _, key := range c.Keys {
		if strings.TrimSpace(key.Keyname) == "" {
			continue
		}
		countsAct[key.Actuation]++
		countsDS[key.Downstroke]++
		countsUS[key.Upstroke]++
		if n := countsAct[key.Actuation]; key.Actuation > 0 && n > maxAct {
			maxAct, actuation = n, key.Actuation
		}
		if n := countsDS[key.Downstroke]; n > maxDS {
			maxDS, downstroke = n, key.Downstroke
		}
		if n := countsUS[key.Upstroke]; n > maxUS {
			maxUS, upstroke = n, key.Upstroke
		}
	}
	return
}

func (c *DDConfig) getModelFromStorageName() string {
	if len(c.StorageName) < 8 {
		return ""
	}

	return c.StorageName[5:8]
}

func (c *DDConfig) convertToCLIConfig() *Config {
	var config Config

	config.Model = c.getModelFromStorageName()
	config.DefaultActuation, config.RapidTrigger.DefaultDownstroke, config.RapidTrigger.DefaultUpstroke = c.mostUsedValues()
	config.RapidTrigger.Enabled = true

	// Official performance exports do not specify lighting, Turbo or remaps.
	config.PreserveRemap = true

	config.ActuationPoints = make(map[string]float32)
	config.RapidTriggers = make(map[string][2]float32)

	for _, key := range c.Keys {
		name := strings.TrimSpace(key.Keyname)
		switch name {
		case "":
			continue
		case "VIRGUE":
			name = "SLASH"
		case "FN1":
			name = "FN"
		case "FN2":
			name = "MENU"
		}
		if key.Actuation != 0 && key.Actuation != config.DefaultActuation {
			config.ActuationPoints[name] = key.Actuation
		}
		if key.Downstroke != config.RapidTrigger.DefaultDownstroke || key.Upstroke != config.RapidTrigger.DefaultUpstroke {
			config.RapidTriggers[name] = [2]float32{key.Downstroke, key.Upstroke}
		}
	}

	return &config
}

// DecodeProfile accepts both native profiles and official performance exports.
// Reading either format never modifies the source file.
func DecodeProfile(data []byte) (*Config, error) {
	var input struct {
		Config
		Keys           json.RawMessage `json:"keys_array"`
		LegacyPreserve bool            `json:"preserveLighting"`
	}
	if err := json.Unmarshal(data, &input); err != nil {
		return nil, err
	}
	cfg := input.Config
	if input.Keys != nil {
		var dd DDConfig
		if err := json.Unmarshal(data, &dd); err != nil {
			return nil, err
		}
		converted := dd.convertToCLIConfig()
		converted.Light, converted.Turbo = cfg.Light, cfg.Turbo
		if cfg.Remap.Default != nil || cfg.Remap.Fn != nil || cfg.Remap.Menu != nil {
			converted.Remap = cfg.Remap
			converted.PreserveRemap = false
		}
		cfg = *converted
	}
	// Older conversions included a placeholder Off effect and Turbo=false.
	// Read those files as partial profiles, but never emit the old marker.
	if input.LegacyPreserve {
		cfg.Light, cfg.Turbo = nil, nil
	}
	if cfg.DefaultActuation <= 0 {
		return nil, fmt.Errorf("profile has no usable actuation settings")
	}
	if err := cfg.checkDistances(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// WarnUnknownKeys runs on load, not on every GUI redraw.
func (c *Config) WarnUnknownKeys() {
	if c.Model == "" {
		return
	}
	warn := func(name, setting string) {
		color.HiYellow("Skipping %s for unknown %s key %q", setting, c.Model, name)
	}
	for name := range c.ActuationPoints {
		if _, ok := driver.ResolveKeyToIndex(name, c.Model); !ok {
			warn(name, "actuation")
		}
	}
	for name := range c.RapidTriggers {
		if _, ok := driver.ResolveKeyToIndex(name, c.Model); !ok {
			warn(name, "Rapid Trigger")
		}
	}
	if c.Light != nil {
		for name := range c.Light.Colors {
			if driver.GetIndexByKey(name, c.Model) < 0 {
				warn(name, "lighting")
			}
		}
	}
	for _, layer := range []map[string]string{c.Remap.Default, c.Remap.Fn, c.Remap.Menu} {
		for name := range layer {
			if driver.GetRemapIndexByKey(name, c.Model) < 0 {
				warn(name, "remap")
			}
		}
	}
}
