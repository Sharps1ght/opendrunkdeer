package widget

import (
	"image"
	"image/color"
	"log"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var monoFontData []byte
var monoFontOnce sync.Once

func MonospaceFontData() []byte {
	monoFontOnce.Do(func() {
		path := findSystemMonospace()
		if path == "" {
			return
		}
		monoFontData, _ = os.ReadFile(path)
	})
	return monoFontData
}

func initFontFaces() map[int]font.Face {
	faces := make(map[int]font.Face)
	data := MonospaceFontData()
	if len(data) == 0 {
		log.Println("No monospace TTF found, falling back to bitmap font")
		for size := 12; size <= 24; size++ {
			faces[size] = basicfont.Face7x13
		}
		return faces
	}
	fnt, err := opentype.Parse(data)
	if err != nil {
		log.Printf("Failed to parse font: %v", err)
		for size := 12; size <= 24; size++ {
			faces[size] = basicfont.Face7x13
		}
		return faces
	}
	for size := 12; size <= 24; size++ {
		face, err := opentype.NewFace(fnt, &opentype.FaceOptions{
			Size:    float64(size),
			DPI:     72,
			Hinting: font.HintingFull,
		})
		if err != nil {
			log.Printf("Failed to create face at size %d: %v", size, err)
			faces[size] = basicfont.Face7x13
		} else {
			faces[size] = face
		}
	}
	return faces
}

func findSystemMonospace() string {
	for _, q := range []string{"MartianMono Nerd Font:style=Bold", "MartianMono Nerd Font:style=Regular", "MartianMono Nerd Font",
		"monospace:style=Bold", "monospace:bold", "monospace"} {
		out, err := exec.Command("fc-match", "--format=%{file}", q).Output()
		if err == nil {
			p := strings.TrimSpace(string(out))
			if p != "" {
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}
	}
	fallback := []string{
		"/usr/share/fonts/noto/NotoSansMono-Bold.ttf",
		"/usr/share/fonts/truetype/noto/NotoSansMono-Bold.ttf",
		"/usr/share/fonts/noto/NotoSansMono-Regular.ttf",
		"/usr/share/fonts/truetype/noto/NotoSansMono-Regular.ttf",
		"/usr/share/fonts/dejavu/DejaVuSansMono-Bold.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf",
		"/usr/share/fonts/dejavu/DejaVuSansMono.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
		"/usr/share/fonts/TTF/DejaVuSansMono.ttf",
		"/usr/share/fonts/liberation/LiberationMono-Bold.ttf",
		"/usr/share/fonts/truetype/liberation/LiberationMono-Bold.ttf",
		"/usr/share/fonts/liberation/LiberationMono-Regular.ttf",
		"/usr/share/fonts/truetype/liberation/LiberationMono-Regular.ttf",
		"/usr/share/fonts/TTF/LiberationMono-Regular.ttf",
	}
	for _, p := range fallback {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

type KeyboardWidget struct {
	widget.BaseWidget
	layout             LayoutDef
	model              string
	selected           map[int]bool
	hoveredKey         int
	dragAnchor         fyne.Position
	dragging           bool
	dragStartSelected  map[int]bool
	raster             *canvas.Raster
	fontFaces          map[int]font.Face
	defaultKeyColor    color.Color
	customColors       map[int]color.Color
	keyDetails         []KeyDetails
	travel             map[int]KeyTravel
	idleTravel         string
	onSelectionChanged func()
	remapMode     string
	remappedKeys  map[int]bool
	remapNames    map[int]string
}

func NewKeyboardWidget(model string) *KeyboardWidget {
	k := &KeyboardWidget{
		layout:         GetLayoutDef(model),
		model:          model,
		selected:       make(map[int]bool),
		hoveredKey:     -1,
		fontFaces:      initFontFaces(),
		defaultKeyColor: color.RGBA{0x2d, 0x2d, 0x2d, 0xff},
		customColors:   make(map[int]color.Color),
	}
	k.ExtendBaseWidget(k)
	return k
}

func parseHexColor(hex string) color.Color {
	if !strings.HasPrefix(hex, "#") || len(hex) != 7 {
		return color.RGBA{0x2d, 0x2d, 0x2d, 0xff}
	}
	r, _ := strconv.ParseUint(hex[1:3], 16, 8)
	g, _ := strconv.ParseUint(hex[3:5], 16, 8)
	b, _ := strconv.ParseUint(hex[5:7], 16, 8)
	return color.RGBA{uint8(r), uint8(g), uint8(b), 0xff}
}

func (k *KeyboardWidget) SetColors(defaultFill string, perKey map[int]string) {
	if defaultFill != "" {
		k.defaultKeyColor = parseHexColor(defaultFill)
	} else {
		k.defaultKeyColor = color.RGBA{0x2d, 0x2d, 0x2d, 0xff}
	}
	k.customColors = make(map[int]color.Color)
	for idx, hex := range perKey {
		k.customColors[idx] = parseHexColor(hex)
	}
	k.Refresh()
}

func (k *KeyboardWidget) SetIndividualColor(idx int, hex string) {
	k.customColors[idx] = parseHexColor(hex)
	k.Refresh()
}

func (k *KeyboardWidget) SetModel(model string) {
	k.model = model
	k.layout = GetLayoutDef(model)
	k.Refresh()
}

type KeyDetails struct {
	Actuation, Down, Up string
}

// SetKeyDetails accepts formatted distances indexed by firmware key position.
// Passing nil restores the compact keyboard.
func (k *KeyboardWidget) SetKeyDetails(details []KeyDetails) {
	k.keyDetails = details
	k.Refresh()
}

type KeyTravel struct {
	Distance       string
	CalculatedDown bool
}

// SetTravel switches the tester keyboard to a read-only live display.
func (k *KeyboardWidget) SetTravel(values map[int]KeyTravel, digits int) {
	k.travel = values
	k.idleTravel = strconv.FormatFloat(0, 'f', digits, 64)
	k.Refresh()
}

func (k *KeyboardWidget) ResetTravel() {
	clear(k.travel)
	k.Refresh()
}

const travelHeight = 22

func (k *KeyboardWidget) displayLayout() LayoutDef {
	ld := k.layout
	if len(k.keyDetails) > 0 {
		ld.UnitSize = 82
		ld.RowHeight = 86
	}
	if k.travel != nil {
		ld.RowHeight += travelHeight
	}
	return ld
}

func (k *KeyboardWidget) SelectedKeys() []int {
	var keys []int
	for v := range k.selected {
		keys = append(keys, v)
	}
	return keys
}

func (k *KeyboardWidget) ClearSelection() {
	clear(k.selected)
	k.selectionChanged()
}

func (k *KeyboardWidget) SelectKeys(keys []int) {
	for _, v := range keys {
		k.selected[v] = true
	}
	k.selectionChanged()
}

// ToggleKeys completes a partial selection or deselects a fully selected group.
func (k *KeyboardWidget) ToggleKeys(keys []int) {
	for _, v := range keys {
		if !k.selected[v] {
			k.SelectKeys(keys)
			return
		}
	}
	for _, v := range keys {
		delete(k.selected, v)
	}
	k.selectionChanged()
}

func (k *KeyboardWidget) selectionChanged() {
	if k.onSelectionChanged != nil {
		k.onSelectionChanged()
	}
	k.Refresh()
}

func (k *KeyboardWidget) SetOnSelectionChanged(f func()) {
	k.onSelectionChanged = f
}

func (k *KeyboardWidget) keyAt(x, y int) int {
	ld := k.displayLayout()
	yy := 0
	for _, row := range ld.Rows {
		xx := 0
		for _, key := range row {
			w := int(key.Width * ld.UnitSize)
			h := int(ld.RowHeight)
			if x >= xx && x < xx+w && y >= yy && y < yy+h {
				return key.Value
			}
			xx += w + int(ld.Gap)
		}
		yy += int(ld.RowHeight) + int(ld.Gap)
	}
	return -1
}

func (k *KeyboardWidget) Tapped(ev *fyne.PointEvent) {
	if k.travel != nil {
		return
	}
	v := k.keyAt(int(ev.Position.X), int(ev.Position.Y))
	if v == -1 {
		return
	}
	k.ToggleKeys([]int{v})
}

func (k *KeyboardWidget) MouseIn(ev *desktop.MouseEvent) {
	k.MouseMoved(ev)
}

func (k *KeyboardWidget) MouseMoved(ev *desktop.MouseEvent) {
	if k.travel != nil {
		return
	}
	v := k.keyAt(int(ev.Position.X), int(ev.Position.Y))
	if v != k.hoveredKey {
		k.hoveredKey = v
		k.Refresh()
	}
}

func (k *KeyboardWidget) MouseOut() {
	if k.hoveredKey != -1 {
		k.hoveredKey = -1
		k.Refresh()
	}
}

func (k *KeyboardWidget) Dragged(ev *fyne.DragEvent) {
	if k.travel != nil {
		return
	}
	if !k.dragging {
		k.dragging = true
		k.dragAnchor = ev.Position
		k.dragStartSelected = make(map[int]bool)
		for v := range k.selected {
			k.dragStartSelected[v] = true
		}
	}

	x1 := int(k.dragAnchor.X)
	y1 := int(k.dragAnchor.Y)
	x2 := int(ev.Position.X)
	y2 := int(ev.Position.Y)
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}

	k.selected = make(map[int]bool)
	for v := range k.dragStartSelected {
		k.selected[v] = true
	}
	ld := k.displayLayout()
	yy := 0
	for _, row := range ld.Rows {
		xx := 0
		for _, key := range row {
			kw := int(key.Width * ld.UnitSize)
			kh := int(ld.RowHeight)
			if rectsOverlap(x1, y1, x2-x1, y2-y1, xx, yy, kw, kh) {
				if k.dragStartSelected[key.Value] {
					delete(k.selected, key.Value)
				} else {
					k.selected[key.Value] = true
				}
			}
			xx += kw + int(ld.Gap)
		}
		yy += int(ld.RowHeight) + int(ld.Gap)
	}

	k.Refresh()
}

func (k *KeyboardWidget) DragEnd() {
	k.dragging = false
	k.dragStartSelected = nil
	if k.onSelectionChanged != nil {
		k.onSelectionChanged()
	}
	k.Refresh()
}

func rectsOverlap(ax, ay, aw, ah, bx, by, bw, bh int) bool {
	return ax < bx+bw && ax+aw > bx && ay < by+bh && ay+ah > by
}

func (k *KeyboardWidget) SetRemapMode(mode string, remappedKeys map[int]bool, remapNames map[int]string) {
	k.remapMode = mode
	k.remappedKeys = remappedKeys
	k.remapNames = remapNames
	k.Refresh()
}

func (k *KeyboardWidget) CreateRenderer() fyne.WidgetRenderer {
	r := canvas.NewRaster(k.draw)
	k.raster = r
	return &keyboardRenderer{raster: r, widget: k}
}

func optimalSizeAndWrap(label string, kw, kh int, faces map[int]font.Face) (int, string) {
	lines := strings.Split(label, "\n")
	isMulti := len(lines) > 1

	for size := 24; size >= 12; size-- {
		face := faces[size]
		m := face.Metrics()
		lineH := m.Height.Ceil()
		totalH := lineH * len(lines)

		if totalH > kh {
			continue
		}

		maxAdv := 0
		for _, line := range lines {
			adv := font.MeasureString(face, line).Ceil()
			if adv > maxAdv {
				maxAdv = adv
			}
		}

		if maxAdv <= kw {
			return size, label
		}

		if !isMulti && strings.Contains(label, " ") && lineH*2 <= kh {
			parts := strings.SplitN(label, " ", 2)
			w1 := font.MeasureString(face, parts[0]).Ceil()
			w2 := font.MeasureString(face, parts[1]).Ceil()
			if w1 <= kw && w2 <= kw {
				return size, parts[0] + "\n" + parts[1]
			}
		}
	}

	if !strings.Contains(label, "\n") && strings.Contains(label, " ") {
		parts := strings.SplitN(label, " ", 2)
		return 12, parts[0] + "\n" + parts[1]
	}
	return 12, label
}

func (k *KeyboardWidget) draw(w, h int) image.Image {
	ld := k.displayLayout()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	kr := 5

	y := 0
	for _, row := range ld.Rows {
		x := 0
		for _, key := range row {
			kw := int(key.Width * ld.UnitSize)
			kh := int(ld.RowHeight)

			var keyCol color.Color
			var textCol color.Color
			sel := k.selected[key.Value]
			hov := k.hoveredKey == key.Value
			switch {
			case sel && hov:
				keyCol = color.RGBA{0xff, 0x85, 0x66, 0xff}
				textCol = color.RGBA{0xff, 0xff, 0xff, 0xff}
			case sel:
				keyCol = color.RGBA{0xff, 0x63, 0x4d, 0xff}
				textCol = color.RGBA{0xff, 0xff, 0xff, 0xff}
			case hov:
				keyCol = color.RGBA{0x40, 0x40, 0x40, 0xff}
				textCol = color.RGBA{0xff, 0xff, 0xff, 0xff}
			default:
				if k.remappedKeys != nil && !k.remappedKeys[key.Value] {
					keyCol = color.RGBA{0x1a, 0x1a, 0x1a, 0xff}
				} else if c, ok := k.customColors[key.Value]; ok {
					keyCol = c
				} else {
					keyCol = k.defaultKeyColor
				}
				textCol = color.RGBA{0xff, 0xff, 0xff, 0xff}
			}

			sample := k.travel[key.Value]
			travel := sample.Distance
			if sample.CalculatedDown {
				keyCol = color.RGBA{0x28, 0xb5, 0x42, 0xff}
			} else if travel != "" {
				keyCol = color.RGBA{0x00, 0x92, 0x89, 0xff}
			}
			drawRoundedRect(img, x, y, kw, kh, kr, keyCol, sel || hov)

			label := key.Name
			if k.remapMode != "" {
				if name, ok := k.remapNames[key.Value]; ok {
					label = name
				} else if k.remappedKeys != nil && !k.remappedKeys[key.Value] {
					label = "-"
				}
			}
			// Reserve the same space on idle keys so the settings never move.
			settingsH := kh
			if k.travel != nil {
				settingsH -= travelHeight
				if travel == "" {
					travel = k.idleTravel
				}
				liveColor := color.RGBA{0xff, 0xe7, 0x80, 0xff}
				drawCenteredText(img, travel, x, y+settingsH-2, kw, travelHeight, liveColor, k.fontFaces[16])
			}
			labelH := settingsH
			if key.Value >= 0 && key.Value < len(k.keyDetails) {
				details := k.keyDetails[key.Value]
				half := int(ld.UnitSize) / 2
				size := 14
				for size > 12 && font.MeasureString(k.fontFaces[size], details.Actuation).Ceil() > half-7 {
					size--
				}
				face := k.fontFaces[size]
				labelH -= 28
				if details.Down != "" {
					labelH -= 22
					// Keep the triangle centered even on wide keys like Space.
					mid := x + kw/2
					drawCenteredText(img, details.Down, mid-half, y+settingsH-24, half, 20, textCol, face)
					drawCenteredText(img, details.Up, mid, y+settingsH-24, half, 20, textCol, face)
				}
				drawCenteredText(img, details.Actuation, x, y+labelH, kw, 22, textCol, face)
			}
			optSize, displayLabel := optimalSizeAndWrap(label, kw, labelH, k.fontFaces)
			drawCenteredText(img, displayLabel, x, y, kw, labelH, textCol, k.fontFaces[optSize])

			x += kw + int(ld.Gap)
		}
		y += int(ld.RowHeight) + int(ld.Gap)
	}

	return img
}

func drawRoundedRect(img *image.RGBA, x, y, w, h, r int, col color.Color, outlined bool) {
	const stroke = 2
	fill := color.RGBAModel.Convert(col).(color.RGBA)
	edge := fill
	if outlined {
		darken := func(c uint8) uint8 { return uint8(max(int(c)-0x40, 0)) }
		edge = color.RGBA{darken(fill.R), darken(fill.G), darken(fill.B), fill.A}
	}

	bounds := image.Rect(x, y, x+w, y+h).Intersect(img.Bounds())
	r = min(r, w/2, h/2)
	// Inset the inner corner centers by the stroke, keeping both radii equal.
	coverage := func(dx, dy int) float64 {
		if dx < 0 || dy < 0 {
			return 0
		}
		if dx >= r || dy >= r {
			return 1
		}
		cx, cy := float64(r-dx)-0.5, float64(r-dy)-0.5
		return min(max(float64(r)+0.5-math.Sqrt(cx*cx+cy*cy), 0), 1)
	}
	for py := bounds.Min.Y; py < bounds.Max.Y; py++ {
		dy := min(py-y, y+h-1-py)
		for px := bounds.Min.X; px < bounds.Max.X; px++ {
			// Mirror all four corners into the top-left quadrant.
			dx := min(px-x, x+w-1-px)
			if dx >= r+stroke || dy >= r+stroke {
				c := fill
				if min(dx, dy) < stroke {
					c = edge
				}
				img.SetRGBA(px, py, c)
				continue
			}

			outer := coverage(dx, dy)
			if outer == 0 {
				continue
			}
			inner := outer
			if outlined {
				inner = coverage(dx-stroke, dy-stroke)
			}
			blend := func(base, rim uint8) uint8 {
				return uint8(float64(base)*inner + float64(rim)*(outer-inner) + 0.5)
			}
			img.SetRGBA(px, py, color.RGBA{
				blend(fill.R, edge.R), blend(fill.G, edge.G),
				blend(fill.B, edge.B), blend(fill.A, edge.A),
			})
		}
	}
}

func drawCenteredText(img *image.RGBA, text string, x, y, w, h int, col color.Color, face font.Face) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return
	}
	m := face.Metrics()
	lineH := m.Height.Ceil()
	totalH := lineH * len(lines)
	ty := y + (h-totalH)/2 + m.Ascent.Ceil()

	faceColor := color.RGBA{0xff, 0xff, 0xff, 0xff}
	if c, ok := col.(color.RGBA); ok {
		faceColor = c
	}

	outlineColor := image.NewUniform(color.RGBA{0, 0, 0, 0xff})
	stroke := 1
	offsets := [][2]int{}
	for dy := -stroke; dy <= stroke; dy++ {
		for dx := -stroke; dx <= stroke; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			offsets = append(offsets, [2]int{dx, dy})
		}
	}

	for _, line := range lines {
		adv := font.MeasureString(face, line).Ceil()
		tx := x + (w-adv)/2

		for _, off := range offsets {
			px := fixed.I(tx + off[0])
			py := fixed.I(ty + off[1])
			d := font.Drawer{
				Dst:  img,
				Src:  outlineColor,
				Face: face,
				Dot:  fixed.Point26_6{X: px, Y: py},
			}
			d.DrawString(line)
		}
		px := fixed.I(tx)
		py := fixed.I(ty)
		d := font.Drawer{
			Dst:  img,
			Src:  image.NewUniform(faceColor),
			Face: face,
			Dot:  fixed.Point26_6{X: px, Y: py},
		}
		d.DrawString(line)
		ty += lineH
	}
}

type keyboardRenderer struct {
	raster *canvas.Raster
	widget *KeyboardWidget
}

func (r *keyboardRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.raster}
}

func (r *keyboardRenderer) Layout(s fyne.Size) {
	r.raster.Resize(s)
}

func (r *keyboardRenderer) MinSize() fyne.Size {
	ld := r.widget.displayLayout()
	w := 0
	for _, row := range ld.Rows {
		rw := 0
		for _, k := range row {
			rw += int(k.Width*ld.UnitSize) + int(ld.Gap)
		}
		if rw > w {
			w = rw
		}
	}
	h := len(ld.Rows)*(int(ld.RowHeight)+int(ld.Gap)) - int(ld.Gap)
	return fyne.NewSize(float32(w), float32(h))
}

func (r *keyboardRenderer) Refresh() {
	r.raster.Refresh()
}

func (r *keyboardRenderer) ApplyTheme() {}
func (r *keyboardRenderer) BackgroundColor() color.Color {
	return color.Transparent
}
func (r *keyboardRenderer) Destroy() {}
