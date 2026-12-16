// Package transcript is the chat log: rows appended in order, drawn on
// demand, and a reader position that survives every redraw.
//
// The transcript owns its viewport (ADR 0007). A reveal, a timestamp
// toggle or a resize changes how many screen lines each row takes, so
// the reader's place is held as an anchor, a row rather than a line
// offset, read before any mutation and restored after. Keeping the
// viewport inside is what makes that ordering an invariant of this
// package instead of something every caller has to remember.
//
// Rows arrive already classified and stamped: the transcript styles
// what it is told and never reads the clock or the network. Username
// and HTML are treated as hostile and sanitized on draw; Text is
// trusted as the caller rendered it.
package transcript

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/newgrounds-inc/ngchat-cli/internal/emote"
	"github.com/newgrounds-inc/ngchat-cli/internal/render"
	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
)

// MaxRows caps the transcript. An evening of chat must not grow without
// bound; the oldest rows are dropped first, the same loss a reconnect
// gap is.
const MaxRows = 2000

// Kind says what a row is, which decides how it is drawn.
type Kind int

const (
	// Chat is an ordinary line: a styled speaker, then the body.
	Chat Kind = iota
	// Me is a /me action. The server's HTML already leads with the
	// actor's name, as the web client relies on; only the "* " is ours.
	Me
	// Slap is drawn like Me.
	Slap
	// Server is a server-authored message: HTML drawn as an event.
	Server
	// DM is a direct message, marked "[DM]" before the speaker.
	DM
	// Event is something that happened (a join, a notice): plain Text
	// drawn faint.
	Event
	// MOTD is the server's message of the day: HTML drawn at full
	// strength in a titled box with a blank line either side, so the
	// first thing read on join does not sink into the history above it.
	MOTD
	// Error is something that failed: plain Text in the error color.
	Error
	// Roster is the /who listing: plain Text drawn as given, since it
	// carries its own dimming for away users.
	Roster
	// Gap marks a reconnect whose backfill did not overlap what was
	// already shown; older messages are gone. Drawn as a divider.
	Gap
	// Reconnected marks a reconnect that lost nothing, so a reader can
	// still tell a blip happened. Drawn as a faint divider with the
	// time, from At.
	Reconnected
	// Joined is Username arriving in the channel, drawn as an event.
	Joined
	// Left is Username leaving. Appended within ChurnWindow of a Joined
	// from the same user, it is not added: the Joined row becomes
	// JoinedLeft instead.
	Left
	// JoinedLeft is a join and a leave from one user close together,
	// collapsed into one faint centered row so a flaky connection does
	// not fill the screen with pairs. Callers never append it.
	JoinedLeft
	// Unread marks where the reader stopped reading: drawn as a divider
	// naming At, the time they looked away. The transcript holds at most
	// one; appending another removes the old one, so the mark moves
	// rather than piling up.
	Unread
	// Card is a local reference card, such as the key list: plain Text,
	// one "term\tdefinition" entry per line, drawn in the MOTD's box
	// under Title so it reads as something to look up rather than
	// something said. The transcript aligns the definitions itself, so
	// one that wraps hangs under its own column, never under the terms.
	Card
)

// ChurnWindow is how close a Left must follow its user's Joined for
// the two to collapse into one JoinedLeft row. A tab opened by mistake
// or a client that fails right after joining comes and goes inside a
// few seconds; a real visit lasts longer.
const ChurnWindow = 10 * time.Second

const (
	// gutterBelow is the viewport width under which rows fall back to
	// the inline "<name> body" layout: a name column and a hanging
	// indent leave too little room for the body on a narrow screen.
	gutterBelow = 60
	// maxGutter caps the name column, so one long name does not push
	// every body to the right. Longer names are cut with an ellipsis.
	maxGutter = 16
	// sep is drawn between the name column and the body on every line
	// of a row, which is what makes wrapped lines read as one row.
	sep = " │ "
)

// Row is one entry in the transcript. HTML is for Chat, Me, Slap,
// Server, DM and MOTD and is converted on every draw so a reveal can show
// what a hidden spoiler held; Text is for Event, Error, Roster and Card
// and must already be rendered and sanitized. Title is Card's box
// title. Username is the speaker, or for Joined and Left who came or
// went. At is always the caller's: the transcript never substitutes
// the current time.
type Row struct {
	// MessageID links a public chat row or away notice to its source.
	MessageID int64
	// Public marks rows rebuilt from the channel buffer on epoch changes.
	Public bool
	// UnreadSince identifies the away spell that counted this row.
	UnreadSince   time.Time
	imageSequence uint64
	Kind          Kind
	Username      string
	Mod           bool
	Self          bool
	Mention       bool
	Spoiler       bool
	HTML          string
	Text          string
	Title         string
	At            time.Time
}

