package gui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"dealwatcher/assets"
)

// showLicenses shows the GPL-3.0 text for Deal Watcher alongside the full list
// of third-party components and their licences, matching MultiDL's About page.
func (ui *AppUI) showLicenses() {
	gpl := widget.NewLabel(assets.GPLText)
	gpl.Wrapping = fyne.TextWrapWord
	gplScroll := container.NewVScroll(gpl)
	gplScroll.SetMinSize(fyne.NewSize(640, 340))

	third := widget.NewLabel(assets.ThirdPartyLicenses)
	third.Wrapping = fyne.TextWrapWord
	thirdScroll := container.NewVScroll(third)
	thirdScroll.SetMinSize(fyne.NewSize(640, 340))

	tabs := container.NewAppTabs(
		container.NewTabItem("Deal Watcher (GPL-3.0)", gplScroll),
		container.NewTabItem("Third-party", thirdScroll),
	)
	bg := rect(cCard, 16)
	bg.StrokeColor, bg.StrokeWidth = cLine, 1
	closeBtn := widget.NewButton("Close", nil)
	body := container.NewStack(bg, pad(container.NewVBox(
		heading(theme.DocumentIcon(), "Open-source licences", layout.NewSpacer()),
		pad(text("Deal Watcher — GNU General Public License v3.0. Copyright © 2026 Maron H. Chilomo. Third-party components retain their own licences.", cMuted, 13, false), 0, 6),
		tabs,
		pad(container.NewHBox(layout.NewSpacer(), closeBtn), 12, 0),
	), 22, 18))

	m := ui.showRoundedModal(body)
	closeBtn.OnTapped = func() { ui.closeRoundedModal(m) }
}
