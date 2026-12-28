package gui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/2xxn/cli-drunkdeer/driver"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
)

// Execute background completions on the same thread as the headless UI.
func captureCompletion(t *testing.T, writes *keyboardWrites) func() {
	queue := make(chan func(), 1)
	writes.dispatch = func(f func()) { queue <- f }
	return func() {
		t.Helper()
		select {
		case f := <-queue:
			f()
		case <-time.After(3 * time.Second):
			t.Fatal("keyboard write did not finish")
		}
	}
}

func TestApplyDuringEditsAndClose(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	window := a.NewWindow("Apply")
	dir := t.TempDir()
	path := filepath.Join(dir, "default.json")
	p := defaultProfile("G60")
	p.RapidTrigger.Enabled = true
	if err := saveProfile(path, p); err != nil {
		t.Fatal(err)
	}
	writes := newKeyboardWrites(false)
	finish := captureCompletion(t, writes)
	writes.run = func(_ []byte, args ...string) error {
		if args[0] != "load" {
			return errors.New("unexpected command")
		}
		applied, err := loadProfile(args[1])
		if err == nil && !applied.RapidTrigger.Enabled {
			t.Error("later edits changed the in-flight profile")
		}
		return err
	}
	setupWindow(window, dir, &driver.DDKeyboardIdentity{KeyboardModel: "G60"}, "", false, writes)
	closed := false
	window.SetOnClosed(func() { closed = true })
	buttons := make(map[string]*widget.Button)
	checks := make(map[string]*widget.Check)
	var visit func(fyne.CanvasObject)
	visit = func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *fyne.Container:
			for _, child := range v.Objects {
				visit(child)
			}
		case *widget.Button:
			buttons[v.Text] = v
		case *widget.Check:
			checks[v.Text] = v
		}
	}
	visit(window.Content())
	apply := buttons["Apply"]
	// Hold the device as if an earlier preview were still running.
	writes.device.Lock()
	apply.OnTapped()
	if !checks["Turbo"].Disabled() || !buttons["Test keys"].Disabled() || checks["Rapid Trigger"].Disabled() {
		t.Error("only conflicting controls should be locked")
	}
	checks["Rapid Trigger"].SetChecked(false)
	buttons["Save"].OnTapped()
	writes.device.Unlock()
	finish()
	if apply.Text != "Apply" || apply.Disabled() || checks["Turbo"].Disabled() || buttons["Test keys"].Disabled() {
		t.Fatal("completion marked later edits as applied or left the editor locked")
	}
	if saved, err := loadProfile(path); err != nil || saved.RapidTrigger.Enabled {
		t.Fatal("Save did not capture the new edits")
	}
	checks["Rapid Trigger"].SetChecked(true)
	writes.device.Lock()
	apply.OnTapped()
	buttons["Close"].OnTapped()
	if closed {
		t.Error("window closed while the write was pending")
	}
	writes.device.Unlock()
	finish()
	if !closed {
		t.Fatal("window did not close after completion")
	}
}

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
	var applied []byte
	writes := &keyboardWrites{run: func(_ []byte, args ...string) error {
		if len(args) != 2 || args[0] != "load" {
			t.Errorf("unexpected lighting command %v", args)
			return nil
		}
		var err error
		applied, err = os.ReadFile(args[1])
		return err
	}}
	finish := captureCompletion(t, writes)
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
	if !apply.Disabled() || apply.Text != "Applying…" || save.Disabled() || !profiles.Disabled() {
		t.Fatal("expected to be able to save edits but not switch profiles or apply twice")
	}
	finish()
	if apply.Disabled() || apply.Text != "Applied ✓" {
		t.Fatal("missing successful Apply status")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != official {
		t.Fatal("Apply should use a temporary file without replacing the export")
	}
	save.OnTapped()
	checkOmitted(path)
	if saved, err := os.ReadFile(path); err != nil || string(saved) != string(applied) {
		t.Fatal("Apply and Save produced different snapshots")
	}
	effects.SetSelectedIndex(0)
	if apply.Text != "Apply" {
		t.Fatal("editing lighting should clear the Applied status")
	}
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
			return err
		}
		switches = append(switches, snapshot.Turbo)
		if fail {
			return errors.New("B5 timeout")
		}
		return nil
	}}
	finish := captureCompletion(t, writes)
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
	if !turbo.Disabled() {
		t.Fatal("Turbo should be locked until the command finishes")
	}
	finish()
	if !hex.Disabled() || effect.Disabled() || effect.Selected != "Always On" || preset.Disabled() || preset.Selected != "Green" || writes.pending != nil {
		t.Fatal("unticking Turbo did not restore the A75 preset and cancel the stale preview")
	}
	turbo.SetChecked(true)
	finish()
	if hex.Disabled() || effect.Selected != "Custom Light" || !effect.Disabled() {
		t.Fatal("re-enabling Turbo did not restore Custom Light")
	}
	if len(switches) != 2 || switches[0] || !switches[1] {
		t.Fatalf("expected immediate off/on commands, got %v", switches)
	}
	fail = true
	turbo.SetChecked(false)
	finish()
	if !turbo.Checked || hex.Disabled() || !effect.Disabled() || len(switches) != 3 {
		t.Fatal("failed toggle should restore the checkbox without a second write")
	}
}
