package ui

import (
	"context"
	"fmt"
	"image/png"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	fyne "fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"mahsang/internal/core"
	"mahsang/internal/model"
	"mahsang/internal/provider"
	"mahsang/internal/tester"
)

// TestMain points HOME at a temp dir: some tests persist the list, which would
// otherwise overwrite the developer's real saved configs.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "mahsang-ui-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", dir)
	os.Setenv("XDG_CONFIG_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestFreePortPairSkipsBusyPorts(t *testing.T) {
	start, err := freePortPair(42000)
	if err != nil {
		t.Fatal(err)
	}
	// Occupy only the HTTP half: the pair must still be rejected.
	busy, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", start+1))
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	got, err := freePortPair(start)
	if err != nil || got < start+2 {
		t.Errorf("freePortPair(%d) = %d, %v; want a later pair", start, got, err)
	}
}

// TestFailedSkipExpiry checks the remember-and-skip logic: a fresh failure is
// "recent" (GET CONFIG skips it), one older than failedTTL is not, and
// pruneFailed drops the expired entry.
func TestFailedSkipExpiry(t *testing.T) {
	a := &App{failed: map[string]time.Time{
		"fresh": time.Now(),
		"old":   time.Now().Add(-2 * failedTTL),
	}}
	if !a.isFailedRecently("fresh") {
		t.Error("fresh failure should count as recent")
	}
	if a.isFailedRecently("old") {
		t.Error("failure older than failedTTL should have expired")
	}
	if a.isFailedRecently("unknown") {
		t.Error("never-failed link should not be recent")
	}
	a.pruneFailed()
	if _, ok := a.failed["old"]; ok {
		t.Error("pruneFailed should drop the expired entry")
	}
	if _, ok := a.failed["fresh"]; !ok {
		t.Error("pruneFailed should keep the fresh entry")
	}
}

func TestTransportClass(t *testing.T) {
	cases := []struct {
		outbound string
		want     string
	}{
		{`{"streamSettings":{"network":"ws","security":"tls"}}`, "CDN"},
		{`{"streamSettings":{"network":"grpc"}}`, "CDN"},
		{`{"streamSettings":{"network":"tcp","security":"tls"}}`, "direct"},
		{`{"streamSettings":{"network":"tcp","security":"reality"}}`, "direct"},
		{`{"streamSettings":{"network":"tcp"}}`, "direct"},
		{`not json`, "direct"},
	}
	for _, c := range cases {
		if got := transportClass([]byte(c.outbound)); got != c.want {
			t.Errorf("transportClass(%s) = %q, want %q", c.outbound, got, c.want)
		}
	}
}

func TestIndexOfLink(t *testing.T) {
	cfgs := []model.Config{{Link: "a"}, {Link: "b"}}
	if got := indexOfLink(cfgs, "b"); got != 1 {
		t.Fatalf("indexOfLink(b) = %d, want 1", got)
	}
	if got := indexOfLink(cfgs, "missing"); got != -1 {
		t.Fatalf("indexOfLink(missing) = %d, want -1", got)
	}
	if got := indexOfLink(cfgs, ""); got != -1 {
		t.Fatalf("indexOfLink(\"\") = %d, want -1", got)
	}
}

// newTestApp builds the real window on Fyne's test driver, with a dial that only
// records which server it was asked for.
func newTestApp(t *testing.T, configs ...model.Config) (*App, *[]string) {
	t.Helper()
	fa := test.NewApp()
	fa.Settings().SetTheme(newLook())
	a := &App{fyneApp: fa, connected: -1, selected: -1, win: fa.NewWindow("MahsaNG"), failed: map[string]time.Time{}}
	dialed := &[]string{}
	a.dial = func(gi int) { *dialed = append(*dialed, a.all[gi].Link) }
	a.win.SetContent(a.buildContent())
	a.win.Resize(fyne.NewSize(480, 800))
	a.all = configs
	a.showBestTab()
	t.Cleanup(a.win.Close)
	return a, dialed
}

