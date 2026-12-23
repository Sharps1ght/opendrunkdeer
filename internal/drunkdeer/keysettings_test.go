package drunkdeer

import (
	"testing"

	"github.com/2xxn/cli-drunkdeer/driver"
)

func TestPrepareKeySettingsSkipsUnknownKeys(t *testing.T) {
	config := &Config{
		Model:            driver.KEYBOARD_G60,
		DefaultActuation: 2.0,
		ActuationPoints:  map[string]float32{"W": 0.5, "NOT_A_KEY": 1.0, "": 1.0},
		RapidTriggers:    map[string][2]float32{"A": {0.3, 0.4}, "NOT_A_KEY": {1, 1}},
	}

	actuations, downstrokes, upstrokes := (&App{}).prepareKeySettings(config)

	w := driver.GetIndexByKey("W", driver.KEYBOARD_G60)
	if actuations[w] != 5 {
		t.Fatalf("W actuation = %d, want 5", actuations[w])
	}
	a := driver.GetIndexByKey("A", driver.KEYBOARD_G60)
	if downstrokes[a] != 3 || upstrokes[a] != 4 {
		t.Fatalf("A rapid trigger = %d/%d, want 3/4", downstrokes[a], upstrokes[a])
	}
}