// Options are the reader's display toggles.
type Options struct {
	// Images is set after the terminal confirms placeholder support.
	Images                *emote.Session
	CellWidth, CellHeight int
	RevealSpoilers        bool
	ShowTimes             bool
	ShowIDs               bool
}

// styles is every role the transcript draws with, built once from the
// theme so a row names a role and never a color.
type styles struct {
	user, modUser, self, mention, dm, event, spoiler, err, time lipgloss.Style
	// mentionBar and dmBar color the accent bar down the left edge of a
	// mention and of every DM, the reader's own echoes included.
	mentionBar, dmBar lipgloss.Style
	// unread is the Unread divider: the accent role, since it is the
	// line a returning reader looks for, where a reconnect's is faint.
	unread lipgloss.Style
	// frame and title draw the MOTD box in the secondary role, the
	// site's MOTD color.
	frame, title lipgloss.Style
	// body converts message HTML with the theme's link, code and emote
	// colors.
	body render.Palette
}

func newStyles(t theme.Theme) styles {
	faint := lipgloss.NewStyle().Faint(true)
	return styles{
		mentionBar: lipgloss.NewStyle().Foreground(t.Warning),
		dmBar:      lipgloss.NewStyle().Foreground(t.Accent),
		unread:     lipgloss.NewStyle().Foreground(t.Accent),
		frame:      lipgloss.NewStyle().Foreground(t.Secondary),
		title:      lipgloss.NewStyle().Bold(true).Foreground(t.Secondary),
		body:       render.FromTheme(t),
		user:       lipgloss.NewStyle().Bold(true).Foreground(t.Username),
		modUser:    lipgloss.NewStyle().Bold(true).Foreground(t.Secondary),
		// Self is the one cool color in a warm transcript, so your own
		// lines are found at a glance.
		self: lipgloss.NewStyle().Bold(true).Foreground(t.Info),
		// Reverse on top of the colors: under NO_COLOR the renderer
		// drops the colors but keeps the attribute, so the highlight
		// still reads as a bar. Reverse swaps foreground and
		// background, so the pair is declared swapped.
		mention: lipgloss.NewStyle().Bold(true).Reverse(true).
			Foreground(t.Warning).Background(t.WarningContent),
		dm:      lipgloss.NewStyle().Bold(true).Foreground(t.Accent),
		event:   faint.Italic(true),
		spoiler: faint,
		err:     lipgloss.NewStyle().Foreground(t.Error),
		time:    faint,
	}
}

// anchor is where the reader is, in rows rather than viewport lines.
type anchor struct {
	// bottom means the reader is following the newest row; item and
	// within are then unused.
	bottom bool
	// item is the row under the top of the screen and within how many
	// lines into it the screen starts.
	item, within int
}

// Transcript is the chat log and the viewport it is read through. The
// zero value is not usable; call New. It is a value type like the
// viewport it holds, so a Bubble Tea model can carry it by value.
type Transcript struct {
	sequence uint64
	st       styles
	opts     Options
	rows     []Row
	// lines is every row's wrapped screen lines in order and starts the
	// index each row begins on, both valid only once sized; a row
	// appended before that is drawn on the first Resize.
	lines  []string
	starts []int
	// gutter is the name column's width in the wide layout: the widest
	// speaker label held, capped at maxGutter. It only grows on Append
	// (growing rebuilds every row); a rebuild recomputes it, so rows
	// trimmed off the cap stop counting at the next toggle or resize.
	gutter int
	vp     viewport.Model
	sized  bool
	// today is the caller's date for the first held row to differ from;
	// zero gives that row no day divider.
	today time.Time
}

// New builds an empty transcript drawing with the theme's roles.
func New(t theme.Theme) Transcript {
	return Transcript{st: newStyles(t)}
}

