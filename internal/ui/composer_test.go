package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func ctrl(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

func paste(m Model, s string) Model {
	next, _ := m.Update(tea.PasteMsg{Content: s})
	return next.(Model)
}

// screenLines is the drawn screen split into rows.
func screenLines(m Model) []string {
	return strings.Split(m.View().Content, "\n")
}

// TestComposerWraps: a long draft grows the composer row by row up to
// its cap, the transcript gives up exactly those rows so the screen
// stays the terminal's height, and sending gives them back.
func TestComposerWraps(t *testing.T) {
	tests := []struct {
		name     string
		w, h     int
		draft    int // characters pasted
		wantRows int
	}{
		{"short stays one row", 40, 20, 10, 1},
		{"wraps to fit", 40, 20, 100, 3},
		{"caps at composerRows", 40, 20, 2000, composerRows},
		{"small terminal keeps 3 transcript rows", 40, 8, 2000, 3},
		{"tiny terminal keeps one row", 40, 4, 2000, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := &fakeConn{}
			m := sized(newModel(), tt.w, tt.h)
			m.conn = conn
			m = paste(m, strings.Repeat("abcd ", tt.draft/5))
			if got := m.input.Height(); got != tt.wantRows {
				t.Errorf("composer rows = %d, want %d", got, tt.wantRows)
			}
			if got := len(screenLines(m)); got != tt.h {
				t.Errorf("screen is %d lines, want %d", got, tt.h)
			}
			if got, want := m.tr.Height(), max(1, tt.h-2-tt.wantRows); got != want {
				t.Errorf("transcript rows = %d, want %d", got, want)
			}
			m = keyEnterC(m)
			if len(conn.sent) != 1 {
				t.Fatalf("sent %d messages, want 1", len(conn.sent))
			}
			if m.input.Height() != 1 || m.tr.Height() != max(1, tt.h-3) {
				t.Errorf("after send: composer %d rows, transcript %d; want 1 and %d",
					m.input.Height(), m.tr.Height(), max(1, tt.h-3))
			}
		})
	}
}

// TestComposerOneLine: a paste's line breaks and tabs become spaces, so
// a multi-line paste is one message and never sends on its own.
func TestComposerOneLine(t *testing.T) {
	conn := &fakeConn{}
	m := sized(newModel(), 80, 24)
	m.conn = conn
	m = paste(m, "a\nb\r\nc\rd\te")
	if got := m.input.Value(); got != "a b c d e" {
		t.Errorf("draft = %q, want %q", got, "a b c d e")
	}
	if len(conn.sent) != 0 {
		t.Errorf("a paste sent %q", conn.sent)
	}
}

// TestComposerCounter: the counter shows on the help row only within
// 500 of the limit, and keeps the row one line wide.
func TestComposerCounter(t *testing.T) {
	tests := []struct {
		n    int
		want string
	}{
		{counterFrom - 1, ""},
		{counterFrom, fmt.Sprintf("%d/%d", counterFrom, maxMessageLength)},
		{maxMessageLength, fmt.Sprintf("%d/%d", maxMessageLength, maxMessageLength)},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.n), func(t *testing.T) {
			m := sized(newModel(), 60, 20)
			m = paste(m, strings.Repeat("x", tt.n))
			lines := screenLines(m)
			help := ansi.ReplaceAllString(lines[len(lines)-1], "")
			if tt.want == "" {
				if strings.Contains(help, "/5000") {
					t.Errorf("counter shown early: %q", help)
				}
				return
			}
			if !strings.HasSuffix(strings.TrimRight(help, " "), tt.want) {
				t.Errorf("help row = %q, want it to end in %q", help, tt.want)
			}
			if w := len([]rune(help)); w > 60 {
				t.Errorf("help row is %d cells, wider than 60", w)
			}
		})
	}
}

// TestRecall walks sent messages with ctrl+p and ctrl+n: newest first,
// stopping at both ends, the draft given back at the end, and an edit
// to a recalled message kept while walking but never written into what
// was sent.
func TestRecall(t *testing.T) {
	conn := &fakeConn{}
	m := sized(newModel(), 80, 24)
	m.conn = conn
	for _, s := range []string{"one", "two", "two"} {
		m = keyEnterC(typeText(m, s))
	}
	m = typeText(m, "draft")
	steps := []struct {
		key  tea.KeyPressMsg
		text string // typed after the key
		want string
	}{
		{ctrl('p'), "", "two"}, // the repeat was recorded once
		{ctrl('p'), "", "one"},
		{ctrl('p'), "", "one"}, // oldest end: stays
		{ctrl('n'), "!", "two!"},
		{ctrl('n'), "", "draft"},
		{ctrl('n'), "", "draft"}, // newest end: stays
		{ctrl('p'), "", "two!"},
		{ctrl('p'), "", "one"},
	}
	for i, s := range steps {
		m = typeText(press(m, s.key), s.text)
		if got := m.input.Value(); got != s.want {
			t.Fatalf("step %d: draft = %q, want %q", i, got, s.want)
		}
	}
	m = keyEnterC(m)
	// A resent message is the newest again, as in a shell; the edit to
	// "two" never left the walk.
	if got := m.sent.sent; strings.Join(got, ",") != "one,two,one" {
		t.Errorf("history = %q, want one,two,one", got)
	}
	if m = press(m, ctrl('p')); m.input.Value() != "one" {
		t.Errorf("after a send the walk restarts from the newest; got %q",
			m.input.Value())
	}
}

