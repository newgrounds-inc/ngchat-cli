package splash

import (
	"image/color"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func plain(lines []string) string {
	return ansi.ReplaceAllString(strings.Join(lines, "\n"), "")
}

func TestWordmarkShape(t *testing.T) {
	a := Wordmark()
	if a.W != 38 || a.H != 7 || a.Rows() != 4 {
		t.Fatalf("wordmark is %d×%d px, %d rows; want 38×7, 4",
			a.W, a.H, a.Rows())
	}
	// The static render is the bitmap itself, top row of each cell
	// pair: a wrong glyph table shows up here as a wrong picture.
	want := strings.Join([]string{
		"█▄  █ ▄▀▀▀▄    ▄▀▀▀▄ █   █ ▄▀▀▀▄ ▀▀█▀▀",
		"█▀▄ █ █ ▄▄▄    █     █▄▄▄█ █▄▄▄█   █  ",
		"█  ██ █   █    █   ▄ █   █ █   █   █  ",
		"▀   ▀  ▀▀▀      ▀▀▀  ▀   ▀ ▀   ▀   ▀  ",
	}, "\n")
	if got := plain(Static(a, FromTheme(theme.Default()))); got != want {
		t.Errorf("static wordmark:\n%s\nwant:\n%s", got, want)
	}
}

func TestScaleAndFit(t *testing.T) {
	a := Wordmark()
	cases := []struct {
		w, h  int
		scale int // 0 means does not fit
	}{
		{200, 50, 4},
		{120, 12, 3},
		{114, 11, 3},
		{113, 11, 2},
		{80, 24, 2},
		{76, 7, 2},
		{76, 6, 1},
		{40, 4, 1},
		{37, 24, 0},
		{80, 3, 0},
	}
	for _, c := range cases {
		s, ok := Fit(a, c.w, c.h)
		if ok != (c.scale > 0) {
			t.Errorf("Fit(%d×%d) ok=%v, want %v", c.w, c.h, ok, c.scale > 0)
			continue
		}
		if ok && s.W != a.W*c.scale {
			t.Errorf("Fit(%d×%d) scale %d, want %d", c.w, c.h, s.W/a.W, c.scale)
		}
	}
	s := a.Scale(2)
	for y := range s.H {
		for x := range s.W {
			if s.At(x, y) != a.At(x/2, y/2) {
				t.Fatalf("Scale(2) pixel (%d,%d) differs from source", x, y)
			}
		}
	}
}

func TestDualColorCanvas(t *testing.T) {
	red := color.RGBA{255, 0, 0, 255}
	blue := color.RGBA{0, 0, 255, 255}
	green := color.RGBA{0, 255, 0, 255}
	c := newCanvas(Stage{W: 6, Rows: 2})

	// Distinct top/bottom emits ▀ with both fg and bg.
	c.SetPixel(0, 0, red)
	c.SetPixel(0, 1, blue)
	// Identical top/bottom emits █ with fg only.
	c.SetPixel(1, 0, red)
	c.SetPixel(1, 1, red)
	// Top-only emits ▀.
	c.SetPixel(2, 0, green)
	// Bottom-only emits ▄.
	c.SetPixel(3, 1, green)
	// Back overlay only draws where pixels are unlit.
	c.SetBack(4, 0, "·", blue)
	c.SetBack(1, 0, "·", blue) // covered by pixel at (1,0)/(1,1)
	// Front overlay overrides pixels.
	c.SetPixel(5, 0, red)
	c.SetFront(5, 0, "X", green)

	// Out-of-bounds writes must be safe no-ops.
	c.SetPixel(-1, 0, red)
	c.SetPixel(6, 0, red)
	c.SetPixel(0, 4, red)
	c.SetBack(-1, 0, "·", blue)
	c.SetFront(0, 2, "X", green)

	lines := c.Render()
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	row0 := []rune(ansi.ReplaceAllString(lines[0], ""))
	wantRow0 := []rune{'▀', '█', '▀', '▄', '·', 'X'}
	if string(row0) != string(wantRow0) {
		t.Errorf("row0 glyphs = %q, want %q", string(row0), string(wantRow0))
	}
	if !strings.Contains(lines[0], "38;2;255;0;0;48;2;0;0;255m▀") &&
		!(strings.Contains(lines[0], "38;2;255;0;0") && strings.Contains(lines[0], "48;2;0;0;255")) {
		t.Errorf("distinct top/bot cell did not carry fg red + bg blue: %q", lines[0])
	}
}

func TestLaserRevealsLeftToRight(t *testing.T) {
	a := Wordmark()
	s := TightStage(a)
	p := FromTheme(theme.Default())
	l := DefaultLaser
	static := StaticIn(a, s, p)
	rowRunes := func(lines []string, i int) []rune {
		return []rune(ansi.ReplaceAllString(lines[i], ""))
	}

	// At t=0 the beam sits on column 0, which is revealed with it;
	// nothing to its right is.
	for i, line := range l.Frame(a, s, p, 0) {
		if rest := string(rowRunes([]string{line}, 0)[1:]); strings.ContainsAny(rest, "█▀▄") {
			t.Errorf("t=0 row %d shows art past column 0: %q", i, rest)
		}
	}

	mid := l.Frame(a, s, p, l.Sweep/2)
	half := a.W / 2
	for i := range mid {
		got, want := rowRunes(mid, i), rowRunes(static, i)
		if string(got[:half]) != string(want[:half]) {
			t.Errorf("row %d left half at mid-sweep differs from static:\n%q\n%q",
				i, string(got[:half]), string(want[:half]))
		}
		// The beam is at half; sparks reach three columns past it.
		if ahead := string(got[half+4:]); strings.ContainsAny(ahead, "█▀▄") {
			t.Errorf("row %d shows art ahead of the beam: %q", i, ahead)
		}
	}

	done := plain(l.Frame(a, s, p, l.Duration()))
	if want := plain(static); done != want {
		t.Errorf("frame at Duration is not static:\n%s", done)
	}
	if strings.ContainsAny(done, "│·") {
		t.Error("beam or sparks survive past Duration")
	}

	// Full-stage angled beam and embers clear cleanly by Duration.
	full := Stage{W: 100, Rows: 24, ArtX: 31, ArtRow: 10}
	midFull := plain(l.Frame(a, full, p, l.Sweep/2))
	doneFull := plain(l.Frame(a, full, p, l.Duration()))
	if midFull == doneFull {
		t.Error("full-stage mid-sweep matches static frame")
	}
	if doneFull != plain(StaticIn(a, full, p)) {
		t.Error("full-stage laser did not settle to StaticIn at Duration")
	}
}

func TestAllEffectsContract(t *testing.T) {
	p := FromTheme(theme.Default())
	effects := All()
	if len(effects) != 12 {
		t.Fatalf("got %d effects, want 12", len(effects))
	}

	stagesFor := func(a Art) []struct {
		name string
		s    Stage
	} {
		return []struct {
			name string
			s    Stage
		}{
			{"tight", TightStage(a)},
			{"full", Stage{
				W:      100,
				Rows:   28,
				ArtX:   (100 - a.W) / 2,
				ArtRow: (28 - a.Rows()) / 2,
			}},
		}
	}

	for _, eff := range effects {
		t.Run(eff.Name(), func(t *testing.T) {
			dur := eff.Duration()
			if dur <= 0 {
				t.Fatalf("Duration() = %s, want > 0", dur)
			}
			for _, scale := range []int{1, 2} {
				a := Wordmark().Scale(scale)
				for _, sc := range stagesFor(a) {
					static := strings.Join(StaticIn(a, sc.s, p), "\n")
					instants := []time.Duration{
						-1, 0, 10 * time.Millisecond,
						dur / 4, dur / 2, 3 * dur / 4,
						dur - 10*time.Millisecond, dur, time.Hour,
					}
					for _, at := range instants {
						lines := eff.Frame(a, sc.s, p, at)
						if len(lines) != sc.s.Rows {
							t.Fatalf("scale=%d %s t=%s: %d lines, want %d",
								scale, sc.name, at, len(lines), sc.s.Rows)
						}
						for i, line := range lines {
							if w := lipgloss.Width(line); w != sc.s.W {
								t.Errorf("scale=%d %s t=%s line %d width=%d, want %d",
									scale, sc.name, at, i, w, sc.s.W)
							}
						}
					}

					atDur := strings.Join(eff.Frame(a, sc.s, p, dur), "\n")
					if atDur != static {
						t.Errorf("scale=%d %s Frame(Duration) != StaticIn", scale, sc.name)
					}
					atHour := strings.Join(eff.Frame(a, sc.s, p, time.Hour), "\n")
					if atHour != static {
						t.Errorf("scale=%d %s Frame(1h) != StaticIn", scale, sc.name)
					}

					// Determinism + non-triviality at midpoint.
					midA := strings.Join(eff.Frame(a, sc.s, p, dur/2), "\n")
					midB := strings.Join(eff.Frame(a, sc.s, p, dur/2), "\n")
					if midA != midB {
						t.Errorf("scale=%d %s Frame(dur/2) is non-deterministic", scale, sc.name)
					}
					if midA == static {
						t.Errorf("scale=%d %s Frame(dur/2) already equals StaticIn", scale, sc.name)
					}
				}
			}

			// Smoke-render against every built-in theme and ANSI-16 profile.
			a := Wordmark()
			full := Stage{W: 80, Rows: 20, ArtX: 21, ArtRow: 8}
			for _, name := range theme.Names() {
				th, _ := theme.Lookup(name)
				for _, prof := range []theme.Theme{th, th.ForProfile(colorprofile.ANSI)} {
					lines := eff.Frame(a, full, FromTheme(prof), dur/2)
					if len(lines) != full.Rows {
						t.Errorf("theme %s: %d lines, want %d", name, len(lines), full.Rows)
					}
				}
			}
		})
	}
}

func TestRegistry(t *testing.T) {
	all := All()
	names := Names()
	if len(all) != 12 || len(names) != 12 {
		t.Fatalf("All()=%d, Names()=%d; want 12", len(all), len(names))
	}
	if !slices.IsSorted(names) {
		t.Errorf("Names() is not sorted: %v", names)
	}
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		if seen[n] {
			t.Errorf("duplicate effect name %q", n)
		}
		seen[n] = true
		if e, ok := Lookup(strings.ToUpper(" " + n + " ")); !ok || e.Name() != n {
			t.Errorf("Lookup(%q) = (%v, %v)", n, e, ok)
		}
	}
	if _, ok := Lookup("nonexistent"); ok {
		t.Error("Lookup(nonexistent) succeeded")
	}
	for range 25 {
		r := Random()
		if r == nil || !seen[r.Name()] {
			t.Fatalf("Random() returned %v, not in registry", r)
		}
	}
}

