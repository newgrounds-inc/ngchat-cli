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
	// Light marks a theme tuned for light terminal backgrounds. Since
	// the chat screen draws every role on the terminal's own background,
	// this is what a theme is for, more than its Base100 is; it also
	// picks which 16-color palette ForProfile swaps in.
	Light bool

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

// neon is the cyberpunk theme: periwinkle-violet names, electric cyan
// mods and links, acid-lime self, hot-magenta DMs, an ultraviolet
// status bar and one warm light, the amber mention bar.
var neon = Theme{
	Name:             "neon",
	Base100:          hex("#0e0518"),
	Base200:          hex("#1a0d2b"),
	Base300:          hex("#2c1846"),
	BaseContent:      hex("#e6dcf5"),
	Primary:          hex("#c670ff"),
	PrimaryContent:   hex("#1c0530"),
	Secondary:        hex("#2fe3f5"),
	SecondaryContent: hex("#03222a"),
	Accent:           hex("#ff4db8"),
	AccentContent:    hex("#2a0420"),
	Neutral:          hex("#241a33"),
	NeutralContent:   hex("#e6dcf5"),
	Info:             hex("#b4ff5a"),
	InfoContent:      hex("#122400"),
	Success:          hex("#4df0a0"),
	SuccessContent:   hex("#03241a"),
	Warning:          hex("#ffc93d"),
	WarningContent:   hex("#2a1c00"),
	Error:            hex("#ff6a55"),
	ErrorContent:     hex("#2a0a05"),
	Username:         hex("#a9a4ff"),
}

// fathom is deep water: surface-blue names, sand mods, aqua self, pink
// DMs and a lagoon-cyan bar, so the orange mention bar is the only warm
// thing on screen.
var fathom = Theme{
	Name:             "fathom",
	Base100:          hex("#07131a"),
	Base200:          hex("#0e2029"),
	Base300:          hex("#18323e"),
	BaseContent:      hex("#d3e3e6"),
	Primary:          hex("#3ec1e0"),
	PrimaryContent:   hex("#04202a"),
	Secondary:        hex("#d6c08a"),
	SecondaryContent: hex("#2a2108"),
	Accent:           hex("#ff78c4"),
	AccentContent:    hex("#330a22"),
	Neutral:          hex("#1c2b33"),
	NeutralContent:   hex("#d3e3e6"),
	Info:             hex("#4fe6c2"),
	InfoContent:      hex("#03241c"),
	Success:          hex("#6fd68a"),
	SuccessContent:   hex("#06240f"),
	Warning:          hex("#ffab40"),
	WarningContent:   hex("#2a1803"),
	Error:            hex("#ff6b57"),
	ErrorContent:     hex("#2a0a05"),
	Username:         hex("#7fb8e6"),
}

// phosphor is a green CRT with an amber second gun: green names, amber
// mods, ice-blue self, rose DMs. Four name hues, not a monochrome
// gimmick.
var phosphor = Theme{
	Name:             "phosphor",
	Base100:          hex("#0a0f0a"),
	Base200:          hex("#131b13"),
	Base300:          hex("#213021"),
	BaseContent:      hex("#cfe8cf"),
	Primary:          hex("#39e75f"),
	PrimaryContent:   hex("#03240c"),
	Secondary:        hex("#ffb454"),
	SecondaryContent: hex("#2a1803"),
	Accent:           hex("#ff6fb5"),
	AccentContent:    hex("#330a20"),
	Neutral:          hex("#1f2a1f"),
	NeutralContent:   hex("#cfe8cf"),
	Info:             hex("#9fe8ff"),
	InfoContent:      hex("#05222b"),
	Success:          hex("#b5e853"),
	SuccessContent:   hex("#182403"),
	Warning:          hex("#f5e050"),
	WarningContent:   hex("#2a2503"),
	Error:            hex("#ff6257"),
	ErrorContent:     hex("#2a0a05"),
	Username:         hex("#7fd491"),
}

// ngchatLight is ngchat darkened until it reads on white (issue 22).
// The site's gold and copper collapse into one brown at ink weights, so
// Username is pushed olive and Secondary to chestnut, and Error is
// crimson so it cannot pass for a DM in brand red.
var ngchatLight = Theme{
	Name:             "ngchat-light",
	Light:            true,
	Base100:          hex("#fbf7f1"),
	Base200:          hex("#f1eadf"),
	Base300:          hex("#e2d8c8"),
	BaseContent:      hex("#2a211a"),
	Primary:          hex("#b04600"),
	PrimaryContent:   hex("#fff6ea"),
	Secondary:        hex("#803010"),
	SecondaryContent: hex("#fff4ec"),
	Accent:           hex("#c8201f"),
	AccentContent:    hex("#fff1ef"),
	Neutral:          hex("#e2d8c8"),
	NeutralContent:   hex("#2a211a"),
	Info:             hex("#00719a"),
	InfoContent:      hex("#eefaff"),
	Success:          hex("#1c7433"),
	SuccessContent:   hex("#effaf1"),
	Warning:          hex("#8a5a00"),
	WarningContent:   hex("#fff8e1"),
	Error:            hex("#a80f55"),
	ErrorContent:     hex("#fff0f4"),
	Username:         hex("#766700"),
}

