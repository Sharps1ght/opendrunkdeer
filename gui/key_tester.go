package gui

import (
	"context"
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"github.com/2xxn/cli-drunkdeer/driver"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
	"github.com/2xxn/cli-drunkdeer/internal/drunkdeer"
)

// Only this focused view receives desktop key transitions. TypedKey also
// includes automatic repeats, so it must not add events to the history.
type keyTester struct {
	widget.BaseWidget
	view           fyne.CanvasObject
	active         bool
	held           map[fyne.KeyName]bool
	events         []string
	calculated     []string
	showCalculated bool
	history        *widget.List
}

func (t *keyTester) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(t.view) }
func (t *keyTester) FocusGained()                        {}
func (t *keyTester) FocusLost()                          {}
func (t *keyTester) TypedKey(*fyne.KeyEvent)             {}
func (t *keyTester) TypedRune(rune)                      {}
func (t *keyTester) AcceptsTab() bool                    { return t.active }
func (t *keyTester) KeyDown(e *fyne.KeyEvent)            { t.record(e, true) }
func (t *keyTester) KeyUp(e *fyne.KeyEvent)              { t.record(e, false) }

func (t *keyTester) record(e *fyne.KeyEvent, down bool) {
	name := e.Name
	if name == "" || name == fyne.KeyUnknown {
		name = fyne.KeyName(fmt.Sprintf("Scan %d", e.Physical.ScanCode))
	}
	if !t.active || t.held[name] == down {
		return
	}
	t.held[name] = down
	t.events = appendEvent(t.events, time.Now(), string(name), down)
	if !t.showCalculated {
		t.refreshHistory()
	}
}

func appendEvent(events []string, at time.Time, name string, down bool) []string {
	action := "Up"
	if down {
		action = "Down"
	}
	if len(events) == 200 {
		events = events[1:]
	}
	return append(events, fmt.Sprintf("%s %-4s %s", at.Format("15:04:05.000"), action, name))
}

func (t *keyTester) visibleEvents() []string {
	if t.showCalculated {
		return t.calculated
	}
	return t.events
}

func (t *keyTester) refreshHistory() {
	t.history.Refresh()
	t.history.ScrollToTop()
}

func (t *keyTester) clear() {
	clear(t.held)
	t.events = nil
	t.calculated = nil
	t.refreshHistory()
}

func (t *keyTester) trackKeyTravel(ctx context.Context, writes *keyboardWrites, profile *Profile, kb *kbwidget.KeyboardWidget, status *widget.Label) {
	model := profile.Model
	var last driver.TravelFrame
	var prediction *travelModel
	first := true
	update := func(frame driver.TravelFrame, precision driver.Precision) {
		if !first && frame == last {
			return
		}
		initial := first
		last, first = frame, false
		at := time.Now()
		fyne.Do(func() {
			if ctx.Err() != nil {
				return
			}
			if initial {
				prediction = newTravelModel(profile, precision)
				kb.SetKeyDetails(profile.keyDetails(precision))
				status.SetText(model + " · Travel (mm) · Green = calculated down · Teal = travel only")
			}
			changed := false
			values := prediction.sample(frame, precision, func(i int, down bool) {
				if key := driver.GetKeyByIndex(i, model); key != "" {
					t.calculated = appendEvent(t.calculated, at, key, down)
					changed = true
				}
			})
			if changed && t.showCalculated {
				t.refreshHistory()
			}
			kb.SetTravel(values, displayDigits(precision))
		})
	}
	err := writes.withTester(ctx, func() error {
		return drunkdeer.TrackTravel(ctx, model, update)
	})
	if err != nil {
		fyne.Do(func() {
			if ctx.Err() == nil {
				kb.ResetTravel()
				status.SetText("Window events only · " + err.Error())
			}
		})
	}
}

