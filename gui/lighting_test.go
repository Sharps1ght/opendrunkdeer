package gui

import (
	"encoding/json"
	"errors"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/2xxn/cli-drunkdeer/driver"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
)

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
