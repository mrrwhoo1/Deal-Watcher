package gui

import (
	"context"
	"fmt"
	"image/color"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"dealwatcher/assets"
	internalapp "dealwatcher/internal/app"
	"dealwatcher/internal/config"
	"dealwatcher/internal/filter"
	"dealwatcher/internal/notify"
	"dealwatcher/internal/store"
	"dealwatcher/internal/update"
	"dealwatcher/internal/watcher"
)

const appVersion = update.CurrentVersion

func do(fn func()) {
	// Fyne v2.6+ provides fyne.Do. Use it.
	fyne.Do(fn)
}

type event struct {
	title, detail, link string
	at                  time.Time
	dot                 color.NRGBA
}

type AppUI struct {
	fyneApp  fyne.App
	win      fyne.Window
	cfg      *config.Config
	cfgPath  string
	store    *store.Store
	runner   *watcher.Runner
	dark     bool
	mode     string
	accent   string
	font     string
	fontSize string

	deals                         []store.DealRow
	events                        []event
	alerts, found                 int
	lastScan, nextScan, scanStart time.Time
	scanning, loggingIn, halting  bool
	statusDetail                  string
	current                       int
	dealFilter                    string
	dealCount                     *canvas.Text

	total, newAlerts, last, state, stateSub, next, header *canvas.Text
	stateIcon                                             *widget.Icon
	activity                                              *fyne.Container
	empty                                                 fyne.CanvasObject
	dealList                                              *widget.List
	logBox                                                *widget.Entry
	login                                                 *fyne.Container
	online                                                *canvas.Text
	startBtn, stopBtn, scanBtn                            *tile
	pages                                                 []fyne.CanvasObject
	nav                                                   []*tile
	browserNotice                                         *roundedModal
}

func Run(cfg *config.Config, cfgPath string, st *store.Store) {
	a := app.NewWithID("com.mrrwhoo.dealwatcher")
	a.SetIcon(fyne.NewStaticResource("icon.png", assets.IconPNG))
	w := a.NewWindow("Deal Watcher")
	w.Resize(fyne.NewSize(1180, 790))

	ui := &AppUI{
		fyneApp: a, win: w, cfg: cfg, cfgPath: cfgPath, store: st,
		mode:       a.Preferences().StringWithFallback("theme_mode", savedMode(a)),
		accent:     a.Preferences().StringWithFallback("accent", "Indigo"),
		font:       a.Preferences().StringWithFallback("font_family", fontDefault),
		fontSize:   a.Preferences().StringWithFallback("font_size", "Normal"),
		dealFilter: dealFilterAll,
	}
	ui.applyTheme()
	ui.online = text("● Checking...", cMuted, 13, false)
	ui.runner = watcher.New(cfg, st, ui.callbacks())
	ui.build()
	a.Settings().AddListener(func(fyne.Settings) { // follow the system theme live
		if ui.mode == "System" && ui.dark != (a.Settings().ThemeVariant() == theme.VariantDark) {
			ui.applyTheme()
			ui.build()
		}
	})
	ui.appendLog("Ready. Config: " + cfgPath)

	w.SetCloseIntercept(func() {
		if !ui.runner.Running() {
			w.Close()
			return
		}
		dialog.ShowConfirm("Quit", "Watcher is running. Stop it and quit?", func(ok bool) {
			if ok {
				if !ui.halting {
					ui.runner.Stop()
				}
				w.Close()
			}
		}, w)
	})

	go func() { // connectivity indicator
		for {
			conn, err := net.DialTimeout("tcp", "www.facebook.com:443", 5*time.Second)
			if err == nil {
				conn.Close()
			}
			do(func() {
				if err == nil {
					setText(ui.online, "● Online", cGreen)
				} else {
					setText(ui.online, "● Offline", cAmber)
				}
			})
			time.Sleep(30 * time.Second)
		}
	}()

	go func() { // relative times and connectivity
		for range time.Tick(15 * time.Second) {
			do(ui.sync)
		}
	}()
	go ui.checkUpdate(false) // cached check on startup, like MultiDL
	w.ShowAndRun()
}

// savedMode carries over the old dark mode checkbox.
func savedMode(a fyne.App) string {
	if a.Preferences().BoolWithFallback("dark_mode", true) != a.Preferences().BoolWithFallback("dark_mode", false) {
		return "System" // never set
	}
	if a.Preferences().Bool("dark_mode") {
		return "Dark"
	}
	return "Light"
}

func (ui *AppUI) applyTheme() {
	ui.dark = ui.mode == "Dark" || (ui.mode == "System" && ui.fyneApp.Settings().ThemeVariant() == theme.VariantDark)
	setPalette(ui.dark, ui.accent)
	fontScale = fontSizeScale(ui.fontSize)
	ui.fyneApp.Preferences().SetString("accent", ui.accent)
	ui.fyneApp.Preferences().SetString("font_family", ui.font)
	ui.fyneApp.Preferences().SetString("font_size", ui.fontSize)
	ui.fyneApp.Settings().SetTheme(appTheme{Theme: theme.DefaultTheme(), dark: ui.dark, font: ui.font, scale: fontScale})
	ui.fyneApp.Preferences().SetString("theme_mode", ui.mode)
	if ui.online != nil {
		col := cAmber
		if strings.Contains(ui.online.Text, "Online") {
			col = cGreen
		} else if strings.Contains(ui.online.Text, "Checking") {
			col = cMuted
		}
		setText(ui.online, ui.online.Text, col)
	}
}

func (ui *AppUI) callbacks() watcher.Callbacks {
	return watcher.Callbacks{
		OnLog:    func(s string) { do(func() { ui.appendLog(s) }) },
		OnStatus: func(s string) { do(func() { ui.onStatus(s) }) },
		OnDeal:   func(d filter.Listing) { do(func() { ui.onDeal(d) }) },
		OnError: func(s string) {
			do(func() {
				ui.appendLog("ERROR: " + s)
				ui.addEvent("Scan Failed", s, cAmber, "")
			})
		},
		OnBrowserMissing: ui.showBrowserDownloadNotice,
	}
}

// showBrowserDownloadNotice tells the user why a download is starting before
// browser.DetectOrEnsure pulls the one-time portable Chromium.
func (ui *AppUI) showBrowserDownloadNotice() {
	do(func() {
		if ui.browserNotice != nil {
			return
		}
		msg := widget.NewLabel("No supported browser (Chrome, Chromium, Edge, or Brave) was found on this computer.\n\nDeal Watcher is now downloading a portable Chromium automatically. This only happens once and may take a few minutes.")
		msg.Wrapping = fyne.TextWrapWord
		ok := widget.NewButton("Got it", nil)
		ok.Importance = widget.HighImportance
		bg := rect(cCard, 16)
		bg.StrokeColor, bg.StrokeWidth = cLine, 1
		body := container.NewStack(bg, pad(container.NewVBox(
			heading(theme.DownloadIcon(), "Browser not found", layout.NewSpacer()),
			pad(msg, 0, 8),
			pad(container.NewHBox(layout.NewSpacer(), ok), 12, 0),
		), 22, 18))
		m := ui.showRoundedModal(body)
		ui.browserNotice = m
		ok.OnTapped = func() {
			ui.closeRoundedModal(m)
			ui.browserNotice = nil
		}
		if ui.logBox != nil {
			ui.appendLog("No supported browser found; downloading Chromium (one-time)...")
		}
	})
}