// Append adds a row at the bottom. A reader following the newest row
// keeps following; one scrolled up stays on the row they were reading,
// even when the cap drops rows above it. Appending an Unread row
// removes the one already held, if any.
func (t *Transcript) Append(r Row) {
	a := t.locate()
	moved := false
	if r.Kind == Unread {
		if i := slices.IndexFunc(t.rows, func(r Row) bool {
			return r.Kind == Unread
		}); i >= 0 {
			t.rows = slices.Delete(t.rows, i, i+1)
			if !a.bottom && a.item > i {
				a.item--
			}
			moved = true
		}
	}
	if r.Kind == Left {
		if i := t.churned(r); i >= 0 {
			t.rows[i].Kind = JoinedLeft
			if t.sized {
				t.redraw(i)
				t.show(a)
			}
			return
		}
	}
	t.sequence++
	r.imageSequence = t.sequence
	t.rows = append(t.rows, r)
	dropped := len(t.rows) - MaxRows
	if dropped > 0 {
		t.rows = t.rows[dropped:]
		// The anchored row moved up the slice with everything else; one
		// that fell off the cap leaves the reader on the new oldest row.
		a.item = max(0, a.item-dropped)
	}
	if !t.sized {
		return
	}
	// Removing the old Unread row shifted every line after it, so the
	// line table is rebuilt; that happens once per time the reader looks
	// away, not per message.
	if w := min(labelWidth(r), maxGutter); w > t.gutter || moved {
		t.rebuild(a)
		return
	}
	if dropped > 0 {
		cut := t.starts[dropped]
		t.lines = t.lines[cut:]
		t.starts = t.starts[dropped:]
		for i := range t.starts {
			t.starts[i] -= cut
		}
		// The new oldest row may have been grouped under a speaker who
		// just fell off; it has to name them now. The first dated row,
		// which may sit behind an undated marker, now compares with
		// today rather than a row that fell off, so it may gain its
		// day divider. The row being appended is not drawn yet, so the
		// walk stops short of it.
		for i := range t.starts {
			t.redraw(i)
			if dated(t.rows[i]) {
				break
			}
		}
	}
	t.starts = append(t.starts, len(t.lines))
	t.lines = append(t.lines, t.wrap(len(t.rows)-1)...)
	t.show(a)
}

// churned finds the Joined row a Left collapses into: the same user's,
// no more than ChurnWindow before it. It looks back only as far as the
// window reaches, so the search is bounded by how busy the channel
// is, not by the cap. A row from the user in between ends the search:
// collapsing then would show them leaving before they spoke. The
// Unread divider is skipped, since its At is when the reader looked
// away, not when it arrived. -1 when there is none.
func (t Transcript) churned(r Row) int {
	for i := len(t.rows) - 1; i >= 0; i-- {
		prev := t.rows[i]
		switch {
		case prev.Kind == Unread:
			continue
		case r.At.Sub(prev.At) > ChurnWindow:
			return -1
		case prev.Username != r.Username:
			continue
		case prev.Kind == Joined:
			return i
		default:
			return -1
		}
	}
	return -1
}

// redraw re-wraps row i in place, shifting the rows after it if its
// height changed.
func (t *Transcript) redraw(i int) {
	end := len(t.lines)
	if i+1 < len(t.starts) {
		end = t.starts[i+1]
	}
	fresh := t.wrap(i)
	t.lines = slices.Replace(t.lines, t.starts[i], end, fresh...)
	if d := len(fresh) - (end - t.starts[i]); d != 0 {
		for j := i + 1; j < len(t.starts); j++ {
			t.starts[j] += d
		}
	}
}

// Resize fits the transcript to w columns and h rows. A new width
// re-wraps every row around the reader's anchor; a height-only change
// keeps the content and only reclamps, so a reader at the bottom stays
// there and one left past the bottom by a shrink snaps back.
func (t *Transcript) Resize(w, h int) {
	switch {
	case !t.sized:
		t.vp = viewport.New(viewport.WithWidth(w), viewport.WithHeight(h))
		t.sized = true
		t.rebuild(anchor{bottom: true})
	case w != t.vp.Width():
		a := t.locate()
		t.vp.SetWidth(w)
		t.vp.SetHeight(h)
		t.rebuild(a)
	default:
		// SetHeight alone leaves the offset unclamped (bubbles v2.2.1).
		atBottom := t.vp.AtBottom()
		t.vp.SetHeight(h)
		if atBottom || t.vp.PastBottom() {
			t.vp.GotoBottom()
		}
	}
}

