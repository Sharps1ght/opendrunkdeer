package drunkdeer

import (
	"testing"

	"github.com/2xxn/cli-drunkdeer/driver"
)

func TestTurboOverridesSavedEffect(t *testing.T) {
	cfg := Config{Model: driver.KEYBOARD_A75, Turbo: true}
	cfg.Light.Enabled = true
	cfg.Light.Sequence = 2
	cfg.Light.ColorIndex = 2
	cfg.Light.TurboColor = &ColorSetting{Fill: "#0000FF"}
	light := profileLighting(&cfg)
	if light.Sequence != driver.SEQUENCE_CUSTOM || light.TurboDefaultColor != [3]byte{0, 0, 255} {
		t.Fatalf("expected custom blue Turbo lighting, got %+v", light)
	}
	cfg.Turbo = false
	if normal := profileLighting(&cfg); normal.Sequence != 2 || normal.Color != 2 {
		t.Fatalf("lost original A75 effect: %+v", normal)
	}
}
