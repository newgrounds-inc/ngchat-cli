package splash

import (
	"image/color"
	"math"
	"time"

	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
)

// Palette is the handful of roles an effect paints with, so an effect
// is written once against roles and every theme lights it its own way.
type Palette struct {
	// Ink is the color the art settles on.
	Ink color.Color
	// Hot is the brightest color, used for flashes and peaks.
	Hot color.Color
	// Warm sits between Hot and Ink while a pixel cools.
	Warm color.Color
	// Spark is for debris, RGB red/magenta channels, and fire bases.
	Spark color.Color
	// Cool carries cyan/blue channels, plasma contrast, and horizons.
	Cool color.Color
	// Phosphor is CRT/Matrix green.
	Phosphor color.Color
	// Dim is a subdued secondary tone for grids and trails.
	Dim color.Color
	// Bg is the theme base color used strictly as a fade-out target for
	// foreground particles, never painted as a full-screen background.
	Bg color.Color
}

// FromTheme maps theme roles onto the palette.
func FromTheme(t theme.Theme) Palette {
	return Palette{
		Ink:      t.Primary,
		Hot:      t.BaseContent,
		Warm:     t.Warning,
		Spark:    t.Accent,
		Cool:     t.Info,
		Phosphor: t.Success,
		Dim:      t.Secondary,
		Bg:       t.Base100,
	}
}

// normalized fills any nil optional role from neighboring roles so partial
// Palette literals in tests or callers never fail during blending.
func (p Palette) normalized() Palette {
	if p.Ink == nil {
		p.Ink = color.RGBA{0xf7, 0x9d, 0x34, 0xff}
	}
	if p.Hot == nil {
		p.Hot = p.Ink
	}
	if p.Warm == nil {
		p.Warm = p.Ink
	}
	if p.Spark == nil {
		p.Spark = p.Warm
	}
	if p.Cool == nil {
		p.Cool = p.Spark
	}
	if p.Phosphor == nil {
		p.Phosphor = p.Cool
	}
	if p.Dim == nil {
		p.Dim = p.Warm
	}
	if p.Bg == nil {
		p.Bg = color.RGBA{0x0c, 0x0d, 0x11, 0xff}
	}
	return p
}

// Stage describes the terminal region an effect draws into and where the
// wordmark lands inside it. W and Rows are terminal cell counts; ArtX and
// ArtRow locate the wordmark's top-left cell inside the stage. Pixel
// coordinates span [0, W) × [0, 2*Rows), with the wordmark anchored at
// (ArtX, 2*ArtRow).
type Stage struct {
	W, Rows      int
	ArtX, ArtRow int
}

// TightStage returns a stage sized tightly to a, used where the wordmark
// sits above another widget (such as the login form).
func TightStage(a Art) Stage { return Stage{W: a.W, Rows: a.Rows()} }

// Effect animates an Art. Frame is a pure function of t, so the UI can
// call it at whatever rate it likes and a test can pin any instant.
type Effect interface {
	// Name identifies the effect in help text and CLI flags.
	Name() string
	// Duration is when Frame stops changing; Frame at or past it must
	// equal StaticIn.
	Duration() time.Duration
	// Frame renders the art at elapsed time t: exactly s.Rows lines,
	// each s.W cells wide, ANSI-styled.
	Frame(a Art, s Stage, p Palette, t time.Duration) []string
}

// Static is the art fully drawn in Ink on a tight stage, the frame every
// effect ends on when tight.
func Static(a Art, p Palette) []string {
	return StaticIn(a, TightStage(a), p)
}

// StaticIn is the art fully drawn in Ink anchored at (s.ArtX, 2*s.ArtRow)
// inside s, the frame every effect ends on.
func StaticIn(a Art, s Stage, p Palette) []string {
	p = p.normalized()
	c := newCanvas(s)
	artY := 2 * s.ArtRow
	for y := range a.H {
		for x := range a.W {
			if a.At(x, y) {
				c.SetPixel(s.ArtX+x, artY+y, p.Ink)
			}
		}
	}
	return c.Render()
}

// sameColor reports whether two non-nil/nil colors represent the same sRGB
// RGBA quadruple.
func sameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return color.RGBAModel.Convert(a) == color.RGBAModel.Convert(b)
}

// mix blends a toward b by t in [0, 1], in sRGB. Linear-light blending
// would be truer, but the ramps here are short and warm-on-warm, where
// the difference is invisible on a terminal.
func mix(a, b color.Color, t float64) color.Color {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	ca := color.RGBAModel.Convert(a).(color.RGBA)
	cb := color.RGBAModel.Convert(b).(color.RGBA)
	lerp := func(x, y uint8) uint8 {
		return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5)
	}
	return color.RGBA{lerp(ca.R, cb.R), lerp(ca.G, cb.G), lerp(ca.B, cb.B), 0xff}
}

// ramp interpolates t in [0, 1] across two or more color stops.
func ramp(t float64, stops ...color.Color) color.Color {
	if len(stops) == 0 {
		return nil
	}
	if len(stops) == 1 || t <= 0 {
		return stops[0]
	}
	if t >= 1 {
		return stops[len(stops)-1]
	}
	scaled := t * float64(len(stops)-1)
	i := int(scaled)
	if i >= len(stops)-1 {
		return stops[len(stops)-1]
	}
	return mix(stops[i], stops[i+1], scaled-float64(i))
}

// hash3 is a SplitMix-style deterministic 64-bit avalanche hash.
func hash3(a, b, c uint64) uint64 {
	h := a*0x9E3779B97F4A7C15 ^ b*0xBF58476D1CE4E5B9 ^ c*0x94D049BB133111EB
	h ^= h >> 30
	h *= 0xBF58476D1CE4E5B9
	h ^= h >> 27
	h *= 0x94D049BB133111EB
	h ^= h >> 31
	return h
}

// hashFloat maps three integer coordinates to a deterministic float in [0, 1).
func hashFloat(a, b, c uint64) float64 {
	return float64(hash3(a, b, c)>>11) / float64(uint64(1)<<53)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func easeOutCubic(t float64) float64 {
	t = clamp01(t)
	u := 1 - t
	return 1 - u*u*u
}

func easeOutQuart(t float64) float64 {
	t = clamp01(t)
	u := 1 - t
	return 1 - u*u*u*u
}

func easeInOutCubic(t float64) float64 {
	t = clamp01(t)
	if t < 0.5 {
		return 4 * t * t * t
	}
	u := -2*t + 2
	return 1 - (u*u*u)/2
}

func easeInQuad(t float64) float64 {
	t = clamp01(t)
	return t * t
}

// valueNoise returns smooth 2D deterministic noise in [0, 1] for shaders.
func valueNoise(x, y float64) float64 {
	ix, iy := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(ix), y-float64(iy)
	sx := fx * fx * (3 - 2*fx)
	sy := fy * fy * (3 - 2*fy)
	n00 := hashFloat(uint64(ix), uint64(iy), 0x101)
	n10 := hashFloat(uint64(ix+1), uint64(iy), 0x101)
	n01 := hashFloat(uint64(ix), uint64(iy+1), 0x101)
	n11 := hashFloat(uint64(ix+1), uint64(iy+1), 0x101)
	nx0 := n00 + (n10-n00)*sx
	nx1 := n01 + (n11-n01)*sx
	return nx0 + (nx1-nx0)*sy
}
