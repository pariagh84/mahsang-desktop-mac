// Package ui is the Fyne desktop front-end for the MahsaNG Go port. It renders
// the main page (config list + GET CONFIG / TEST / SORT / filter / connect) and
// wires every action to the already-verified engine in internal/core, provider,
// tester and parser.
//
// Data model: a.all is the single source of truth. a.view holds the indices
// into a.all that are currently shown (after the provider filter), in display
// order (re-ordered by SORT). All mutation of a.all/a.view happens on the Fyne
// main goroutine; background work marshals back via fyne.Do.
package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"log"
	"net"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	fyne "fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"mahsang/internal/core"
	"mahsang/internal/model"
	"mahsang/internal/parser"
	"mahsang/internal/provider"
	"mahsang/internal/store"
	"mahsang/internal/sysproxy"
	"mahsang/internal/tester"
	"mahsang/internal/tun"
)

const (
	socksPort  = 10809
	maxServers = 100 // GET CONFIG caps the list to this many, spread across providers
	// testTargetGood is how many working servers TEST ALL looks for before it
	// stops probing the rest, so finding a few live servers does not wait out the
	// whole dead tail's timeouts.
	testTargetGood = 10
)

// failedTTL is how long a config that TEST marked failed is remembered and
// skipped by GET CONFIG, so known-bad configs are not re-downloaded and
// re-tested every fetch. Kept short because Iran's blocking is time-variable: a
// config dead today may recover, so the memory expires rather than blocklisting
// forever.
const failedTTL = 24 * time.Hour

// App holds the running UI state.
type App struct {
	fyneApp fyne.App
	win     fyne.Window

	providers []provider.Provider

	all  []model.Config // master list
	view []int          // indices into all, in display order

	list    *widget.List
	status  *widget.Label
	connBtn *fab
	testBtn *pressable
	menuBtn *pressable
	subBtn  *pressable
	subText *canvas.Text

	filter    string // provider to show; "" = all
	selected  int    // index into all, or -1
	connected int    // index into all of the connected config, or -1

	tunnel *core.Tunnel
	// sys is set on macOS when running as a normal user: Connect then uses the
	// system proxy instead of a TUN device, which would need root.
	sys    *sysproxy.Manager
	busy   bool // a fetch/test is running
	cancel context.CancelFunc

	// failed remembers link -> last failure time; GET CONFIG skips links failed
	// within failedTTL so known-bad configs are not re-fetched and re-tested.
	failed map[string]time.Time
}

// New builds the application and its window.
func New() *App {
	a := &App{
		fyneApp:   app.NewWithID("net.mahsang.desktop"),
		providers: provider.Builtins(),
		selected:  -1,
		connected: -1,
		failed:    map[string]time.Time{},
	}
	a.fyneApp.Settings().SetTheme(newLook())
	a.win = a.fyneApp.NewWindow("MahsaNG")
	a.win.Resize(fyne.NewSize(460, 780))
	a.win.SetContent(a.buildContent())
	a.win.SetOnClosed(func() {
		if a.cancel != nil {
			a.cancel() // stop an in-flight TEST ALL
		}
		a.persist() // catch-all; mutations also save as they happen
		// Don't leave the system routed through a dead tunnel on exit.
		a.restoreProxy()
		_ = tun.Stop()
		if a.tunnel != nil {
			a.tunnel.Close()
		}
	})

	a.setupSystemProxy()

	// Restore the previous session's list (with ping results) so the app is
	// usable immediately instead of starting empty.
	if saved, err := store.Load(); err == nil && len(saved) > 0 {
		a.all = saved
		a.rebuildView()
		a.setStatus(fmt.Sprintf("Loaded %d saved configs.", len(saved)))
	}
	if f, err := store.LoadFailed(); err == nil {
		a.failed = f
		a.pruneFailed() // drop entries past failedTTL so the set stays bounded
	}
	return a
}

// setupSystemProxy selects system-proxy mode where it applies and undoes any
// proxy settings left behind by a session that did not exit cleanly.
func (a *App) setupSystemProxy() {
	if runtime.GOOS != "darwin" || tun.Elevated() {
		return
	}
	dir, err := store.Dir()
	if err != nil {
		log.Printf("[sysproxy] no data directory: %v", err)
		return
	}
	a.sys = sysproxy.New(dir)
	a.restoreProxy()
	// Cmd+Q and logout do not always close the window first.
	a.fyneApp.Lifecycle().SetOnStopped(a.restoreProxy)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-sig
		if err := a.sys.Restore(); err != nil {
			log.Printf("[sysproxy] restore failed: %v", err)
		}
		os.Exit(0)
	}()
}

