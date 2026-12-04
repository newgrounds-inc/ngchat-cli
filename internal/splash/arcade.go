package splash

import (
	"math"
	"time"
)

// StarfieldWarp rushes a 3D starfield outward from the center while the
// wordmark's own pixels curve inward from warp space and lock into place
// with a radial shockwave flash.
type StarfieldWarp struct{}

// DefaultWarp is the standard StarfieldWarp instance.
var DefaultWarp = StarfieldWarp{}

// Name implements Effect.
func (StarfieldWarp) Name() string { return "warp" }

// Duration implements Effect.
func (StarfieldWarp) Duration() time.Duration { return 1900 * time.Millisecond }

// Frame implements Effect.
func (StarfieldWarp) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (StarfieldWarp{}).Duration()
	if t >= dur {
		return StaticIn(a, s, p)
	}
	if t < 0 {
		t = 0
	}
	p = p.normalized()
	c := newCanvas(s)

	cx := float64(s.ArtX) + float64(a.W)/2
	cy := float64(2*s.ArtRow) + float64(a.H)/2
	ts := t.Seconds()

	// Ambient 3D warp starfield in full-stage margins.
	if s.W > a.W || s.Rows > a.Rows() {
		starFade := 1 - clamp01((ts-1.15)/0.40)
		if starFade > 0 {
			const numStars = 72
			maxR := math.Hypot(float64(s.W)/2, float64(s.Rows))
			for i := range numStars {
				ang := hashFloat(uint64(i), 11, 1) * 2 * math.Pi
				speed := 0.55 + hashFloat(uint64(i), 12, 2)*0.85
				phase := hashFloat(uint64(i), 13, 3)
				z := math.Mod(phase+ts*speed, 1.0)
				r := z * z * maxR
				sx := int(cx + math.Cos(ang)*r)
				sy := int(float64(s.Rows)/2 + math.Sin(ang)*r*0.55)
				glyph := "·"
				col := mix(p.Bg, p.Dim, starFade)
				if z > 0.72 {
					glyph = "×"
					col = mix(p.Bg, p.Hot, starFade)
				} else if z > 0.42 {
					glyph = "+"
					col = mix(p.Bg, p.Cool, starFade)
				}
				c.SetBack(sx, sy, glyph, col)
			}
		}
	}

	// Wordmark pixels spiral inward from radial warp positions.
	const flyEnd = 1.40
	maxDist := math.Hypot(float64(a.W)/2, float64(a.H)/2)
	if maxDist < 1 {
		maxDist = 1
	}

	artY := 2 * s.ArtRow
	for y := range a.H {
		for x := range a.W {
			if !a.At(x, y) {
				continue
			}
			tx := float64(s.ArtX + x)
			ty := float64(artY + y)
			dx, dy := tx-cx, ty-cy
			baseR := math.Hypot(dx, dy)
			baseAng := math.Atan2(dy, dx)

			stagger := hashFloat(uint64(x), uint64(y), 0xA1) * 0.28
			arrive := flyEnd - 0.28 + stagger
			prog := clamp01(ts / arrive)
			e := easeOutCubic(prog)

			// Start 3.5-5.5x further out with a gentle swirl twist.
			scaleMul := 1.0 + (1.0-e)*(2.5+hashFloat(uint64(x), uint64(y), 0xA2)*2.0)
			twist := (1.0 - e) * 0.85
			if baseR < 0.5 && prog < 1.0 {
				// Center pixel drifts in from a deterministic radial jitter.
				ang := hashFloat(uint64(x), uint64(y), 0xA3) * 2 * math.Pi
				px := tx + math.Cos(ang)*(1.0-e)*float64(a.W)*0.4
				py := ty + math.Sin(ang)*(1.0-e)*float64(a.H)*0.4
				c.SetPixel(int(math.Round(px)), int(math.Round(py)), p.Hot)
				continue
			}

			curAng := baseAng + twist
			curR := baseR * scaleMul
			px := cx + math.Cos(curAng)*curR
			py := cy + math.Sin(curAng)*curR

			// Short 2-pixel warp trail while in flight.
			if prog < 1.0 {
				for step := 1; step <= 2; step++ {
					tp := clamp01((ts - float64(step)*0.03) / arrive)
					te := easeOutCubic(tp)
					tr := baseR * (1.0 + (1.0-te)*(2.5+hashFloat(uint64(x), uint64(y), 0xA2)*2.0))
					ta := baseAng + (1.0-te)*0.85
					tc := p.Dim
					if step == 1 {
						tc = p.Cool
					}
					c.SetPixel(int(math.Round(cx+math.Cos(ta)*tr)),
						int(math.Round(cy+math.Sin(ta)*tr)), tc)
				}
				col := ramp(prog, p.Cool, p.Warm, p.Hot)
				c.SetPixel(int(math.Round(px)), int(math.Round(py)), col)
				continue
			}

			// Shockwave flash radiating outward after pixels lock in.
			shockDelay := 1.32 + (baseR/maxDist)*0.22
			shockAge := ts - shockDelay
			col := p.Hot
			if shockAge < 0 {
				col = mix(p.Hot, p.Warm, 0.35)
			} else {
				col = ramp(clamp01(shockAge/0.35), p.Hot, p.Warm, p.Ink)
			}
			c.SetPixel(int(tx), int(ty), col)
		}
	}
	return c.Render()
}

