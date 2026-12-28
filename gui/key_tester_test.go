package gui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/2xxn/cli-drunkdeer/driver"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
)

func TestPollingToggleKeepsWindowEvents(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(widget.NewLabel("Editor"))
	defer w.Close()
	w.Resize(fyne.NewSize(1700, 720))
	// Hold the polling worker before it opens a device.
	writes := &keyboardWrites{previewDone: make(chan struct{})}
	showKeyTester(w, defaultProfile("G60"), driver.Precision{}, true, writes)
	view := w.Content().(*keyTester)
	var poll *widget.Check
	var calculated *widget.Button
	var find func(fyne.CanvasObject)
	find = func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *fyne.Container:
			for _, child := range v.Objects {
				find(child)
			}
		case *kbwidget.MinSizeWrap:
			find(v.Inner)
		case *widget.Check:
			poll = v
		case *widget.Button:
			if v.Text == "Calculated" {
				calculated = v
			}
		}
	}
	find(view.view)
	if poll == nil || !poll.Checked || calculated == nil {
		t.Fatal("missing tester controls")
	}
	view.calculated = []string{"predicted"}
	test.Tap(calculated)
	key := &fyne.KeyEvent{Name: fyne.KeyW}
	view.KeyDown(key)
	if !view.showCalculated || len(view.visibleEvents()) != 1 || view.visibleEvents()[0] != "predicted" {
		t.Fatal("OS event leaked into the calculated history")
	}
	test.Tap(poll)
	view.KeyUp(key)
	if poll.Checked || view.showCalculated || !view.active || len(view.visibleEvents()) != 2 || w.Canvas().Focused() != view {
		t.Fatal("stopping polling interrupted OS events")
	}
}

func TestKeyTesterSession(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	profile := defaultProfile("G60")
	kb := kbwidget.NewKeyboardWidget(profile.Model)
	kb.SetKeyDetails(profile.keyDetails(driver.Precision{}))
	editor := container.NewCenter(kb)
	w := test.NewWindow(editor)
	defer w.Close()
	w.Resize(kb.MinSize().Add(fyne.NewSize(456, 200)))
	editorSize, keyPos := w.Canvas().Size(), kb.Position()
	showKeyTester(w, profile, driver.Precision{}, false, nil)
	view := w.Content().(*keyTester)
	if w.Canvas().Size() != editorSize || view.MinSize().Height > editorSize.Height || view.MinSize().Width > editorSize.Width {
		t.Fatalf("tester requires a resize: editor %v, tester minimum %v, canvas %v", editorSize, view.MinSize(), w.Canvas().Size())
	}
	historyPos := a.Driver().AbsolutePositionForObject(view.history)
	if historyPos.X < kb.MinSize().Width || view.history.Size().Height < editorSize.Height/2 {
		t.Fatalf("expected full-height event sidebar: position %v, size %v", historyPos, view.history.Size())
	}
	if w.Canvas().Focused() != view {
		t.Fatal("test view did not take keyboard focus")
	}
	key := &fyne.KeyEvent{Name: fyne.KeyW}
	view.KeyDown(key)
	view.KeyDown(key)
	view.KeyUp(key)
	view.KeyDown(key)
	if len(view.events) != 3 {
		t.Fatalf("unexpected events: %v", view.events)
	}
	a.Lifecycle().(interface{ OnExitedForeground() func() }).OnExitedForeground()()
	view.KeyUp(key)
	view.KeyDown(key)
	if view.active || len(view.held) != 0 || len(view.events) != 3 {
		t.Fatal("focus loss did not pause the test")
	}
	tap := func(label string) {
		var find func(fyne.CanvasObject) bool
		find = func(obj fyne.CanvasObject) bool {
			switch v := obj.(type) {
			case *widget.Button:
				if v.Text == label {
					test.Tap(v)
					return true
				}
			case *fyne.Container:
				for _, c := range v.Objects {
					if find(c) {
						return true
					}
				}
			}
			return false
		}
		if !find(view.view) {
			t.Fatalf("missing %s", label)
		}
	}
	tap("Resume")
	view.KeyDown(key)
	if len(view.events) != 4 {
		t.Fatal("resume did not preserve history")
	}
	tap("Clear")
	if len(view.events) != 0 || len(view.held) != 0 {
		t.Fatal("clear did not reset the test")
	}
	view.KeyDown(key)
	tap("Stop testing")
	if w.Content() != editor || view.active || len(view.events) != 0 || len(view.held) != 0 {
		t.Fatal("stop did not discard the session and restore the editor")
	}
	if w.Canvas().Size() != editorSize || kb.Position() != keyPos {
		t.Fatalf("editor geometry changed: canvas %v, keyboard at %v; want %v, %v", w.Canvas().Size(), kb.Position(), editorSize, keyPos)
	}
}