// restoreProxy puts the user's own proxy settings back. Safe to call repeatedly.
func (a *App) restoreProxy() {
	if a.sys == nil {
		return
	}
	if err := a.sys.Restore(); err != nil {
		log.Printf("[sysproxy] restore failed: %v", err)
		a.setStatus("Could not restore proxy settings. Turn them off in System Settings > Network > Details > Proxies.")
	}
}

// Run shows the window and blocks until it closes.
func (a *App) Run() { a.win.ShowAndRun() }

// --- layout -----------------------------------------------------------------

func (a *App) buildContent() fyne.CanvasObject {
	bar := func(c color.Color, content fyne.CanvasObject) fyne.CanvasObject {
		return container.NewStack(canvas.NewRectangle(c), content)
	}

	title := canvas.NewText("MahsaNG", color.White)
	title.TextSize = 20
	title.TextStyle.Bold = true
	a.menuBtn = newToolIcon(theme.MoreVerticalIcon(), a.showMenu)
	tools := container.NewHBox(newToolIcon(theme.ContentAddIcon(), a.onAddClipboard), a.menuBtn)
	toolbar := bar(colToolbar, container.NewBorder(nil, nil,
		container.New(layout.NewCustomPaddedLayout(0, 0, 16, 0), container.NewCenter(title)), tools))

	channel := canvas.NewText("https://t.me/mahsa_net", colStripLink)
	channel.TextSize = 13
	note := canvas.NewText("Unofficial Mac port", colStripText)
	note.TextSize = 12
	strip := bar(colStrip, container.New(layout.NewCustomPaddedLayout(8, 8, 16, 16), container.NewHBox(
		newPressable(channel, fyne.Size{}, 0, func() { a.openURL("https://t.me/mahsa_net") }), layout.NewSpacer(), note)))

	a.list = widget.NewList(a.rowCount, a.rowTemplate, a.rowUpdate)
	a.list.HideSeparators = true
	a.list.OnSelected = func(id widget.ListItemID) {
		if id >= 0 && id < len(a.view) {
			a.selected = a.view[id]
			a.list.Refresh()
		}
	}
	a.list.OnUnselected = func(widget.ListItemID) { a.selected = -1; a.list.Refresh() }

	getBtn, _ := newTint("GET CONFIG", 0xF1F1FF, 0x1565C0, a.onGetConfig)
	a.testBtn, _ = newTint("TEST", 0xFFF1F1, 0xC11E1E, a.onTest)
	sortBtn, _ := newTint("SORT", 0xF1FFF1, 0x2F6D06, a.onSort)
	a.subBtn, a.subText = newTint("All", 0xE1E1F1, 0x6C22A6, a.showFilter)
	toolbox := bar(colToolbox, container.New(layout.NewCustomPaddedLayout(7, 7, 8, 8),
		container.NewBorder(nil, nil, container.NewHBox(
			container.New(layout.NewGridWrapLayout(fyne.NewSize(112, 36)), getBtn), a.testBtn, sortBtn), nil, a.subBtn)))

	a.connBtn = newFab(a.onConnectToggle)
	a.status = widget.NewLabel("Not connected. Press GET CONFIG to start.")
	// Wrap long status text (e.g. the TEST result breakdown) instead of letting
	// it dictate a wider minimum size, which would grow the window.
	a.status.Wrapping = fyne.TextWrapWord
	statusText := container.NewThemeOverride(container.NewVBox(layout.NewSpacer(), a.status, layout.NewSpacer()), onDark{newLook()})
	statusBar := bar(colToolbar, container.New(layout.NewCustomPaddedLayout(8, 8, 8, 16),
		container.NewBorder(nil, nil, nil, container.NewCenter(a.connBtn), statusText)))

	flush := layout.NewCustomPaddedVBoxLayout(0)
	return container.New(layout.NewCustomPaddedLayout(-4, -4, -4, -4), container.NewBorder(
		container.New(flush, toolbar, strip), container.New(flush, toolbox, statusBar), nil, nil, a.list))
}

func (a *App) openURL(raw string) {
	if u, err := url.Parse(raw); err == nil {
		_ = a.fyneApp.OpenURL(u)
	}
}

