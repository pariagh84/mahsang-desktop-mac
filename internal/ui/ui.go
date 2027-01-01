// Package ui is the Fyne desktop front-end for the MahsaNG Go port. It renders
// one window (the M button, the server list and a menu) and wires every action to
// the engine in internal/core, provider, tester and parser.
//
// Data model: a.all is the single source of truth. a.view holds the indices
// into a.all that are currently shown, best first. All mutation of a.all/a.view happens on the Fyne
// main goroutine; background work marshals back via fyne.Do.
package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	fyne "fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"mahsang/internal/core"
	"mahsang/internal/fulltunnel"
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

	mBtn       *mButton
	title      *canvas.Text  // one or two words: the current state
	status     *widget.Label // one sentence of detail
	clock      *canvas.Text  // connected server and time
	menuBtn    *pressable
	workTab    *pill
	allTab     *pill
	findBtn    *pill
	tabs       *themed
	list       *widget.List
	empty      *fyne.Container
	emptyTitle *widget.Label
	emptyText  *widget.Label

	showAll   bool   // list every server, not only the working ones
	filter    string // provider to show; "" = all
	selected  int    // index into all, or -1
	connected int    // index into all of the connected config, or -1

	tunnel    *core.Tunnel
	connName  string    // title of the connected server
	since     time.Time // when it connected
	stopClock chan struct{}
	retries   int              // how many more servers to try if this one is dead
	dial      func(target int) // starts a connection; replaced in tests
	// sys is set unless the Mac app runs as root: Connect then needs no admin
	// rights of its own. Only the Mac uses it to set the system proxy.
	sys *sysproxy.Manager
	// mac, set together with sys, covers apps that ignore the system proxy. It
	// asks for the password through a helper of its own.
	mac    *fulltunnel.Tunnel
	task   string             // what is running ("" = nothing), shown as the title
	cancel context.CancelFunc // stops the running task, if it can be stopped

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
	setIcon(a.fyneApp)
	a.win = a.fyneApp.NewWindow("MahsaNG")
	a.win.Resize(fyne.NewSize(480, roomFor(800)))
	a.dial = a.connect
	a.win.SetContent(a.buildContent())
	a.win.SetOnClosed(func() {
		if a.cancel != nil {
			a.cancel() // stop an in-flight TEST ALL
		}
		a.persist() // catch-all; mutations also save as they happen
		// Don't leave the system routed through a dead tunnel on exit.
		a.restoreProxy()
		_ = tun.Stop()
		if a.mac != nil {
			a.mac.Close()
		}
		if a.tunnel != nil {
			a.tunnel.Close()
		}
	})

	a.setupSystemProxy()

	// Restore the previous session's list (with ping results) so the app is
	// usable immediately instead of starting empty.
	if saved, err := store.Load(); err == nil && len(saved) > 0 {
		a.all = saved
		a.showBestTab()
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
	if onMac && tun.Elevated() {
		return
	}
	dir, err := store.Dir()
	if err != nil {
		log.Printf("[sysproxy] no data directory: %v", err)
		return
	}
	a.sys = sysproxy.New(dir)
	a.mac = &fulltunnel.Tunnel{Dir: dir,
		Prompt: "MahsaNG needs your Mac's password to cover every app. It is asked once, until you quit."}
	a.restoreProxy()
	// Cmd+Q and logout do not always close the window first.
	a.fyneApp.Lifecycle().SetOnStopped(func() { a.restoreProxy(); a.mac.Close() })
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-sig
		if err := a.sys.Restore(); err != nil {
			log.Printf("[sysproxy] restore failed: %v", err)
		}
		a.mac.Close()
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
		dialog.ShowInformation("Proxy settings not restored",
			"Turn them off in System Settings > Network > Details > Proxies.", a.win)
	}
}

// Run shows the window and blocks until it closes.
func (a *App) Run() { a.win.ShowAndRun() }

// Start opens the app, or the window of the one that already runs.
func Start() {
	var a *App
	ready := make(chan struct{})
	if dir, err := store.Dir(); err == nil {
		first, stop := single(dir, nil, func([]string) {
			<-ready
			fyne.Do(func() { a.win.Show(); a.win.RequestFocus() })
		})
		if !first {
			return
		}
		defer stop()
	}
	a = New()
	a.fyneApp.Lifecycle().SetOnStarted(func() { close(ready) })
	a.Run()
}

