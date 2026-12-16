package ui

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/newgrounds-inc/ngchat-cli/internal/auth"
	"github.com/newgrounds-inc/ngchat-cli/internal/client"
	"github.com/newgrounds-inc/ngchat-cli/internal/complete"
	"github.com/newgrounds-inc/ngchat-cli/internal/protocol"
	"github.com/newgrounds-inc/ngchat-cli/internal/render"
	"github.com/newgrounds-inc/ngchat-cli/internal/splash"
	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
	"github.com/newgrounds-inc/ngchat-cli/internal/transcript"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b\]8;;[^\x1b]*\x1b\\`)

func plain(s string) string { return ansi.ReplaceAllString(s, "") }

// newModel builds a Model with no chat client; the tests here never send, and
// the transcript draws nothing until sized so no viewport is needed.
func newModel() Model { return New(nil, Options{Channel: "general"}) }

// rows is what the model's transcript holds.
func rows(m Model) []transcript.Row { return m.tr.Rows() }

// rowText is the plain text of a row: Text for an event, error or
// roster row, the MOTD's HTML converted. How it is drawn is the
// transcript package's to test.
func rowText(m Model, i int) string {
	r := rows(m)[i]
	if r.Kind == transcript.MOTD {
		return plain(render.Text(r.HTML))
	}
	return plain(r.Text)
}

func TestPushMessageClassifiesVariants(t *testing.T) {
	tests := []struct {
		wireName string
		wantKind transcript.Kind
	}{
		{"message", transcript.Chat},
		{"meMessage", transcript.Me},
		{"slapMessage", transcript.Slap},
		{"serverMessage", transcript.Server},
		{"directMessage", transcript.DM},
		{"somethingNew", transcript.Chat}, // unrecognized variants still display
	}

	for _, tc := range tests {
		t.Run(tc.wireName, func(t *testing.T) {
			m := newModel()
			m.pushMessage(protocol.Message{
				Name: tc.wireName, Username: "bob", Message: "hi",
			}, false)
			if len(rows(m)) != 1 {
				t.Fatalf("got %d rows, want 1", len(rows(m)))
			}
			if got := rows(m)[0].Kind; got != tc.wantKind {
				t.Errorf("kind = %d, want %d", got, tc.wantKind)
			}
		})
	}
}

func TestHandleEventGapMarker(t *testing.T) {
	m := newModel()
	m.handleEvent(client.Event{State: client.StateOnline, Gap: true})

	if len(rows(m)) != 1 || rows(m)[0].Kind != transcript.Gap {
		t.Fatalf("expected a gap marker, got %+v", rows(m))
	}
}

func TestHandleEventAuthenticatedSetsSelf(t *testing.T) {
	m := newModel()
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "bob"}})

	if m.self != "bob" {
		t.Errorf("self = %q, want bob", m.self)
	}
	m.handleEvent(client.Event{Msg: client.BackfillDone{}})
	if len(rows(m)) != 0 {
		t.Errorf("an empty MOTD should not push a row: %+v", rows(m))
	}
}

// TestMOTDFollowsBackfill: the banner lands under the replayed history,
// not above it where the backfill would scroll it away.
func TestMOTDFollowsBackfill(t *testing.T) {
	m := newModel()
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "bob",
		MOTD: "Welcome to <b>NG Chat</b>"}})
	if len(rows(m)) != 0 {
		t.Fatalf("MOTD pushed before the backfill: %+v", rows(m))
	}
	m.handleEvent(client.Event{Backfill: true, Msg: protocol.Message{
		Name: "message", Username: "ann", Message: "old"}})
	m.handleEvent(client.Event{Msg: client.BackfillDone{}})
	if len(rows(m)) != 2 {
		t.Fatalf("rows = %d, want history then MOTD", len(rows(m)))
	}
	if r := rows(m)[1]; r.Kind != transcript.MOTD || r.HTML != "Welcome to <b>NG Chat</b>" {
		t.Errorf("MOTD row = %+v", r)
	}
}

// TestUpdateNotice: a newer-release line that arrives before the first
// backfill waits for it and lands under the MOTD; one that arrives
// later lands at once; an empty answer and a reconnect's backfill add
// nothing, and an unchanged MOTD is not repeated.
func TestUpdateNotice(t *testing.T) {
	const line = "ngchat v1.1.0 is out"
	update := func(m Model, msg tea.Msg) Model {
		next, _ := m.Update(msg)
		return next.(Model)
	}
	join := func(m Model) Model {
		m.handleEvent(client.Event{Msg: client.BackfillDone{}})
		return m
	}
	tests := []struct {
		name  string
		steps func(Model) Model
		want  []string
	}{
		{"before join", func(m Model) Model {
			m = update(m, updateMsg(line))
			return join(join(m))
		}, []string{"Welcome", line}},
		{"after join", func(m Model) Model {
			m = join(m)
			return join(update(m, updateMsg(line)))
		}, []string{"Welcome", line}},
		{"none", func(m Model) Model {
			return join(update(m, updateMsg("")))
		}, []string{"Welcome"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newModel()
			m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{
				Username: "bob", MOTD: "Welcome"}})
			m = tt.steps(m)
			var got []string
			for i := range rows(m) {
				got = append(got, rowText(m, i))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("rows = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestMOTDOnlyWhenChanged: a reconnect repeats the MOTD only when the
// server's new Authenticated carries a different one.
func TestMOTDOnlyWhenChanged(t *testing.T) {
	m := newModel()
	session := func(motd string) {
		m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{
			Username: "bob", MOTD: motd}})
		m.handleEvent(client.Event{Msg: client.BackfillDone{}})
	}
	session("Welcome")
	session("Welcome")
	session("Maintenance at 9")
	var got []string
	for i := range rows(m) {
		got = append(got, rowText(m, i))
	}
	if want := []string{"Welcome", "Maintenance at 9"}; !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

// TestReconnectMarks: a reconnect that lost nothing gets a Reconnected
// divider, one that lost messages only the Gap divider, and the first
// subscribe of a run neither.
func TestReconnectMarks(t *testing.T) {
	subscribed := protocol.ServerSubscribedFrame{}
	tests := []struct {
		name   string
		events []client.Event
		want   []transcript.Kind
	}{
		{"first join", []client.Event{
			{State: client.StateOnline, Msg: subscribed},
		}, nil},
		{"first join after a failed dial", []client.Event{
			{State: client.StateReconnecting},
			{State: client.StateOnline, Msg: subscribed},
		}, nil},
		{"blip", []client.Event{
			{State: client.StateOnline, Msg: subscribed},
			{State: client.StateReconnecting},
			{State: client.StateOnline, Msg: subscribed},
		}, []transcript.Kind{transcript.Reconnected}},
		{"gap", []client.Event{
			{State: client.StateOnline, Msg: subscribed},
			{State: client.StateReconnecting},
			{State: client.StateReconnecting},
			{State: client.StateOnline, Msg: subscribed, Gap: true},
		}, []transcript.Kind{transcript.Gap}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newModel()
			for _, e := range tc.events {
				m.handleEvent(e)
			}
			var got []transcript.Kind
			for _, r := range rows(m) {
				got = append(got, r.Kind)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("row kinds = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestTypingIgnoresSelf: the server echoes our own typing events back, and
// showing "you are typing" in the status bar would be noise.
func TestTypingIgnoresSelf(t *testing.T) {
	m := newModel()
	m.self = "me"

	m.handleEvent(client.Event{Msg: protocol.ServerTypingFrame{Username: "me"}})
	m.handleEvent(client.Event{Msg: protocol.ServerTypingFrame{Username: ""}})
	if len(m.typing) != 0 {
		t.Errorf("typing = %v, want empty", m.typing)
	}

	m.handleEvent(client.Event{Msg: protocol.ServerTypingFrame{Username: "bob"}})
	if m.typingNames() != "bob" {
		t.Errorf("typingNames() = %q, want bob", m.typingNames())
	}
}

// TestTypingClearedByMessage stops the indicator the moment the line lands.
func TestTypingClearedByMessage(t *testing.T) {
	m := newModel()
	m.handleEvent(client.Event{Msg: protocol.ServerTypingFrame{Username: "bob"}})
	m.handleEvent(client.Event{Msg: protocol.Message{
		Name: "message", Username: "bob", Message: "hi"}})

	if len(m.typing) != 0 {
		t.Errorf("typing should clear once the message arrives: %v", m.typing)
	}
}

func TestTypingClearedOnLeave(t *testing.T) {
	m := newModel()
	m.handleEvent(client.Event{Msg: protocol.ServerTypingFrame{Username: "bob"}})
	m.handleEvent(client.Event{Msg: protocol.ServerUserLeftFrame{Username: "bob"}})

	if len(m.typing) != 0 {
		t.Errorf("typing should clear when the user leaves: %v", m.typing)
	}
	if len(rows(m)) != 1 || rows(m)[0].Kind != transcript.Left {
		t.Errorf("expected a leave notice, got %+v", rows(m))
	}
}

func TestStateLabel(t *testing.T) {
	tests := []struct {
		name  string
		event client.Event
		want  string
	}{
		{"connecting", client.Event{State: client.StateConnecting},
			"connecting…"},
		{"online", client.Event{State: client.StateOnline}, "online"},
		{"reconnecting", client.Event{State: client.StateReconnecting},
			"reconnecting…"},
		// The raw dial error never reaches the bar; the countdown does,
		// rounded up.
		{"reconnecting with a wait", client.Event{State: client.StateReconnecting,
			Err:     errors.New("dialing ws://127.0.0.1:1: failed to WebSocket dial"),
			RetryIn: 3500 * time.Millisecond}, "reconnecting… retry in 4s"},
		{"stopped", client.Event{State: client.StateStopped}, "disconnected"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newModel()
			m.handleEvent(tc.event)
			if got := m.stateLabel(); got != tc.want {
				t.Errorf("stateLabel() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestTypingExpiry mirrors the one-second tick that ages out stale
// indicators, without waiting four seconds for it.
func TestTypingExpiry(t *testing.T) {
	m := newModel()
	m.typing["bob"] = typingState{"bob", time.Now().Add(-5 * time.Second)}
	m.typing["ann"] = typingState{"ann", time.Now()}

	if _, cmd := m.Update(tickMsg(time.Now())); cmd == nil {
		t.Error("tick should reschedule itself")
	}
	if _, stale := m.typing["bob"]; stale {
		t.Error("a 5s-old typing indicator should have expired")
	}
	if _, fresh := m.typing["ann"]; !fresh {
		t.Error("a fresh typing indicator should survive")
	}
}

// TestSignedOutQuits: a stop caused by auth.ErrSignedOut ends the program
// rather than sitting on a "disconnected" status bar the user cannot act
// on from inside the TUI.
func TestSignedOutQuits(t *testing.T) {
	m := newModel()
	next, cmd := m.Update(client.Event{State: client.StateStopped,
		Err: fmt.Errorf("signed out: %w", auth.ErrSignedOut)})
	if !next.(Model).SignedOut() {
		t.Fatal("SignedOut() = false")
	}
	if cmd == nil {
		t.Fatal("no command returned, want tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("command produced %T, want tea.QuitMsg", cmd())
	}

	// Any other stop keeps the screen up with the reason visible, in
	// the status bar and as a transcript row.
	m = newModel()
	m.handleEvent(client.Event{State: client.StateStopped,
		Err: errors.New("kicked")})
	if m.SignedOut() || m.leaves() {
		t.Error("an unrelated stop must not leave the TUI")
	}
	if plain(m.stateLabel()) != "disconnected: kicked" {
		t.Errorf("status = %q", m.stateLabel())
	}
	if len(rows(m)) != 1 || rowText(m, 0) != "disconnected: kicked" {
		t.Errorf("transcript rows = %+v, want the stop reason", rows(m))
	}
}

// TestAccessDeniedQuitsWithNotice: the server's entry-gate HTML is
// rendered for main to print, and the TUI leaves like a signed-out run.
func TestAccessDeniedQuitsWithNotice(t *testing.T) {
	m := newModel()
	next, cmd := m.Update(client.Event{State: client.StateStopped,
		Err: fmt.Errorf("access denied: %w", &client.AccessDenied{
			Message: `NG Chat is a <a href="https://www.newgrounds.com/supporter">supporter only</a> feature, sorry 😕.`})})
	got := plain(next.(Model).Denied())
	want := "NG Chat is a supporter only feature, sorry 😕."
	if got != want {
		t.Errorf("Denied() = %q, want %q", got, want)
	}
	if cmd == nil {
		t.Fatal("no command returned, want tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("command produced %T, want tea.QuitMsg", cmd())
	}
}

// TestStatusBarStaysOneLine: a long reason must truncate, never wrap the
// bar into the viewport's rows.
func TestStatusBarStaysOneLine(t *testing.T) {
	m := newModel()
	m.layout(40, 8)
	m.handleEvent(client.Event{State: client.StateReconnecting,
		Err: errors.New(strings.Repeat("long reason ", 20))})
	first := strings.SplitN(m.View().Content, "\n", 2)[0]
	if lipgloss.Width(first) > 40 {
		t.Errorf("status bar is %d cells wide, want ≤ 40", lipgloss.Width(first))
	}
	if lines := strings.Count(m.View().Content, "\n"); lines != 8-1 {
		t.Errorf("view has %d lines, want exactly the terminal height", lines+1)
	}
}

func joined(id int64, name string, mod bool) client.Event {
	return client.Event{Msg: protocol.ServerUserJoinedFrame{UserID: id, Username: name,
		IsChatMod: mod, ServerTime: 1}}
}

// TestRosterFollowsPresence: Subscribed seeds the list, joins and leaves
// patch it, userUpdated patches silently, and away flags the entry.
func TestRosterFollowsPresence(t *testing.T) {
	m := newModel()
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "ann"}, {UserID: 2, Username: "bob", IsChatMod: true},
	}}})
	if len(m.users) != 2 {
		t.Fatalf("users after subscribe = %d, want 2", len(m.users))
	}
	m.handleEvent(joined(3, "carol", false))
	m.handleEvent(client.Event{Msg: protocol.ServerUserLeftFrame{UserID: 1, Username: "ann"}})
	n := len(rows(m))
	m.handleEvent(client.Event{Msg: protocol.ServerUserUpdatedFrame{UserID: 3, Username: "carol",
		IsChatMod: true}})
	if len(rows(m)) != n {
		t.Errorf("userUpdated pushed a row; it must be silent")
	}
	if !m.users[3].IsChatMod {
		t.Error("userUpdated did not patch the roster")
	}
	m.handleEvent(client.Event{Msg: protocol.ServerAwayFrame{UserID: 2, Username: "bob",
		IsAway: new(true), AwayMessage: "bob has stepped away from chat: <i>lunch</i>",
		ServerTime: 2}})
	if !m.users[2].IsAway || !strings.HasSuffix(m.users[2].AwayMessage, "<i>lunch</i>") {
		t.Errorf("away did not patch bob: %+v", m.users[2])
	}
	last := rowText(m, len(rows(m))-1)
	if last != "bob has stepped away from chat: lunch" {
		t.Errorf("away row = %q", last)
	}
	m.handleEvent(client.Event{Msg: protocol.ServerAwayFrame{UserID: 2, Username: "bob"}})
	if m.users[2].IsAway {
		t.Error("coming back did not clear the away flag")
	}
	if last := rowText(m, len(rows(m))-1); last != "bob is back." {
		t.Errorf("back row = %q", last)
	}
	// A fresh subscribe (reconnect) replaces the roster wholesale.
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 9, Username: "zed"}}}})
	if len(m.users) != 1 || m.users[9].Username != "zed" {
		t.Errorf("reconnect roster = %+v", m.users)
	}
}

// TestBackfilledAwayIsHistoryOnly: a stored away row comes back with its
// text in message and no isAway, so it is shown but never touches the
// roster, which the subscribe already set to the current state. A row for
// someone no longer here must not add them either.
func TestBackfilledAwayIsHistoryOnly(t *testing.T) {
	m := newModel()
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 2, Username: "bob", IsAway: true, AwayMessage: "lunch"}}}})
	tests := []struct {
		name  string
		frame protocol.ServerAwayFrame
		want  string
	}{
		{"roster member", protocol.ServerAwayFrame{UserID: 2, Username: "bob",
			Message: "bob has stepped away from chat: <i>lunch</i>", ServerTime: 2000},
			"bob has stepped away from chat: lunch"},
		{"departed user", protocol.ServerAwayFrame{UserID: 7, Username: "eve",
			Message: "eve is back.", ServerTime: 3000},
			"eve is back."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m.handleEvent(client.Event{Msg: tc.frame, Backfill: true})
			if got := rowText(m, len(rows(m))-1); got != tc.want {
				t.Errorf("row = %q, want %q", got, tc.want)
			}
			if len(m.users) != 1 || !m.users[2].IsAway || m.users[2].AwayMessage != "lunch" {
				t.Errorf("backfill changed the roster: %+v", m.users)
			}
		})
	}
}

func TestWhoListsSortedWithMarks(t *testing.T) {
	m := newModel()
	m.pushWho()
	if got := rowText(m, 0); got != "no user list yet" || rows(m)[0].Kind != transcript.Event {
		t.Errorf("empty who = %q (kind %d)", got, rows(m)[0].Kind)
	}
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "Zed"},
		{UserID: 2, Username: "ann", IsChatMod: true},
		{UserID: 3, Username: "bob", IsAway: true, AwayMessage: "<b>brb</b>"},
		{UserID: 4, Username: "cy", IsAway: true},
	}}})
	want := "4 users: @ann, bob (away: brb), cy (away), Zed"
	if got := plain(m.whoText()); got != want {
		t.Errorf("who = %q, want %q", got, want)
	}
	if !isWho("/WHO") || isWho("/whois bob") || isWho("who") {
		t.Error("isWho should match exactly /who, case-insensitively")
	}
}

func TestStatusBarCountsUsers(t *testing.T) {
	m := newModel()
	m.layout(80, 24)
	m.handleEvent(client.Event{State: client.StateOnline,
		Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{{UserID: 1, Username: "ann"}}}})
	if v := plain(m.View().Content); !strings.Contains(v, "1 user") || strings.Contains(v, "1 users") {
		t.Errorf("view = %q, want a singular user count", v)
	}
	m.handleEvent(joined(2, "bob", false))
	if v := plain(m.View().Content); !strings.Contains(v, "2 users") {
		t.Errorf("view = %q, want 2 users", v)
	}
}

// TestMentionRingsBell: a live mention or DM to self rings once and is
// highlighted; a backfilled one is highlighted but silent, self never
// counts, and -quiet silences everything.
func TestMentionRingsBell(t *testing.T) {
	m := newModel()
	m.self = "Me"
	var bell bytes.Buffer
	m.bell = &bell

	// The wire shape: lowercased, "@" kept (server url-processor.ts).
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "message",
		Username: "bob", Message: "hi", Mentions: []string{"@me"}}})
	if bell.String() != "\a" {
		t.Errorf("bell = %q, want one BEL for a mention", bell.String())
	}
	if !rows(m)[0].Mention {
		t.Error("mention row not flagged")
	}
	bell.Reset()
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "directMessage",
		Username: "bob", Message: "psst"}})
	if bell.String() != "\a" {
		t.Errorf("bell = %q, want one BEL for a DM", bell.String())
	}
	bell.Reset()
	m.handleEvent(client.Event{Backfill: true, Msg: protocol.Message{Name: "message",
		Username: "bob", Message: "old", Mentions: []string{"@me"}}})
	if bell.Len() != 0 {
		t.Error("a backfilled mention must not ring")
	}
	if !rows(m)[2].Mention {
		t.Error("a backfilled mention should still be highlighted")
	}
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "directMessage",
		Username: "Me", Message: "echo of my own dm"}})
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "message",
		Username: "bob", Message: "unrelated", Mentions: []string{"@!me", "@meh"}}})
	if bell.Len() != 0 || rows(m)[3].Mention || rows(m)[4].Mention {
		t.Error("self echo, group mentions and other names must neither ring nor highlight")
	}

	m.quiet = true
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "directMessage",
		Username: "bob", Message: "psst"}})
	if bell.Len() != 0 {
		t.Error("-quiet must silence the bell")
	}
	if !rows(m)[5].Mention {
		t.Error("-quiet must keep the highlight")
	}
}

// TestTimestampToggle: ctrl+t drives the transcript's timestamp option.
func TestTimestampToggle(t *testing.T) {
	m := sized(newModel(), 80, 24)
	at := time.Date(2026, 9, 2, 13, 5, 0, 0, time.Local)
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "message",
		Username: "bob", Message: "hi", ServerTime: at.UnixMilli()}})
	if v := plain(m.content()); !strings.Contains(v, "bob │ hi") || strings.Contains(v, "13:05") {
		t.Errorf("screen without times = %q", v)
	}
	m = press(m, tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	if v := plain(m.content()); !strings.Contains(v, "13:05  bob │ hi") {
		t.Errorf("screen with times = %q", v)
	}
}

// TestShowTimesOption: Options.ShowTimes (NGCHAT_TIMES) starts with
// times on, and ctrl+t still turns them off.
func TestShowTimesOption(t *testing.T) {
	m := sized(New(nil, Options{Channel: "general", ShowTimes: true}), 80, 24)
	at := time.Date(2026, 9, 2, 13, 5, 0, 0, time.Local)
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "message",
		Username: "bob", Message: "hi", ServerTime: at.UnixMilli()}})
	if v := plain(m.content()); !strings.Contains(v, "13:05  bob │ hi") {
		t.Errorf("screen at launch = %q, want times", v)
	}
	m = press(m, tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	if v := plain(m.content()); strings.Contains(v, "13:05") {
		t.Errorf("screen after ctrl+t = %q, want no times", v)
	}
}

// TestSpoilerToggle: ctrl+s drives the transcript's reveal option.
func TestSpoilerToggle(t *testing.T) {
	m := sized(newModel(), 80, 24)
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "message",
		Username: "bob", Message: "the butler did it", IsSpoiler: true}})
	if v := plain(m.content()); strings.Contains(v, "butler") {
		t.Errorf("spoiler text leaked while hidden: %q", v)
	}
	m = press(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if v := plain(m.content()); !strings.Contains(v, "the butler did it") {
		t.Errorf("screen after ctrl+s = %q", v)
	}
}

// TestArrowsScrollByLine: up and down move the transcript one line,
// which is also what the mouse wheel sends in the alternate screen
// (terminals translate it to arrow keys when the app does not capture
// the mouse). Down at the bottom resumes following.
func TestArrowsScrollByLine(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	for i := 0; i < 60; i++ {
		m.pushEvent(fmt.Sprint(i), 0)
	}
	bottom := m.tr.YOffset()
	m = press(m, tea.KeyPressMsg{Code: tea.KeyUp})
	m = press(m, tea.KeyPressMsg{Code: tea.KeyUp})
	if got := m.tr.YOffset(); got != bottom-2 || m.tr.Following() {
		t.Fatalf("after two ups offset = %d (following %v), want %d",
			got, m.tr.Following(), bottom-2)
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = press(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if !m.tr.Following() {
		t.Error("scrolling back down to the bottom did not resume following")
	}
	if m.input.Value() != "" {
		t.Errorf("arrows changed the draft: %q", m.input.Value())
	}
}

// TestTypingResumesFollowing: typing into the composer while scrolled
// up jumps to the bottom, as does sending; moving the cursor alone
// does not, and the transcript rows themselves never do.
func TestTypingResumesFollowing(t *testing.T) {
	m, conn := completionModel()
	m = sized(m, 80, 24)
	for i := 0; i < 60; i++ {
		m.pushEvent(fmt.Sprint(i), 0)
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	m.pushEvent("later", 0)
	if m.tr.Following() {
		t.Fatal("a new row yanked the scrolled-up reader")
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.tr.Following() {
		t.Error("a cursor move resumed following")
	}
	m = typeText(m, "h")
	if !m.tr.Following() {
		t.Error("typing did not resume following")
	}

	m = typeText(m, "i")
	m = press(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	m = keyEnterC(m)
	if !m.tr.Following() {
		t.Error("sending did not resume following")
	}
	if !slices.Equal(conn.sent, []string{"hi"}) {
		t.Errorf("sent = %q, want [hi]", conn.sent)
	}
}

// TestScrolledUpBanner: the help row turns into the web client's
// "more messages below" control while the reader is scrolled up, and
// end jumps back. At the bottom end still belongs to the composer.
func TestScrolledUpBanner(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	for i := 0; i < 60; i++ {
		m.pushEvent(fmt.Sprint(i), 0)
	}
	lastRow := func(m Model) string {
		rows := strings.Split(plain(m.content()), "\n")
		return rows[len(rows)-1]
	}
	if !strings.Contains(lastRow(m), "enter send") {
		t.Fatalf("help row at the bottom = %q", lastRow(m))
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if !strings.Contains(lastRow(m), "more messages below") {
		t.Errorf("help row while scrolled up = %q", lastRow(m))
	}
	if rows := strings.Count(m.content(), "\n") + 1; rows != 24 {
		t.Errorf("screen is %d rows with the banner, want 24", rows)
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	if !m.tr.Following() {
		t.Error("end did not jump to the bottom")
	}
	if !strings.Contains(lastRow(m), "enter send") {
		t.Errorf("help row after the jump = %q", lastRow(m))
	}

	m = typeText(m, "ab")
	m = press(m, tea.KeyPressMsg{Code: tea.KeyHome})
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	if got := m.input.Position(); got != 2 {
		t.Errorf("end at the bottom moved the cursor to %d, want 2 (end of line)", got)
	}
}

// TestEscDoesNotQuit: esc used to end the program, which is far too easy
// to hit by reflex from a modal editor.
func TestEscDoesNotQuit(t *testing.T) {
	m := newModel()
	if _, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Error("esc produced tea.Quit")
		}
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c should still quit")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Error("ctrl+c did not produce tea.Quit")
	}
}

// quits reports whether the key leaves the program, and the model after.
func quits(m Model, msg tea.KeyPressMsg) (Model, bool) {
	next, cmd := m.Update(msg)
	if cmd == nil {
		return next.(Model), false
	}
	_, quit := cmd().(tea.QuitMsg)
	return next.(Model), quit
}

// TestLocalQuit: /quit and ctrl+d on an empty draft leave without a
// word to the server; ctrl+d mid-draft is delete, never a lost message.
func TestLocalQuit(t *testing.T) {
	ctrlD := tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	tests := []struct {
		name  string
		draft string
		key   tea.KeyPressMsg
		quit  bool
	}{
		{"/quit", "/quit", enter, true},
		{"/QUIT any case", "/QUIT", enter, true},
		{"/quit with text is chat", "/quit now", enter, false},
		{"ctrl+d on empty draft", "", ctrlD, true},
		{"ctrl+d with a draft", "hi", ctrlD, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, conn := completionModel()
			m = sized(m, 80, 24)
			m = typeText(m, tt.draft)
			m, quit := quits(m, tt.key)
			if quit != tt.quit {
				t.Errorf("quit = %v, want %v", quit, tt.quit)
			}
			if tt.quit && len(conn.sent) != 0 {
				t.Errorf("sent %q on the way out; /quit is local", conn.sent)
			}
			if tt.key == ctrlD && !tt.quit && m.input.Value() != tt.draft {
				t.Errorf("ctrl+d changed the draft to %q", m.input.Value())
			}
		})
	}
}

// TestHomeJumpsToOldest: with no draft, home mirrors end and goes to the
// top of the backfill buffer; with one, it is the cursor key.
func TestHomeJumpsToOldest(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	for i := 0; i < 60; i++ {
		m.pushEvent(fmt.Sprint(i), 0)
	}
	m = typeText(m, "ab")
	m = press(m, tea.KeyPressMsg{Code: tea.KeyHome})
	if !m.tr.Following() || m.input.Position() != 0 {
		t.Errorf("home with a draft: following %v, cursor %d; want the "+
			"cursor at 0 and the transcript left alone",
			m.tr.Following(), m.input.Position())
	}
	m.input.Reset()
	m = press(m, tea.KeyPressMsg{Code: tea.KeyHome})
	if got := m.tr.YOffset(); got != 0 {
		t.Errorf("home on an empty draft left offset %d, want 0", got)
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	if !m.tr.Following() {
		t.Error("end did not come back from the oldest row")
	}
}

// TestHelpRowDropsWholeHints: a narrow terminal loses the lowest-ranked
// hints whole, so quitting is the last one standing, never half a word,
// and the key card that names the dropped ones outlasts the rest.
func TestHelpRowDropsWholeHints(t *testing.T) {
	tests := []struct {
		width int
		want  string
	}{
		{200, " enter send · tab complete · /who · pgup/pgdn scroll · " +
			"ctrl+s spoilers · ctrl+t times · ctrl+r roster · /keys · ctrl+c quit"},
		{80, " enter send · tab complete · /who · pgup/pgdn scroll · /keys · ctrl+c quit"},
		{60, " enter send · tab complete · /keys · ctrl+c quit"},
		{30, " /keys · ctrl+c quit"},
		{12, " ctrl+c quit"},
		{8, " ctrl+c…"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.width), func(t *testing.T) {
			if got := fitHints(hints, tt.width); got != tt.want {
				t.Errorf("fitHints(%d) = %q, want %q", tt.width, got, tt.want)
			}
		})
	}
}

// TestStatusBarNamesSelf: once signed in, the bar says who as, after the
// connection state so a narrow bar never cuts a reconnect countdown for
// it.
func TestStatusBarNamesSelf(t *testing.T) {
	m := newModel()
	m.layout(80, 24)
	bar := func() string {
		return strings.TrimSpace(strings.SplitN(plain(m.View().Content), "\n", 2)[0])
	}
	if got := bar(); !strings.HasPrefix(got, "#general · ") {
		t.Errorf("bar before Authenticated = %q", got)
	}
	m.handleEvent(client.Event{State: client.StateOnline,
		Msg: protocol.ServerAuthenticatedFrame{Username: "bob"}})
	if got := bar(); !strings.HasPrefix(got, "#general · online · as bob") {
		t.Errorf("bar = %q, want the name after the state", got)
	}
}

// TestNoticesShownOncePerRun: the server resends its whole away-inbox on
// every subscribe, so only the first one replays it, newest maxNotices
// rows, oldest first.
func TestNoticesShownOncePerRun(t *testing.T) {
	m := newModel()
	var notes []protocol.ServerSubscribedFrameNotificationsItem
	for i := 0; i < maxNotices+5; i++ {
		notes = append(notes, protocol.ServerSubscribedFrameNotificationsItem{
			Username: "ann", MessageType: "message",
			Message: fmt.Sprintf("n%d", i), ServerTime: int64(1000 - i)})
	}
	notes[0].MessageType = "modDirectMessage"
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{Notifications: notes}})
	if len(rows(m)) != maxNotices {
		t.Fatalf("rows = %d, want %d", len(rows(m)), maxNotices)
	}
	first := rowText(m, 0)
	last := rowText(m, maxNotices-1)
	if first != "while you were away · ann: n9" {
		t.Errorf("first row = %q, want the oldest of the newest ten", first)
	}
	if last != "while you were away · [DM] ann: n0" {
		t.Errorf("last row = %q", last)
	}
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{Notifications: notes}})
	if len(rows(m)) != maxNotices {
		t.Errorf("a reconnect replayed the inbox again: %d rows", len(rows(m)))
	}
}

// TestNetworkTextCannotDriveTheTerminal: close reasons, server
// messages and the names in event rows bypass the HTML renderer, so
// the model strips controls before they reach a row's Text; the
// transcript package covers the fields it sanitizes itself.
func TestNetworkTextCannotDriveTheTerminal(t *testing.T) {
	const evil = "bob\x1b[2J\x1b]52;c;xxx\x07\nmallory"
	m := sized(newModel(), 200, 40)
	m.handleEvent(client.Event{State: client.StateOnline,
		Msg: protocol.ServerUserJoinedFrame{UserID: 1, Username: evil}})
	m.handleEvent(client.Event{State: client.StateOnline,
		Msg: protocol.Message{Name: "message", ID: ptr(int64(1)),
			Username: evil, Message: "hi"}})
	m.handleEvent(client.Event{State: client.StateOnline,
		Msg: protocol.Message{Name: "meMessage", ID: ptr(int64(2)),
			Username: evil, Message: "waves"}})
	m.handleEvent(client.Event{State: client.StateOnline,
		Msg: protocol.Message{Name: "slapMessage", ID: ptr(int64(3)),
			Username: evil, Message: "slaps"}})
	m.handleEvent(client.Event{State: client.StateOnline,
		Msg: protocol.ServerErrorFrame{Message: evil}})
	m.handleEvent(client.Event{State: client.StateOnline,
		Msg: protocol.ServerAwayFrame{UserID: 1, Username: evil, IsAway: new(true)}})
	if len(rows(m)) != 6 {
		t.Fatalf("got %d rows, want 6", len(rows(m)))
	}
	for i, r := range rows(m) {
		if p := plain(r.Text); strings.ContainsAny(p, "\x1b\x07\n") {
			t.Errorf("row %d text %q carries a control or a forged line", i, r.Text)
		}
	}
	if v := plain(m.tr.View()); strings.ContainsAny(v, "\x1b\x07") {
		t.Errorf("the drawn transcript carries a control: %q", v)
	}
	if v := plain(m.View().Content); strings.ContainsAny(v, "\x1b\x07") {
		t.Errorf("the drawn screen carries a control: %q", v)
	}
	m.handleEvent(client.Event{State: client.StateStopped,
		Err: errors.New(evil)})
	if got := plain(m.stateLabel()); strings.ContainsAny(got, "\x1b\x07\n") {
		t.Errorf("status %q carries a control", got)
	}
	if got := plain(m.whoText()); strings.ContainsAny(got, "\x1b\x07\n") {
		t.Errorf("who %q carries a control", got)
	}
}

func ptr[T any](v T) *T { return &v }

func splashModel() Model {
	return New(nil, Options{Channel: "general", Splash: splash.DefaultLaser})
}

// frameAt drives the splash clock to d after its start.
func frameAt(m Model, d time.Duration) (Model, tea.Cmd) {
	next, cmd := m.Update(frameMsg(m.splash.start.Add(d)))
	return next.(Model), cmd
}

func sized(m Model, w, h int) Model {
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Model)
}

func TestNoSplashByDefault(t *testing.T) {
	if newModel().splash != nil {
		t.Fatal("a nil Splash option still built a splash")
	}
}

// TestSplashPlaysUntilOnline: the finished animation holds for the
// client, then hands over to the chat screen and stops scheduling
// frames.
func TestSplashPlaysUntilOnline(t *testing.T) {
	m := sized(splashModel(), 80, 24)
	if m.splash == nil || !m.splash.fits {
		t.Fatal("splash did not fit an 80×24 terminal")
	}
	v := m.View().Content
	if n := strings.Count(v, "\n"); n != 24-1 {
		t.Errorf("splash view has %d lines, want the terminal height", n+1)
	}
	for _, want := range []string{"any key to skip", "connecting…", "█"} {
		if !strings.Contains(plain(v), want) {
			t.Errorf("splash view lacks %q", want)
		}
	}
	if strings.Contains(plain(v), "#general") {
		t.Error("chat status bar shows during the splash")
	}

	m, cmd := frameAt(m, 100*time.Millisecond)
	if m.splash == nil || cmd == nil {
		t.Fatal("splash ended early or stopped scheduling frames")
	}
	m, _ = frameAt(m, splash.DefaultLaser.Duration())
	if m.splash == nil {
		t.Fatal("splash ended before the client was online")
	}
	m.handleEvent(client.Event{State: client.StateOnline})
	m, cmd = frameAt(m, splash.DefaultLaser.Duration()+frameRate)
	if m.splash != nil {
		t.Fatal("splash still up with the animation done and the client online")
	}
	if cmd != nil {
		t.Error("a frame was scheduled after the splash ended")
	}
	if !strings.Contains(plain(m.View().Content), "#general") {
		t.Error("chat screen did not take over after the splash")
	}
}

func TestSplashHoldsAtMostMaxSplash(t *testing.T) {
	m := sized(splashModel(), 80, 24)
	m, _ = frameAt(m, maxSplash-frameRate)
	if m.splash == nil {
		t.Fatal("splash gave up before maxSplash while still connecting")
	}
	m, _ = frameAt(m, maxSplash)
	if m.splash != nil {
		t.Fatal("splash held past maxSplash while still connecting")
	}
}

// TestSplashSkipsOnKey: a key ends the splash and is spent doing so;
// ctrl+c still quits outright.
func TestSplashSkipsOnKey(t *testing.T) {
	m := sized(splashModel(), 80, 24)
	next, _ := m.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	m = next.(Model)
	if m.splash != nil {
		t.Fatal("a key did not skip the splash")
	}
	if m.input.Value() != "" {
		t.Errorf("the skip key reached the input: %q", m.input.Value())
	}

	m = sized(splashModel(), 80, 24)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c during the splash produced no command")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Error("ctrl+c during the splash did not quit")
	}
}

// TestSplashSkippedWhenTooSmall: below the wordmark's scale-1 size the
// chat screen shows at once rather than a clipped logo.
func TestSplashSkippedWhenTooSmall(t *testing.T) {
	m := sized(splashModel(), 30, 10)
	if m.splash != nil {
		t.Fatal("splash kept on a 30×10 terminal")
	}
	if !strings.Contains(plain(m.View().Content), "#general") {
		t.Error("chat screen not shown after the splash was skipped")
	}
}

// TestStylesFollowTheme: the status bar carries the theme's primary
// color, which is the whole point of the theme seam. Classic's orange
// is distinct from the default's, so a default leaking through fails.
func TestStylesFollowTheme(t *testing.T) {
	classic, _ := theme.Lookup("classic")
	m := New(nil, Options{Channel: "general", Theme: classic})
	m.layout(40, 8)
	first := strings.SplitN(m.View().Content, "\n", 2)[0]
	if !strings.Contains(first, "38;2;235;117;34") {
		t.Errorf("status bar does not carry classic primary #eb7522: %q", first)
	}
}

// TestLightBackgroundSwapsTheme: the light theme takes over only when
// the terminal reports a light background, and only when one was
// offered. Classic stands in for a light theme: its primary is what
// tells the swap happened.
func TestLightBackgroundSwapsTheme(t *testing.T) {
	classic, _ := theme.Lookup("classic")
	white := tea.BackgroundColorMsg{Color: color.White}
	black := tea.BackgroundColorMsg{Color: color.Black}
	tests := []struct {
		name  string
		light theme.Theme
		bg    tea.BackgroundColorMsg
		want  string
	}{
		{"light terminal swaps", classic, white, "38;2;235;117;34"},
		{"dark terminal keeps", classic, black, "38;2;247;157;52"},
		{"no light theme keeps", theme.Theme{}, white, "38;2;247;157;52"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(nil, Options{Channel: "general", LightTheme: tt.light})
			m.layout(40, 8)
			next, _ := m.Update(tt.bg)
			first := strings.SplitN(next.(Model).View().Content, "\n", 2)[0]
			if !strings.Contains(first, tt.want) {
				t.Errorf("status bar lacks %s: %q", tt.want, first)
			}
		})
	}
}

// TestInputFollowsTheme: the prompt is drawn in the theme's body text,
// not bubbles' slot 7, and follows a light swap.
func TestInputFollowsTheme(t *testing.T) {
	m := New(nil, Options{Channel: "general",
		LightTheme: theme.DefaultLight()})
	m.layout(40, 8)
	if v := m.input.View(); !strings.Contains(v, "38;2;220;214;210") {
		t.Errorf("prompt not in ngchat BaseContent #dcd6d2: %q", v)
	}
	next, _ := m.Update(tea.BackgroundColorMsg{Color: color.White})
	if v := next.(Model).input.View(); !strings.Contains(v, "38;2;42;33;26") {
		t.Errorf("prompt not in ngchat-light BaseContent #2a211a: %q", v)
	}
}

// TestSplashCaptionStaysOneLine: a long retry reason under the wordmark
// must truncate, never wrap the block taller than the terminal.
func TestSplashCaptionStaysOneLine(t *testing.T) {
	m := sized(splashModel(), 40, 8)
	if m.splash == nil {
		t.Fatal("splash did not fit a 40×8 terminal")
	}
	m.handleEvent(client.Event{State: client.StateReconnecting,
		Err: errors.New(strings.Repeat("no such host ", 10))})
	v := m.View().Content
	if n := strings.Count(v, "\n"); n != 8-1 {
		t.Errorf("splash view has %d lines, want exactly the terminal height", n+1)
	}
	if !strings.Contains(plain(v), "any key to skip") {
		t.Error("the skip hint was pushed off the screen")
	}
}

// completionTrigger is the same @ mention regex complete's own stub in
// internal/complete/complete_test.go ports from upstream's
// regexes.test.ts; it is redefined here rather than exported because
// production sources do not exist until phase 1.
var completionTrigger = regexp.MustCompile(`\B@([a-zA-Z0-9-!*]*)$`)

var stubNames = []string{"alice", "alicia", "bob", "carol", "dave", "erin", "frank"}

// stubMentionSource is the fixed-list @ source the UI tests inject in
// place of the roster phase 1 will wire in.
type stubMentionSource struct{ names []string }

func (stubMentionSource) Name() string { return "stub" }

func (stubMentionSource) Match(line string, cursor int) (int, string, bool) {
	if cursor < 0 {
		cursor = 0
	} else if cursor > len(line) {
		cursor = len(line)
	}
	head := line[:cursor]
	loc := completionTrigger.FindStringSubmatchIndex(head)
	if loc == nil {
		return 0, "", false
	}
	return loc[0], head[loc[2]:loc[3]], true
}

func (s stubMentionSource) Candidates(term string) []complete.Candidate {
	names := complete.Rank(term, s.names, func(n string) string { return n })
	out := make([]complete.Candidate, len(names))
	for i, n := range names {
		out[i] = complete.Candidate{Insert: "@" + n + " ", Label: n}
	}
	return out
}

// fakeConn records what the completion tests send, standing in for a
// real *client.Client without a socket.
type fakeConn struct {
	deleted       []int64
	typingNotices int
	sent          []string
	err           error
}

func TestDeletionWhileAway(t *testing.T) {
	m := newModel()
	m.self = "bob"
	m.quiet = true
	m.awaySince = time.Now()
	id := int64(42)
	m.pushMessage(protocol.Message{Name: "message", ID: &id, Username: "eve",
		Mentions: []string{"@bob"}}, false)
	m.pushMessage(protocol.Message{Name: "meMessage", Username: "ann"}, false)
	m.pushMessage(protocol.Message{Name: "directMessage", Username: "eve"}, false)
	m.handleEvent(client.Event{Msg: client.Deletions{IDs: []int64{id}}})
	if m.unread != 2 || m.mentions != 1 {
		t.Fatalf("after deletion: %d unread, %d mentions", m.unread, m.mentions)
	}
	m.handleEvent(client.Event{Msg: client.Deletions{Reset: true}})
	if m.unread != 1 || m.mentions != 1 || len(rows(m)) != 2 || rows(m)[1].Kind != transcript.DM {
		t.Fatalf("after reset: %d unread, %d mentions, rows %v", m.unread, m.mentions, rows(m))
	}
}

func TestDeleteEndsRecall(t *testing.T) {
	m := sized(newModel(), 80, 24)
	conn := &fakeConn{}
	m.conn = conn
	m.isChatMod = true
	id := int64(42)
	m.pushMessage(protocol.Message{Name: "message", ID: &id, Message: "target"}, true)
	m = keyEnterC(typeText(m, "hello"))
	m = press(press(m, ctrl('p')), ctrl('u'))
	m = keyEnterC(typeText(m, "/delete #42"))
	m = press(m, ctrl('p'))
	if !slices.Equal(conn.deleted, []int64{id}) || m.input.Value() != "hello" {
		t.Fatalf("deleted %v, recalled %q", conn.deleted, m.input.Value())
	}
}

func TestDeleteCommand(t *testing.T) {
	m := sized(newModel(), 80, 24)
	conn := &fakeConn{}
	m.conn = conn
	id := int64(42)
	m.pushMessage(protocol.Message{Name: "message", ID: &id, Message: "target"}, true)
	m.pushNotices([]protocol.ServerSubscribedFrameNotificationsItem{
		{SourceMessageID: &id, Message: "target"},
		{ID: &id, MessageType: "directMessage", Message: "keep"},
	})
	send := func(s string) {
		m.input.SetValue(s)
		m = keyEnterC(m)
	}
	send("/delete 42")
	m.handleEvent(client.Event{Msg: protocol.ServerRevalidatedFrame{IsAdmin: true}})
	for _, s := range []string{"/delete 0", "/delete -1", "/delete 4294967296", "/delete 41", "/delete 42 extra"} {
		send(s)
	}
	send("/DELETE #42")
	if len(conn.sent) != 0 || !slices.Equal(conn.deleted, []int64{42}) {
		t.Fatalf("sent %v, deleted %v", conn.sent, conn.deleted)
	}
	send("/delete")
	if !m.tr.Options().ShowIDs {
		t.Fatal("admin could not show IDs")
	}
	m.handleEvent(client.Event{Msg: protocol.ServerRevalidatedFrame{}})
	if m.tr.Options().ShowIDs {
		t.Fatal("IDs still visible after demotion")
	}
	m.handleEvent(client.Event{Msg: client.Deletions{IDs: []int64{id}}})
	if view := plain(m.tr.View()); strings.Contains(view, "target") || !strings.Contains(view, "keep") {
		t.Fatalf("wrong rows removed: %s", view)
	}
}

func (f *fakeConn) SendChat(text string) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, text)
	return nil
}

func (f *fakeConn) SendTyping() { f.typingNotices++ }

func (f *fakeConn) DeleteMessage(id int64) error {
	f.deleted = append(f.deleted, id)
	return f.err
}

// completionModel builds a model wired with the stub mention source and
// a fakeConn in place of the network, so completion tests can drive
// Update without a chat client.
func completionModel() (Model, *fakeConn) {
	m := newModel()
	m.sources = []complete.Source{stubMentionSource{names: stubNames}}
	conn := &fakeConn{}
	m.conn = conn
	return m, conn
}

// press feeds one key through Update and returns the resulting model,
// so a test reads as a sequence of key presses.
func press(m Model, msg tea.KeyPressMsg) Model {
	next, _ := m.Update(msg)
	return next.(Model)
}

// typeText feeds each rune of s through Update as its own keypress, the
// way a real terminal delivers typing one character at a time.
func typeText(m Model, s string) Model {
	for _, r := range s {
		m = press(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

// TestPasteInsertsIntoInput covers bracketed paste: Bubble Tea v2
// delivers it as one tea.PasteMsg, not keypresses, and it was once
// dropped on the floor. A multi-line paste collapses to one line and
// sends nothing until enter.
func TestPasteInsertsIntoInput(t *testing.T) {
	m, conn := completionModel()
	m = typeText(m, "a ")
	next, _ := m.Update(tea.PasteMsg{Content: "hi 👋 日本語\nsecond"})
	m = next.(Model)

	if got, want := m.input.Value(), "a hi 👋 日本語 second"; got != want {
		t.Errorf("input = %q, want %q", got, want)
	}
	if len(conn.sent) != 0 {
		t.Errorf("a paste sent %q; only enter sends", conn.sent)
	}
	if conn.typingNotices == 0 {
		t.Error("a paste should announce typing like a keypress does")
	}
}

// TestPasteOverLimitRefused: a paste that would not fit under the
// message limit is refused with an error row, never cut short into a
// draft the user did not write.
func TestPasteOverLimitRefused(t *testing.T) {
	m, _ := completionModel()
	m = typeText(m, "ab")
	paste := strings.Repeat("x", maxMessageLength-3) + "TAIL"
	next, _ := m.Update(tea.PasteMsg{Content: paste})
	m = next.(Model)

	if got := m.input.Value(); got != "ab" {
		t.Errorf("draft = %d runes, want the untouched %q", len(got), "ab")
	}
	r := rows(m)
	if len(r) == 0 || !strings.Contains(r[len(r)-1].Text, "character limit") {
		t.Errorf("no limit error row; rows = %+v", r)
	}

	next, _ = m.Update(tea.PasteMsg{Content: strings.Repeat("y", maxMessageLength-2)})
	if got := next.(Model).input.Value(); len(got) != maxMessageLength {
		t.Errorf("a paste that exactly fits left %d runes, want %d",
			len(got), maxMessageLength)
	}
}

func keyTab(m Model) Model { return press(m, tea.KeyPressMsg{Code: tea.KeyTab}) }
func keyShiftTab(m Model) Model {
	return press(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
}
func keyUp(m Model) Model     { return press(m, tea.KeyPressMsg{Code: tea.KeyUp}) }
func keyDown(m Model) Model   { return press(m, tea.KeyPressMsg{Code: tea.KeyDown}) }
func keyEnterC(m Model) Model { return press(m, tea.KeyPressMsg{Code: tea.KeyEnter}) }
func keyEsc(m Model) Model    { return press(m, tea.KeyPressMsg{Code: tea.KeyEscape}) }

// TestCompletionOpensCyclesAndAccepts covers the everyday path: typing
// a trigger opens the list with the first candidate highlighted, tab
// moves the highlight, enter splices the highlighted candidate in and
// closes, and a term narrow enough for one candidate accepts on tab
// alone.
func TestCompletionOpensCyclesAndAccepts(t *testing.T) {
	m, conn := completionModel()
	m = sized(m, 80, 24)

	// "ali" (unlike "al") matches only alice and alicia by prefix; "al"
	// alone also picks up carol as a subsequence match.
	m = typeText(m, "@ali")
	if m.completion == nil || len(m.completion.res.Candidates) != 2 {
		t.Fatalf("completion after @ali = %+v, want 2 candidates", m.completion)
	}
	if m.completion.index != 0 || m.completion.res.Candidates[0].Label != "alice" {
		t.Fatalf("default highlight = %+v, want index 0 = alice", m.completion)
	}

	m = keyTab(m)
	if m.completion.index != 1 {
		t.Fatalf("tab did not move the highlight: index = %d", m.completion.index)
	}
	m = keyShiftTab(m) // back to @alice before accepting
	if m.completion.index != 0 {
		t.Fatalf("shift+tab did not move the highlight back: index = %d", m.completion.index)
	}

	conn.typingNotices = 0 // ignore the notices typing "@ali" itself sent
	m = keyEnterC(m)
	if m.completion != nil {
		t.Error("enter should close the completion")
	}
	if got, want := m.input.Value(), "@alice "; got != want {
		t.Errorf("value = %q, want %q", got, want)
	}
	if got, want := m.input.Position(), len([]rune("@alice ")); got != want {
		t.Errorf("cursor position = %d, want %d (end of the inserted text)", got, want)
	}
	if conn.typingNotices != 1 {
		t.Errorf("typing notices after accept = %d, want 1", conn.typingNotices)
	}

	// "alice" alone (unlike "al") narrows to a single candidate, so tab
	// accepts outright instead of cycling.
	m = typeText(m, "@alice")
	if len(m.completion.res.Candidates) != 1 {
		t.Fatalf("candidates for @alice = %d, want 1", len(m.completion.res.Candidates))
	}
	m = keyTab(m)
	if m.completion != nil {
		t.Error("tab on a single candidate should accept outright")
	}
	if !strings.HasSuffix(m.input.Value(), "@alice ") {
		t.Errorf("value = %q, want it to end with %q", m.input.Value(), "@alice ")
	}
}

// TestCompletionNavigationWrapsAndHasArrowAliases: shift+tab from the
// first candidate wraps to the last, and the arrows behave exactly
// like tab/shift+tab.
func TestCompletionNavigationWrapsAndHasArrowAliases(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	m = typeText(m, "@ali") // alice, alicia only

	if m.completion.index != 0 {
		t.Fatalf("initial index = %d, want 0", m.completion.index)
	}
	m = keyShiftTab(m)
	if m.completion.index != 1 {
		t.Errorf("shift+tab from 0 = %d, want wrap to 1", m.completion.index)
	}
	m = keyDown(m)
	if m.completion.index != 0 {
		t.Errorf("down from the last = %d, want wrap to 0", m.completion.index)
	}
	m = keyUp(m)
	if m.completion.index != 1 {
		t.Errorf("up from 0 = %d, want wrap to the last (1)", m.completion.index)
	}
}

// TestCompletionEscDismissesUntilSpanMoves: esc closes the list, more
// typing in the same span stays quiet, and a new trigger elsewhere
// reopens.
func TestCompletionEscDismissesUntilSpanMoves(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	m = typeText(m, "@al")

	m = keyEsc(m)
	if m.completion != nil {
		t.Fatal("esc did not close the completion")
	}
	m = typeText(m, "i") // "@al" -> "@ali", same span
	if m.completion != nil {
		t.Error("a dismissed span reopened after more typing inside it")
	}
	m = typeText(m, " @b") // a new trigger elsewhere in the line
	if m.completion == nil {
		t.Error("a new trigger elsewhere in the line should reopen")
	}
}

// TestCompletionEnterNeverSends: accepting a completion must never send
// the line, even though enter ordinarily does.
func TestCompletionEnterNeverSends(t *testing.T) {
	m, conn := completionModel()
	m = sized(m, 80, 24)
	m = typeText(m, "@al")
	m = keyEnterC(m)
	if len(conn.sent) != 0 {
		t.Errorf("accepting a completion sent %v, want nothing", conn.sent)
	}
}

// TestCompletionEnterOnCompleteSpanSends: a line that already ends in
// the highlighted candidate has nothing left to accept, so one enter
// runs it, while a partial span or one mid-line still only accepts.
func TestCompletionEnterOnCompleteSpanSends(t *testing.T) {
	tests := []struct {
		name     string
		typed    string
		left     int // cursor moves left before enter
		wantSent []string
		wantRows int
		wantLine string
	}{
		{"command", "/help", 0, []string{"/help"}, 0, ""},
		{"command, any case", "/HELP", 0, []string{"/help"}, 0, ""},
		{"local command", "/who", 0, nil, 1, ""},
		{"mention at the end", "hi @alice", 0, []string{"hi @alice"}, 0, ""},
		{"partial span accepts", "/hel", 0, nil, 0, "/help "},
		{"cursor mid-line accepts", "@alice x", 2, nil, 0, "@alice  x"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, conn := completionModel()
			m.sources = append(m.sources,
				complete.Commands{Viewer: func() complete.Access { return complete.AccessAll }})
			m = sized(m, 80, 24)
			m = typeText(m, tc.typed)
			for range tc.left {
				m = press(m, tea.KeyPressMsg{Code: tea.KeyLeft})
			}
			if m.completion == nil && tc.left == 0 {
				t.Fatalf("no list open for %q", tc.typed)
			}
			m = keyEnterC(m)
			if !slices.Equal(conn.sent, tc.wantSent) {
				t.Errorf("sent %q, want %q", conn.sent, tc.wantSent)
			}
			if n := len(rows(m)); n != tc.wantRows {
				t.Errorf("transcript rows = %d, want %d", n, tc.wantRows)
			}
			if got := m.input.Value(); got != tc.wantLine {
				t.Errorf("line = %q, want %q", got, tc.wantLine)
			}
		})
	}
}

// TestCompletionResizesViewport walks the viewport height through
// opening with 2 candidates, widening to 7 (5 shown), and closing,
// matching layout's h-3-(n+1) formula at 80x24 (closed: h-3=21).
func TestCompletionResizesViewport(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	if h := m.tr.Height(); h != 21 {
		t.Fatalf("closed viewport height = %d, want 21", h)
	}

	m = typeText(m, "@ali") // alice, alicia: 2 candidates
	if h := m.tr.Height(); h != 18 {
		t.Errorf("viewport height with 2 candidates = %d, want 18", h)
	}

	m = keyEsc(m)
	m = typeText(m, " @") // fresh trigger, empty term matches all 7
	if got := len(m.completion.res.Candidates); got != 7 {
		t.Fatalf("candidates for an empty term = %d, want 7", got)
	}
	if h := m.tr.Height(); h != 15 {
		t.Errorf("viewport height with 7 candidates (5 shown) = %d, want 15", h)
	}

	m = keyEsc(m)
	if h := m.tr.Height(); h != 21 {
		t.Errorf("closing did not restore the viewport height: got %d, want 21", h)
	}
}

// TestCompletionPreservesScrollPosition: the list closing under a
// reader who paged up with it open must not yank them to the bottom.
// (Opening it cannot be tested the same way any more: typing the
// trigger is what opens it, and typing resumes following.)
func TestCompletionPreservesScrollPosition(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	for i := 0; i < 60; i++ {
		m.pushEvent(fmt.Sprint(i), 0)
	}
	m = typeText(m, "@ali") // opens with 2 candidates, shrinking the viewport
	if m.completion == nil {
		t.Fatal("completion did not open")
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if m.tr.Following() {
		t.Fatal("pgup should have left the viewport scrolled up")
	}
	m = keyEsc(m) // closes the list, growing the viewport back
	if m.tr.Following() {
		t.Error("closing the list scrolled the reader to the bottom")
	}
}

// TestCompletionNoTypingNoticeOnNavigation: cycling and dismissing must
// stay silent; accepting and ordinary typing still send one notice per
// keystroke/accept.
func TestCompletionNoTypingNoticeOnNavigation(t *testing.T) {
	m, conn := completionModel()
	m = sized(m, 80, 24)
	m = typeText(m, "@al")
	conn.typingNotices = 0 // ignore the notices typing "@al" itself sent

	m = keyTab(m)
	m = keyShiftTab(m)
	m = keyDown(m)
	m = keyUp(m)
	m = keyEsc(m)
	if conn.typingNotices != 0 {
		t.Errorf("navigation and dismissal sent %d typing notices, want 0", conn.typingNotices)
	}

	m = typeText(m, "hi")
	if conn.typingNotices != 2 {
		t.Errorf("typing sent %d notices, want 2 (one per keystroke)", conn.typingNotices)
	}

	m = typeText(m, " @al")
	conn.typingNotices = 0
	m = keyEnterC(m)
	if conn.typingNotices != 1 {
		t.Errorf("accept sent %d typing notices, want 1", conn.typingNotices)
	}
}

// TestCompletionNoListModeOnSmallTerminal: an 80x8 terminal cannot
// spare 3 rows for a list, so cycling previews the highlighted
// candidate in place instead of drawing a dropdown.
func TestCompletionNoListModeOnSmallTerminal(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 8)
	m = typeText(m, "@al") // alice, alicia
	if !m.noList() {
		t.Fatal("an 80x8 terminal should be in no-list mode")
	}
	if n := strings.Count(m.View().Content, "\n"); n != 8-1 {
		t.Errorf("view has %d lines, want exactly the terminal height", n+1)
	}
	if strings.Contains(plain(m.View().Content), "tab/shift+tab next") {
		t.Error("no-list mode must not draw the list header")
	}

	m = keyTab(m) // first nav key only reveals index 0 (alice)
	if got, want := m.input.Value(), "@alice"; got != want {
		t.Errorf("preview after the first tab = %q, want %q", got, want)
	}
	m = keyTab(m) // second nav key moves to index 1 (alicia)
	if got, want := m.input.Value(), "@alicia"; got != want {
		t.Errorf("preview after the second tab = %q, want %q", got, want)
	}
	m = keyEnterC(m)
	if got, want := m.input.Value(), "@alicia "; got != want {
		t.Errorf("value after accept = %q, want %q", got, want)
	}
	if m.completion != nil {
		t.Error("accept should close the completion")
	}
}

// TestCompletionHelpLineAndRows checks the ANSI-stripped view carries
// the new help entry and, with the list open, the header hint and a
// candidate row; "+N more" appears only while candidates remain below
// the visible window.
func TestCompletionHelpLineAndRows(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	if !strings.Contains(plain(m.View().Content), "tab complete") {
		t.Error("help line is missing \"tab complete\"")
	}

	m = typeText(m, "@al")
	v := plain(m.View().Content)
	if !strings.Contains(v, "tab/shift+tab next") {
		t.Error("view is missing the completion header hint")
	}
	if !strings.Contains(v, " alice") {
		t.Error("view is missing the alice candidate row")
	}
	rawLines := strings.Split(m.View().Content, "\n")
	var highlightLine string
	for _, l := range rawLines {
		if strings.Contains(plain(l), "alice") {
			highlightLine = l
			break
		}
	}
	if highlightLine == "" {
		t.Fatal("could not find the alice row in the raw view")
	}
	if w := lipgloss.Width(highlightLine); w != m.width {
		t.Errorf("highlighted row width = %d, want %d (padded to the viewport width)",
			w, m.width)
	}

	m = keyEsc(m)
	m = typeText(m, " @") // empty term: all 7 names, 5 shown
	v = plain(m.View().Content)
	if !strings.Contains(v, "+2 more") {
		t.Errorf("view with 7 candidates should show \"+2 more\": %q", v)
	}
	// Scroll to the end of the window: the tail disappears. The window
	// is 5 wide over 7 candidates, so the highlight (and the top of the
	// window with it) has to pass the 5th slot twice before top reaches
	// its maximum (2) and every candidate is in view.
	for i := 0; i < 6; i++ {
		m = keyTab(m)
	}
	if strings.Contains(plain(m.View().Content), "more") {
		t.Error("\"+N more\" should disappear once the window reaches the end")
	}
}

// TestCompletionHelpLineFitsNarrowTerminal: the help line must not wrap
// a 40-column terminal, which would throw off the fixed row layout.
func TestCompletionHelpLineFitsNarrowTerminal(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 40, 24)
	lines := strings.Split(m.View().Content, "\n")
	help := plain(lines[len(lines)-1])
	if w := lipgloss.Width(help); w > 40 {
		t.Errorf("help line is %d cells wide, want <= 40", w)
	}
}

// TestNoConnPushesNotConnected: a nil conn (no chat client) must not
// panic on enter, and reports the same way a send error does.
func TestNoConnPushesNotConnected(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m = typeText(m, "hello")
	m = keyEnterC(m)
	if len(rows(m)) != 1 || rows(m)[0].Kind != transcript.Error {
		t.Fatalf("rows = %+v, want one send-failed row", rows(m))
	}
	if got := rowText(m, 0); got != "send failed: not connected" {
		t.Errorf("row = %q, want the not-connected message", got)
	}
}

// TestCompletionWindowSurvivesResize: a resize between opening the list
// and drawing it must not leave the completion window's top stale.
// Growing must not walk completionView's Candidates indexing past the
// end (the panic case); shrinking must not draw a window that excludes
// the highlight.
func TestCompletionWindowSurvivesResize(t *testing.T) {
	// Grow: 80x10 gives 4 rows over 7 candidates (see listRows), so
	// cycling to the last one leaves top=3, index=6. Growing to 80x24
	// (5 rows) must reclamp top rather than leave completionView
	// reading Candidates[3..7], one past the end.
	grow, _ := completionModel()
	grow = sized(grow, 80, 10)
	grow = typeText(grow, "@") // empty term: all 7 names
	if got := len(grow.completion.res.Candidates); got != 7 {
		t.Fatalf("candidates for a bare @ = %d, want all 7", got)
	}
	for i := 0; i < 6; i++ {
		grow = keyTab(grow)
	}
	if grow.completion.index != 6 || grow.completion.top != 3 {
		t.Fatalf("state before resize = index %d top %d, want index 6 top 3 "+
			"(the exact repro this test guards)", grow.completion.index, grow.completion.top)
	}

	// Check top/index right after the resize, before ever calling
	// View(): completionView no longer clamps (it must stay read-only),
	// so this pins layout's own clamp rather than the drawing code
	// papering over a state View() itself left inconsistent.
	grow = sized(grow, 80, 24)
	rows := grow.listRows()
	if grow.completion.top < 0 || grow.completion.top > 7-rows {
		t.Fatalf("top = %d out of range for rows=%d over 7 candidates",
			grow.completion.top, rows)
	}
	if idx := grow.completion.index; idx < grow.completion.top || idx >= grow.completion.top+rows {
		t.Errorf("highlight (index %d) outside the drawn window [%d, %d)",
			idx, grow.completion.top, grow.completion.top+rows)
	}

	view := plain(grow.View().Content)    // must not panic
	if !strings.Contains(view, "frank") { // alphabetically last, the index-6 candidate
		t.Errorf("view is missing the highlighted candidate's row: %q", view)
	}

	// Shrink: the mirror case, cycling to the end at 80x24 then
	// shrinking to 80x10 must still draw the highlight in view. Same
	// order: check the state layout produced before drawing it.
	shrink, _ := completionModel()
	shrink = sized(shrink, 80, 24)
	shrink = typeText(shrink, "@")
	for i := 0; i < 6; i++ {
		shrink = keyTab(shrink)
	}
	shrink = sized(shrink, 80, 10)
	rows = shrink.listRows()
	if idx := shrink.completion.index; idx < shrink.completion.top || idx >= shrink.completion.top+rows {
		t.Errorf("after shrinking, highlight (index %d) outside the drawn window [%d, %d)",
			idx, shrink.completion.top, shrink.completion.top+rows)
	}
	_ = shrink.View().Content // must not panic
}

// TestCompletionHighlightIsOneStyledRun: a Dim label plus a Detail must
// not break the pick highlight into styled/unstyled/styled bands. Every
// non-reset SGR code on the active row must be the same code (pick's),
// which is only true if the row was stripped of its own Dim/Detail
// styling before pick wrapped it. Unhighlighted rows keep their
// separate styling, unchanged.
func TestCompletionHighlightIsOneStyledRun(t *testing.T) {
	m := newModel()
	cand := complete.Candidate{Label: "alice", Detail: "some detail", Dim: true}

	active := m.completionRow(cand, true, 40)
	opens := distinctSGROpens(active)
	if len(opens) != 1 {
		t.Errorf("highlighted row carries %d distinct style codes, want 1 (pick only): %v\nraw: %q",
			len(opens), opens, active)
	}
	if got := plain(active); !strings.Contains(got, "alice") || !strings.Contains(got, "some detail") {
		t.Errorf("row text = %q, missing the label or the detail", got)
	}

	// away and help happen to be identical (both plain Faint) in the
	// default theme, so this checks run *count*, not distinct codes: two
	// separate Render calls (label, then detail) must still show up as
	// two separate open/reset pairs rather than being collapsed or lost.
	inactive := m.completionRow(cand, false, 40)
	if n := len(sgrCode.FindAllString(inactive, -1)); n < 4 {
		t.Errorf("unhighlighted row lost its separate Dim/Detail styling "+
			"(%d SGR codes, want at least 4: two open/reset pairs): %q", n, inactive)
	}
}

// sgrCode matches one SGR escape and captures its parameter list, which
// is empty or "0" for a reset and non-empty for an opening style.
var sgrCode = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// distinctSGROpens returns the set of distinct non-reset SGR parameter
// strings in s, so a caller can tell whether every styled span shares
// one style (padding re-opens the same code, which counts as one) or
// several different ones leaked through.
func distinctSGROpens(s string) []string {
	seen := map[string]bool{}
	var opens []string
	for _, m := range sgrCode.FindAllStringSubmatch(s, -1) {
		code := m[1]
		if code == "" || code == "0" {
			continue
		}
		if !seen[code] {
			seen[code] = true
			opens = append(opens, code)
		}
	}
	return opens
}

// TestAcceptCompletionRespectsCharLimit: accepting must never silently
// truncate the user's own text off the end of the line to make room.
// Over the limit, the splice is refused, the list simply closes (not
// dismissed — a dismissal only clears once the span's start moves, and
// backspacing inside the word never does that), and an error row
// explains why — with no typing notice, since nothing was sent.
func TestAcceptCompletionRespectsCharLimit(t *testing.T) {
	m, conn := completionModel()
	m = sized(m, 80, 24)
	limit := m.input.CharLimit
	// "@al" sits at the very end, right after a space (the stub
	// trigger's \B needs a non-word character there); the filler brings
	// the line to exactly the limit, so accepting ("@al" -> "@alice ")
	// can only grow it.
	value := strings.Repeat("y", limit-4) + " @al"
	m.input.SetValue(value)
	m.input.SetCursor(len([]rune(value)))
	m.recompute()
	if m.completion == nil {
		t.Fatal("completion did not open")
	}

	m = keyEnterC(m)
	if got := m.input.Value(); got != value {
		t.Errorf("value changed despite exceeding the char limit:\nvalue changed to len %d, want unchanged at %d",
			len([]rune(got)), len([]rune(value)))
	}
	if m.completion != nil {
		t.Error("a refused accept should still close the list")
	}
	if conn.typingNotices != 0 {
		t.Errorf("typing notices = %d, want 0 (the accept was refused)", conn.typingNotices)
	}
	if len(rows(m)) != 1 || rows(m)[0].Kind != transcript.Error {
		t.Fatalf("rows = %+v, want one error row", rows(m))
	}
	want := fmt.Sprintf("completion would exceed the %d-character limit", limit)
	if got := rowText(m, 0); got != want {
		t.Errorf("row = %q, want %q", got, want)
	}

	// Not dismissed: the refusal only closed the list, so backspacing
	// inside the word (removing a character to make room, without
	// moving the span's start) reopens it on the very next keystroke.
	m = press(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.completion == nil {
		t.Error("a backspace that makes room should reopen the list, not stay closed")
	}
}

// TestWritePreviewRespectsCharLimit: no-list mode's preview must skip
// rather than truncate the user's line when it would cross CharLimit,
// leaving the list open so a shorter candidate can still be tried.
func TestWritePreviewRespectsCharLimit(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 8) // no-list mode: not enough rows to spare a list
	limit := m.input.CharLimit
	value := strings.Repeat("y", limit-4) + " @al"
	m.input.SetValue(value)
	m.input.SetCursor(len([]rune(value)))
	m.recompute()
	if m.completion == nil {
		t.Fatal("completion did not open")
	}
	if !m.noList() {
		t.Fatal("setup: expected no-list mode at 80x8, is the layout unchanged?")
	}

	m = keyTab(m) // first nav key in no-list mode previews index 0 (alice)
	if got := m.input.Value(); got != value {
		t.Errorf("writePreview wrote past the char limit: value changed to len %d, want unchanged at %d",
			len([]rune(got)), len([]rune(value)))
	}
	if m.completion == nil {
		t.Error("the guard should leave the completion open, not close it")
	}
}

// TestWritePreviewChecksFullInsertWithSpace: a candidate that fits
// without its trailing space but not with it could never actually be
// accepted, so it must never be shown as a preview either — the check
// has to be against the full Insert, not the trimmed text writePreview
// itself writes.
func TestWritePreviewChecksFullInsertWithSpace(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 8) // no-list mode
	// Two candidates, both prefixed "car", "carol" ranking first
	// alphabetically — two, so tab cycles (writePreview) rather than
	// taking the single-candidate accept path.
	m.sources = []complete.Source{stubMentionSource{names: []string{"carol", "carolyn"}}}

	limit := m.input.CharLimit
	// Sized so the span ("@car", 4 bytes) swapped for "@carol" (6, no
	// space) lands exactly at the limit, but "@carol " (7, with the
	// space Insert actually carries) is one over.
	value := strings.Repeat("y", limit-7) + " @car"
	m.input.SetValue(value)
	m.input.SetCursor(len([]rune(value)))
	m.recompute()
	if m.completion == nil {
		t.Fatal("completion did not open")
	}
	if !m.noList() {
		t.Fatal("setup: expected no-list mode at 80x8")
	}
	if got := m.completion.res.Candidates; len(got) != 2 || got[0].Label != "carol" {
		t.Fatalf("candidates = %+v, want carol first of two", got)
	}

	m = keyTab(m) // first nav key: reveal index 0 (carol) — or refuse
	if got := m.input.Value(); got != value {
		t.Errorf("tab wrote a preview that could never be accepted: "+
			"value changed to len %d, want unchanged at %d",
			len([]rune(got)), len([]rune(value)))
	}
	if m.completion == nil {
		t.Error("a refused preview should leave the completion open")
	}
}

// TestTabIsNoOpWithoutCompletion: tab and shift+tab carry no printable
// text (Key.Text is empty), so with no list open they must not reach
// the textinput or fire a typing notice for an edit that never happens.
func TestTabIsNoOpWithoutCompletion(t *testing.T) {
	m, conn := completionModel()
	m = sized(m, 80, 24)
	before := m.input.Value()

	m = keyTab(m)
	m = keyShiftTab(m)
	if got := m.input.Value(); got != before {
		t.Errorf("value changed to %q from a bare tab/shift+tab", got)
	}
	if conn.typingNotices != 0 {
		t.Errorf("typing notices = %d, want 0", conn.typingNotices)
	}
	if m.completion != nil {
		t.Error("tab with no sources matching should not open a completion")
	}
}

// candidateLabels collects the labels of an open completion's
// candidates, in display order, for comparing against a wanted roster.
func candidateLabels(m Model) []string {
	if m.completion == nil {
		return nil
	}
	labels := make([]string, len(m.completion.res.Candidates))
	for i, c := range m.completion.res.Candidates {
		labels[i] = c.Label
	}
	return labels
}

// TestMentionCompletionFollowsRoster is the phase 1 wiring test: with
// no sources override, completionSources builds complete.Mentions over
// the live model, so @ opens straight from the roster and tracks joins,
// leaves and away changes without any hook into the completion engine.
func TestMentionCompletionFollowsRoster(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "me"}})
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "alice"}, {UserID: 2, Username: "bob"},
		{UserID: 3, Username: "me"},
	}}})

	m = typeText(m, "@")
	if got, want := candidateLabels(m), []string{"alice", "bob"}; !slices.Equal(got, want) {
		t.Fatalf("candidates after @ = %v, want %v (self excluded)", got, want)
	}

	m.handleEvent(joined(4, "carol", false))
	m = press(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.completion != nil {
		t.Fatal("backspacing the @ should close the completion")
	}
	m = typeText(m, "@")
	if got, want := candidateLabels(m), []string{"alice", "bob", "carol"}; !slices.Equal(got, want) {
		t.Fatalf("candidates after carol joined = %v, want %v", got, want)
	}

	m.handleEvent(client.Event{Msg: protocol.ServerUserLeftFrame{UserID: 2, Username: "bob"}})
	m = press(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = typeText(m, "@")
	if got, want := candidateLabels(m), []string{"alice", "carol"}; !slices.Equal(got, want) {
		t.Fatalf("candidates after bob left = %v, want %v", got, want)
	}

	m.handleEvent(client.Event{Msg: protocol.ServerAwayFrame{UserID: 1, Username: "alice",
		IsAway: new(true), AwayMessage: "lunch"}})
	m = press(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = typeText(m, "@")
	idx := -1
	for i, c := range m.completion.res.Candidates {
		if c.Label == "alice" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("alice missing from candidates after Away")
	}
	cand := m.completion.res.Candidates[idx]
	if !cand.Dim {
		t.Error("an away user's candidate must be Dim")
	}
	if !strings.Contains(plain(m.View().Content), "away") {
		t.Error(`view does not show "away" for the away candidate`)
	}
}

// TestMentionCompletionSelfNeverStale guards the closure-freshness
// requirement in docs/internals/ui.md, in two halves.
// completionSources must build complete.Mentions bound to the current
// *Model on every call, not close over the model as it stood in New:
// a closure captured that early would trip the first assertion before
// the test ever reaches the second, since Subscribed replaces m.users
// wholesale and the captured copy's map would still be the empty one
// New made (an empty roster, not "alice, me"). The second assertion is
// what isolates the self half: even a fix that rebuilds the source
// fresh but still reads a self captured at New's time would keep
// showing "me" as a candidate after Authenticated arrives.
func TestMentionCompletionSelfNeverStale(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "alice"}, {UserID: 2, Username: "me"},
	}}})

	// self is still "" here, so the roster's own "me" row is a normal
	// candidate — this is what a stale closure over an empty self would
	// keep showing forever.
	m = typeText(m, "@")
	if got, want := candidateLabels(m), []string{"alice", "me"}; !slices.Equal(got, want) {
		t.Fatalf("candidates before auth = %v, want %v", got, want)
	}

	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "me"}})
	m = press(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = typeText(m, "@")
	if got, want := candidateLabels(m), []string{"alice"}; !slices.Equal(got, want) {
		t.Fatalf("candidates after auth = %v, want %v (me now excluded)", got, want)
	}
}

// TestMentionCompletionAccepts checks the end-to-end splice: accepting
// a roster-backed mention candidate inserts "@name " with the cursor at
// the end, same as the stubbed phase 0 tests already check for a
// synthetic source.
func TestMentionCompletionAccepts(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.conn = &fakeConn{}
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "alice"},
	}}})

	m = typeText(m, "hi @al")
	m = keyEnterC(m)
	if got, want := m.input.Value(), "hi @alice "; got != want {
		t.Fatalf("input after accept = %q, want %q", got, want)
	}
	if pos := m.input.Position(); pos != len([]rune(m.input.Value())) {
		t.Errorf("cursor after accept = %d, want end of line (%d)",
			pos, len([]rune(m.input.Value())))
	}
}

// TestMentionCompletionDropsBlankNames: a username that sanitizes to ""
// (all control/bidi characters, or an empty one off the wire) must not
// reach the candidate list, since accepting it would splice a bare
// "@ " into the line.
func TestMentionCompletionDropsBlankNames(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "me"}})
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "\u200e"}, {UserID: 2, Username: ""},
		{UserID: 3, Username: "ok"},
	}}})

	m = typeText(m, "@")
	if got, want := candidateLabels(m), []string{"ok"}; !slices.Equal(got, want) {
		t.Fatalf("candidates with blank-name rows = %v, want %v", got, want)
	}
}

// TestMentionCompletionSelfComparedSanitized: self and the roster are
// compared in the same sanitized form, so a stripped rune in the
// signed-in name cannot leak self into the list.
func TestMentionCompletionSelfComparedSanitized(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "m\u200ee"}})
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "alice"}, {UserID: 2, Username: "m\u200ee"},
	}}})

	m = typeText(m, "@")
	if got, want := candidateLabels(m), []string{"alice"}; !slices.Equal(got, want) {
		t.Fatalf("candidates = %v, want %v (self must be excluded)", got, want)
	}
}

// TestCommandCompletionHiddenForPlainUser: nothing in the AccessAll
// tier starts with "/kic" (that prefix belongs to the mod-only /kick),
// so a regular user typing "/kic" should see no list at all.
func TestCommandCompletionHiddenForPlainUser(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{}})

	m = typeText(m, "/kic")
	if m.completion != nil {
		t.Fatalf("completion for a plain user typing /kic = %+v, want none open", m.completion)
	}
}

// TestCommandCompletionAuthenticatedFlagsNotSwapped guards against
// IsAdmin and IsChatMod being assigned to the wrong field in
// handleEvent's Authenticated case: an admin-only command (/play) must
// show for IsAdmin and stay hidden for IsChatMod alone, which a
// swapped assignment would get backwards (mods do not clear an
// admin-only gate).
func TestCommandCompletionAuthenticatedFlagsNotSwapped(t *testing.T) {
	admin := newModel()
	admin = sized(admin, 80, 24)
	admin.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{IsAdmin: true}})
	admin = typeText(admin, "/pl")
	if got, want := candidateLabels(admin), []string{"/play"}; !slices.Equal(got, want) {
		t.Fatalf("candidates for /pl as IsAdmin = %v, want %v", got, want)
	}

	mod := newModel()
	mod = sized(mod, 80, 24)
	mod.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{IsChatMod: true}})
	mod = typeText(mod, "/pl")
	if mod.completion != nil {
		t.Fatalf("completion for /pl as IsChatMod = %+v, want none (admin-only)", mod.completion)
	}
}

// TestPromotionRefreshesOpenDraft: a promotion arriving while "/kic" is
// already typed shows /kick at once, not on the next keystroke. The e2e
// renewal test raced on exactly this. A renewal that leaves the rank
// alone must not rebuild the list and reset the highlight.
func TestPromotionRefreshesOpenDraft(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.conn = &fakeConn{}
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{}})
	m = typeText(m, "/kic")
	if m.completion != nil {
		t.Fatalf("a regular user's /kic opened %v", candidateLabels(m))
	}

	m.handleEvent(client.Event{Msg: protocol.ServerRevalidatedFrame{IsChatMod: true}})
	if got, want := candidateLabels(m), []string{"/kick (k)"}; !slices.Equal(got, want) {
		t.Fatalf("after promotion /kic shows %v, want %v", got, want)
	}

	m.input.SetValue("/")
	m.recompute()
	m.cycleCompletion(2)
	m.handleEvent(client.Event{Msg: protocol.ServerRevalidatedFrame{IsChatMod: true}})
	if m.completion == nil || m.completion.index != 2 {
		t.Errorf("a same-rank renewal reset the highlight: %+v", m.completion)
	}
}

// TestCommandCompletionAcceptInsertsCanonicalNameAndSends: a mod's "/kic"
// completes to /kick alone (its only match), tab accepts the single
// candidate outright with the cursor at the end of the inserted text,
// and enter sends the canonical name trimmed, the same as any other
// line.
func TestCommandCompletionAcceptInsertsCanonicalNameAndSends(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	conn := &fakeConn{}
	m.conn = conn
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{IsChatMod: true}})

	m = typeText(m, "/kic")
	if got, want := candidateLabels(m), []string{"/kick (k)"}; !slices.Equal(got, want) {
		t.Fatalf("candidates for /kic as a mod = %v, want %v", got, want)
	}
	m = keyTab(m)
	if m.completion != nil {
		t.Fatal("tab on a single candidate should accept outright")
	}
	if got, want := m.input.Value(), "/kick "; got != want {
		t.Errorf("value = %q, want %q", got, want)
	}
	if got, want := m.input.Position(), len([]rune("/kick ")); got != want {
		t.Errorf("cursor position = %d, want %d (end of the inserted text)", got, want)
	}

	m = keyEnterC(m)
	if got, want := conn.sent, []string{"/kick"}; !slices.Equal(got, want) {
		t.Errorf("sent = %v, want %v (trimmed, like every other send)", got, want)
	}
}

// TestCommandCompletionRankFollowsRevalidated: the admin-only /play is
// hidden from a plain user, appears once Revalidated promotes to
// admin, and is hidden again once a following Revalidated demotes back
// -- the rank is read fresh from the model on every query, not cached
// from Authenticated.
func TestCommandCompletionRankFollowsRevalidated(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{}})

	m = typeText(m, "/pl")
	if m.completion != nil {
		t.Fatalf("plain user's /pl completion = %+v, want none (admin-only /play hidden)",
			m.completion)
	}

	m.handleEvent(client.Event{Msg: protocol.ServerRevalidatedFrame{IsAdmin: true}})
	m.input.Reset()
	m.recompute()
	m = typeText(m, "/pl")
	if got, want := candidateLabels(m), []string{"/play"}; !slices.Equal(got, want) {
		t.Fatalf("candidates for /pl after Revalidated{IsAdmin: true} = %v, want %v", got, want)
	}

	m.handleEvent(client.Event{Msg: protocol.ServerRevalidatedFrame{}})
	m.input.Reset()
	m.recompute()
	m = typeText(m, "/pl")
	if m.completion != nil {
		t.Fatalf("completion after Revalidated{} demotion = %+v, want none", m.completion)
	}
}

// TestCommandCompletionWhoAcceptedIsHandledLocally: /who completes and
// accepts like any other command, but sending it never reaches the
// network -- enter still runs the local roster listing, exactly as it
// does when /who is typed by hand.
func TestCommandCompletionWhoAcceptedIsHandledLocally(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	conn := &fakeConn{}
	m.conn = conn
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "me"}})
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "alice"},
	}}})

	m = typeText(m, "/who")
	if got, want := candidateLabels(m), []string{"/who"}; !slices.Equal(got, want) {
		t.Fatalf("candidates for /who = %v, want %v", got, want)
	}
	m = keyTab(m)
	if got, want := m.input.Value(), "/who "; got != want {
		t.Fatalf("value after accept = %q, want %q", got, want)
	}

	before := len(rows(m))
	m = keyEnterC(m)
	if len(conn.sent) != 0 {
		t.Errorf("sent = %v, want nothing: /who is handled locally", conn.sent)
	}
	if len(rows(m)) != before+1 {
		t.Fatalf("rows after /who = %d, want %d (one roster row)", len(rows(m)), before+1)
	}
}

// TestKeyCard: F1 and a local /keys both append the key card, send
// nothing, and bring a scrolled-up reader down to see it. /keys runs on
// the real command source, so enter goes through the open list's
// accept-and-run first, as typed by hand; asking again with the card
// still at the bottom adds no second copy.
func TestKeyCard(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(Model) Model
	}{
		{"f1", func(m Model) Model { return press(m, tea.KeyPressMsg{Code: tea.KeyF1}) }},
		{"/keys", func(m Model) Model { return keyEnterC(typeText(m, "/keys")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := sized(newModel(), 80, 24)
			conn := &fakeConn{}
			m.conn = conn
			m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "me"}})
			for i := 0; i < 60; i++ {
				m.pushEvent(fmt.Sprint(i), 0)
			}
			m = press(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
			m = tc.do(m)
			if tc.name == "/keys" && len(candidateLabels(typeText(sized(newModel(), 80, 24), "/keys"))) != 1 {
				t.Fatal("/keys opened no command list; the accept path went untested")
			}
			all := rows(m)
			last := all[len(all)-1]
			if last.Kind != transcript.Card || last.Title != "keys" ||
				last.Text != cardText() {
				t.Fatalf("last row = %+v, want the key card", last)
			}
			if m.input.Value() != "" {
				t.Errorf("draft = %q, want it cleared", m.input.Value())
			}
			if !m.tr.Following() {
				t.Error("the card landed below a scrolled-up reader")
			}
			// Last: the composer's textarea shares its buffer between
			// Model copies, so m is not read again after this branch.
			if n := len(rows(tc.do(m))); n != len(all) {
				t.Errorf("asking again added %d rows, want none", n-len(all))
			}
			if len(conn.sent) != 0 {
				t.Errorf("sent = %q, want nothing: the card is local", conn.sent)
			}
		})
	}
	if isKeys("/keys please") || isKeys("keys") {
		t.Error("isKeys should match exactly /keys")
	}
}

// TestKeyCardAligns: every key card line starts its description in the
// same column, so the card reads as a table in -help and in the box.
func TestKeyCardAligns(t *testing.T) {
	lines := strings.Split(KeyCard("  "), "\n")
	if len(lines) != len(Keys) {
		t.Fatalf("%d lines, want one per key (%d)", len(lines), len(Keys))
	}
	col := -1
	for i, l := range lines {
		at := lipgloss.Width(strings.TrimSuffix(l, Keys[i].Does))
		if !strings.HasPrefix(l, "  "+Keys[i].Press) || col != -1 && at != col {
			t.Errorf("line %q: description at column %d, want %d", l, at, col)
		}
		col = at
	}
}

// TestCommandCompletionMidLineNeverTriggers: the command trigger is the
// whole line, so a "/" that is not the first character never opens the
// list, matching complete.Commands.Match's contract directly.
func TestCommandCompletionMidLineNeverTriggers(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{IsChatMod: true}})

	m = typeText(m, "hi /k")
	if m.completion != nil {
		t.Fatalf("mid-line \"hi /k\" completion = %+v, want none", m.completion)
	}
}

// TestEmoteCompletionOpensFromEmbeddedList is the phase 3 wiring test:
// with no sources override, completionSources puts complete.Emotes
// first, so typing an ordinary "ngaho" token opens straight from the
// embedded shortcode list with the alphabetically-first prefix match
// highlighted, and enter splices it in with the trailing space.
func TestEmoteCompletionOpensFromEmbeddedList(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.conn = &fakeConn{}

	m = typeText(m, "ngaho")
	if m.completion == nil || len(m.completion.res.Candidates) == 0 {
		t.Fatalf("completion after \"ngaho\" = %+v, want an open list", m.completion)
	}
	if got := m.completion.res.Source; got != "emote" {
		t.Fatalf("completion source = %q, want \"emote\"", got)
	}
	if got := m.completion.res.Candidates[0].Label; got != "ngaHoldup" {
		t.Fatalf("first candidate = %q, want \"ngaHoldup\"", got)
	}

	m = keyEnterC(m)
	if m.completion != nil {
		t.Error("enter should close the completion")
	}
	if got, want := m.input.Value(), "ngaHoldup "; got != want {
		t.Errorf("value after accept = %q, want %q", got, want)
	}
}

// TestEmoteSourceNeverShadowsMention checks the order completionSources
// wires the sources in: Emotes is tried first, but its trigger needs
// whitespace (or the line start) immediately before the "ng"/"tf"
// token, so "@ngaho" never reaches it — the mention source owns
// anything after "@" regardless of what it looks like. With no user
// named "ngaho" on the roster the mention list has nothing to offer
// and stays closed; once such a user joins, the same text opens the
// mention list, never the emote one.
func TestEmoteSourceNeverShadowsMention(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.conn = &fakeConn{}
	m.handleEvent(client.Event{Msg: protocol.ServerAuthenticatedFrame{Username: "me"}})
	m.handleEvent(client.Event{Msg: protocol.ServerSubscribedFrame{UserList: []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "alice"},
	}}})

	m = typeText(m, "@ngaho")
	if m.completion != nil {
		t.Fatalf("completion for \"@ngaho\" with no such user = %+v, want none open",
			m.completion)
	}

	for range "@ngaho" {
		m = press(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	m.handleEvent(joined(2, "ngaho", false))
	m = typeText(m, "@ngaho")
	if m.completion == nil {
		t.Fatal("completion for \"@ngaho\" after ngaho joined = nil, want the mention list open")
	}
	if got := m.completion.res.Source; got != "mention" {
		t.Errorf("completion source = %q, want \"mention\" (never emote)", got)
	}
}

// TestEmojiCompletionOpensFromEmbeddedList checks the row survives the
// full render path: render.Line runs over every candidate label
// (model.go's completionRow), and it must leave both the ":smile:"
// text and the glyph's ZWJ/variation-selector runes intact for the
// glyph column to still line up. The plain (ANSI-stripped) view is
// where ":smile:" is checked; the raw, unstripped view is where the
// glyph itself is checked, since stripping ANSI never touches the
// glyph's bytes but a regression in render.Line's sanitizing could.
func TestEmojiCompletionOpensFromEmbeddedList(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.conn = &fakeConn{}

	m = typeText(m, ":smi")
	if m.completion == nil || len(m.completion.res.Candidates) == 0 {
		t.Fatalf("completion after \":smi\" = %+v, want an open list", m.completion)
	}
	if got := m.completion.res.Source; got != "emoji" {
		t.Fatalf("completion source = %q, want \"emoji\"", got)
	}

	raw := m.View().Content
	view := plain(raw)
	if !strings.Contains(view, ":smile:") {
		t.Fatalf("plain view = %q, want it to contain \":smile:\"", view)
	}
	if !strings.Contains(raw, "\U0001f604") {
		t.Fatalf("raw view missing the smile glyph")
	}

	m = keyEnterC(m)
	if m.completion != nil {
		t.Error("enter should close the completion")
	}
	if got, want := m.input.Value(), ":smile: "; got != want {
		t.Errorf("value after accept = %q, want %q", got, want)
	}
}

// TestEmojiCompletionTextEmoticonsNeverOpen checks the trigger's
// two-character minimum and \B boundary from the UI's own key path,
// not just Emoji.Match directly: typing a text emoticon or a URL
// scheme must never open a list a person would then have to esc past.
func TestEmojiCompletionTextEmoticonsNeverOpen(t *testing.T) {
	m := newModel()
	m = sized(m, 80, 24)
	m.conn = &fakeConn{}

	m = typeText(m, ":)")
	if m.completion != nil {
		t.Fatalf("completion after \":)\" = %+v, want none open", m.completion)
	}

	for range ":)" {
		m = press(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	m = typeText(m, "http://")
	if m.completion != nil {
		t.Fatalf("completion after \"http://\" = %+v, want none open", m.completion)
	}
}

// focus feeds a focus change through Update, which is where the away
// spell starts and ends.
func focus(m Model, on bool) Model {
	var msg tea.Msg = tea.BlurMsg{}
	if on {
		msg = tea.FocusMsg{}
	}
	next, _ := m.Update(msg)
	return next.(Model)
}

func say(m *Model, name, html string, mentions ...string) {
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "message",
		Username: name, Message: html, Mentions: mentions}})
}

// TestAwayWhileBlurred: messages from others while the window is
// blurred are counted into the title, the first of them is preceded by
// the unread divider, and focus clears the counts but keeps the
// divider where the reader left off. Self and backfill never count.
func TestAwayWhileBlurred(t *testing.T) {
	m := sized(newModel(), 80, 24)
	m.self = "Me"
	m.bell = &bytes.Buffer{}
	say(&m, "bob", "before")
	if got := m.View().WindowTitle; got != "ngchat · #general" {
		t.Errorf("title = %q, want the channel", got)
	}

	m = focus(m, false)
	say(&m, "Me", "my own")
	m.handleEvent(client.Event{Backfill: true, Msg: protocol.Message{
		Name: "message", Username: "bob", Message: "old"}})
	if m.unread != 0 || slices.ContainsFunc(rows(m), func(r transcript.Row) bool {
		return r.Kind == transcript.Unread
	}) {
		t.Fatal("self or backfill counted, or placed the divider")
	}
	say(&m, "bob", "one")
	say(&m, "bob", "two")
	if got := m.View().WindowTitle; got != "(2) ngchat" {
		t.Errorf("title = %q, want (2) ngchat", got)
	}
	say(&m, "bob", "hey", "@me")
	if got := m.View().WindowTitle; got != "(@1) ngchat" {
		t.Errorf("title = %q, want mentions to outrank unread", got)
	}
	var kinds []transcript.Kind
	for _, r := range rows(m) {
		kinds = append(kinds, r.Kind)
	}
	want := []transcript.Kind{transcript.Chat, transcript.Chat, transcript.Chat,
		transcript.Unread, transcript.Chat, transcript.Chat, transcript.Chat}
	if !slices.Equal(kinds, want) {
		t.Errorf("row kinds = %v, want %v", kinds, want)
	}

	m = focus(m, true)
	if got := m.View().WindowTitle; got != "ngchat · #general" {
		t.Errorf("title after focus = %q, want the channel", got)
	}
	if m.unread != 0 || m.mentions != 0 {
		t.Errorf("counts after focus = %d/%d, want cleared", m.unread, m.mentions)
	}
	if rows(m)[3].Kind != transcript.Unread {
		t.Error("focus removed the divider; it marks where reading resumes")
	}

	// A spell in which nothing is said leaves no second mark.
	m = focus(focus(m, false), true)
	say(&m, "bob", "back")
	if n := len(rows(m)); n != 8 || rows(m)[n-1].Kind != transcript.Chat {
		t.Errorf("rows = %d, want the message alone after an empty spell", n)
	}
}

// TestBannerCounts: scrolled up, the banner counts what arrived below
// instead of saying "more messages below" whatever the number, and the
// jump back clears it.
func TestBannerCounts(t *testing.T) {
	m, _ := completionModel()
	m = sized(m, 80, 24)
	m.self = "Me"
	m.bell = &bytes.Buffer{}
	for i := 0; i < 60; i++ {
		m.pushEvent(fmt.Sprint(i), 0)
	}
	banner := func(m Model) string {
		rows := strings.Split(plain(m.content()), "\n")
		return strings.TrimSpace(rows[len(rows)-1])
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if got := banner(m); got != "↓ more messages below · end to jump" {
		t.Errorf("banner with nothing new = %q", got)
	}
	say(&m, "bob", "one")
	say(&m, "bob", "hey", "@me")
	say(&m, "bob", "hey again", "@me")
	if got := banner(m); got != "↓ 3 new · 2 mentions · end to jump" {
		t.Errorf("banner = %q", got)
	}
	if len(m.alerts) != 0 {
		t.Error("a mention while focused but scrolled up sent a notification")
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyEnd})
	if m.unread != 0 || m.mentions != 0 {
		t.Errorf("counts after end = %d/%d, want cleared", m.unread, m.mentions)
	}
}

// TestDesktopNotification: a mention or DM while blurred is sent as one
// OSC 9 sequence whose text is plain: no markup, nothing from the
// network that could end the sequence early, and no spoiler's text.
// -quiet sends none.
func TestDesktopNotification(t *testing.T) {
	m := sized(newModel(), 80, 24)
	m.self = "Me"
	m.bell = &bytes.Buffer{}
	m = focus(m, false)
	say(&m, "bob", "plain chatter")
	say(&m, "bob", `<b>look</b>&#27;]0;pwned&#7; here`, "@me")
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "directMessage",
		Username: "al\x1bice", Message: "psst"}})
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "message",
		Username: "bob", Message: "the twist", Mentions: []string{"@me"},
		IsSpoiler: true}})

	var got []string
	for _, cmd := range m.flushAlerts() {
		raw, ok := cmd().(tea.RawMsg)
		if !ok {
			t.Fatalf("alert command produced %T, want tea.RawMsg", cmd())
		}
		got = append(got, raw.Msg.(string))
	}
	want := []string{"\x1b]9;bob: look]0;pwned here\a",
		"\x1b]9;[DM] alice: psst\a", "\x1b]9;bob: spoiler\a"}
	if !slices.Equal(got, want) {
		t.Errorf("notifications = %q, want %q", got, want)
	}
	if len(m.flushAlerts()) != 0 {
		t.Error("flushAlerts did not empty the queue")
	}

	m.quiet = true
	say(&m, "bob", "again", "@me")
	if len(m.alerts) != 0 {
		t.Error("-quiet must suppress notifications")
	}
}

// TestViewReportsFocus: focus reporting is always requested; a
// terminal that never answers simply stays "focused".
func TestViewReportsFocus(t *testing.T) {
	if !newModel().View().ReportFocus {
		t.Error("View does not request focus reports")
	}
}
