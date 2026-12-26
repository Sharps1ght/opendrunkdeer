package gui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestThemeDropdown(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("Theme")
	trigger := newThemeDropdown(w)
	w.SetContent(container.NewCenter(trigger))
	w.Show()
	defer w.Close()
	w.Resize(fyne.NewSize(480, 600))
	c := w.Canvas()
	for _, mode := range []string{"Light", "Light", "Dark", "System"} {
		test.MoveMouse(c, a.Driver().AbsolutePositionForObject(trigger).Add(fyne.NewPos(10, 10)))
		menu := c.Overlays().Top().(*widget.PopUp)
		content := menu.Content.(*fyne.Container)
		for _, obj := range content.Objects[1:] {
			if obj.(*themeMenuButton).Text == mode {
				pos := content.Position().Add(obj.Position()).Add(fyne.NewPos(10, 10))
				test.MoveMouse(c, pos)
				test.TapCanvas(c, pos)
				break
			}
		}
		if c.Overlays().Top() != nil || preferredTheme(a) != mode || trigger.Text != "Theme: "+mode {
			t.Fatalf("selecting %s should save the theme and dismiss the dropdown", mode)
		}
	}
}
