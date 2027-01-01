package ui

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"sync"
	"time"

	fyne "fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The artwork and the accent colours come from the MahsaNG Android app
// (https://github.com/GFW-knocker/MahsaNG, GPL-3.0). The neutral colours are
// taken from the artwork.

//go:embed artwork.png
var artworkPNG []byte

func rgb(hex uint32) color.NRGBA {
	return color.NRGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 0xff}
}

var colOrange = rgb(0xF97910) // the connected M button

const (
	colorCard     fyne.ThemeColorName = "mahsaCard"
	colorHover    fyne.ThemeColorName = "mahsaCardHover"
	colorMuted    fyne.ThemeColorName = "mahsaMuted"
	colorFaint    fyne.ThemeColorName = "mahsaFaint"
	colorStrong   fyne.ThemeColorName = "mahsaStrong"   // filled buttons
	colorOnStrong fyne.ThemeColorName = "mahsaOnStrong" // text on them
	colorTint     fyne.ThemeColorName = "mahsaTint"     // soft orange
	colorOnTint   fyne.ThemeColorName = "mahsaOnTint"
	colorGood     fyne.ThemeColorName = "mahsaGood"
	colorFair     fyne.ThemeColorName = "mahsaFair"
	colorPoor     fyne.ThemeColorName = "mahsaPoor"
)

// palette holds each colour's light and dark value.
var palette = map[fyne.ThemeColorName][2]uint32{
	theme.ColorNameBackground:          {0xEEF1EC, 0x1D201E},
	theme.ColorNameForeground:          {0x1E2321, 0xE8ECE8},
	theme.ColorNameDisabled:            {0x66706A, 0xA3ADA6}, // also the second line of a row
	theme.ColorNamePrimary:             {0xB4500A, 0xFF9A45},
	theme.ColorNameHyperlink:           {0xB4500A, 0xFF9A45},
	theme.ColorNameForegroundOnPrimary: {0xFFFFFF, 0x1D201E},
	theme.ColorNameOverlayBackground:   {0xFFFFFF, 0x2B2F2C},
	theme.ColorNameMenuBackground:      {0xFFFFFF, 0x2B2F2C},
	colorCard:                          {0xFFFFFF, 0x2B2F2C},
	colorHover:                         {0xF8FAF7, 0x343935},
	colorMuted:                         {0x66706A, 0xA3ADA6},
	colorFaint:                         {0xD5DBD4, 0x454C47},
	colorStrong:                        {0x2B2B2B, 0xE8ECE8},
	colorOnStrong:                      {0xFFFFFF, 0x1D201E},
	colorTint:                          {0xFFE8D4, 0x4B3220},
	colorOnTint:                        {0xA34506, 0xFFB87D},
	colorGood:                          {0x00794F, 0x3CCB94},
	colorFair:                          {0xA65F00, 0xF2B04A},
	colorPoor:                          {0xC62F2F, 0xFF8A80},
}

type look struct {
	fyne.Theme
	dark *bool // overrides the system setting; used by tests
}

func newLook() fyne.Theme { return look{Theme: theme.DefaultTheme()} }

func (l look) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if l.dark != nil {
		v = theme.VariantLight
		if *l.dark {
			v = theme.VariantDark
		}
	}
	if n == theme.ColorNameSelection || n == theme.ColorNameHover {
		return color.Transparent // server cards draw their own states
	}
	if c, ok := palette[n]; ok {
		if v == theme.VariantDark {
			return rgb(c[1])
		}
		return rgb(c[0])
	}
	return l.Theme.Color(n, v)
}

func isDark() bool {
	return theme.Color(theme.ColorNameBackground) == color.Color(rgb(palette[theme.ColorNameBackground][1]))
}

// --- artwork ----------------------------------------------------------------

// scene is the artwork prepared for the top panel: the picture with its left
// edge faded out, and the backdrop that continues that edge across the panel.
type scene struct{ art, backdrop image.Image }

