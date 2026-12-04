package splash

import (
	"math"
	"time"
)

// CRTPowerOn snaps open as a bright horizontal cathode line, expands
// vertically with scanlines, triggers a damped degauss coil wave with
// RGB chromatic fringe, and locks crisp into Ink.
type CRTPowerOn struct{}

// DefaultCRT is the standard CRTPowerOn instance.
var DefaultCRT = CRTPowerOn{}

// Name implements Effect.
func (CRTPowerOn) Name() string { return "crt" }

// Duration implements Effect.
func (CRTPowerOn) Duration() time.Duration { return 2000 * time.Millisecond }

// Frame implements Effect.
func (CRTPowerOn) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (CRTPowerOn{}).Duration()
	if t >= dur {
		return StaticIn(a, s, p)
	}
	if t < 0 {
		t = 0
	}
	p = p.normalized()
	c := newCanvas(s)
	ts := t.Seconds()
	artY := 2 * s.ArtRow
	midX := float64(s.ArtX) + float64(a.W)/2
	midY := float64(artY) + float64(a.H)/2

	// Phase 1 (0.00 - 0.22s): horizontal cathode beam snaps across width.
	if ts < 0.22 {
		f := easeOutCubic(ts / 0.22)
		halfW := int(math.Round(f * float64(a.W) / 2))
		cy := int(math.Round(midY))
		for dx := -halfW; dx <= halfW; dx++ {
			col := p.Hot
			if absInt(dx) > halfW-2 {
				col = p.Warm
			}
			c.SetPixel(int(midX)+dx, cy, col)
		}
		return c.Render()
	}

	// Phase 2 (0.22 - 0.65s): vertical aperture expands from centerline.
	if ts < 0.65 {
		f := easeOutCubic((ts - 0.22) / 0.43)
		halfH := f * (float64(a.H) / 2)
		topEdge := int(math.Floor(midY - halfH))
		botEdge := int(math.Ceil(midY + halfH))
		for y := range a.H {
			py := artY + y
			if float64(py) < midY-halfH || float64(py) > midY+halfH {
				continue
			}
			edgeDist := math.Min(math.Abs(float64(py)-(midY-halfH)), math.Abs(float64(py)-(midY+halfH)))
			for x := range a.W {
				if !a.At(x, y) {
					continue
				}
				col := p.Ink
				if edgeDist < 1.2 || py == topEdge || py == botEdge {
					col = p.Hot
				} else if y%2 == 1 {
					col = mix(p.Ink, p.Warm, 0.35)
				}
				c.SetPixel(s.ArtX+x, py, col)
			}
		}
		return c.Render()
	}

	// Phase 3 (0.65 - 2.00s): degauss coil wobble + RGB chromatic split.
	dt := ts - 0.65
	decay := math.Exp(-3.4 * dt)
	if ts > 1.55 {
		decay *= clamp01(1 - (ts-1.55)/0.45)
	}
	split := int(math.Round(2.6 * decay))
	coreCol := mix(p.Hot, p.Ink, clamp01(dt/0.95))

	// Draw shifted RGB ghost layers first, then crisp core on top.
	if split > 0 {
		for y := range a.H {
			wobble := int(math.Round(3.5 * decay * math.Sin(float64(y)*0.65-dt*18)))
			for x := range a.W {
				if !a.At(x, y) {
					continue
				}
				py := artY + y
				px := s.ArtX + x + wobble
				c.SetPixel(px-split, py, mix(p.Bg, p.Spark, 0.75))
				c.SetPixel(px+split, py, mix(p.Bg, p.Cool, 0.75))
			}
		}
	}

	for y := range a.H {
		wobble := int(math.Round(3.5 * decay * math.Sin(float64(y)*0.65-dt*18)))
		for x := range a.W {
			if !a.At(x, y) {
				continue
			}
			col := coreCol
			// Subtle phosphor scanline shimmer fading out with degauss.
			if decay > 0.15 && y%2 == 1 {
				col = mix(coreCol, p.Warm, 0.25*decay)
			}
			c.SetPixel(s.ArtX+x+wobble, artY+y, col)
		}
	}
	return c.Render()
}

// VHSTracking slices the wordmark into jittering horizontal tape bands
// with RGB chroma bleed and rolling snow/static tracking bars that lock
// cleanly in two stutters.
type VHSTracking struct{}

// DefaultVHS is the standard VHSTracking instance.
var DefaultVHS = VHSTracking{}

// Name implements Effect.
func (VHSTracking) Name() string { return "vhs" }

// Duration implements Effect.
func (VHSTracking) Duration() time.Duration { return 1950 * time.Millisecond }

