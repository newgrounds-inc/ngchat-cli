package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/newgrounds-inc/ngchat-cli/internal/client"
	"github.com/newgrounds-inc/ngchat-cli/internal/protocol"
	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
)

func ctrlR(m Model) Model {
	return press(m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
}

func subscribedWith(self string, users ...protocol.ServerSubscribedFrameUserListItem) Model {
	m := newModel()
	m.handleEvent(client.Event{
		State: client.StateOnline,
		Msg:   protocol.ServerAuthenticatedFrame{Username: self},
	})
	m.handleEvent(client.Event{
		State: client.StateOnline,
		Msg:   protocol.ServerSubscribedFrame{UserList: users},
	})
	return m
}

func rightPaneLines(m Model) []string {
	lines := strings.Split(plain(m.View().Content), "\n")
	// Drop status bar at top, composer + help at bottom.
	mid := lines[1 : 1+m.middleHeight()]
	out := make([]string, len(mid))
	for i, l := range mid {
		if idx := strings.LastIndex(l, "│"); idx >= 0 {
			out[i] = strings.TrimRight(l[idx+len("│"):], " ")
		}
	}
	return out
}

func nonEmpty(lines []string) []string {
	var out []string
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// TestRosterPaneAutoThreshold: the pane appears at 110 columns and up,
// giving the transcript the remaining width, and stays hidden at 109.
func TestRosterPaneAutoThreshold(t *testing.T) {
	m := subscribedWith("alice",
		protocol.ServerSubscribedFrameUserListItem{UserID: 1, Username: "alice"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 2, Username: "bob"},
	)

	m = sized(m, 109, 24)
	if m.rosterVisible() {
		t.Fatal("rosterVisible() at 109 cols = true, want false")
	}
	if m.transcriptWidth() != 109 {
		t.Errorf("transcriptWidth() at 109 = %d, want 109", m.transcriptWidth())
	}
	if strings.Contains(plain(m.View().Content), "HERE · 2") {
		t.Error("roster pane rendered at 109 cols")
	}

	m = sized(m, 110, 24)
	if !m.rosterVisible() {
		t.Fatal("rosterVisible() at 110 cols = false, want true")
	}
	if want := 110 - rosterPaneWidth; m.transcriptWidth() != want {
		t.Errorf("transcriptWidth() at 110 = %d, want %d", m.transcriptWidth(), want)
	}
	if !strings.Contains(plain(m.View().Content), "HERE · 2") {
		t.Error("roster pane missing at 110 cols")
	}
}

// TestRosterPaneToggle: ctrl+r switches between automatic, forced-off
// and forced-on within the width floors, never popping open on a later
// resize from below 60 columns.
func TestRosterPaneToggle(t *testing.T) {
	base := subscribedWith("alice",
		protocol.ServerSubscribedFrameUserListItem{UserID: 1, Username: "alice"},
	)

	// Wide terminal: ctrl+r hides it even if resized wider, and a
	// second ctrl+r brings it back.
	m := sized(base, 120, 24)
	m = ctrlR(m)
	if m.rosterVisible() || m.transcriptWidth() != 120 {
		t.Fatalf("after ctrl+r at 120: visible=%v width=%d", m.rosterVisible(), m.transcriptWidth())
	}
	m = sized(m, 150, 24)
	if m.rosterVisible() {
		t.Error("explicitly hidden pane reopened on resize to 150")
	}
	m = ctrlR(m)
	if !m.rosterVisible() || m.transcriptWidth() != 150-rosterPaneWidth {
		t.Errorf("second ctrl+r at 150: visible=%v width=%d", m.rosterVisible(), m.transcriptWidth())
	}

	// Medium terminal (80 cols): ctrl+r forces it open, shrinks away at
	// 50 cols, and returns on widening back to 80.
	m = sized(base, 80, 24)
	if m.rosterVisible() {
		t.Fatal("pane open by default at 80 cols")
	}
	m = ctrlR(m)
	if !m.rosterVisible() || m.transcriptWidth() != 80-rosterPaneWidth {
		t.Fatalf("ctrl+r at 80: visible=%v width=%d", m.rosterVisible(), m.transcriptWidth())
	}
	m = sized(m, 50, 24)
	if m.rosterVisible() {
		t.Error("forced pane stayed visible at 50 cols")
	}
	m = sized(m, 80, 24)
	if !m.rosterVisible() {
		t.Error("forced pane did not return when widened back to 80")
	}

	// Narrow terminal (50 cols): ctrl+r is a no-op and does not arm
	// rosterOn for a future resize to 80.
	m = sized(base, 50, 24)
	m = ctrlR(m)
	m = sized(m, 80, 24)
	if m.rosterVisible() {
		t.Error("ctrl+r at 50 cols unexpectedly opened the pane after resize to 80")
	}

	// Auto mode tracks width across shrink and restore.
	m = sized(base, 120, 24)
	m = sized(m, 90, 24)
	if m.rosterVisible() {
		t.Error("auto pane stayed visible at 90 cols")
	}
	m = sized(m, 120, 24)
	if !m.rosterVisible() {
		t.Error("auto pane did not return at 120 cols")
	}
}

// TestRosterSectionsAndSort: users partition into MODS, HERE and AWAY,
// sorted case-insensitively with UserID tie-break, empty sections
// omitted, away mods keep "@" in AWAY, and blank names are dropped.
func TestRosterSectionsAndSort(t *testing.T) {
	m := subscribedWith("alice",
		protocol.ServerSubscribedFrameUserListItem{UserID: 10, Username: "Zed"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 2, Username: "bob", IsChatMod: true},
		protocol.ServerSubscribedFrameUserListItem{UserID: 1, Username: "alice"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 3, Username: "mod_away", IsAdmin: true, IsAway: true, AwayMessage: "<b>lunch</b>"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 4, Username: "afk_cy", IsAway: true},
		protocol.ServerSubscribedFrameUserListItem{UserID: 5, Username: "\x07\n\t"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 8, Username: "Dup"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 6, Username: "dup"},
	)
	m = sized(m, 120, 24)

	want := []string{
		" MODS · 1",
		"  @bob",
		" HERE · 4",
		"  alice",
		"  dup",
		"  Dup",
		"  Zed",
		" AWAY · 2",
		"  afk_cy",
		"  @mod_away lunch",
	}
	if got := nonEmpty(rightPaneLines(m)); !slices.Equal(got, want) {
		t.Errorf("roster lines:\n got: %q\nwant: %q", got, want)
	}

	// Empty sections are omitted; an empty roster draws blank lines beside
	// the divider.
	onlyHere := subscribedWith("alice",
		protocol.ServerSubscribedFrameUserListItem{UserID: 1, Username: "alice"},
	)
	onlyHere = sized(onlyHere, 120, 24)
	if got := nonEmpty(rightPaneLines(onlyHere)); !slices.Equal(got, []string{" HERE · 1", "  alice"}) {
		t.Errorf("onlyHere = %q", got)
	}

	empty := sized(newModel(), 120, 24)
	if got := nonEmpty(rightPaneLines(empty)); len(got) != 0 {
		t.Errorf("empty roster drew %q", got)
	}
	if !strings.Contains(plain(empty.View().Content), "│") {
		t.Error("empty roster at 120 cols omitted divider")
	}
}

// TestRosterLiveUpdates: typing pencil, away-message boilerplate
// stripping, joins, updates and leaves reflect immediately in the pane.
func TestRosterLiveUpdates(t *testing.T) {
	m := subscribedWith("alice",
		protocol.ServerSubscribedFrameUserListItem{UserID: 1, Username: "alice"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 2, Username: "bob"},
	)
	m = sized(m, 120, 24)

	m.handleEvent(client.Event{Msg: protocol.ServerTypingFrame{Username: "bob"}})
	if got := nonEmpty(rightPaneLines(m)); !slices.Contains(got, "  bob ✎") {
		t.Errorf("typing bob missing pencil: %q", got)
	}

	// Speaking clears the pencil.
	m.handleEvent(client.Event{Msg: protocol.Message{Name: "message", Username: "bob", Message: "hi"}})
	if got := nonEmpty(rightPaneLines(m)); slices.Contains(got, "  bob ✎") {
		t.Errorf("message did not clear typing pencil: %q", got)
	}

	// Typing again, then expiry clears it.
	m.typing["bob"] = typingState{"bob", time.Now().Add(-5 * time.Second)}
	next, _ := m.Update(tickMsg(time.Now()))
	m = next.(Model)
	if got := nonEmpty(rightPaneLines(m)); slices.Contains(got, "  bob ✎") {
		t.Errorf("tick did not expire typing pencil: %q", got)
	}

	// Live away frame strips the "<name> has stepped away from chat: "
	// boilerplate.
	m.handleEvent(client.Event{Msg: protocol.ServerAwayFrame{
		UserID: 2, Username: "bob", IsAway: new(true),
		AwayMessage: "Bob has stepped away from chat: <i>getting tea</i>",
	}})
	if got := nonEmpty(rightPaneLines(m)); !slices.Contains(got, "  bob getting tea") {
		t.Errorf("away note = %q, want \"  bob getting tea\"", got)
	}

	// Away with no reason leaves just the name in AWAY.
	m.handleEvent(client.Event{Msg: protocol.ServerAwayFrame{
		UserID: 2, Username: "bob", IsAway: new(true),
		AwayMessage: "bob has stepped away from chat.",
	}})
	if got := nonEmpty(rightPaneLines(m)); !slices.Contains(got, "  bob") || !slices.Contains(got, " AWAY · 1") {
		t.Errorf("away without reason = %q", got)
	}

	// Coming back moves bob to HERE.
	m.handleEvent(client.Event{Msg: protocol.ServerAwayFrame{
		UserID: 2, Username: "bob", IsAway: new(false),
	}})
	if got := nonEmpty(rightPaneLines(m)); slices.Contains(got, " AWAY · 1") || !slices.Contains(got, " HERE · 2") {
		t.Errorf("back from away = %q", got)
	}

	// Join, silent mod promotion, and leave.
	m.handleEvent(client.Event{Msg: protocol.ServerUserJoinedFrame{UserID: 3, Username: "carol"}})
	m.handleEvent(client.Event{Msg: protocol.ServerUserUpdatedFrame{UserID: 3, Username: "carol", IsChatMod: true}})
	if got := nonEmpty(rightPaneLines(m)); !slices.Contains(got, " MODS · 1") || !slices.Contains(got, "  @carol") {
		t.Errorf("promoted carol = %q", got)
	}
	m.handleEvent(client.Event{Msg: protocol.ServerUserLeftFrame{UserID: 3, Username: "carol"}})
	if got := nonEmpty(rightPaneLines(m)); slices.Contains(got, "  @carol") {
		t.Errorf("left carol still in roster: %q", got)
	}
}

// TestRosterOverflow: tall rosters cut cleanly at the pane height,
// reporting an accurate "+N more" count without leaving a dangling
// section header, and degrade to a user count at height 1.
func TestRosterOverflow(t *testing.T) {
	users := []protocol.ServerSubscribedFrameUserListItem{
		{UserID: 1, Username: "mod_a", IsChatMod: true},
	}
	for i := 0; i < 6; i++ {
		users = append(users, protocol.ServerSubscribedFrameUserListItem{
			UserID: int64(10 + i), Username: fmt.Sprintf("user_%02d", i),
		})
	}
	m := subscribedWith("user_00", users...)
	m = sized(m, 120, 24)

	// Height 4 fits MODS · 1 (1), @mod_a (2), drops dangling HERE · 6
	// (would be row 3), and puts "+6 more" on row 3.
	lines4 := m.rosterLines(4)
	want4 := []string{" MODS · 1", "  @mod_a", " +6 more", ""}
	got4 := make([]string, len(lines4))
	for i, l := range lines4 {
		got4[i] = plain(l)
	}
	if !slices.Equal(got4, want4) {
		t.Errorf("rosterLines(4) = %q, want %q", got4, want4)
	}

	// Height 5 fits MODS · 1, @mod_a, HERE · 6, user_00, +5 more.
	lines5 := m.rosterLines(5)
	want5 := []string{" MODS · 1", "  @mod_a", " HERE · 6", "  user_00", " +5 more"}
	got5 := make([]string, len(lines5))
	for i, l := range lines5 {
		got5[i] = plain(l)
	}
	if !slices.Equal(got5, want5) {
		t.Errorf("rosterLines(5) = %q, want %q", got5, want5)
	}

	// Height 1 collapses to total count.
	lines1 := m.rosterLines(1)
	if len(lines1) != 1 || plain(lines1[0]) != " 7 users" {
		t.Errorf("rosterLines(1) = %q, want [\" 7 users\"]", plain(lines1[0]))
	}
}

// TestRosterGeometryAndCompletion: long names/away notes stay within
// rosterWidth (reserving room for " ✎"), View lines stay within terminal
// width and height, and opening completion narrows to transcriptWidth
// without shrinking the roster pane.
func TestRosterGeometryAndCompletion(t *testing.T) {
	m := subscribedWith("alice",
		protocol.ServerSubscribedFrameUserListItem{UserID: 1, Username: "alice"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 2, Username: "very_long_username_that_overflows_the_pane"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 3, Username: "away_long", IsAway: true, AwayMessage: "writing a whole essay about pixel art"},
	)
	m = sized(m, 110, 20)
	m.handleEvent(client.Event{Msg: protocol.ServerTypingFrame{Username: "very_long_username_that_overflows_the_pane"}})

	for i, l := range m.rosterLines(m.middleHeight()) {
		if w := xansi.StringWidth(l); w > rosterWidth {
			t.Errorf("roster line %d width = %d > %d: %q", i, w, rosterWidth, plain(l))
		}
	}
	if got := nonEmpty(rightPaneLines(m)); !slices.ContainsFunc(got, func(s string) bool {
		return strings.HasSuffix(s, "… ✎")
	}) {
		t.Errorf("long typing username did not keep trailing ✎: %q", got)
	}

	// Open "@" completion while the roster pane is open.
	m = typeText(m, "@")
	if m.completion == nil {
		t.Fatal("expected completion to open on @")
	}
	view := m.View().Content
	lines := strings.Split(view, "\n")
	if len(lines) != 20 {
		t.Errorf("screen lines = %d, want 20", len(lines))
	}
	for i, l := range lines {
		if w := xansi.StringWidth(l); w > 110 {
			t.Errorf("line %d width = %d > 110: %q", i, w, plain(l))
		}
	}
	if !strings.Contains(plain(view), "HERE · 2") || !strings.Contains(plain(view), "AWAY · 1") {
		t.Error("completion list broke the roster pane")
	}
}

// TestRosterThemeRoles: self, mod, regular and away rows take their
// theme roles and switch cleanly when setTheme runs.
func TestRosterThemeRoles(t *testing.T) {
	m := subscribedWith("alice",
		protocol.ServerSubscribedFrameUserListItem{UserID: 1, Username: "alice"},
		protocol.ServerSubscribedFrameUserListItem{UserID: 2, Username: "mod_bob", IsChatMod: true},
		protocol.ServerSubscribedFrameUserListItem{UserID: 3, Username: "carol"},
	)
	m = sized(m, 120, 24)

	th := theme.Default()
	checkColors := func(want theme.Theme) {
		t.Helper()
		lines := m.rosterLines(m.middleHeight())
		joined := strings.Join(lines, "\n")
		wantSelf := lipgloss.NewStyle().Foreground(want.Info).Render("alice")
		wantMod := lipgloss.NewStyle().Foreground(want.Secondary).Render("@mod_bob")
		wantUser := lipgloss.NewStyle().Foreground(want.Username).Render("carol")
		if !strings.Contains(joined, wantSelf) {
			t.Errorf("self style missing for theme %s", want.Name)
		}
		if !strings.Contains(joined, wantMod) {
			t.Errorf("mod style missing for theme %s", want.Name)
		}
		if !strings.Contains(joined, wantUser) {
			t.Errorf("user style missing for theme %s", want.Name)
		}
	}
	checkColors(th)

	light := theme.DefaultLight()
	m.setTheme(light)
	checkColors(light)
}

// TestRosterToggleKeepsAnchor: toggling the roster pane re-wraps around
// a scrolled-up reader's anchor instead of jumping back to the bottom.
func TestRosterToggleKeepsAnchor(t *testing.T) {
	m := subscribedWith("alice",
		protocol.ServerSubscribedFrameUserListItem{UserID: 1, Username: "alice"},
	)
	m = sized(m, 120, 24)
	for i := 0; i < 60; i++ {
		m.pushEvent(fmt.Sprintf("line %02d", i), 0)
	}
	m = press(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if m.tr.Following() {
		t.Fatal("pgup did not stop following")
	}
	m = ctrlR(m)
	if m.tr.Following() {
		t.Error("ctrl+r hide jumped back to following")
	}
	m = ctrlR(m)
	if m.tr.Following() {
		t.Error("ctrl+r show jumped back to following")
	}
}