func (ui *AppUI) onStatus(s string) {
	switch {
	case s == "Running — please be patient." || strings.HasPrefix(s, "Checking"):
		ui.scanning, ui.found, ui.nextScan, ui.scanStart = true, 0, time.Time{}, time.Now()
		ui.statusDetail = "Checking for new deals. This may take a moment."
	case strings.HasPrefix(s, "Looking for new listings"):
		ui.scanning = true
		ui.statusDetail = s + " Please be patient."
	case strings.HasPrefix(s, "Reading listing details"):
		ui.scanning = true
		ui.statusDetail = "Reading listing details — this can take a moment."
	case strings.HasPrefix(s, "Sending alerts"):
		ui.scanning = true
		ui.statusDetail = "Found new deals — sending alerts..."
	case strings.HasPrefix(s, "All caught up. Next check in "), strings.HasPrefix(s, "Had trouble checking"):
		ui.statusDetail = s
		rest := s
		for _, prefix := range []string{"All caught up. Next check in ", "Had trouble checking — will try again. Next check in "} {
			if strings.HasPrefix(s, prefix) {
				rest = strings.TrimPrefix(s, prefix)
				break
			}
		}
		if d, err := time.ParseDuration(rest); err == nil {
			ui.nextScan = time.Now().Add(d)
		}
		ui.scanDone()
	case strings.HasPrefix(s, "Next check in "):
		ui.statusDetail = "All caught up. " + s
		if d, err := time.ParseDuration(strings.TrimPrefix(s, "Next check in ")); err == nil {
			ui.nextScan = time.Now().Add(d)
		}
		ui.scanDone()
	case s == "Stopped":
		ui.scanning, ui.halting, ui.nextScan = false, false, time.Time{}
		ui.statusDetail = "Press Start Watching to begin."
	}
	ui.sync()
}

func (ui *AppUI) scanDone() {
	ui.scanning, ui.lastScan = false, time.Now()
	ui.addEvent("Scan Completed", fmt.Sprintf("Found %d new deals.", ui.found), cGreen, "")
}

func (ui *AppUI) onDeal(d filter.Listing) {
	ui.found++
	ui.alerts++
	ui.addEvent("Deal Alert", d.Title+" – "+d.PriceText, cBlue, d.URL)
	ui.refreshDeals()
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case t.IsZero():
		return "—"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh ago", int(d.Hours()))
}

func (ui *AppUI) addEvent(title, detail string, dot color.NRGBA, link string) {
	ui.events = append([]event{{title, detail, link, time.Now(), dot}}, ui.events...)
	if len(ui.events) > 3 {
		ui.events = ui.events[:3]
	}
	ui.sync()
}

func (ui *AppUI) loginMarker() string { return filepath.Join(config.DataDir(), ".fb_logged_in") }

// sync redraws everything that depends on watcher state.
func (ui *AppUI) sync() {
	running := ui.runner.Running()
	sub := ui.statusDetail
	if sub == "" {
		sub = "Press Start Watching to begin."
	}
	title, col, ic := "Stopped", cMuted, theme.MediaStopIcon()
	switch {
	case ui.halting:
		title, col, ic = "Stopping", cAmber, theme.MediaStopIcon()
		if ui.statusDetail == "" {
			sub = "Finishing the current scan..."
		}
	case ui.scanning:
		title, col, ic = "Working", cBlue, theme.SearchIcon()
		if ui.statusDetail == "" {
			sub = "Checking for new deals. Please be patient."
		}
	case running:
		title, col, ic = "Running", cGreen, theme.ConfirmIcon()
		if ui.statusDetail == "" {
			sub = "Monitoring for new deals."
		}
	}
	setText(ui.state, title, col)
	setText(ui.stateSub, sub, cMuted)
	ui.stateIcon.SetResource(ic)
	setText(ui.newAlerts, strconv.Itoa(ui.alerts), cText)
	setText(ui.last, ago(ui.lastScan), cText)
	next := "—"
	if running && ui.scanning {
		next = "working now"
	} else if running && !ui.nextScan.IsZero() {
		next = fmt.Sprintf("in ~%d min", int(time.Until(ui.nextScan).Minutes())+1)
	}
	setText(ui.next, next, cText)
	head := "Not monitoring Facebook Marketplace"
	if running {
		head = "Monitoring Facebook Marketplace (" + ui.city() + ")"
	}
	setText(ui.header, head, cText)
	ui.startBtn.setEnabled(!running && !ui.scanning && !ui.loggingIn)
	ui.stopBtn.setEnabled(running && !ui.halting)
	ui.scanBtn.setEnabled(!running && !ui.scanning && !ui.loggingIn)

	ui.login.RemoveAll()
	if _, err := os.Stat(ui.loginMarker()); err == nil {
		ui.login.Add(text("Logged In", cGreen, 13, true))
	} else {
		b := widget.NewButton("Log in", ui.facebookLogin)
		if running || ui.scanning || ui.loggingIn {
			b.Disable()
		}
		ui.login.Add(b)
	}

	ui.activity.RemoveAll()
	for _, e := range ui.events {
		var d fyne.CanvasObject
		if u, err := url.Parse(e.link); err == nil && e.link != "" {
			hl := widget.NewHyperlink(e.detail, u)
			hl.Truncation = fyne.TextTruncateEllipsis
			hl.OnTapped = func() { _ = ui.fyneApp.OpenURL(u) }
			d = hl
		} else {
			lbl := widget.NewLabel(e.detail)
			lbl.Truncation = fyne.TextTruncateEllipsis
			d = lbl
		}
		row := container.NewBorder(nil, nil, container.NewCenter(container.NewGridWrap(fyne.NewSize(10, 10), canvas.NewCircle(e.dot))), text(ago(e.at), cMuted, 12, false),
			container.NewVBox(pad(text(e.title, cText, 14, true), 8, 0), d))
		ui.activity.Add(pad(container.NewStack(rect(cBtn, 10), pad(row, 12, 4)), 0, 2))
	}
	if ui.dealList != nil {
		ui.dealList.Refresh() // keep "Posted: X ago" current as time passes
	}
	if len(ui.events) == 0 {
		ui.activity.Add(text("No activity yet.", cMuted, 13, false))
	}
}

func stat(res fyne.Resource, c color.NRGBA, value *canvas.Text, label string) fyne.CanvasObject {
	return card(container.NewHBox(badge(res, c, 28, 12), pad(container.NewVBox(value, text(label, cMuted, 14, false)), 16, 0)))
}

