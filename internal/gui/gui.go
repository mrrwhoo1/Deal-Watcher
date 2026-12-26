package gui

import (
	"context"
	"fmt"
	"image/color"
	"net"
	"net/url"
	"os"
	"path/filepath"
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

	internalapp "dealwatcher/internal/app"
	"dealwatcher/internal/config"
	"dealwatcher/internal/filter"
	"dealwatcher/internal/notify"
	"dealwatcher/internal/store"
	"dealwatcher/internal/watcher"
)

func do(fn func()) {
	// Fyne v2.6+ provides fyne.Do. Use it.
	fyne.Do(fn)
}

type event struct {
	title, detail string
	at            time.Time
	dot           color.NRGBA
}

type AppUI struct {
	fyneApp fyne.App
	win     fyne.Window
	cfg     *config.Config
	cfgPath string
	store   *store.Store
	runner  *watcher.Runner

	deals                        []store.DealRow
	events                       []event
	alerts, found                int
	lastScan, nextScan           time.Time
	scanning, loggingIn, halting bool

	total, newAlerts, last, state, stateSub, next, header *canvas.Text
	stateIcon                                             *widget.Icon
	activity                                              *fyne.Container
	dealList                                              *widget.List
	logBox                                                *widget.Entry
	login                                                 *fyne.Container
	startBtn, stopBtn, scanBtn                            *tile
	pages                                                 []fyne.CanvasObject
	nav                                                   []*tile
}

func Run(cfg *config.Config, cfgPath string, st *store.Store) {
	a := app.NewWithID("com.mrrwhoo.dealwatcher")
	a.Settings().SetTheme(darkTheme{theme.DefaultTheme()})
	w := a.NewWindow("Phone Deal Watcher")
	w.Resize(fyne.NewSize(1180, 790))

	ui := &AppUI{fyneApp: a, win: w, cfg: cfg, cfgPath: cfgPath, store: st}
	ui.runner = watcher.New(cfg, st, ui.callbacks())
	ui.build()
	ui.refreshDeals()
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

	go func() { // relative times and connectivity
		for range time.Tick(15 * time.Second) {
			do(ui.sync)
		}
	}()
	w.ShowAndRun()
}

func (ui *AppUI) callbacks() watcher.Callbacks {
	return watcher.Callbacks{
		OnLog:    func(s string) { do(func() { ui.appendLog(s) }) },
		OnStatus: func(s string) { do(func() { ui.onStatus(s) }) },
		OnDeal:   func(d filter.Listing) { do(func() { ui.onDeal(d) }) },
		OnError: func(s string) {
			do(func() {
				ui.appendLog("ERROR: " + s)
				ui.addEvent("Scan Failed", s, cAmber)
			})
		},
	}
}

func (ui *AppUI) onStatus(s string) {
	switch {
	case strings.HasPrefix(s, "Checking"):
		ui.scanning, ui.found, ui.nextScan = true, 0, time.Time{}
	case strings.HasPrefix(s, "Next check in "):
		if d, err := time.ParseDuration(strings.TrimPrefix(s, "Next check in ")); err == nil {
			ui.nextScan = time.Now().Add(d)
		}
		ui.scanDone()
	case s == "Stopped":
		ui.scanning, ui.halting, ui.nextScan = false, false, time.Time{}
	}
	ui.sync()
}

func (ui *AppUI) scanDone() {
	ui.scanning, ui.lastScan = false, time.Now()
	ui.addEvent("Scan Completed", fmt.Sprintf("Found %d new deals.", ui.found), cGreen)
}

