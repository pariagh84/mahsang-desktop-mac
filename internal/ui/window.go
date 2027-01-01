package ui

import (
	"fmt"
	"net/url"
	"sort"
	"time"

	fyne "fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"mahsang/internal/model"
)

func (a *App) buildContent() fyne.CanvasObject {
	// Top panel: the M button and what is going on, beside the artwork.
	backdrop, art := &canvas.Image{FillMode: canvas.ImageFillStretch}, &canvas.Image{FillMode: canvas.ImageFillContain}
	a.mBtn = newMButton(a.onMain)
	a.title, a.clock = newText(19, true), newText(13, false)
	a.title.Alignment, a.clock.Alignment = fyne.TextAlignCenter, fyne.TextAlignCenter
	a.status = widget.NewLabelWithStyle("Press M to connect.", fyne.TextAlignCenter, fyne.TextStyle{})
	a.status.Wrapping = fyne.TextWrapWord
	controls := container.New(layout.NewCustomPaddedVBoxLayout(0), container.NewCenter(a.mBtn), pad(6, 0, 0, 0, a.title), a.status, a.clock)
	a.menuBtn = newToolIcon(theme.MoreVerticalIcon(), a.showMenu)
	tools := container.NewHBox(newToolIcon(theme.ContentAddIcon(), a.onAddClipboard), a.menuBtn)
	hero := newThemed(container.New(heroLayout{}, backdrop, art, controls, tools), func() {
		s := scenes()[0]
		if isDark() {
			s = scenes()[1]
		}
		backdrop.Image, art.Image = s.backdrop, s.art
		a.title.Color, a.clock.Color = theme.Color(theme.ColorNameForeground), theme.Color(theme.ColorNameForeground)
		a.mBtn.tint(a.tunnel != nil)
	})

	// List header: which servers to show, and the button that finds more.
	size := fyne.NewSize(60, 32)
	a.workTab = newPill("", size, func() { a.showAll = false; a.rebuildView() })
	a.allTab = newPill("", size, func() { a.showAll = true; a.rebuildView() })
	a.findBtn = newPill("Find servers", fyne.NewSize(116, 32), a.onFind)
	a.tabs = newThemed(pad(12, 8, 12, 12, container.NewHBox(a.workTab, a.allTab, layout.NewSpacer(), a.findBtn)), func() {
		for tab, on := range map[*pill]bool{a.workTab: !a.showAll, a.allTab: a.showAll} {
			if on {
				tab.color(colorFaint, theme.ColorNameForeground)
			} else {
				tab.color("", colorMuted)
			}
		}
		a.findBtn.color(colorStrong, colorOnStrong)
	})

	a.list = widget.NewList(a.rowCount, a.rowTemplate, a.rowUpdate)
	a.list.HideSeparators = true
	a.list.OnSelected = func(id widget.ListItemID) {
		// The selection is ours (a.selected): the list tracks row numbers, which
		// change whenever results re-sort it.
		a.list.Unselect(id)
		if id >= 0 && id < len(a.view) {
			a.pick(a.view[id])
		}
	}

	a.emptyTitle = widget.NewLabelWithStyle("", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	a.emptyText = widget.NewLabelWithStyle("", fyne.TextAlignCenter, fyne.TextStyle{})
	a.emptyText.Wrapping = fyne.TextWrapWord
	a.empty = container.NewVBox(layout.NewSpacer(), a.emptyTitle, pad(0, 0, 50, 50, a.emptyText), layout.NewSpacer(), layout.NewSpacer())

	a.win.Canvas().AddShortcut(&fyne.ShortcutPaste{}, func(fyne.Shortcut) { a.onAddClipboard() })
	content := container.New(layout.NewCustomPaddedLayout(-4, -4, -4, -4), container.NewBorder(
		container.New(layout.NewCustomPaddedVBoxLayout(0), hero, a.tabs), nil, nil, nil, container.NewStack(a.list, a.empty)))
	a.rebuildView()
	return content
}

// refresh brings every control in line with the app's state.
func (a *App) refresh() {
	on := a.tunnel != nil
	switch {
	case a.task != "":
		a.title.Text = a.task
	case on:
		a.title.Text = "Connected"
	default:
		a.title.Text = "Not connected"
	}
	a.title.Refresh()
	a.updateClock()
	a.mBtn.tint(on)
	if a.task == "" {
		a.mBtn.idle()
	}

	working := 0
	for _, c := range a.all {
		if c.PingMs >= 0 {
			working++
		}
	}
	a.workTab.text.Text = fmt.Sprintf("Working %d", working)
	a.allTab.text.Text = fmt.Sprintf("All %d", len(a.all))
	a.workTab.Hidden, a.allTab.Hidden = len(a.all) == 0, len(a.all) == 0
	a.findBtn.text.Text = "Find servers"
	if a.cancel != nil {
		a.findBtn.text.Text = "Stop"
	}
	a.tabs.Refresh()

	a.empty.Hidden = len(a.view) > 0
	switch {
	case len(a.all) == 0:
		a.emptyTitle.SetText("No servers yet")
		a.emptyText.SetText("Press M. MahsaNG looks for free servers, tests them and connects to the fastest one.")
	case a.filter != "":
		a.emptyTitle.SetText("Nothing from " + a.filter)
		a.emptyText.SetText("Choose another source in the ⋮ menu.")
	default:
		a.emptyTitle.SetText("No working servers")
		a.emptyText.SetText("Press Find servers to look for new ones.")
	}
	a.empty.Refresh()
	a.list.Refresh()
}

// updateClock shows the connected server and for how long it has been up.
func (a *App) updateClock() {
	a.clock.Text = "" // keeps its space, so the button does not move
	if a.tunnel != nil {
		s := int(time.Since(a.since).Seconds())
		a.clock.Text = fmt.Sprintf("%s · %d:%02d", a.connName, s/60, s%60)
		if s >= 3600 {
			a.clock.Text = fmt.Sprintf("%s · %d:%02d:%02d", a.connName, s/3600, s/60%60, s%60)
		}
	}
	a.clock.Refresh()
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// --- list -------------------------------------------------------------------

func (a *App) pick(gi int) {
	a.selected = gi
	if a.tunnel == nil && a.task == "" {
		_, title, _ := describe(a.all[gi])
		a.setStatus("Press M to use " + shorten(title, 24) + ".")
	}
	a.list.Refresh()
}

// rebuildView lists the servers to show, best first: working ones by speed, then
// serverless, untested and failed ones.
func (a *App) rebuildView() {
	rank := func(c model.Config) int {
		switch {
		case c.PingMs >= 0:
			return 0
		case c.IsServerless():
			return 1
		case c.PingMs == model.PingFailed:
			return 3
		}
		return 2
	}
	a.view = a.view[:0]
	for i, c := range a.all {
		if (a.filter == "" || c.Provider == a.filter) && (a.showAll || c.PingMs >= 0) {
			a.view = append(a.view, i)
		}
	}
	sort.SliceStable(a.view, func(i, j int) bool {
		x, y := a.all[a.view[i]], a.all[a.view[j]]
		if rx, ry := rank(x), rank(y); rx != ry {
			return rx < ry
		}
		return x.PingMs >= 0 && x.PingMs < y.PingMs
	})
	a.refresh()
}

// showBestTab shows the working servers if there are any, otherwise all of them.
func (a *App) showBestTab() {
	a.showAll = true
	for _, c := range a.all {
		if c.PingMs >= 0 {
			a.showAll = false
		}
	}
	a.rebuildView()
}

func (a *App) rowCount() int { return len(a.view) }

func (a *App) rowTemplate() fyne.CanvasObject { return newConfigRow() }

func (a *App) rowUpdate(id widget.ListItemID, obj fyne.CanvasObject) {
	if id < 0 || id >= len(a.view) {
		return
	}
	gi := a.view[id]
	if gi < 0 || gi >= len(a.all) {
		return // view briefly out of sync with all; next Refresh fixes it
	}
	c := a.all[gi]
	row := obj.(*configRow)
	flag, title, sub := describe(c)
	row.flag.Text = flag
	row.name.SetText(title)
	row.sub.SetText(sub)
	row.ping.Text, row.level, row.tone = quality(c.PingMs, c.LastVerdict)
	row.selected, row.connected = gi == a.selected, gi == a.connected
	if row.connected {
		row.ping.Text, row.tone = "Connected", colorOnTint
	}
	row.connect.text.Text = "Connect"
	if a.tunnel != nil {
		row.connect.text.Text = "Switch"
	}
	row.connect.onTap = func() { a.switchTo(gi) }
	row.Refresh()
}

// quality describes a test result: a short text, 0 to 4 signal bars and a colour.
func quality(ms int64, v model.Verdict) (string, int, fyne.ThemeColorName) {
	switch {
	case ms == model.PingUntested:
		return "Not tested", 0, colorMuted
	case ms == model.PingAvailable:
		return "Ready", 0, colorGood
	case ms < 0:
		switch v {
		case model.VerdictReset, model.VerdictBlockPage:
			return "Blocked", 0, colorPoor
		case model.VerdictThrottled:
			return "Cut off", 0, colorPoor
		case model.VerdictProxyError:
			return "Not supported", 0, colorMuted
		}
		return "No reply", 0, colorPoor
	case ms < 400:
		return fmt.Sprintf("%d ms", ms), 4, colorGood
	case ms < 800:
		return fmt.Sprintf("%d ms", ms), 3, colorGood
	case ms < 2000:
		return fmt.Sprintf("%d ms", ms), 2, colorFair
	}
	return fmt.Sprintf("%d ms", ms), 1, colorPoor
}

// --- menus and dialogs ------------------------------------------------------

func (a *App) openURL(raw string) {
	if u, err := url.Parse(raw); err == nil {
		_ = a.fyneApp.OpenURL(u)
	}
}

func (a *App) showMenu() {
	menu := widget.NewPopUpMenu(a.menu(), a.win.Canvas())
	pos := a.fyneApp.Driver().AbsolutePositionForObject(a.menuBtn)
	menu.ShowAtPosition(fyne.NewPos(a.win.Canvas().Size().Width-menu.MinSize().Width-8, pos.Y+a.menuBtn.Size().Height))
}

func (a *App) menu() *fyne.Menu {
	item := func(text string, enabled bool, do func()) *fyne.MenuItem {
		i := fyne.NewMenuItem(text, do)
		i.Disabled = !enabled
		return i
	}
	idle, any := a.task == "", len(a.all) > 0

	sources := item("Show servers from", any, nil)
	sources.ChildMenu = fyne.NewMenu("")
	add := func(text, name string) {
		i := fyne.NewMenuItem(text, func() { a.filter, a.selected = name, -1; a.rebuildView() })
		i.Checked = a.filter == name
		sources.ChildMenu.Items = append(sources.ChildMenu.Items, i)
	}
	add("Every source", "")
	seen := map[string]bool{"": true}
	for _, c := range a.all {
		if !seen[c.Provider] {
			seen[c.Provider] = true
			add(c.Provider, c.Provider)
		}
	}

	whole := item("Cover every app on this Mac", idle, a.toggleWholeMac)
	whole.Checked = a.wholeMac()

	return fyne.NewMenu("",
		item("Add servers from clipboard", idle, a.onAddClipboard),
		item("Test all servers again", idle && any, a.onTest),
		item("Speed test", idle && (a.selected >= 0 || a.connected >= 0), a.onSpeedTest),
		sources,
		whole,
		fyne.NewMenuItemSeparator(),
		item("Remove failed servers", idle && any, a.onDeleteInvalid),
		item("Delete all servers…", idle && any, a.onDeleteAll),
		fyne.NewMenuItemSeparator(),
		item("Mahsa channel on Telegram", true, func() { a.openURL("https://t.me/mahsa_net") }),
		item("About", true, a.showAbout),
	)
}

func (a *App) showAbout() {
	link := func(text, raw string) fyne.CanvasObject {
		u, _ := url.Parse(raw)
		return widget.NewHyperlink(text, u)
	}
	about := widget.NewLabel("This is an unofficial Mac version of MahsaNG. It uses free public servers run by strangers, not Mahsa's own, so avoid anything sensitive.\n\n" +
		"Every app on this Mac is covered, which is why macOS asks for your password. You can turn that off in the menu; then only apps that follow the Mac's proxy settings are covered.")
	about.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustom("About MahsaNG", "Close", container.NewVBox(about,
		link("Artwork and design: MahsaNG", "https://github.com/GFW-knocker/MahsaNG"),
		link("Desktop app: MATOK", "https://github.com/bhdrnmatin/MahsaNG_Desktop"),
		link("MATOK on Telegram: @mat_bh", "https://t.me/mat_bh"),
	), a.win)
	d.Resize(fyne.NewSize(400, 360))
	d.Show()
}
