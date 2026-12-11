package render

import (
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

// ansi matches SGR sequences and OSC 8 hyperlink markers so assertions can
// compare plain text regardless of the color profile lipgloss detects in
// the test environment.
var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b\]8;;[^\x1b]*\x1b\\`)

func plain(s string) string { return ansi.ReplaceAllString(s, "") }

func TestVoteKeycaps(t *testing.T) {
	const fragment = "vote <b>1&#xfe0f;&#x20e3;</b> or 2\u20e3<br>#️⃣ *️⃣ 👍🏽"
	for _, tc := range []struct {
		plainKeycaps bool
		want         string
	}{
		{true, "vote 1 or 2\n# * 👍🏽"},
		{false, "vote 1️⃣ or 2\u20e3\n#️⃣ *️⃣ 👍🏽"},
	} {
		got := plain(defaultPalette.text(fragment, tc.plainKeycaps))
		if got != tc.want {
			t.Errorf("plainKeycaps=%t: got %q, want %q", tc.plainKeycaps, got, tc.want)
		}
	}
}

func TestText(t *testing.T) {
	tests := []struct {
		name     string
		fragment string
		want     string
	}{
		{"plain", "hello", "hello"},
		{"entities decoded", "a &amp; b &lt;c&gt;", "a & b <c>"},
		{"bold", "<strong>bold</strong>", "bold"},
		{"nested styles", "<strong>a <em>b</em></strong>", "a b"},
		{"br becomes newline", "one<br>two", "one\ntwo"},
		{"block end becomes newline", "<p>one</p><p>two</p>", "one\ntwo"},
		{"unknown tag degrades to text", "<div><foo>text</foo></div>", "text"},
		{"stray end tag does not panic", "</strong>text", "text"},
		{"trailing whitespace trimmed", "text<br><br>", "text"},

		// A link whose visible text already is the URL needs no repeat.
		{"link text differs from href",
			`<a href="https://example.com/x">click</a>`,
			"click"},
		{"link text equals href",
			`<a href="https://example.com/x">https://example.com/x</a>`,
			"https://example.com/x"},
		{"link without href", `<a>bare</a>`, "bare"},
		// The server's mention markup: the name is the destination, so
		// no visible href.
		{"mention keeps only the name",
			`<a href="//bob.newgrounds.com" title="Check out bob's user page!" target="_blank">@bob</a>`,
			"@bob"},
		{"group mention keeps only the name",
			`<a href="https://www.newgrounds.com" title="Visit Newgrounds!" target="_blank">@!everyone</a>`,
			"@!everyone"},
		{"mention on the dev stack keeps only the name",
			`<a href="//brenbot.newgrounds-d.com" title="Check out BrenBot's user page!" target="_blank">@BrenBot</a>`,
			"@BrenBot"},
		{"group mention on the dev stack keeps only the name",
			`<a href="https://www.newgrounds-d.com" title="Visit Newgrounds!" target="_blank">@!everyone</a>`,
			"@!everyone"},

		{"image with alt and src",
			`<img src="https://example.com/i.png" alt="cat">`,
			"[cat] [image: https://example.com/i.png]"},
		{"image without alt",
			`<img src="https://example.com/i.png">`,
			"[image: https://example.com/i.png]"},

		{"emote from title",
			`<span class="ng-emoticon-ngaHoldup ng-emoticon" title="ngaHoldup"></span>`,
			":ngaHoldup:"},
		{"emote from class",
			`<span class="ng-emoticon-ngaWink ng-emoticon"></span>`,
			":ngaWink:"},
		{"emoticon marker without code renders nothing",
			`<span class="ng-emoticon"></span>`, ""},
		{"non-emote span passes through text",
			`<span class="other">text</span>`, "text"},
		{"unrelated class containing the marker",
			`<span class="other-ng-emoticon" title="ngbSmile">text</span>`, "text"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := plain(Text(tc.fragment)); got != tc.want {
				t.Errorf("Text(%q)\n got %q\nwant %q",
					tc.fragment, got, tc.want)
			}
		})
	}
}

// TestTextStylesAreApplied guards the styling path itself, which the plain
// comparisons above deliberately strip.
func TestTextStylesAreApplied(t *testing.T) {
	got := Text("<strong>bold</strong>")
	if got == "bold" {
		t.Skip("no color profile in this environment; styling is a no-op")
	}
	if plain(got) != "bold" {
		t.Errorf("styled output %q does not reduce to %q", got, "bold")
	}
}

// TestTextHyperlinks checks the OSC 8 wrapping itself, which plain()
// strips: the link text is the only carrier of the URL.
func TestTextHyperlinks(t *testing.T) {
	got := Text(`<a href="https://example.com/x">click</a>`)
	want := "\x1b]8;;https://example.com/x\x1b\\"
	if strings.Count(got, want) != 1 {
		t.Errorf("Text() = %q, want one hyperlink opener for %q", got, want)
	}
	if strings.Count(got, "\x1b]8;;\x1b\\") != 1 {
		t.Errorf("Text() = %q, want one hyperlink closer", got)
	}
	if Hyperlink("", "x") != "x" {
		t.Error("Hyperlink with no URL should return the text unchanged")
	}
	mention := Text(`<a href="//bob.newgrounds.com">@bob</a>`)
	if !strings.Contains(mention, "\x1b]8;;https://bob.newgrounds.com\x1b\\") {
		t.Errorf("mention = %q, want a scheme added to the scheme-relative href", mention)
	}
}

// TestPaletteColors: a palette's three colors reach the code, link and
// emote they are for, so a themed body is not stuck on ANSI slots.
func TestPaletteColors(t *testing.T) {
	p := Palette{
		Code:  lipgloss.Color("#010203"),
		Link:  lipgloss.Color("#040506"),
		Emote: lipgloss.Color("#070809"),
	}
	tests := []struct {
		name, fragment, sgr string
	}{
		{"code", "<code>x</code>", "38;2;1;2;3"},
		{"link", `<a href="https://x.test">x</a>`, "38;2;4;5;6"},
		{"emote", `<span class="ng-emoticon-ok ng-emoticon" title="ok"></span>`, "38;2;7;8;9"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.Text(tc.fragment); !strings.Contains(got, tc.sgr) {
				t.Errorf("Text(%q) = %q, want %s", tc.fragment, got, tc.sgr)
			}
		})
	}
}
