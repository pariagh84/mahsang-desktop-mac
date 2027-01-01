package ui

import (
	"fmt"
	"image/color"
	"image/png"
	"net"
	"os"
	"testing"
	"time"

	fyne "fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"mahsang/internal/model"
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

// TestRowUpdateConnectedMarker verifies the row template/update indexing is
// correct (no panic) and that the left bar is green only for the connected
// config. Runs headlessly: it never calls New()/app.New(), so no window or GL
// context is created.
func TestRowUpdateConnectedMarker(t *testing.T) {
	a := &App{connected: -1, selected: -1}
	a.all = []model.Config{
		{Name: "alpha", Provider: "P1", Protocol: "VLESS", Link: "l0", PingMs: 123},
		{Name: "beta", Provider: "P2", Protocol: "VMESS", Link: "l1", PingMs: -1},
	}
	a.view = []int{0, 1}

	row := a.rowTemplate().(*configRow)
	bar, name := row.bar, row.name

	// Row 0, nothing connected -> transparent bar, name populated.
	a.rowUpdate(0, row)
	if name.Text != "alpha" {
		t.Fatalf("name not set: got %q", name.Text)
	}
	if bar.FillColor != color.Transparent {
		t.Fatalf("row 0 bar should be transparent, got %v", bar.FillColor)
	}

	// Connect config at global index 1, render that row -> green bar.
	a.connected = 1
	a.rowUpdate(1, row)
	if name.Text != "beta" {
		t.Fatalf("name not updated: got %q", name.Text)
	}
	green, ok := bar.FillColor.(color.NRGBA)
	if !ok || green.G < 0x80 || green.A == 0 {
		t.Fatalf("connected row bar should be opaque green, got %v", bar.FillColor)
	}

	// Render a non-connected row again -> back to transparent.
	a.rowUpdate(0, row)
	if bar.FillColor != color.Transparent {
		t.Fatalf("non-connected row bar should be transparent, got %v", bar.FillColor)
	}
}

// TestOnDeleteInvalid reproduces the crash where the list refreshed against a
// stale view after a.all shrank: it must remove failed configs without panic.
func TestOnDeleteInvalid(t *testing.T) {
	a := &App{connected: -1, selected: -1}
	a.all = []model.Config{
		{Name: "good", Link: "l0", Provider: "P", Protocol: "VLESS", PingMs: 120},
		{Name: "dead", Link: "l1", Provider: "P", Protocol: "VMESS", PingMs: model.PingFailed},
		{Name: "fresh", Link: "l2", Provider: "P", Protocol: "TROJAN", PingMs: model.PingUntested},
	}
	a.view = []int{0, 1, 2}
	a.status = widget.NewLabel("")
	a.list = widget.NewList(a.rowCount, a.rowTemplate, a.rowUpdate)

	a.onDeleteInvalid() // must not panic

	if len(a.all) != 2 {
		t.Fatalf("expected 2 configs after removing 1 failed, got %d", len(a.all))
	}
	for _, c := range a.all {
		if c.PingMs == model.PingFailed {
			t.Fatalf("a failed config survived: %q", c.Name)
		}
	}
	if len(a.view) != 2 {
		t.Fatalf("view out of sync with all: view=%d all=%d", len(a.view), len(a.all))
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

// TestWindow builds the real window content, runs the filter and, when
// MAHSANG_SHOT names a file, saves pictures of it.
func TestWindow(t *testing.T) {
	fa := test.NewApp()
	fa.Settings().SetTheme(newLook())
	a := &App{fyneApp: fa, connected: 1, selected: 2, win: fa.NewWindow("MahsaNG")}
	defer a.win.Close()
	a.win.SetContent(a.buildContent())
	a.win.Resize(fyne.NewSize(460, 780))
	for i, name := range []string{"🇩🇪 Germany | Reality", "🇳🇱 Amsterdam Relay", "سرور فرانسه", "A very long server name that has to be cut off somewhere", "🇫🇮 Helsinki"} {
		a.all = append(a.all, model.Config{Name: name, Link: name, Provider: []string{"Epodonios", "BarryFar"}[i%2],
			Protocol: []string{"VLESS", "VMESS", "TROJAN"}[i%3], PingMs: []int64{142, 388, 1260, model.PingFailed, model.PingUntested}[i], LastVerdict: model.VerdictReset})
	}
	a.rebuildView()
	a.connBtn.SetOn(true)
	a.setStatus("Connected via Amsterdam Relay (macOS system proxy).")
	if out := os.Getenv("MAHSANG_SHOT"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, a.win.Canvas().Capture()); err != nil {
			t.Fatal(err)
		}
	}
	a.filter = "BarryFar"
	a.rebuildView()
	if len(a.view) != 2 {
		t.Errorf("filtered view has %d rows, want 2", len(a.view))
	}
	a.showMenu()
	a.showFilter()
	a.showAbout()
}
