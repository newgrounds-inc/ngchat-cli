package splash

import (
	"time"
)

// LaserEtch sweeps a beam left to right; pixels ignite white-hot as it
// passes, cool through warm to ink behind it, and a few sparks fly
// ahead of the beam. In full-stage mode an angled beam fires down from
// the top-right emitter and sheds cooling embers with gravity.
//
// Timing is fixed rather than per-column so a wider terminal (a larger
// scale) does not make the splash slower: the beam always crosses in
// Sweep, and Duration is the same for every terminal.
type LaserEtch struct {
	// Sweep is how long the beam takes to cross the art.
	Sweep time.Duration
	// Cool is how long a pixel takes to settle from Hot to Ink.
	Cool time.Duration
}

// DefaultLaser is the tuning the UI uses: about a second and a half in
// total, long enough to read as a reveal and short enough that nobody
// reaches for the skip key.
var DefaultLaser = LaserEtch{
	Sweep: 1100 * time.Millisecond,
	Cool:  450 * time.Millisecond,
}

// Name implements Effect.
func (LaserEtch) Name() string { return "laser" }

// Duration implements Effect: the last column is revealed at Sweep and
// settled Cool later.
func (l LaserEtch) Duration() time.Duration { return l.Sweep + l.Cool }

// frameStep is the clock the spark pattern changes on. Sparks are keyed
// to a frame index, not to t itself, so two calls within the same 33 ms
// draw the same sparks and a test can pin a frame.
const frameStep = 33 * time.Millisecond

// Frame implements Effect.
func (l LaserEtch) Frame(a Art, s Stage, p Palette, t time.Duration) []string {
	if t >= l.Duration() {
		return StaticIn(a, s, p)
	}
	if t < 0 {
		t = 0
	}
	p = p.normalized()
	c := newCanvas(s)
	artY := 2 * s.ArtRow

	// The beam column at t. It runs to a.W (one past the art) so the
	// last column is revealed exactly at Sweep.
	beam := int(float64(a.W) * float64(t) / float64(l.Sweep))
	frame := uint64(t / frameStep)
	tight := s.W == a.W && s.Rows == a.Rows()

	// Draw revealed art pixels cooling Hot -> Warm -> Ink.
	for x := range a.W {
		revealAt := time.Duration(float64(l.Sweep) * float64(x) / float64(a.W))
		age := t - revealAt
		if age < 0 {
			continue
		}
		coolFrac := float64(age) / float64(l.Cool)
		col := ramp(coolFrac, p.Hot, p.Warm, p.Ink)
		for y := range a.H {
			if a.At(x, y) {
				c.SetPixel(s.ArtX+x, artY+y, col)
			}
		}
	}

	if beam < a.W {
		if tight {
			// Tight stage (login door and tight tests): vertical beam and
			// sparse sparks up to three columns ahead.
			for row := range s.Rows {
				c.SetBack(s.ArtX+beam, row, "│", p.Warm)
				for dx := 1; dx <= 3; dx++ {
					if spark(frame, beam+dx, row) {
						c.SetBack(s.ArtX+beam+dx, row, "·", p.Spark)
					}
				}
			}
		} else {
			// Full stage: angled laser beam from top-right emitter down to
			// the active etch point on column beam.
			targetX := s.ArtX + beam
			targetY := activeEtchY(a, beam, artY)
			emitX := min(s.W-1, s.ArtX+a.W+10)
			c.DrawLine(emitX, 0, targetX, targetY, p.Warm)
			// Bright tip where the laser meets the wordmark.
			c.SetPixel(targetX, targetY, p.Hot)
			c.SetPixel(targetX-1, targetY, p.Hot)
			c.SetPixel(targetX, targetY-1, p.Warm)

			// Spray sparks ahead of the impact point across the stage.
			targetRow := targetY / 2
			for drow := -2; drow <= 2; drow++ {
				for dx := 1; dx <= 4; dx++ {
					if spark(frame, beam+dx, targetRow+drow) {
						c.SetBack(targetX+dx, targetRow+drow, "·", p.Spark)
					}
				}
			}
		}
	}

	// Full-stage trailing embers falling with gravity behind the beam.
	if !tight && s.ArtRow+a.Rows() < s.Rows {
		drawLaserEmbers(c, a, s, p, l.Sweep, l.Cool, t)
	}

	return c.Render()
}

func activeEtchY(a Art, col, artY int) int {
	top, bot := -1, -1
	for y := range a.H {
		if a.At(col, y) {
			if top < 0 {
				top = y
			}
			bot = y
		}
	}
	if top < 0 {
		return artY + a.H/2
	}
	return artY + (top+bot)/2
}

func drawLaserEmbers(c *canvas, a Art, s Stage, p Palette, sweep, cool, t time.Duration) {
	maxY := 2 * s.Rows
	artY := 2 * s.ArtRow
	for x := range a.W {
		revealAt := time.Duration(float64(sweep) * float64(x) / float64(a.W))
		age := t - revealAt
		if age <= 0 || age >= cool {
			continue
		}
		if hash3(uint64(x), 0x4C, 0x91)%3 != 0 {
			continue
		}
		// Pick a lit pixel in this column as the ember origin.
		y0 := -1
		for y := a.H - 1; y >= 0; y-- {
			if a.At(x, y) && (y0 < 0 || hash3(uint64(x), uint64(y), 7)%2 == 0) {
				y0 = artY + y
				break
			}
		}
		if y0 < 0 {
			continue
		}
		dt := age.Seconds()
		vx := (hashFloat(uint64(x), 1, 2) - 0.3) * 14
		vy := 10 + hashFloat(uint64(x), 3, 4)*16
		ex := int(float64(s.ArtX+x) + vx*dt)
		ey := int(float64(y0) + vy*dt + 28*dt*dt)
		if ey >= maxY {
			continue
		}
		fade := clamp01(float64(age) / float64(cool))
		col := ramp(fade, p.Hot, p.Spark, p.Dim, p.Bg)
		if c.Pixel(ex, ey) == nil {
			c.SetPixel(ex, ey, col)
		}
	}
}

// spark is a cheap integer hash deciding whether a cell throws a spark
// this frame; about one cell in six ahead of the beam does.
func spark(frame uint64, x, row int) bool {
	return hash3(frame, uint64(x), uint64(row))%6 == 0
}
