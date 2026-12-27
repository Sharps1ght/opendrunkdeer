package drunkdeer

import (
	"encoding/json"
	"testing"

	"github.com/2xxn/cli-drunkdeer/driver"
)

func TestOptionalProfileLighting(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		hasLight     bool
	}{
		{"omitted", ``, false},
		{"legacy conversion", `,"light":{"enabled":false},"preserveLighting":true,"turbo":false`, false},
		{"explicit off", `,"light":{"enabled":false}`, true},
		{"effect without color", `,"light":{"enabled":true,"sequence":1}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := DecodeProfile([]byte(`{"defaultActuation":2` + tc.fields + `}`))
			if err != nil {
				t.Fatal(err)
			}
			if (cfg.Light != nil) != tc.hasLight {
				t.Fatalf("unexpected light: %+v", cfg.Light)
			}
			if !tc.hasLight {
				// An absent lighting section must not require a device.
				if err := (&App{}).applyLighting(cfg, false); err != nil {
					t.Fatal(err)
				}
			}
			data, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			if (fields["light"] != nil) != tc.hasLight || fields["preserveLighting"] != nil || fields["turbo"] != nil {
				t.Fatalf("unexpected saved profile: %s", data)
			}
		})
	}
}

func TestTurboOverridesSavedEffect(t *testing.T) {
	turbo := true
	cfg := Config{Model: driver.KEYBOARD_A75, Turbo: &turbo, Light: &LightSettings{}}
	cfg.Light.Enabled = true
	cfg.Light.Sequence = 2
	cfg.Light.ColorIndex = 2
	cfg.Light.TurboColor = &ColorSetting{Fill: "#0000FF"}
	light := profileLighting(&cfg)
	if light.Sequence != driver.SEQUENCE_CUSTOM || light.TurboDefaultColor != [3]byte{0, 0, 255} {
		t.Fatalf("expected custom blue Turbo lighting, got %+v", light)
	}
	turbo = false
	if normal := profileLighting(&cfg); normal.Sequence != 2 || normal.Color != 2 {
		t.Fatalf("lost original A75 effect: %+v", normal)
	}
}