// SetOptions changes the display toggles and redraws every row around
// the reader's anchor.
func (t *Transcript) SetOptions(o Options) {
	if o == t.opts {
		return
	}
	a := t.locate()
	t.opts = o
	// Before the first Resize there is nothing drawn; that Resize draws
	// every row with the new options.
	if t.sized {
		t.rebuild(a)
	}
}

// SetTheme redraws every row in t's roles around the reader's anchor.
// It exists for the one swap a run makes: the UI starts in the dark
// theme and learns the terminal is light only once the terminal answers
// its background query, by which time rows may already be held. Rows
// drawn from HTML take the new colors; Text the caller already rendered
// (Event, Error, Roster) keeps the colors it was rendered with.
func (t *Transcript) SetTheme(th theme.Theme) {
	t.st = newStyles(th)
	if t.sized {
		t.rebuild(t.locate())
	}
}

// SetToday gives the transcript the date the reader is on, which the
// first held row is compared with: one from an earlier day is led by
// its day divider, so a backfill that is all yesterday's says so. The
// transcript never reads the clock itself. The UI sets it once at
// launch; a session that runs past midnight is still marked by the
// divider above the first row of the new day.
func (t *Transcript) SetToday(now time.Time) {
	t.today = now
	if t.sized {
		t.rebuild(t.locate())
	}
}

// Options reports the current display toggles.
func (t Transcript) Options() Options { return t.opts }

// PageUp scrolls back one screen; the reader stops following.
func (t *Transcript) PageUp() { t.vp.PageUp() }

// PageDown scrolls forward one screen.
func (t *Transcript) PageDown() { t.vp.PageDown() }

// LineUp scrolls back n lines; the reader stops following.
func (t *Transcript) LineUp(n int) { t.vp.ScrollUp(n) }

// LineDown scrolls forward n lines, clamped at the bottom.
func (t *Transcript) LineDown(n int) { t.vp.ScrollDown(n) }

// YOffset is the index of the top visible screen line. The UI tests
// read it to check line scrolling.
func (t Transcript) YOffset() int { return t.vp.YOffset() }

// Oldest jumps to the oldest row held, the top of the backfill buffer.
// It loads nothing older: the transcript only has what arrived.
func (t *Transcript) Oldest() { t.vp.GotoTop() }

// Follow jumps to the newest row and keeps the reader there.
func (t *Transcript) Follow() { t.vp.GotoBottom() }

// Following reports whether the reader is at the bottom. Before the
// first Resize there is nothing to be scrolled up in, so it is true.
func (t Transcript) Following() bool { return t.vp.AtBottom() }

// Height is the viewport's row count as of the last Resize.
func (t Transcript) Height() int { return t.vp.Height() }

// Rows is what the transcript holds, oldest first. The slice is the
// transcript's own; callers read it and do not keep it.
func (t Transcript) Rows() []Row { return t.rows }

// View draws the visible screen lines, or nothing before the first
// Resize.
func (t Transcript) View() string {
	if !t.sized {
		return ""
	}
	return t.vp.View()
}

// locate reads the anchor off the viewport as it stands. Every mutation
// calls it first and hands the result to show.
func (t Transcript) locate() anchor {
	if !t.sized || t.vp.AtBottom() || len(t.starts) == 0 {
		return anchor{bottom: true}
	}
	y := t.vp.YOffset()
	i := sort.Search(len(t.starts), func(i int) bool {
		return t.starts[i] > y
	}) - 1
	if i < 0 {
		return anchor{bottom: true}
	}
	return anchor{item: i, within: y - t.starts[i]}
}

// RemoveMessages drops public messages and linked notices in one redraw.
// A reset invalidates all cached public messages, even those without IDs.
// The returned rows let the caller adjust its unread counts.
func (t *Transcript) RemoveMessages(ids []int64, reset bool) []Row {
	a := t.locate()
	top := a.item
	var removed []Row
	i := -1
	t.rows = slices.DeleteFunc(t.rows, func(r Row) bool {
		i++
		discard := reset && (r.Public || r.Kind == Chat || r.MessageID > 0)
		deleted := r.MessageID > 0 && slices.Contains(ids, r.MessageID)
		if !discard && !deleted {
			return false
		}
		removed = append(removed, r)
		if i < top {
			a.item--
		} else if i == top {
			a.within = 0
		}
		return true
	})
	if t.sized && len(removed) > 0 {
		t.rebuild(a)
	}
	return removed
}