func (ui *AppUI) onDeal(d filter.Listing) {
	ui.found++
	ui.alerts++
	ui.addEvent("Deal Alert", d.Title+" – "+d.PriceText, cBlue)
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

func (ui *AppUI) addEvent(title, detail string, dot color.NRGBA) {
	ui.events = append([]event{{title, detail, time.Now(), dot}}, ui.events...)
	if len(ui.events) > 3 {
		ui.events = ui.events[:3]
	}
	ui.sync()
}

func (ui *AppUI) loginMarker() string { return filepath.Join(config.DataDir(), ".fb_logged_in") }

// sync redraws everything that depends on watcher state.
func (ui *AppUI) sync() {
	running := ui.runner.Running()
	title, sub, col, ic := "Stopped", "Press Start Watching to begin.", cMuted, theme.MediaStopIcon()
	switch {
	case ui.halting:
		title, sub, col = "Stopping", "Finishing the current scan...", cAmber
	case running:
		title, sub, col, ic = "Running", "Monitoring for new deals...", cGreen, theme.ConfirmIcon()
	case ui.scanning:
		title, sub, col, ic = "Scanning", "Running one check...", cBlue, theme.SearchIcon()
	}
	setText(ui.state, title, col)
	setText(ui.stateSub, sub, cMuted)
	ui.stateIcon.SetResource(ic)
	setText(ui.newAlerts, strconv.Itoa(ui.alerts), cText)
	setText(ui.last, ago(ui.lastScan), cText)
	next := "—"
	if running && ui.scanning {
		next = "scanning now"
	} else if running && !ui.nextScan.IsZero() {
		next = fmt.Sprintf("in ~%d min", int(time.Until(ui.nextScan).Minutes())+1)
	}
	setText(ui.next, next, cText)
	head := "Not monitoring Facebook Marketplace"
	if running {
		head = "Monitoring Facebook Marketplace (Lusaka)"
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
		d := widget.NewLabel(e.detail)
		d.Truncation = fyne.TextTruncateEllipsis
		ui.activity.Add(container.NewBorder(nil, widget.NewSeparator(), container.NewCenter(container.NewGridWrap(fyne.NewSize(10, 10), canvas.NewCircle(e.dot))), text(ago(e.at), cMuted, 12, false),
			container.NewVBox(pad(text(e.title, cText, 14, true), 8, 0), d)))
	}
	if len(ui.events) == 0 {
		ui.activity.Add(text("No activity yet.", cMuted, 13, false))
	}
}

func stat(res fyne.Resource, value *canvas.Text, label string) fyne.CanvasObject {
	return card(container.NewHBox(icon(res, 44), pad(container.NewVBox(value, text(label, cMuted, 14, false)), 16, 0)))
}

func heading(res fyne.Resource, s string, right fyne.CanvasObject) fyne.CanvasObject {
	return container.NewHBox(icon(res, 22), text(s, cText, 18, true), layout.NewSpacer(), right)
}

func (ui *AppUI) dashboard() fyne.CanvasObject {
	ui.total, ui.newAlerts, ui.last = text("0", cText, 30, true), text("0", cText, 30, true), text("—", cText, 30, true)
	ui.state, ui.stateSub = text("", cGreen, 28, true), text("", cMuted, 14, false)
	ui.next, ui.header = text("—", cText, 14, false), text("", cText, 13, false)
	ui.stateIcon = widget.NewIcon(theme.MediaStopIcon())
	ui.activity, ui.login = container.NewVBox(), container.NewHBox()

	logo := container.NewStack(rect(cAccent, 16), pad(icon(svg("logo", cText, pTag), 44), 12, 12))
	head := container.NewBorder(nil, nil, logo, container.NewCenter(container.NewStack(rect(cCard, 16), pad(ui.header, 18, 12))),
		pad(container.NewVBox(text("Phone Deal Watcher", cText, 30, true), text("Find the best deals. Never miss a great offer.", cMuted, 15, false)), 18, 0))

	stats := container.NewGridWithColumns(3,
		stat(svg("t", cViolet, pTag), ui.total, "Total Deals"),
		stat(svg("b", cGreen, pBell), ui.newAlerts, "New Alerts"),
		stat(svg("c", cBlue, pClock), ui.last, "Last Scan"))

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

	return container.NewBorder(container.NewVBox(head, pad(stats, 0, 12)), pad(actions, 0, 12), nil, nil, container.NewGridWithColumns(2, status, recent))
}

func (ui *AppUI) dealsPage() fyne.CanvasObject {
	ui.dealList = widget.NewList(
		func() int { return len(ui.deals) },
		func() fyne.CanvasObject {
			t := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			t.Truncation = fyne.TextTruncateEllipsis
			return container.NewVBox(t, widget.NewLabel(""))
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			d, box := ui.deals[id], o.(*fyne.Container)
			title := d.Title
			if d.IsHot {
				title = "HOT  " + title
			}
			box.Objects[0].(*widget.Label).SetText(title)
			box.Objects[1].(*widget.Label).SetText(strings.Join([]string{d.PriceText, d.Location, d.AgeText, "seen " + shortTime(d.FirstSeen)}, "  |  "))
		})
	ui.dealList.OnSelected = func(id widget.ListItemID) {
		if u, err := url.Parse(ui.deals[id].URL); err == nil {
			_ = ui.fyneApp.OpenURL(u)
		}
		ui.dealList.Unselect(id)
	}
	return page("Deals", "Click a deal to open it.", ui.dealList)
}

func page(title, sub string, body fyne.CanvasObject) fyne.CanvasObject {
	return container.NewBorder(container.NewVBox(text(title, cText, 26, true), text(sub, cMuted, 14, false)), nil, nil, nil, card(body))
}

func (ui *AppUI) preferencesPage() fyne.CanvasObject {
	min, max := widget.NewEntry(), widget.NewEntry()
	inc, exc := widget.NewMultiLineEntry(), widget.NewMultiLineEntry()
	inc.SetMinRowsVisible(8)
	exc.SetMinRowsVisible(8)
	min.SetText(strconv.Itoa(ui.cfg.Price.Min))
	max.SetText(strconv.Itoa(ui.cfg.Price.Max))
	inc.SetText(strings.Join(ui.cfg.IncludeKeywords, "\n"))
	exc.SetText(strings.Join(ui.cfg.ExcludeKeywords, "\n"))
	lines := func(s string) (out []string) {
		for _, l := range strings.Split(s, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return
	}
	save := widget.NewButton("Save preferences", func() {
		lo, e1 := strconv.Atoi(strings.TrimSpace(min.Text))
		hi, e2 := strconv.Atoi(strings.TrimSpace(max.Text))
		if e1 != nil || e2 != nil || lo < 0 || hi < lo {
			dialog.ShowInformation("Preferences", "Enter whole numbers, with min not above max.", ui.win)
			return
		}
		ui.save(func(c *config.Config) {
			c.Price.Min, c.Price.Max = lo, hi
			c.IncludeKeywords, c.ExcludeKeywords = lines(inc.Text), lines(exc.Text)
		})
	})
	form := widget.NewForm(widget.NewFormItem("Min price (ZMW)", min), widget.NewFormItem("Max price (ZMW)", max),
		widget.NewFormItem("Include keywords", inc), widget.NewFormItem("Exclude keywords", exc))
	return page("Preferences", "One keyword per line. Applies from the next start or scan.", container.NewVScroll(container.NewVBox(form, save)))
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
	return page("Settings", "Restart the watcher to apply changes.", container.NewVBox(
		widget.NewForm(widget.NewFormItem("Scan interval (minutes)", every)), headless, desk, save, widget.NewSeparator(),
		widget.NewButton("Facebook login", ui.facebookLogin),
		widget.NewButton("Open config", ui.openConfig),
		widget.NewButton("Open data folder", ui.openDataFolder)))
}

func (ui *AppUI) show(i int) {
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

func (ui *AppUI) build() {
	ui.logBox = widget.NewMultiLineEntry()
	ui.logBox.Wrapping = fyne.TextWrapWord
	ui.pages = []fyne.CanvasObject{
		ui.dashboard(), ui.preferencesPage(), ui.dealsPage(),
		page("Logs", "Watcher output.", ui.logBox),
		ui.settingsPage(),
		page("About", "Phone Deal Watcher v1.0.0", widget.NewLabel("Watches Facebook Marketplace for phone deals in Lusaka.")),
	}
	side := container.NewVBox()
	names := []string{"Dashboard", "Preferences", "Deals", "Logs", "Settings", "About"}
	icons := []fyne.Resource{theme.HomeIcon(), svg("nt", cMuted, pTag), theme.ListIcon(), theme.DocumentIcon(), theme.SettingsIcon(), theme.InfoIcon()}
	for i := range names {
		t := newTile(icons[i], names[i], cBg, false, func() { ui.show(i) })
		ui.nav = append(ui.nav, t)
		side.Add(t)
	}
	online := text("● Checking...", cMuted, 13, false)
	go func() {
		for {
			conn, err := net.DialTimeout("tcp", "www.facebook.com:443", 5*time.Second)
			if err == nil {
				conn.Close()
			}
			do(func() {
				if err == nil {
					setText(online, "● Online", cGreen)
				} else {
					setText(online, "● Offline", cAmber)
				}
			})
			time.Sleep(30 * time.Second)
		}
	}()
	left := container.NewBorder(nil, container.NewVBox(widget.NewSeparator(), online, text("v1.0.0", cMuted, 12, false)), nil, nil, side)
	ui.show(0)
	ui.win.SetContent(container.NewBorder(nil, nil, pad(container.NewGridWrap(fyne.NewSize(170, 700), left), 8, 12), nil, pad(container.NewStack(ui.pages...), 20, 20)))
	ui.sync()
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
	ui.deals = rows
	ui.dealList.Refresh()
	setText(ui.total, strconv.Itoa(n), cText)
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
				ui.addEvent("Scan Failed", err.Error(), cAmber)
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
			err = internalapp.Login(cfg)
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
		Location:     "Lusaka, Zambia",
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