// SlitScan interlocks alternating pixel scanlines from opposite sides of
// the stage, leaving glowing horizontal motion trails before a metallic
// sheen sweeps across the locked logo.
type SlitScan struct{}

// DefaultSlitScan is the standard SlitScan instance.
var DefaultSlitScan = SlitScan{}

// Name implements Effect.
func (SlitScan) Name() string { return "slitscan" }

// Duration implements Effect.
func (SlitScan) Duration() time.Duration { return 1750 * time.Millisecond }

// Frame implements Effect.
func (SlitScan) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (SlitScan{}).Duration()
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
		maxStagger = 0.35
		travel     = 0.90
		sheenStart = 1.25
		sheenDur   = 0.50
	)

	for y := range a.H {
		dir := 1 // even rows enter from left (+1)
		startX := -a.W - 4
		if y%2 == 1 {
			dir = -1 // odd rows enter from right (-1)
			startX = s.W + 4
		}
		// Subtle wave stagger per row.
		rowDelay := (float64(y)/float64(max(1, a.H-1)))*0.22 +
			hashFloat(uint64(y), 0xB1, 0)*0.13
		if rowDelay > maxStagger {
			rowDelay = maxStagger
		}
		prog := clamp01((ts - rowDelay) / travel)
		e := easeOutQuart(prog)
		curArtX := float64(startX) + (float64(s.ArtX)-float64(startX))*e

		for x := range a.W {
			if !a.At(x, y) {
				continue
			}
			px := int(math.Round(curArtX)) + x
			py := artY + y

			if prog < 1.0 {
				// 7-pixel fading horizontal trail behind the moving pixel.
				for tr := 7; tr >= 1; tr-- {
					tx := px - dir*tr
					if c.Pixel(tx, py) == nil {
						frac := float64(tr) / 7.0
						var tc = p.Warm
						if dir > 0 {
							tc = ramp(frac, p.Warm, p.Spark, p.Bg)
						} else {
							tc = ramp(frac, p.Warm, p.Cool, p.Bg)
						}
						c.SetPixel(tx, py, tc)
					}
				}
				c.SetPixel(px, py, p.Hot)
				continue
			}

			// Locked in: cool from Hot on lock, then sweep metallic sheen.
			lockAge := ts - (rowDelay + travel)
			col := ramp(clamp01(lockAge/0.25), p.Hot, p.Warm, p.Ink)
			if ts >= sheenStart {
				sheenCenter := ((ts - sheenStart) / sheenDur) * float64(a.W+12) - 6
				dist := math.Abs(float64(x) - sheenCenter)
				if dist < 4.5 {
					glow := 1.0 - dist/4.5
					col = mix(col, p.Hot, glow*0.85)
				}
			}
			c.SetPixel(px, py, col)
		}
	}
	return c.Render()
}

// ShatterRewind opens with a bright center flash, then rewinds scattered
// pixels across the viewport along curved swirl arcs into the wordmark.
type ShatterRewind struct{}

// DefaultShatter is the standard ShatterRewind instance.
var DefaultShatter = ShatterRewind{}

// Name implements Effect.
func (ShatterRewind) Name() string { return "shatter" }

// Duration implements Effect.
func (ShatterRewind) Duration() time.Duration { return 1900 * time.Millisecond }