// stubEngine replaces the network: reachable servers are all of them, and a
// probe succeeds for the links in pings.
func stubEngine(t *testing.T, pings map[string]int64) {
	oldTest, oldAlive, oldProbe := testAll, filterAlive, probeServer
	t.Cleanup(func() { testAll, filterAlive, probeServer = oldTest, oldAlive, oldProbe })
	filterAlive = func(_ context.Context, c []model.Config) []model.Config { return c }
	probeServer = func(c model.Config) model.ProbeResult {
		if ms, ok := pings[c.Link]; ok {
			return model.ProbeResult{Verdict: model.VerdictOK, PingMs: ms}
		}
		return model.ProbeResult{Verdict: model.VerdictTimeout, PingMs: model.PingFailed}
	}
	testAll = func(_ context.Context, cs []model.Config, _ int, on func(tester.Result)) {
		for i, c := range cs {
			r := probeServer(c)
			on(tester.Result{Index: i, PingMs: r.PingMs, Verdict: r.Verdict})
		}
	}
}

type stubSource []model.Config

func (stubSource) Name() string                                    { return "Stub" }
func (s stubSource) Fetch(context.Context) ([]model.Config, error) { return s, nil }

// onMainThread runs f the way the app would, so it cannot race background work.
func onMainThread(f func()) { fyne.DoAndWait(f) }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		done := false
		onMainThread(func() { done = ok() })
		if done {
			return
		}
	}
	t.Fatal("timed out waiting for " + what)
}

// One press of M on an empty list must end with the fastest server being dialled.
func TestMainButtonFindsAndConnects(t *testing.T) {
	stubEngine(t, map[string]int64{"slow": 900, "fast": 120})
	a, dialed := newTestApp(t)
	a.providers = []provider.Provider{stubSource{
		{Name: "dead", Link: "dead", PingMs: model.PingUntested}, {Name: "slow", Link: "slow", PingMs: model.PingUntested}, {Name: "fast", Link: "fast", PingMs: model.PingUntested}}}
	onMainThread(a.onMain)
	waitFor(t, "a connection", func() bool { return len(*dialed) > 0 })
	if (*dialed)[0] != "fast" {
		t.Errorf("dialled %v, want fast", *dialed)
	}
	if len(a.view) != 2 || a.all[a.view[0]].Link != "fast" {
		t.Errorf("the list should show the 2 working servers, fastest first: %v", a.view)
	}
	if a.task != "" || !a.isFailedRecently("dead") {
		t.Errorf("task %q, failures %v", a.task, a.failed)
	}
}

// Servers that worked before are reused without downloading anything.
func TestMainButtonPrefersKnownServers(t *testing.T) {
	stubEngine(t, map[string]int64{"b": 300})
	a, dialed := newTestApp(t, model.Config{Link: "a", PingMs: 100}, model.Config{Link: "b", PingMs: 200})
	onMainThread(a.onMain) // no providers: a fetch would dial nothing
	waitFor(t, "a connection", func() bool { return len(*dialed) > 0 })
	if (*dialed)[0] != "b" {
		t.Errorf("dialled %v, want b, because a no longer answers", *dialed)
	}
}

func TestMainButtonUsesSelection(t *testing.T) {
	a, dialed := newTestApp(t, model.Config{Link: "a", PingMs: 100}, model.Config{Link: "b", PingMs: 200})
	a.list.Select(1)
	a.onMain()
	if len(*dialed) != 1 || (*dialed)[0] != "b" {
		t.Errorf("dialled %v, want b", *dialed)
	}
}

