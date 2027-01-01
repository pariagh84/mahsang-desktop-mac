package ui

import (
	"image/color"

	fyne "fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The colours and layout here follow the MahsaNG Android app
// (https://github.com/GFW-knocker/MahsaNG, GPL-3.0): res/values/colors.xml,
// layout/activity_main.xml and layout/item_recycler_main.xml.

func rgb(hex uint32) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 0xff}
}

var (
	colToolbar   = rgb(0x2B2B2B)
	colToolbox   = rgb(0x575757)
	colLight     = rgb(0xCFD8DC)
	colPing      = rgb(0x009966)
	colSub       = rgb(0x247BA0)
	colType      = rgb(0xF97910)
	colFabOff    = rgb(0x9C9C9C)
	colStrip     = rgb(0xFFFFB3)
	colStripLink = rgb(0xFF0000)
	colStripText = rgb(0x363636)
)

// look is the app theme; it has the original's light and night variants.
type look struct{ fyne.Theme }

func newLook() fyne.Theme { return look{theme.DefaultTheme()} }

const (
	colorCard   fyne.ThemeColorName = "mahsaCard"
	colorBorder fyne.ThemeColorName = "mahsaCardBorder"
)

func (l look) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	pick := func(light, night uint32) color.Color {
		if v == theme.VariantDark {
			return rgb(night)
		}
		return rgb(light)
	}
	switch n {
	case theme.ColorNameBackground:
		return pick(0xF4F4F4, 0x252525)
	case theme.ColorNameForeground:
		return pick(0x000000, 0xCCCCCC)
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return pick(0xD81B60, 0x12976F)
	case theme.ColorNameForegroundOnPrimary:
		return colLight
	case theme.ColorNameSelection, theme.ColorNameHover:
		return color.Transparent // the card's own indicator shows selection
	case theme.ColorNameSeparator:
		return color.Transparent
	case colorCard:
		return pick(0xFFFFFF, 0x333333)
	case colorBorder:
		return pick(0xDDDDDD, 0x404040)
	}
	return l.Theme.Color(n, v)
}

// onDark makes label text light, for labels on the dark bars.
type onDark struct{ fyne.Theme }

func (l onDark) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if n == theme.ColorNameForeground {
		return colLight
	}
	return l.Theme.Color(n, v)
}

// --- tappable pieces --------------------------------------------------------

// pressable is a clickable area around any content.
type pressable struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	shade    *canvas.Rectangle
	min      fyne.Size
	onTap    func()
	disabled bool
}

func newPressable(content fyne.CanvasObject, min fyne.Size, radius float32, tap func()) *pressable {
	p := &pressable{content: content, min: min, onTap: tap, shade: canvas.NewRectangle(color.Transparent)}
	p.shade.CornerRadius = radius
	p.ExtendBaseWidget(p)
	return p
}

func (p *pressable) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(p.content, p.shade))
}
func (p *pressable) MinSize() fyne.Size { return p.content.MinSize().Max(p.min) }
func (p *pressable) Tapped(*fyne.PointEvent) {
	if !p.disabled && p.onTap != nil {
		p.onTap()
	}
}
func (p *pressable) Cursor() desktop.Cursor {
	if p.disabled {
		return desktop.DefaultCursor
	}
	return desktop.PointerCursor
}
func (p *pressable) paint(c color.Color) { p.shade.FillColor = c; p.shade.Refresh() }
func (p *pressable) MouseIn(*desktop.MouseEvent) {
	if !p.disabled {
		p.paint(color.NRGBA{A: 0x18})
	}
}
func (p *pressable) MouseMoved(*desktop.MouseEvent) {}
func (p *pressable) MouseOut() {
	if !p.disabled {
		p.paint(color.Transparent)
	}
}
func (p *pressable) Enable() { p.disabled = false; p.paint(color.Transparent) }
func (p *pressable) Disable() {
	p.disabled = true
	p.paint(color.NRGBA{R: 0x57, G: 0x57, B: 0x57, A: 0x90})
}

