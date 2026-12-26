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
	cBg, cBar, cCard   = rgb(0x0f111c), rgb(0x161928), rgb(0x191c2d)
	cBtn, cLine, cText = rgb(0x222639), rgb(0x2a2e44), rgb(0xf4f5fb)
	cMuted, cAccent    = rgb(0x969bba), rgb(0x3b2a9c)
	cViolet, cGreen    = rgb(0x8b6cf6), rgb(0x52d08a)
	cBlue, cAmber      = rgb(0x4d8df6), rgb(0xf6a94d)
)

type darkTheme struct{ fyne.Theme }

func (t darkTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameBackground:
		return cBg
	case theme.ColorNameForeground:
		return cText
	case theme.ColorNameButton, theme.ColorNameInputBackground, theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground:
		return cBtn
	case theme.ColorNamePrimary:
		return cViolet
	case theme.ColorNameSeparator, theme.ColorNameInputBorder:
		return cLine
	}
	return t.Theme.Color(n, theme.VariantDark)
}

func svg(name string, c color.NRGBA, body string) fyne.Resource {
	s := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g fill="#%02x%02x%02x">%s</g></svg>`, c.R, c.G, c.B, body)
	return fyne.NewStaticResource(name+".svg", []byte(s))
}

const (
	pTag   = `<path d="M3 3h8.5L21 12.5 12.5 21 3 11.500z"/><circle cx="7.500" cy="7.500" r="1.700" fill="#191c2d"/>`
	pBell  = `<path d="M12 2a6 6 0 0 0-6 6v6l-2 3v1h16v-1l-2-3V8a6 6 0 0 0-6-6zM9.500 19.500a2.500 2.500 0 0 0 5 0z"/>`
	pClock = `<path d="M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm0 2.500a7.500 7.500 0 1 1 0 15 7.500 7.500 0 0 1 0-15zM11 7h2v4.500l3 2-1 1.600-4-2.600z"/>`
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
	return container.NewStack(rect(cCard, 14), pad(o, 20, 16))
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
	fill   color.Color
	body   fyne.CanvasObject
	tapped func()
	off    bool
}

func newTile(res fyne.Resource, label string, fill color.Color, center bool, tapped func()) *tile {
	row := container.NewHBox(icon(res, 20), text(label, cText, 14, false))
	var body fyne.CanvasObject = row
	if center {
		body = container.NewCenter(row)
	}
	t := &tile{bg: rect(fill, 10), fill: fill, body: pad(body, 14, 12), tapped: tapped}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tile) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(t.bg, t.body))
}

func (t *tile) paint(c color.Color) {
	t.bg.FillColor = c
	t.bg.Refresh()
}

func (t *tile) setFill(c color.Color) { t.fill = c; t.paint(c) }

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
		t.paint(cLine)
	}
}
func (t *tile) MouseMoved(*desktop.MouseEvent) {}
func (t *tile) MouseOut()                      { t.setEnabled(!t.off) }