// popUp opens a menu just below or above the button that owns it.
func (a *App) popUp(m *fyne.Menu, from *pressable, above bool) {
	menu := widget.NewPopUpMenu(m, a.win.Canvas())
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(from)
	pos.X = min(pos.X, a.win.Canvas().Size().Width-menu.MinSize().Width-4)
	if above {
		pos.Y -= menu.MinSize().Height
	} else {
		pos.Y += from.Size().Height
	}
	menu.ShowAtPosition(pos)
}

func (a *App) showMenu() {
	a.popUp(fyne.NewMenu("",
		fyne.NewMenuItem("Import config from clipboard", a.onAddClipboard),
		fyne.NewMenuItem("Speed test selected", a.onSpeedTest),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Delete invalid configs", a.onDeleteInvalid),
		fyne.NewMenuItem("Delete all configs", a.onDeleteAll),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("About", a.showAbout),
	), a.menuBtn, false)
}

// showFilter lists the sources present, like the original's subscription filter.
func (a *App) showFilter() {
	set := func(name string) func() {
		return func() {
			a.filter = name
			a.subText.Text = name
			if name == "" {
				a.subText.Text = "All"
			}
			a.subText.Refresh()
			a.list.UnselectAll()
			a.rebuildView()
		}
	}
	items := []*fyne.MenuItem{fyne.NewMenuItem("All", set(""))}
	seen := map[string]bool{"": true}
	for _, c := range a.all {
		if !seen[c.Provider] {
			seen[c.Provider] = true
			items = append(items, fyne.NewMenuItem(c.Provider, set(c.Provider)))
		}
	}
	a.popUp(fyne.NewMenu("", items...), a.subBtn, true)
}

func (a *App) showAbout() {
	link := func(text, raw string) fyne.CanvasObject {
		u, _ := url.Parse(raw)
		return widget.NewHyperlink(text, u)
	}
	dialog.ShowCustom("About", "Close", container.NewVBox(
		widget.NewLabel("Unofficial Mac version of MahsaNG.\nIt does not include Mahsa's own servers."),
		link("Artwork and design: MahsaNG", "https://github.com/GFW-knocker/MahsaNG"),
		link("Desktop port: MATOK", "https://github.com/bhdrnmatin/MahsaNG_Desktop"),
		link("MATOK on Telegram: @mat_bh", "https://t.me/mat_bh"),
	), a.win)
}

// --- list rows --------------------------------------------------------------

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
	row.name.SetText(c.Name)
	row.prov.Text = c.Provider
	row.typ.Text = c.Protocol
	if c.Fragment {
		row.typ.Text += " ✂" // server needs TLS-ClientHello fragmentation
	}
	row.sub.Text = transportClass(c.Outbound)
	if c.IsServerless() {
		row.sub.Text = "no server needed"
	}
	row.ping.Text, row.ping.Color = pingLabel(c.PingMs, c.LastVerdict)
	switch gi {
	case a.connected:
		row.bar.FillColor = colPing
	case a.selected:
		row.bar.FillColor = theme.Color(theme.ColorNamePrimary)
	default:
		row.bar.FillColor = color.Transparent
	}
	row.Refresh()
}

func pingLabel(ms int64, v model.Verdict) (string, color.Color) {
	switch {
	case ms == model.PingUntested:
		return "—", color.Gray{Y: 0x88}
	case ms == model.PingAvailable: // serverless: not probed, always available
		return "available", colPing
	case ms < 0: // PingFailed: show *why* it failed, not a useless -1ms
		return verdictLabel(v)
	case ms < 800:
		return fmt.Sprintf("%dms", ms), colPing
	case ms < 2000:
		return fmt.Sprintf("%dms", ms), color.NRGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 0xff} // orange
	default:
		return fmt.Sprintf("%dms", ms), color.NRGBA{R: 0xef, G: 0x44, B: 0x44, A: 0xff} // red
	}
}