func plainKey(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

// TestUndoRestoresClearedDraft is the case ctrl+z exists for: a long
// draft deleted in one go comes back whole, and ctrl+y clears it again.
func TestUndoRestoresClearedDraft(t *testing.T) {
	long := strings.Repeat("word ", 40) + "end"
	m := sized(newModel(), 80, 24)
	m = paste(m, long)
	m = press(m, ctrl('u'))
	if m.input.Value() != "" {
		t.Fatalf("ctrl+u left %q", m.input.Value())
	}
	m = press(m, ctrl('z'))
	if m.input.Value() != long {
		t.Fatalf("undo = %q, want the whole draft back", m.input.Value())
	}
	m = press(m, ctrl('y'))
	if m.input.Value() != "" {
		t.Fatalf("redo = %q, want it cleared again", m.input.Value())
	}
	m = press(m, ctrl('z'))
	if m.input.Value() != long {
		t.Fatalf("second undo = %q, want the draft back", m.input.Value())
	}
}

// TestUndoSteps: typing undoes a word at a time, a run of backspaces is
// one step, both ends stop quietly, and a new edit drops redo.
func TestUndoSteps(t *testing.T) {
	m := typeText(sized(newModel(), 80, 24), "hello world")
	for i, s := range []struct {
		key  tea.KeyPressMsg
		want string
	}{
		{ctrl('z'), "hello"},
		{ctrl('z'), ""},
		{ctrl('z'), ""}, // oldest end: stays
		{ctrl('y'), "hello"},
		{ctrl('y'), "hello world"},
		{ctrl('y'), "hello world"}, // newest end: stays
	} {
		if m = press(m, s.key); m.input.Value() != s.want {
			t.Fatalf("step %d: draft = %q, want %q", i, m.input.Value(), s.want)
		}
	}

	t.Run("backspaces", func(t *testing.T) {
		m := typeText(sized(newModel(), 80, 24), "abc")
		for range 3 {
			m = press(m, plainKey(tea.KeyBackspace))
		}
		if m.input.Value() != "" {
			t.Fatalf("backspaces left %q", m.input.Value())
		}
		if m = press(m, ctrl('z')); m.input.Value() != "abc" {
			t.Errorf("undo = %q, want the three backspaces undone at once", m.input.Value())
		}
		if m = press(m, ctrl('z')); m.input.Value() != "" {
			t.Errorf("second undo = %q, want the typing undone", m.input.Value())
		}
	})

	t.Run("new edit drops redo", func(t *testing.T) {
		m := typeText(sized(newModel(), 80, 24), "ab")
		m = press(m, ctrl('z'))
		m = typeText(m, "x")
		if m = press(m, ctrl('y')); m.input.Value() != "x" {
			t.Errorf("redo after a new edit = %q, want x", m.input.Value())
		}
	})
}

// TestUndoRestoresCursor: the cursor goes back with the text, so an
// edit in the middle of a draft undoes in the middle.
func TestUndoRestoresCursor(t *testing.T) {
	m := typeText(sized(newModel(), 80, 24), "abcd")
	m = press(press(m, plainKey(tea.KeyLeft)), plainKey(tea.KeyLeft))
	m = typeText(m, "X")
	if m.input.Value() != "abXcd" {
		t.Fatalf("draft = %q, want abXcd", m.input.Value())
	}
	m = press(m, ctrl('z'))
	if m.input.Value() != "abcd" || m.input.Position() != 2 {
		t.Errorf("undo = %q at %d, want abcd at 2", m.input.Value(), m.input.Position())
	}
	m = press(m, ctrl('y'))
	if m.input.Value() != "abXcd" || m.input.Position() != 3 {
		t.Errorf("redo = %q at %d, want abXcd at 3", m.input.Value(), m.input.Position())
	}
}

// TestUndoAcrossRecallAndSend: a recalled message replaces the draft as
// a step ctrl+z takes back, and a send ends the history, so undo never
// resurrects a message that has gone out.
func TestUndoAcrossRecallAndSend(t *testing.T) {
	conn := &fakeConn{}
	m := sized(newModel(), 80, 24)
	m.conn = conn
	m = keyEnterC(typeText(m, "sent"))
	if m = press(m, ctrl('z')); m.input.Value() != "" {
		t.Fatalf("undo after a send = %q, want the draft left empty", m.input.Value())
	}
	m = typeText(m, "draft")
	m = press(m, ctrl('p'))
	if m.input.Value() != "sent" {
		t.Fatalf("recall = %q, want sent", m.input.Value())
	}
	if m = press(m, ctrl('z')); m.input.Value() != "draft" {
		t.Errorf("undo after recall = %q, want the draft back", m.input.Value())
	}
}

func TestUndoRedoCompletionPreview(t *testing.T) {
	for _, tc := range []struct {
		name string
		next rune
		want string
	}{
		{"undo", 0, "@alice "},
		{"redo", 'y', "@alicia "},
		{"cycle after undo", '\t', "@alicia "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, conn := completionModel()
			m = typeText(sized(m, 80, 8), "@al")
			m = press(keyTab(keyTab(m)), ctrl('z'))
			switch tc.next {
			case 'y':
				m = press(m, ctrl('y'))
			case '\t':
				m = keyTab(m)
			}
			m = keyEnterC(m)
			if got := m.input.Value(); got != tc.want || len(conn.sent) != 0 {
				t.Fatalf("draft = %q, sent = %v, want draft %q", got, conn.sent, tc.want)
			}
		})
	}
}

