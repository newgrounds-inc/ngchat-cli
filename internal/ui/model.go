// Package ui is the fullscreen Bubble Tea interface: the splash and the
// first run's login form, then the status bar, transcript and input
// line. The transcript keeps its own history rather than the
// terminal's, so paging keys and spoiler re-rendering are handled here.
package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/newgrounds-inc/ngchat-cli/internal/auth"
	"github.com/newgrounds-inc/ngchat-cli/internal/client"
	"github.com/newgrounds-inc/ngchat-cli/internal/complete"
	"github.com/newgrounds-inc/ngchat-cli/internal/emote"
	"github.com/newgrounds-inc/ngchat-cli/internal/protocol"
	"github.com/newgrounds-inc/ngchat-cli/internal/render"
	"github.com/newgrounds-inc/ngchat-cli/internal/splash"
	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
	"github.com/newgrounds-inc/ngchat-cli/internal/transcript"
)

const (
	maxMessageLength = 5000 // server-side limit per chat message
	// maxNotices bounds how much of the server's away-inbox is replayed
	// on the first subscribe. The inbox holds up to 100 rows and the
	// server never clears it, so showing all of it would bury the live
	// channel under stale pings every start.
	maxNotices = 10
)

const (
	// frameRate paces the splash; 30 fps is smooth for a sweep and
	// well under what a remote terminal chokes on.
	frameRate = 33 * time.Millisecond
	// maxSplash bounds how long the finished animation holds while the
	// client is still connecting. Past it the chat screen's own
	// "connecting…" status is more honest than a logo.
	maxSplash = 4 * time.Second
)

// styles is every lipgloss style the chrome around the transcript uses,
// built once from the theme. Widgets name a role, never a color, so a
// theme swap touches nothing below this. The transcript's own rows are
// styled by internal/transcript from the same theme.
type styles struct {
	status, event, help, away, pick   lipgloss.Style
	rosterUser, rosterMod, rosterSelf lipgloss.Style
	// input styles the login form's field; composer, the message draft.
	input    textinput.Styles
	composer textarea.Styles
}

// newStyles maps theme roles onto the chrome. The status bar carries
// Reverse on top of its colors: under NO_COLOR the renderer drops the
// colors but keeps the attribute, so it still reads as a bar.
// (TERM=dumb is the NoTTY profile, which drops every attribute too;
// there it is plain text.) Reverse swaps foreground and background, so
// the pair is declared swapped.
func newStyles(t theme.Theme) styles {
	faint := lipgloss.NewStyle().Faint(true)
	return styles{
		status: lipgloss.NewStyle().Reverse(true).Padding(0, 1).
			Foreground(t.Primary).Background(t.PrimaryContent),
		event: faint.Italic(true),
		help:  faint,
		away:  faint,
		// pick highlights the selected completion row the same way the
		// status bar reads as a bar under NO_COLOR: color plus Reverse,
		// so the attribute survives where the color does not.
		pick: lipgloss.NewStyle().Reverse(true).
			Foreground(t.Primary).Background(t.PrimaryContent),
		rosterUser: lipgloss.NewStyle().Foreground(t.Username),
		rosterMod:  lipgloss.NewStyle().Foreground(t.Secondary),
		rosterSelf: lipgloss.NewStyle().Foreground(t.Info),
		input:      inputStyles(t),
		composer:   composerStyles(t),
	}
}

// inputStyles is bubbles' default for the theme's kind with the prompt
// and cursor in body text. The default draws both in ANSI slot 7, the
// terminal's own "white", which all but vanishes on a light background.
func inputStyles(t theme.Theme) textinput.Styles {
	s := textinput.DefaultStyles(!t.Light)
	prompt := lipgloss.NewStyle().Foreground(t.BaseContent)
	s.Focused.Prompt, s.Blurred.Prompt = prompt, prompt
	s.Cursor.Color = t.BaseContent
	return s
}

// typingState remembers who is composing and when they last said so.
type typingState struct {
	username string
	at       time.Time
}

// chatConn is the seam over the network client that sending goes
// through, so tests can inject a fake and observe what was sent
// without a real socket. *client.Client satisfies it.
type chatConn interface {
	DeleteMessage(id int64) error
	SendChat(text string) error
	SendTyping()
}

// completionState is the open completion list, or nil when none is
// open. index, top and end are all in terms of the candidates and span
// of res, which is frozen until the next recompute.
type completionState struct {
	res complete.Result
	// index is the highlighted candidate.
	index int
	// top is the first visible candidate row, kept so index always
	// stays inside the drawn window.
	top int
	// end is the current end of the span in the line: normally
	// res.End, but no-list mode advances it as cycling writes and
	// replaces a preview in place.
	end int
	// previewed is no-list mode's memory that a preview has already
	// been written once, so the very first navigation key can *show*
	// the already-selected candidate (index 0) without first *moving*
	// past it the way a visible list's first tab does — the list mode
	// highlight is visible from the moment it opens, so its first tab
	// has something to move away from; a no-list open has shown
	// nothing yet.
	previewed bool
}

// Options configures the UI beyond the client it wraps.
type Options struct {
	// Images owns terminal uploads for interactive true-color sessions.
	Images *emote.Session
	// Channel is the name shown in the status bar and placeholder.
	Channel string
	// Quiet suppresses the terminal bell and the desktop notification
	// on mentions and DMs.
	Quiet bool
	// Theme colors the screen; the zero value means theme.Default().
	Theme theme.Theme
	// LightTheme, when set, replaces Theme if the terminal reports a
	// light background. Leave it zero when the user named a theme: an
	// explicit choice is never second-guessed. A terminal that does not
	// answer the query keeps Theme.
	LightTheme theme.Theme
	// Splash is the opening animation; nil plays none.
	Splash splash.Effect
	// UpdateNotice, when set, runs once off the UI loop at startup and
	// returns a line announcing a newer release, or "" for none. It may
	// block on the network; the UI never waits for it.
	UpdateNotice func() string
	// Start, when set and New was given no client, prepares the run and
	// starts the client off the UI loop, so the splash plays from the
	// first frame instead of after a login on stdin. An error ends the
	// program; StartErr returns it for main to print.
	Start func() (*client.Client, error)
	// Door is the login form Start's login talks to, when it may ask
	// for one. Lines written to it with no form up wait for the join
	// and land in the transcript, like the release notice.
	Door *Door
	// ShowTimes starts the transcript with timestamps on; ctrl+t still
	// toggles them. It is how NGCHAT_TIMES outlives a launch.
	ShowTimes bool
}

// splashState is the opening animation in flight. The clock is the
// tea.Tick timestamps, not time.Now, so a test can drive it to any
// instant.
type splashState struct {
	effect  splash.Effect
	palette splash.Palette
	base    splash.Art // the wordmark at scale 1
	art     splash.Art // base fitted to the terminal; zero until sized
	fits    bool
	start   time.Time
	elapsed time.Duration
	// waitFrom is the elapsed time maxSplash counts from: the start, or
	// when Start handed over a client, so a login that took a minute
	// still gets the caption's walk to online.
	waitFrom time.Duration
}

