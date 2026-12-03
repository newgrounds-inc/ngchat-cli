package theme

import (
	"image/color"
	"math"
	"testing"

	"charm.land/lipgloss/v2"
)

// Terminal backgrounds a theme must read on. The chat screen never
// paints its own background (ADR 0005), so a role is only as legible as
// it is on the worst of these, not on the theme's Base100.
var (
	darkBackgrounds = []string{"#000000", "#0c0d11", "#1e1e1e", "#282c34",
		"#300a24"}
	lightBackgrounds = []string{"#ffffff", "#fafafa", "#f5f5f0", "#fdf6e3",
		"#eeeeee"}
)

// Contrast floors, as WCAG 2 ratios. Text roles are bold names and
// short tags, so they get the large-text floor; the bars are the one
// place a role is a fill under body-weight text.
const (
	minText    = 3.0
	minBarText = 4.5
	// minBarFill keeps a bar visible as a bar: a pale fill on a white
	// terminal reads as no highlight at all.
	minBarFill = 1.5
)

// luminance is WCAG 2 relative luminance.
func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		s := float64(v) / 0xffff
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func contrast(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// TestRolesReadOnTerminal grades every built-in theme against the
// backgrounds of its kind: each foreground role on each background, and
// each bar's text on its fill.
func TestRolesReadOnTerminal(t *testing.T) {
	for _, name := range Names() {
		th, _ := Lookup(name)
		bgs := darkBackgrounds
		if th.Light {
			bgs = lightBackgrounds
		}
		named := map[string]color.Color{"Base100": th.Base100}
		for _, h := range bgs {
			named[h] = lipgloss.Color(h)
		}
		fg := map[string]color.Color{
			"Username": th.Username, "Secondary": th.Secondary,
			"Info": th.Info, "Accent": th.Accent, "Error": th.Error,
			"Success": th.Success, "Primary": th.Primary,
			"Warning": th.Warning,
		}
		for hexBg, bg := range named {
			for role, c := range fg {
				if r := contrast(c, bg); r < minText {
					t.Errorf("%s: %s on %s is %.2f:1, want >= %.1f",
						name, role, hexBg, r, minText)
				}
			}
			for role, c := range map[string]color.Color{
				"Primary": th.Primary, "Warning": th.Warning} {
				if r := contrast(c, bg); r < minBarFill {
					t.Errorf("%s: %s bar on %s is %.2f:1, want >= %.1f",
						name, role, hexBg, r, minBarFill)
				}
			}
		}
		bars := []struct {
			what       string
			text, fill color.Color
		}{
			{"status bar", th.PrimaryContent, th.Primary},
			{"mention bar", th.WarningContent, th.Warning},
		}
		for _, b := range bars {
			if r := contrast(b.text, b.fill); r < minBarText {
				t.Errorf("%s: %s text is %.2f:1 on its fill, want >= %.1f",
					name, b.what, r, minBarText)
			}
		}
	}
}