var scenes = sync.OnceValue(func() (out [2]scene) {
	src, err := png.Decode(bytes.NewReader(artworkPNG))
	if err != nil {
		panic("embedded artwork: " + err.Error())
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	edge := make([][3]float64, h) // average colour of the left edge, per row
	for y := range edge {
		for x := 0; x < 6; x++ {
			r, g, bl, _ := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			edge[y][0] += float64(r>>8) / 6
			edge[y][1] += float64(g>>8) / 6
			edge[y][2] += float64(bl>>8) / 6
		}
	}
	for i, dim := range []float64{1, 0.42} {
		art := image.NewNRGBA(image.Rect(0, 0, w, h))
		back := image.NewNRGBA(image.Rect(0, 0, 4, h))
		for y := 0; y < h; y++ {
			var sum [3]float64
			n := 0.0
			for k := max(0, y-30); k <= min(h-1, y+30); k++ {
				for c := range sum {
					sum[c] += edge[k][c]
				}
				n++
			}
			for x := 0; x < 4; x++ {
				back.SetNRGBA(x, y, color.NRGBA{uint8(sum[0] / n * dim), uint8(sum[1] / n * dim), uint8(sum[2] / n * dim), 255})
			}
			for x := 0; x < w; x++ {
				r, g, bl, _ := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
				t := min(1, float64(x)/float64(w)/0.14)
				art.SetNRGBA(x, y, color.NRGBA{uint8(float64(r>>8) * dim), uint8(float64(g>>8) * dim),
					uint8(float64(bl>>8) * dim), uint8(255 * t * t * (3 - 2*t))})
			}
		}
		out[i] = scene{art, back}
	}
	return out
})

// --- building blocks --------------------------------------------------------

// themed re-applies colours whenever it is refreshed, which includes the system
// switching between light and dark.
type themed struct {
	widget.BaseWidget
	content fyne.CanvasObject
	apply   func()
}

func newThemed(content fyne.CanvasObject, apply func()) *themed {
	t := &themed{content: content, apply: apply}
	t.ExtendBaseWidget(t)
	return t
}

func (t *themed) CreateRenderer() fyne.WidgetRenderer {
	t.apply()
	return &themedRenderer{widget.NewSimpleRenderer(t.content), t.apply}
}

type themedRenderer struct {
	fyne.WidgetRenderer
	apply func()
}

func (r *themedRenderer) Refresh() { r.apply(); r.WidgetRenderer.Refresh() }

func pad(top, bottom, left, right float32, o fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedLayout(top, bottom, left, right), o)
}

func newText(size float32, bold bool) *canvas.Text {
	t := canvas.NewText("", color.Black)
	t.TextSize = size
	t.TextStyle.Bold = bold
	return t
}

// pressable is a clickable area around any content.
type pressable struct {
	widget.BaseWidget
	content fyne.CanvasObject
	shade   *canvas.Rectangle
	min     fyne.Size
	onTap   func()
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
	if p.onTap != nil {
		p.onTap()
	}
}
func (p *pressable) Cursor() desktop.Cursor { return desktop.PointerCursor }
func (p *pressable) paint(c color.Color)    { p.shade.FillColor = c; p.shade.Refresh() }
func (p *pressable) MouseIn(*desktop.MouseEvent) {
	p.paint(color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0x30})
}
func (p *pressable) MouseMoved(*desktop.MouseEvent) {}
func (p *pressable) MouseOut()                      { p.paint(color.Transparent) }

// pill is a rounded text button.
type pill struct {
	*pressable
	bg   *canvas.Rectangle
	text *canvas.Text
}

func newPill(text string, size fyne.Size, tap func()) *pill {
	b := &pill{bg: canvas.NewRectangle(color.Transparent), text: newText(13, true)}
	b.text.Text = text
	b.bg.CornerRadius = size.Height / 2
	b.pressable = newPressable(container.NewStack(b.bg, pad(0, 0, 14, 14, container.NewCenter(b.text))), size, size.Height/2, tap)
	return b
}