func heading(res fyne.Resource, s string, right fyne.CanvasObject) fyne.CanvasObject {
	return container.NewHBox(badge(res, cViolet, 18, 7), text(s, cText, 18, true), layout.NewSpacer(), right)
}

func (ui *AppUI) dashboard() fyne.CanvasObject {
	ui.total, ui.newAlerts, ui.last = text("0", cText, 30, true), text("0", cText, 30, true), text("—", cText, 30, true)
	ui.state, ui.stateSub = text("", cGreen, 28, true), text("", cMuted, 14, false)
	ui.next, ui.header = text("—", cText, 14, false), text("", cText, 13, false)
	ui.stateIcon = widget.NewIcon(theme.MediaStopIcon())
	ui.activity, ui.login = container.NewVBox(), container.NewHBox()

	restart := newTileSized(theme.ViewRefreshIcon(), "Restart", cBtn, true, 16, 13, 10, 7, ui.restart)
	restart.bg.CornerRadius = 14

	logoImg := canvas.NewImageFromResource(fyne.NewStaticResource("icon.png", assets.IconPNG))
	logoImg.FillMode = canvas.ImageFillContain
	logoImg.SetMinSize(fyne.NewSize(64, 64))
	// Border layout stretches left children vertically; center keeps the badge square so the icon fills it completely.
	logo := container.NewCenter(container.NewStack(rect(cCard, 14), logoImg))
	head := container.NewBorder(nil, nil, logo, container.NewVBox(container.NewHBox(layout.NewSpacer(), restart),
		container.NewStack(rect(cCard, 16), pad(ui.header, 18, 8))),
		pad(container.NewVBox(text("Deal Watcher", cText, 30, true), text("Find the best deals. Never miss a great offer.", cMuted, 15, false)), 18, 0))

	stats := container.New(gapRow(18),
		stat(svg("t", cViolet, pTag), cViolet, ui.total, "Total Deals"),
		stat(svg("b", cGreen, pBell), cGreen, ui.newAlerts, "New Alerts"),
		stat(svg("c", cBlue, pClock), cBlue, ui.last, "Last Scan"))

	status := card(container.NewVBox(
		heading(theme.ComputerIcon(), "Watcher Status", layout.NewSpacer()),
		layout.NewSpacer(),
		container.NewHBox(container.NewStack(rect(cBtn, 36), container.NewCenter(container.NewGridWrap(fyne.NewSize(72, 72), container.NewCenter(container.NewGridWrap(fyne.NewSize(44, 44), ui.stateIcon))))), pad(container.NewVBox(ui.state, ui.stateSub), 16, 0)),
		layout.NewSpacer(), widget.NewSeparator(),
		container.NewHBox(icon(theme.ViewRefreshIcon(), 20), text("Next Scan", cMuted, 14, false), layout.NewSpacer(), ui.next),
		widget.NewSeparator(),
		container.NewHBox(icon(theme.AccountIcon(), 20), text("Facebook Login", cMuted, 14, false), layout.NewSpacer(), ui.login)))

	all := widget.NewButtonWithIcon("View All", theme.NavigateNextIcon(), func() { ui.show(2) })
	all.Importance = widget.LowImportance
	recent := card(container.NewBorder(heading(theme.ListIcon(), "Recent Activity", all), nil, nil, nil, ui.activity))

	ui.startBtn = newTile(theme.MediaPlayIcon(), "Start Watching", cAccent, true, ui.startWatcher)
	ui.stopBtn = newTile(theme.MediaStopIcon(), "Stop Watching", cBtn, true, ui.stopWatcher)
	ui.scanBtn = newTile(theme.SearchIcon(), "Scan Now", cBtn, true, ui.checkNow)
	test := newTile(svg("tb", cText, pBell), "Test Alert", cBtn, true, ui.testAlert)
	actions := card(container.NewBorder(nil, nil, container.NewHBox(icon(svg("bolt", cAmber, `<path d="M13 2 4 14h6l-1 8 9-12h-6z"/>`), 24), text("Quick Actions", cText, 18, true), text("    ", cText, 14, false)), nil,
		container.NewGridWithColumns(4, ui.startBtn, ui.stopBtn, ui.scanBtn, test)))

	return container.NewBorder(container.NewVBox(head, pad(stats, 0, 14)), pad(actions, 0, 14), nil, nil, container.New(gapRow(18), status, recent))
}

func (ui *AppUI) openListing(raw string) {
	if u, err := url.Parse(raw); err == nil && raw != "" {
		_ = ui.fyneApp.OpenURL(u)
	}
}

const (
	dealFilterRecent = "Recent (7 min)"
	dealFilterToday  = "Today"
	dealFilter3Days  = "3 days"
	dealFilterWeek   = "Week"
	dealFilterAll    = "All"
)

var dealFilters = []string{dealFilterRecent, dealFilterToday, dealFilter3Days, dealFilterWeek, dealFilterAll}

func currentAgeDays(r store.DealRow, now time.Time) (*float64, bool) {
	base, ok := 0.0, false
	if r.AgeDays != nil {
		base, ok = *r.AgeDays, true
	} else if d := filter.ParseAgeDays(r.AgeText); d != nil {
		base, ok = *d, true
	}
	if !ok {
		return nil, false
	}
	if t, err := time.Parse(time.RFC3339, r.FirstSeen); err == nil && now.After(t) {
		base += now.Sub(t).Hours() / 24
	}
	return &base, true
}

func formatPostedAge(days float64) string {
	if days < 0 {
		days = 0
	}
	mins := int(days*24*60 + 0.5)
	switch {
	case mins < 1:
		return "just now"
	case mins < 60:
		if mins == 1 {
			return "1 minute ago"
		}
		return fmt.Sprintf("%d minutes ago", mins)
	case mins < 24*60:
		h := mins / 60
		if h == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", h)
	case mins < 7*24*60:
		d := mins / (24 * 60)
		if d == 1 {
			return "1 day ago"
		}
		return fmt.Sprintf("%d days ago", d)
	case mins < 30*24*60:
		w := mins / (7 * 24 * 60)
		if w == 1 {
			return "1 week ago"
		}
		return fmt.Sprintf("%d weeks ago", w)
	default:
		mo := mins / (30 * 24 * 60)
		if mo == 1 {
			return "1 month ago"
		}
		return fmt.Sprintf("%d months ago", mo)
	}
}

func displayPostedAge(r store.DealRow, now time.Time) string {
	if d, ok := currentAgeDays(r, now); ok {
		return formatPostedAge(*d)
	}
	if strings.TrimSpace(r.AgeText) != "" {
		return r.AgeText
	}
	return "unknown"
}

