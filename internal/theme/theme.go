// Package theme is the color vocabulary the UI draws with. A Theme names
// colors by role, the same roles the web client's DaisyUI theme block
// declares (base, primary, secondary, accent, neutral, info, success,
// warning, error, plus the chat-specific username), so a theme ported
// from the site's CSS is a copy of numbers, not a redesign. Widgets ask
// for a role, never a color, which is what lets a second theme exist
// without touching them (ADR 0005).
//
// Colors are exact sRGB; Bubble Tea's renderer downsamples them to the
// terminal's profile and drops them under NO_COLOR. The one profile
// where that goes wrong is ANSI-16, so ForProfile swaps in hand-picked
// palette slots there.
package theme

import (
	"image/color"
	"sort"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Theme is one named palette. Every field is set for every built-in
// theme; a widget may rely on that.
type Theme struct {
	Name string

	// Base100 is the app background, Base200 panels, Base300 borders and
	// hover. The terminal keeps its own background (see ADR 0005), so
	// Base100 is what the splash paints and what text roles are tuned
	// against, not what the chat screen fills.
	Base100, Base200, Base300 color.Color
	// BaseContent is body text on the base surfaces.
	BaseContent color.Color

	// Primary is the brand color; PrimaryContent is text on it. The
	// status bar is primary on primary-content, and the splash wordmark
	// is drawn in primary.
	Primary, PrimaryContent color.Color
	// Secondary is the second warm tone; on the site it carries links,
	// MOTD framing and mod names.
	Secondary, SecondaryContent color.Color
	// Accent is the loud one, reserved for what must stand out: DMs.
	Accent, AccentContent color.Color
	// Neutral is chrome that is neither surface nor brand.
	Neutral, NeutralContent color.Color

	Info, InfoContent       color.Color
	Success, SuccessContent color.Color
	Warning, WarningContent color.Color
	Error, ErrorContent     color.Color

	// Username colors ordinary speakers. The site keeps it outside the
	// DaisyUI block because DaisyUI has no such role; it is a role here
	// because most of the transcript is names and they must not read as
	// the loud brand color.
	Username color.Color
}

var hex = lipgloss.Color

// ngchat mirrors the "ngchat" block in the web client's styles.css.
// The site declares it in oklch; these are the sRGB conversions of
// those values, rounded to the hex the site's own comments cite.
var ngchat = Theme{
	Name:             "ngchat",
	Base100:          hex("#0c0d11"),
	Base200:          hex("#1d1f26"),
	Base300:          hex("#2b2d36"),
	BaseContent:      hex("#dcd6d2"),
	Primary:          hex("#f79d34"),
	PrimaryContent:   hex("#301d0d"),
	Secondary:        hex("#cf8d60"),
	SecondaryContent: hex("#241104"),
	Accent:           hex("#e94646"),
	AccentContent:    hex("#200a08"),
	Neutral:          hex("#2a2e34"),
	NeutralContent:   hex("#e2ddd9"),
	Info:             hex("#00ade4"),
	InfoContent:      hex("#081319"),
	Success:          hex("#43b966"),
	SuccessContent:   hex("#07150a"),
	Warning:          hex("#fab72a"),
	WarningContent:   hex("#241803"),
	Error:            hex("#f53c41"),
	ErrorContent:     hex("#200a08"),
	Username:         hex("#deb866"),
}

// classic mirrors the "classic" block: the legacy chat's gold on
// near-black, where every username was NG gold.
var classic = Theme{
	Name:             "classic",
	Base100:          hex("#1b1717"),
	Base200:          hex("#242020"),
	Base300:          hex("#363232"),
	BaseContent:      hex("#c9bebe"),
	Primary:          hex("#eb7522"),
	PrimaryContent:   hex("#000000"),
	Secondary:        hex("#eeb211"),
	SecondaryContent: hex("#473605"),
	Accent:           hex("#b96f10"),
	AccentContent:    hex("#201200"),
	Neutral:          hex("#363232"),
	NeutralContent:   hex("#e8e8e8"),
	Info:             hex("#8698a2"),
	InfoContent:      hex("#171d21"),
	Success:          hex("#60b136"),
	SuccessContent:   hex("#102408"),
	Warning:          hex("#eeb211"),
	WarningContent:   hex("#473605"),
	Error:            hex("#f74040"),
	ErrorContent:     hex("#330808"),
	Username:         hex("#eeb211"),
}

// ansi16 is every role as a slot of the terminal's own 16-color
// palette. Downsampling the sRGB themes to 16 colors collapses the
// warm roles into one red: the status bar became bright red on dark
// red, and names, mod names and [DM] all became the same bright red.
// Sixteen slots cannot tell ngchat from classic, so both themes share
// this one; what it keeps is that each role still reads as itself.
// Slots are chosen to be distinct from each other in the common
// palettes (xterm, VGA, Terminal.app), not to match the site's hues.
var ansi16 = Theme{
	Base100:     lipgloss.Black,
	Base200:     lipgloss.Black,
	Base300:     lipgloss.BrightBlack,
	BaseContent: lipgloss.White,
	// The status bar: black on yellow, the nearest slot to the brand
	// orange that still leaves the mention bar its own shade.
	Primary:        lipgloss.Yellow,
	PrimaryContent: lipgloss.Black,
	// Mod names. Names are bold, and many terminals (xterm, the Linux
	// console, conhost, Terminal.app) draw bold in the bright slot, so
	// a mod in Yellow would match users' BrightYellow there. Magenta
	// stays apart from every other bold role in either rendering.
	Secondary:        lipgloss.Magenta,
	SecondaryContent: lipgloss.Black,
	// [DM] stays the loud one.
	Accent:         lipgloss.BrightRed,
	AccentContent:  lipgloss.Black,
	Neutral:        lipgloss.BrightBlack,
	NeutralContent: lipgloss.BrightWhite,
	// Self, the one cool color.
	Info:           lipgloss.BrightCyan,
	InfoContent:    lipgloss.Black,
	Success:        lipgloss.Green,
	SuccessContent: lipgloss.Black,
	// The mention bar: black on bright yellow, a shade apart from the
	// status bar's.
	Warning:        lipgloss.BrightYellow,
	WarningContent: lipgloss.Black,
	// Errors in plain red, so they never read as a DM.
	Error:        lipgloss.Red,
	ErrorContent: lipgloss.Black,
	// Ordinary speakers: bright gold, like the site.
	Username: lipgloss.BrightYellow,
}

// ForProfile is t as it should be drawn on a terminal with profile p.
// Every profile but ANSI gets t unchanged, since the renderer's own
// downsampling to 256 colors keeps the roles apart. ANSI gets the
// shared 16-color palette, keeping t's name. p must be the profile the
// program renders with, which Bubble Tea detects from its output and
// environment the same way colorprofile.Detect does.
func (t Theme) ForProfile(p colorprofile.Profile) Theme {
	if p != colorprofile.ANSI {
		return t
	}
	basic := ansi16
	basic.Name = t.Name
	return basic
}

var builtin = map[string]Theme{
	ngchat.Name:  ngchat,
	classic.Name: classic,
}

// Default is the theme used when none is asked for: the site's own.
func Default() Theme { return ngchat }

// Lookup finds a built-in theme by name. The name is what NGCHAT_THEME
// carries, so an unknown one is the caller's error to report with
// Names, not something to fall back from silently.
func Lookup(name string) (Theme, bool) {
	t, ok := builtin[name]
	return t, ok
}

// Names lists the built-in themes, sorted, for help text and errors.
func Names() []string {
	names := make([]string, 0, len(builtin))
	for name := range builtin {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
