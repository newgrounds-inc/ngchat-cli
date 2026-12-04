package splash

import (
	"math"
	"time"
)

// CopperPlasma runs an Amiga/C64 sine-wave plasma shader across the
// wordmark silhouette as a diagonal wave front reveals it, then smoothly
// crossfades the swirling plasma into Ink.
type CopperPlasma struct{}

// DefaultPlasma is the standard CopperPlasma instance.
var DefaultPlasma = CopperPlasma{}

// Name implements Effect.
func (CopperPlasma) Name() string { return "plasma" }

// Duration implements Effect.
func (CopperPlasma) Duration() time.Duration { return 1950 * time.Millisecond }

// Frame implements Effect.
func (CopperPlasma) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (CopperPlasma{}).Duration()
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
		revealEnd = 0.85
		fadeStart = 1.25
		fadeDur   = 0.70
	)

	cx := float64(a.W) / 2
	cy := float64(a.H) / 2
	inkMix := clamp01((ts - fadeStart) / fadeDur)

	// Subtle copper-bar ticks flanking the wordmark in full-stage mode.
	if s.W > a.W+4 {
		copperFade := 1 - clamp01((ts-1.35)/0.45)
		if copperFade > 0 {
			for row := s.ArtRow; row < s.ArtRow+a.Rows(); row++ {
				phase := math.Sin(float64(row)*0.8 - ts*10)
				tickCol := mix(p.Bg, ramp((phase+1)/2, p.Cool, p.Spark, p.Warm), copperFade)
				c.SetBack(s.ArtX-3, row, "─", tickCol)
				c.SetBack(s.ArtX+a.W+2, row, "─", tickCol)
			}
		}
	}

	for y := range a.H {
		for x := range a.W {
			if !a.At(x, y) {
				continue
			}
			diag := (float64(x)/float64(max(1, a.W)) + float64(y)/float64(max(1, a.H))) / 2
			wave := 0.08 * math.Sin(float64(y)*0.7-ts*9)
			if ts/revealEnd < diag+wave {
				continue
			}
			fx, fy := float64(x), float64(y)
			dist := math.Hypot(fx-cx, fy-cy)
			v := (math.Sin(fx*0.18+ts*5.2) +
				math.Sin(fy*0.34-ts*4.1) +
				math.Sin((fx+fy)*0.14+ts*3.0) +
				math.Sin(dist*0.24-ts*6.0)) / 4.0
			norm := clamp01((v + 1) / 2)
			plasmaCol := ramp(norm, p.Cool, p.Spark, p.Warm, p.Hot, p.Cool)
			c.SetPixel(s.ArtX+x, artY+y, mix(plasmaCol, p.Ink, inkMix))
		}
	}
	return c.Render()
}

// MatrixRain drops deterministic columns of 1-width ASCII/hex digital
// rain across the stage; wherever a drop crosses a lit wordmark pixel,
// that pixel crystallizes into a solid block cooling Hot -> Phosphor -> Ink.
type MatrixRain struct{}

// DefaultMatrix is the standard MatrixRain instance.
var DefaultMatrix = MatrixRain{}

// Name implements Effect.
func (MatrixRain) Name() string { return "matrix" }

// Duration implements Effect.
func (MatrixRain) Duration() time.Duration { return 2050 * time.Millisecond }

const matrixAlphabet = "0123456789ABCDEF#$%&*+:=~!?"