func (ui *AppUI) matchesDealFilter(r store.DealRow) bool {
	now := time.Now()
	switch ui.dealFilter {
	case dealFilterRecent:
		t, err := time.Parse(time.RFC3339, r.FirstSeen)
		if err != nil {
			return false
		}
		cutoff := ui.scanStart
		if cutoff.IsZero() {
			interval := ui.cfg.Watcher.IntervalMinutes
			if interval <= 0 {
				interval = 7
			}
			cutoff = now.Add(-time.Duration(interval) * time.Minute)
		}
		return !t.Before(cutoff.Add(-2 * time.Second))
	case dealFilterAll, "":
		return true
	default:
		daysPtr, ok := currentAgeDays(r, now)
		if ui.dealFilter == dealFilterToday {
			if ok {
				return *daysPtr < 1.0
			}
			t, err := time.Parse(time.RFC3339, r.FirstSeen)
			if err != nil {
				return false
			}
			y1, m1, d1 := now.Date()
			y2, m2, d2 := t.Local().Date()
			return y1 == y2 && m1 == m2 && d1 == d2
		}
		days := 0.0
		if ok {
			days = *daysPtr
		} else if t, err := time.Parse(time.RFC3339, r.FirstSeen); err == nil {
			days = now.Sub(t).Hours() / 24
		}
		max := 3.0
		switch ui.dealFilter {
		case dealFilterWeek:
			max = 7
		}
		return days <= max+1.0/1440 // 1-minute slack for second-precision timestamps
	}
}

func (ui *AppUI) dealsPage() fyne.CanvasObject {
	ui.dealList = widget.NewList(
		func() int { return len(ui.deals) },
		func() fyne.CanvasObject {
			t := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			t.Truncation = fyne.TextTruncateEllipsis
			meta, posted, desc := widget.NewLabel(""), widget.NewLabel(""), widget.NewLabel("")
			meta.Truncation, posted.Truncation, desc.Truncation = fyne.TextTruncateEllipsis, fyne.TextTruncateEllipsis, fyne.TextTruncateEllipsis
			meta.Importance = widget.HighImportance // price line follows the color theme
			meta.TextStyle.Bold = true
			desc.Importance = widget.LowImportance
			msg := widget.NewButtonWithIcon("Message", theme.MailSendIcon(), nil)
			return container.NewBorder(nil, nil, nil, pad(container.NewCenter(msg), 20, 0), container.NewVBox(t, meta, posted, desc))
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			d, row := ui.deals[id], o.(*fyne.Container)
			info := row.Objects[0].(*fyne.Container)
			title := d.Title
			if d.IsHot {
				title = "HOT  " + title
			}
			info.Objects[0].(*widget.Label).SetText(title)
			info.Objects[1].(*widget.Label).SetText(strings.Join([]string{d.PriceText, d.Location}, "  |  "))
			info.Objects[2].(*widget.Label).SetText("Posted: " + displayPostedAge(d, time.Now()) + "   •   Seen: " + shortTime(d.FirstSeen))
			info.Objects[3].(*widget.Label).SetText(strings.Join(strings.Fields(d.Description), " "))
			buttons := row.Objects[1].(*fyne.Container).Objects[0].(*fyne.Container)
			buttons.Objects[0].(*widget.Button).OnTapped = func() {
				if id < len(ui.deals) {
					ui.openListing(ui.deals[id].URL)
				}
			}
		})
	ui.dealList.OnSelected = func(id widget.ListItemID) {
		if id < len(ui.deals) {
			ui.openListing(ui.deals[id].URL)
		}
		ui.dealList.Unselect(id)
	}
	ui.empty = container.NewCenter(container.NewVBox(icon(theme.SearchIcon(), 56),
		container.NewCenter(text("No deals in this view", cText, 20, true)),
		container.NewCenter(text("Try another filter, or press Scan Now on the Dashboard.", cMuted, 14, false))))
	ui.dealCount = text("", cMuted, 12, false)
	filterBtns := map[string]*widget.Button{}
	bar := container.NewHBox()
	for _, name := range dealFilters {
		f := name
		btn := widget.NewButton(f, func() {
			ui.dealFilter = f
			for k, b := range filterBtns {
				if k == f {
					b.Importance = widget.HighImportance
				} else {
					b.Importance = widget.MediumImportance
				}
				b.Refresh()
			}
			ui.refreshDeals()
		})
		filterBtns[f] = btn
		bar.Add(btn)
	}
	if ui.dealFilter == "" {
		ui.dealFilter = dealFilterAll
	}
	for k, b := range filterBtns {
		if k == ui.dealFilter {
			b.Importance = widget.HighImportance
		} else {
			b.Importance = widget.MediumImportance
		}
	}
	bar.Add(ui.dealCount)
	ui.showEmpty()
	return container.NewBorder(
		container.NewVBox(text("Deals", cText, 26, true),
			text("Click a deal or Message to open it on Facebook.", cMuted, 14, false), bar),
		nil, nil, nil, card(container.NewStack(ui.dealList, ui.empty)))
}

func page(title, sub string, body fyne.CanvasObject) fyne.CanvasObject {
	return container.NewBorder(container.NewVBox(text(title, cText, 26, true), text(sub, cMuted, 14, false)), nil, nil, nil, card(body))
}

func floatPtr(v float64) *float64 { return &v }

var ageOptions = []struct {
	label string
	days  *float64
}{
	{"Today (1 day)", floatPtr(1)},
	{"3 days", floatPtr(3)},
	{"7 days", floatPtr(7)},
	{"14 days", floatPtr(14)},
	{"30 days", floatPtr(30)},
	{"Any age", nil},
}