// Model is the Bubble Tea root model.
type Model struct {
	images       *emote.Session
	imageView    string
	cellW, cellH int
	imageTimer   time.Time
	imageWriting bool
	pendingImage string
	chat         *client.Client
	conn         chatConn // chat behind the seam tests can fake; nil if chat is nil
	channel      string
	quiet        bool
	bell         io.Writer // where the BEL byte goes; the terminal in production

	// focused is false between a tea.BlurMsg and the next FocusMsg. It
	// starts true, so a terminal that never reports focus keeps the
	// behavior from before focus was tracked: no title counts, no
	// desktop notifications.
	focused bool
	// awaySince is when the reader stopped reading (blurred, or scrolled
	// off the bottom), zero while they are reading. syncAway keeps it.
	awaySince time.Time
	// marked is set once this away spell's Unread divider is in, so a
	// spell gets one, placed before the first message it missed.
	marked bool
	// unread and mentions count live messages from others that arrived
	// while away, for the banner and the window title; returning clears
	// both.
	unread, mentions int
	// alerts are desktop notifications pushMessage queued; Update sends
	// them as terminal output so they never land inside a frame.
	alerts []string

	// completion is the open completion list, nil when closed.
	completion *completionState
	engine     complete.Engine
	// sources is nil in production: completionSources builds the real
	// list fresh on every call instead (see its doc comment for why).
	// A test that sets this field non-nil overrides that and gets a
	// fixed list back every time.
	sources []complete.Source

	tr transcript.Transcript
	// html converts server HTML bound for event rows with the theme's
	// link, code and emote colors, the same ones chat bodies use.
	html    render.Palette
	state   client.State
	stopErr error
	// retryAt is when the next dial is due, while reconnecting. The bar
	// counts down to it instead of showing why the session ended: that
	// is a raw dial error, which the client writes to the debug log.
	retryAt time.Time
	// dropped is set while a reconnect is in progress, so the next
	// subscribe knows to mark the break in the transcript.
	dropped bool
	self    string
	// isAdmin and isChatMod gate the command completion list; both are
	// set from Authenticated and kept current by Revalidated, since a
	// renewal's flags supersede the ones the session started with.
	isAdmin, isChatMod bool
	motd               string // server HTML from Authenticated
	// motdShown is the MOTD last put in the transcript, so a reconnect
	// repeats it only when the server changed it.
	motdShown string
	typing    map[string]typingState
	// users is the roster keyed by user ID, seeded by Subscribed and
	// patched by userJoined, userLeft, userUpdated and away.
	users map[int64]protocol.ServerSubscribedFrameUserListItem
	// noticed records that the first subscribe already replayed the
	// away-inbox; reconnects carry the same rows again and must not.
	noticed bool
	// joined is set by the first backfill; updateNotice holds a newer
	// release's line that arrived before it, so the line lands below
	// the history with the MOTD instead of scrolling off above it.
	joined       bool
	updateNotice string
	checkUpdate  func() string

	input composer
	// sent is what ctrl+p and ctrl+n walk back through.
	sent recall
	// edits is what ctrl+z and ctrl+y undo and redo: the draft's own
	// text, where sent is the messages already gone.
	edits draftHistory
	// ready is set by the first WindowSizeMsg; until then there is no
	// layout to draw.
	ready bool

	st            styles
	width, height int
	// roster tracks whether the side pane stays automatic or was toggled
	// with ctrl+r.
	roster rosterChoice
	// splash is non-nil only while the opening animation plays.
	splash *splashState
	// palette draws the finished wordmark above a login form once the
	// splash is over or was never on.
	palette splash.Palette
	// lightTheme is Options.LightTheme, zero when there is nothing to
	// switch to.
	lightTheme theme.Theme

	// start and doorCh are Options.Start and Options.Door. start is
	// pending while chat is nil.
	start  func() (*client.Client, error)
	doorCh *Door
	// door is the login form, nil while none is asked for.
	door *doorState
	// notes are lines from Door that no form has shown yet.
	notes []string
	// identLabel and ident are the username field's label and the
	// account it named, kept above the password field.
	identLabel, ident string
	// startErr is why Start could not start the run.
	startErr error
}

// New builds the UI over a running chat client.
func New(chat *client.Client, opts Options) Model {
	th := opts.Theme
	if th.Name == "" {
		th = theme.Default()
	}
	input := newComposer("message #"+opts.Channel+
		" · / commands · @ names · : emoji", composerStyles(th))
	m := Model{
		images: opts.Images,
		cellW:  10, cellH: 20,
		chat:    chat,
		channel: opts.Channel,
		quiet:   opts.Quiet,
		bell:    os.Stdout,
		focused: true,
		input:   input,
		typing:  map[string]typingState{},
		users:   map[int64]protocol.ServerSubscribedFrameUserListItem{},
		st:      newStyles(th),
		tr:      transcript.New(th),
		html:    render.FromTheme(th),

		checkUpdate: opts.UpdateNotice,
		palette:     splash.FromTheme(th),
		lightTheme:  opts.LightTheme,
		start:       opts.Start,
		doorCh:      opts.Door,
	}
	// A nil *client.Client stored in the chatConn interface would not
	// compare equal to nil (a typed nil is a non-nil interface), so the
	// guard has to happen here rather than in every send site.
	if chat != nil {
		m.conn = chat
	}
	display := transcript.Options{ShowTimes: opts.ShowTimes, CellWidth: m.cellW, CellHeight: m.cellH}
	if m.images != nil && m.images.CellFallback() {
		display.Images = m.images
	}
	m.tr.SetOptions(display)
	m.tr.SetToday(time.Now())
	if opts.Splash != nil {
		m.splash = &splashState{
			effect:  opts.Splash,
			palette: m.palette,
			base:    splash.Wordmark(),
			start:   time.Now(),
		}
	}
	return m
}

// tickMsg drives typing-indicator expiry.
type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// frameMsg advances the splash. Frames are scheduled one at a time,
// like tick, so ending the splash stops the clock with it.
type frameMsg time.Time

func frame() tea.Cmd {
	return tea.Tick(frameRate, func(t time.Time) tea.Msg {
		return frameMsg(t)
	})
}

// updateMsg carries UpdateNotice's answer back into the loop.
type updateMsg string

// waitEvent pumps the next client event into the Bubble Tea loop.
func waitEvent(ch <-chan client.Event) tea.Cmd {
	return func() tea.Msg {
		e, ok := <-ch
		if !ok {
			return nil
		}
		return e
	}
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tick(), textinput.Blink}
	if m.images != nil {
		cmds = append(cmds, tea.Raw(m.images.Probe()+xansi.WindowOp(xansi.RequestCellSizeWinOp)), tea.RequestTerminalVersion)
	}
	switch start := m.start; {
	case m.chat != nil:
		cmds = append(cmds, waitEvent(m.chat.Events()))
	case start != nil:
		cmds = append(cmds, func() tea.Msg {
			chat, err := start()
			return startedMsg{chat: chat, err: err}
		})
	}
	if m.doorCh != nil {
		cmds = append(cmds, waitDoor(m.doorCh))
	}
	if m.splash != nil {
		cmds = append(cmds, frame())
	}
	if check := m.checkUpdate; check != nil {
		cmds = append(cmds, func() tea.Msg { return updateMsg(check()) })
	}
	if m.lightTheme.Name != "" {
		cmds = append(cmds, tea.RequestBackgroundColor)
	}
	return tea.Batch(cmds...)
}

// setTheme redraws everything in t: the chrome, the inputs, the
// transcript, event HTML from here on and the wordmark, the splash
// mid-play included. Event text already rendered keeps its colors (see
// Transcript.SetTheme).
func (m *Model) setTheme(t theme.Theme) {
	m.st = newStyles(t)
	m.input.SetStyles(m.st.composer)
	if m.door != nil {
		m.door.input.SetStyles(m.st.input)
	}
	m.tr.SetTheme(t)
	m.html = render.FromTheme(t)
	m.palette = splash.FromTheme(t)
	if m.splash != nil {
		m.splash.palette = m.palette
	}
}

// Update implements tea.Model. Whether the reader is away is settled
// after every message, since keys, focus and resizes can all change it.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m, cmd := m.update(msg)
	// Every change to the draft comes in on a key or a paste, so this
	// is the one place to record it for ctrl+z, whichever path made it.
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		m.edits.track(m.draftState(), msg)
	}
	// The draft grows and shrinks as it wraps, from any path that sets
	// it; the transcript gives up or takes back the rows here, once.
	if m.ready && m.tr.Height() != m.viewportHeight() {
		m.relayout()
	}
	m.syncAway()
	if m.tr.Options().Images != nil && !m.imageWriting {
		body := ""
		if m.ready && m.door == nil && (m.splash == nil || !m.splash.fits) {
			body = m.middleText()
		}
		view, upload := m.images.Frame(body)
		if upload != "" {
			m.imageWriting = true
			m.pendingImage = view
			cmd = tea.Batch(cmd, tea.Sequence(tea.Raw(upload), func() tea.Msg { return imageWritten{} }))
		} else {
			m.imageView = view
		}
		for load := m.images.NextLoad(); load != nil; load = m.images.NextLoad() {
			work := load
			cmd = tea.Batch(cmd, func() tea.Msg { return work() })
		}
		if at := m.images.NextFrame(); !at.IsZero() && (m.imageTimer.IsZero() || at.Before(m.imageTimer)) {
			m.imageTimer = at
			cmd = tea.Batch(cmd, tea.Tick(max(time.Millisecond, time.Until(at)), func(time.Time) tea.Msg { return imageTick{at} }))
		}
	}
	return m, cmd
}

