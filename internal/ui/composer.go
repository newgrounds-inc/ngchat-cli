package ui

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
)

const (
	// composerRows is the most rows a draft grows to before it scrolls
	// inside them: enough to read a long message back before sending it,
	// few enough that the transcript keeps the screen.
	composerRows = 5
	// counterFrom is the draft length the character counter appears at,
	// so it only takes room when the limit is close enough to matter.
	counterFrom = maxMessageLength - 500
	// maxRecall bounds the sent messages ctrl+p walks back through.
	maxRecall = 100
	// maxUndo bounds the draft states ctrl+z can step back through.
	maxUndo = 200
)

// composer is the message draft: a textarea held to one logical line,
// so a long draft wraps over up to composerRows rows instead of
// scrolling sideways, and the line is still what goes out on enter.
// Nothing inserts a newline: enter never reaches it (Model sends), its
// newline binding is off, and Update folds a paste's line breaks to
// spaces as textinput did. With one line, its column is the rune index
// textinput called Position, which is what completion splices on.
type composer struct {
	textarea.Model
}

// newComposer builds the draft with ngchat's prompt and limit. Keys
// whose results never reach the widget (ctrl+v reads the clipboard into
// a message Model does not route) or that would make a selection
// nothing can copy are switched off, so the draft edits as the
// single-line input it replaced did.
func newComposer(placeholder string, st textarea.Styles) composer {
	ta := textarea.New()
	ta.Placeholder = placeholder
	ta.CharLimit = maxMessageLength
	ta.ShowLineNumbers = false
	ta.EndOfBufferCharacter = ' '
	ta.DynamicHeight = true
	ta.MinHeight = 1
	ta.MaxHeight = composerRows
	// The default 500-column cap would leave a wide terminal's draft
	// wrapping short of the edge.
	ta.MaxWidth = 0
	// Continuation rows indent under the text rather than repeat the
	// prompt, so a wrapped draft still reads as one message.
	ta.SetPromptFunc(2, func(p textarea.PromptInfo) string {
		if p.LineNumber == 0 {
			return "> "
		}
		return "  "
	})
	km := &ta.KeyMap
	for _, b := range []*key.Binding{
		&km.InsertNewline, &km.Paste,
		&km.SelectCharacterForward, &km.SelectCharacterBackward,
		&km.SelectWordForward, &km.SelectWordBackward,
		&km.SelectLineUp, &km.SelectLineDown,
		&km.SelectAll, &km.CopySelection,
	} {
		b.SetEnabled(false)
	}
	ta.SetStyles(st)
	ta.Focus()
	return composer{ta}
}

// composerStyles is bubbles' default for the theme's kind without the
// cursor line's band, with the prompt and cursor in body text: the
// default draws both in ANSI slot 7, which all but vanishes on a light
// background, as inputStyles notes for the login form.
func composerStyles(t theme.Theme) textarea.Styles {
	s := textarea.DefaultStyles(!t.Light)
	prompt := lipgloss.NewStyle().Foreground(t.BaseContent)
	for _, st := range []*textarea.StyleState{&s.Focused, &s.Blurred} {
		st.Prompt = prompt
		st.Text = lipgloss.NewStyle()
		st.CursorLine = lipgloss.NewStyle()
		st.EndOfBuffer = lipgloss.NewStyle()
	}
	s.Cursor.Color = t.BaseContent
	return s
}

// Update hands msg to the textarea, a paste with its line breaks and
// tabs folded to spaces first: the draft is one line.
func (c composer) Update(msg tea.Msg) (composer, tea.Cmd) {
	if p, ok := msg.(tea.PasteMsg); ok {
		p.Content = oneLine.Replace(p.Content)
		msg = p
	}
	var cmd tea.Cmd
	c.Model, cmd = c.Model.Update(msg)
	return c, cmd
}

var oneLine = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ")

// fit sizes the draft to a terminal w wide, growing to at most rows
// rows. The last column stays free for the cursor past a full row.
func (c *composer) fit(w, rows int) {
	c.MaxHeight = max(1, rows)
	c.SetWidth(max(10, w-1))
	c.showCursor()
}

// Position is the cursor's rune index in the draft.
func (c composer) Position() int { return c.Column() }

// SetCursor moves the cursor to rune index pos.
func (c *composer) SetCursor(pos int) {
	c.SetCursorColumn(pos)
	c.showCursor()
}

// SetValue replaces the draft, leaving the cursor at its end.
func (c *composer) SetValue(s string) {
	c.Model.SetValue(s)
	c.showCursor()
}

// showCursor scrolls a draft taller than its rows to the cursor. The
// textarea scrolls against the rows its last Update drew, so a value
// set, a cursor moved or a width changed outside Update would clamp to
// the old draft's length and leave the cursor below the rows drawn; an
// empty Update redraws first, then scrolls.
func (c *composer) showCursor() {
	c.Model, _ = c.Model.Update(nil)
}

// counter is the draft's length against the limit once it is within
// reach of it, else "".
func (c composer) counter() string {
	n := utf8.RuneCountInString(c.Value())
	if n < counterFrom {
		return ""
	}
	return fmt.Sprintf("%d/%d", n, c.CharLimit)
}

// recall is the sent messages ctrl+p and ctrl+n walk, newest last, as
// a shell's history does. It lasts the run: what was said is the
// transcript's to keep, not a file's.
type recall struct {
	sent []string
	// scratch is sent with the draft after it while a walk is on, nil
	// otherwise. The walk shows and edits this copy, so a recalled
	// message changed and walked past keeps the change until the next
	// send, the draft is still there at the end, and sent is never
	// rewritten.
	scratch []string
	at      int
}