// verdictLabel renders a failed probe's verdict: a short word naming the
// censorship mechanism, coloured to set network filtering (red/orange/purple)
// apart from a local config fault (gray).
func verdictLabel(v model.Verdict) (string, color.Color) {
	red := color.NRGBA{R: 0xef, G: 0x44, B: 0x44, A: 0xff}
	switch v {
	case model.VerdictReset:
		return "reset", red
	case model.VerdictTimeout:
		return "timeout", color.NRGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 0xff} // orange
	case model.VerdictThrottled:
		return "throttled", color.NRGBA{R: 0xea, G: 0xb3, B: 0x08, A: 0xff} // amber
	case model.VerdictBlockPage:
		return "blocked", color.NRGBA{R: 0xa1, G: 0x55, B: 0xf5, A: 0xff} // purple
	case model.VerdictProxyError:
		return "bad cfg", color.Gray{Y: 0x99}
	default:
		return "fail", red
	}
}

// --- actions ----------------------------------------------------------------

func (a *App) onGetConfig() {
	if a.busy {
		return
	}
	a.setBusy(true)
	a.setStatus("Fetching configs…")
	// Remember the connected server's link so its green marker survives the
	// list refresh if it happens to be fetched again (the tunnel keeps running
	// regardless).
	connectedLink := ""
	if a.connected >= 0 {
		connectedLink = a.all[a.connected].Link
	}
	go func() {
		ctx := context.Background()
		// Over-fetch, then keep only TCP-reachable servers: most free configs
		// are dead, and the cheap dial filter means the maxServers slots that
		// get the expensive TEST ALL probe are all plausible candidates.
		fetched := provider.Collect(ctx, a.providers, maxServers*6)
		fyne.Do(func() {
			a.setStatus(fmt.Sprintf("Checking %d configs for reachability…", len(fetched)))
		})
		fetched = tester.FilterAlive(ctx, fetched)
		fyne.Do(func() {
			// Serverless configs can't go dead, so they're pinned to the top and
			// always kept — exempt from the failed-skip and the cap. The scrape
			// configs follow: existing working/untested ones, then newly fetched
			// ones (deduped) up to the cap.
			var serverless []model.Config
			rest := fetched[:0:0]
			for _, c := range fetched {
				if c.IsServerless() {
					serverless = append(serverless, c)
				} else {
					rest = append(rest, c)
				}
			}

			kept := make([]model.Config, 0, len(a.all)+len(serverless))
			seen := make(map[string]struct{})
			for _, c := range serverless {
				if _, dup := seen[c.Link]; dup {
					continue
				}
				kept = append(kept, c)
				seen[c.Link] = struct{}{}
			}
			for _, c := range a.all {
				if c.PingMs == model.PingFailed {
					continue
				}
				if _, dup := seen[c.Link]; dup {
					continue // already pinned (a fresh serverless copy)
				}
				kept = append(kept, c)
				seen[c.Link] = struct{}{}
			}
			added := 0
			skipped := 0
			for _, c := range rest {
				if len(kept) >= maxServers {
					break
				}
				if _, dup := seen[c.Link]; dup {
					continue
				}
				if a.isFailedRecently(c.Link) {
					skipped++ // tested-failed within failedTTL; don't re-test it
					continue
				}
				kept = append(kept, c)
				seen[c.Link] = struct{}{}
				added++
			}
			a.all = kept
			a.rebuildView()
			a.list.UnselectAll()
			a.selected = -1
			a.connected = indexOfLink(a.all, connectedLink)
			a.setBusy(false)
			a.persist()
			if len(a.all) == 0 {
				a.setStatus("No configs returned. Check provider/network.")
			} else {
				skipNote := ""
				if skipped > 0 {
					skipNote = fmt.Sprintf(" (skipped %d recently-failed)", skipped)
				}
				a.setStatus(fmt.Sprintf("Added %d new, %d total%s. Press TEST.", added, len(a.all), skipNote))
			}
		})
	}()
}

// onAddClipboard reads the clipboard and adds any config links it finds —
// a single share link, several newline-separated links, or a base64
// subscription blob (handled by provider.ExtractLinks). Duplicates of configs
// already in the list are skipped.
func (a *App) onAddClipboard() {
	if a.busy {
		return // a running TEST ALL holds index snapshots into a.all
	}
	text := a.fyneApp.Clipboard().Content()
	if strings.TrimSpace(text) == "" {
		a.setStatus("Clipboard is empty.")
		return
	}
	links := provider.ExtractLinks([]byte(text))
	if len(links) == 0 {
		a.setStatus("No config links found in clipboard.")
		return
	}
	existing := make(map[string]struct{}, len(a.all))
	for _, c := range a.all {
		existing[c.Link] = struct{}{}
	}
	added := 0
	for _, l := range links {
		if _, dup := existing[l]; dup {
			continue
		}
		c, err := parser.Parse(l)
		if err != nil {
			continue
		}
		c.Provider = "Clipboard"
		a.all = append(a.all, c)
		existing[l] = struct{}{}
		added++
	}
	a.rebuildView()
	if added == 0 {
		a.setStatus("No new configs added (duplicates or unsupported).")
	} else {
		a.persist()
		a.setStatus(fmt.Sprintf("Added %d config(s) from clipboard.", added))
	}
}