// rebuild re-wraps every row and puts the reader back at a.
func (t *Transcript) rebuild(a anchor) {
	t.gutter = 0
	for _, r := range t.rows {
		t.gutter = max(t.gutter, min(labelWidth(r), maxGutter))
	}
	t.lines = t.lines[:0]
	t.starts = t.starts[:0]
	for i := range t.rows {
		t.starts = append(t.starts, len(t.lines))
		t.lines = append(t.lines, t.wrap(i)...)
	}
	t.show(a)
}

// show hands the lines to the viewport and restores a: the bottom, or
// the same row at the top of the screen. within is clamped to the
// row's new height, so a row that shrank (a spoiler hidden again) does
// not push the screen into the row after it.
func (t *Transcript) show(a anchor) {
	// The viewport keeps the slice it is given, so it gets its own copy
	// and later appends here cannot reach into it.
	t.vp.SetContentLines(slices.Clone(t.lines))
	if a.bottom || a.item >= len(t.starts) {
		t.vp.GotoBottom()
		return
	}
	end := len(t.lines)
	if a.item+1 < len(t.starts) {
		end = t.starts[a.item+1]
	}
	within := min(a.within, end-t.starts[a.item]-1)
	t.vp.SetYOffset(t.starts[a.item] + within)
}

// label is what a speaker row puts in the name column: the name, "[DM]"
// before it for a direct message, or "*" for an action, whose HTML
// already names the actor. Rows without a speaker have none.
func label(r Row) string {
	switch r.Kind {
	case Chat:
		return render.Line(r.Username)
	case DM:
		return "[DM] " + render.Line(r.Username)
	case Me, Slap:
		return "*"
	}
	return ""
}

func labelWidth(r Row) int { return lipgloss.Width(label(r)) }

// grouped reports whether row i continues the speaker of the row before
// it, so its name column is left blank. Only chat and DMs group:
// actions carry their own name, and anything between two messages
// (a join, an error) breaks the run. A chat mention never groups: its
// highlighted name is the cue that survives NO_COLOR, so it is drawn
// even under the same speaker. DMs, which the UI always marks as
// mentions, still group; their bar and the first row's tag carry it.
// A day divider breaks the run too, so the first row under it names
// its speaker.
func (t Transcript) grouped(i int) bool {
	if i == 0 {
		return false
	}
	if _, ok := t.newDay(i); ok {
		return false
	}
	r, prev := t.rows[i], t.rows[i-1]
	if r.Kind == Chat && r.Mention {
		return false
	}
	return (r.Kind == Chat || r.Kind == DM) && prev.Kind == r.Kind &&
		prev.Username == r.Username
}

// wide reports whether rows get the name column and hanging indent.
func (t Transcript) wide() bool { return t.vp.Width() >= gutterBelow }

// wrap draws row i and splits it into screen lines at the viewport
// width, led by a day divider when the row starts a new local date.
func (t Transcript) wrap(i int) []string {
	lines := t.wrapRow(i)
	if label, ok := t.newDay(i); ok {
		lead := " "
		if !t.wide() {
			lead = ""
		}
		day := hang(lead, lead, t.divider(lead, label, t.st.event), t.vp.Width())
		lines = append(day, lines...)
	}
	return lines
}

// newDay reports whether row i starts a local date, and the divider
// label naming it: a dated row does when its date differs from the
// dated row before it, and the first one held does when it differs
// from the caller's today (SetToday), so a session that opens on
// yesterday's backfill says so while one opening on today stays
// unmarked. The year is added only when it changed.
// Rows stamped when something happened to the reader rather than when
// the line was said are skipped on both sides: Unread (when they looked
// away), and Gap and Reconnected, which arrive stamped now ahead of a
// backfill that may reach back past midnight. A zero At is skipped too.
func (t Transcript) newDay(i int) (string, bool) {
	r := t.rows[i]
	if !dated(r) {
		return "", false
	}
	for j := i - 1; j >= 0; j-- {
		prev := t.rows[j]
		if !dated(prev) {
			continue
		}
		y, m, d := r.At.Local().Date()
		py, pm, pd := prev.At.Local().Date()
		switch {
		case y != py:
			return r.At.Local().Format("Mon 2 Jan 2006"), true
		case m != pm || d != pd:
			return r.At.Local().Format("Mon 2 Jan"), true
		}
		return "", false
	}
	if t.today.IsZero() {
		return "", false
	}
	y, m, d := r.At.Local().Date()
	ty, tm, td := t.today.Local().Date()
	switch {
	case y != ty:
		return r.At.Local().Format("Mon 2 Jan 2006"), true
	case m != tm || d != td:
		return r.At.Local().Format("Mon 2 Jan"), true
	}
	return "", false
}