// inkwell is a fountain pen and a red pencil: ink-blue names, teal
// mods, violet self, red-orange DMs, a blue-black bar. The plainest
// light theme, for long sessions.
var inkwell = Theme{
	Name:             "inkwell",
	Light:            true,
	Base100:          hex("#f7f5ee"),
	Base200:          hex("#ece9df"),
	Base300:          hex("#dcd8ca"),
	BaseContent:      hex("#1d2433"),
	Primary:          hex("#1f3a6e"),
	PrimaryContent:   hex("#f7f5ee"),
	Secondary:        hex("#006b70"),
	SecondaryContent: hex("#eefbfb"),
	Accent:           hex("#c0400a"),
	AccentContent:    hex("#fff3ec"),
	Neutral:          hex("#dcd8ca"),
	NeutralContent:   hex("#1d2433"),
	Info:             hex("#93339a"),
	InfoContent:      hex("#fdf0fe"),
	Success:          hex("#4a6b00"),
	SuccessContent:   hex("#f6fbe8"),
	Warning:          hex("#8c5e00"),
	WarningContent:   hex("#fff8e1"),
	Error:            hex("#a3123f"),
	ErrorContent:     hex("#fff0f3"),
	Username:         hex("#2f4f9e"),
}

// orchard is leaves, fruit and bark: leaf-green names, plum mods,
// sky-blue self, persimmon DMs, a bark-brown bar.
var orchard = Theme{
	Name:             "orchard",
	Light:            true,
	Base100:          hex("#f6f8f0"),
	Base200:          hex("#eaeee1"),
	Base300:          hex("#d8dfcb"),
	BaseContent:      hex("#1f2a1c"),
	Primary:          hex("#6f4a25"),
	PrimaryContent:   hex("#fbf5ec"),
	Secondary:        hex("#7d3a8c"),
	SecondaryContent: hex("#fbf0fd"),
	Accent:           hex("#b04a00"),
	AccentContent:    hex("#fff4ea"),
	Neutral:          hex("#d8dfcb"),
	NeutralContent:   hex("#1f2a1c"),
	Info:             hex("#1d5fa8"),
	InfoContent:      hex("#eef6ff"),
	Success:          hex("#00706a"),
	SuccessContent:   hex("#ebfbf9"),
	Warning:          hex("#8f6400"),
	WarningContent:   hex("#fff9e3"),
	Error:            hex("#b01e3a"),
	ErrorContent:     hex("#fff0f2"),
	Username:         hex("#2f6b2a"),
}

// orchid is neon in daylight: violet names, teal mods, green self,
// hot-magenta DMs and a magenta-purple bar, at ink weights.
var orchid = Theme{
	Name:             "orchid",
	Light:            true,
	Base100:          hex("#faf5fb"),
	Base200:          hex("#f0e8f3"),
	Base300:          hex("#e0d3e6"),
	BaseContent:      hex("#2a1a33"),
	Primary:          hex("#9a2bb5"),
	PrimaryContent:   hex("#fdf2ff"),
	Secondary:        hex("#007482"),
	SecondaryContent: hex("#ebfbfd"),
	Accent:           hex("#c4127f"),
	AccentContent:    hex("#fff0f8"),
	Neutral:          hex("#e0d3e6"),
	NeutralContent:   hex("#2a1a33"),
	Info:             hex("#2e7a1a"),
	InfoContent:      hex("#f0fbec"),
	Success:          hex("#0067b8"),
	SuccessContent:   hex("#eef6ff"),
	Warning:          hex("#8f5a00"),
	WarningContent:   hex("#fff8e1"),
	Error:            hex("#c02a1e"),
	ErrorContent:     hex("#fff2f0"),
	Username:         hex("#7a3fd0"),
}

// newsprint is a one-color press with spot inks: names in charcoal,
// no hue at all, so color only marks something happening. Mods in
// cyan, DMs in magenta, the bar in press black.
var newsprint = Theme{
	Name:             "newsprint",
	Light:            true,
	Base100:          hex("#f4f2ec"),
	Base200:          hex("#e9e6dd"),
	Base300:          hex("#d9d5c9"),
	BaseContent:      hex("#1a1a1a"),
	Primary:          hex("#26303b"),
	PrimaryContent:   hex("#f4f2ec"),
	Secondary:        hex("#00708f"),
	SecondaryContent: hex("#eef9ff"),
	Accent:           hex("#ad1973"),
	AccentContent:    hex("#fff0f8"),
	Neutral:          hex("#d9d5c9"),
	NeutralContent:   hex("#1a1a1a"),
	Info:             hex("#4338b8"),
	InfoContent:      hex("#f1f0ff"),
	Success:          hex("#2a7222"),
	SuccessContent:   hex("#f0fbee"),
	Warning:          hex("#8a6200"),
	WarningContent:   hex("#fff9e3"),
	Error:            hex("#c7241a"),
	ErrorContent:     hex("#fff2f0"),
	Username:         hex("#57534e"),
}