func (ui *AppUI) preferencesPage() fyne.CanvasObject {
	lines := func(s string) (out []string) {
		for _, l := range strings.Split(s, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return
	}
	min, max := widget.NewEntry(), widget.NewEntry()
	inc, exc := widget.NewMultiLineEntry(), widget.NewMultiLineEntry()
	inc.SetMinRowsVisible(6)
	exc.SetMinRowsVisible(6)
	// The boxes grow with their text, so only the page scrolls.
	inc.Scroll, exc.Scroll = container.ScrollNone, container.ScrollNone
	inc.Wrapping, exc.Wrapping = fyne.TextWrapOff, fyne.TextWrapOff
	min.SetText(strconv.Itoa(ui.cfg.Price.Min))
	max.SetText(strconv.Itoa(ui.cfg.Price.Max))
	inc.SetText(strings.Join(ui.cfg.IncludeKeywords, "\n"))
	exc.SetText(strings.Join(ui.cfg.ExcludeKeywords, "\n"))

	// Preset categories auto-fill the include/exclude boxes and generate
	// Marketplace search links. Custom terms and extra include keywords do too.
	selected := map[string]bool{}
	for _, n := range ui.cfg.Categories {
		selected[n] = true
	}
	checks := map[string]*widget.Check{}
	catGrid := container.NewGridWithColumns(3)
	for _, c := range config.Categories {
		ch := widget.NewCheck(c.Name, nil)
		ch.SetChecked(selected[c.Name])
		checks[c.Name] = ch
		catGrid.Add(ch)
	}
	custom := widget.NewMultiLineEntry()
	custom.SetPlaceHolder("e.g. land")
	custom.SetMinRowsVisible(2)
	custom.Scroll, custom.Wrapping = container.ScrollNone, fyne.TextWrapOff
	custom.SetText(strings.Join(ui.cfg.CustomTerms, "\n"))
	selectedNames := func() []string {
		out := []string{}
		for _, c := range config.Categories {
			if checks[c.Name].Checked {
				out = append(out, c.Name)
			}
		}
		return out
	}
	preview := text("", cMuted, 12, false)
	updatePreview := func() {
		urls := config.GeneratedSearchURLs(ui.cfg.Location.City, selectedNames(), lines(custom.Text), lines(inc.Text))
		preview.Text = fmt.Sprintf("%d Marketplace searches generated", len(urls))
		preview.Refresh()
	}
	applyPresetChange := func(prevSel, prevCustom []string) {
		prevInc, prevExc, _ := config.PresetKeywords(prevSel)
		newInc, newExc, _ := config.PresetKeywords(selectedNames())
		nowCustom := lines(custom.Text)
		removedInc := append(config.Difference(prevInc, newInc), config.Difference(prevCustom, nowCustom)...)
		removedExc := config.Difference(prevExc, newExc)
		addedInc := append(config.Difference(newInc, prevInc), config.Difference(nowCustom, prevCustom)...)
		addedExc := config.Difference(newExc, prevExc)
		inc.SetText(strings.Join(config.UniqueStrings(append(config.Difference(lines(inc.Text), removedInc), addedInc...)), "\n"))
		exc.SetText(strings.Join(config.UniqueStrings(append(config.Difference(lines(exc.Text), removedExc), addedExc...)), "\n"))
	}
	prevCustom := lines(custom.Text)
	for name, ch := range checks {
		catName := name
		ch.OnChanged = func(checked bool) {
			prev := selectedNames()
			if checked {
				prev = config.Difference(prev, []string{catName})
			} else {
				prev = append(prev, catName)
			}
			applyPresetChange(prev, prevCustom)
			prevCustom = lines(custom.Text)
			updatePreview()
		}
	}
	custom.OnChanged = func(string) {
		now := lines(custom.Text)
		base := config.Difference(lines(inc.Text), config.Difference(prevCustom, now))
		inc.SetText(strings.Join(config.UniqueStrings(append(base, config.Difference(now, prevCustom)...)), "\n"))
		prevCustom = now
		updatePreview()
	}
	inc.OnChanged = func(string) { updatePreview() }
	previewLinks := widget.NewButton("Preview search links", func() {
		urls := config.GeneratedSearchURLs(ui.cfg.Location.City, selectedNames(), lines(custom.Text), lines(inc.Text))
		body := strings.Join(urls, "\n")
		if len(urls) > 40 {
			body = strings.Join(urls[:40], "\n") + fmt.Sprintf("\n... and %d more", len(urls)-40)
		}
		dialog.ShowInformation("Generated searches", body, ui.win)
	})
	updatePreview()

	labels := make([]string, len(ageOptions))
	for i, o := range ageOptions {
		labels[i] = o.label
	}
	age := widget.NewSelect(labels, func(string) {})
	age.SetSelected("Any age")
	if ui.cfg.Watcher.MaxAgeDays != nil {
		for _, o := range ageOptions {
			if o.days != nil && *o.days == *ui.cfg.Watcher.MaxAgeDays {
				age.SetSelected(o.label)
				break
			}
		}
	}
	unknown := widget.NewCheck("Include listings with no posted date", nil)
	unknown.SetChecked(!ui.cfg.Watcher.SkipIfAgeUnknown)

	e := ui.cfg.Alerts.Email
	blankIf := func(v, placeholder string) string {
		if v == placeholder {
			return ""
		}
		return v
	}
	mailOn := widget.NewCheck("Email me new deals", nil)
	mailOn.SetChecked(e.Enabled)
	addr, pass, to := widget.NewEntry(), widget.NewPasswordEntry(), widget.NewEntry()
	addr.SetPlaceHolder("you@gmail.com")
	addr.SetText(blankIf(e.SMTPUser, "yourgmail@gmail.com"))
	pass.SetText(blankIf(e.SMTPPassword, "YOUR_GMAIL_APP_PASSWORD"))
	to.SetPlaceHolder("Leave empty to send to yourself")
	to.SetText(blankIf(e.ToAddr, "yourgmail@gmail.com"))
	help := widget.NewHyperlink("How do I get the password?", nil)
	help.OnTapped = ui.passwordHelp

	save := widget.NewButton("Save preferences", func() {
		lo, e1 := strconv.Atoi(strings.TrimSpace(min.Text))
		hi, e2 := strconv.Atoi(strings.TrimSpace(max.Text))
		if e1 != nil || e2 != nil || lo < 0 || hi < lo {
			dialog.ShowInformation("Preferences", "Enter whole numbers, with min not above max.", ui.win)
			return
		}
		user, secret := strings.TrimSpace(addr.Text), strings.ReplaceAll(pass.Text, " ", "")
		if mailOn.Checked && (!strings.Contains(user, "@") || secret == "") {
			dialog.ShowInformation("Email", "Enter your Gmail address and app password.", ui.win)
			return
		}
		var maxDays *float64
		for _, o := range ageOptions {
			if o.label == age.Selected {
				maxDays = o.days
				break
			}
		}
		ui.save(func(c *config.Config) {
			c.Price.Min, c.Price.Max = lo, hi
			c.Categories, c.CustomTerms = selectedNames(), lines(custom.Text)
			c.IncludeKeywords, c.ExcludeKeywords = lines(inc.Text), lines(exc.Text)
			c.Location.SearchURLs = config.GeneratedSearchURLs(c.Location.City, c.Categories, c.CustomTerms, c.IncludeKeywords)
			m := &c.Alerts.Email
			m.Enabled = mailOn.Checked
			if mailOn.Checked {
				if strings.HasSuffix(strings.ToLower(user), "@gmail.com") || m.SMTPHost == "" {
					m.SMTPHost, m.SMTPPort = "smtp.gmail.com", 587
				}
				m.SMTPUser, m.SMTPPassword, m.FromAddr = user, secret, user
				m.ToAddr = strings.TrimSpace(to.Text)
			}
			c.Watcher.MaxAgeDays = maxDays
			c.Watcher.SkipIfAgeUnknown = !unknown.Checked
		})
		ui.build()
	})
	field := func(name string, o fyne.CanvasObject) fyne.CanvasObject {
		return pad(container.NewVBox(text(name, cText, 14, true), o), 4, 10)
	}
	save.Importance = widget.HighImportance
	fields := container.NewVBox(
		pad(text("What to watch", cText, 18, true), 4, 10),
		field("Categories (auto-fills keywords and search links)", catGrid),
		field("Other — anything else to search, one per line", custom),
		container.NewHBox(preview, previewLinks), widget.NewSeparator(),
		container.NewGridWithColumns(2, field("Min price (ZMW)", min), field("Max price (ZMW)", max)),
		field("Max listing age", age), pad(unknown, 0, 6),
		field("Include keywords (extra words also get their own search link)", inc), widget.NewSeparator(), field("Exclude keywords", exc),
		pad(text("Email updates", cText, 18, true), 4, 10), mailOn,
		field("Gmail address", addr), field("App password", pass), help, field("Send to", to))
	bottom := pad(container.NewCenter(container.NewGridWrap(fyne.NewSize(240, 40), save)), 0, 8)
	return page("Preferences", "One keyword per line. Applies from the next start or scan.",
		container.NewBorder(nil, bottom, nil, nil, container.NewVScroll(pad(fields, 14, 0))))
}

// save edits a fresh copy from disk so runtime path changes are not written back.
func (ui *AppUI) save(edit func(*config.Config)) {
	c, err := config.Load(ui.cfgPath)
	if err == nil {
		edit(c)
		err = config.Save(ui.cfgPath, c)
	}
	if err != nil {
		dialog.ShowError(err, ui.win)
		return
	}
	ui.cfg = c
	ui.appendLog("Config saved")
	dialog.ShowInformation("Saved", "Settings saved.", ui.win)
}

func (ui *AppUI) settingsPage() fyne.CanvasObject {
	every := widget.NewEntry()
	every.SetText(strconv.Itoa(ui.cfg.Watcher.IntervalMinutes))
	headless, desk := widget.NewCheck("Run browser hidden", nil), widget.NewCheck("Desktop notifications", nil)
	headless.SetChecked(ui.cfg.Watcher.Headless)
	desk.SetChecked(ui.cfg.Alerts.Desktop)
	save := widget.NewButton("Save settings", func() {
		n, err := strconv.Atoi(strings.TrimSpace(every.Text))
		if err != nil || n < 1 {
			dialog.ShowInformation("Settings", "Interval must be 1 minute or more.", ui.win)
			return
		}
		ui.save(func(c *config.Config) {
			c.Watcher.IntervalMinutes, c.Watcher.Headless, c.Alerts.Desktop = n, headless.Checked, desk.Checked
		})
	})
	modes, colors := container.NewHBox(), container.NewHBox()
	for _, m := range []string{"System", "Light", "Dark"} {
		btn := widget.NewButton(m, func() { ui.mode = m; ui.applyTheme(); ui.build() })
		if m == ui.mode {
			btn.Importance = widget.HighImportance
		}
		modes.Add(btn)
	}
	for _, n := range accentNames {
		colors.Add(newSwatch(n, n == ui.accent, func() { ui.accent = n; ui.applyTheme(); ui.build() }))
	}
	fonts := widget.NewSelect(fontFamilies, nil)
	fonts.SetSelected(ui.font)
	fonts.OnChanged = func(s string) { ui.font = s; ui.applyTheme(); ui.build() }
	sizeNames := make([]string, 0, len(fontSizes))
	for _, s := range fontSizes {
		sizeNames = append(sizeNames, s.Name)
	}
	sizes := widget.NewSelect(sizeNames, nil)
	sizes.SetSelected(ui.fontSize)
	sizes.OnChanged = func(s string) { ui.fontSize = s; ui.applyTheme(); ui.build() }
	return page("Settings", "Restart the watcher to apply changes.", container.NewVScroll(container.NewVBox(
		text("Appearance", cText, 16, true), text("Theme", cText, 14, true), modes, text("Color theme", cText, 14, true), colors,
		text("Font", cText, 14, true), fonts, text("Font size", cText, 14, true), sizes, widget.NewSeparator(),
		widget.NewForm(widget.NewFormItem("Scan interval (minutes)", every)), headless, desk, save, widget.NewSeparator(),
		ui.locationBox(), widget.NewButton("Facebook login", ui.facebookLogin),
		widget.NewButtonWithIcon("Reset scanned deals", theme.DeleteIcon(), ui.resetScanned),
		widget.NewButton("Open config", ui.openConfig),
		widget.NewButton("Open data folder", ui.openDataFolder))))
}

func (ui *AppUI) resetScanned() {
	if ui.runner.Running() || ui.scanning || ui.loggingIn {
		dialog.ShowInformation("Reset Scanned Deals", "Stop the watcher before resetting scanned deals.", ui.win)
		return
	}
	dialog.ShowConfirm("Reset Scanned Deals",
		"Delete all previously scanned listings? They will be treated as new on the next scan and alerted again.",
		func(ok bool) {
			if !ok {
				return
			}
			if err := ui.store.Clear(); err != nil {
				dialog.ShowError(err, ui.win)
				return
			}
			ui.deals = nil
			ui.events = nil
			ui.alerts, ui.found = 0, 0
			ui.lastScan, ui.nextScan = time.Time{}, time.Time{}
			if ui.dealList != nil {
				ui.dealList.Refresh()
				ui.showEmpty()
			}
			ui.sync()
			ui.refreshDeals()
			ui.appendLog("Reset: cleared all scanned deals")
		}, ui.win)
}

func (ui *AppUI) show(i int) {
	ui.current = i
	for n, p := range ui.pages {
		if n == i {
			p.Show()
			ui.nav[n].setFill(cAccent)
		} else {
			p.Hide()
			ui.nav[n].setFill(cBg)
		}
	}
}

// checkUpdate queries GitHub Releases in the background (cached for 6 hours).
// When force is true it ignores the cache and always reports the result.
func (ui *AppUI) checkUpdate(force bool) {
	go func() {
		cache := filepath.Join(config.DataDir(), "update_cache.json")
		info, err := update.Check(appVersion, cache, force)
		if err != nil {
			do(func() {
				ui.appendLog("Update check failed: " + err.Error())
				if force {
					dialog.ShowError(err, ui.win)
				}
			})
			return
		}
		do(func() {
			if info == nil {
				ui.appendLog("Update check: up to date")
				if force {
					dialog.ShowInformation("Update", "You are running the latest version ("+appVersion+").", ui.win)
				}
				return
			}
			ui.appendLog("Update available: " + info.Version)
			ui.showUpdateDialog(info)
		})
	}()
}

func (ui *AppUI) showUpdateDialog(info *update.Info) {
	notes := strings.TrimSpace(info.Notes)
	if notes == "" {
		notes = "A newer version of Deal Watcher is available."
	}
	label := widget.NewLabel(notes)
	label.Wrapping = fyne.TextWrapWord
	notesBox := container.NewVScroll(label)
	notesBox.SetMinSize(fyne.NewSize(430, 170))

	bg := rect(cCard, 16)
	bg.StrokeColor, bg.StrokeWidth = cLine, 1
	later := widget.NewButton("Later", nil)
	download := widget.NewButtonWithIcon("Download", theme.DownloadIcon(), nil)
	download.Importance = widget.HighImportance
	body := container.NewStack(bg, pad(container.NewVBox(
		heading(theme.ViewRefreshIcon(), "Update available: "+info.Version, layout.NewSpacer()),
		pad(text("Version "+info.Version+" is available (you have "+appVersion+").", cMuted, 14, false), 0, 6),
		notesBox,
		pad(container.NewHBox(layout.NewSpacer(), later, download), 14, 0),
	), 22, 18))

	m := ui.showRoundedModal(body)
	later.OnTapped = func() { ui.closeRoundedModal(m) }
	download.OnTapped = func() {
		if u, err := url.Parse(info.URL); err == nil {
			_ = ui.fyneApp.OpenURL(u)
		}
		ui.closeRoundedModal(m)
	}
}

func (ui *AppUI) aboutPage() fyne.CanvasObject {
	repo, _ := url.Parse("https://github.com/mrrwhoo1/Deal-Watcher")
	profile, _ := url.Parse("https://github.com/mrrwhoo1")
	star := widget.NewButtonWithIcon("Rate on GitHub", theme.NewThemedResource(svg("star", cText, `<path d="m12 2 3.1 6.3 6.9 1-5 4.9 1.2 6.8L12 17.8 5.8 21l1.2-6.8-5-4.9 6.9-1z"/>`)), func() {
		_ = ui.fyneApp.OpenURL(repo)
	})
	star.Importance = widget.HighImportance
	dev := widget.NewButton("Developer's GitHub", func() { _ = ui.fyneApp.OpenURL(profile) })
	check := widget.NewButtonWithIcon("Check for updates", theme.ViewRefreshIcon(), func() { ui.checkUpdate(true) })
	licences := widget.NewButtonWithIcon("Open-source licences", theme.DocumentIcon(), ui.showLicenses)
	body := container.NewVBox(
		text("Version "+appVersion, cMuted, 14, false),
		widget.NewSeparator(),
		text("Developer", cMuted, 12, false),
		text("mrrwhoo", cText, 18, true),
		widget.NewSeparator(),
		text("Licence", cMuted, 12, false),
		text("GNU General Public License v3.0 (GPL-3.0)", cText, 14, false),
		widget.NewSeparator(),
		text("Watches Facebook Marketplace for deals near you.", cMuted, 14, false),
		text("Enjoying Deal Watcher? A star on GitHub is the best way to rate it and support the project.", cMuted, 14, false),
		pad(star, 0, 6),
		dev,
		check,
		licences,
	)
	return page("About", "Deal Watcher "+appVersion, container.NewVScroll(body))
}

func (ui *AppUI) build() {
	logText := ""
	if ui.logBox != nil {
		logText = ui.logBox.Text
	}
	ui.logBox = widget.NewMultiLineEntry()
	ui.logBox.Wrapping = fyne.TextWrapWord
	ui.logBox.SetText(logText)
	ui.pages = nil
	ui.nav = nil
	ui.pages = []fyne.CanvasObject{
		ui.dashboard(), ui.preferencesPage(), ui.dealsPage(),
		page("Logs", "Watcher output.", ui.logBox),
		ui.settingsPage(),
		ui.aboutPage(),
	}
	side := container.NewVBox()
	names := []string{"Dashboard", "Preferences", "Deals", "Logs", "Settings", "About"}
	icons := []fyne.Resource{theme.HomeIcon(), svg("nt", cMuted, pTag), theme.ListIcon(), theme.DocumentIcon(), theme.SettingsIcon(), theme.InfoIcon()}
	for i := range names {
		t := newTile(icons[i], names[i], cBg, false, func() { ui.show(i) })
		ui.nav = append(ui.nav, t)
		side.Add(t)
	}
	exit := newTileSized(theme.LogoutIcon(), "Exit", cBtn, false, 18, 13, 10, 8, func() { ui.win.Close() })
	left := container.NewBorder(nil, container.NewVBox(widget.NewSeparator(), ui.online, text("v"+appVersion, cMuted, 12, false), pad(exit, 0, 4)), nil, nil, side)
	ui.show(ui.current)
	ui.win.SetContent(container.NewBorder(nil, nil, pad(container.NewGridWrap(fyne.NewSize(170, 700), left), 8, 12), nil, pad(container.NewStack(ui.pages...), 20, 20)))
	ui.sync()
	ui.refreshDeals()
}

func (ui *AppUI) appendLog(s string) {
	lines := strings.Split(ui.logBox.Text+fmt.Sprintf("[%s] %s\n", time.Now().Format("15:04:05"), s), "\n")
	if len(lines) > 800 {
		lines = lines[len(lines)-800:]
	}
	ui.logBox.SetText(strings.Join(lines, "\n"))
}

func (ui *AppUI) refreshDeals() {
	rows, err := ui.store.Recent(500)
	n, err2 := ui.store.Count()
	if err != nil || err2 != nil {
		ui.appendLog(fmt.Sprint("Failed to load deals: ", err, err2))
		return
	}
	filtered := make([]store.DealRow, 0, len(rows))
	for _, r := range rows {
		if ui.matchesDealFilter(r) {
			filtered = append(filtered, r)
		}
	}
	ui.deals = filtered
	ui.dealList.Refresh()
	ui.showEmpty()
	setText(ui.total, strconv.Itoa(n), cText)
	if ui.dealCount != nil {
		ui.dealCount.Text = fmt.Sprintf("  %d of %d", len(filtered), n)
		ui.dealCount.Refresh()
	}
}

func (ui *AppUI) startWatcher() {
	cfg, _, err := ui.reloadConfigFromDisk()
	if err == nil {
		ui.cfg = cfg
		ui.runner = watcher.New(cfg, ui.store, ui.callbacks())
		err = ui.runner.Start()
	}
	if err != nil {
		dialog.ShowError(err, ui.win)
	}
	ui.sync()
}

func (ui *AppUI) stopWatcher() {
	ui.halting = true
	ui.runner.Stop()
	ui.appendLog("Stop requested")
	ui.sync()
}

func (ui *AppUI) checkNow() {
	cfg, _, err := ui.reloadConfigFromDisk()
	if err != nil {
		dialog.ShowError(err, ui.win)
		return
	}
	ui.scanning, ui.found = true, 0
	ui.sync()
	r := watcher.New(cfg, ui.store, ui.callbacks())
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()
		err := r.RunOnce(ctx)
		do(func() {
			if err != nil {
				ui.scanning = false
				ui.appendLog("Manual check failed: " + err.Error())
				ui.addEvent("Scan Failed", err.Error(), cAmber, "")
			} else {
				ui.scanDone()
			}
			ui.refreshDeals()
		})
	}()
}

