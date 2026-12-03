package theme

import (
	"image/color"
	"reflect"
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
		{"ngchat-light", true},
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

// TestDefaultsAreListed: both defaults are real built-ins of the kind
// they are the default for, and the set is five of each kind.
func TestDefaultsAreListed(t *testing.T) {
	for _, d := range []struct {
		th    Theme
		light bool
	}{{Default(), false}, {DefaultLight(), true}} {
		got, ok := Lookup(d.th.Name)
		if !ok || got.Light != d.light {
			t.Errorf("default %q: listed=%v light=%v, want listed light=%v",
				d.th.Name, ok, got.Light, d.light)
		}
	}
	light := 0
	for _, name := range Names() {
		if th, _ := Lookup(name); th.Light {
			light++
		}
	}
	if n := len(Names()); n != 10 || light != 5 {
		t.Errorf("%d themes, %d light; want 10, 5", n, light)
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
	for _, th := range []Theme{Default(), DefaultLight()} {
		basic := th.ForProfile(colorprofile.ANSI)
		if basic.Name != th.Name || basic.Light != th.Light {
			t.Errorf("ANSI %q/%v, want %q/%v", basic.Name, basic.Light,
				th.Name, th.Light)
		}
		want := ansi16
		if th.Light {
			want = ansi16Light
		}
		if basic.Username != want.Username {
			t.Errorf("%s: ANSI took the wrong palette", th.Name)
		}
		v := reflect.ValueOf(basic)
		for i := range v.NumField() {
			if f := v.Field(i); f.Kind() == reflect.Interface && f.IsNil() {
				t.Errorf("%s: ANSI role %s is unset", th.Name,
					v.Type().Field(i).Name)
			}
		}
	}
}

// TestANSI16KeepsRolesApart pins the pairs that collapsed into one red
// on 16-color terminals: each bar's text against its fill, and the
// roles a reader tells apart by color alone.
func TestANSI16KeepsRolesApart(t *testing.T) {
	for _, b := range []Theme{ansi16, ansi16Light} {
		rolesApart(t, b)
	}
}

func rolesApart(t *testing.T, b Theme) {
	t.Helper()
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
