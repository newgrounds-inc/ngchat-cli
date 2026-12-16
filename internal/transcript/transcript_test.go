package transcript

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/newgrounds-inc/ngchat-cli/internal/emote"
	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
)

var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b\]8;;[^\x1b]*\x1b\\`)

func plain(s string) string { return sgr.ReplaceAllString(s, "") }

var when = time.Date(2026, 9, 2, 13, 5, 0, 0, time.Local)

func chat(name, html string) Row {
	return Row{Kind: Chat, Username: name, HTML: html, At: when}
}

func event(text string) Row {
	return Row{Kind: Event, Text: text, At: when}
}

// drawn is the plain text of one row as the transcript would show it.
func drawn(tr Transcript, r Row) string { return plain(tr.drawInline(r)) }

func TestRemoveMessagesKeepsAnchor(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(80, 3)
	for id := int64(1); id <= 10; id++ {
		tr.Append(Row{Kind: Chat, MessageID: id, Username: "bob", HTML: fmt.Sprint(id)})
	}
	tr.LineUp(4)
	top := tr.rows[tr.locate().item].MessageID
	tr.RemoveMessages([]int64{1, 2, 9}, false)
	if tr.rows[tr.locate().item].MessageID != top {
		t.Fatal("deleting earlier messages moved the reader")
	}
	tr.RemoveMessages([]int64{top}, false)
	if tr.rows[tr.locate().item].MessageID != top+1 {
		t.Fatal("deleting the anchor skipped its successor")
	}
	tr.Append(Row{Kind: DM, HTML: "private"})
	tr.RemoveMessages(nil, true)
	if len(tr.Rows()) != 1 || !strings.Contains(tr.View(), "private") || !tr.Following() {
		t.Fatalf("reset left %v", tr.Rows())
	}
}

func TestDrawFormatsSpeaker(t *testing.T) {
	tr := New(theme.Default())
	tests := []struct {
		name string
		row  Row
		want string
	}{
		{"chat", chat("bob", "hi"), "<bob> hi"},
		{"dm", Row{Kind: DM, Username: "bob", HTML: "psst"}, "[DM] <bob> psst"},
		// The server's HTML already names the actor, so the row must
		// not repeat it.
		{"me", Row{Kind: Me, Username: "bob", HTML: "bob waves"}, "* bob waves"},
		{"slap", Row{Kind: Slap, Username: "bob", HTML: "bob slaps ann"}, "* bob slaps ann"},
		{"server", Row{Kind: Server, HTML: "<b>maintenance</b> soon"}, "maintenance soon"},
		{"event", event("bob joined"), "bob joined"},
		{"error", Row{Kind: Error, Text: "send failed"}, "✕ send failed"},
		{"roster", Row{Kind: Roster, Text: "2 users: ann, bob"}, "2 users: ann, bob"},
		{"gap", Row{Kind: Gap}, "── reconnected · older messages missing ──"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := drawn(tr, tc.row); got != tc.want {
				t.Errorf("row = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDividersFillTheWidth: the reconnect rows are rules across the
// viewport, time included when times are off and left to the prefix
// when they are on.
func TestDividersFillTheWidth(t *testing.T) {
	at := time.Date(2026, 12, 2, 17, 3, 0, 0, time.Local)
	tests := []struct {
		name  string
		row   Row
		times bool
		want  string
	}{
		{"gap", Row{Kind: Gap, At: at}, false,
			"── reconnected · older messages missing " + strings.Repeat("─", 20)},
		{"reconnected", Row{Kind: Reconnected, At: at}, false,
			"── reconnected 17:03 " + strings.Repeat("─", 39)},
		{"reconnected with times", Row{Kind: Reconnected, At: at}, true,
			"17:03 ── reconnected " + strings.Repeat("─", 39)},
		{"unread", Row{Kind: Unread, At: at}, false,
			"── new since 17:03 " + strings.Repeat("─", 41)},
		{"unread with times", Row{Kind: Unread, At: at}, true,
			"17:03 ── new " + strings.Repeat("─", 47)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := New(theme.Default())
			tr.Resize(60, 10)
			tr.SetOptions(Options{ShowTimes: tc.times})
			if got := drawn(tr, tc.row); got != tc.want {
				t.Errorf("row = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDrawConvertsHTML: rows go through the render package rather than
// printing raw markup.
func TestDrawConvertsHTML(t *testing.T) {
	tr := New(theme.Default())
	got := drawn(tr, chat("bob", `say <strong>hi</strong> to <a href="https://x.test">x</a>`))
	if strings.Contains(got, "<strong>") {
		t.Errorf("raw HTML reached the transcript: %q", got)
	}
	if !strings.Contains(got, "say hi to x") {
		t.Errorf("row = %q", got)
	}
}

// TestSpoilerToggle: the raw HTML stays on the row so a reveal draws
// from source instead of losing the hidden text.
func TestSpoilerToggle(t *testing.T) {
	tr := New(theme.Default())
	row := Row{Kind: Chat, Username: "bob", HTML: "the butler did it", Spoiler: true, At: when}

	hidden := drawn(tr, row)
	if strings.Contains(hidden, "butler") {
		t.Errorf("spoiler text leaked while hidden: %q", hidden)
	}
	if !strings.Contains(hidden, "ctrl+s") {
		t.Errorf("hidden spoiler should say how to reveal it: %q", hidden)
	}

	tr.SetOptions(Options{RevealSpoilers: true})
	if revealed := drawn(tr, row); !strings.Contains(revealed, "the butler did it") {
		t.Errorf("revealed spoiler = %q", revealed)
	}
}

func TestTimestampOption(t *testing.T) {
	tr := New(theme.Default())
	if got := drawn(tr, chat("bob", "hi")); got != "<bob> hi" {
		t.Errorf("row without times = %q", got)
	}
	tr.SetOptions(Options{ShowTimes: true})
	if got := drawn(tr, chat("bob", "hi")); got != "13:05 <bob> hi" {
		t.Errorf("row with times = %q", got)
	}
}

// TestNetworkTextCannotDriveTheTerminal: the username and the HTML
// arrive raw from the wire, so both are stripped of controls on the
// way to the screen. HTML keeps its line breaks (a message may span
// lines), so only the username is checked for a forged line.
func TestNetworkTextCannotDriveTheTerminal(t *testing.T) {
	const evil = "bob\x1b[2J\x1b]52;c;xxx\x07\nmallory"
	tr := New(theme.Default())
	for _, kind := range []Kind{Chat, DM, Me, Slap, Server} {
		got := tr.drawInline(Row{Kind: kind, Username: evil, HTML: "hi", At: when})
		if p := plain(got); strings.ContainsAny(p, "\x1b\x07\n") {
			t.Errorf("kind %d row %q carries a control or a forged line", kind, got)
		}
		got = tr.drawInline(Row{Kind: kind, Username: "bob", HTML: evil, At: when})
		if p := plain(got); strings.ContainsAny(p, "\x1b\x07") {
			t.Errorf("kind %d row %q carries a control from the HTML", kind, got)
		}
	}
}

func TestStylesFollowTheme(t *testing.T) {
	classic, _ := theme.Lookup("classic")
	tr := New(classic)
	if row := tr.drawInline(chat("bob", "hi")); !strings.Contains(row, "38;2;238;178;17") {
		t.Errorf("username does not carry classic username #eeb211: %q", row)
	}
}

// TestSetThemeRedrawsHeldRows: rows appended before the swap come back
// in the new theme's colors, not the ones they were first drawn in.
func TestSetThemeRedrawsHeldRows(t *testing.T) {
	classic, _ := theme.Lookup("classic")
	tr := New(theme.Default())
	tr.Resize(40, 4)
	tr.Append(chat("bob", "hi"))
	tr.SetTheme(classic)
	if v := tr.View(); !strings.Contains(v, "38;2;238;178;17") {
		t.Errorf("held row not redrawn in classic username #eeb211: %q", v)
	}
}

// spoilers is a sized transcript of 40 spoilers long enough to wrap to
// several lines once revealed, so a toggle changes the height of every
// row above the reader.
func spoilers() Transcript {
	tr := New(theme.Default())
	tr.Resize(40, 12)
	for i := 0; i < 40; i++ {
		tr.Append(Row{Kind: Chat, Username: "bob", Spoiler: true, At: when,
			HTML: fmt.Sprintf("row %d %s", i, strings.Repeat("x", 100))})
	}
	return tr
}

// TestToggleKeepsRowUnderTop: revealing a spoiler while reading back
// must keep the same row at the top of the screen even though every
// row changed height.
func TestToggleKeepsRowUnderTop(t *testing.T) {
	tr := spoilers()
	tr.PageUp()
	tr.PageUp()
	if tr.Following() {
		t.Fatal("pgup should have left the reader scrolled up")
	}
	want := tr.locate().item
	linesHidden := tr.vp.TotalLineCount()

	for _, o := range []Options{
		{RevealSpoilers: true},                  // reveal: rows grow
		{RevealSpoilers: true, ShowTimes: true}, // times: rows shift
		{ShowTimes: true},                       // hide again: rows shrink
	} {
		tr.SetOptions(o)
		if tr.Following() {
			t.Fatalf("%+v jumped to the bottom", o)
		}
		if got := tr.locate().item; got != want {
			t.Errorf("after %+v the row under the top is %d, want %d", o, got, want)
		}
	}
	tr.SetOptions(Options{RevealSpoilers: true, ShowTimes: true})
	if tr.vp.TotalLineCount() == linesHidden {
		t.Fatal("setup: revealing the spoilers did not change the line count")
	}
}

// TestToggleAtBottomStaysAtBottom: a reader following the newest row
// keeps following it through a toggle, however the heights change.
func TestToggleAtBottomStaysAtBottom(t *testing.T) {
	tr := spoilers()
	tr.SetOptions(Options{RevealSpoilers: true})
	if !tr.Following() {
		t.Error("revealing spoilers while at the bottom scrolled up")
	}
}

// TestResizeKeepsRowUnderTop: a narrower terminal re-wraps every row,
// and the reader stays on theirs.
func TestResizeKeepsRowUnderTop(t *testing.T) {
	tr := spoilers()
	tr.SetOptions(Options{RevealSpoilers: true})
	tr.PageUp()
	tr.PageUp()
	want := tr.locate().item
	tr.Resize(25, 12)
	if tr.Following() {
		t.Fatal("the resize jumped to the bottom")
	}
	if got := tr.locate().item; got != want {
		t.Errorf("row under the top after the resize = %d, want %d", got, want)
	}
}

// TestAppendKeepsScrolledUpReader: a new row never yanks a reader who
// paged up; Follow is how they come back.
func TestAppendKeepsScrolledUpReader(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(80, 10)
	for i := 0; i < 30; i++ {
		tr.Append(event(fmt.Sprint(i)))
	}
	if !tr.Following() {
		t.Fatal("a fresh transcript should be following")
	}
	tr.PageUp()
	tr.Append(event("later"))
	if tr.Following() {
		t.Fatal("a new row yanked the scrolled-up reader")
	}
	if strings.Contains(plain(tr.View()), "later") {
		t.Error("the new row is on screen while scrolled up")
	}
	tr.Follow()
	if !tr.Following() || !strings.Contains(plain(tr.View()), "later") {
		t.Errorf("Follow did not show the newest row: %q", plain(tr.View()))
	}
	tr.PageUp()
	tr.PageDown()
	if !tr.Following() {
		t.Error("paging down from one screen up did not reach the bottom")
	}
}

// TestUnreadMoves: the transcript holds one Unread divider. Appending
// another removes the first, and a reader scrolled up stays on the row
// they were reading although a row above it went away.
func TestUnreadMoves(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(80, 5)
	tr.Append(Row{Kind: Unread, At: when})
	for i := 0; i < 30; i++ {
		tr.Append(event(fmt.Sprint(i)))
	}
	tr.PageUp()
	top := screen(tr)[0]
	tr.Append(Row{Kind: Unread, At: when})
	tr.Append(event("later"))

	var unread []int
	for i, r := range tr.Rows() {
		if r.Kind == Unread {
			unread = append(unread, i)
		}
	}
	if !slices.Equal(unread, []int{30}) {
		t.Errorf("Unread rows at %v, want only the new one at 30", unread)
	}
	if got := screen(tr)[0]; got != top {
		t.Errorf("top line = %q after the divider moved, want %q", got, top)
	}
	tr.Follow()
	got := strings.Join(screen(tr), "\n")
	if !strings.Contains(got, "── new since 13:05") || !strings.Contains(got, "later") {
		t.Errorf("bottom = %q, want the divider above the new row", got)
	}
}

// TestOptionsRoundTrip: a toggle reads the options back, flips one,
// and sets them; setting the same options again is a no-op.
func TestOptionsRoundTrip(t *testing.T) {
	tr := New(theme.Default())
	o := tr.Options()
	o.ShowTimes = true
	tr.SetOptions(o)
	if got := tr.Options(); got != (Options{ShowTimes: true}) {
		t.Errorf("options = %+v", got)
	}
	tr.SetOptions(o)
	if got := drawn(tr, chat("bob", "hi")); got != "13:05 <bob> hi" {
		t.Errorf("row after a repeated set = %q", got)
	}
}

// TestAppendTrimKeepsRowUnderTop: when the cap drops the oldest rows
// the anchored row moves up the slice; the reader must stay on it
// rather than slide by however many rows fell off.
func TestAppendTrimKeepsRowUnderTop(t *testing.T) {
	tr := New(theme.Default())
	for i := 0; i < MaxRows-1; i++ {
		tr.Append(event(fmt.Sprint(i)))
	}
	tr.Resize(80, 24)
	tr.PageUp()
	before := tr.Rows()[tr.locate().item].Text
	for i := 0; i < 5; i++ { // the last four each drop one row
		tr.Append(event("new"))
	}
	if after := tr.Rows()[tr.locate().item].Text; after != before {
		t.Errorf("row under the top = %q after the trim, want %q", after, before)
	}
	if tr.vp.TotalLineCount() != MaxRows {
		t.Errorf("lines after the trim = %d, want %d", tr.vp.TotalLineCount(), MaxRows)
	}
}

func TestCap(t *testing.T) {
	tr := New(theme.Default())
	for i := 0; i < MaxRows+50; i++ {
		tr.Append(event(fmt.Sprint(i)))
	}
	if n := len(tr.Rows()); n != MaxRows {
		t.Fatalf("rows = %d, want %d", n, MaxRows)
	}
	if got := tr.Rows()[0].Text; got != "50" {
		t.Errorf("oldest kept = %q, want the 51st appended", got)
	}
}

// TestAppendBeforeResize: rows that arrive before the terminal size
// is known are drawn on the first Resize, at the bottom.
func TestAppendBeforeResize(t *testing.T) {
	tr := New(theme.Default())
	tr.Append(event("early"))
	if tr.View() != "" {
		t.Errorf("view before a size = %q, want nothing", tr.View())
	}
	if !tr.Following() {
		t.Error("an unsized transcript should report following")
	}
	tr.Resize(80, 5)
	if !strings.Contains(plain(tr.View()), "early") {
		t.Errorf("the early row is missing after the first resize: %q", plain(tr.View()))
	}
	tr.Append(event("late"))
	if !strings.Contains(plain(tr.View()), "late") {
		t.Errorf("an appended row is missing: %q", plain(tr.View()))
	}
}

// TestShrinkKeepsFollowing: a terminal that gets smaller while the
// reader is at the bottom keeps them there. The anchor is read before
// the size changes; reading it after (as the UI once did) sees the
// bottom move out from under the offset and leaves the reader scrolled
// up with the "more messages below" banner.
func TestShrinkKeepsFollowing(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"height only", 80, 18},
		{"width and height", 60, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := New(theme.Default())
			tr.Resize(80, 24)
			for i := 0; i < 60; i++ {
				tr.Append(event(fmt.Sprint(i)))
			}
			tr.Resize(tc.w, tc.h)
			if !tr.Following() {
				t.Errorf("shrinking to %dx%d left the reader scrolled up", tc.w, tc.h)
			}
			if !strings.Contains(plain(tr.View()), "59") {
				t.Errorf("newest row is off screen after the shrink: %q", plain(tr.View()))
			}
		})
	}
}

// TestHeightOnlyResizeKeepsOffset: the completion list opening and
// closing only changes the height, which must not scroll a reader who
// paged up.
func TestHeightOnlyResizeKeepsOffset(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(80, 21)
	for i := 0; i < 60; i++ {
		tr.Append(event(fmt.Sprint(i)))
	}
	tr.Resize(80, 18)
	tr.PageUp()
	before := tr.vp.YOffset()
	tr.Resize(80, 21)
	if after := tr.vp.YOffset(); after != before {
		t.Errorf("offset moved from %d to %d on a height-only resize", before, after)
	}
	if h := tr.Height(); h != 21 {
		t.Errorf("height = %d, want 21", h)
	}
}

// TestHeightOnlyResizeReclampsPastBottom: viewport.SetHeight (bubbles
// v2.2.1) does not reclamp the offset on its own, so growing back
// could leave it referencing lines past the end of the content; the
// transcript snaps to the bottom rather than draw blank filler.
func TestHeightOnlyResizeReclampsPastBottom(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(80, 21)
	for i := 0; i < 30; i++ {
		tr.Append(event(fmt.Sprint(i)))
	}
	tr.Resize(80, 18)
	tr.vp.SetYOffset(tr.vp.YOffset() - 1) // one line above the bottom
	if tr.Following() {
		t.Fatal("setup: expected to be one line above the bottom")
	}
	tr.Resize(80, 21)
	if tr.vp.PastBottom() {
		t.Errorf("growing the viewport left it past the bottom (offset %d, height %d)",
			tr.vp.YOffset(), tr.vp.Height())
	}
}

// screen is the sized transcript's visible lines, plain and with the
// padding lipgloss adds trimmed.
func screen(tr Transcript) []string {
	var out []string
	for _, l := range strings.Split(plain(tr.View()), "\n") {
		if l = strings.TrimRight(l, " "); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// TestWideLayout pins the name column: right-aligned to the widest
// name, a hanging indent for wrapped lines, a grouped follow-up with
// its name and repeated time left blank, the accent bar on mentions
// and DMs, and events starting where the name column does.
func TestWideLayout(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(60, 20)
	tr.SetOptions(Options{ShowTimes: true})
	tr.Append(chat("pico_fan_99", "anyone here?"))
	tr.Append(chat("pico_fan_99", "hello?"))
	tr.Append(chat("voxel_val", strings.Repeat("word ", 10)+"end"))
	tr.Append(chat("alice", "hi"))
	tr.Append(Row{Kind: Chat, Username: "alice", Mention: true, HTML: "hey you", At: when})
	tr.Append(Row{Kind: DM, Username: "alice", Mention: true, HTML: "psst", At: when})
	tr.Append(Row{Kind: DM, Username: "alice", Mention: true, HTML: "again", At: when})
	tr.Append(Row{Kind: Me, Username: "bob", HTML: "bob waves", At: when})
	tr.Append(Row{Kind: Error, Text: "too quickly", At: when})
	want := []string{
		" 13:05  pico_fan_99 │ anyone here?",
		"                    │ hello?",
		" 13:05    voxel_val │ word word word word word word word",
		"                    │ word word word end",
		" 13:05        alice │ hi",
		"▌13:05        alice │ hey you",
		"▌13:05   [DM] alice │ psst",
		"▌                   │ again",
		" 13:05            * │ bob waves",
		" 13:05  ✕ too quickly",
	}
	if got := screen(tr); !slices.Equal(got, want) {
		t.Errorf("screen =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBlockEmoteStartsOnAvailableLine(t *testing.T) {
	const span = "<span class='ng-emoticon-tfPls'></span>"
	for _, tc := range []struct {
		name   string
		html   string
		first  int
		images int
	}{
		{"emote alone", span, 0, 1},
		{"after text", "before" + span, 1, 1},
		{"after line break", "before<br>" + span, 1, 1},
		{"after whitespace", "before<br> " + span, 1, 1},
		{"space-separated emotes", span + " " + span, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := New(theme.Default())
			tr.Resize(80, 30)
			images := emote.New()
			tr.SetOptions(Options{Images: images, CellWidth: 10, CellHeight: 20})
			tr.Append(chat("bob", tc.html))
			lines := strings.Split(tr.View(), "\n")
			_, height := images.GridSize("tfPls", 10, 20, 70, 200)
			if height < 2 {
				t.Fatal("fixture must span multiple rows")
			}
			for i := tc.first; i < tc.first+height*tc.images; i++ {
				if !strings.Contains(lines[i], "ngchat-grid:tfPls/") ||
					!strings.Contains(plain(lines[i]), "│ ~") {
					t.Fatalf("expected image at body start on line %d, got %q", i, lines[i])
				}
			}
		})
	}
}

func TestTimestampedMOTDEmoteFitsBody(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "")
	images := emote.New()
	tr := New(theme.Default())
	tr.Resize(24, 30)
	tr.SetOptions(Options{Images: images, CellWidth: 10, CellHeight: 20, ShowTimes: true})
	tr.Append(Row{Kind: MOTD, At: when, HTML: "<span class='ng-emoticon-ngaSmile ng-emoticon'></span>"})
	view, _ := images.Frame(tr.View())
	imageRows := 0
	for _, line := range strings.Split(view, "\n") {
		if n := strings.Count(line, "\U0010eeee"); n != 0 {
			if n != 17 {
				t.Fatalf("image row spans %d cells, want 17", n)
			}
			imageRows++
		}
	}
	if imageRows != 9 {
		t.Fatalf("got %d image rows for 170 pixels, want 9", imageRows)
	}
}

// TestMOTDBox: the message of the day is boxed and titled in both
// layouts, its body wrapped inside the borders, so it stands apart
// from the history even under NO_COLOR.
func TestMOTDBox(t *testing.T) {
	motd := Row{Kind: MOTD, HTML: "Welcome to <b>NG Chat</b>, be nice", At: when}
	tests := []struct {
		name  string
		width int
		times bool
		want  []string
	}{
		{"wide", 60, false, []string{
			" ╭─ message of the day ────────────────────────────────────╮",
			" │ Welcome to NG Chat, be nice                             │",
			" ╰─────────────────────────────────────────────────────────╯",
		}},
		{"wide with times", 60, true, []string{
			" 13:05  ╭─ message of the day ─────────────────────────────╮",
			"        │ Welcome to NG Chat, be nice                      │",
			"        ╰──────────────────────────────────────────────────╯",
		}},
		{"narrow wraps", 30, false, []string{
			"╭─ message of the day ───────╮",
			"│ Welcome to NG Chat, be     │",
			"│ nice                       │",
			"╰────────────────────────────╯",
		}},
		{"too narrow for the box", 20, false, []string{
			"message of the day",
			"Welcome to NG Chat,",
			"be nice",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := New(theme.Default())
			tr.Resize(tc.width, 10)
			tr.SetOptions(Options{ShowTimes: tc.times})
			tr.Append(motd)
			if got := screen(tr); !slices.Equal(got, tc.want) {
				t.Errorf("screen =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
			for _, l := range strings.Split(plain(tr.View()), "\n") {
				if w := len([]rune(strings.TrimRight(l, " "))); w > tc.width {
					t.Errorf("line %q is %d wide, viewport %d", l, w, tc.width)
				}
			}
			// The blank line either side is what keeps it off the
			// history, and screen drops blank lines, so pin them here.
			lines := tr.wrap(0)
			if lines[0] != "" || lines[len(lines)-1] != "" {
				t.Errorf("MOTD lines %q do not start and end blank", lines)
			}
		})
	}
}

// TestCardBox: a Card draws in the MOTD's box under its own title, the
// definitions in one column, and one too long for the box wraps under
// its own start rather than under the terms. Too narrow for that
// column, definitions move under their terms.
func TestCardBox(t *testing.T) {
	card := Row{Kind: Card, Title: "keys", At: when,
		Text: "enter\tsend\nctrl+c\tquit, or ctrl+d on an empty line"}
	tests := []struct {
		name  string
		width int
		want  []string
	}{
		{"fits", 50, []string{
			"╭─ keys ─────────────────────────────────────────╮",
			"│ enter   send                                   │",
			"│ ctrl+c  quit, or ctrl+d on an empty line       │",
			"╰────────────────────────────────────────────────╯",
		}},
		{"wraps under its column", 30, []string{
			"╭─ keys ─────────────────────╮",
			"│ enter   send               │",
			"│ ctrl+c  quit, or ctrl+d on │",
			"│         an empty line      │",
			"╰────────────────────────────╯",
		}},
		{"too narrow for the box", 9, []string{
			"keys",
			"enter",
			"  send",
			"ctrl+c",
			"  quit,",
			"  or",
			"  ctrl+d",
			"  on an",
			"  empty",
			"  line",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := New(theme.Default())
			tr.Resize(tc.width, 20)
			tr.Append(card)
			if got := screen(tr); !slices.Equal(got, tc.want) {
				t.Errorf("screen =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// TestNarrowFallsBackInline: below gutterBelow columns the name column
// would leave the body too little room, so rows draw as "<name> body".
func TestNarrowFallsBackInline(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(gutterBelow-1, 5)
	tr.Append(chat("bob", "hi"))
	tr.Append(chat("bob", "again"))
	if got, want := screen(tr), []string{"<bob> hi", "<bob> again"}; !slices.Equal(got, want) {
		t.Errorf("screen = %q, want %q", got, want)
	}
	tr.Resize(gutterBelow, 5)
	if got, want := screen(tr), []string{" bob │ hi", "     │ again"}; !slices.Equal(got, want) {
		t.Errorf("after widening, screen = %q, want %q", got, want)
	}
}

// TestGutterGrowsAndCaps: a longer name widens the column for every
// row already drawn, up to maxGutter, past which names are cut.
func TestGutterGrowsAndCaps(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(60, 5)
	tr.Append(chat("bob", "one"))
	tr.Append(chat("carol", "two"))
	if got := screen(tr)[0]; got != "   bob │ one" {
		t.Errorf("first row after a longer name = %q", got)
	}
	tr.Append(chat(strings.Repeat("x", 30), "three"))
	got := screen(tr)
	if want := strings.Repeat("x", maxGutter-1) + "… │ three"; got[2] != " "+want {
		t.Errorf("long name row = %q, want %q", got[2], " "+want)
	}
	if want := " " + strings.Repeat(" ", maxGutter-3) + "bob │ one"; got[0] != want {
		t.Errorf("first row at the cap = %q, want %q", got[0], want)
	}
}

// TestJoinLeaveCollapse: a leave close behind the same user's join
// folds into it; a later leave, or someone else's, does not.
func TestJoinLeaveCollapse(t *testing.T) {
	joined := func(name string, at time.Time) Row { return Row{Kind: Joined, Username: name, At: at} }
	left := func(name string, at time.Time) Row { return Row{Kind: Left, Username: name, At: at} }
	tests := []struct {
		name string
		rows []Row
		want []Kind
	}{
		{"pair collapses", []Row{joined("bob", when), left("bob", when.Add(3*time.Second))},
			[]Kind{JoinedLeft}},
		{"across other rows", []Row{joined("bob", when), joined("ann", when),
			chat("ann", "hi"), left("bob", when.Add(ChurnWindow))},
			[]Kind{JoinedLeft, Joined, Chat}},
		{"too late", []Row{joined("bob", when), left("bob", when.Add(ChurnWindow+time.Second))},
			[]Kind{Joined, Left}},
		{"spoke in between", []Row{joined("bob", when), chat("bob", "hi"),
			left("bob", when.Add(time.Second))},
			[]Kind{Joined, Chat, Left}},
		{"someone else", []Row{joined("bob", when), left("ann", when)},
			[]Kind{Joined, Left}},
		{"leave alone", []Row{left("bob", when)}, []Kind{Left}},
		{"across an old unread divider", []Row{joined("bob", when),
			{Kind: Unread, At: when.Add(-time.Hour)}, chat("ann", "hi"),
			left("bob", when.Add(time.Second))},
			[]Kind{JoinedLeft, Unread, Chat}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := New(theme.Default())
			tr.Resize(60, 10)
			for _, r := range tc.rows {
				tr.Append(r)
			}
			var got []Kind
			for _, r := range tr.Rows() {
				got = append(got, r.Kind)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("kinds = %v, want %v", got, tc.want)
			}
			if len(tr.lines) != len(tr.Rows()) {
				t.Errorf("%d lines for %d one-line rows", len(tr.lines), len(tr.Rows()))
			}
		})
	}

	tr := New(theme.Default())
	tr.Resize(60, 5)
	tr.Append(joined("bob", when))
	tr.Append(left("bob", when))
	if got := strings.TrimSpace(screen(tr)[0]); got != "── bob joined · left ──" {
		t.Errorf("collapsed row = %q", got)
	}
}

// TestTrimRenamesGroupedRow: when the cap drops a speaker's first row,
// their next row becomes the oldest and must carry the name itself.
func TestTrimRenamesGroupedRow(t *testing.T) {
	tr := New(theme.Default())
	// Filled before sizing, so the rows are drawn once rather than on
	// every append.
	tr.Append(chat("ann", "first"))
	for i := 1; i < MaxRows; i++ {
		tr.Append(chat("bob", fmt.Sprintf("row %d", i)))
	}
	tr.Resize(60, 3)
	if strings.Contains(tr.lines[1], "bob") == strings.Contains(tr.lines[2], "bob") {
		t.Fatalf("setup: rows 1 and 2 should differ in naming bob: %q / %q",
			plain(tr.lines[1]), plain(tr.lines[2]))
	}
	tr.Append(chat("bob", "last"))
	if got := plain(tr.lines[0]); !strings.Contains(got, "bob │ row 1") {
		t.Errorf("new oldest row = %q, want it to name bob", got)
	}
	if got := plain(tr.lines[1]); strings.Contains(got, "bob") {
		t.Errorf("second row = %q, want it still grouped", got)
	}
}

// TestWideBodyUsesThemeRoles: links, code and emotes in a body follow
// the theme rather than fixed ANSI slots.
func TestWideBodyUsesThemeRoles(t *testing.T) {
	classic, _ := theme.Lookup("classic")
	tr := New(classic)
	tr.Resize(60, 3)
	tr.Append(chat("bob", `<a href="https://x.test">x</a>`))
	tr.Append(Row{Kind: Server, HTML: `<a href="https://x.test">y</a>`, At: when})
	// classic secondary #eeb211, in the chat body and the server row.
	if v := tr.View(); strings.Count(v, "38;2;238;178;17") < 2 {
		t.Errorf("links do not both carry classic secondary: %q", v)
	}
}

// TestDayDivider: a row on a new local date is led by a divider naming
// it, the year only when that changed too, and the first row under it
// names its speaker even when the speaker is the same. The first row
// held gets one only when it is not from today, and the Unread mark
// and reconnect dividers, stamped when they happened to the reader,
// are not dates.
func TestDayDivider(t *testing.T) {
	day1 := time.Date(2026, 12, 1, 23, 58, 0, 0, time.Local)
	day2 := time.Date(2026, 12, 2, 0, 1, 0, 0, time.Local)
	day3 := time.Date(2027, 1, 1, 9, 0, 0, 0, time.Local)
	at := func(r Row, when time.Time) Row { r.At = when; return r }
	tests := []struct {
		name  string
		width int
		today time.Time
		rows  []Row
		want  []string
	}{
		{"wide", 60, time.Time{}, []Row{
			at(chat("ann", "late"), day1),
			at(chat("ann", "early"), day2),
			at(chat("ann", "same day"), day2),
			at(event("bob joined"), day3),
		}, []string{
			" ann │ late",
			" ── Wed 2 Dec " + strings.Repeat("─", 46),
			" ann │ early",
			"     │ same day",
			" ── Fri 1 Jan 2027 " + strings.Repeat("─", 41),
			" bob joined",
		}},
		{"narrow", 30, time.Time{}, []Row{
			at(chat("ann", "late"), day1),
			at(chat("ann", "early"), day2),
		}, []string{
			"<ann> late",
			"── Wed 2 Dec " + strings.Repeat("─", 17),
			"<ann> early",
		}},
		// The Unread mark, stamped today, sits between two of
		// yesterday's rows: no divider either side of it.
		{"unread skipped", 60, time.Time{}, []Row{
			at(chat("ann", "late"), day1),
			{Kind: Unread, At: day2},
			at(chat("bob", "later"), day1),
		}, []string{
			" ann │ late",
			" ── new since 00:01 " + strings.Repeat("─", 40),
			" bob │ later",
		}},
		// A reconnect after midnight: the divider is stamped today but
		// the backfill behind it is last night's, so the date changes
		// once, at today's first line, rather than going back and forth.
		{"reconnect over midnight", 60, time.Time{}, []Row{
			at(chat("ann", "late"), day1),
			{Kind: Reconnected, At: day2},
			at(chat("bob", "backfilled"), day1),
			at(chat("bob", "early"), day2),
		}, []string{
			" ann │ late",
			" ── reconnected 00:01 " + strings.Repeat("─", 38),
			" bob │ backfilled",
			" ── Wed 2 Dec " + strings.Repeat("─", 46),
			" bob │ early",
		}},
		{"backfill all from before today", 60, day2, []Row{
			at(chat("ann", "late"), day1),
		}, []string{
			" ── Tue 1 Dec " + strings.Repeat("─", 46),
			" ann │ late",
		}},
		{"first row from today", 60, day2, []Row{
			at(chat("ann", "early"), day2),
		}, []string{
			" ann │ early",
		}},
		{"first row from last year", 60, day3, []Row{
			at(chat("ann", "late"), day1),
		}, []string{
			" ── Tue 1 Dec 2026 " + strings.Repeat("─", 41),
			" ann │ late",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := New(theme.Default())
			tr.SetToday(tc.today)
			tr.Resize(tc.width, 20)
			for _, r := range tc.rows {
				tr.Append(r)
			}
			if got := screen(tr); !slices.Equal(got, tc.want) {
				t.Errorf("screen =\n%s\nwant\n%s",
					strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// TestOptionsBeforeResize: options set before the first size, as the
// UI does for NGCHAT_TIMES, draw with that size.
func TestOptionsBeforeResize(t *testing.T) {
	tr := New(theme.Default())
	tr.SetOptions(Options{ShowTimes: true})
	tr.Append(chat("ann", "hi"))
	tr.Resize(60, 3)
	if got := screen(tr); len(got) != 1 || !strings.HasPrefix(got[0], " 13:05") {
		t.Errorf("screen = %q, want the row timestamped", got)
	}
}

// TestTrimDatesFirstRowBehindMarker: when the cap leaves an undated
// marker as the oldest row, the dated row behind it now compares with
// today and gains its day divider without waiting for a rebuild.
func TestTrimDatesFirstRowBehindMarker(t *testing.T) {
	day1 := time.Date(2026, 12, 1, 23, 58, 0, 0, time.Local)
	day2 := time.Date(2026, 12, 2, 0, 1, 0, 0, time.Local)
	tr := New(theme.Default())
	tr.SetToday(day2)
	// Filled before sizing, so the rows are drawn once.
	tr.Append(Row{Kind: Chat, Username: "ann", HTML: "first", At: day1})
	tr.Append(Row{Kind: Reconnected, At: day2})
	for i := 2; i < MaxRows; i++ {
		tr.Append(Row{Kind: Chat, Username: "bob", HTML: "old", At: day1})
	}
	tr.Resize(60, 3)
	tr.Append(Row{Kind: Chat, Username: "bob", HTML: "old", At: day1})
	if got := plain(tr.lines[1]); !strings.Contains(got, "Tue 1 Dec") {
		t.Errorf("line under the marker = %q, want the day divider", got)
	}
}

// TestTrimWithNoDatedRow: a trim over a buffer with no dated row walks
// every drawn row and stops short of the one being appended, which has
// no lines yet.
func TestTrimWithNoDatedRow(t *testing.T) {
	tr := New(theme.Default())
	tr.Resize(60, 3)
	for range MaxRows + 1 {
		tr.Append(Row{Kind: Event, Text: "x"})
	}
	if got := len(tr.Rows()); got != MaxRows {
		t.Errorf("rows = %d, want %d", got, MaxRows)
	}
}
