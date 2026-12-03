//go:build e2e

package e2e

import (
	"image/color"
	"regexp"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// locate finds text on screen and returns its row and the cells it
// occupies.
func locate(t *testing.T, tm *term, text string) (int, []uv.Cell) {
	t.Helper()
	for y := range tm.height() {
		if cells, ok := find(tm.cells(y), text); ok {
			return y, cells
		}
	}
	t.Fatalf("%q not on screen:\n%s", text, tm.screen())
	return -1, nil
}

// find returns the cells of row that spell text. Matching runs over
// cell contents, so a wide glyph earlier on the row cannot shift the
// columns.
func find(row []uv.Cell, text string) ([]uv.Cell, bool) {
	var b strings.Builder
	var starts []int // byte offset in b → cell index
	for i, c := range row {
		for range len(c.Content) {
			starts = append(starts, i)
		}
		b.WriteString(c.Content)
	}
	i := strings.Index(b.String(), text)
	if i < 0 {
		return nil, false
	}
	return row[starts[i] : starts[i+len(text)-1]+1], true
}

// mentionName returns the sender-name cells on the row holding the
// mention; the highlight is on the name, as on the web.
func mentionName(t *testing.T, tm *term) []uv.Cell {
	t.Helper()
	y, _ := locate(t, tm, "mentionrow")
	name, ok := find(tm.cells(y), "alice")
	if !ok {
		t.Fatalf("no sender name on the mention row:\n%s", tm.row(y))
	}
	return name
}

// visibleEscapes matches control-sequence debris printed as text, the
// symptom of escapes a terminal mode should not have been sent.
var visibleEscapes = regexp.MustCompile(`\x1b|\[[0-9;:]*m|\]8;;`)

// joinedRoom starts a run and waits until it is online with one styled
// message and one mention on screen.
func joinedRoom(t *testing.T, o opts) (*world, *term, *chatConn) {
	t.Helper()
	w := newWorld(t)
	tm := w.start(t, o)
	c := w.chat.waitConn(10 * time.Second)
	tm.waitFor("#general · online", 10*time.Second)
	c.send(chatMessage(`plain <strong>boldword</strong> and ` +
		`<a href="https://www.newgrounds.com/portal" target="_blank">portal link</a>`))
	m := chatMessage("hey @" + selfName + " mentionrow")
	m["mentions"] = []string{selfName}
	c.send(m)
	tm.waitFor("mentionrow", 10*time.Second)
	return w, tm, c
}

func quit(t *testing.T, tm *term) {
	t.Helper()
	tm.send(keyCtrlC)
	if code := tm.waitExit(10 * time.Second); code != 0 {
		t.Errorf("exit status = %d, want 0", code)
	}
}

// TestTruecolorBaseline pins what the other modes are measured against:
// the status bar is a colored bar, bold reaches the screen, the link
// is an OSC 8 hyperlink showing only its label, and a mention rings the
// bell (§4, §5).
func TestTruecolorBaseline(t *testing.T) {
	t.Parallel()
	_, tm, _ := joinedRoom(t, opts{cols: 120, rows: 30})

	_, bar := locate(t, tm, "#general · online")
	if _, ok := bar[0].Style.Bg.(color.RGBA); !ok {
		t.Errorf("status bar background = %#v, want a truecolor value", bar[0].Style.Bg)
	}
	_, bold := locate(t, tm, "boldword")
	if bold[0].Style.Attrs&uv.AttrBold == 0 {
		t.Error("<strong> did not render bold")
	}
	_, link := locate(t, tm, "portal link")
	for _, c := range link {
		if c.Link.URL != "https://www.newgrounds.com/portal" {
			t.Fatalf("link cell %q carries URL %q", c.Content, c.Link.URL)
		}
	}
	if strings.Contains(tm.screen(), "https://www.newgrounds.com/portal") {
		t.Error("a labelled link shows its URL as well as its label")
	}
	if n := tm.bells.Load(); n != 1 {
		t.Errorf("bells = %d, want 1 for the mention", n)
	}
	quit(t, tm)
}

// TestQuietDropsTheBell: -quiet keeps the highlight and drops the bell
// (§5).
func TestQuietDropsTheBell(t *testing.T) {
	t.Parallel()
	_, tm, _ := joinedRoom(t, opts{args: []string{"-quiet"}, cols: 120, rows: 30})
	time.Sleep(300 * time.Millisecond)
	if n := tm.bells.Load(); n != 0 {
		t.Errorf("bells = %d with -quiet, want 0", n)
	}
	if name := mentionName(t, tm); name[0].Style.Attrs&uv.AttrReverse == 0 {
		t.Error("mention lost its highlight under -quiet")
	}
	quit(t, tm)
}

// TestNoColor covers the §8 NO_COLOR row: no color anywhere, no escape
// debris, and the status bar and mention highlight survive as reverse
// video.
func TestNoColor(t *testing.T) {
	t.Parallel()
	_, tm, _ := joinedRoom(t, opts{cols: 120, rows: 30, env: []string{"NO_COLOR=1"}})

	if s := tm.screen(); visibleEscapes.MatchString(s) {
		t.Errorf("escape debris on screen:\n%s", s)
	}
	for y := range tm.height() {
		for _, c := range tm.cells(y) {
			if c.Style.Fg != nil || c.Style.Bg != nil {
				t.Fatalf("row %d cell %q is colored (fg %v, bg %v) under NO_COLOR",
					y, c.Content, c.Style.Fg, c.Style.Bg)
			}
		}
	}
	if _, bar := locate(t, tm, "#general · online"); bar[0].Style.Attrs&uv.AttrReverse == 0 {
		t.Error("status bar is not reverse video under NO_COLOR")
	}
	if name := mentionName(t, tm); name[0].Style.Attrs&uv.AttrReverse == 0 {
		t.Error("mention highlight is not reverse video under NO_COLOR")
	}
	quit(t, tm)
}

// TestDumbTerminal covers the §8 TERM=dumb row: plain text throughout,
// no bars or bold, no escape debris, and still usable.
func TestDumbTerminal(t *testing.T) {
	t.Parallel()
	_, tm, _ := joinedRoom(t, opts{cols: 120, rows: 30,
		env: []string{"TERM=dumb", "COLORTERM="}})

	if s := tm.screen(); visibleEscapes.MatchString(s) {
		t.Errorf("escape debris on screen:\n%s", s)
	}
	for y := range tm.height() {
		for _, c := range tm.cells(y) {
			if !c.Style.IsZero() {
				t.Fatalf("row %d cell %q is styled (%+v) under TERM=dumb",
					y, c.Content, c.Style)
			}
		}
	}
	quit(t, tm)
}

// TestANSI256 covers the §8 256-color row: with TERM=xterm-256color and
// no COLORTERM the theme is downsampled to palette colors, and the roles
// that carry color still carry one.
func TestANSI256(t *testing.T) {
	t.Parallel()
	_, tm, _ := joinedRoom(t, opts{cols: 120, rows: 30, env: []string{"COLORTERM="}})

	colored := 0
	for y := range tm.height() {
		for _, c := range tm.cells(y) {
			for _, col := range []color.Color{c.Style.Fg, c.Style.Bg} {
				if _, rgb := col.(color.RGBA); rgb {
					t.Fatalf("row %d cell %q has truecolor %v on a 256-color terminal",
						y, c.Content, col)
				}
				if col != nil {
					colored++
				}
			}
		}
	}
	if colored == 0 {
		t.Error("nothing is colored: the theme fell back to default white")
	}
	if _, bar := locate(t, tm, "#general · online"); bar[0].Style.Bg == nil {
		t.Error("status bar lost its background on a 256-color terminal")
	}
	quit(t, tm)
}

// TestANSI16 covers the 16-color row: with TERM=xterm and no COLORTERM
// every color is one of the terminal's 16 slots, and the roles that
// used to collapse into one red stay apart: the status bar is black on
// yellow, the mention bar a different shade, and a plain sender's name
// neither red nor the color of the bar it would otherwise vanish into.
func TestANSI16(t *testing.T) {
	t.Parallel()
	_, tm, _ := joinedRoom(t, opts{cols: 120, rows: 30,
		env: []string{"TERM=xterm", "COLORTERM="}})

	for y := range tm.height() {
		for _, cell := range tm.cells(y) {
			for _, col := range []color.Color{cell.Style.Fg, cell.Style.Bg} {
				if _, basic := col.(ansi.BasicColor); col != nil && !basic {
					t.Fatalf("row %d cell %q has %#v on a 16-color terminal",
						y, cell.Content, col)
				}
			}
		}
	}
	// Both bars are reverse video, so the shade a reader sees is the
	// cell's foreground and the text is its background.
	_, bar := locate(t, tm, "#general · online")
	if bar[0].Style.Fg != ansi.Yellow || bar[0].Style.Bg != ansi.Black {
		t.Errorf("status bar fg/bg = %v/%v, want yellow/black reversed",
			bar[0].Style.Fg, bar[0].Style.Bg)
	}
	mention := mentionName(t, tm)
	if mention[0].Style.Fg == bar[0].Style.Fg {
		t.Errorf("mention bar and status bar share %v", bar[0].Style.Fg)
	}
	// The first row: alice's later ones group under it and leave the
	// name column blank.
	y, _ := locate(t, tm, "boldword")
	name, ok := find(tm.cells(y), "alice")
	if !ok {
		t.Fatalf("no sender name on the plain row:\n%s", tm.row(y))
	}
	switch name[0].Style.Fg {
	case nil, ansi.Red, ansi.BrightRed, bar[0].Style.Fg:
		t.Errorf("sender name is %v, want a color of its own", name[0].Style.Fg)
	}
	quit(t, tm)
}

// TestResizeReflows covers the §4 resize and long-message rows: the
// transcript rewraps inside the window, the status bar stays one line
// at the top, and the input stays at the bottom.
func TestResizeReflows(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tm := w.start(t, opts{cols: 100, rows: 30})
	c := w.chat.waitConn(10 * time.Second)
	tm.waitFor("#general · online", 10*time.Second)
	words := strings.Repeat("lorem ipsum dolor ", 12) + "endmark"
	c.send(chatMessage(words))
	tm.waitFor("endmark", 10*time.Second)
	tm.send("draftline")
	tm.waitFor("draftline", 5*time.Second)

	for _, size := range [][2]int{{50, 20}, {140, 35}, {70, 15}} {
		tm.resize(size[0], size[1])
		// The old frame survives in the resized emulator until the
		// binary repaints, so wait for the input to reach the new
		// bottom: the input row, then the help row.
		tm.waitUntil("the input sits on the new bottom", 5*time.Second, func(s string) bool {
			return strings.Contains(tm.row(size[1]-2), "draftline")
		})
		screen := tm.screen()
		if !strings.HasPrefix(strings.TrimSpace(tm.row(0)), "#general") {
			t.Errorf("%dx%d: status bar is not the top row:\n%s", size[0], size[1], screen)
		}
		if n := strings.Count(screen, "#general"); n != 1 {
			t.Errorf("%dx%d: status bar drawn %d times:\n%s", size[0], size[1], n, screen)
		}
		if got := strings.Count(screen, "lorem"); got != 12 || !strings.Contains(screen, "endmark") {
			t.Errorf("%dx%d: %d of 12 words visible after reflow:\n%s",
				size[0], size[1], got, screen)
		}
	}
	quit(t, tm)
}

// TestBracketedPaste sends a paste the way a terminal does, wrapped in
// the bracketed-paste markers. It must land in the draft as one line,
// newline collapsed, and send only on enter: a paste once vanished
// because the UI forwarded keypresses alone.
func TestBracketedPaste(t *testing.T) {
	t.Parallel()
	_, tm, c := joinedRoom(t, opts{cols: 100, rows: 30})

	tm.send("\x1b[200~pasted 日本語\nsecondline\x1b[201~")
	tm.waitFor("pasted 日本語 secondline", 5*time.Second)
	tm.send(keyEnter)
	m := c.expect("message", 10*time.Second)
	if got, want := m["message"], "pasted 日本語 secondline"; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
	quit(t, tm)
}
