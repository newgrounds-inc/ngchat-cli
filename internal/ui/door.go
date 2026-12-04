package ui

import (
	"bytes"
	"errors"
	"strings"
	"sync"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/newgrounds-inc/ngchat-cli/internal/client"
	"github.com/newgrounds-inc/ngchat-cli/internal/render"
	"github.com/newgrounds-inc/ngchat-cli/internal/splash"
)

// ErrDoorClosed is what a prompt returns once the UI has gone: the user
// quit at the login form, or the program ended under it. The login flow
// aborts on it like on any prompter error.
var ErrDoorClosed = errors.New("login form closed")

// Door is the other end of the login form. auth.Login runs on Start's
// goroutine, off the UI loop, and blocks in Line and Secret until the
// form answers; the lines it writes (the help under each prompt, a
// wrong password, where the credential was stored) arrive through
// Write. Door satisfies auth.Prompter and io.Writer for exactly that.
//
// It is a pointer shared between main and the Model, which Bubble Tea
// copies on every Update, so all of its state is the channel and the
// close guard. Nothing is buffered: a prompt or a line waits until the
// loop pumps it (waitDoor), and Close releases every waiter.
type Door struct {
	msgs   chan tea.Msg
	closed chan struct{}
	once   sync.Once
}

// NewDoor returns an open Door. Pass it as Options.Door and as the
// prompter and writer the login Start runs.
func NewDoor() *Door {
	return &Door{msgs: make(chan tea.Msg), closed: make(chan struct{})}
}

// Close releases any prompt or write still waiting, with ErrDoorClosed.
// main calls it once the program has returned; calling it again is a
// no-op.
func (d *Door) Close() { d.once.Do(func() { close(d.closed) }) }

// promptMsg asks the form for one field. reply has room for the answer
// so the loop never blocks on a flow that has already gone.
type promptMsg struct {
	label  string
	secret bool
	reply  chan string
}

// noteMsg is one line the login flow wrote.
type noteMsg string

// Line asks for a visible field and returns it trimmed, as the terminal
// prompter does.
func (d *Door) Line(prompt string) (string, error) {
	s, err := d.ask(prompt, false)
	return strings.TrimSpace(s), err
}

// Secret asks for a masked field and returns it as typed.
func (d *Door) Secret(prompt string) (string, error) {
	return d.ask(prompt, true)
}

func (d *Door) ask(prompt string, secret bool) (string, error) {
	reply := make(chan string, 1)
	msg := promptMsg{
		label:  strings.TrimSuffix(strings.TrimSpace(prompt), ":"),
		secret: secret,
		reply:  reply,
	}
	select {
	case d.msgs <- msg:
	case <-d.closed:
		return "", ErrDoorClosed
	}
	select {
	case s := <-reply:
		return s, nil
	case <-d.closed:
		return "", ErrDoorClosed
	}
}

// Write delivers each non-blank line of p as a note. A write after
// Close is dropped without an error: what it said has nowhere to go,
// and failing it would turn a stored credential into a failed login.
func (d *Door) Write(p []byte) (int, error) {
	for line := range bytes.Lines(p) {
		s := strings.TrimSpace(string(line))
		if s == "" {
			continue
		}
		select {
		case d.msgs <- noteMsg(s):
		case <-d.closed:
			return len(p), nil
		}
	}
	return len(p), nil
}

// waitDoor pumps the next prompt or note into the loop, like waitEvent
// does for the client. It returns nil once the door is closed.
func waitDoor(d *Door) tea.Cmd {
	return func() tea.Msg {
		select {
		case msg := <-d.msgs:
			return msg
		case <-d.closed:
			return nil
		}
	}
}

// startedMsg is Start's answer: the running client, or why the run
// could not start.
type startedMsg struct {
	chat *client.Client
	err  error
}

// doorState is the login form while a login is in flight. The form
// draws one field at a time, the way auth.Login asks for them, with
// the identity kept above the password field it belongs to.
type doorState struct {
	label  string
	secret bool
	// reply is nil while busy: the answer has gone and the flow is
	// waiting on the site (or about to ask again).
	reply chan string
	input textinput.Model
	// identity marks the username field, as opposed to a code. The
	// prompter only says visible or secret, so it is inferred from the
	// order auth.Login asks in (identityField).
	identity bool
	// sent is the answer given, once busy.
	sent string
	// notes are the lines the flow wrote before this prompt: the help
	// for the field, or why the last answer was refused.
	notes []string
}

func (d *doorState) busy() bool { return d.reply == nil }

// openDoor shows the field a prompt asks for, carrying over the notes
// written since the last one and, for a secret, the visible answer
// before it.
func (m *Model) openDoor(p promptMsg) tea.Cmd {
	in := textinput.New()
	in.Prompt = "> "
	in.SetStyles(m.st.input)
	// No CharLimit: the textinput would cut a long pasted password
	// without a word and send the rest, a wrong password that counts
	// against the site's limiter. The site judges length.
	if p.secret {
		in.EchoMode = textinput.EchoPassword
		in.EchoCharacter = '•'
	}
	d := &doorState{label: p.label, secret: p.secret, reply: p.reply,
		input: in, notes: m.notes, identity: identityField(p, m.door)}
	m.notes = nil
	m.door = d
	m.sizeDoor()
	return m.door.input.Focus()
}

