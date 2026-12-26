package drunkdeer

import (
	"testing"

	"github.com/2xxn/cli-drunkdeer/driver"
)

func TestPerKeyTravel(t *testing.T) {
	cfg := Config{
		Model:            "G60",
		DefaultActuation: 1.7,
		RapidTrigger:     RapidTriggerSettings{DefaultDownstroke: .4, DefaultUpstroke: .7},
		ActuationPoints:  map[string]float32{"W": 2.9, "A": 3.3},
		RapidTriggers:    map[string][2]float32{"W": {.5, .1}, "S": {0, 4}},
	}
	act, down, up := prepareKeySettings(&cfg, driver.Precision{})
	for key, want := range map[string][3]byte{
		"W": {29, 2, 1}, "A": {33, 0, 7}, "S": {17, 0, 31}, "D": {17, 4, 7},
	} {
		i := driver.GetIndexByKey(key, cfg.Model)
		if got := [3]byte{act[i], down[i], up[i]}; got != want {
			t.Errorf("%s: got %v want %v", key, got, want)
		}
	}
}