func TestMix(t *testing.T) {
	black, white := lipgloss.Color("#000000"), lipgloss.Color("#ffffff")
	cases := []struct {
		t    float64
		want string
	}{
		{-1, "#000000"}, {0, "#000000"}, {0.5, "#808080"}, {1, "#ffffff"},
		{2, "#ffffff"},
	}
	for _, c := range cases {
		got := mix(black, white, c.t)
		if !sameColor(got, lipgloss.Color(c.want)) {
			t.Errorf("mix(black, white, %v) = %v, want %s", c.t, got, c.want)
		}
	}
	if got := mix(nil, white, 0.5); !sameColor(got, white) {
		t.Errorf("mix(nil, white) = %v, want white", got)
	}
	if got := mix(black, nil, 0.5); !sameColor(got, black) {
		t.Errorf("mix(black, nil) = %v, want black", got)
	}
}

func TestMatrixRainClearsBeforeDuration(t *testing.T) {
	a := Wordmark()
	s := Stage{W: 100, Rows: 28, ArtX: (100 - a.W) / 2, ArtRow: (28 - a.Rows()) / 2}
	p := FromTheme(theme.Default())
	almostDone := DefaultMatrix.Duration() - 20*time.Millisecond
	got := strings.Join(DefaultMatrix.Frame(a, s, p, almostDone), "\n")
	want := strings.Join(StaticIn(a, s, p), "\n")
	if got != want {
		t.Errorf("MatrixRain at %s still has rain or uncooled pixels:\n%s",
			almostDone, plain(DefaultMatrix.Frame(a, s, p, almostDone)))
	}
}

func TestWarpCoolsCenterPixel(t *testing.T) {
	// Odd×odd bitmap whose center pixel (1,1) sits at baseR == 0.
	px := make([]bool, 9)
	px[4] = true
	a := Art{W: 3, H: 3, px: px}
	s := TightStage(a)
	p := FromTheme(theme.Default())
	almostDone := DefaultWarp.Duration() - 50*time.Millisecond
	got := strings.Join(DefaultWarp.Frame(a, s, p, almostDone), "\n")
	want := strings.Join(StaticIn(a, s, p), "\n")
	if got != want {
		t.Errorf("StarfieldWarp did not cool center pixel before Duration:\ngot:  %q\nwant: %q",
			got, want)
	}
}