func (ui *AppUI) facebookLogin() {
	if ui.runner.Running() || ui.scanning || ui.loggingIn {
		dialog.ShowInformation("Facebook Login", "Wait for the current task, or stop the watcher first.", ui.win)
		return
	}
	ui.loggingIn = true
	ui.sync()
	go func() {
		cfg, _, err := ui.reloadConfigFromDisk()
		if err == nil {
			err = internalapp.Login(cfg, ui.showBrowserDownloadNotice)
		}
		do(func() {
			ui.loggingIn = false
			if err != nil {
				dialog.ShowError(err, ui.win)
			} else {
				_ = os.WriteFile(ui.loginMarker(), nil, 0o600)
				ui.appendLog("Facebook login finished.")
			}
			ui.sync()
		})
	}()
}

func (ui *AppUI) testAlert() {
	p := 2400
	deal := &filter.Listing{
		ListingID:    "test-" + fmt.Sprint(time.Now().Unix()),
		Title:        "TEST: Samsung S22 (deal watcher)",
		PriceZMW:     &p,
		PriceText:    "ZMW 2,400",
		Location:     ui.cfg.Location.City,
		URL:          "https://www.facebook.com/marketplace/109356825764085/",
		SearchURL:    "https://www.facebook.com/marketplace/109356825764085/",
		MatchedModel: "samsung s22",
		IsHot:        true,
		Reason:       "manual test alert",
		AgeText:      "just now",
	}
	go func() {
		ok := notify.Alert(ui.cfg, deal)
		do(func() { ui.appendLog(fmt.Sprintf("Test alert sent: %v", ok)) })
	}()
}

