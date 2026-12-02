package theme

import (
	"image/color"
	"reflect"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// TestEveryRoleIsSet: a widget may use any role of any theme without a
// nil check, so a theme with a hole is a bug here, not there.
func TestEveryRoleIsSet(t *testing.T) {
	for _, name := range Names() {
		th, ok := Lookup(name)
		if !ok {
			t.Fatalf("Lookup(%q) failed for a listed name", name)
		}
		v := reflect.ValueOf(th)
		for i := range v.NumField() {
			f := v.Field(i)
			if f.Kind() != reflect.Interface {
				continue
			}
			// lipgloss.Color answers a bad hex with a non-nil NoColor
			// sentinel that renders as the terminal default, so nil
			// alone would let a typo through.
			if f.IsNil() || f.Interface() == (lipgloss.NoColor{}) {
				t.Errorf("theme %q: role %s is unset or a bad hex", name,
					v.Type().Field(i).Name)
			}
		}
	}
}

func TestLookup(t *testing.T) {
	cases := []struct {
		name string
		ok   bool
	}{
		{"ngchat", true},
		{"classic", true},
		{"", false},
		{"NGCHAT", false},
		{"solarized", false},
	}
	for _, c := range cases {
		th, ok := Lookup(c.name)
		if ok != c.ok {
			t.Errorf("Lookup(%q) ok=%v, want %v", c.name, ok, c.ok)
		}
		if ok && th.Name != c.name {
			t.Errorf("Lookup(%q).Name=%q", c.name, th.Name)
		}
	}
}

func TestDefaultIsListed(t *testing.T) {
	names := strings.Join(Names(), ",")
	if !strings.Contains(names, Default().Name) {
		t.Errorf("default %q not in Names() %q", Default().Name, names)
	}
	if want := "classic,ngchat"; names != want {
		t.Errorf("Names()=%q, want %q", names, want)
	}
}

// TestUsernameIsNotPrimary: the reason Username is its own role. If a
// theme ever makes them equal on purpose (classic makes it equal to
// Secondary, which is fine), this documents the ngchat one.
func TestUsernameIsNotPrimary(t *testing.T) {
	th := Default()
	if color.RGBAModel.Convert(th.Username) == color.RGBAModel.Convert(th.Primary) {
		t.Error("ngchat username color equals primary; names would read as brand")
	}
}

// TestForProfile: only ANSI swaps the palette, the swap keeps the
// theme's name, and every role in it is set, since the UI relies on
// that whichever profile it got.
func TestForProfile(t *testing.T) {
	th := Default()
	for _, p := range []colorprofile.Profile{colorprofile.TrueColor,
		colorprofile.ANSI256, colorprofile.Ascii, colorprofile.NoTTY} {
		if !reflect.DeepEqual(th.ForProfile(p), th) {
			t.Errorf("ForProfile(%v) changed the theme", p)
		}
	}
	basic := th.ForProfile(colorprofile.ANSI)
	if basic.Name != th.Name {
		t.Errorf("ANSI name = %q, want %q", basic.Name, th.Name)
	}
	v := reflect.ValueOf(basic)
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Interface && f.IsNil() {
			t.Errorf("ANSI role %s is unset", v.Type().Field(i).Name)
		}
	}
}

// TestANSI16KeepsRolesApart pins the pairs that collapsed into one red
// on 16-color terminals: each bar's text against its fill, and the
// roles a reader tells apart by color alone.
func TestANSI16KeepsRolesApart(t *testing.T) {
	b := ansi16
	pairs := []struct {
		what string
		a, b color.Color
	}{
		{"status bar text and fill", b.Primary, b.PrimaryContent},
		{"mention text and fill", b.Warning, b.WarningContent},
		{"status bar and mention fill", b.Primary, b.Warning},
		{"user and mod", b.Username, b.Secondary},
		{"user and DM", b.Username, b.Accent},
		{"mod and DM", b.Secondary, b.Accent},
		{"DM and error", b.Accent, b.Error},
		{"self and user", b.Info, b.Username},
	}
	for _, p := range pairs {
		if p.a == p.b {
			t.Errorf("%s share %v", p.what, p.a)
		}
	}
	// Names and the [DM] tag are bold, which many terminals draw in the
	// bright slot, so they must differ even with brightness folded away.
	bold := map[string]color.Color{"user": b.Username, "mod": b.Secondary,
		"self": b.Info, "DM": b.Accent}
	seen := map[ansi.BasicColor]string{}
	for role, c := range bold {
		hue := c.(ansi.BasicColor) % 8
		if other, dup := seen[hue]; dup {
			t.Errorf("bold %s and %s share hue %d once bold is bright", role, other, hue)
		}
		seen[hue] = role
	}
}