func (a *App) onTest() {
	if a.busy || len(a.view) == 0 {
		return
	}
	a.setBusy(true)
	a.testBtn.Disable() // visual cue it's running; stops repeat clicks
	// Serverless configs are never probed (always "available"); exclude them so
	// the strict probe can't false-fail them and the progress count stays honest.
	idxs := make([]int, 0, len(a.view))
	for _, gi := range a.view {
		if !a.all[gi].IsServerless() {
			idxs = append(idxs, gi)
		}
	}
	a.setStatus(fmt.Sprintf("Testing… 0/%d probed", len(idxs)))
	testConfigs := make([]model.Config, len(idxs))
	for i, gi := range idxs {
		testConfigs[i] = a.all[gi]
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	total := len(testConfigs)
	done := 0
	good := 0
	verdicts := map[model.Verdict]int{}    // failure mix, for the final breakdown
	cdnVerdicts := map[model.Verdict]int{} // of which were CDN-frontable transports

	go func() {
		tester.TestAll(ctx, testConfigs, testTargetGood, func(r tester.Result) {
			gi := idxs[r.Index]
			fyne.Do(func() {
				a.all[gi].PingMs = r.PingMs
				a.all[gi].LastVerdict = r.Verdict
				a.all[gi].Fragment = r.Fragment
				done++
				verdicts[r.Verdict]++
				if transportClass(a.all[gi].Outbound) == "CDN" {
					cdnVerdicts[r.Verdict]++
				}
				if r.Verdict == model.VerdictOK {
					good++
					delete(a.failed, a.all[gi].Link) // recovered: forget past failure
				} else {
					a.failed[a.all[gi].Link] = time.Now() // remember so GET CONFIG skips it
				}
				// Status updates every result (cheap label); the heavier list
				// redraw stays throttled so a big batch doesn't thrash.
				a.setStatus(fmt.Sprintf("Testing… %d working, %d/%d probed", good, done, total))
				if done%8 == 0 {
					a.list.Refresh()
				}
			})
		})
		fyne.Do(func() {
			cancel() // release the context now that all workers are done
			a.cancel = nil
			a.setBusy(false)
			a.testBtn.Enable()
			a.persist() // ping results are worth keeping across runs
			a.pruneFailed()
			_ = store.SaveFailed(a.failed) // best-effort; remembers failures for GET CONFIG
			a.list.Refresh()
			// Show why the rest failed (reset vs timeout vs blocked), plus how
			// many resets/working are CDN-frontable — together they point at the
			// lever that would raise yield (CDN resets -> clean-IP scanning;
			// direct resets -> better providers). See memory note
			// config-testing-false-positives.
			a.setStatus(fmt.Sprintf("Found %d working%s (probed %d/%d) — reset %d/%d CDN, working %d/%d CDN. Press SORT.",
				good, verdictBreakdown(verdicts), done, total,
				cdnVerdicts[model.VerdictReset], verdicts[model.VerdictReset],
				cdnVerdicts[model.VerdictOK], verdicts[model.VerdictOK]))
		})
	}()
}

// transportClass labels a config by how it's reachable, for the TEST diagnostic:
// "CDN" for ws/grpc/http transports (Cloudflare-frontable — the configs clean-IP
// scanning could rescue), "direct" for tcp (incl. reality). Unparseable → direct.
func transportClass(outbound []byte) string {
	var o struct {
		StreamSettings struct {
			Network string `json:"network"`
		} `json:"streamSettings"`
	}
	if err := json.Unmarshal(outbound, &o); err != nil {
		return "direct"
	}
	switch o.StreamSettings.Network {
	case "ws", "grpc", "http", "httpupgrade", "h2", "xhttp":
		return "CDN"
	default:
		return "direct"
	}
}

// verdictBreakdown renders the non-OK verdict tally as " · 71 timeout · 22 reset
// · 5 blocked · 3 bad cfg", omitting any category with no hits. Empty string if
// there were no failures.
func verdictBreakdown(v map[model.Verdict]int) string {
	var b strings.Builder
	for _, c := range []struct {
		verdict model.Verdict
		label   string
	}{
		{model.VerdictTimeout, "timeout"},
		{model.VerdictReset, "reset"},
		{model.VerdictThrottled, "throttled"},
		{model.VerdictBlockPage, "blocked"},
		{model.VerdictProxyError, "bad cfg"},
	} {
		if n := v[c.verdict]; n > 0 {
			fmt.Fprintf(&b, " · %d %s", n, c.label)
		}
	}
	return b.String()
}

// onDeleteInvalid removes configs that were tested and returned no result
// (PingMs == PingFailed). Untested configs are kept. The connected server's
// green marker is preserved by re-mapping its index.
func (a *App) onDeleteInvalid() {
	if a.busy {
		return
	}
	connectedLink := ""
	if a.connected >= 0 {
		connectedLink = a.all[a.connected].Link
	}
	kept := make([]model.Config, 0, len(a.all))
	removed := 0
	for _, c := range a.all {
		if c.PingMs == model.PingFailed {
			removed++
			continue
		}
		kept = append(kept, c)
	}
	a.all = kept
	a.connected = indexOfLink(a.all, connectedLink)
	a.selected = -1
	a.rebuildView() // resync a.view to the new a.all BEFORE any refresh
	a.list.UnselectAll()
	if removed == 0 {
		a.setStatus("No invalid configs to remove (run TEST first).")
	} else {
		a.persist()
		a.setStatus(fmt.Sprintf("Removed %d invalid config(s).", removed))
	}
}

// onDeleteAll clears the entire list, including working configs — the only way
// to drop ones TEST marked good. It is guarded by a confirm dialog because it
// can't be undone. An active tunnel keeps running; Disconnect still works.
func (a *App) onDeleteAll() {
	if a.busy {
		return // a running TEST ALL holds index snapshots into a.all
	}
	if len(a.all) == 0 {
		a.setStatus("Nothing to delete.")
		return
	}
	dialog.ShowConfirm("Delete all configs?",
		fmt.Sprintf("Remove all %d configs, including working ones? This can't be undone.", len(a.all)),
		func(confirmed bool) {
			if !confirmed {
				return
			}
			a.all = nil
			a.selected = -1
			a.connected = -1
			a.rebuildView()
			a.list.UnselectAll()
			a.persist()
			a.setStatus("Deleted all configs. Press GET CONFIG.")
		}, a.win)
}

func (a *App) onSort() {
	if a.busy {
		return
	}
	sort.SliceStable(a.view, func(i, j int) bool {
		ai, bi := a.all[a.view[i]].PingMs, a.all[a.view[j]].PingMs
		if ai < 0 {
			return false
		}
		if bi < 0 {
			return true
		}
		return ai < bi
	})
	a.list.UnselectAll()
	a.selected = -1
	a.list.Refresh()
	a.setStatus("Sorted by ping (fastest first).")
}

// onSpeedTest measures download throughput through the selected config (or the
// connected one if nothing is selected) — a single-server check, not the whole
// list. Result is shown in the status line.
func (a *App) onSpeedTest() {
	if a.busy {
		return
	}
	target := a.selected
	if target < 0 {
		target = a.connected
	}
	if target < 0 {
		a.setStatus("Select a config first, then Speed Test.")
		return
	}
	c := a.all[target]
	a.setBusy(true)
	a.setStatus("Speed testing " + c.Name + " …")
	go func() {
		var (
			mbps float64
			n    int64
			err  error
		)
		if c.IsServerless() {
			mbps, n, err = core.MeasureSpeedFull(context.Background(), c.RawConfig, 10*time.Second)
		} else {
			mbps, n, err = core.MeasureSpeed(context.Background(), c.Outbound, 10*time.Second, c.Fragment)
		}
		fyne.Do(func() {
			a.setBusy(false)
			if err != nil {
				a.setStatus("Speed test failed: " + err.Error())
				return
			}
			a.setStatus(fmt.Sprintf("Speed: %.1f Mbps (%.1f MB downloaded) — %s",
				mbps, float64(n)/(1<<20), c.Name))
		})
	}()
}

// onConnectToggle connects/disconnects. Connecting starts the tunnel and then
// brings up system-wide TUN routing, so ALL OS traffic goes through the selected
// server. This needs root (creating a TUN device + editing the route table).
func (a *App) onConnectToggle() {
	if a.tunnel != nil {
		a.setStatus("Disconnected.")
		a.restoreProxy() // replaces the status if it fails
		_ = tun.Stop()   // restore routing before the proxy dies
		a.tunnel.Close()
		a.tunnel = nil
		a.connected = -1
		a.connBtn.SetOn(false)
		a.list.Refresh()
		return
	}
	if a.busy {
		return // a connect attempt or test is already in flight
	}
	if a.selected < 0 {
		a.setStatus("Select a config first, then press M to connect.")
		return
	}
	target := a.selected
	c := a.all[target]
	if a.sys != nil {
		a.connectSystemProxy(target, c)
		return
	}
	// Serverless configs egress entirely "direct" (no proxy server), so system
	// TUN routing would loop every connection back through the tunnel. For now
	// they connect as a local SOCKS/HTTP proxy only (no TUN, no root needed).
	if c.IsServerless() {
		a.connectServerless(target, c)
		return
	}
	if !tun.Elevated() {
		a.setStatus("System-wide connect needs admin rights — run as root/Administrator.")
		return
	}
	a.setBusy(true)
	a.setStatus("Connecting…")
	go func() {
		log.Printf("[connect] starting tunnel for %q (protocol=%s fragment=%v)", c.Name, c.Protocol, c.Fragment)
		t, err := core.StartTunnel(c.Outbound, socksPort, c.Fragment)
		if err != nil {
			log.Printf("[connect] StartTunnel failed: %v", err)
			fyne.Do(func() {
				a.setBusy(false)
				a.setStatus("Connect failed: " + err.Error())
			})
			return
		}
		// Resolve the server's IP(s) (before TUN takes over DNS) to exclude
		// them from the tunnel and avoid a routing loop.
		var ips []string
		if host, e := core.OutboundServer(c.Outbound); e == nil {
			if addrs, e := net.LookupHost(host); e == nil {
				ips = addrs
				log.Printf("[connect] server %q resolved to %v (excluded from tunnel)", host, ips)
			} else {
				log.Printf("[connect] WARNING: could not resolve server %q: %v — its IP will NOT be excluded, which can cause a routing loop", host, e)
			}
		} else {
			log.Printf("[connect] WARNING: could not read server host from outbound: %v", e)
		}
		if err := tun.Start(fmt.Sprintf("127.0.0.1:%d", t.SocksPort), ips); err != nil {
			log.Printf("[connect] tun.Start failed: %v", err)
			t.Close() // roll back; connect is all-or-nothing (whole system)
			fyne.Do(func() {
				a.setBusy(false)
				a.setStatus("Connect failed (TUN routing): " + err.Error())
			})
			return
		}
		log.Printf("[connect] tunnel up and TUN routing configured for %q", c.Name)
		fyne.Do(func() {
			a.tunnel = t
			a.connected = target
			a.connBtn.SetOn(true)
			a.list.Refresh()
			a.setBusy(false)
			a.setStatus(fmt.Sprintf("Connected (system-wide) via %s.", c.Name))
		})
	}()
}

// connectSystemProxy starts the local proxy for c and points the macOS system
// proxy at it. Our own connections to the server do not use the system proxy,
// so nothing loops, and serverless configs work system-wide too.
func (a *App) connectSystemProxy(target int, c model.Config) {
	a.setBusy(true)
	a.setStatus("Connecting…")
	go func() {
		log.Printf("[connect] starting system-proxy tunnel for %q (protocol=%s fragment=%v)", c.Name, c.Protocol, c.Fragment)
		var t *core.Tunnel
		port, err := freePortPair(socksPort)
		if err == nil && c.IsServerless() {
			t, err = core.StartTunnelFull(c.RawConfig, port, "")
		} else if err == nil {
			t, err = core.StartTunnel(c.Outbound, port, c.Fragment)
		}
		if err == nil {
			if err = a.sys.Enable(t.SocksPort, t.HTTPPort); err != nil {
				t.Close() // connect is all-or-nothing
			}
		}
		if err != nil {
			log.Printf("[connect] failed: %v", err)
			fyne.Do(func() {
				a.setBusy(false)
				a.setStatus("Connect failed: " + err.Error())
			})
			return
		}
		log.Printf("[connect] system proxy active for %q", c.Name)
		fyne.Do(func() {
			a.tunnel = t
			a.connected = target
			a.connBtn.SetOn(true)
			a.list.Refresh()
			a.setBusy(false)
			a.setStatus(fmt.Sprintf("Connected via %s (macOS system proxy).", c.Name))
		})
	}()
}

// freePortPair returns the first port p from start upwards where p (SOCKS) and
// p+1 (HTTP) are both free. Other proxy apps commonly hold ports in this range.
func freePortPair(start int) (int, error) {
	for p := start; p < start+200; p += 2 {
		a, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			continue
		}
		b, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p+1))
		a.Close()
		if err != nil {
			continue
		}
		b.Close()
		return p, nil
	}
	return 0, fmt.Errorf("no free local ports near %d", start)
}