// Stopping a test must not connect, nor mark unfinished servers as failed.
func TestStop(t *testing.T) {
	stubEngine(t, nil)
	testAll = func(ctx context.Context, cs []model.Config, _ int, on func(tester.Result)) {
		<-ctx.Done()
		on(tester.Result{Index: 0, PingMs: model.PingFailed, Verdict: model.VerdictTimeout})
	}
	a, dialed := newTestApp(t, model.Config{Link: "a", PingMs: 100})
	onMainThread(a.onMain)
	if a.task == "" || a.findBtn.text.Text != "Stop" {
		t.Fatalf("task %q, button %q", a.task, a.findBtn.text.Text)
	}
	onMainThread(a.onMain)
	waitFor(t, "the stop", func() bool { return a.task == "" })
	if len(*dialed) != 0 || a.all[0].PingMs != 100 || len(a.failed) != 0 {
		t.Errorf("dialled %v, ping %d, failed %v", *dialed, a.all[0].PingMs, a.failed)
	}
}

// A tunnel whose server is dead must not look like a good connection.
func TestConnectedChecksServer(t *testing.T) {
	stubEngine(t, map[string]int64{"good": 80})
	a, dialed := newTestApp(t, model.Config{Name: "🇩🇪 x", Link: "good", PingMs: 100}, model.Config{Link: "dead", PingMs: 200})
	onMainThread(func() { a.connectedTo(1, a.all[1], &core.Tunnel{}) })
	waitFor(t, "the warning", func() bool { return strings.Contains(a.status.Text, "isn't answering") })
	onMainThread(func() { a.switchTo(0) })
	if a.tunnel != nil || len(*dialed) != 1 || (*dialed)[0] != "good" {
		t.Fatalf("switching: tunnel %v, dialled %v", a.tunnel, *dialed)
	}
	onMainThread(func() { a.connectedTo(0, a.all[0], &core.Tunnel{}) })
	waitFor(t, "the check", func() bool { return a.status.Text == "Working, 80 ms"+a.coverage() })
	if a.title.Text != "Connected" || !strings.HasPrefix(a.clock.Text, "Germany · 0:0") {
		t.Errorf("title %q, clock %q", a.title.Text, a.clock.Text)
	}
	onMainThread(a.onMain)
	if a.tunnel != nil || a.connected != -1 || a.title.Text != "Not connected" {
		t.Errorf("after disconnecting: %v %d %q", a.tunnel, a.connected, a.title.Text)
	}
}

// Once enough servers work, the rest must not hold up the connection.
func TestEnoughServersEndsTest(t *testing.T) {
	stubEngine(t, nil)
	testAll = func(ctx context.Context, cs []model.Config, want int, on func(tester.Result)) {
		for i := 0; i < want; i++ {
			on(tester.Result{Index: i, PingMs: int64(100 + i), Verdict: model.VerdictOK})
		}
		select {
		case <-ctx.Done(): // the slow remainder is cancelled...
		case <-time.After(4 * time.Second):
			t.Error("still waiting for the slow servers")
		}
		on(tester.Result{Index: want, PingMs: model.PingFailed, Verdict: model.VerdictTimeout})
	}
	a, dialed := newTestApp(t)
	for _, l := range []string{"a", "b", "c", "d"} {
		a.all = append(a.all, model.Config{Link: l, PingMs: 500})
	}
	onMainThread(a.onMain)
	waitFor(t, "a connection", func() bool { return len(*dialed) > 0 })
	if (*dialed)[0] != "a" || a.all[3].PingMs != 500 { // ...and not blamed for it
		t.Errorf("dialled %v, unfinished server has ping %d", *dialed, a.all[3].PingMs)
	}
}

func TestDeleteFailed(t *testing.T) {
	a, _ := newTestApp(t, model.Config{Link: "l0", PingMs: 120}, model.Config{Link: "l1", PingMs: model.PingFailed}, model.Config{Link: "l2", PingMs: model.PingUntested})
	a.connected = 2
	a.onDeleteInvalid()
	if len(a.all) != 2 || a.connected != 1 {
		t.Errorf("%d servers left, connected index %d; want 2 and 1", len(a.all), a.connected)
	}
}