type imageTick struct{ at time.Time }
type imageWritten struct{}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case imageWritten:
		m.imageWriting = false
		m.imageView, m.pendingImage = m.pendingImage, ""
		return m, nil
	case imageTick:
		if msg.at.Equal(m.imageTimer) {
			m.imageTimer = time.Time{}
		}
		return m, nil
	case emote.Loaded:
		m.images.Finish(msg)
		return m, nil
	case tea.TerminalVersionMsg:
		if m.images != nil && (m.tr.Options().Images == nil || m.images.CellFallback()) && m.images.Identify(msg.Name) {
			return m, tea.Raw(m.images.Probe())
		}
		return m, nil
	case uv.CellSizeEvent:
		if msg.Width > 0 && msg.Height > 0 {
			m.cellW, m.cellH = msg.Width, msg.Height
			o := m.tr.Options()
			o.CellWidth, o.CellHeight = m.cellW, m.cellH
			m.tr.SetOptions(o)
		}
		return m, nil
	case uv.KittyGraphicsEvent:
		if m.images != nil && m.images.Accept(msg.Options.ID,
			msg.Options.VirtualPlacement, msg.Payload) {
			opts := m.tr.Options()
			opts.Images = m.images
			m.tr.SetOptions(opts)
		}
		return m, nil
	case tea.FocusMsg:
		m.focused = true
		return m, nil

	case tea.BlurMsg:
		m.focused = false
		return m, nil

	case tea.BackgroundColorMsg:
		// Only asked for when there is a light theme to switch to, and
		// answered once, normally before the splash's first frame.
		if m.lightTheme.Name != "" && !msg.IsDark() {
			m.setTheme(m.lightTheme)
			m.lightTheme = theme.Theme{}
		}
		return m, nil

	case tea.WindowSizeMsg:
		var cellSize tea.Cmd
		if m.images != nil && m.ready {
			cellSize = tea.Raw(xansi.WindowOp(xansi.RequestCellSizeWinOp))
		}
		m.width, m.height = msg.Width, msg.Height
		m.layout(msg.Width, msg.Height)
		m.fitSplash()
		m.sizeDoor()
		return m, cellSize

	case promptMsg:
		return m, tea.Batch(m.openDoor(msg), waitDoor(m.doorCh))

	case noteMsg:
		m.notes = append(m.notes, string(msg))
		return m, waitDoor(m.doorCh)

	case startedMsg:
		m.door = nil
		if msg.err != nil {
			m.startErr = msg.err
			return m, tea.Quit
		}
		m.chat, m.conn = msg.chat, msg.chat
		if m.splash != nil {
			m.splash.waitFrom = m.splash.elapsed
		}
		return m, waitEvent(m.chat.Events())

	case frameMsg:
		if m.splash == nil {
			return m, nil
		}
		m.splash.elapsed = time.Time(msg).Sub(m.splash.start)
		if m.splashOver() {
			m.endSplash()
			return m, nil
		}
		return m, frame()

	case tea.KeyPressMsg:
		if m.door != nil {
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			return m, m.doorKey(msg)
		}
		// Any key skips the splash and is spent doing so; only quit
		// passes through, so ctrl+c never has to be pressed twice.
		if m.splash != nil && msg.String() != "ctrl+c" {
			m.endSplash()
			return m, nil
		}
		if m.completion != nil && m.updateCompletion(msg) {
			return m, nil
		}
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "ctrl+d":
			// EOF on an empty line, as in a shell. With a draft it keeps
			// its editing meaning (delete forward), so a stray press
			// mid-message never throws the message away.
			if m.input.Value() == "" {
				return m, tea.Quit
			}
		case "tab", "shift+tab":
			// Reaching here means no completion is open (an open one is
			// handled above), and tab carries no printable Text, so the
			// draft would take nothing — but SendTyping still
			// fired for it. Consume it as a true no-op instead.
			return m, nil
		case "ctrl+s":
			o := m.tr.Options()
			o.RevealSpoilers = !o.RevealSpoilers
			m.tr.SetOptions(o)
			return m, nil
		case "ctrl+t":
			o := m.tr.Options()
			o.ShowTimes = !o.ShowTimes
			m.tr.SetOptions(o)
			return m, nil
		case "ctrl+r":
			if m.rosterVisible() {
				m.roster = rosterOff
			} else if m.width >= rosterMinWidth {
				m.roster = rosterOn
			}
			m.relayout()
			return m, nil
		case "f1":
			m.pushKeys()
			return m, nil
		case "ctrl+z", "ctrl+y":
			// The editor pair, on the draft's text: not the recall
			// walk, which ctrl+p and ctrl+n keep. In raw mode the
			// terminal hands ctrl+z over as a key rather than
			// suspending the process.
			m.undoDraft(msg.String() == "ctrl+y")
			return m, nil
		case "ctrl+p", "ctrl+n":
			// Not up/down on an empty draft, as some clients do: there
			// the arrows are the mouse wheel, and recall would hijack
			// scrolling back.
			delta := -1
			if msg.String() == "ctrl+n" {
				delta = 1
			}
			if text, ok := m.sent.walk(m.input.Value(), delta); ok {
				m.input.SetValue(text)
				m.recompute()
			}
			return m, nil
		case "pgup":
			m.tr.PageUp()
			return m, nil
		case "pgdown":
			m.tr.PageDown()
			return m, nil
		case "up":
			// Also the mouse wheel, in terminals whose alternate scroll
			// mode sends arrows for it. Capturing the mouse instead
			// would cost text selection and cmd+click on links. An open
			// completion list took the arrows above.
			m.tr.LineUp(1)
			return m, nil
		case "down":
			m.tr.LineDown(1)
			return m, nil
		case "end":
			// The jump the "more messages below" banner advertises.
			// At the bottom already there is nothing to jump to, so the
			// key keeps its editing meaning (cursor to end of line).
			if !m.tr.Following() {
				m.tr.Follow()
				return m, nil
			}
		case "home":
			// end's mirror, but gated on the draft rather than the
			// scroll position: with a line typed, home is the cursor
			// key every editor makes it.
			if m.input.Value() == "" {
				m.tr.Oldest()
				return m, nil
			}
		case "enter":
			text := strings.TrimSpace(m.input.Value())
			if text == "" {
				return m, nil
			}
			if isQuit(text) {
				return m, tea.Quit
			}
			if fields := strings.Fields(text); strings.EqualFold(fields[0], "/delete") {
				m.deleteCommand(fields[1:])
				m.sent.scratch = nil
				m.input.Reset()
				m.edits.reset()
				m.recompute()
				return m, nil
			}
			if isWho(text) {
				m.sent.add(text)
				m.pushWho()
				m.input.Reset()
				m.edits.reset()
				m.recompute()
				return m, nil
			}
			if isKeys(text) {
				m.sent.add(text)
				m.pushKeys()
				m.input.Reset()
				m.edits.reset()
				m.recompute()
				return m, nil
			}
			if m.conn == nil {
				m.pushError("send failed: not connected")
				return m, nil
			}
			if err := m.conn.SendChat(text); err != nil {
				m.pushError("send failed: " + err.Error())
				return m, nil
			}
			m.sent.add(text)
			m.input.Reset()
			m.edits.reset()
			// Sending resumes following, as on the web: the reply is
			// about to land at the bottom and the sender wants to see it.
			m.tr.Follow()
			m.recompute()
			return m, nil
		}
		return m, m.edit(msg)

	case tea.PasteMsg:
		// Bracketed paste arrives as one message, not keypresses. The
		// composer folds its newlines to spaces, so a multi-line
		// paste stays one draft and never sends on its own. Unlike a
		// key, a paste during the splash is kept: it is content.
		if d := m.door; d != nil {
			if d.busy() {
				return m, nil
			}
			var cmd tea.Cmd
			d.input, cmd = d.input.Update(msg)
			return m, cmd
		}
		if m.splash != nil {
			m.endSplash()
		}
		// The composer would cut an oversized paste to fit CharLimit
		// without a word, leaving a draft the user did not write, so
		// refuse it as the completion path does. The raw rune count is
		// an upper bound on what the sanitizer would insert.
		if l := m.input.CharLimit; l > 0 && utf8.RuneCountInString(
			m.input.Value())+utf8.RuneCountInString(msg.Content) > l {
			m.pushError(fmt.Sprintf(
				"paste would exceed the %d-character limit", l))
			return m, nil
		}
		return m, m.edit(msg)

	case tickMsg:
		for name, t := range m.typing {
			if time.Since(t.at) > 4*time.Second {
				delete(m.typing, name)
			}
		}
		return m, tick()

	case updateMsg:
		switch {
		case msg == "":
		case m.joined:
			m.pushEvent(string(msg), 0)
		default:
			m.updateNotice = string(msg)
		}
		return m, nil

	case client.Event:
		m.handleEvent(msg)
		if m.leaves() {
			// Nothing inside the TUI can fix a revoked remember cookie
			// (no inline re-login) or an entry-gate refusal, so leave
			// the screen and let main print the one useful line.
			return m, tea.Quit
		}
		return m, tea.Batch(append(m.flushAlerts(), waitEvent(m.chat.Events()))...)
	}
	return m, nil
}

// flushAlerts turns the queued desktop notifications into commands that
// write OSC 9 through the renderer, and empties the queue. OSC 9 rather
// than 777: iTerm2, WezTerm and Ghostty read it (foot and urxvt only
// 777), and sending both would notify twice where both are read.
func (m *Model) flushAlerts() []tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(m.alerts)+1)
	for _, text := range m.alerts {
		cmds = append(cmds, tea.Raw(xansi.Notify(text)))
	}
	m.alerts = nil
	return cmds
}

// away reports whether the reader is not reading the newest rows:
// another window has focus, or they scrolled up.
func (m Model) away() bool {
	return !m.focused || !m.tr.Following()
}

// syncAway starts an away spell when the reader leaves and ends it,
// clearing the counts, when they are back. The Unread divider is not
// placed here but by the first message the spell misses, so looking
// away while nothing is said leaves no mark.
func (m *Model) syncAway() {
	switch away := m.away(); {
	case away && m.awaySince.IsZero():
		m.awaySince = time.Now()
		m.marked = false
	case !away && !m.awaySince.IsZero():
		m.awaySince = time.Time{}
		m.unread, m.mentions = 0, 0
	}
}

