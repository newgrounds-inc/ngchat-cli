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