func (ui *AppUI) openConfig() {
	u, err := url.Parse("file://" + filepath.ToSlash(ui.cfgPath))
	if err == nil {
		if err2 := ui.fyneApp.OpenURL(u); err2 == nil {
			return
		}
	}
	dialog.ShowInformation("Config path", ui.cfgPath, ui.win)
}

func (ui *AppUI) openDataFolder() {
	dir := config.DataDir()
	u, err := url.Parse("file://" + filepath.ToSlash(dir))
	if err == nil {
		_ = ui.fyneApp.OpenURL(u)
	}
}

func (ui *AppUI) reloadConfigFromDisk() (*config.Config, string, error) {
	cfg, err := config.Load(ui.cfgPath)
	if err != nil {
		return nil, ui.cfgPath, err
	}
	applyPathsForRuntime(cfg)
	return cfg, ui.cfgPath, nil
}

func applyPathsForRuntime(cfg *config.Config) {
	dir := config.DataDir()
	if !filepath.IsAbs(cfg.Watcher.ProfileDir) {
		cfg.Watcher.ProfileDir = filepath.Join(dir, cfg.Watcher.ProfileDir)
	}
	if !filepath.IsAbs(cfg.Watcher.DBPath) {
		cfg.Watcher.DBPath = filepath.Join(dir, cfg.Watcher.DBPath)
	}
	if !filepath.IsAbs(cfg.Watcher.LogPath) {
		cfg.Watcher.LogPath = filepath.Join(dir, cfg.Watcher.LogPath)
	}
	_ = os.MkdirAll(dir, 0o755)
}

func shortTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04")
}

// ensure data dir exists
func init() {
	_ = os.MkdirAll(config.DataDir(), 0o755)
}

// badge puts an icon on a soft tint of its color.
func badge(res fyne.Resource, c color.NRGBA, size, inset float32) fyne.CanvasObject {
	c.A = 38
	return container.NewCenter(container.NewStack(rect(c, inset), pad(icon(res, size), inset, inset)))
}

// gapRow lays objects out in equal columns with a fixed gap.
type gapRow float32

func (g gapRow) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	w := (size.Width - float32(g)*float32(len(objs)-1)) / float32(len(objs))
	for i, o := range objs {
		o.Move(fyne.NewPos(float32(i)*(w+float32(g)), 0))
		o.Resize(fyne.NewSize(w, size.Height))
	}
}

func (g gapRow) MinSize(objs []fyne.CanvasObject) (m fyne.Size) {
	for _, o := range objs {
		s := o.MinSize()
		m.Width, m.Height = fyne.Max(m.Width, s.Width), fyne.Max(m.Height, s.Height)
	}
	n := float32(len(objs))
	m.Width = m.Width*n + float32(g)*(n-1)
	return
}

func (ui *AppUI) showEmpty() {
	if ui.empty == nil {
		return
	}
	if len(ui.deals) == 0 {
		ui.empty.Show()
	} else {
		ui.empty.Hide()
	}
}

func (ui *AppUI) city() string {
	name, _, _ := strings.Cut(ui.cfg.Location.City, ",")
	return name
}

func (ui *AppUI) passwordHelp() {
	link, _ := url.Parse("https://myaccount.google.com/apppasswords")
	steps := widget.NewLabel("1. Turn on 2-Step Verification for your Google account.\n2. Open the App passwords page with the link below.\n3. Type a name such as Deal Watcher and press Create.\n4. Copy the 16-character password into the app.\n\nThis is not your normal Gmail password.")
	dialog.ShowCustom("Get a Google app password", "Close",
		container.NewVBox(steps, widget.NewHyperlink("Open Google App passwords", link)), ui.win)
}

var marketplaceArea = regexp.MustCompile(`facebook\.com/marketplace/([A-Za-z0-9._-]+)`)

// locationBox switches the area in every search link, using a link the user copies from Facebook.
func (ui *AppUI) locationBox() fyne.CanvasObject {
	city, link := widget.NewEntry(), widget.NewEntry()
	city.SetText(ui.cfg.Location.City)
	link.SetPlaceHolder("https://www.facebook.com/marketplace/...")
	open, _ := url.Parse("https://www.facebook.com/marketplace/")
	apply := widget.NewButton("Change location", func() {
		m := marketplaceArea.FindStringSubmatch(link.Text)
		name := strings.TrimSpace(city.Text)
		reserved := map[string]bool{"item": true, "search": true, "category": true, "you": true}
		if name == "" || m == nil || reserved[m[1]] {
			dialog.ShowInformation("Location", "Enter the city, and a Marketplace link that has the area after /marketplace/.", ui.win)
			return
		}
		ui.save(func(c *config.Config) {
			c.Location.City = name
			for i, u := range c.Location.SearchURLs {
				c.Location.SearchURLs[i] = marketplaceArea.ReplaceAllLiteralString(u, "facebook.com/marketplace/"+m[1])
			}
		})
		ui.sync()
	})
	return container.NewVBox(text("Location", cText, 16, true),
		widget.NewLabel("Choose your area on Facebook Marketplace, then paste the page address here."),
		widget.NewHyperlink("Open Facebook Marketplace", open),
		widget.NewForm(widget.NewFormItem("City", city), widget.NewFormItem("Marketplace link", link)),
		apply, widget.NewSeparator())
}

// restart starts a fresh copy of the app and closes this one.
func (ui *AppUI) restart() {
	dialog.ShowConfirm("Restart", "Restart Deal Watcher? Any scan in progress will stop.", func(ok bool) {
		if !ok {
			return
		}
		exe, err := os.Executable()
		if err == nil {
			cmd := exec.Command(exe, os.Args[1:]...)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			err = cmd.Start()
		}
		if err != nil {
			dialog.ShowError(err, ui.win)
			return
		}
		if ui.runner.Running() && !ui.halting {
			ui.runner.Stop()
		}
		ui.fyneApp.Quit()
	}, ui.win)
}