// --- actions ----------------------------------------------------------------

// begin marks a task as running. cancel may be nil if it cannot be stopped.
func (a *App) begin(task string, cancel context.CancelFunc) {
	a.task, a.cancel = task, cancel
	a.mBtn.progress(-1)
	a.refresh()
}

func (a *App) end() {
	a.task, a.cancel = "", nil
	a.refresh()
}

// onMain is the M button: it disconnects, stops the running task, connects to the
// selected server, or finds the best one, whichever applies.
func (a *App) onMain() {
	switch {
	case a.tunnel != nil:
		a.disconnect()
		a.setStatus("Press M to connect.")
	case a.task != "":
		if a.cancel != nil {
			a.cancel()
		}
	case a.selected >= 0:
		a.retries = 0
		a.dial(a.selected)
	default:
		a.retries = 4
		a.connectBest()
	}
}

// connectBest connects to the fastest server that answers right now. Servers
// that worked before are tried first; new ones are only fetched if none do.
func (a *App) connectBest() {
	a.runTest(a.testable(func(c model.Config) bool { return c.PingMs >= 0 }), 3, func(best int) {
		if best >= 0 {
			a.dial(best)
			return
		}
		a.fetch(func(int) {
			a.runTest(a.testable(nil), 4, func(best int) {
				if best >= 0 {
					a.dial(best)
				} else if len(a.all) > 0 {
					a.setStatus("No server answered. Try again in a few minutes.")
				}
			})
		})
	})
}

// onFind is the Find servers button, which doubles as Stop.
func (a *App) onFind() {
	if a.cancel != nil {
		a.cancel()
		return
	}
	if a.task != "" {
		return
	}
	a.fetch(func(int) { a.onTest() })
}

// onTest tests the whole list, stopping once enough servers work.
func (a *App) onTest() {
	if a.task != "" {
		return
	}
	a.runTest(a.testable(nil), testTargetGood, func(int) {
		working := len(a.testable(func(c model.Config) bool { return c.PingMs >= 0 }))
		if working == 0 {
			a.setStatus("No server answered. Try again in a few minutes.")
		} else {
			a.setStatus(plural(working, "working server") + " found.")
		}
	})
}

// fastest returns the index of the working server with the lowest ping, or -1.
func (a *App) fastest() int {
	best := -1
	for _, i := range a.testable(func(c model.Config) bool { return c.PingMs >= 0 }) {
		if best < 0 || a.all[i].PingMs < a.all[best].PingMs {
			best = i
		}
	}
	return best
}