// fitSplash sizes the wordmark to the terminal, leaving room for the
// two caption lines and a margin. A terminal too small for scale 1 gets
// no splash rather than a clipped one.
func (m *Model) fitSplash() {
	if m.splash == nil {
		return
	}
	art, ok := splash.Fit(m.splash.base, m.width-2, m.height-4)
	if !ok {
		m.endSplash()
		return
	}
	m.splash.art, m.splash.fits = art, true
}

// splashOver is when the animation has finished and the client is
// online, or has finished and waited maxSplash for it. Never while the
// run is still starting: there is no chat screen to hand over to, and a
// login form may be about to dock under the wordmark.
func (m Model) splashOver() bool {
	s := m.splash
	if s.elapsed < s.effect.Duration() || m.starting() {
		return false
	}
	return m.state == client.StateOnline || s.elapsed-s.waitFrom >= maxSplash
}

// starting reports whether Start has not answered yet.
func (m Model) starting() bool { return m.chat == nil && m.start != nil }

// endSplash hands the screen to the chat layout, which has been kept
// current underneath all along.
func (m *Model) endSplash() {
	m.splash = nil
	m.tr.Follow()
}

// edit hands a keypress or paste to the composer and does what any
// change to the draft implies: follow the conversation, announce
// typing, and recompute the completion list.
func (m *Model) edit(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	before := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		// Typing while scrolled up means the reader is done reading
		// back; jump to where the conversation is. Cursor moves alone
		// do not count.
		m.tr.Follow()
	}
	if m.conn != nil && m.input.Value() != "" {
		m.conn.SendTyping()
	}
	m.recompute()
	return cmd
}

// undoDraft steps the draft back (redo: forward) through its edit
// history, restoring the cursor with the text. With nothing to step to
// the draft stays as is. Like any change to the draft it resumes
// following. A restored inline preview keeps its original candidates.
func (m *Model) undoDraft(redo bool) {
	cur := m.draftState()
	var s draftState
	var ok bool
	if redo {
		s, ok = m.edits.Redo(cur)
	} else {
		s, ok = m.edits.Undo(cur)
	}
	if !ok {
		return
	}
	if s.recallDepth != cur.recallDepth {
		m.sent.scratch[m.sent.at] = cur.text
		m.sent.at = len(m.sent.sent) - s.recallDepth
	}
	m.input.SetValue(s.text)
	m.input.SetCursor(s.col)
	m.tr.Follow()
	if s.preview == nil {
		m.recompute()
	} else {
		preview := *s.preview
		m.completion = &preview
		m.relayout()
	}
}

// SignedOut reports whether the client stopped because the site refused
// the remember cookie. main reads it after the program exits.
func (m Model) SignedOut() bool {
	return m.state == client.StateStopped &&
		errors.Is(m.stopErr, auth.ErrSignedOut)
}

// Denied returns the server's entry-gate notice (supporter-only, under
// 18, e-mail not validated, banned) as terminal text when that is why
// the client stopped, else "". main prints it after the program exits:
// the notice is the whole answer and nothing in the TUI can act on it.
func (m Model) Denied() string {
	var denied *client.AccessDenied
	if m.state == client.StateStopped && errors.As(m.stopErr, &denied) {
		return render.Text(denied.Message)
	}
	return ""
}

// StartErr is why Options.Start could not start the run (a bad chat
// URL, a login the site refused for good), or nil. main prints it after
// the program exits.
func (m Model) StartErr() error { return m.startErr }

// Unshown returns the login's lines that never reached the screen: the
// run ended before the join that would have put them in the
// transcript. main prints them, since one may be where the credential
// was stored.
func (m Model) Unshown() []string { return m.notes }

// Abandoned reports whether the program ended before Start answered:
// the user quit at the login form, or while the run was starting.
func (m Model) Abandoned() bool { return m.starting() && m.startErr == nil }

// leaves reports whether the stop is one the TUI should exit on rather
// than sit disconnected: the user can do nothing about it from inside.
func (m Model) leaves() bool {
	return m.SignedOut() || m.Denied() != ""
}

// isWho matches the local /who command and nothing else; every other
// slash command goes to the server, which parses them.
func isWho(text string) bool {
	return strings.EqualFold(text, "/who")
}

// isKeys matches the local /keys, which upstream has no handler for.
func isKeys(text string) bool {
	return strings.EqualFold(text, "/keys")
}

// isQuit matches the local /quit. The server has no such command, so
// letting it through would post "/quit" to the room as a message.
func isQuit(text string) bool {
	return strings.EqualFold(text, "/quit")
}

// deleteCommand keeps moderation requests out of chat and sent recall.
// Only the server's broadcast can remove a row.
func (m *Model) deleteCommand(args []string) {
	if !m.isAdmin && !m.isChatMod {
		m.pushError("only moderators and admins can delete messages")
		return
	}
	if len(args) == 0 {
		o := m.tr.Options()
		o.ShowIDs = !o.ShowIDs
		m.tr.SetOptions(o)
		if o.ShowIDs {
			m.pushEvent("message IDs shown · /delete #ID removes a message", 0)
		} else {
			m.pushEvent("message IDs hidden", 0)
		}
		return
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(args[0], "#"), 10, 32)
	if err != nil || id == 0 || len(args) != 1 {
		m.pushError("usage: /delete #ID · /delete toggles message IDs")
		return
	}
	if !slices.ContainsFunc(m.tr.Rows(), func(r transcript.Row) bool {
		return r.Kind == transcript.Chat && r.MessageID == int64(id)
	}) {
		m.pushError("no such public message in this transcript")
		return
	}
	if m.conn == nil {
		m.pushError("delete failed: not connected")
	} else if err := m.conn.DeleteMessage(int64(id)); err != nil {
		m.pushError("delete failed: " + render.Line(err.Error()))
	}
}

func (m *Model) setRoles(admin, mod bool) {
	m.isAdmin, m.isChatMod = admin, mod
	if !admin && !mod {
		o := m.tr.Options()
		o.ShowIDs = false
		m.tr.SetOptions(o)
	}
	m.recompute()
}

// handleEvent folds a chat-client event into the transcript.
func (m *Model) handleEvent(e client.Event) {
	m.state = e.State
	switch e.State {
	case client.StateStopped:
		m.stopErr = e.Err
		// The status bar is one truncated line; the transcript row is
		// where the full reason can be read.
		if e.Err != nil {
			m.pushError("disconnected: " + render.Line(e.Err.Error()))
		}
	case client.StateReconnecting:
		m.retryAt = time.Now().Add(e.RetryIn)
		// Only a session that got as far as a subscribe can be
		// dropped; a first dial that fails has nothing to mark.
		m.dropped = m.noticed
	}
	if e.Gap {
		m.tr.Append(transcript.Row{Kind: transcript.Gap, At: time.Now()})
	}
	switch msg := e.Msg.(type) {
	case protocol.ServerAuthenticatedFrame:
		m.self = msg.Username
		m.setRoles(msg.IsAdmin, msg.IsChatMod)
		m.motd = msg.MOTD
	case client.BackfillDone:
		// Below the history so it is the first thing read on join, like
		// the site's banner, rather than scrolled off by the backfill.
		if m.motd != "" && m.motd != m.motdShown {
			m.tr.Append(transcript.Row{Kind: transcript.MOTD, HTML: m.motd, At: time.Now()})
			m.motdShown = m.motd
		}
		if !m.joined {
			m.joined = true
			for _, n := range m.notes {
				m.pushEvent(n, 0)
			}
			m.notes = nil
			if m.updateNotice != "" {
				m.pushEvent(m.updateNotice, 0)
				m.updateNotice = ""
			}
		}
	case protocol.ServerSubscribedFrame:
		// A gap row already marks a reconnect that lost messages; one
		// that lost nothing still gets a mark, or a blip goes unseen.
		if m.dropped && !e.Gap {
			m.tr.Append(transcript.Row{Kind: transcript.Reconnected, At: time.Now()})
		}
		m.dropped = false
		m.users = make(map[int64]protocol.ServerSubscribedFrameUserListItem, len(msg.UserList))
		for _, u := range msg.UserList {
			m.users[u.UserID] = u
		}
		if !m.noticed {
			m.noticed = true
			m.pushNotices(msg.Notifications)
		}
	case client.Deletions:
		for _, row := range m.tr.RemoveMessages(msg.IDs, msg.Reset) {
			if !m.awaySince.IsZero() && row.UnreadSince == m.awaySince {
				m.unread--
				if row.Mention {
					m.mentions--
				}
			}
		}
	case protocol.ServerDeleteMessageFailedFrame:
		m.pushError(fmt.Sprintf("could not delete message #%d", msg.MessageID))
	case protocol.Message:
		m.pushMessage(msg, e.Backfill)
	case protocol.ServerTypingFrame:
		if name := render.Line(msg.Username); name != "" && name != m.self {
			m.typing[name] = typingState{name, time.Now()}
		}
	case protocol.ServerUserJoinedFrame:
		m.users[msg.UserID] = rosterEntry(msg)
		m.tr.Append(transcript.Row{Kind: transcript.Joined,
			Username: msg.Username, At: stamp(msg.ServerTime)})
	case protocol.ServerUserUpdatedFrame:
		// A silent roster patch: never a join notice (ADR 0002 drift note
		// on the upstream schema).
		m.users[msg.UserID] = rosterEntry(protocol.ServerUserJoinedFrame(msg))
	case protocol.ServerUserLeftFrame:
		delete(m.users, msg.UserID)
		m.tr.Append(transcript.Row{Kind: transcript.Left,
			Username: msg.Username, At: stamp(msg.ServerTime)})
		delete(m.typing, render.Line(msg.Username))
	case protocol.ServerAwayFrame:
		if e.Backfill {
			// History only: the subscribed roster already holds the
			// current away state, and a stored row has no isAway to
			// update it with. Its text comes back in message.
			if text := m.html.Text(msg.Message); text != "" {
				m.tr.Append(transcript.Row{Kind: transcript.Event, Public: true,
					Text: text, At: stamp(msg.ServerTime)})
			}
			break
		}
		u, known := m.users[msg.UserID]
		if !known {
			u = protocol.ServerSubscribedFrameUserListItem{UserID: msg.UserID, Username: msg.Username,
				IsAdmin: msg.IsAdmin, IsChatMod: msg.IsChatMod}
		}
		u.IsAway = isAway(msg)
		u.AwayMessage = msg.AwayMessage
		u.AwayMessageRaw = msg.AwayMessageRaw
		m.users[msg.UserID] = u
		m.tr.Append(transcript.Row{Kind: transcript.Event, Public: true,
			Text: awayText(msg, m.html), At: stamp(msg.ServerTime)})
	case protocol.ServerRevalidatedFrame:
		// The socket renewed its token in place; the flags on this
		// message now describe self. They matter for the command
		// completion list, which hides commands above the viewer's
		// rank: a mod promoted or demoted mid-session sees the change
		// at once, in a draft already typed, without reconnecting.
		// Only a real change rebuilds the list, since a renewal lands
		// about every 70s and a rebuild resets the highlight.
		if m.isAdmin != msg.IsAdmin || m.isChatMod != msg.IsChatMod {
			m.setRoles(msg.IsAdmin, msg.IsChatMod)
		}
	case client.RenewalFailed:
		m.pushEvent("token renewal failed ("+render.Line(msg.Err.Error())+
			"); will reconnect when the current token expires", 0)
	case protocol.ServerUnauthorizedFrame:
		// Only reaches the UI after authentication, right before the
		// server closes the socket (expiry or a rejected renewal).
		m.pushEvent(render.Line(msg.Message), 0)
	case protocol.ServerErrorFrame:
		m.pushError(render.Line(msg.Message))
	}
}