func showKeyTester(w fyne.Window, profile *Profile, precision driver.Precision, connected bool, writes *keyboardWrites) {
	model := profile.Model
	editor := w.Content()
	t := &keyTester{held: make(map[fyne.KeyName]bool)}
	row := func() fyne.CanvasObject {
		label := widget.NewLabel("")
		label.Truncation = fyne.TextTruncateEllipsis
		return label
	}
	t.history = widget.NewList(func() int { return len(t.visibleEvents()) }, row, func(i int, o fyne.CanvasObject) {
		events := t.visibleEvents()
		o.(*widget.Label).SetText(events[len(events)-1-i])
	})
	t.history.OnSelected = func(i int) {
		t.history.Unselect(i)
		w.Canvas().Focus(t)
	}
	kb := kbwidget.NewKeyboardWidget(model)
	kb.SetKeyDetails(profile.keyDetails(precision))
	kb.SetTravel(map[int]kbwidget.KeyTravel{}, displayDigits(precision))
	osEvents := widget.NewButton("OS", nil)
	calculated := widget.NewButton("Calculated", nil)
	osEvents.Importance = widget.HighImportance
	selectSource := func(predicted bool) {
		t.showCalculated = predicted
		osEvents.Importance, calculated.Importance = widget.HighImportance, widget.MediumImportance
		if predicted {
			osEvents.Importance, calculated.Importance = widget.MediumImportance, widget.HighImportance
		}
		osEvents.Refresh()
		calculated.Refresh()
		t.refreshHistory()
		w.Canvas().Focus(t)
	}
	osEvents.OnTapped = func() { selectSource(false) }
	calculated.OnTapped = func() { selectSource(true) }
	source := container.NewGridWithColumns(2, osEvents, calculated)
	poll := widget.NewCheck("Poll travel", nil)
	poll.SetChecked(connected)
	if !connected {
		poll.Disable()
		calculated.Disable()
	}
	status := widget.NewLabel("")
	status.Truncation = fyne.TextTruncateEllipsis
	pauseBtn := widget.NewButton("Pause", nil)
	var cancel context.CancelFunc
	var done chan struct{}
	stopPolling := func() {
		if cancel != nil {
			cancel()
			<-done // finish the stop report before returning to profile writes
			cancel = nil
		}
		kb.ResetTravel()
	}
	pause := func() {
		if !t.active {
			return
		}
		t.active = false
		stopPolling()
		clear(t.held)
		status.SetText("Paused")
		pauseBtn.SetText("Resume")
	}
	startPolling := func() {
		if !connected {
			status.SetText("Window events only · No matching keyboard connected")
			return
		}
		if !poll.Checked {
			status.SetText("OS events only · Travel polling off")
			return
		}
		status.SetText("Reading key travel…")
		ctx, stop := context.WithCancel(context.Background())
		cancel = stop
		done = make(chan struct{})
		go func() {
			defer close(done)
			t.trackKeyTravel(ctx, writes, profile, kb, status)
		}()
	}
	poll.OnChanged = func(enabled bool) {
		if !enabled {
			selectSource(false)
		}
		if t.active {
			stopPolling()
			startPolling()
		}
		w.Canvas().Focus(t)
	}
	start := func() {
		t.active = true
		w.Canvas().Focus(t)
		pauseBtn.SetText("Pause")
		startPolling()
	}
	pauseBtn.OnTapped = func() {
		if t.active {
			pause()
		} else {
			start()
		}
	}
	clearBtn := widget.NewButton("Clear", func() {
		t.clear()
		w.Canvas().Focus(t)
	})
	lifecycle := fyne.CurrentApp().Lifecycle()
	finish := func() {
		pause()
		lifecycle.SetOnExitedForeground(nil)
		t.clear()
	}
	stopBtn := widget.NewButton("Stop testing", func() {
		finish()
		w.SetOnClosed(nil)
		w.SetContent(editor)
		editor.Refresh()
	})
	bar := container.NewBorder(nil, nil, poll, container.NewHBox(pauseBtn, clearBtn, stopBtn), status)
	events := container.NewBorder(source, nil, nil, nil, t.history)
	// Reuse the editor's slider space. If the window is unusually small,
	// scroll the keyboard rather than increasing the native window minimum.
	sidebarWidth := min(float32(420), max(float32(300), editor.Size().Width-kb.MinSize().Width-12))
	sidebar := kbwidget.NewMinSizeWrap(events, fyne.NewSize(sidebarWidth, events.MinSize().Height))
	t.view = container.NewBorder(bar, nil, nil, sidebar, container.NewScroll(container.NewCenter(kb)))
	t.ExtendBaseWidget(t)
	w.SetContent(t)
	w.SetOnClosed(finish)
	lifecycle.SetOnExitedForeground(pause)
	start()
}
