package gui

import (
	"fmt"
	"image/color"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"dealwatcher/assets"
)

func rgb(h uint32) color.NRGBA { return color.NRGBA{uint8(h >> 16), uint8(h >> 8), uint8(h), 255} }

var (
	cBg, cBar, cCard   color.NRGBA
	cBtn, cLine, cText color.NRGBA
	cMuted, cAccent    color.NRGBA
	cViolet, cGreen    color.NRGBA
	cBlue, cAmber      color.NRGBA
)

// Palettes follow MultiDL: background, panel, row and border lean to the accent color.
type palette struct{ bg, panel, row, border, text, muted, accent uint32 }

// fill is the deeper accent, so white button text stays readable in both modes.
type accentTheme struct {
	fill        uint32
	dark, light palette
}

var accentNames = []string{"Indigo", "Orange", "Green", "Red", "Teal", "Pink", "Cyan"}

var accents = map[string]accentTheme{
	"Indigo": {0x5560f0, palette{0x111421, 0x202438, 0x2b3050, 0x555b72, 0xffffff, 0xb8bdcf, 0x7c83ff}, palette{0xf4f5fa, 0xe6e9f5, 0xffffff, 0x9aa0b8, 0x1b1e2e, 0x5a6075, 0x5560f0}},
	"Orange": {0xb84e06, palette{0x1a1310, 0x2b201a, 0x3a2c23, 0x70594b, 0xffffff, 0xd2c1b6, 0xe5651a}, palette{0xfbf5f0, 0xf1e4da, 0xffffff, 0xb59a88, 0x2a1d14, 0x6b5546, 0xb84e06}},
	"Green":  {0x1c7c45, palette{0x0f1a13, 0x1b2b21, 0x253a2c, 0x4f6b58, 0xffffff, 0xb8cfbf, 0x2ea862}, palette{0xf3f8f4, 0xddebe1, 0xffffff, 0x93ad9b, 0x14231a, 0x4c6455, 0x1c7c45}},
	"Red":    {0xcc2f3f, palette{0x1a1011, 0x2d1a1c, 0x3c2427, 0x755559, 0xffffff, 0xd4bdc0, 0xea5565}, palette{0xfbf3f3, 0xf3dedf, 0xffffff, 0xb89396, 0x2a1618, 0x6b4d50, 0xcc2f3f}},
	"Teal":   {0x117a70, palette{0x0f1a1c, 0x1a2c2f, 0x243a3e, 0x4e6e73, 0xffffff, 0xb5cdd0, 0x1fa195}, palette{0xf2f8f8, 0xd9ebea, 0xffffff, 0x8fb0b3, 0x132527, 0x4a6568, 0x117a70}},
	"Pink":   {0xb01e6e, palette{0x1a1016, 0x2d1a26, 0x3c2433, 0x75556a, 0xffffff, 0xd4bdcb, 0xf062ab}, palette{0xfbf3f7, 0xf3dee9, 0xffffff, 0xb893a8, 0x2a1620, 0x6b4d5d, 0xb01e6e}},
	"Cyan":   {0x0e6e80, palette{0x0e181d, 0x172a33, 0x203945, 0x4a6b7a, 0xffffff, 0xb3ccd8, 0x22b8d6}, palette{0xf1f8fa, 0xd8ebf1, 0xffffff, 0x8aadba, 0x11242b, 0x48636d, 0x0e6e80}},
}

const colorOnAccent fyne.ThemeColorName = "onAccent"

var white = rgb(0xffffff)

func setPalette(dark bool, accent string) {
	a, ok := accents[accent]
	if !ok {
		a = accents["Indigo"]
	}
	p := a.light
	cGreen, cBlue, cAmber = rgb(0x11703f), rgb(0x1d5bbf), rgb(0x8a5200)
	if dark {
		p = a.dark
		cGreen, cBlue, cAmber = rgb(0x52d08a), rgb(0x6aa6ff), rgb(0xf6b04d)
	}
	cBg, cBar, cCard = rgb(p.bg), rgb(p.bg), rgb(p.panel)
	cBtn, cLine, cText = rgb(p.row), rgb(p.border), rgb(p.text)
	cMuted, cViolet, cAccent = rgb(p.muted), rgb(p.accent), rgb(a.fill)
}