// Frame implements Effect.
func (MatrixRain) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (MatrixRain{}).Duration()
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

	// First sweep every wordmark column by 1.45s so pixels crystallize and
	// finish cooling cleanly before Duration.
	const (
		sweepEnd = 1.45
		coolDur  = 0.48
	)

	// Per-column primary raindrop kinematics (in terminal rows). Shared
	// between the wordmark pixel reveal and the overlay streams so rain
	// heads cross pixels at crossAt and exit the bottom before Duration.
	colKinematics := func(x int) (delay, speed float64, tail int) {
		tail = 5 + int(hash3(uint64(x), 0xF3, 4)%7)
		inArt := x >= s.ArtX && x < s.ArtX+a.W
		if inArt {
			delay = hashFloat(uint64(x), 0xF1, 1) * 0.45
			targetBottom := float64(s.ArtRow + a.Rows())
			finish := sweepEnd - 0.15 - hashFloat(uint64(x), 0xF2, 2)*0.25
			artSpeed := (targetBottom + 3) / max(0.3, finish-delay)
			exitSpeed := float64(s.Rows+tail+2) / max(0.3, dur.Seconds()-0.05-delay)
			speed = max(artSpeed, exitSpeed)
			return delay, speed, tail
		}
		delay = hashFloat(uint64(x), 0xF1, 3) * 0.65
		exitSpeed := float64(s.Rows+tail+2) / max(0.3, dur.Seconds()-0.05-delay)
		fastSpeed := float64(s.Rows+12) / (1.40 - delay*0.3)
		speed = max(fastSpeed, exitSpeed)
		return delay, speed, tail
	}

	// Draw locked/cooling wordmark pixels where the raindrop has passed.
	for x := range a.W {
		cx := s.ArtX + x
		delay, speed, _ := colKinematics(cx)
		for y := range a.H {
			if !a.At(x, y) {
				continue
			}
			pixelRow := float64(artY+y) / 2.0
			crossAt := delay + (pixelRow+2)/speed
			age := ts - crossAt
			if age < 0 {
				continue
			}
			col := ramp(clamp01(age/coolDur), p.Hot, p.Phosphor, p.Ink)
			c.SetPixel(cx, artY+y, col)
		}
	}

	// Overlay falling digital rain streams across all stage columns.
	for x := range s.W {
		delay, speed, tail := colKinematics(x)
		head := (ts-delay)*speed - 2
		hi := int(math.Floor(head))
		for row := hi; row >= hi-tail; row-- {
			if row < 0 || row >= s.Rows {
				continue
			}
			d := hi - row
			glyphIdx := hash3(frame/2, uint64(x), uint64(row)) % uint64(len(matrixAlphabet))
			glyph := matrixAlphabet[glyphIdx : glyphIdx+1]
			var col = p.Phosphor
			if d == 0 {
				col = p.Hot
			} else {
				fade := clamp01(float64(d) / float64(tail))
				col = mix(p.Phosphor, p.Bg, fade*0.85)
			}
			// Keep crystallized wordmark pixels readable as solid blocks once
			// the rain head passes; show the head itself on top.
			if d == 0 {
				c.SetFront(x, row, glyph, col)
			} else {
				c.SetBack(x, row, glyph, col)
			}
		}
	}
	return c.Render()
}

// OutrunGrid scrolls an 80s synthwave perspective wireframe floor beneath
// the wordmark while a Venetian-blind retro sunset slice reveal builds the
// letters from bottom to top.
type OutrunGrid struct{}

// DefaultOutrun is the standard OutrunGrid instance.
var DefaultOutrun = OutrunGrid{}

// Name implements Effect.
func (OutrunGrid) Name() string { return "outrun" }

// Duration implements Effect.
func (OutrunGrid) Duration() time.Duration { return 2100 * time.Millisecond }

