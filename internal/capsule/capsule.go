// Package capsule draws typed's "capsule equalizer" mark: a rounded pill
// filled with a teal-to-blue gradient and white bars that move with the
// microphone level. The same drawing code produces the tray icons (via
// cmd/genicons) and the on-screen recording overlay, so both stay identical.
package capsule

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/vector"
)

// BarCount is the number of bars in the full-size mark.
const BarCount = 5

// Bar height model, as fractions of the pill height.
const (
	barBaseFrac  = 0.143 // resting height of every bar
	barAmpFrac   = 0.536 // extra height at full level for the center bar
	barWidthFrac = 0.134
	barStepFrac  = 0.241 // center-to-center distance between bars
)

var barWeights = [BarCount]float64{0.55, 0.82, 1, 0.82, 0.55}

var (
	recFrom  = color.RGBA{0x00, 0xc2, 0xa8, 0xff}
	recTo    = color.RGBA{0x00, 0x91, 0xff, 0xff}
	idleFrom = color.RGBA{0x9a, 0xa1, 0xad, 0xff}
	idleTo   = color.RGBA{0x6c, 0x73, 0x80, 0xff}
	barWhite = image.NewUniform(color.RGBA{0xff, 0xff, 0xff, 0xff})
)

// Frame is one moment of the animation.
type Frame struct {
	Level     float64 // smoothed visual level in [0,1]
	Time      float64 // seconds; drives the per-bar motion
	Recording bool    // false draws the grey idle variant with resting bars
}

// barEnvelope returns the motion multiplier of bar i at time t, in [0.1, 1].
func barEnvelope(i int, t float64) float64 {
	return 0.55 + 0.45*math.Sin(t*(6+float64(i))+float64(i)*1.7)
}

// BarFractions returns each bar's height as a fraction of the pill height.
// Idle frames and silent frames keep every bar at the resting height.
func BarFractions(f Frame) [BarCount]float64 {
	var out [BarCount]float64
	level := clampUnit(f.Level)
	for i := range out {
		out[i] = barBaseFrac
		if f.Recording {
			out[i] += barAmpFrac * level * barEnvelope(i, f.Time) * barWeights[i]
		}
	}
	return out
}

// DrawOverlay renders the recording overlay into dst. The pill is centered
// with a soft drop shadow in the margin, so dst should be transparent and a
// little larger than the pill (see OverlayPill).
func DrawOverlay(dst *image.RGBA, f Frame) {
	clear(dst.Pix)
	x, y, w, h := OverlayPill(dst.Bounds().Dx(), dst.Bounds().Dy())
	r := h / 2

	// Faint contact shadow so the pill separates from light backgrounds
	// without drawing attention.
	for i, a := range []uint8{22, 10} {
		grow := float64(i+1) * 0.8
		fillRoundRect(dst, image.NewUniform(color.RGBA{0, 0, 0, a}),
			x-grow, y-grow+1.5, w+2*grow, h+2*grow, r+grow)
	}

	from, to := gradientColors(f.Recording)
	fillRoundRect(dst, newLinearGradient(dst.Bounds(), x, y, x+w, y+h, from, to), x, y, w, h, r)

	fr := BarFractions(f)
	bw := h * 0.15 // a touch bolder than the icon so it reads at a glance
	// The overlay pill is wider than the icon's, so spread the bars with the
	// width (same ratio as the design mock-up) instead of bunching them.
	step := math.Min(w*0.153, h*0.46)
	cx, cy := x+w/2, y+h/2
	for i, frac := range fr {
		bh := h * frac
		bx := cx + float64(i-BarCount/2)*step - bw/2
		fillRoundRect(dst, barWhite, bx, cy-bh/2, bw, bh, bw/2)
	}
}

// OverlayPill returns the pill rectangle inside an overlay canvas of the
// given size, leaving room on every side for the shadow.
func OverlayPill(canvasW, canvasH int) (x, y, w, h float64) {
	const margin = 4
	return margin, margin - 1, float64(canvasW) - 2*margin, float64(canvasH) - 2*margin
}

func gradientColors(recording bool) (color.RGBA, color.RGBA) {
	if recording {
		return recFrom, recTo
	}
	return idleFrom, idleTo
}

// fillRoundRect fills an anti-aliased rounded rectangle with src.
func fillRoundRect(dst *image.RGBA, src image.Image, x, y, w, h, r float64) {
	if w <= 0 || h <= 0 {
		return
	}
	b := dst.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	z.DrawOp = draw.Over
	roundRectPath(z, x, y, w, h, r)
	z.Draw(dst, b, src, b.Min)
}

func roundRectPath(z *vector.Rasterizer, x, y, w, h, r float64) {
	r = math.Max(0, math.Min(r, math.Min(w/2, h/2)))
	const k = 0.5522847498 // cubic approximation of a quarter circle
	p := func(v float64) float32 { return float32(v) }
	z.MoveTo(p(x+r), p(y))
	z.LineTo(p(x+w-r), p(y))
	z.CubeTo(p(x+w-r+k*r), p(y), p(x+w), p(y+r-k*r), p(x+w), p(y+r))
	z.LineTo(p(x+w), p(y+h-r))
	z.CubeTo(p(x+w), p(y+h-r+k*r), p(x+w-r+k*r), p(y+h), p(x+w-r), p(y+h))
	z.LineTo(p(x+r), p(y+h))
	z.CubeTo(p(x+r-k*r), p(y+h), p(x), p(y+h-r+k*r), p(x), p(y+h-r))
	z.LineTo(p(x), p(y+r))
	z.CubeTo(p(x), p(y+r-k*r), p(x+r-k*r), p(y), p(x+r), p(y))
	z.ClosePath()
}

// linearGradient is an opaque image whose color runs from `from` at
// (x0,y0) to `to` at (x1,y1).
type linearGradient struct {
	bounds         image.Rectangle
	x0, y0, dx, dy float64
	len2           float64
	from, to       color.RGBA
}

func newLinearGradient(bounds image.Rectangle, x0, y0, x1, y1 float64, from, to color.RGBA) *linearGradient {
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		l2 = 1
	}
	return &linearGradient{bounds: bounds, x0: x0, y0: y0, dx: dx, dy: dy, len2: l2, from: from, to: to}
}

func (g *linearGradient) ColorModel() color.Model { return color.RGBAModel }
func (g *linearGradient) Bounds() image.Rectangle { return g.bounds }
func (g *linearGradient) At(x, y int) color.Color {
	t := clampUnit(((float64(x)+0.5-g.x0)*g.dx + (float64(y)+0.5-g.y0)*g.dy) / g.len2)
	lerp := func(a, b uint8) uint8 { return uint8(math.Round(float64(a) + (float64(b)-float64(a))*t)) }
	return color.RGBA{lerp(g.from.R, g.to.R), lerp(g.from.G, g.to.G), lerp(g.from.B, g.to.B), 0xff}
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Max(0, math.Min(1, v))
}