// dated reports whether r's At says when its line was said, so it can
// start or continue a day.
func dated(r Row) bool {
	switch r.Kind {
	case Unread, Gap, Reconnected:
		return false
	}
	return !r.At.IsZero()
}

// wrapRow draws row i alone, without the day divider wrap may put
// above it.
func (t Transcript) wrapRow(i int) []string {
	if k := t.rows[i].Kind; k == MOTD || k == Card {
		// The box needs a line per border, so neither layout's
		// one-string-per-row drawing fits it; it only moves where it
		// starts.
		lead := " "
		if !t.wide() {
			lead = ""
		}
		return t.boxed(t.rows[i], lead)
	}
	if !t.wide() {
		t.fitEmotes(t.rows[i], t.vp.Width())
		w := lipgloss.NewStyle().Width(t.vp.Width())
		return strings.Split(w.Render(t.drawInline(t.rows[i])), "\n")
	}
	room := t.vp.Width() - 1 - t.gutter - lipgloss.Width(sep)
	if t.opts.ShowTimes {
		room -= 7
	}
	t.fitEmotes(t.rows[i], room)
	return t.drawWide(i)
}

func (t *Transcript) fitEmotes(r Row, width int) {
	o := t.opts
	if o.Images == nil || o.CellWidth < 1 || o.CellHeight < 1 {
		return
	}
	t.st.body.InlineLead = !t.wide() && r.Kind != MOTD &&
		(r.Kind != Server || o.ShowTimes)
	t.st.body.EmoteMarker = func(code string) string {
		grid, _ := o.Images.Grid(code, o.CellWidth, o.CellHeight, width, 200, r.imageSequence)
		return grid
	}
}

// stamp is the row's time in the reader's zone, or "" with times off.
func (t Transcript) stamp(r Row) string {
	if !t.opts.ShowTimes {
		return ""
	}
	return r.At.Local().Format("15:04")
}

// divider draws label as a rule filling the rest of the line after
// prefix, so a reconnect or the unread mark reads as a break in the
// transcript rather than as one more event. Too narrow a viewport
// keeps the label whole and lets it wrap.
func (t Transcript) divider(prefix, label string, st lipgloss.Style) string {
	line := "── " + label + " "
	fill := t.vp.Width() - lipgloss.Width(prefix) - lipgloss.Width(line)
	line += strings.Repeat("─", max(fill, 2))
	return st.Render(line)
}

// rule is the divider label and style for Gap, Reconnected and Unread,
// and false for any other kind. A divider naming a time drops it when
// the time column already shows At.
func (t Transcript) rule(r Row) (string, lipgloss.Style, bool) {
	at := ""
	if !t.opts.ShowTimes {
		at = " " + r.At.Local().Format("15:04")
	}
	switch r.Kind {
	case Gap:
		return "reconnected · older messages missing", t.st.event, true
	case Reconnected:
		return "reconnected" + at, t.st.event, true
	case Unread:
		if at == "" {
			return "new", t.st.unread, true
		}
		return "new since" + at, t.st.unread, true
	}
	return "", lipgloss.Style{}, false
}

// event is the styled text of a row with no speaker, or false for a
// speaker row. Errors lead with a cross so they still read as errors
// under NO_COLOR, where red is gone.
func (t Transcript) event(r Row) (string, bool) {
	switch r.Kind {
	case Event:
		return t.st.event.Render(r.Text), true
	case Error:
		return t.st.err.Render("✕ " + r.Text), true
	case Roster:
		return r.Text, true
	case Server:
		return t.st.event.Render(t.body(r)), true
	case Joined:
		return t.st.event.Render(render.Line(r.Username) + " joined"), true
	case Left:
		return t.st.event.Render(render.Line(r.Username) + " left"), true
	case JoinedLeft:
		return t.st.event.Render(render.Line(r.Username) + " joined · left"), true
	}
	return "", false
}

// nameStyle is the speaker's role: a mention outranks self outranks
// mod.
func (t Transcript) nameStyle(r Row) lipgloss.Style {
	switch {
	case r.Mention:
		return t.st.mention
	case r.Self:
		return t.st.self
	case r.Mod:
		return t.st.modUser
	}
	return t.st.user
}

