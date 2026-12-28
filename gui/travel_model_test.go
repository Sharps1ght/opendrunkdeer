package gui

import (
	"slices"
	"testing"

	"github.com/2xxn/cli-drunkdeer/driver"
)

func TestCalculatedRapidTrigger(t *testing.T) {
	p := defaultProfile("G60")
	p.DefaultActuation = 1.7
	p.RapidTrigger = RapidTriggerProfile{Enabled: true, DefaultDownstroke: .3, DefaultUpstroke: .3}
	p.RapidTriggers["A"] = [2]float32{.5, .6}
	precision := driver.Precision{}
	m := newTravelModel(p, precision)
	w, a := driver.GetIndexByKey("W", p.Model), driver.GetIndexByKey("A", p.Model)
	var events []bool
	for _, step := range []struct {
		depth byte
		down  bool
	}{
		{10, false}, {17, true}, {33, true}, {31, true}, {30, false},
		{25, false}, {27, false}, {28, true}, {0, false}, {10, false},
	} {
		var frame driver.TravelFrame
		frame[w], frame[a] = step.depth, 20
		if step.depth == 30 {
			frame[a] = 17 // same reversal as W, but a different RT Up
		}
		values := m.sample(frame, precision, func(i int, down bool) {
			if i == w {
				events = append(events, down)
			}
		})
		if values[w].CalculatedDown != step.down || !values[a].CalculatedDown {
			t.Fatalf("depth %d: W=%+v A=%+v", step.depth, values[w], values[a])
		}
		if _, ok := values[w]; ok != (step.depth > 0) {
			t.Fatal("only nonzero travel should highlight the key")
		}
	}
	if !slices.Equal(events, []bool{true, false, true, false}) {
		t.Fatalf("unexpected transitions: %v", events)
	}
}

func TestCalculatedFixedPointAndZeroRT(t *testing.T) {
	p := defaultProfile("G60")
	p.ActuationPoints["W"] = 1.5
	p.RapidTriggers["W"] = [2]float32{0, 0}
	w := driver.GetIndexByKey("W", p.Model)
	for _, rt := range []bool{false, true} {
		p.RapidTrigger.Enabled = rt
		m := newTravelModel(p, driver.Precision{})
		var changes []byte
		for _, depth := range []byte{14, 15, 20, 20, 19, 19, 20, 14, 0} {
			if m.update(w, depth) {
				changes = append(changes, depth)
			}
		}
		want := []byte{15, 14}
		if rt {
			want = []byte{15, 19, 20, 14}
		}
		if !slices.Equal(changes, want) {
			t.Errorf("RT=%t: transitions at %v, want %v", rt, changes, want)
		}
	}
}