// Frame implements Effect.
func (ShatterRewind) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (ShatterRewind{}).Duration()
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

	cx := float64(s.ArtX) + float64(a.W)/2
	cy := float64(artY) + float64(a.H)/2

	// Brief opening core flash.
	if ts < 0.16 {
		flash := 1 - ts/0.16
		col := mix(p.Warm, p.Hot, flash)
		c.SetPixel(int(cx), int(cy), col)
		c.SetPixel(int(cx)-1, int(cy), p.Warm)
		c.SetPixel(int(cx)+1, int(cy), p.Warm)
	}

	spreadX := float64(max(s.W, a.W+12)) * 0.48
	spreadY := float64(max(2*s.Rows, a.H+8)) * 0.46

	for y := range a.H {
		for x := range a.W {
			if !a.At(x, y) {
				continue
			}
			tx := float64(s.ArtX + x)
			ty := float64(artY + y)

			// Deterministic exploded starting point across the viewport.
			ang := hashFloat(uint64(x), uint64(y), 0xC1) * 2 * math.Pi
			rad := 0.35 + hashFloat(uint64(x), uint64(y), 0xC2)*0.65
			sx := cx + math.Cos(ang)*spreadX*rad
			sy := cy + math.Sin(ang)*spreadY*rad

			// Quadratic Bezier control point for curved swirl rewind.
			spin := (hashFloat(uint64(x), uint64(y), 0xC3) - 0.5) * 2.2
			mx := (sx+tx)/2 - (ty-sy)*0.35*spin
			my := (sy+ty)/2 + (tx-sx)*0.35*spin

			arrive := 1.05 + hashFloat(uint64(x), uint64(y), 0xC4)*0.40
			prog := clamp01(ts / arrive)

			if prog < 1.0 {
				e := easeInOutCubic(prog)
				// Draw 2 ghost trail pixels behind the rewinding shard.
				for step := 2; step >= 1; step-- {
					te := easeInOutCubic(clamp01((ts - float64(step)*0.035) / arrive))
					bx, by := bezier2(sx, sy, mx, my, tx, ty, te)
					tc := p.Dim
					if step == 1 {
						tc = p.Cool
					}
					c.SetPixel(int(math.Round(bx)), int(math.Round(by)), tc)
				}
				px, py := bezier2(sx, sy, mx, my, tx, ty, e)
				col := ramp(e, p.Spark, p.Cool, p.Warm, p.Hot)
				c.SetPixel(int(math.Round(px)), int(math.Round(py)), col)
				continue
			}

			coolAge := ts - arrive
			col := ramp(clamp01(coolAge/0.40), p.Hot, p.Warm, p.Ink)
			c.SetPixel(int(tx), int(ty), col)
		}
	}
	return c.Render()
}

func bezier2(x0, y0, cx, cy, x1, y1, t float64) (float64, float64) {
	u := 1 - t
	x := u*u*x0 + 2*u*t*cx + t*t*x1
	y := u*u*y0 + 2*u*t*cy + t*t*y1
	return x, y
}

// PixelDrop rains wordmark pixels down from the top under gravity,
// stacking bottom-row-first with a damped arcade bounce and sparks.
type PixelDrop struct{}

// DefaultDrop is the standard PixelDrop instance.
var DefaultDrop = PixelDrop{}

// Name implements Effect.
func (PixelDrop) Name() string { return "drop" }

// Duration implements Effect.
func (PixelDrop) Duration() time.Duration { return 1950 * time.Millisecond }

// Frame implements Effect.
func (PixelDrop) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (PixelDrop{}).Duration()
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
		fallDur   = 0.55
		bounceDur = 0.24
		coolDur   = 0.30
	)

	for x := range a.W {
		colWave := (float64(x) / float64(max(1, a.W-1))) * 0.40
		for y := a.H - 1; y >= 0; y-- {
			if !a.At(x, y) {
				continue
			}
			// Bottom rows land first so columns stack from the bottom up.
			rowOrder := float64(a.H-1-y) / float64(max(1, a.H-1))
			jitter := hashFloat(uint64(x), uint64(y), 0xD1) * 0.14
			start := colWave*0.8 + rowOrder*0.38 + jitter
			if start > 0.85 {
				start = 0.85
			}
			land := start + fallDur
			tx := s.ArtX + x
			ty := float64(artY + y)

			if ts < start {
				continue
			}

			if ts < land {
				f := easeInQuad((ts - start) / fallDur)
				startY := -2.0
				if s.ArtRow == 0 {
					startY = -1.0
				}
				py := startY + (ty-startY)*f
				iy := int(math.Round(py))
				// 3-pixel vertical motion tail above falling pixel.
				for tr := 3; tr >= 1; tr-- {
					tailCol := ramp(float64(tr)/3.0, p.Warm, p.Dim, p.Bg)
					c.SetPixel(tx, iy-tr, tailCol)
				}
				c.SetPixel(tx, iy, p.Hot)
				continue
			}

			after := ts - land
			if after < bounceDur {
				bf := after / bounceDur
				// Damped single-arch bounce upward by 1-2.5 pixels.
				amp := 1.5 + hashFloat(uint64(x), uint64(y), 0xD2)*1.2
				if s.ArtRow == 0 && y == 0 {
					amp = 0
				}
				bounce := math.Sin(bf*math.Pi) * amp
				iy := int(math.Round(ty - bounce))
				c.SetPixel(tx, iy, p.Hot)
				// Brief landing spark beside the impact row on first contact.
				if after < 0.08 && hash3(uint64(x), uint64(y), 0xD3)%3 == 0 {
					dx := -1
					if x%2 == 1 {
						dx = 1
					}
					c.SetBack(tx+dx, int(ty)/2, "·", p.Spark)
				}
				continue
			}

			coolAge := after - bounceDur
			col := ramp(clamp01(coolAge/coolDur), p.Hot, p.Warm, p.Ink)
			c.SetPixel(tx, int(ty), col)
		}
	}
	return c.Render()
}