// connectServerless brings up a serverless config. When we can bind its direct
// egress to the physical NIC (root + a known default interface, i.e. Linux), it
// goes system-wide through the TUN with that egress excluded from the tunnel so
// it doesn't loop. Otherwise it falls back to a local SOCKS5/HTTP proxy the user
// points their browser at. Disconnect goes through the same toggle path.
func (a *App) connectServerless(target int, c model.Config) {
	iface := ""
	if tun.Elevated() {
		iface = tun.DefaultInterface() // "" off Linux / if undetectable -> proxy mode
	}
	useTUN := iface != ""

	a.setBusy(true)
	a.setStatus("Connecting (serverless)…")
	go func() {
		log.Printf("[connect] starting serverless tunnel for %q (tun=%v iface=%q)", c.Name, useTUN, iface)
		t, err := core.StartTunnelFull(c.RawConfig, socksPort, iface)
		if err != nil {
			log.Printf("[connect] StartTunnelFull failed: %v", err)
			fyne.Do(func() {
				a.setBusy(false)
				a.setStatus("Connect failed: " + err.Error())
			})
			return
		}
		if useTUN {
			// No server IP to exclude — the egress is kept off the TUN by being
			// bound to the NIC in the config instead.
			if err := tun.Start(fmt.Sprintf("127.0.0.1:%d", t.SocksPort), nil); err != nil {
				log.Printf("[connect] tun.Start failed: %v", err)
				t.Close()
				fyne.Do(func() {
					a.setBusy(false)
					a.setStatus("Connect failed (TUN routing): " + err.Error())
				})
				return
			}
		}
		fyne.Do(func() {
			a.tunnel = t
			a.connected = target
			a.connBtn.SetOn(true)
			a.list.Refresh()
			a.setBusy(false)
			if useTUN {
				a.setStatus(fmt.Sprintf("Connected (system-wide, serverless) via %s.", c.Name))
			} else {
				a.setStatus(fmt.Sprintf("Serverless proxy up — set browser to SOCKS5 127.0.0.1:%d (or HTTP 127.0.0.1:%d). Run as root for system-wide.", t.SocksPort, t.HTTPPort))
			}
		})
	}()
}