// rosterEntry converts a join (or update) frame into a roster row.
func rosterEntry(u protocol.ServerUserJoinedFrame) protocol.ServerSubscribedFrameUserListItem {
	return protocol.ServerSubscribedFrameUserListItem{
		UserID:         u.UserID,
		Username:       u.Username,
		IsAdmin:        u.IsAdmin,
		IsChatMod:      u.IsChatMod,
		IsAway:         u.IsAway,
		AwayMessage:    u.AwayMessage,
		AwayMessageRaw: u.AwayMessageRaw,
		UserIcon:       u.UserIcon,
		UserPageURL:    u.UserPageURL,
	}
}

// awayText phrases an away frame as an event row. The server's
// awayMessage is already a whole sentence naming the user ("bob has
// stepped away from chat: lunch", "bob is back."), so it is shown as
// is, like the web client does; the fallback phrasing is the web
// client's for a frame that carries none.
func awayText(a protocol.ServerAwayFrame, html render.Palette) string {
	if a.AwayMessage != "" {
		return html.Text(a.AwayMessage)
	}
	name := render.Line(a.Username)
	if !isAway(a) {
		return name + " is back."
	}
	return name + " has stepped away from chat."
}

// isAway reads an away frame's isAway, which the spec defaults to false
// when absent.
func isAway(a protocol.ServerAwayFrame) bool {
	return a.IsAway != nil && *a.IsAway
}

// pushNotices replays the newest rows of the away-inbox, oldest first so
// the transcript reads downward, as faint event rows.
func (m *Model) pushNotices(notes []protocol.ServerSubscribedFrameNotificationsItem) {
	if len(notes) > maxNotices {
		notes = notes[:maxNotices]
	}
	for i := len(notes) - 1; i >= 0; i-- {
		n := notes[i]
		who := render.Line(n.Username)
		if who == "" {
			who = "someone"
		}
		label := "while you were away · " + who + ": "
		if n.MessageType == "directMessage" || n.MessageType == "modDirectMessage" {
			label = "while you were away · [DM] " + who + ": "
		}
		row := transcript.Row{Kind: transcript.Event, Text: label + m.html.Text(n.Message), At: stamp(n.ServerTime)}
		if n.SourceMessageID != nil {
			row.MessageID = *n.SourceMessageID
		}
		m.tr.Append(row)
	}
}

// pushEvent appends an event row stamped with the server's time, or
// now when the frame carries none. text is already sanitized.
func (m *Model) pushEvent(text string, serverTime int64) {
	m.tr.Append(transcript.Row{Kind: transcript.Event, Text: text, At: stamp(serverTime)})
}

// pushError appends a row for something that failed, stamped now.
func (m *Model) pushError(text string) {
	m.tr.Append(transcript.Row{Kind: transcript.Error, Text: text, At: time.Now()})
}

// stamp converts a server millisecond timestamp, falling back to now.
func stamp(serverTime int64) time.Time {
	if serverTime == 0 {
		return time.Now()
	}
	return time.UnixMilli(serverTime)
}

// pushMessage classifies a wire message into a transcript row. A message
// addressed to self is highlighted; a live one also rings the bell, while
// a backfilled one does not, since it is old news every reconnect. A
// live one from someone else that arrives while the reader is away is
// counted, the first of the spell is preceded by the Unread divider,
// and a mention while blurred queues a desktop notification.
func (m *Model) pushMessage(msg protocol.Message, backfill bool) {
	kind := transcript.Chat
	switch msg.Name {
	case "meMessage":
		kind = transcript.Me
	case "slapMessage":
		kind = transcript.Slap
	case "serverMessage":
		kind = transcript.Server
	case "directMessage":
		kind = transcript.DM
	}
	delete(m.typing, render.Line(msg.Username))
	mention := m.addressedToMe(msg)
	if mention && !backfill && !m.quiet {
		_, _ = io.WriteString(m.bell, "\a")
	}
	var unreadSince time.Time
	if !backfill && !m.awaySince.IsZero() && !strings.EqualFold(msg.Username, m.self) {
		unreadSince = m.awaySince
		if !m.marked {
			m.tr.Append(transcript.Row{Kind: transcript.Unread, At: m.awaySince})
			m.marked = true
		}
		m.unread++
		if mention {
			m.mentions++
			if !m.focused && !m.quiet {
				m.alerts = append(m.alerts, alertText(msg))
			}
		}
	}
	var id int64
	if msg.Name == "message" && msg.ID != nil {
		id = *msg.ID
	}
	m.tr.Append(transcript.Row{
		MessageID:   id,
		Public:      kind != transcript.DM,
		UnreadSince: unreadSince,
		Kind:        kind,
		Username:    msg.Username,
		Mod:         msg.IsAdmin || msg.IsChatMod,
		Self:        msg.Username == m.self,
		HTML:        msg.Message,
		Spoiler:     msg.IsSpoiler,
		Mention:     mention,
		At:          stamp(msg.ServerTime),
	})
}

// maxAlert bounds a desktop notification's text in cells: the
// notification is a nudge to come back, not a place to read the message.
const maxAlert = 200

// alertText is a mention's desktop notification: the speaker and the
// message as one plain line. Both are network text bound for an escape
// sequence, so the ANSI the HTML renderer adds is stripped and what is
// left goes through render.Line, which drops the control characters
// that could end the sequence early. A spoiler's text is never sent:
// the transcript hides it until the reader asks, and the notification
// outlives the screen in the system's notification center.
func alertText(msg protocol.Message) string {
	who := render.Line(msg.Username)
	if msg.Name == "directMessage" {
		who = "[DM] " + who
	}
	body := "spoiler"
	if !msg.IsSpoiler {
		body = render.Line(xansi.Strip(render.Text(msg.Message)))
	}
	text := who + ": " + body
	return xansi.Truncate(text, maxAlert, "…")
}

// addressedToMe reports whether a message is a DM to self or names self
// in its mentions. The server echoes our own DMs back, so those and
// anything else from self never count. Mentions arrive as the server's
// formatter captured them: lowercased and with the leading "@" kept
// ("@bob"); a group mention ("@!everyone") keeps its "!" and so never
// matches a username.
func (m *Model) addressedToMe(msg protocol.Message) bool {
	if m.self == "" || strings.EqualFold(msg.Username, m.self) {
		return false
	}
	if msg.Name == "directMessage" {
		return true
	}
	for _, name := range msg.Mentions {
		if strings.EqualFold(strings.TrimPrefix(name, "@"), m.self) {
			return true
		}
	}
	return false
}