// Font choices shown in Settings; "Noto Sans" uses Fyne's built-in font.
const fontDefault = "Noto Sans"

var fontFamilies = []string{fontDefault, "Modern Sans", "Compact", "Classic Serif", "Monospace"}

var fontFamilyKeys = map[string]string{
	"Modern Sans":   "sans",
	"Compact":       "compact",
	"Classic Serif": "serif",
	"Monospace":     "mono",
}

var fontSizes = []struct {
	Name  string
	Scale float32
}{
	{"Small", 0.85},
	{"Normal", 1.0},
	{"Large", 1.15},
	{"Extra Large", 1.3},
}

// fontScale is applied to custom canvas.Text sizes (widget text uses appTheme.Size).
var fontScale float32 = 1

var (
	fontCacheMu sync.RWMutex
	fontCache   = map[string]fyne.Resource{}
)

func fontResource(family string, bold bool) fyne.Resource {
	key, ok := fontFamilyKeys[family]
	if !ok {
		return nil
	}
	kind := "regular"
	if bold {
		kind = "bold"
	}
	name := key + "-" + kind + ".ttf"
	fontCacheMu.RLock()
	r, ok := fontCache[name]
	fontCacheMu.RUnlock()
	if ok {
		return r
	}
	b := assets.Font(key, bold)
	if len(b) == 0 {
		return nil
	}
	r = fyne.NewStaticResource(name, b)
	fontCacheMu.Lock()
	fontCache[name] = r
	fontCacheMu.Unlock()
	return r
}

func fontSizeScale(name string) float32 {
	for _, s := range fontSizes {
		if s.Name == name {
			return s.Scale
		}
	}
	return 1
}

type appTheme struct {
	fyne.Theme
	dark  bool
	font  string
	scale float32
}

func (t appTheme) Font(s fyne.TextStyle) fyne.Resource {
	if t.font != "" && t.font != fontDefault && !s.Symbol {
		if s.Monospace && t.font != "Monospace" {
			return t.Theme.Font(s)
		}
		if r := fontResource(t.font, s.Bold); r != nil {
			return r
		}
	}
	return t.Theme.Font(s)
}

func (t appTheme) Size(n fyne.ThemeSizeName) float32 {
	s := t.Theme.Size(n)
	switch n {
	case theme.SizeNameText, theme.SizeNameCaptionText, theme.SizeNameHeadingText, theme.SizeNameSubHeadingText:
		return s * t.scale
	}
	return s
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
		return cBtn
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
	t.TextSize = size * fontScale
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
	return newTileSized(res, label, fill, center, 20, 14, 14, 12, tapped)
}

func newTileSized(res fyne.Resource, label string, fill color.NRGBA, center bool, iconSize, textSize, padX, padY float32, tapped func()) *tile {
	img := canvas.NewImageFromResource(res)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(iconSize, iconSize))
	lbl := text(label, cText, textSize, false)
	row := container.NewHBox(container.NewCenter(img), lbl)
	var body fyne.CanvasObject = row
	if center {
		body = container.NewCenter(row)
	}
	t := &tile{bg: rect(fill, 10), img: img, label: lbl, res: res, fill: fill, body: pad(body, padX, padY), tapped: tapped}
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

// swatch is a color circle with its name, as in MultiDL's settings.
type swatch struct {
	widget.BaseWidget
	name     string
	selected bool
	tapped   func()
}

func newSwatch(name string, selected bool, tapped func()) *swatch {
	s := &swatch{name: name, selected: selected, tapped: tapped}
	s.ExtendBaseWidget(s)
	return s
}

func (s *swatch) Tapped(*fyne.PointEvent) { s.tapped() }

func (s *swatch) CreateRenderer() fyne.WidgetRenderer {
	dot := canvas.NewCircle(rgb(accents[s.name].fill))
	dot.StrokeColor, dot.StrokeWidth = cLine, 1
	mark, label := "", cMuted
	if s.selected {
		dot.StrokeColor, dot.StrokeWidth, mark, label = cText, 3, "✓", cText
	}
	tick := text(mark, white, 18, true)
	circle := container.NewGridWrap(fyne.NewSize(44, 44), container.NewStack(dot, container.NewCenter(tick)))
	return widget.NewSimpleRenderer(container.NewVBox(container.NewCenter(circle), container.NewCenter(text(s.name, label, 12, false))))
}
