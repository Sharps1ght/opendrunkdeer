package gui

import (
	"context"
	"fmt"
	"strconv"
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
	view    fyne.CanvasObject
	active  bool
	held    map[fyne.KeyName]bool
	events  []string
	history *widget.List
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
	action := "Up"
	if down {
		action = "Down"
	}
	if len(t.events) == 200 {
		t.events = t.events[1:]
	}
	t.events = append(t.events, fmt.Sprintf("%s %-4s %s", time.Now().Format("15:04:05.000"), action, name))
	t.history.Refresh()
	t.history.ScrollToTop()
}

func (t *keyTester) clear() {
	clear(t.held)
	t.events = nil
	t.history.Refresh()
}

func trackKeyTravel(ctx context.Context, writes *keyboardWrites, model string, kb *kbwidget.KeyboardWidget, status *widget.Label) {
	var last driver.TravelFrame
	first := true
	update := func(frame driver.TravelFrame, precision driver.Precision) {
		if !first && frame == last {
			return
		}
		initial := first
		last, first = frame, false
		fyne.Do(func() {
			if ctx.Err() != nil {
				return
			}
			if initial {
				status.SetText(model + " · Live physical travel (mm)")
			}
			values := make(map[int]string)
			for i, raw := range frame {
				if raw != 0 {
					values[i] = strconv.FormatFloat(float64(raw)/float64(precision.Scale()), 'f', displayDigits(precision), 64)
				}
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
	t.history = widget.NewList(func() int { return len(t.events) }, row, func(i int, o fyne.CanvasObject) {
		o.(*widget.Label).SetText(t.events[len(t.events)-1-i])
	})
	t.history.OnSelected = func(i int) {
		t.history.Unselect(i)
		w.Canvas().Focus(t)
	}
	kb := kbwidget.NewKeyboardWidget(model)
	kb.SetKeyDetails(profile.keyDetails(precision))
	kb.SetTravel(map[int]string{}, displayDigits(precision))
	status := widget.NewLabel("")
	status.Truncation = fyne.TextTruncateEllipsis
	pauseBtn := widget.NewButton("Pause", nil)
	var cancel context.CancelFunc
	var done chan struct{}
	pause := func() {
		if !t.active {
			return
		}
		t.active = false
		if cancel != nil {
			cancel()
			<-done // finish the stop report before returning to profile writes
			cancel = nil
		}
		clear(t.held)
		kb.ResetTravel()
		status.SetText("Paused")
		pauseBtn.SetText("Resume")
	}
	start := func() {
		t.active = true
		w.Canvas().Focus(t)
		pauseBtn.SetText("Pause")
		if !connected {
			status.SetText("Window events only · No matching keyboard connected")
			return
		}
		status.SetText("Reading key travel…")
		ctx, stop := context.WithCancel(context.Background())
		cancel = stop
		done = make(chan struct{})
		go func() {
			defer close(done)
			trackKeyTravel(ctx, writes, model, kb, status)
		}()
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
	bar := container.NewBorder(nil, nil, widget.NewLabel("Key test"), container.NewHBox(pauseBtn, clearBtn, stopBtn), status)
	events := container.NewBorder(widget.NewLabel("Events · newest first"), nil, nil, nil, t.history)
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