// layout applies terminal dimensions to the widgets. It also records
// w and h on the model itself: listRows needs the current height even
// when a test calls layout directly rather than through a
// tea.WindowSizeMsg.
func (m *Model) layout(w, h int) {
	m.width, m.height = w, h
	m.ready = true
	// The draft is sized first: its height is part of the transcript's.
	// It keeps the transcript the same 3-row floor the list does.
	m.input.fit(w, min(composerRows, h-2-3))
	m.tr.Resize(m.transcriptWidth(), m.viewportHeight())
	// A resize can change listRows (more or fewer rows to spare) without
	// the candidate count changing, which is exactly the case
	// cycleCompletion's own window math never had to handle before: top
	// must be reclamped or a shrink can leave the highlight outside the
	// drawn window, and a later grow can walk completionView's loop past
	// the end of Candidates.
	m.clampWindow()
}

// viewportHeight is the transcript's row count for the model's current
// height: the chrome (status, the draft's rows, help) plus whatever the
// open completion list currently reserves. Shared by layout and
// relayout so the two never drift into computing it differently.
func (m Model) viewportHeight() int {
	return max(1, m.height-m.chrome()-m.listHeight())
}

// chrome is the rows around the transcript before any completion list:
// the status bar, the draft as tall as it has wrapped, and help.
func (m Model) chrome() int {
	return 1 + m.input.Height() + 1
}

// relayout resizes the transcript for the current completion state,
// draft height and roster-pane toggle. Height-only changes keep the
// transcript without re-wrapping; toggling the roster pane changes its
// width and re-wraps around the anchor. A draft that grew can leave the
// list fewer rows, so its window is reclamped.
func (m *Model) relayout() {
	if !m.ready {
		return
	}
	m.clampWindow()
	m.tr.Resize(m.transcriptWidth(), m.viewportHeight())
}

// listRows is how many candidate rows the open completion list gets.
// budget is the room left for a list at all once the chrome (status,
// the draft, help) and a 3-row floor for the transcript are taken
// out; below 3 there is not enough to spare and no list is drawn at
// all (no-list mode — see noList), however few candidates there are.
// At or above it, the list still takes at most 5 rows and never more
// than there are candidates.
func (m Model) listRows() int {
	if m.completion == nil {
		return 0
	}
	budget := m.height - m.chrome() - 3
	if budget < 3 {
		return 0
	}
	n := len(m.completion.res.Candidates)
	if n > 5 {
		n = 5
	}
	if n > budget {
		n = budget
	}
	return n
}

// listHeight is the rows the list (header plus candidate rows) takes
// from the viewport, or 0 when nothing is drawn.
func (m Model) listHeight() int {
	if n := m.listRows(); n >= 1 {
		code, room := m.previewSpace(n)
		extra := 0
		if code != "" {
			_, extra = m.images.GridSize(code, m.cellW, m.cellH, m.transcriptWidth(), room)
		}
		return n + 1 + extra
	}
	return 0
}

// noList reports whether completion is open but the terminal is too
// small to draw a list: cycling still works, but as an in-line preview
// rather than a dropdown (see cycleCompletion).
func (m Model) noList() bool {
	return m.completion != nil && m.listRows() < 1
}

// clampWindow keeps the completion window's top valid whenever
// listRows or the candidate count might have changed size out from
// under it — a terminal resize while scrolled through a long list is
// the main case, since layout used to leave top untouched across one.
// top is clamped into [0, len(candidates)-rows], then nudged so index
// still falls inside [top, top+rows); with no list open, or no room
// for one, top is reset to 0 since it means nothing. Called from
// layout (after a resize), relayout (after the draft or the list
// changed height) and cycleCompletion (after every move);
// completionView never calls it — drawing the list must stay
// read-only, and every path that can invalidate top already reclamps
// it before a draw could see it.
func (m *Model) clampWindow() {
	cs := m.completion
	if cs == nil {
		return
	}
	rows := m.listRows()
	if rows < 1 {
		cs.top = 0
		return
	}
	maxTop := len(cs.res.Candidates) - rows
	if maxTop < 0 {
		maxTop = 0
	}
	if cs.top > maxTop {
		cs.top = maxTop
	} else if cs.top < 0 {
		cs.top = 0
	}
	if cs.index < cs.top {
		cs.top = cs.index
	} else if cs.index >= cs.top+rows {
		cs.top = cs.index - rows + 1
	}
}

// byteOffset converts a rune index (what composer.Position returns)
// to a byte offset into s (what complete.Engine and Source consume).
func byteOffset(s string, runeIdx int) int {
	runes := []rune(s)
	if runeIdx < 0 {
		runeIdx = 0
	} else if runeIdx > len(runes) {
		runeIdx = len(runes)
	}
	return len(string(runes[:runeIdx]))
}

// runeOffset converts a byte offset into s to a rune index (what
// composer.SetCursor consumes). byteIdx is expected to fall on a rune
// boundary, which every offset this package produces does: they come
// from len() of whole inserted strings, never a raw cursor guess.
func runeOffset(s string, byteIdx int) int {
	if byteIdx > len(s) {
		byteIdx = len(s)
	} else if byteIdx < 0 {
		byteIdx = 0
	}
	return len([]rune(s[:byteIdx]))
}

// completionSources returns the sources completion should query this
// call. Model is a value type Bubble Tea copies on every Update, so a
// slice built once in New and closed over that copy would read that
// copy's self forever, and its users forever too: Subscribed replaces
// m.users wholesale with a new map (see its handleEvent case), so the
// captured copy's map would stay the empty one New made and never see
// a roster at all. Building the slice fresh from the current receiver
// on every call sidesteps both. Tests bypass all of this by setting
// sources directly, which this returns unchanged when non-nil.
func (m *Model) completionSources() []complete.Source {
	if m.sources != nil {
		return m.sources
	}
	return []complete.Source{
		complete.Emotes{},
		complete.Emoji{},
		complete.Mentions{Users: m.rosterUsers, Self: m.selfName},
		complete.Commands{Viewer: m.viewerAccess},
	}
}

// viewerAccess reports self's command rank from the privilege flags
// Authenticated and Revalidated keep current, for complete.Commands to
// filter against. It is a method (not a captured value) so each
// completionSources call reads whatever Revalidated last set.
func (m *Model) viewerAccess() complete.Access {
	return complete.AccessFor(m.isAdmin, m.isChatMod)
}

// rosterUsers adapts the roster to what complete.Mentions needs, read
// fresh at query time so a join, a leave or an away change between
// keystrokes needs no change notification into the completion package.
// Usernames are sanitized here with render.Line; completionRow
// sanitizes again when it draws the label, which is harmless since
// render.Line is idempotent on already-clean text. A username that
// sanitizes to "" (all control/bidi characters, or an empty one off
// the wire) is dropped rather than offered as a blank row that would
// splice "@ " on accept.
func (m *Model) rosterUsers() []complete.User {
	users := make([]complete.User, 0, len(m.users))
	for _, u := range m.users {
		if name := render.Line(u.Username); name != "" {
			users = append(users, complete.User{Name: name, Away: u.IsAway})
		}
	}
	return users
}

// selfName reports the signed-in username, or "" before Authenticated
// arrives, sanitized with render.Line so it compares against the same
// form rosterUsers produces for the roster's own copy of that name.
func (m *Model) selfName() string { return render.Line(m.self) }

// recompute re-evaluates completion from the current line and cursor.
// It runs on every keystroke that reaches the input, but never while an
// open list is being navigated: updateCompletion returns before this is
// reached for tab/shift+tab/up/down/esc, which is what keeps the
// candidate set from changing out from under the highlighted index.
func (m *Model) recompute() {
	value := m.input.Value()
	cursor := byteOffset(value, m.input.Position())
	res, ok := m.engine.Complete(value, cursor, m.completionSources())
	wasOpen := m.completion != nil
	prevN := 0
	if wasOpen {
		prevN = len(m.completion.res.Candidates)
	}
	if !ok {
		m.completion = nil
		if wasOpen {
			m.relayout()
		}
		return
	}
	m.completion = &completionState{res: res, index: 0, top: 0, end: res.End}
	if !wasOpen || prevN != len(res.Candidates) {
		m.relayout()
	}
}

// updateCompletion applies a key to an open completion list and reports
// whether it did: ctrl+c and every key besides the ones below report
// false so the caller falls through to its own handling (ctrl+c must
// still quit with a list open). Navigation and dismissal never touch
// the network; accept sends a typing notice and never the line itself.
// The one exception is enter on a line that already ends in the
// highlighted candidate (spanComplete): there is nothing left to
// accept, so the list closes and enter falls through to send.
func (m *Model) updateCompletion(msg tea.KeyPressMsg) bool {
	cs := m.completion
	switch msg.String() {
	case "tab":
		if len(cs.res.Candidates) == 1 {
			m.acceptCompletion()
		} else {
			m.cycleCompletion(1)
		}
		return true
	case "down":
		m.cycleCompletion(1)
		return true
	case "shift+tab", "up":
		m.cycleCompletion(-1)
		return true
	case "enter":
		if want, ok := m.spanComplete(); ok {
			// The candidate's own spelling goes out, as accept would
			// have written it: "/HELP" sends as "/help". Same length,
			// so no CharLimit check is needed.
			m.spliceValue(cs.res.Start, cs.end, want)
			m.completion = nil
			m.relayout()
			return false
		}
		m.acceptCompletion()
		return true
	case "esc":
		m.engine.Dismiss(cs.res)
		m.completion = nil
		m.relayout()
		return true
	}
	return false
}

