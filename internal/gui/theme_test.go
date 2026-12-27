package gui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestAppThemeFontsAndSizes(t *testing.T) {
	base := theme.DefaultTheme()
	th := appTheme{Theme: base, dark: true, font: "Classic Serif", scale: 1.3}
	if got, want := th.Size(theme.SizeNameText), base.Size(theme.SizeNameText)*1.3; got != want {
		t.Fatalf("text size = %v, want %v", got, want)
	}
	if got := th.Size(theme.SizeNamePadding); got != base.Size(theme.SizeNamePadding) {
		t.Fatalf("padding should not scale: got %v, want %v", got, base.Size(theme.SizeNamePadding))
	}
	reg := th.Font(fyne.TextStyle{})
	bold := th.Font(fyne.TextStyle{Bold: true})
	if reg == nil || bold == nil || reg.Name() == bold.Name() {
		t.Fatalf("expected distinct regular/bold font resources, got %v and %v", reg, bold)
	}
	if len(reg.Content()) == 0 || len(bold.Content()) == 0 {
		t.Fatal("empty bundled font content")
	}
	def := appTheme{Theme: base, font: fontDefault, scale: 1}
	if def.Font(fyne.TextStyle{}).Name() == reg.Name() {
		t.Fatal("default font should differ from bundled serif")
	}
	for _, family := range fontFamilies {
		ft := appTheme{Theme: base, font: family, scale: 1}
		for _, style := range []fyne.TextStyle{{}, {Bold: true}, {Monospace: true}, {Symbol: true}} {
			if ft.Font(style) == nil {
				t.Fatalf("nil font for family %q style %+v", family, style)
			}
		}
	}
}

func TestRenderAllFontsAndSizes(t *testing.T) {
	a := test.NewApp()
	captures := map[string]uint64{}
	for _, family := range fontFamilies {
		for _, size := range fontSizes {
			ui := &AppUI{fyneApp: a, font: family, fontSize: size.Name}
			ui.applyTheme()
			w := test.NewWindow(text("Deal Watcher 123", cText, 24, true))
			w.Resize(fyne.NewSize(400, 100))
			img := w.Canvas().Capture()
			// Hash raw pixels so we can verify font/size changes produce different renderings.
			var sum uint64
			for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
				for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
					r, g, b, _ := img.At(x, y).RGBA()
					sum = sum*31 + uint64(r+g+b)
				}
			}
			captures[family+"/"+size.Name] = sum
			w.Close()
		}
	}
	if captures["Noto Sans/Normal"] == captures["Classic Serif/Normal"] {
		t.Fatal("font family change did not affect rendered text")
	}
	if captures["Noto Sans/Normal"] == captures["Noto Sans/Extra Large"] {
		t.Fatal("font size change did not affect rendered text")
	}
}
