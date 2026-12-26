package gui

import (
	"math"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/2xxn/cli-drunkdeer/driver"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
)

func TestKeyDetails(t *testing.T) {
	p := defaultProfile("G60")
	p.DefaultActuation = 1.7
	p.RapidTrigger = RapidTriggerProfile{Enabled: true, DefaultDownstroke: .4, DefaultUpstroke: .7}
	p.ActuationPoints["W"] = 2.9
	p.RapidTriggers["A"] = [2]float32{0, .6}
	details := p.keyDetails(driver.Precision{})
	for name, want := range map[string]kbwidget.KeyDetails{
		"W": {Actuation: "2.9", Down: "0.2", Up: "0.7"},
		"A": {Actuation: "1.7", Down: "0.0", Up: "0.6"},
		"D": {Actuation: "1.7", Down: "0.4", Up: "0.7"},
	} {
		if got := details[driver.GetIndexByKey(name, p.Model)]; got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	p.RapidTrigger.Enabled = false
	if got := p.keyDetails(driver.Precision{})[44]; got != (kbwidget.KeyDetails{Actuation: "2.9"}) {
		t.Errorf("RT disabled: %q", got)
	}
}

func TestRTEditInheritsOtherAxis(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	window := a.NewWindow("RT")
	dir := t.TempDir()
	path := filepath.Join(dir, "default.json")
	p := defaultProfile("G60")
	p.DefaultActuation = 1.7
	p.RapidTrigger = RapidTriggerProfile{Enabled: true, DefaultDownstroke: .4, DefaultUpstroke: .7}
	p.RapidTriggers["A"] = [2]float32{.6, 0}
	p.ActuationPoints["W"] = 2.9
	if err := saveProfile(path, p); err != nil {
		t.Fatal(err)
	}
	writes := &keyboardWrites{run: func([]byte, ...string) error {
		t.Error("RT editing must not write to the keyboard")
		return nil
	}}
	defer writes.cancelPending()
	setupWindow(window, dir, &driver.DDKeyboardIdentity{KeyboardModel: "G60"}, "", false, writes)
	var kb *kbwidget.KeyboardWidget
	var save *widget.Button
	controls := map[string]*widget.Slider{}
	var visit func(fyne.CanvasObject)
	visit = func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *fyne.Container:
			var label string
			var slider *widget.Slider
			for _, child := range v.Objects {
				if l, ok := child.(*widget.Label); ok {
					label = l.Text
				}
				if wrap, ok := child.(*kbwidget.MinSizeWrap); ok {
					slider, _ = wrap.Inner.(*widget.Slider)
				}
				visit(child)
			}
			if slider != nil {
				controls[label] = slider
			}
		case *kbwidget.KeyboardWidget:
			kb = v
		case *widget.Button:
			if v.Text == "Save" {
				save = v
			}
		}
	}
	visit(window.Content())
	down, up := controls["RT\nDown"], controls["RT\nUp"]
	if kb == nil || save == nil || down == nil || up == nil {
		t.Fatal("missing RT controls")
	}
	if kb.Size().Height < kb.MinSize().Height || kb.Size().Width < kb.MinSize().Width {
		t.Fatalf("details clipped: size %v, minimum %v", kb.Size(), kb.MinSize())
	}
	kb.SelectKeys([]int{44, 64}) // W and A
	if down.Max != .2 || up.Max != 3.1 {
		t.Fatalf("unexpected group limits: %g / %g", down.Max, up.Max)
	}
	down.SetValue(.1)
	kb.ClearSelection()
	if math.Abs(down.Value-.4) > 1e-6 || math.Abs(up.Value-.7) > 1e-6 {
		t.Fatalf("deselection did not restore defaults: %.15g / %.15g", down.Value, up.Value)
	}
	kb.SelectKeys([]int{66}) // D
	up.SetValue(0)
	save.OnTapped()
	saved, err := loadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string][2]float32{"W": {.1, .7}, "A": {.1, 0}, "D": {.4, 0}} {
		if got := saved.RapidTriggers[key]; got != want {
			t.Errorf("%s: got %v want %v", key, got, want)
		}
	}
}