// spanComplete reports whether the open span already spells the
// highlighted candidate (its trailing space aside, case ignored) and
// ends the line, returning the candidate's own spelling when it does.
// Without it, "/who" + enter only accepted the one-row list, adding a
// space, and a second enter was needed to run it. Only
// at the end of the line, since a span mid-line is still being edited
// around and enter there should not send what follows. Never after a
// no-list preview: the preview wrote the candidate into the line, so
// the span spells it without the user having typed it, and enter there
// is the accept the preview was waiting for.
func (m *Model) spanComplete() (string, bool) {
	cs := m.completion
	v := m.input.Value()
	if cs.previewed || cs.end != len(v) || cs.res.Start > cs.end {
		return "", false
	}
	want := strings.TrimRight(cs.res.Candidates[cs.index].Insert, " ")
	return want, strings.EqualFold(v[cs.res.Start:cs.end], want)
}

// cycleCompletion moves the highlight by delta with wrap, keeping it
// inside the visible window. In no-list mode there is no window to
// keep it inside; instead the very first call after opening only
// reveals the already-selected candidate (index 0), since nothing has
// been shown yet, and every call after that moves first, then writes —
// the same order a visible list's highlight already implies before any
// key is pressed. previewed only flips once writePreview actually
// writes something: a candidate refused for CharLimit (see
// writePreview) must not count as the reveal, or the very next key
// would advance past index 0 having shown the user nothing at all.
func (m *Model) cycleCompletion(delta int) {
	cs := m.completion
	n := len(cs.res.Candidates)
	if m.noList() {
		if cs.previewed {
			cs.index = (cs.index + delta + n) % n
		}
		if m.writePreview() {
			cs.previewed = true
		}
		return
	}
	cs.index = (cs.index + delta + n) % n
	m.clampWindow()
}

// spliceValue replaces value[start:end] (byte offsets) with text and
// writes the result back into the input widget.
func (m *Model) spliceValue(start, end int, text string) {
	v := m.input.Value()
	if start < 0 {
		start = 0
	}
	if end > len(v) {
		end = len(v)
	}
	m.input.SetValue(v[:start] + text + v[end:])
}

// spliceExceedsLimit reports whether replacing value[start:end] (byte
// offsets) with text would leave more runes than the input's CharLimit
// allows (CharLimit <= 0 means unlimited). The composer's SetValue enforces
// the limit itself, but silently, by truncating the *end* of the
// result — which throws away characters the user typed rather than the
// completion that caused the overflow, so callers must check first and
// refuse the splice instead.
func (m *Model) spliceExceedsLimit(start, end int, text string) bool {
	limit := m.input.CharLimit
	if limit <= 0 {
		return false
	}
	v := m.input.Value()
	if start < 0 {
		start = 0
	}
	if end > len(v) {
		end = len(v)
	}
	return utf8.RuneCountInString(v[:start])+utf8.RuneCountInString(text)+
		utf8.RuneCountInString(v[end:]) > limit
}

// writePreview is no-list mode's stand-in for a visible list: it writes
// the highlighted candidate's Insert, trailing space trimmed, over the
// span written so far, and moves the cursor to the end of it. Accept
// adds the space back. wrote reports whether it actually did: the
// CharLimit check is against the full Insert, space included, not the
// trimmed preview written here — a candidate that only fits without
// its trailing space could never be accepted either, so it must never
// be previewed as if it could be. On a refusal the line and the span
// are left exactly as they were, so the next key can still try a
// different candidate.
func (m *Model) writePreview() bool {
	cs := m.completion
	cand := cs.res.Candidates[cs.index]
	if m.spliceExceedsLimit(cs.res.Start, cs.end, cand.Insert) {
		return false
	}
	preview := strings.TrimSuffix(cand.Insert, " ")
	m.spliceValue(cs.res.Start, cs.end, preview)
	cs.end = cs.res.Start + len(preview)
	m.input.SetCursor(runeOffset(m.input.Value(), cs.end))
	return true
}

// acceptCompletion splices the highlighted candidate's full Insert
// (trailing space included) over the span, moves the cursor after it,
// closes the list and sends one typing notice — the notice ordinary
// typing would have sent for this keystroke, since accept changes the
// line. It does not recompute, so the freshly inserted "@alice " does
// not reopen the list on the same keystroke; the next keystroke
// recomputes as usual.
//
// If the splice would push the line past CharLimit, the line is left
// untouched (never silently truncated) and the list simply closes,
// without a typing notice — no line changed, so nothing was typed.
// It is not dismissed: a dismissal only clears once the span's start
// moves, and backspacing inside the word to make room for the
// candidate does not move it, so a dismiss here would leave the list
// unreachable until the user typed a whole new trigger. Closing
// without dismissing lets the very next keystroke recompute and reopen
// normally; a repeated accept on an unrecoverable line simply repeats
// the refusal.
func (m *Model) acceptCompletion() {
	cs := m.completion
	cand := cs.res.Candidates[cs.index]
	if m.spliceExceedsLimit(cs.res.Start, cs.end, cand.Insert) {
		m.completion = nil
		m.relayout()
		m.pushError(fmt.Sprintf(
			"completion would exceed the %d-character limit", m.input.CharLimit))
		return
	}
	m.spliceValue(cs.res.Start, cs.end, cand.Insert)
	end := cs.res.Start + len(cand.Insert)
	m.input.SetCursor(runeOffset(m.input.Value(), end))
	m.completion = nil
	m.relayout()
	if m.conn != nil {
		m.conn.SendTyping()
	}
}

// View implements tea.Model. The alt screen, focus reporting and the
// window title are declared here rather than as program options: that
// is how v2 owns terminal modes.
func (m Model) View() tea.View {
	v := tea.NewView(m.content())
	v.AltScreen = true
	v.ReportFocus = true
	v.WindowTitle = m.title()
	return v
}

// title is the window title: the channel, or while there is unread
// chat the count in front, so a background tab shows it. Mentions
// outrank plain unread, since they are why the reader would come back.
func (m Model) title() string {
	switch {
	case m.mentions > 0:
		return fmt.Sprintf("(@%d) ngchat", m.mentions)
	case m.unread > 0:
		return fmt.Sprintf("(%d) ngchat", m.unread)
	}
	return "ngchat · #" + render.Line(m.channel)
}

// content draws the whole screen: status bar, transcript, input, help.
func (m Model) content() string {
	if m.door != nil {
		return m.doorView()
	}
	if m.splash != nil && m.splash.fits {
		return m.splashView()
	}
	if !m.ready {
		return "connecting…"
	}
	status := fmt.Sprintf(" #%s · %s", m.channel, m.stateLabel())
	// After the state, which a reconnect countdown shows nowhere else,
	// so a narrow bar cuts the account rather than the countdown.
	if name := m.selfName(); name != "" {
		status += " · as " + name
	}
	if n := len(m.users); n > 0 {
		status += fmt.Sprintf(" · %d %s", n, plural(n, "user", "users"))
	}
	if names := m.typingNames(); names != "" {
		status += " · " + names + " typing…"
	}
	// One line, always: a long stop reason would otherwise wrap the bar
	// and push the layout off the bottom of the screen.
	status = xansi.Truncate(status, max(0, m.width-2), "…")
	help := m.helpLine()
	middle := m.imageView
	if m.tr.Options().Images == nil {
		middle = m.middleText()
	}
	if m.rosterVisible() {
		middle = joinPane(middle, m.transcriptWidth(),
			m.rosterLines(m.middleHeight()), m.st.help.Render("│"))
	}
	rows := []string{
		m.st.status.Width(m.width).Render(status),
		middle,
		m.input.View(),
		help,
	}
	return strings.Join(rows, "\n")
}

// helpLine is the bottom row: the key hints, or, while the reader is
// scrolled up, the web client's "more messages below" control in
// their place, counting what arrived since they scrolled away. It
// takes the help row rather than a row of its own or the transcript's
// last line so that scrolling neither resizes the
// viewport under the reader nor covers a line they paged to. Drawn in
// the status style so it stands out from the faint hints and keeps
// its Reverse under NO_COLOR. Truncated like the status bar: a narrow
// terminal would otherwise wrap it into a second line and throw off
// every row count above it. A draft near the limit puts its counter at
// the right end, in front of either, reversed once the limit is hit.
func (m Model) helpLine() string {
	count := m.input.counter()
	w := max(0, m.width)
	if count != "" {
		w = max(0, w-xansi.StringWidth(count)-2)
	}
	var line string
	if !m.tr.Following() {
		banner := xansi.Truncate(" ↓ "+m.newBelow()+" · end to jump", w, "…")
		line = m.st.status.Width(w).Render(banner)
	} else {
		line = m.st.help.Render(fitHints(hints, w))
	}
	if count == "" {
		return line
	}
	line += strings.Repeat(" ", max(0, w-xansi.StringWidth(line)))
	st := m.st.help
	if utf8.RuneCountInString(m.input.Value()) >= m.input.CharLimit {
		st = m.st.pick
	}
	return xansi.Truncate(line+st.Render(" "+count+" "), max(0, m.width), "")
}