// testable returns the indices of the servers that match. Serverless configs are
// left out: they are never probed, so the strict probe can't false-fail them.
func (a *App) testable(match func(model.Config) bool) []int {
	var idxs []int
	for i, c := range a.all {
		if !c.IsServerless() && (match == nil || match(c)) {
			idxs = append(idxs, i)
		}
	}
	return idxs
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// fetch downloads the public lists and merges reachable servers into a.all, then
// calls next with how many were added. next is not called if it was stopped or
// nothing could be downloaded.
func (a *App) fetch(next func(added int)) {
	ctx, cancel := context.WithCancel(context.Background())
	a.begin("Finding servers", cancel)
	a.setStatus("Downloading free server lists…")
	// Remember the connected server's link so its marker survives the list refresh
	// if it happens to be fetched again (the tunnel keeps running regardless).
	linkOf := func(i int) string {
		if i < 0 {
			return ""
		}
		return a.all[i].Link
	}
	go func() {
		defer cancel()
		// Over-fetch, then keep only TCP-reachable servers: most free configs
		// are dead, and the cheap dial filter means the maxServers slots that
		// get the expensive probe are all plausible candidates.
		fetched := provider.Collect(ctx, a.providers, maxServers*6)
		fyne.Do(func() { a.setStatus(fmt.Sprintf("Checking %d servers…", len(fetched))) })
		fetched = filterAlive(ctx, fetched)
		stopped := ctx.Err() != nil
		fyne.Do(func() {
			if stopped {
				a.end()
				a.setStatus("Stopped.")
				return
			}
			// Serverless configs can't go dead, so they're always kept — exempt from
			// the failed-skip and the cap. The scraped configs follow: existing
			// working/untested ones, then newly fetched ones (deduped) up to the cap.
			var serverless []model.Config
			rest := fetched[:0:0]
			for _, c := range fetched {
				if c.IsServerless() {
					serverless = append(serverless, c)
				} else {
					rest = append(rest, c)
				}
			}
			connected, selected := linkOf(a.connected), linkOf(a.selected)
			kept := make([]model.Config, 0, len(a.all)+len(serverless))
			seen := make(map[string]struct{})
			keep := func(c model.Config) bool {
				if _, dup := seen[c.Link]; dup {
					return false
				}
				seen[c.Link] = struct{}{}
				kept = append(kept, c)
				return true
			}
			for _, c := range serverless {
				keep(c)
			}
			for _, c := range a.all {
				if c.PingMs != model.PingFailed {
					keep(c)
				}
			}
			added := 0
			for _, c := range rest {
				if len(kept) >= maxServers {
					break
				}
				// Skip servers that failed a test within failedTTL.
				if !a.isFailedRecently(c.Link) && keep(c) {
					added++
				}
			}
			a.all = kept
			a.connected, a.selected = indexOfLink(a.all, connected), indexOfLink(a.all, selected)
			a.end()
			a.showBestTab()
			a.persist()
			if len(fetched) == 0 {
				a.setStatus("Couldn't reach the server lists. Check your internet connection.")
				return
			}
			next(added)
		})
	}()
}

// onAddClipboard reads the clipboard and adds any config links it finds —
// a single share link, several newline-separated links, or a base64
// subscription blob (handled by provider.ExtractLinks). Duplicates of configs
// already in the list are skipped.
func (a *App) onAddClipboard() {
	if a.task != "" {
		return // a running test holds index snapshots into a.all
	}
	links := provider.ExtractLinks([]byte(a.fyneApp.Clipboard().Content()))
	if len(links) == 0 {
		a.setStatus("Copy a server link first, then press +.")
		return
	}
	existing := make(map[string]struct{}, len(a.all))
	for _, c := range a.all {
		existing[c.Link] = struct{}{}
	}
	var added []int
	for _, l := range links {
		if _, dup := existing[l]; dup {
			continue
		}
		c, err := parser.Parse(l)
		if err != nil {
			continue
		}
		c.Provider = clipboardSource
		existing[l] = struct{}{}
		added = append(added, len(a.all))
		a.all = append(a.all, c)
	}
	if len(added) == 0 {
		a.setStatus("Nothing new to add: already listed, or not supported.")
		return
	}
	a.filter = ""
	a.rebuildView()
	a.persist()
	a.runTest(added, 0, func(best int) {
		if best < 0 {
			a.showAll = true // or the new servers would be out of sight
			a.rebuildView()
			a.setStatus("Added " + plural(len(added), "server") + ", but none answered.")
			return
		}
		a.setStatus("Added " + plural(len(added), "server") + ".")
		a.selected = best
		a.list.Refresh()
	})
}

// runTest probes the given servers, stopping early once want of them work (0 =
// test them all), then calls next with the fastest that passed, or -1. next is
// not called if the user stopped the test.
func (a *App) runTest(idxs []int, want int, next func(best int)) {
	if len(idxs) == 0 {
		next(-1)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.begin("Testing servers", cancel)
	a.setStatus("Looking for the fastest one…")
	a.showAll = true // results arrive in the full list, best at the top
	a.rebuildView()
	configs := make([]model.Config, len(idxs))
	for i, gi := range idxs {
		configs[i] = a.all[gi]
	}
	done, good, best := 0, 0, -1
	enough := false                        // stopped by us, not by the user
	verdicts := map[model.Verdict]int{}    // failure mix, for the log
	cdnVerdicts := map[model.Verdict]int{} // of which were CDN-frontable transports

	go func() {
		testAll(ctx, configs, want, func(r tester.Result) {
			gi := idxs[r.Index]
			stopped := ctx.Err() != nil
			fyne.Do(func() {
				if stopped && r.Verdict != model.VerdictOK {
					return // cut short by Stop, which says nothing about the server
				}
				c := &a.all[gi]
				c.PingMs, c.LastVerdict, c.Fragment = r.PingMs, r.Verdict, r.Fragment
				done++
				verdicts[r.Verdict]++
				if transportClass(c.Outbound) == "CDN" {
					cdnVerdicts[r.Verdict]++
				}
				if r.Verdict == model.VerdictOK {
					good++
					delete(a.failed, c.Link) // recovered: forget past failure
					if best < 0 || r.PingMs < a.all[best].PingMs {
						best = gi
					}
					if good == want {
						enough = true
						cancel() // don't wait for dead servers to time out
					}
				} else {
					a.failed[c.Link] = time.Now() // remember so fetch skips it
				}
				part := float32(done) / float32(len(idxs))
				if want > 0 {
					part = max(part, float32(good)/float32(want))
				}
				a.mBtn.progress(part)
				a.setStatus(fmt.Sprintf("%d working, %d of %d tested", good, done, len(idxs)))
				// Re-sorting is the heavier part, so a big batch does it in steps.
				if r.Verdict == model.VerdictOK || done%8 == 0 {
					a.rebuildView()
				}
			})
		})
		stopped := ctx.Err() != nil
		cancel()
		fyne.Do(func() {
			log.Printf("[test] %d working%s (tested %d/%d), CDN: %d/%d reset, %d/%d working", good, verdictBreakdown(verdicts), done, len(idxs),
				cdnVerdicts[model.VerdictReset], verdicts[model.VerdictReset], cdnVerdicts[model.VerdictOK], verdicts[model.VerdictOK])
			a.end()
			a.showBestTab()
			a.persist() // results are worth keeping across runs
			a.pruneFailed()
			_ = store.SaveFailed(a.failed) // best-effort
			if stopped && !enough {
				a.setStatus("Stopped.")
				return
			}
			next(best)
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
	if a.task != "" {
		return
	}
	connectedLink := ""
	if a.connected >= 0 {
		connectedLink = a.all[a.connected].Link
	}
	kept := make([]model.Config, 0, len(a.all))
	for _, c := range a.all {
		if c.PingMs != model.PingFailed {
			kept = append(kept, c)
		}
	}
	removed := len(a.all) - len(kept)
	a.all = kept
	a.connected = indexOfLink(a.all, connectedLink)
	a.selected = -1
	a.rebuildView()
	if removed == 0 {
		a.setStatus("No failed servers to remove.")
		return
	}
	a.persist()
	a.setStatus("Removed " + plural(removed, "failed server") + ".")
}

// onDeleteAll clears the entire list, including working configs — the only way
// to drop ones TEST marked good. It is guarded by a confirm dialog because it
// can't be undone. An active tunnel keeps running; Disconnect still works.
func (a *App) onDeleteAll() {
	if a.task != "" || len(a.all) == 0 {
		return // a running test holds index snapshots into a.all
	}
	d := dialog.NewConfirm("Delete all servers?",
		fmt.Sprintf("This removes all %d, including the working ones.\nYou can find new ones at any time.", len(a.all)),
		func(confirmed bool) {
			if !confirmed || a.task != "" {
				return
			}
			a.all, a.selected, a.connected, a.filter = nil, -1, -1, ""
			a.rebuildView()
			a.persist()
			a.setStatus("All servers deleted.")
		}, a.win)
	d.SetConfirmText("Delete")
	d.SetDismissText("Cancel")
	d.Show()
}

// onSpeedTest measures download throughput through the selected config (or the
// connected one if nothing is selected) — a single-server check, not the whole
// list. Result is shown in the status line.
func (a *App) onSpeedTest() {
	target := a.selected
	if target < 0 {
		target = a.connected
	}
	if a.task != "" || target < 0 {
		return
	}
	c := a.all[target]
	_, title, _ := describe(c)
	title = shorten(title, 24)
	a.begin("Testing speed", nil)
	a.setStatus("Downloading through " + title + "…")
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
			a.end()
			if err != nil {
				log.Printf("[speed] %v", err)
				a.setStatus("The speed test failed. " + title + " may be down.")
				return
			}
			log.Printf("[speed] %.1f Mbps, %d bytes", mbps, n)
			a.setStatus(fmt.Sprintf("%s: %.1f Mbps download", title, mbps))
		})
	}()
}

func (a *App) disconnect() {
	a.restoreProxy()
	if a.mac != nil {
		if err := a.mac.Down(); err != nil {
			log.Printf("[connect] %v", err)
		}
		core.SetOutside(nil)
	}
	_ = tun.Stop() // restore routing before the proxy dies
	a.tunnel.Close()
	a.tunnel = nil
	a.connected = -1
	close(a.stopClock)
	a.refresh()
}

// switchTo connects to a server from its button in the list, leaving the current
// one first.
func (a *App) switchTo(target int) {
	if a.task != "" {
		return
	}
	if a.tunnel != nil {
		a.disconnect()
	}
	a.retries = 0 // the user chose this one
	a.dial(target)
}

// probeServer checks that a server really passes traffic; replaced in tests.
var probeServer = func(c model.Config) model.ProbeResult {
	return core.ProbeDelay(context.Background(), c.Outbound, 10*time.Second, c.Fragment)
}

// Replaced in tests.
var (
	testAll     = tester.TestAll
	filterAlive = tester.FilterAlive
)

// connectedTo records a tunnel that is up, then checks the server answers: a
// local proxy starts fine even when the server behind it is dead. If the app
// chose the server, it moves on to the next one by itself.
func (a *App) connectedTo(target int, c model.Config, t *core.Tunnel) {
	_, title, _ := describe(c)
	a.tunnel, a.connected, a.selected = t, target, -1
	a.connName, a.since = shorten(title, 20), time.Now()
	stop := make(chan struct{})
	a.stopClock = stop
	a.watchMac(t)
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				fyne.Do(a.updateClock)
			}
		}
	}()
	a.end()
	if c.IsServerless() {
		a.setStatus("Opening blocked sites directly" + a.coverage())
		return
	}
	a.setStatus("Checking the connection…")
	auto := a.retries > 0
	go func() {
		r := probeServer(c)
		if r.Verdict != model.VerdictOK && !auto {
			r = probeServer(c) // one failure can be noise; be sure before warning
		}
		fyne.Do(func() {
			if a.tunnel != t {
				return // already disconnected or switched
			}
			if gi := indexOfLink(a.all, c.Link); gi >= 0 && a.task == "" {
				a.all[gi].PingMs, a.all[gi].LastVerdict = r.PingMs, r.Verdict
				a.rebuildView()
			}
			if r.Verdict == model.VerdictOK {
				a.retries = 0
				a.setStatus(fmt.Sprintf("Working, %d ms", r.PingMs) + a.coverage())
				return
			}
			if a.retries > 0 && a.task == "" {
				if next := a.fastest(); next >= 0 {
					a.retries--
					a.disconnect()
					a.dial(next)
					return
				}
			}
			a.setStatus("This server isn't answering. Switch to another one.")
		})
	}()
}