// Frame implements Effect.
func (VHSTracking) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (VHSTracking{}).Duration()
	if t >= dur {
		return StaticIn(a, s, p)
	}
	if t < 0 {
		t = 0
	}
	p = p.normalized()
	c := newCanvas(s)
	ts := t.Seconds()
	frame := uint64(t / frameStep)
	artY := 2 * s.ArtRow

	// Tracking amplitude steps down at two crisp lock stutters (0.85s, 1.35s).
	amp := 1.0
	switch {
	case ts >= 1.55:
		amp = 0
	case ts >= 1.35:
		amp = 0.28 * (1 - clamp01((ts-1.35)/0.20))
	case ts >= 0.85:
		amp = 0.58
	}

	// Render wordmark bands with horizontal tape offset and RGB chroma bleed.
	chroma := int(math.Round(2.2 * amp))
	coreCol := mix(p.Hot, p.Ink, clamp01(ts/1.45))

	for y := range a.H {
		band := y / 2
		// Occasional horizontal dropout scanline early in tracking.
		if amp > 0.5 && hash3(frame, uint64(band), 0xE1)%11 == 0 {
			continue
		}
		jitter := (hashFloat(frame, uint64(band), 0xE2)*2 - 1) * 5.0 * amp
		if amp > 0 && hash3(frame, uint64(band), 0xE3)%5 == 0 {
			jitter *= 2.0
		}
		shift := int(math.Round(jitter))

		for x := range a.W {
			if !a.At(x, y) {
				continue
			}
			px := s.ArtX + x + shift
			py := artY + y
			if chroma > 0 {
				c.SetPixel(px-chroma, py, mix(p.Bg, p.Cool, 0.70))
				c.SetPixel(px+chroma, py, mix(p.Bg, p.Spark, 0.70))
			}
			c.SetPixel(px, py, coreCol)
		}
	}

	// Rolling VHS snow/tracking bands across the stage.
	if amp > 0 && s.Rows > 0 {
		bar1 := int(math.Mod(ts*14, float64(s.Rows)))
		bar2 := int(math.Mod(ts*9+float64(s.Rows)/2, float64(s.Rows)))
		snow := []string{"░", "▒", "▓"}
		for row := range s.Rows {
			inBar := absInt(row-bar1) <= 1 || (amp > 0.45 && row == bar2)
			for x := range s.W {
				h := hash3(frame, uint64(x), uint64(row))
				if inBar && h%3 != 0 {
					glyph := snow[h%3]
					col := p.Dim
					if h%5 == 0 {
						col = p.Hot
					} else if h%4 == 0 {
						col = p.Cool
					}
					c.SetFront(x, row, glyph, col)
				} else if amp > 0.5 && h%29 == 0 {
					c.SetBack(x, row, "·", p.Dim)
				}
			}
		}
	}
	return c.Render()
}

// BayerDither dissolves the wordmark in via a classic 4×4 ordered Bayer
// matrix while stepping newly lit pixels through a 5-stop VGA palette
// cycle and finishing with a diagonal metallic sheen.
type BayerDither struct{}

// DefaultDither is the standard BayerDither instance.
var DefaultDither = BayerDither{}

// Name implements Effect.
func (BayerDither) Name() string { return "dither" }

// Duration implements Effect.
func (BayerDither) Duration() time.Duration { return 1750 * time.Millisecond }

var bayer4 = [4][4]float64{
	{0, 8, 2, 10},
	{12, 4, 14, 6},
	{3, 11, 1, 9},
	{15, 7, 13, 5},
}

// Frame implements Effect.
func (BayerDither) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (BayerDither{}).Duration()
	if t >= dur {
		return StaticIn(a, s, p)
	}
	if t < 0 {
		t = 0
	}
	p = p.normalized()
	c := newCanvas(s)
	ts := t.Seconds()
	artY := 2 * s.ArtRow

	const (
		revealEnd  = 1.15
		cycleDur   = 0.42
		sheenStart = 1.15
		sheenDur   = 0.60
	)

	for y := range a.H {
		for x := range a.W {
			if !a.At(x, y) {
				continue
			}
			b := bayer4[y&3][x&3] / 16.0
			horiz := float64(x) / float64(max(1, a.W-1))
			revealAt := (b*0.65 + horiz*0.35) * (revealEnd - 0.15)
			age := ts - revealAt
			if age < 0 {
				continue
			}
			// Quantized 5-stop VGA palette cycle into Ink.
			step := int((age / cycleDur) * 4)
			var col = p.Ink
			switch step {
			case 0:
				col = p.Cool
			case 1:
				col = p.Spark
			case 2:
				col = p.Warm
			case 3:
				col = p.Hot
			default:
				col = p.Ink
			}

			// Diagonal specular sheen sweep after the dither finishes.
			if ts >= sheenStart {
				diag := float64(x) + float64(y)*1.5
				maxDiag := float64(a.W) + float64(a.H)*1.5
				center := ((ts-sheenStart)/sheenDur)*(maxDiag+14) - 7
				d := math.Abs(diag - center)
				if d < 5.0 {
					col = mix(col, p.Hot, 1.0-d/5.0)
				}
			}
			c.SetPixel(s.ArtX+x, artY+y, col)
		}
	}
	return c.Render()
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