// --- helpers ----------------------------------------------------------------

func (a *App) rebuildView() {
	a.view = a.view[:0]
	for i := range a.all {
		if a.filter == "" || a.all[i].Provider == a.filter {
			a.view = append(a.view, i)
		}
	}
	a.list.Refresh()
}

// indexOfLink returns the index of the config with the given link, or -1.
// An empty link always returns -1.
func indexOfLink(configs []model.Config, link string) int {
	if link == "" {
		return -1
	}
	for i := range configs {
		if configs[i].Link == link {
			return i
		}
	}
	return -1
}

func (a *App) setStatus(s string) { a.status.SetText(s) }

func (a *App) setBusy(b bool) { a.busy = b }

// persist saves the current list best-effort; a failure only surfaces in the
// status line and never blocks the action that triggered it.
func (a *App) persist() {
	if err := store.Save(a.all); err != nil {
		a.setStatus("Warning: could not save configs: " + err.Error())
	}
}

// isFailedRecently reports whether link was marked failed within failedTTL, so
// GET CONFIG can skip re-downloading it.
func (a *App) isFailedRecently(link string) bool {
	t, ok := a.failed[link]
	return ok && time.Since(t) < failedTTL
}

// pruneFailed drops failure records older than failedTTL so the set stays
// bounded (and expired configs become eligible for testing again).
func (a *App) pruneFailed() {
	for link, t := range a.failed {
		if time.Since(t) >= failedTTL {
			delete(a.failed, link)
		}
	}
}