// connectFailed reports a connection that could not be set up at all.
func (a *App) connectFailed(err error) {
	log.Printf("[connect] failed: %v", err)
	a.end()
	a.setStatus("Couldn't connect.")
	dialog.ShowInformation("Couldn't connect", shorten(say(err.Error()), 300), a.win)
}

// connect starts the tunnel to a server and routes the system through it: with
// the system proxy on macOS, otherwise with a TUN device, which needs root.
func (a *App) connect(target int) {
	if a.tunnel != nil || a.task != "" {
		return
	}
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
		a.connectFailed(errors.New("Connecting needs admin rights. Run MahsaNG as root or Administrator."))
		return
	}
	a.begin("Connecting", nil)
	a.setStatus("")
	go func() {
		log.Printf("[connect] starting tunnel for %q (protocol=%s fragment=%v)", c.Name, c.Protocol, c.Fragment)
		t, err := core.StartTunnel(c.Outbound, socksPort, c.Fragment)
		if err != nil {
			log.Printf("[connect] StartTunnel failed: %v", err)
			fyne.Do(func() { a.connectFailed(err) })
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
			fyne.Do(func() { a.connectFailed(err) })
			return
		}
		log.Printf("[connect] tunnel up and TUN routing configured for %q", c.Name)
		fyne.Do(func() {
			a.connectedTo(target, c, t)
		})
	}()
}