// identityField reports whether a prompt is the username field. A
// visible field is the username when it is the first, when the one
// before it was too (an empty answer is asked again), or when it
// follows a password sent empty (auth.Login's "back"). A visible field
// after a password that was sent is the two-factor code, and one after
// a code is another code.
func identityField(p promptMsg, prev *doorState) bool {
	switch {
	case p.secret:
		return false
	case prev == nil:
		return true
	case prev.secret:
		return prev.sent == ""
	}
	return prev.identity
}

// rememberIdentity keeps the username a password field is captioned
// with. An empty answer accepts the default auth.Login offered in the
// label ("… [bob]"), which is the one it goes on to use.
func (m *Model) rememberIdentity(d *doorState, answer string) {
	label, def, ok := strings.Cut(d.label, " [")
	m.identLabel = label
	switch {
	case answer != "":
		m.ident = answer
	case ok:
		m.ident = strings.TrimSuffix(def, "]")
	}
}

// sizeDoor fits the field to the form's width.
func (m *Model) sizeDoor() {
	if m.door != nil {
		m.door.input.SetWidth(max(1, m.formWidth()-3))
	}
}

// formWidth is the form block's width: the scale-1 wordmark's, so the
// fields line up under it at any terminal size, capped by the screen.
func (m Model) formWidth() int {
	return min(max(splash.Wordmark().W+10, 40), max(1, m.width-2))
}

// doorKey handles a key while the form is up. enter sends the field;
// esc on the password sends it empty, which auth.Login reads as "back
// to the username", and on a visible field clears it. Keys while busy
// are dropped: the answer is already on its way.
func (m *Model) doorKey(msg tea.KeyPressMsg) tea.Cmd {
	d := m.door
	if d.busy() {
		return nil
	}
	switch msg.String() {
	case "enter":
		m.answer(d.input.Value())
		return nil
	case "esc":
		d.input.SetValue("")
		if d.secret {
			m.answer("")
		}
		return nil
	}
	var cmd tea.Cmd
	d.input, cmd = d.input.Update(msg)
	return cmd
}

// answer sends the field and marks the form busy until the flow asks
// again or the run starts.
func (m *Model) answer(s string) {
	d := m.door
	if d.identity {
		m.rememberIdentity(d, strings.TrimSpace(s))
	}
	d.reply <- s
	d.reply = nil
	d.sent = s
	d.notes = nil
	d.input.Blur()
}

// doorView draws the front door: the wordmark, playing if the splash
// is, the form under it, and the hint row. The wordmark is dropped
// rather than clipped when the terminal cannot fit both.
func (m Model) doorView() string {
	d := m.door
	w := m.formWidth()
	fit := func(s string) string { return xansi.Truncate(s, w, "…") }
	var form []string
	// The password reads as "for this account": the username stays
	// above it, through retries and a restart after a code.
	if d.secret && m.ident != "" {
		form = append(form, m.st.help.Render(fit(render.Line(m.identLabel))),
			m.st.help.Render(fit("> "+render.Line(m.ident))))
	}
	form = append(form, fit(render.Line(d.label)), d.input.View())
	notes := d.notes
	if d.busy() {
		notes = []string{"signing in…"}
	}
	// Notes wrap rather than truncate: the help and the site's refusal
	// are the whole explanation, and an ellipsis would eat it.
	wrap := m.st.event.Width(w)
	for _, n := range notes {
		form = append(form, wrap.Render(render.Line(n)))
	}
	hint := "enter continue · ctrl+c quit"
	switch {
	case d.busy():
		hint = "ctrl+c quit"
	case d.secret:
		hint = "enter continue · esc back · ctrl+c quit"
	}
	form = append(form, "", m.st.help.Render(fit(hint)))
	block := lipgloss.NewStyle().Width(w).Render(strings.Join(form, "\n"))

	if art := m.doorArt(lipgloss.Height(block)); art != "" {
		block = lipgloss.JoinVertical(lipgloss.Center, art, "", block)
	}
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
		block)
}

// doorArt is the wordmark above a form of formRows rows: the current
// splash frame while it plays, else the finished one, and "" when it
// does not fit with the form under it.
func (m Model) doorArt(formRows int) string {
	art, ok := splash.Fit(splash.Wordmark(), m.width-2, m.height-formRows-2)
	if !ok {
		return ""
	}
	if s := m.splash; s != nil {
		return strings.Join(s.effect.Frame(art, splash.TightStage(art),
			s.palette, s.elapsed), "\n")
	}
	return strings.Join(splash.Static(art, m.palette), "\n")
}