// ansi16 is every role as a slot of the terminal's own 16-color
// palette. Downsampling the sRGB themes to 16 colors collapses the
// warm roles into one red: the status bar became bright red on dark
// red, and names, mod names and [DM] all became the same bright red.
// Sixteen slots cannot tell one theme from another, so every dark
// theme shares this one (light ones share ansi16Light); what it keeps
// is that each role still reads as itself.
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
// shared 16-color palette for t's kind (ansi16, or ansi16Light for a
// Light theme), keeping t's name and Light. p must be the profile the
// program renders with, which Bubble Tea detects from its output and
// environment the same way colorprofile.Detect does.
func (t Theme) ForProfile(p colorprofile.Profile) Theme {
	if p != colorprofile.ANSI {
		return t
	}
	basic := ansi16
	if t.Light {
		basic = ansi16Light
	}
	basic.Name, basic.Light = t.Name, t.Light
	return basic
}

// ansi16Light is ansi16 for a light terminal: every role as a slot of
// the terminal's own palette, chosen to read on white. The dark table
// cannot be reused, because its names are BrightYellow (1.1:1 on
// xterm's white) and self is BrightCyan (1.3:1). Sixteen slots give a
// light background only four hues whose bright variant also survives
// (black, red, blue, magenta: green, yellow and cyan all wash out once
// bold is drawn in the bright slot), and there are four bold name
// roles, so each gets one of them.
var ansi16Light = Theme{
	Base100:     lipgloss.BrightWhite,
	Base200:     lipgloss.White,
	Base300:     lipgloss.White,
	BaseContent: lipgloss.Black,
	// The status bar: the terminal's own black as the bar. No hue is
	// safe here: emote codes are drawn in Primary as plain text, so it
	// must read on white, which rules out Yellow (1.7:1 on xterm), and
	// the only reliably light slot for the bar's text is BrightWhite,
	// which VS Code's light palette makes a mid gray (3.1:1 on its
	// Blue, 8.5:1 on Black). The cost is that emote codes are the body
	// color.
	Primary:        lipgloss.Black,
	PrimaryContent: lipgloss.BrightWhite,
	// Mod names and links. Magenta holds up whether bold is drawn as
	// Magenta or BrightMagenta, and stays apart from the other three
	// name roles in either rendering.
	Secondary:        lipgloss.Magenta,
	SecondaryContent: lipgloss.BrightWhite,
	// [DM] stays the loud one, and stays BrightRed as in ansi16 so
	// that a terminal without bold-as-bright still tells it from an
	// error line.
	Accent:         lipgloss.BrightRed,
	AccentContent:  lipgloss.Black,
	Neutral:        lipgloss.White,
	NeutralContent: lipgloss.Black,
	// Self, still the one cool color. Blue, not BrightBlue: where bold
	// is drawn bright the terminal promotes it anyway, and where it is
	// not (GNOME Terminal) plain Blue is the darker, safer of the two.
	// Cyan, the dark table's choice, is 2.0:1 on xterm's white.
	Info:        lipgloss.Blue,
	InfoContent: lipgloss.BrightWhite,
	// Inline code. Green is the obvious slot and the wrong one: 2.2:1
	// on xterm, 3.3:1 on Terminal.app. Code is text someone has to
	// read, so it shares self's Blue; the two never meet, since one is
	// a bold name in the name column and the other plain text inside a
	// message.
	Success:        lipgloss.Blue,
	SuccessContent: lipgloss.BrightWhite,
	// The mention bar: black on Yellow, a highlighter stripe. Not
	// BrightYellow as in ansi16: that is 1.1:1 against xterm's white,
	// so the bar would have no edge. Yellow is the one role here that
	// is weak as a foreground (the mention edge bar, 1.7:1 on xterm);
	// the row it marks is already the reverse-video stripe.
	Warning:        lipgloss.Yellow,
	WarningContent: lipgloss.Black,
	// Errors in plain red, so they never read as a DM.
	Error:        lipgloss.Red,
	ErrorContent: lipgloss.BrightWhite,
	// Ordinary speakers: the palette's dark gray, bold. The calm role
	// takes the slot with no hue, which leaves blue, magenta and red
	// for the names that mean something. Named as BrightBlack rather
	// than Black so it is the same gray whether or not the terminal
	// draws bold in the bright slot, and never the body color.
	Username: lipgloss.BrightBlack,
}

var builtin = map[string]Theme{
	ngchat.Name:      ngchat,
	classic.Name:     classic,
	neon.Name:        neon,
	fathom.Name:      fathom,
	phosphor.Name:    phosphor,
	ngchatLight.Name: ngchatLight,
	inkwell.Name:     inkwell,
	orchard.Name:     orchard,
	orchid.Name:      orchid,
	newsprint.Name:   newsprint,
}

// Default is the theme used when none is asked for: the site's own.
func Default() Theme { return ngchat }

// DefaultLight is the theme used when none is asked for and the
// terminal reports a light background: the site's brand, darkened to
// read on it.
func DefaultLight() Theme { return ngchatLight }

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