// Frame implements Effect.
func (OutrunGrid) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (OutrunGrid{}).Duration()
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
		revealDur = 1.40
		coolDur   = 0.70
	)

	// Draw scrolling synthwave floor below the wordmark in full-stage mode.
	horizonRow := s.ArtRow + a.Rows()
	if horizonRow < s.Rows {
		gridFade := 1 - clamp01((ts-1.45)/0.60)
		if gridFade > 0 {
			gridRows := s.Rows - horizonRow
			horizonCol := mix(p.Bg, p.Spark, gridFade)
			lineCol := mix(p.Bg, p.Cool, gridFade*0.85)
			rayCol := mix(p.Bg, p.Dim, gridFade*0.75)

			// Horizon bar.
			for x := range s.W {
				c.SetBack(x, horizonRow, "─", horizonCol)
			}
			// Perspective floor rays fanned out from center.
			cx := float64(s.W-1) / 2
			for row := horizonRow + 1; row < s.Rows; row++ {
				depth := float64(row-horizonRow) / float64(max(1, gridRows))
				// Scrolling horizontal scan bars accelerated by perspective.
				scroll := math.Mod(math.Pow(depth, 0.55)*5.0-ts*3.2+100, 1.0)
				isHLine := scroll < 0.20
				for x := range s.W {
					if isHLine {
						c.SetBack(x, row, "─", lineCol)
					}
					// Check alignment with 9 perspective rays.
					for ray := -4; ray <= 4; ray++ {
						rx := int(math.Round(cx + float64(ray)*float64(s.W)*0.11*(0.25+depth*1.35)))
						if x == rx {
							g := "│"
							if ray < 0 {
								g = "╱"
							} else if ray > 0 {
								g = "╲"
							}
							if isHLine {
								g = "┼"
							}
							c.SetBack(x, row, g, rayCol)
						}
					}
				}
			}
		}
	}

	// Venetian-blind retro sun slice reveal of the wordmark from bottom up.
	prog := clamp01(ts / revealDur)
	crest := float64(a.H) * (1.0 - easeOutCubic(prog))
	for y := range a.H {
		// Venetian-blind horizontal scan-slice thickness seals as prog -> 1.
		sliceOpen := prog > 0.85 || y%2 == 0 || float64(y) > crest+2.0
		if float64(y) < crest || !sliceOpen {
			continue
		}
		// Color bands like a 80s chrome/sunset gradient that cools into Ink.
		vertFrac := float64(y) / float64(max(1, a.H-1))
		sunset := ramp(vertFrac, p.Hot, p.Warm, p.Spark)
		coolFrac := clamp01((ts - revealDur*0.70) / coolDur)
		col := mix(sunset, p.Ink, coolFrac)
		for x := range a.W {
			if a.At(x, y) {
				c.SetPixel(s.ArtX+x, artY+y, col)
			}
		}
	}
	return c.Render()
}

// DoomFire forges the wordmark out of an advected procedural pixel flame
// rising from the base of the logo, dying cleanly down to Ink.
type DoomFire struct{}

// DefaultFire is the standard DoomFire instance.
var DefaultFire = DoomFire{}

// Name implements Effect.
func (DoomFire) Name() string { return "fire" }

// Duration implements Effect.
func (DoomFire) Duration() time.Duration { return 2000 * time.Millisecond }

// Frame implements Effect.
func (DoomFire) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	dur := (DoomFire{}).Duration()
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

	// Flame envelope rises 0..0.55s, roars, then dies down 1.35..2.00s.
	env := clamp01(ts / 0.45)
	if ts > 1.35 {
		env *= clamp01(1 - (ts-1.35)/0.60)
	}

	// Fire region spans wordmark width (+margin on full stage) and rises
	// from slightly below the wordmark up past its top.
	padX := 0
	padTop := 0
	padBot := 0
	if s.W > a.W {
		padX = 2
	}
	if s.Rows > a.Rows() {
		padTop = 6
		padBot = 3
	}
	minX := max(0, s.ArtX-padX)
	maxX := min(s.W, s.ArtX+a.W+padX)
	minY := max(0, artY-padTop)
	maxY := min(2*s.Rows, artY+a.H+padBot)

	// Advected procedural fire field.
	if env > 0.02 {
		for py := minY; py < maxY; py++ {
			heightFrac := float64(maxY-py) / float64(max(1, maxY-minY))
			for px := minX; px < maxX; px++ {
				n1 := valueNoise(float64(px)*0.28, float64(py)*0.24+ts*14.0)
				n2 := valueNoise(float64(px)*0.65-ts*3.0, float64(py)*0.50+ts*22.0)
				heat := (n1*0.65+n2*0.35)*env*1.35 - heightFrac*0.75
				if heat <= 0.16 {
					continue
				}
				norm := clamp01((heat - 0.16) / 0.84)
				col := ramp(norm, p.Bg, p.Spark, p.Ink, p.Warm, p.Hot)
				c.SetPixel(px, py, col)
			}
		}
	}

	// Forged wordmark emerges bottom-to-top inside the blaze, cooling to Ink.
	for y := range a.H {
		rowFromBot := float64(a.H-1-y) / float64(max(1, a.H-1))
		revealAt := 0.35 + rowFromBot*0.75
		age := ts - revealAt
		if age < 0 {
			continue
		}
		col := ramp(clamp01(age/0.55), p.Hot, p.Warm, p.Ink)
		for x := range a.W {
			if a.At(x, y) {
				c.SetPixel(s.ArtX+x, artY+y, col)
			}
		}
	}
	return c.Render()
}
