package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/newgrounds-inc/ngchat-cli/internal/client"
	"github.com/newgrounds-inc/ngchat-cli/internal/splash"
)

// TestDoorBridge: a prompt reaches the loop as a promptMsg with its
// label cleaned up, the answer comes back trimmed for a visible field
// and as typed for a secret, writes arrive a line at a time, and Close
// releases a waiting prompt and every later one.
func TestDoorBridge(t *testing.T) {
	d := NewDoor()
	pump := func() tea.Msg { return waitDoor(d)() }

	type result struct {
		s   string
		err error
	}
	got := make(chan result, 1)
	go func() {
		s, err := d.Line("Newgrounds username or email: ")
		got <- result{s, err}
	}()
	p := pump().(promptMsg)
	if p.label != "Newgrounds username or email" || p.secret {
		t.Errorf("prompt = %+v", p)
	}
	p.reply <- "  bob \n"
	if r := <-got; r.s != "bob" || r.err != nil {
		t.Errorf("Line = %q, %v; want trimmed", r.s, r.err)
	}

	go func() {
		s, err := d.Secret("Password: ")
		got <- result{s, err}
	}()
	p = pump().(promptMsg)
	if !p.secret {
		t.Error("Secret arrived as a visible field")
	}
	p.reply <- " pass "
	if r := <-got; r.s != " pass " {
		t.Errorf("Secret = %q, want it as typed", r.s)
	}

	go func() { fmt.Fprint(d, "one\n\n  two  \n") }()
	for _, want := range []string{"one", "two"} {
		if n := pump(); n != noteMsg(want) {
			t.Errorf("note = %#v, want %q", n, want)
		}
	}

	go func() {
		_, err := d.Line("Code: ")
		got <- result{err: err}
	}()
	pump()
	d.Close()
	d.Close() // a second close is harmless
	if r := <-got; !errors.Is(r.err, ErrDoorClosed) {
		t.Errorf("waiting prompt after Close: %v", r.err)
	}
	if _, err := d.Secret("Password: "); !errors.Is(err, ErrDoorClosed) {
		t.Errorf("prompt after Close: %v", err)
	}
	if n, err := d.Write([]byte("late\n")); n != 5 || err != nil {
		t.Errorf("Write after Close = %d, %v; want it dropped quietly", n, err)
	}
	if pump() != nil {
		t.Error("pump after Close returned a message")
	}
}

// doorModel is a sized model whose run has not started, with a login
// in flight.
func doorModel(opts Options) Model {
	opts.Channel = "general"
	opts.Start = func() (*client.Client, error) { return nil, nil }
	return sized(New(nil, opts), 80, 30)
}

func deliver(m Model, msg tea.Msg) Model {
	next, _ := m.Update(msg)
	return next.(Model)
}

// ask opens a field on the form and returns the channel its answer
// lands on.
func ask(m Model, label string, secret bool) (Model, chan string) {
	reply := make(chan string, 1)
	return deliver(m, promptMsg{label: label, secret: secret, reply: reply}), reply
}

