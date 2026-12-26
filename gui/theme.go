package gui

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	kbwidget "github.com/2xxn/cli-drunkdeer/gui/widget"
)

const themePreference = "appearance.theme"

type appTheme struct {
	fyne.Theme
	mode string
	mono fyne.Resource
}

func (t *appTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	// System uses the live variant supplied by Fyne.
	switch t.mode {
	case "Light":
		variant = theme.VariantLight
	case "Dark":
		variant = theme.VariantDark
	}
	return t.Theme.Color(name, variant)
}

func (t *appTheme) Font(style fyne.TextStyle) fyne.Resource {
	if t.mono != nil {
		return t.mono
	}
	return t.Theme.Font(style)
}

func (t *appTheme) Size(name fyne.ThemeSizeName) float32 {
	size := t.Theme.Size(name)
	if t.mono != nil {
		return size * 1.2
	}
	return size
}

func preferredTheme(a fyne.App) string {
	switch mode := a.Preferences().String(themePreference); mode {
	case "Light", "Dark":
		return mode
	default:
		return "System"
	}
}

func applyAppTheme(a fyne.App, mode string) {
	t := &appTheme{Theme: theme.DefaultTheme(), mode: mode}
	if data := kbwidget.MonospaceFontData(); len(data) > 0 {
		t.mono = fyne.NewStaticResource("Monospace.ttf", data)
	}
	a.Settings().SetTheme(t)
}

type themeMenuButton struct {
	widget.Button
	enter, leave func()
}

func (b *themeMenuButton) MouseIn(e *desktop.MouseEvent) {
	b.Button.MouseIn(e)
	b.enter()
}

func (b *themeMenuButton) MouseOut() {
	b.Button.MouseOut()
	b.leave()
}

func newThemeDropdown(w fyne.Window) *themeMenuButton {
	a := fyne.CurrentApp()
	current := preferredTheme(a)
	content := container.NewVBox()
	menu := widget.NewPopUp(content, w.Canvas())
	menu.Hide()
	var generation int
	enter := func() { generation++ }
	leave := func() {
		// Allow the pointer to cross the padding between rows.
		generation++
		id := generation
		time.AfterFunc(150*time.Millisecond, func() {
			fyne.Do(func() {
				if generation == id && menu.Visible() {
					menu.Hide()
				}
			})
		})
	}
	row := func(text string, icon fyne.Resource, tap func()) *themeMenuButton {
		b := &themeMenuButton{enter: enter, leave: leave}
		b.Text, b.Icon, b.OnTapped = text, icon, tap
		b.Alignment = widget.ButtonAlignLeading
		b.Importance = widget.LowImportance
		b.ExtendBaseWidget(b)
		return b
	}
	// The popup takes over mouse input, so align its header with the trigger.
	trigger := row("Theme: "+current, theme.MenuDropDownIcon(), nil)
	trigger.IconPlacement = widget.ButtonIconTrailingText
	header := row(trigger.Text, trigger.Icon, menu.Hide)
	header.IconPlacement = widget.ButtonIconTrailingText
	content.Add(header)
	for _, mode := range []string{"System", "Light", "Dark"} {
		content.Add(row(mode, nil, func() {
			menu.Hide()
			if mode != current {
				current = mode
				trigger.SetText("Theme: " + mode)
				header.SetText(trigger.Text)
				a.Preferences().SetString(themePreference, mode)
				applyAppTheme(a, mode)
			}
		}))
	}
	trigger.enter = func() {
		enter()
		if menu.Visible() {
			return
		}
		for _, obj := range content.Objects[1:] {
			option := obj.(*themeMenuButton)
			if option.Text == current {
				option.SetIcon(theme.ConfirmIcon())
			} else {
				option.SetIcon(nil)
			}
		}
		menu.Resize(menu.MinSize())
		offset := -theme.InnerPadding() / 2
		menu.ShowAtRelativePosition(fyne.NewPos(offset, offset), trigger)
	}
	trigger.OnTapped = trigger.enter
	return trigger
}
