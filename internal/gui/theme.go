package gui

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func rgb(h uint32) color.NRGBA { return color.NRGBA{uint8(h >> 16), uint8(h >> 8), uint8(h), 255} }

var (
	cBg, cBar, cCard   color.NRGBA
	cBtn, cLine, cText color.NRGBA
	cMuted, cAccent    color.NRGBA
	cViolet, cGreen    color.NRGBA
	cBlue, cAmber      color.NRGBA
)

// Each accent has a deep fill (white text sits on it) and a bright shade for dark mode.
var accentNames = []string{"Violet", "Red", "Green", "Orange", "Pink", "Cyan"}

var accents = map[string]struct{ fill, bright uint32 }{
	"Violet": {0x5b3fd6, 0xa48bff}, "Red": {0xb91c1c, 0xff8a8a}, "Green": {0x146c3c, 0x5fd99a},
	"Orange": {0xa84300, 0xffa45c}, "Pink": {0xb01e6e, 0xff85c2}, "Cyan": {0x0e6e80, 0x4dd8ec},
}

const colorOnAccent fyne.ThemeColorName = "onAccent"

var white = rgb(0xffffff)

func setPalette(dark bool, accent string) {
	a, ok := accents[accent]
	if !ok {
		a = accents["Violet"]
	}
	cAccent = rgb(a.fill)
	if dark {
		cBg, cBar, cCard = rgb(0x0f111c), rgb(0x161928), rgb(0x191c2d)
		cBtn, cLine, cText = rgb(0x262a3f), rgb(0x323750), rgb(0xf4f5fb)
		cMuted, cViolet = rgb(0xa6abc8), rgb(a.bright)
		cGreen, cBlue, cAmber = rgb(0x52d08a), rgb(0x6aa6ff), rgb(0xf6b04d)
		return
	}
	cBg, cBar, cCard = rgb(0xf2f4f9), rgb(0xe9ecf4), white
	cBtn, cLine, cText = rgb(0xe6eaf4), rgb(0xc9d0e2), rgb(0x141828)
	cMuted, cViolet = rgb(0x4a5169), cAccent
	cGreen, cBlue, cAmber = rgb(0x11703f), rgb(0x1d5bbf), rgb(0x8a5200)
}

type appTheme struct {
	fyne.Theme
	dark bool
}

func (t appTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameBackground:
		return cBg
	case theme.ColorNameForeground:
		return cText
	case theme.ColorNamePlaceHolder:
		return cMuted
	case theme.ColorNameButton, theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground:
		return cBtn
	case theme.ColorNameInputBackground:
		return cCard
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return cViolet
	case theme.ColorNameForegroundOnPrimary:
		if t.dark {
			return cBg
		}
		return white
	case colorOnAccent:
		return white
	case theme.ColorNameSelection, theme.ColorNameFocus:
		c := cViolet
		c.A = 70
		return c
	case theme.ColorNameSeparator, theme.ColorNameInputBorder:
		return cLine
	}
	v := theme.VariantLight
	if t.dark {
		v = theme.VariantDark
	}
	return t.Theme.Color(n, v)
}

