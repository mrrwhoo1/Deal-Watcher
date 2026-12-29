package gui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"dealwatcher/assets"
)

func TestLicensesEmbeddedAndModal(t *testing.T) {
	if !strings.Contains(assets.GPLText, "GNU GENERAL PUBLIC LICENSE") || !strings.Contains(assets.GPLText, "Version 3") {
		t.Fatal("GPL-3.0 text missing from embedded asset")
	}
	if !strings.Contains(assets.ThirdPartyLicenses, "fyne.io/fyne/v2") ||
		!strings.Contains(assets.ThirdPartyLicenses, "github.com/chromedp/chromedp") ||
		!strings.Contains(assets.ThirdPartyLicenses, "SIL Open Font License 1.1") {
		t.Fatal("third-party licence list incomplete")
	}

	a := test.NewApp()
	w := test.NewWindow(text("Deal Watcher", cText, 14, false))
	ui := &AppUI{fyneApp: a, win: w}
	ui.applyTheme()
	ui.showLicenses()
	defer w.Close()

	if len(w.Canvas().Overlays().List()) != 1 {
		t.Fatal("expected licences modal overlay")
	}
	btn := findButton(ui.aboutPage(), "Open-source licences")
	if btn == nil {
		t.Fatal("About page missing Open-source licences button")
	}
}