// color sets the fill and text colours; an empty fill leaves only the text.
func (b *pill) color(fill, ink fyne.ThemeColorName) {
	b.bg.FillColor = color.Transparent
	if fill != "" {
		b.bg.FillColor = theme.Color(fill)
	}
	b.text.Color = theme.Color(ink)
}

func newToolIcon(res fyne.Resource, tap func()) *pressable {
	img := canvas.NewImageFromResource(theme.NewThemedResource(res))
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSquareSize(20))
	return newPressable(container.NewCenter(img), fyne.NewSquareSize(36), 18, tap)
}

// --- M button ---------------------------------------------------------------

const mSize = 124

// mButton is the one main control: dark when off, orange when connected. The
// ring around it shows progress while work is under way.
type mButton struct {
	*pressable
	disc *canvas.Circle
	ring *canvas.Circle
	arc  *canvas.Arc
	spin *fyne.Animation
	busy bool
}

func newMButton(tap func()) *mButton {
	m := &mButton{disc: canvas.NewCircle(color.Black), ring: canvas.NewCircle(color.Transparent), arc: canvas.NewArc(0, 90, 0.9, colOrange)}
	letter := canvas.NewText("M", color.White)
	letter.TextSize = 44
	letter.TextStyle.Bold = true
	m.ring.StrokeWidth = 3
	m.pressable = newPressable(container.NewStack(pad(2, 2, 2, 2, m.ring), m.arc,
		pad(12, 12, 12, 12, container.NewStack(m.disc, container.NewCenter(letter)))), fyne.NewSquareSize(mSize), mSize/2, tap)
	m.spin = fyne.NewAnimation(1200*time.Millisecond, func(p float32) { m.sweep(p*360, p*360+90) })
	m.spin.RepeatCount = fyne.AnimationRepeatForever
	m.spin.Curve = fyne.AnimationLinear
	m.arc.Hide()
	return m
}

func (m *mButton) sweep(from, to float32) {
	m.arc.StartAngle, m.arc.EndAngle = from, to
	m.arc.Refresh()
}

// progress shows a fraction from 0 to 1; a negative value means "unknown" and
// turns the ring instead.
func (m *mButton) progress(p float32) {
	if p < 0 {
		if !m.busy {
			m.spin.Start()
		}
		m.busy = true
	} else {
		if m.busy {
			m.spin.Stop()
		}
		m.busy = false
		m.sweep(0, 360*min(1, p))
	}
	m.arc.Show()
}

func (m *mButton) idle() {
	if m.busy {
		m.spin.Stop()
	}
	m.busy = false
	m.arc.Hide()
}

func (m *mButton) tint(on bool) {
	m.disc.FillColor = rgb(0x2B2B2B)
	m.ring.StrokeColor = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x70}
	if on {
		m.disc.FillColor = colOrange
		m.ring.StrokeColor = colOrange
	}
	m.disc.Refresh()
	m.ring.Refresh()
}

// --- top panel --------------------------------------------------------------

const heroHeight = 268

// heroLayout puts the square artwork at the right edge and centres the controls
// in the space left of it. Objects: backdrop, artwork, controls, tools.
type heroLayout struct{}

func (heroLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(450, heroHeight) }
func (heroLayout) Layout(o []fyne.CanvasObject, s fyne.Size) {
	o[0].Resize(s)
	o[1].Resize(fyne.NewSquareSize(s.Height))
	o[1].Move(fyne.NewPos(s.Width-s.Height, 0))
	column := min(s.Width-s.Height+8, 320)
	height := o[2].MinSize().Height
	o[2].Resize(fyne.NewSize(column, height))
	o[2].Move(fyne.NewPos((s.Width-s.Height+8-column)/2, max(0, (s.Height-height)/2)))
	tools := o[3].MinSize()
	o[3].Resize(tools)
	o[3].Move(fyne.NewPos(s.Width-tools.Width-8, 8))
}

// --- server card ------------------------------------------------------------