func TestSingleRunePasteIsOneUndoStep(t *testing.T) {
	m := typeText(sized(newModel(), 80, 24), "hello")
	m = typeText(paste(m, "!"), "x")
	for _, want := range []string{"hello!", "hello", ""} {
		m = press(m, ctrl('z'))
		if got := m.input.Value(); got != want {
			t.Fatalf("undo = %q, want %q", got, want)
		}
	}
}

func TestUndoRedoRestoresRecallPosition(t *testing.T) {
	for _, draft := range []string{"draft", "two"} {
		t.Run(draft, func(t *testing.T) {
			m := sized(newModel(), 80, 24)
			m.sent.add("one")
			m.sent.add("two")
			m = typeText(m, draft)
			for _, step := range []struct {
				key  rune
				want string
			}{
				{'p', "two"}, {'z', draft}, {'p', "two"},
				{'z', draft}, {'y', "two"}, {'p', "one"},
				{'n', "two"}, {'n', draft},
			} {
				m = press(m, ctrl(step.key))
				if got := m.input.Value(); got != step.want {
					t.Fatalf("ctrl+%c = %q, want %q", step.key, got, step.want)
				}
			}
		})
	}
}

// TestUndoCap keeps the newest maxUndo steps.
func TestUndoCap(t *testing.T) {
	var h draftHistory
	for i := range maxUndo + 5 {
		h.track(draftState{text: strings.Repeat("ab", i+1), col: 2 * (i + 1)}, tea.PasteMsg{})
	}
	if len(h.undo) != maxUndo {
		t.Errorf("kept %d steps, want %d", len(h.undo), maxUndo)
	}
}

// TestRecallEmpty: with nothing sent, the keys leave the draft alone.
func TestRecallEmpty(t *testing.T) {
	m := typeText(sized(newModel(), 80, 24), "hi")
	for _, k := range []rune{'p', 'n'} {
		if m = press(m, ctrl(k)); m.input.Value() != "hi" {
			t.Errorf("ctrl+%c: draft = %q, want hi", k, m.input.Value())
		}
	}
}

// TestRecallCap keeps the newest maxRecall messages.
func TestRecallCap(t *testing.T) {
	var r recall
	for i := range maxRecall + 5 {
		r.add(fmt.Sprint(i))
	}
	if len(r.sent) != maxRecall || r.sent[0] != "5" ||
		r.sent[maxRecall-1] != fmt.Sprint(maxRecall+4) {
		t.Errorf("kept %d from %q to %q", len(r.sent), r.sent[0], r.sent[len(r.sent)-1])
	}
}

// cursorShown reports whether the composer draws the cursor's row.
func cursorShown(m Model) bool {
	row := m.input.LineInfo().RowOffset
	top := m.input.ScrollYOffset()
	return row >= top && row < top+m.input.Height()
}

// TestComposerKeepsCursorShown: a draft taller than its rows is set
// outside the textarea's Update by recall and re-wrapped by a resize;
// both must still scroll the cursor into the drawn rows.
func TestComposerKeepsCursorShown(t *testing.T) {
	long := strings.Repeat("word ", 80) + "end"
	t.Run("recall", func(t *testing.T) {
		conn := &fakeConn{}
		m := sized(newModel(), 40, 20)
		m.conn = conn
		m = keyEnterC(paste(m, long))
		m = keyEnterC(typeText(m, "ok"))
		m = press(press(m, ctrl('p')), ctrl('p'))
		if m.input.Value() != long {
			t.Fatalf("recalled %q, want the long message", m.input.Value())
		}
		if !cursorShown(m) {
			t.Errorf("cursor on row %d, composer shows %d rows from %d",
				m.input.LineInfo().RowOffset, m.input.Height(), m.input.ScrollYOffset())
		}
	})
	t.Run("resize", func(t *testing.T) {
		m := paste(sized(newModel(), 100, 20), strings.Repeat("word ", 60))
		m = sized(m, 30, 20)
		if !cursorShown(m) {
			t.Errorf("cursor on row %d, composer shows %d rows from %d",
				m.input.LineInfo().RowOffset, m.input.Height(), m.input.ScrollYOffset())
		}
	})
}