const wholeMacKey = "wholeMac"

func (a *App) wholeMac() bool {
	return a.mac != nil && (!onMac || a.fyneApp.Preferences().BoolWithFallback(wholeMacKey, true))
}

func (a *App) coverage() string {
	switch {
	case a.mac == nil:
		return "."
	case a.wholeMac():
		return ". Every app is covered."
	}
	return ". Some apps may not be covered."
}

// toggleWholeMac switches between covering every app and only setting the proxy.
func (a *App) toggleWholeMac() {
	a.fyneApp.Preferences().SetBool(wholeMacKey, !a.wholeMac())
	if a.tunnel != nil {
		a.switchTo(a.connected)
	}
}

// watchMac ends the connection if the helper is stopped from outside, so that
// the window never claims protection that is gone.
func (a *App) watchMac(t *core.Tunnel) {
	if !a.wholeMac() || a.mac.Gone() == nil {
		return
	}
	gone, stop := a.mac.Gone(), a.stopClock
	go func() {
		select {
		case <-stop:
		case <-gone:
			fyne.Do(func() {
				if a.tunnel == t {
					a.disconnect()
					a.setStatus("The helper that covers every app stopped. Connect again.")
				}
			})
		}
	}()
}

// connectSystemProxy starts the local proxy for c and sends the Mac's traffic
// to it: all of it through a.mac, or only that of apps which follow the system
// proxy if the user prefers so. Our own connections to the server stay outside,
// so nothing loops, and serverless configs work system-wide too.
func (a *App) connectSystemProxy(target int, c model.Config) {
	a.begin("Connecting", nil)
	a.setStatus("")
	whole := a.wholeMac()
	if whole {
		a.setStatus(askNote())
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute) // time to type a password
		defer cancel()
		log.Printf("[connect] starting system-proxy tunnel for %q (protocol=%s fragment=%v)", c.Name, c.Protocol, c.Fragment)
		var t *core.Tunnel
		port, err := freePortPair(socksPort)
		var way fulltunnel.Route
		if err == nil && whole {
			way, err = a.mac.Route()
			if err == nil {
				core.SetOutside(func(cfg map[string]any) { way.Bind(context.Background(), cfg) })
			}
		}
		if err == nil && c.IsServerless() {
			t, err = core.StartTunnelFull(c.RawConfig, port, "")
		} else if err == nil {
			t, err = core.StartTunnel(c.Outbound, port, c.Fragment)
		}
		if err == nil {
			if !whole {
				err = a.sys.Enable(t.SocksPort, t.HTTPPort)
			} else if err = a.mac.Up(ctx, t.SocksPort, way, nil); err == nil {
				if err = a.mac.Covers(); err != nil {
					_ = a.mac.Down()
				}
			}
			if err != nil {
				t.Close() // connect is all-or-nothing
			}
		}
		if err != nil {
			core.SetOutside(nil)
			log.Printf("[connect] failed: %v", err)
			fyne.Do(func() { a.connectFailed(err) })
			return
		}
		log.Printf("[connect] active for %q (whole Mac: %v)", c.Name, whole)
		fyne.Do(func() {
			a.connectedTo(target, c, t)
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

	a.begin("Connecting", nil)
	a.setStatus("")
	go func() {
		log.Printf("[connect] starting serverless tunnel for %q (tun=%v iface=%q)", c.Name, useTUN, iface)
		t, err := core.StartTunnelFull(c.RawConfig, socksPort, iface)
		if err != nil {
			log.Printf("[connect] StartTunnelFull failed: %v", err)
			fyne.Do(func() { a.connectFailed(err) })
			return
		}
		if useTUN {
			// No server IP to exclude — the egress is kept off the TUN by being
			// bound to the NIC in the config instead.
			if err := tun.Start(fmt.Sprintf("127.0.0.1:%d", t.SocksPort), nil); err != nil {
				log.Printf("[connect] tun.Start failed: %v", err)
				t.Close()
				fyne.Do(func() { a.connectFailed(err) })
				return
			}
		}
		fyne.Do(func() {
			a.connectedTo(target, c, t)
			if !useTUN {
				dialog.ShowInformation("Set up your browser", fmt.Sprintf(
					"Set its proxy to SOCKS5 127.0.0.1:%d or HTTP 127.0.0.1:%d.\nRun MahsaNG as root to cover the whole system.", t.SocksPort, t.HTTPPort), a.win)
			}
		})
	}()
}

// --- helpers ----------------------------------------------------------------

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

// persist saves the current list best-effort; a failure is only logged and never
// blocks the action that triggered it.
func (a *App) persist() {
	if err := store.Save(a.all); err != nil {
		log.Printf("[store] could not save the list: %v", err)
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