// hint is one entry of the help row. keep ranks what survives a narrow
// terminal: lower stays longer.
type hint struct {
	text string
	keep int
}

// hints are the help row in display order. Quitting outranks the rest
// because it is the one a newcomer cannot guess, then the key card,
// since it names every key a narrow row drops; the toggles go first.
// The card is offered as /keys rather than f1, which GNOME Terminal
// and others keep for their own help.
var hints = []hint{
	{"enter send", 2},
	{"tab complete", 3},
	{"/who", 5},
	{"pgup/pgdn scroll", 4},
	{"ctrl+s spoilers", 7},
	{"ctrl+t times", 6},
	{"ctrl+r roster", 8},
	{"/keys", 1},
	{"ctrl+c quit", 0},
}

// fitHints joins as many whole hints as fit in w, dropping the
// lowest-ranked first and keeping the rest in display order, so a
// narrow terminal loses a hint rather than half of one. Only when even
// the top hint does not fit is it cut.
func fitHints(all []hint, w int) string {
	shown := slices.Clone(all)
	for {
		parts := make([]string, len(shown))
		for i, h := range shown {
			parts[i] = h.text
		}
		line := " " + strings.Join(parts, " · ")
		if len(shown) <= 1 || xansi.StringWidth(line) <= w {
			return xansi.Truncate(line, w, "…")
		}
		drop := 0
		for i, h := range shown {
			if h.keep > shown[drop].keep {
				drop = i
			}
		}
		shown = slices.Delete(shown, drop, drop+1)
	}
}

// newBelow is the banner's account of what is below the screen: the
// unread and mention counts, or, with nothing new since scrolling away,
// only that there is more.
func (m Model) newBelow() string {
	if m.unread == 0 {
		return "more messages below"
	}
	s := fmt.Sprintf("%d new", m.unread)
	if m.mentions > 0 {
		s += fmt.Sprintf(" · %d %s", m.mentions, plural(m.mentions, "mention", "mentions"))
	}
	return s
}

func (m Model) middleText() string {
	middle := m.tr.View()
	if n := m.listRows(); n > 0 {
		middle += "\n" + m.completionView(n)
	}
	return middle
}

func (m Model) previewSpace(n int) (string, int) {
	if m.tr.Options().Images == nil || m.completion == nil || m.completion.res.Source != "emote" {
		return "", 0
	}
	room := m.height - m.chrome() - n - 1 - 3
	code := m.completion.res.Candidates[m.completion.index].Label
	return code, room
}

func (m Model) completionView(n int) string {
	cs := m.completion
	w := m.transcriptWidth()
	header := " tab/shift+tab next · enter accept · esc close"
	if more := len(cs.res.Candidates) - (cs.top + n); more > 0 {
		header += fmt.Sprintf(" · +%d more", more)
	}
	rows := make([]string, 0, n+1)
	rows = append(rows, xansi.Truncate(m.st.help.Render(header), w, "…"))
	if code, room := m.previewSpace(n); code != "" && room > 0 {
		if preview, h := m.images.Grid(code, m.cellW, m.cellH, w, room, 0); h > 0 {
			rows = append(rows, preview)
		}
	}
	for i := 0; i < n; i++ {
		idx := cs.top + i
		rows = append(rows, m.completionRow(cs.res.Candidates[idx], idx == cs.index, w))
	}
	return strings.Join(rows, "\n")
}

// completionRow draws one candidate: a leading space, the label (dim
// candidates in the away style), then the detail in the help style
// when present. Label and Detail come from the network in later
// phases, so both go through render.Line here rather than at the
// source. The highlighted row is wrapped in the pick style and padded
// to w after truncation, which is what keeps it reading as a full-width
// bar under NO_COLOR (Reverse survives where color does not).
func (m Model) completionRow(c complete.Candidate, active bool, w int) string {
	label := render.Line(c.Label)
	if c.Dim {
		label = m.st.away.Render(label)
	}
	row := " " + label
	if c.Detail != "" {
		row += "  " + m.st.help.Render(render.Line(c.Detail))
	}
	row = xansi.Truncate(row, w, "…")
	if active {
		// Stripped first: wrapping the Dim/Detail sub-styles as-is would
		// nest pick's Reverse inside their own resets, breaking the bar
		// into styled/unstyled/styled bands instead of one run. The
		// highlight itself is what needs to read under NO_COLOR (ADR
		// 0005), not the sub-styling underneath it.
		row = m.st.pick.Width(w).Render(xansi.Strip(row))
	}
	return row
}

// splashView draws the current frame across a full-viewport stage above
// the connection state and skip hint. The terminal keeps its own
// background (ADR 0005): the wordmark is drawn over it, not on a painted
// base surface.
func (m Model) splashView() string {
	s := m.splash
	stageRows := m.height - 3
	artX := max(0, (m.width-s.art.W)/2)
	artRow := max(0, (stageRows-s.art.Rows())/2)
	stage := splash.Stage{W: m.width, Rows: stageRows, ArtX: artX, ArtRow: artRow}
	lines := s.effect.Frame(s.art, stage, s.palette, s.elapsed)

	caption := lipgloss.NewStyle().Width(m.width).Align(lipgloss.Center)
	// Online here means subscribed but not yet handed over: the room
	// is what is being joined, so say that rather than a bare "online".
	label := m.stateLabel()
	if m.state == client.StateOnline {
		label = "joining #" + m.channel + "…"
	}
	// One line, like the status bar: a long stop reason would wrap past
	// the rows fitSplash reserved and push the hint off the screen. The
	// transcript row keeps the full reason.
	maxW := max(1, m.width-2)
	label = xansi.Truncate(label, maxW, "…")
	hint := xansi.Truncate("any key to skip", maxW, "…")
	return strings.Join(lines, "\n") + "\n\n" +
		caption.Render(m.st.event.Render(label)) + "\n" +
		caption.Render(m.st.help.Render(hint))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// pushWho answers a local /who with the roster as a row of its own,
// or an event row when no roster has arrived yet.
func (m *Model) pushWho() {
	if len(m.users) == 0 {
		m.pushEvent("no user list yet", 0)
		return
	}
	m.tr.Append(transcript.Row{Kind: transcript.Roster, Text: m.whoText(), At: time.Now()})
}

// pushKeys answers F1 and a local /keys with the key card, and follows
// so a reader who asked from scrolled up sees it land. A card already
// at the bottom is not repeated, so a held F1 does not stack copies
// over the chat.
func (m *Model) pushKeys() {
	rows := m.tr.Rows()
	if n := len(rows); n == 0 || rows[n-1].Kind != transcript.Card ||
		rows[n-1].Title != "keys" {
		m.tr.Append(transcript.Row{Kind: transcript.Card, Title: "keys",
			Text: cardText(), At: time.Now()})
	}
	m.tr.Follow()
}

// whoText lists the roster sorted by name, mods marked with "@" and
// away users dimmed with their away message.
func (m Model) whoText() string {
	users := make([]protocol.ServerSubscribedFrameUserListItem, 0, len(m.users))
	for _, u := range m.users {
		users = append(users, u)
	}
	sort.Slice(users, func(i, j int) bool {
		return strings.ToLower(users[i].Username) <
			strings.ToLower(users[j].Username)
	})
	names := make([]string, 0, len(users))
	for _, u := range users {
		name := render.Line(u.Username)
		if u.IsAdmin || u.IsChatMod {
			name = "@" + name
		}
		if u.IsAway {
			if msg := strings.TrimSpace(m.html.Text(u.AwayMessage)); msg != "" {
				name += " (away: " + msg + ")"
			} else {
				name += " (away)"
			}
			name = m.st.away.Render(name)
		}
		names = append(names, name)
	}
	n := len(users)
	return fmt.Sprintf("%d %s: %s", n, plural(n, "user", "users"),
		strings.Join(names, ", "))
}

// stateLabel names the connection state for the status bar.
func (m Model) stateLabel() string {
	switch m.state {
	case client.StateOnline:
		return "online"
	case client.StateReconnecting:
		// Rounded up, so the count never reads "0s" while still waiting.
		if left := time.Until(m.retryAt); left > 0 {
			return fmt.Sprintf("reconnecting… retry in %ds",
				int((left+time.Second-1)/time.Second))
		}
		return "reconnecting…"
	case client.StateStopped:
		if m.stopErr != nil {
			return "disconnected: " + render.Line(m.stopErr.Error())
		}
		return "disconnected"
	default:
		return "connecting…"
	}
}

// typingNames lists who is currently composing.
func (m Model) typingNames() string {
	var names []string
	for name := range m.typing {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}