func TestDescribe(t *testing.T) {
	cases := []struct{ name, flag, title, sub string }{
		{"🔒 VL-TCP 🇩🇪 DE-1.2.3.4:443", "🇩🇪", "Germany", "VLESS · 🔒 VL-TCP DE-1.2.3.4:443"},
		{"🇳🇱", "🇳🇱", "Netherlands", "VLESS · Src"},
		{"@SomeChannel", "🌐", "Unknown location", "VLESS · @SomeChannel"},
		{"\u3164\u200e \u200c", "🌐", "Unknown location", "VLESS · Src"},
		{" | ", "🌐", "Unknown location", "VLESS · Src"},
		{"⚡", "🌐", "Unknown location", "VLESS · Src"},
		{"🇽🇽 odd", "🌐", "Unknown location", "VLESS · odd"},
	}
	for _, c := range cases {
		flag, title, sub := describe(model.Config{Name: c.name, Protocol: "VLESS", Provider: "Src"})
		if flag != c.flag || title != c.title || sub != c.sub {
			t.Errorf("describe(%q) = %q, %q, %q", c.name, flag, title, sub)
		}
	}
}

func TestPastedServerKeepsName(t *testing.T) {
	if _, title, sub := describe(model.Config{Name: "سرور من", Protocol: "TROJAN", Provider: clipboardSource}); title != "سرور من" || sub != "Trojan · Clipboard" {
		t.Errorf("got %q, %q", title, sub)
	}
}

// If the server the app chose dies right after connecting, it moves on by itself.
// One the user chose is left alone, with a warning.
func TestDeadServerFallsThrough(t *testing.T) {
	for _, auto := range []bool{true, false} {
		stubEngine(t, map[string]int64{"ok": 150})
		a, _ := newTestApp(t, model.Config{Link: "dead", PingMs: 100}, model.Config{Link: "ok", PingMs: 200})
		a.dial = func(gi int) { a.connectedTo(gi, a.all[gi], &core.Tunnel{}) }
		want := "isn't answering"
		onMainThread(func() {
			if auto {
				a.retries, want = 4, "Working, 150 ms"
			}
			a.dial(0)
		})
		waitFor(t, want, func() bool { return strings.Contains(a.status.Text, want) })
		onMainThread(func() {
			if link := a.all[a.connected].Link; (link == "ok") != auto {
				t.Errorf("auto=%v ended on %q", auto, link)
			}
			a.disconnect()
		})
	}
}

// TestWindow draws the main states in light and dark. MAHSANG_SHOT names a file
// prefix to save the pictures.
func TestWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var configs []model.Config
		for i, name := range []string{"🔒 VL-TCP 🇩🇪 DE-Frankfurt @freechannel", "🇳🇱 Amsterdam Relay", "سرور فرانسه", "🇫🇮 Helsinki", "A very long server name that has to be cut off somewhere", "🇺🇸 US | CDN"} {
			configs = append(configs, model.Config{Name: name, Link: name, Provider: []string{"Epodonios", "BarryFar"}[i%2],
				Protocol: []string{"VLESS", "VMESS", "TROJAN"}[i%3], PingMs: []int64{142, 488, 1260, model.PingFailed, model.PingUntested, 2400}[i], LastVerdict: model.VerdictReset})
		}
		a, _ := newTestApp(t)
		a.fyneApp.Settings().SetTheme(look{Theme: theme.DefaultTheme(), dark: &dark})
		shot := func(name string) {
			if out := os.Getenv("MAHSANG_SHOT"); out != "" {
				f, err := os.Create(fmt.Sprintf("%s%s-%v.png", out, name, dark))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, a.win.Canvas().Capture()); err != nil {
					t.Fatal(err)
				}
			}
		}
		shot("empty")
		a.all = configs
		a.showAll = true
		a.pick(1)
		a.rebuildView()
		shot("list")
		a.showMenu()
		shot("menu")
		a.showAbout()
	}
}
