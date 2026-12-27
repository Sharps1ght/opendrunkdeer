package gui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/2xxn/cli-drunkdeer/driver"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
)

func TestProfileWithoutLighting(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	window := a.NewWindow("lighting")
	defer window.Close()
	dir := t.TempDir()
	p := defaultProfile("G60")
	p.Light.Colors["W"] = "#FF6464"
	if err := saveProfile(filepath.Join(dir, "a.json"), p); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "b.json")
	const official = `{"storagename":"ddeerG60Profile1","keys_array":[{"keyname":"W","action_point":1.5}]}`
	if err := os.WriteFile(path, []byte(official), 0600); err != nil {
		t.Fatal(err)
	}
	checkOmitted := func(file string) {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if fields["light"] != nil || fields["preserveLighting"] != nil || fields["turbo"] != nil || string(fields["defaultActuation"]) != "1.5" {
			t.Fatalf("unexpected converted profile: %s", data)
		}
	}
	applied := false
	writes := &keyboardWrites{run: func(_ []byte, args ...string) error {
		if len(args) != 2 || args[0] != "load" {
			t.Errorf("unexpected lighting command %v", args)
			return nil
		}
		checkOmitted(args[1])
		applied = true
		return nil
	}}
	defer writes.cancelPending()
	setupWindow(window, dir, &driver.DDKeyboardIdentity{KeyboardModel: "G60"}, "", false, writes)
	var profiles, effects *widget.Select
	var save, apply *widget.Button
	var visit func(fyne.CanvasObject)
	visit = func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *fyne.Container:
			for _, child := range v.Objects {
				visit(child)
			}
		case *widget.Select:
			switch v.Selected {
			case "a":
				profiles = v
			case "Custom Light":
				effects = v
			}
		case *widget.Button:
			switch v.Text {
			case "Save":
				save = v
			case "Apply":
				apply = v
			}
		}
	}
	visit(window.Content())
	if profiles == nil || effects == nil || save == nil || apply == nil {
		t.Fatal("missing profile controls")
	}
	profiles.SetSelected("b")
	if effects.Selected != "Custom Light" || writes.pending != nil {
		t.Fatal("switch changed the inherited effect or queued a lighting write")
	}
	apply.OnTapped()
	if data, err := os.ReadFile(path); err != nil || !applied || string(data) != official {
		t.Fatal("Apply should use a temporary file without replacing the export")
	}
	save.OnTapped()
	checkOmitted(path)
	effects.SetSelectedIndex(0)
	writes.cancelPending()
	save.OnTapped()
	saved, err := loadProfile(path)
	if err != nil || saved.inheritedLight || saved.Light.Enabled || saved.Light.Colors["W"] != "#FF6464" {
		t.Fatalf("explicit Off should retain the previous custom colors: %+v, %v", saved, err)
	}
}

func TestA75TurboStartupAndToggle(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	window := a.NewWindow("lighting")
	dir := t.TempDir()
	p := defaultProfile("A75")
	p.Turbo = true
	p.Light.Sequence = 2
	p.Light.ColorIndex = 2
	p.Light.TurboColor = "#0000FF"
	if err := saveProfile(dir+"/default.json", p); err != nil {
		t.Fatal(err)
	}
	var switches []bool
	var fail bool
	writes := &keyboardWrites{run: func(data []byte, args ...string) error {
		if len(args) != 1 || args[0] != "sync-turbo" {
			t.Errorf("unexpected keyboard command: %v", args)
			return nil
		}
		var snapshot Profile
		if err := json.Unmarshal(data, &snapshot); err != nil {
			t.Fatal(err)
		}
		switches = append(switches, snapshot.Turbo)
		if fail {
			return errors.New("B5 timeout")
		}
		return nil
	}}
	defer writes.cancelPending()
	setupWindow(window, dir, &driver.DDKeyboardIdentity{KeyboardModel: "A75"}, "", false, writes)
	window.Show()
	var turbo *widget.Check
	var hex *widget.Entry
	var effect, preset *widget.Select
	var visit func(fyne.CanvasObject)
	visit = func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *kbwidget.MinSizeWrap:
			visit(v.Inner)
		case *fyne.Container:
			for _, child := range v.Objects {
				visit(child)
			}
		case *widget.Check:
			if v.Text == "Turbo" {
				turbo = v
			}
		case *widget.Select:
			if v.Selected == "Custom Light" {
				effect = v
			} else if len(v.Options) > 0 && v.Options[0] == "Rainbow" {
				preset = v
			}
		case *widget.Entry:
			if v.Text == "#0000FF" {
				hex = v
			}
		}
	}
	visit(window.Content())
	if turbo == nil || !turbo.Checked || effect == nil || !effect.Disabled() || preset == nil || !preset.Disabled() || hex == nil || hex.Disabled() {
		t.Fatal("expected editable Turbo color and locked effect controls")
	}
	if writes.pending != nil || len(switches) != 0 {
		t.Fatal("startup triggered a keyboard write")
	}
	hex.SetText("#112233")
	turbo.SetChecked(false)
	if !hex.Disabled() || effect.Disabled() || effect.Selected != "Always On" || preset.Disabled() || preset.Selected != "Green" || writes.pending != nil {
		t.Fatal("unticking Turbo did not restore the A75 preset and cancel the stale preview")
	}
	turbo.SetChecked(true)
	if hex.Disabled() || effect.Selected != "Custom Light" || !effect.Disabled() {
		t.Fatal("re-enabling Turbo did not restore Custom Light")
	}
	if len(switches) != 2 || switches[0] || !switches[1] {
		t.Fatalf("expected immediate off/on commands, got %v", switches)
	}
	fail = true
	turbo.SetChecked(false)
	if !turbo.Checked || hex.Disabled() || !effect.Disabled() || len(switches) != 3 {
		t.Fatal("failed toggle should restore the checkbox without a second write")
	}
}