// add records a message that went out, unless it repeats the last one,
// and ends any walk.
func (r *recall) add(text string) {
	if n := len(r.sent); n == 0 || r.sent[n-1] != text {
		r.sent = append(r.sent, text)
		if len(r.sent) > maxRecall {
			r.sent = slices.Delete(r.sent, 0, len(r.sent)-maxRecall)
		}
	}
	r.scratch = nil
}

// walk moves delta entries from the one on show (older is -1), keeping
// cur, the draft as it now reads, for a walk back to it. It returns the
// entry to show, or false at either end, where the draft stays as is.
func (r *recall) walk(cur string, delta int) (string, bool) {
	if r.scratch == nil {
		if len(r.sent) == 0 {
			return "", false
		}
		r.scratch = append(slices.Clone(r.sent), cur)
		r.at = len(r.sent)
	}
	to := r.at + delta
	if to < 0 || to >= len(r.scratch) {
		return "", false
	}
	r.scratch[r.at] = cur
	r.at = to
	return r.scratch[to], true
}

// draftState is the draft as ctrl+z restores it: the text and where the
// cursor stood, as a rune index like Position.
type draftState struct {
	text string
	col  int
}

// state is the draft's text and cursor as one undo step records them.
func (c composer) state() draftState { return draftState{c.Value(), c.Position()} }

// editKind names the one-rune edits that merge into a single undo step,
// so a typed word or a run of backspaces undoes at once rather than a
// letter at a time. Everything else (a paste, ctrl+w or ctrl+u, a
// completion, a recalled message) is a step of its own.
type editKind int

const (
	editOther editKind = iota
	editInsert
	editBackspace
	editDelete
)

// draftHistory is the undo and redo stacks for the draft's text, the
// editor habit ctrl+z and ctrl+y keep. It is separate from recall, which
// walks messages already sent: this one walks states of the message
// being written, and a send ends it, since undoing into a sent message
// would mean typing it twice.
//
// Model feeds it the draft after every key or paste (track), so a
// change is recorded whichever path made it, and undo and redo write
// the state they restore as the last one seen, which keeps them from
// being recorded as edits.
type draftHistory struct {
	undo, redo []draftState
	// last is the draft as track last saw it: what an edit's change is
	// measured from, and what an undo step pushes back onto redo.
	last draftState
	// kind is how the last edit changed the draft, while the run it
	// began can still grow; editOther once the cursor moved, an undo
	// ran or a different edit came.
	kind editKind
}

// track records the draft as it now stands. A change to the text pushes
// the state before it onto the undo stack, unless it continues a run of
// one-rune typing or deleting, and drops redo, as any editor does. A
// move of the cursor alone ends the run, so typing after moving away
// and back is its own step.
func (h *draftHistory) track(cur draftState) {
	if cur.text == h.last.text {
		if cur.col != h.last.col {
			h.kind = editOther
		}
		h.last = cur
		return
	}
	kind, spaced := classifyEdit(h.last, cur)
	merge := kind != editOther && kind == h.kind && !spaced
	if !merge {
		h.undo = append(h.undo, h.last)
		if len(h.undo) > maxUndo {
			h.undo = slices.Delete(h.undo, 0, len(h.undo)-maxUndo)
		}
	}
	h.redo = nil
	h.kind = kind
	h.last = cur
}

// Undo returns the state before the latest step, keeping cur for redo,
// or false when there is nothing to undo.
func (h *draftHistory) Undo(cur draftState) (draftState, bool) {
	n := len(h.undo)
	if n == 0 {
		return draftState{}, false
	}
	s := h.undo[n-1]
	h.undo = h.undo[:n-1]
	h.redo = append(h.redo, cur)
	h.last, h.kind = s, editOther
	return s, true
}

// Redo undoes an undo, or returns false when there is none to redo.
func (h *draftHistory) Redo(cur draftState) (draftState, bool) {
	n := len(h.redo)
	if n == 0 {
		return draftState{}, false
	}
	s := h.redo[n-1]
	h.redo = h.redo[:n-1]
	h.undo = append(h.undo, cur)
	h.last, h.kind = s, editOther
	return s, true
}

// reset forgets every step and takes an empty draft as the start, for
// a send, which clears the draft.
func (h *draftHistory) reset() { *h = draftHistory{} }

// classifyEdit says whether from to to is one rune typed at the cursor,
// one deleted behind it (backspace) or ahead of it (delete), and for an
// insert whether the rune was a space, which starts a new step so undo
// takes back a word at a time.
func classifyEdit(from, to draftState) (kind editKind, spaced bool) {
	a, b := []rune(from.text), []rune(to.text)
	switch {
	case len(b) == len(a)+1 && to.col == from.col+1 &&
		from.col <= len(a) && b[from.col] == ' ' &&
		slices.Equal(a[:from.col], b[:from.col]) &&
		slices.Equal(a[from.col:], b[from.col+1:]):
		return editInsert, true
	case len(b) == len(a)+1 && to.col == from.col+1 &&
		from.col <= len(a) &&
		slices.Equal(a[:from.col], b[:from.col]) &&
		slices.Equal(a[from.col:], b[from.col+1:]):
		return editInsert, false
	case len(b) == len(a)-1 && to.col == from.col-1 && from.col >= 1 &&
		slices.Equal(a[:to.col], b[:to.col]) &&
		slices.Equal(a[from.col:], b[to.col:]):
		return editBackspace, false
	case len(b) == len(a)-1 && to.col == from.col && from.col < len(a) &&
		slices.Equal(a[:from.col], b[:from.col]) &&
		slices.Equal(a[from.col+1:], b[from.col:]):
		return editDelete, false
	}
	return editOther, false
}