// body is a speaker row's message, or the spoiler placeholder.
func (t Transcript) body(r Row) string {
	prefix := ""
	if t.opts.ShowIDs && r.Kind == Chat && r.MessageID > 0 {
		prefix = t.st.event.Render("#"+strconv.FormatInt(r.MessageID, 10)) + " "
	}
	if r.Spoiler && !t.opts.RevealSpoilers {
		return prefix + t.st.spoiler.Render("▒▒▒ spoiler — ctrl+s to reveal ▒▒▒")
	}
	if r.Kind == Me || r.Kind == Slap {
		return t.st.event.Render(t.st.body.Text(r.HTML))
	}
	return prefix + t.st.body.Text(r.HTML)
}

// drawInline renders one row as a single styled string in the narrow
// layout: "<name> body", wrapped to the full width.
func (t Transcript) drawInline(r Row) string {
	prefix := ""
	if s := t.stamp(r); s != "" {
		prefix = t.st.time.Render(s) + " "
	}
	if label, st, ok := t.rule(r); ok {
		return prefix + t.divider(prefix, label, st)
	}
	if text, ok := t.event(r); ok {
		return prefix + text
	}
	if r.Kind == Me || r.Kind == Slap {
		return prefix + t.st.event.Render("* ") + t.body(r)
	}
	speaker := t.nameStyle(r).Render("<" + render.Line(r.Username) + ">")
	if r.Kind == DM {
		speaker = t.st.dm.Render("[DM] ") + speaker
	}
	return prefix + speaker + " " + t.body(r)
}

// drawWide renders row i as screen lines in the wide layout:
//
//	▌15:04        alice │ the body, wrapped so every line
//	                    │ stays in its own column
//
// The first column is the accent bar, blank unless the row is a
// mention or a DM; then the time when shown; then the name column,
// right-aligned to t.gutter; then the body with a hanging indent.
// Rows without a speaker start their text where the name column does.
func (t Transcript) drawWide(i int) []string {
	r := t.rows[i]
	bar := " "
	switch {
	case r.Kind == DM:
		// Checked first: the UI marks every incoming DM as a mention,
		// and a DM's bar is the accent one either way.
		bar = t.st.dmBar.Render("▌")
	case r.Mention:
		bar = t.st.mentionBar.Render("▌")
	}
	stamp := t.stamp(r)
	lead := bar
	if stamp != "" {
		// A grouped row in the same minute as the one above leaves its
		// time blank, like its name: the column then marks where the
		// conversation moved on rather than repeating itself.
		shown := stamp
		if t.grouped(i) && t.stamp(t.rows[i-1]) == stamp {
			shown = strings.Repeat(" ", lipgloss.Width(stamp))
		}
		lead += t.st.time.Render(shown) + "  "
	}
	blank := bar + strings.Repeat(" ", lipgloss.Width(lead)-1)
	width := t.vp.Width()

	if label, st, ok := t.rule(r); ok {
		return []string{lead + t.divider(lead, label, st)}
	}
	if r.Kind == JoinedLeft {
		text, _ := t.event(r)
		text = t.st.event.Render("── ") + text + t.st.event.Render(" ──")
		// A name too long to center wraps like any other event.
		if room := width - lipgloss.Width(lead); lipgloss.Width(text) <= room {
			return []string{lead + lipgloss.PlaceHorizontal(room, lipgloss.Center, text)}
		}
		return hang(lead, blank, text, width)
	}
	if text, ok := t.event(r); ok {
		return hang(lead, blank, text, width)
	}

	name := ""
	if !t.grouped(i) {
		name = t.speaker(r)
	}
	pad := strings.Repeat(" ", t.gutter-lipgloss.Width(name))
	first := lead + pad + name + t.st.event.Render(sep)
	rest := blank + strings.Repeat(" ", t.gutter) + t.st.event.Render(sep)
	return hang(first, rest, t.body(r), width)
}