func svg(name string, c color.NRGBA, body string) fyne.Resource {
	s := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g fill="#%02x%02x%02x">%s</g></svg>`, c.R, c.G, c.B, body)
	return fyne.NewStaticResource(name+".svg", []byte(s))
}

const (
	pTag   = `<path d="M3 3h8.5L21 12.5 12.5 21 3 11.5zM7.5 5.8a1.7 1.7 0 1 0 0 3.4 1.7 1.7 0 1 0 0-3.4z"/>`
	pBell  = `<path d="M12 2a6 6 0 0 0-6 6v6l-2 3v1h16v-1l-2-3V8a6 6 0 0 0-6-6zM9.500 19.500a2.500 2.500 0 0 0 5 0z"/>`
	pClock = `<path d="M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm0 2.500a7.500 7.500 0 1 1 0 15 7.500 7.500 0 0 1 0-15zM11 7h2v4.500l3 2-1 1.600-4-2.600z"/>`
	pLink  = `<path d="M14 3h7v7h-2V6.4l-9.3 9.3-1.4-1.4L17.6 5H14z"/><path d="M5 5h5v2H7v10h10v-3h2v5H5z"/>`
)

func text(s string, c color.Color, size float32, bold bool) *canvas.Text {
	t := canvas.NewText(s, c)
	t.TextSize = size
	t.TextStyle.Bold = bold
	return t
}

func setText(t *canvas.Text, s string, c color.Color) {
	t.Text, t.Color = s, c
	t.Refresh()
}

func rect(c color.Color, radius float32) *canvas.Rectangle {
	r := canvas.NewRectangle(c)
	r.CornerRadius = radius
	return r
}

func pad(o fyne.CanvasObject, x, y float32) fyne.CanvasObject {
	return container.New(layout.NewCustomPaddedLayout(y, y, x, x), o)
}

func card(o fyne.CanvasObject) fyne.CanvasObject {
	bg := rect(cCard, 14)
	bg.StrokeColor, bg.StrokeWidth = cLine, 1
	return container.NewStack(bg, pad(o, 20, 16))
}

func icon(r fyne.Resource, size float32) fyne.CanvasObject {
	i := canvas.NewImageFromResource(r)
	i.FillMode = canvas.ImageFillContain
	i.SetMinSize(fyne.NewSize(size, size))
	return container.NewCenter(i)
}

// tile is a rounded, clickable button (action buttons and sidebar items).
type tile struct {
	widget.BaseWidget
	bg     *canvas.Rectangle
	img    *canvas.Image
	label  *canvas.Text
	res    fyne.Resource
	fill   color.NRGBA
	body   fyne.CanvasObject
	tapped func()
	off    bool
}

func newTile(res fyne.Resource, label string, fill color.NRGBA, center bool, tapped func()) *tile {
	img := canvas.NewImageFromResource(res)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(20, 20))
	lbl := text(label, cText, 14, false)
	row := container.NewHBox(container.NewCenter(img), lbl)
	var body fyne.CanvasObject = row
	if center {
		body = container.NewCenter(row)
	}
	t := &tile{bg: rect(fill, 10), img: img, label: lbl, res: res, fill: fill, body: pad(body, 14, 12), tapped: tapped}
	t.ExtendBaseWidget(t)
	t.paint(fill)
	return t
}

func (t *tile) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(t.bg, t.body))
}

// paint sets the background and picks text and icon colors that stay readable on it.
func (t *tile) paint(c color.NRGBA) {
	fg, name := cText, theme.ColorNameForeground
	switch {
	case t.off:
		fg, name = cMuted, theme.ColorNamePlaceHolder
	case t.fill == cAccent:
		fg, name = white, colorOnAccent
	}
	t.bg.FillColor = c
	t.bg.Refresh()
	setText(t.label, t.label.Text, fg)
	t.img.Resource = theme.NewColoredResource(t.res, name)
	t.img.Refresh()
}

func (t *tile) setFill(c color.NRGBA) { t.fill = c; t.paint(c) }

func (t *tile) setEnabled(on bool) {
	t.off = !on
	if on {
		t.paint(t.fill)
	} else {
		t.paint(cBar)
	}
}

func (t *tile) Tapped(*fyne.PointEvent) {
	if !t.off {
		t.tapped()
	}
}

func (t *tile) MouseIn(*desktop.MouseEvent) {
	if !t.off {
		c := cLine
		if t.fill == cAccent { // darken, so white text stays readable
			c = color.NRGBA{cAccent.R / 5 * 4, cAccent.G / 5 * 4, cAccent.B / 5 * 4, 255}
		}
		t.paint(c)
	}
}
func (t *tile) MouseMoved(*desktop.MouseEvent) {}
func (t *tile) MouseOut()                      { t.setEnabled(!t.off) }