// newTint is one of the pastel buttons in the bottom toolbox.
func newTint(text string, fill, ink uint32, tap func()) (*pressable, *canvas.Text) {
	bg := canvas.NewRectangle(rgb(fill))
	bg.CornerRadius = 4
	label := canvas.NewText(text, rgb(ink))
	label.TextSize = 13
	label.TextStyle.Bold = true
	return newPressable(container.NewStack(bg, container.NewCenter(label)), fyne.NewSize(58, 36), 4, tap), label
}

func newToolIcon(res fyne.Resource, tap func()) *pressable {
	img := canvas.NewImageFromResource(theme.NewColoredResource(res, theme.ColorNameForegroundOnPrimary))
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSquareSize(22))
	return newPressable(container.NewCenter(img), fyne.NewSize(40, 48), 4, tap)
}

// fab is the round M button: grey when off, orange when connected.
type fab struct {
	*pressable
	disc *canvas.Circle
}

func newFab(tap func()) *fab {
	disc := canvas.NewCircle(colFabOff)
	m := canvas.NewText("M", color.White)
	m.TextSize = 26
	m.TextStyle.Bold = true
	return &fab{newPressable(container.NewStack(disc, container.NewCenter(m)), fyne.NewSquareSize(56), 28, tap), disc}
}

func (f *fab) SetOn(on bool) {
	f.disc.FillColor = colFabOff
	if on {
		f.disc.FillColor = colType
	}
	f.disc.Refresh()
}

// --- server card ------------------------------------------------------------

type configRow struct {
	widget.BaseWidget
	card, bar            *canvas.Rectangle
	name                 *widget.Label
	sub, prov, ping, typ *canvas.Text
}

func newConfigRow() *configRow {
	small := func(c color.Color) *canvas.Text {
		t := canvas.NewText("", c)
		t.TextSize = 11
		return t
	}
	r := &configRow{
		card: canvas.NewRectangle(color.Transparent),
		bar:  canvas.NewRectangle(color.Transparent),
		name: widget.NewLabel(""),
		sub:  small(color.Gray{Y: 0x88}),
		prov: small(colSub),
		ping: small(colPing),
		typ:  small(colType),
	}
	r.card.CornerRadius = 5
	r.card.StrokeWidth = 1
	r.bar.CornerRadius = 3
	r.bar.SetMinSize(fyne.NewSize(8, 1))
	r.name.Truncation = fyne.TextTruncateEllipsis
	r.ping.TextStyle.Bold = true
	r.ExtendBaseWidget(r)
	return r
}

func (r *configRow) CreateRenderer() fyne.WidgetRenderer {
	indent := canvas.NewRectangle(color.Transparent)
	indent.SetMinSize(fyne.NewSize(theme.InnerPadding(), 1))
	left := container.New(layout.NewCustomPaddedLayout(1, 7, 0, 0),
		container.New(layout.NewCustomPaddedVBoxLayout(-5), r.name, container.New(layout.NewCustomPaddedHBoxLayout(0), indent, r.sub)))
	right := container.NewVBox(
		container.NewHBox(layout.NewSpacer(), r.prov, r.ping),
		container.NewHBox(layout.NewSpacer(), r.typ))
	body := container.NewBorder(nil, nil, r.bar, container.New(layout.NewCustomPaddedLayout(0, 0, 4, 10), container.NewCenter(right)), left)
	r.tint()
	return &rowRenderer{widget.NewSimpleRenderer(container.New(layout.NewCustomPaddedLayout(1, 1, 4, 4), container.NewStack(r.card, body))), r}
}

func (r *configRow) tint() {
	r.card.FillColor = theme.Color(colorCard)
	r.card.StrokeColor = theme.Color(colorBorder)
}

// rowRenderer recolours the card when the system switches light and dark.
type rowRenderer struct {
	fyne.WidgetRenderer
	row *configRow
}

func (rr *rowRenderer) Refresh() { rr.row.tint(); rr.WidgetRenderer.Refresh() }