// boxed draws the MOTD, or a Card under its own title, as a rounded
// box after lead, filling the rest of the line, with the time (when
// shown) before the top border:
//
//	13:05  ╭─ message of the day ─────────────╮
//	       │ Welcome to NG Chat, wrapped       │
//	       │ inside the box                    │
//	       ╰───────────────────────────────────╯
//
// The borders are drawn rather than color alone so the box still
// stands apart under NO_COLOR. Too narrow for the box, it draws as the
// bold title over the wrapped body.
func (t Transcript) boxed(r Row, lead string) []string {
	if s := t.stamp(r); s != "" {
		lead += t.st.time.Render(s) + "  "
	}
	blank := strings.Repeat(" ", lipgloss.Width(lead))
	title := " message of the day "
	if r.Kind == Card {
		title = " " + r.Title + " "
	}
	// body wraps the row's content to width, one string per line.
	body := func(width int) []string {
		if r.Kind == Card {
			return cardLines(r.Text, width)
		}
		t.fitEmotes(r, width)
		return strings.Split(lipgloss.NewStyle().Width(width).
			Render(t.st.body.Text(r.HTML)), "\n")
	}
	// inner is the body's width between "│ " and " │". A viewport too
	// narrow to frame the title drops the frame rather than clip the
	// body, which the viewport would otherwise cut with no way back.
	inner := t.vp.Width() - lipgloss.Width(lead) - 4
	if inner <= lipgloss.Width(title) {
		out := []string{"", lead + t.st.title.Render(strings.TrimSpace(title))}
		for _, l := range body(max(1, t.vp.Width()-len(blank))) {
			out = append(out, blank+l)
		}
		return append(out, "")
	}
	f := t.st.frame
	top := f.Render("╭─") + t.st.title.Render(title) +
		f.Render(strings.Repeat("─", inner+1-lipgloss.Width(title))+"╮")
	out := []string{"", lead + top}
	for _, l := range body(inner) {
		l += strings.Repeat(" ", max(0, inner-lipgloss.Width(l)))
		out = append(out, blank+f.Render("│ ")+l+f.Render(" │"))
	}
	bottom := f.Render("╰" + strings.Repeat("─", inner+2) + "╯")
	return append(out, blank+bottom, "")
}

// cardLines lays out a Card's "term\tdefinition" lines in width: the
// terms padded to one column, each definition wrapped with a hanging
// indent under its own start. Where that leaves a definition under
// minCardRoom cells, each goes on the lines under its term instead, so
// a tiny window never wraps one a letter at a time. A line with no tab
// wraps as it is.
func cardLines(text string, width int) []string {
	entries := strings.Split(text, "\n")
	col := 0
	for _, e := range entries {
		if term, _, ok := strings.Cut(e, "\t"); ok {
			col = max(col, lipgloss.Width(term))
		}
	}
	var out []string
	for _, e := range entries {
		term, def, ok := strings.Cut(e, "\t")
		if !ok {
			out = append(out, hang("", "", e, width)...)
			continue
		}
		if width-col-2 < minCardRoom {
			out = append(out, hang("", "", term, width)...)
			out = append(out, hang("  ", "  ", def, width)...)
			continue
		}
		first := term + strings.Repeat(" ", col-lipgloss.Width(term)+2)
		out = append(out, hang(first,
			strings.Repeat(" ", lipgloss.Width(first)), def, width)...)
	}
	return out
}

// minCardRoom is the narrowest a Card definition's column may be before
// definitions move under their terms.
const minCardRoom = 10

// speaker is the styled name column, cut to fit the gutter. A DM's
// tag is kept whole and the name gives up the room; the gutter is at
// least as wide as any held label up to maxGutter, so the tag fits.
func (t Transcript) speaker(r Row) string {
	switch r.Kind {
	case Me, Slap:
		return t.st.event.Render("*")
	case DM:
		const tag = "[DM] "
		name := fit(render.Line(r.Username), max(1, t.gutter-len(tag)))
		return t.st.dm.Render(tag) + t.nameStyle(r).Render(name)
	}
	return t.nameStyle(r).Render(fit(render.Line(r.Username), t.gutter))
}

// hang wraps text to what is left of width after first, prefixing the
// first screen line with first and every later one with rest, which
// must be as wide.
func hang(first, rest, text string, width int) []string {
	room := max(1, width-lipgloss.Width(first))
	lines := strings.Split(lipgloss.NewStyle().Width(room).Render(text), "\n")
	for j := range lines {
		if j == 0 {
			lines[j] = first + lines[j]
		} else {
			lines[j] = rest + lines[j]
		}
	}
	return lines
}

// fit cuts s to at most w cells, ending it with an ellipsis when cut.
func fit(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	return ansi.Truncate(s, w, "…")
}