type signalBars struct {
	*fyne.Container
	bars [4]*canvas.Rectangle
}

type signalLayout struct{}

func (signalLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(19, 16) }
func (signalLayout) Layout(o []fyne.CanvasObject, s fyne.Size) {
	for i, b := range o {
		h := float32(4 + 4*i)
		b.Resize(fyne.NewSize(4, h))
		b.Move(fyne.NewPos(float32(i)*5, (s.Height+16)/2-h))
	}
}

func newSignal() *signalBars {
	s := &signalBars{Container: container.New(signalLayout{})}
	for i := range s.bars {
		s.bars[i] = canvas.NewRectangle(color.Transparent)
		s.bars[i].CornerRadius = 1.5
		s.Add(s.bars[i])
	}
	return s
}

func (s *signalBars) set(level int, c fyne.ThemeColorName) {
	for i, b := range s.bars {
		b.FillColor = theme.Color(colorFaint)
		if i < level {
			b.FillColor = theme.Color(c)
		}
	}
}

// configRow is one server in the list. Its look is a pure function of these
// fields, applied on every refresh.
type configRow struct {
	widget.BaseWidget
	card      *canvas.Rectangle
	flag      *canvas.Text
	name      *widget.Label
	sub       *widget.Label
	bars      *signalBars
	ping      *canvas.Text
	connect   *pill
	level     int
	tone      fyne.ThemeColorName
	selected  bool
	connected bool
	hovered   bool
}

func newConfigRow() *configRow {
	r := &configRow{
		card: canvas.NewRectangle(color.Transparent), flag: newText(25, false),
		name: widget.NewLabel(""), sub: widget.NewLabel(""),
		bars: newSignal(), ping: newText(13, true), tone: colorMuted,
	}
	r.card.CornerRadius = 12
	r.name.TextStyle.Bold = true
	r.name.Truncation = fyne.TextTruncateEllipsis
	r.sub.Truncation = fyne.TextTruncateEllipsis
	r.sub.SizeName = theme.SizeNameCaptionText
	r.sub.Importance = widget.LowImportance
	r.connect = newPill("Connect", fyne.NewSize(84, 30), nil)
	r.ExtendBaseWidget(r)
	return r
}

func (r *configRow) CreateRenderer() fyne.WidgetRenderer {
	words := container.New(layout.NewCustomPaddedVBoxLayout(-13), r.name, r.sub)
	width := canvas.NewRectangle(color.Transparent)
	width.SetMinSize(fyne.NewSize(44, 1))
	flag := container.NewStack(width, container.NewCenter(r.flag))
	right := container.NewHBox(container.NewCenter(r.bars.Container), container.NewCenter(r.ping), pad(0, 0, 4, 0, container.NewCenter(r.connect)))
	body := container.NewBorder(nil, nil, flag, pad(0, 0, 0, 10, right), words)
	r.tint()
	return &themedRenderer{widget.NewSimpleRenderer(pad(3, 3, 12, 12, container.NewStack(r.card, pad(2, 2, 4, 0, body)))), r.tint}
}

func (r *configRow) tint() {
	r.card.FillColor = theme.Color(colorCard)
	if r.hovered {
		r.card.FillColor = theme.Color(colorHover)
	}
	r.card.StrokeWidth = 0
	if r.selected || r.connected {
		r.card.StrokeWidth = 2
		r.card.StrokeColor = colOrange
	}
	r.flag.Color = theme.Color(theme.ColorNameForeground)
	r.ping.Color = theme.Color(r.tone)
	r.bars.set(r.level, r.tone)
	r.connect.color(colorTint, colorOnTint)
	r.connect.Hidden = !r.selected || r.connected
	r.bars.Hidden = r.level == 0
}

func (r *configRow) MouseIn(*desktop.MouseEvent)    { r.hovered = true; r.Refresh() }
func (r *configRow) MouseMoved(*desktop.MouseEvent) {}
func (r *configRow) MouseOut()                      { r.hovered = false; r.Refresh() }