// TestDoorForm walks the form through a login: the help written before
// a field shows under it, the identity stays above the password (and
// above a retried one), the password is masked, a key while the
// answer is out does nothing, and esc on the password sends it empty
// (auth.Login's "back") while esc on a visible field only clears it.
func TestDoorForm(t *testing.T) {
	m := doorModel(Options{})
	m = deliver(m, noteMsg("Use your email if your account logs in with email only."))
	m, reply := ask(m, "Newgrounds username or email", false)
	v := plain(m.View().Content)
	for _, want := range []string{"Newgrounds username or email", "email only.",
		"enter continue · ctrl+c quit"} {
		if !strings.Contains(v, want) {
			t.Errorf("identity form lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "esc back") {
		t.Error("the identity field offers esc back, which it cannot do")
	}

	m = typeText(m, "typo")
	m = keyEsc(m)
	if got := m.door.input.Value(); got != "" || len(reply) != 0 {
		t.Errorf("esc on the identity: value %q, answered %v", got, len(reply) != 0)
	}
	m = keyEnterC(typeText(m, "bob"))
	if got := <-reply; got != "bob" {
		t.Errorf("identity answer = %q", got)
	}
	v = plain(m.View().Content)
	if !strings.Contains(v, "signing in…") || strings.Contains(v, "email only") {
		t.Errorf("busy form should say signing in and drop the old help:\n%s", v)
	}
	m = typeText(m, "x")
	if got := m.door.input.Value(); got != "bob" {
		t.Errorf("typing while busy changed the field to %q", got)
	}

	m, reply = ask(m, "Password", true)
	m = keyEnterC(typeText(m, "hunter2"))
	<-reply
	m = deliver(m, noteMsg("These credentials do not match our records."))
	m, reply = ask(m, "Password", true)
	m = typeText(m, "hunter3")
	v = plain(m.View().Content)
	for _, want := range []string{"> bob", "do not match", "•••••••",
		"esc back"} {
		if !strings.Contains(v, want) {
			t.Errorf("retried password form lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "hunter3") {
		t.Error("the password is drawn in the clear")
	}
	m = keyEsc(m)
	if got := <-reply; got != "" {
		t.Errorf("esc on the password sent %q, want empty", got)
	}

	m, _ = ask(m, "Newgrounds username or email [bob]", false)
	if v := plain(m.View().Content); strings.Contains(v, "> bob") {
		t.Errorf("back at the identity still shows the old one above:\n%s", v)
	}
}

// TestDoorQuitAndPaste: ctrl+c at the form quits and the run counts as
// abandoned; a paste lands in the field rather than skipping anything.
func TestDoorQuitAndPaste(t *testing.T) {
	m := doorModel(Options{Splash: splash.DefaultLaser})
	m, _ = ask(m, "Password", true)
	m = deliver(m, tea.PasteMsg{Content: "pasted"})
	if got := m.door.input.Value(); got != "pasted" {
		t.Errorf("paste = %q", got)
	}
	if m.splash == nil {
		t.Error("a paste into the form ended the splash")
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("ctrl+c at the form did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("ctrl+c at the form returned something other than quit")
	}
	if !m.Abandoned() || m.StartErr() != nil {
		t.Errorf("Abandoned = %v, StartErr = %v", m.Abandoned(), m.StartErr())
	}
}

// TestStartOutcomes: a failed start quits with its error for main; a
// started one drops the form, lets the splash count maxSplash from the
// handover, and holds the login's lines until the join.
func TestStartOutcomes(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		m := doorModel(Options{})
		m, _ = ask(m, "Password", true)
		boom := errors.New("too many attempts")
		next, cmd := m.Update(startedMsg{err: boom})
		m = next.(Model)
		if cmd == nil || m.door != nil {
			t.Fatal("a failed start did not quit and drop the form")
		}
		if m.StartErr() != boom || m.Abandoned() {
			t.Errorf("StartErr = %v, Abandoned = %v", m.StartErr(), m.Abandoned())
		}
	})
	t.Run("started", func(t *testing.T) {
		m := doorModel(Options{Splash: splash.DefaultLaser})
		late := 30 * time.Second
		m, _ = frameAt(m, late)
		if m.splash == nil {
			t.Fatal("the splash ended while the run was still starting")
		}
		m, _ = ask(m, "Password", true)
		m = deliver(m, noteMsg("logged in as bob"))
		m = deliver(m, startedMsg{chat: client.New(client.Config{})})
		if m.door != nil || m.Abandoned() {
			t.Fatal("the form outlived the start")
		}
		m, _ = frameAt(m, late+time.Second)
		if m.splash == nil {
			t.Fatal("maxSplash counted from the start, not the handover")
		}
		if v := plain(m.View().Content); !strings.Contains(v, "connecting…") {
			t.Errorf("caption after the handover:\n%s", v)
		}
		if len(rows(m)) != 0 {
			t.Error("the login's lines landed before the join")
		}
		m.handleEvent(client.Event{Msg: client.BackfillDone{}})
		if len(rows(m)) != 1 || rowText(m, 0) != "logged in as bob" {
			t.Errorf("rows after the join = %v", rows(m))
		}
		m, _ = frameAt(m, late+maxSplash+time.Second)
		if m.splash != nil {
			t.Error("the splash held past maxSplash after the handover")
		}
	})
}

// TestDoorWithoutSplash: with the animation off, or a terminal too
// small for it, the form still draws, over the finished wordmark when
// that fits and alone when it does not.
func TestDoorWithoutSplash(t *testing.T) {
	m := doorModel(Options{})
	m, _ = ask(m, "Newgrounds username or email", false)
	if v := plain(m.View().Content); !strings.Contains(v, "█") {
		t.Errorf("no wordmark over the form at 80×30:\n%s", v)
	}
	m = sized(m, 40, 8)
	v := plain(m.View().Content)
	if strings.Contains(v, "█") || !strings.Contains(v, "username") {
		t.Errorf("small terminal should drop the wordmark, keep the form:\n%s", v)
	}
	if n := strings.Count(m.View().Content, "\n"); n != 8-1 {
		t.Errorf("form view has %d lines, want the terminal height", n+1)
	}
}

// TestDoorIdentityCaption: the password field is captioned with the
// account, not with whatever visible field came last. A default
// accepted with a bare enter names the default, and a restart after
// wrong two-factor codes still shows the username, not the code.
func TestDoorIdentityCaption(t *testing.T) {
	m := doorModel(Options{})
	m, reply := ask(m, "Newgrounds username or email", false)
	m = keyEnterC(typeText(m, "bob"))
	<-reply
	m, reply = ask(m, "Password", true)
	m = keyEsc(m) // back
	<-reply
	m, reply = ask(m, "Newgrounds username or email [bob]", false)
	m = keyEnterC(m) // keep the default
	<-reply
	m, reply = ask(m, "Password", true)
	m = keyEnterC(typeText(m, "hunter2"))
	<-reply
	for range 2 {
		m, reply = ask(m, "Code", false)
		m = keyEnterC(typeText(m, "123456"))
		<-reply
	}
	m = deliver(m, noteMsg("Too many wrong codes; starting over from the password."))
	m, _ = ask(m, "Password", true)
	v := plain(m.View().Content)
	if !strings.Contains(v, "> bob") || strings.Contains(v, "123456") {
		t.Errorf("password after a code restart is not captioned with bob:\n%s", v)
	}
	if !strings.Contains(v, "Newgrounds username or email") {
		t.Errorf("caption label missing:\n%s", v)
	}
	if strings.Contains(v, "[bob]") {
		t.Errorf("caption carries the prompt's default marker:\n%s", v)
	}
}

// TestDoorLongPaste: a long pasted password is kept whole; cutting it
// would send a wrong one that counts against the site's limiter.
func TestDoorLongPaste(t *testing.T) {
	m := doorModel(Options{})
	m, reply := ask(m, "Password", true)
	long := strings.Repeat("p", 300)
	m = keyEnterC(deliver(m, tea.PasteMsg{Content: long}))
	if got := <-reply; got != long {
		t.Errorf("sent %d runes, want %d", len(got), len(long))
	}
}

// TestUnshownNotes: the login's lines that never reached the transcript
// are there for main to print when the run ends before the join.
func TestUnshownNotes(t *testing.T) {
	m := doorModel(Options{})
	m = deliver(m, noteMsg("credential stored in /x (0600)"))
	m = deliver(m, startedMsg{chat: client.New(client.Config{})})
	if got := m.Unshown(); len(got) != 1 || got[0] != "credential stored in /x (0600)" {
		t.Errorf("Unshown = %q before the join", got)
	}
	m.handleEvent(client.Event{Msg: client.BackfillDone{}})
	if got := m.Unshown(); len(got) != 0 {
		t.Errorf("Unshown = %q after the join put them in the transcript", got)
	}
}
