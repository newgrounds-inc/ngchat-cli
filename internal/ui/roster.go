package ui

import (
	"fmt"
	"sort"
	"strings"

	xansi "github.com/charmbracelet/x/ansi"

	"github.com/newgrounds-inc/ngchat-cli/internal/protocol"
	"github.com/newgrounds-inc/ngchat-cli/internal/render"
)

const (
	// rosterAutoWidth is the terminal width at which the roster pane opens
	// on its own; at 110 columns the transcript still keeps 85, well above
	// its 60-column name-column floor.
	rosterAutoWidth = 110
	// rosterMinWidth is the narrowest terminal where ctrl+r can force the
	// pane open, leaving at least 35 columns for the inline transcript.
	rosterMinWidth = 60
	// rosterWidth is the fixed content width of the side pane, excluding
	// its 1-column divider.
	rosterWidth = 24
	// rosterPaneWidth is the total columns the open pane takes from the
	// transcript (divider plus content).
	rosterPaneWidth = rosterWidth + 1
)

// rosterChoice records whether the user overrode the automatic width
// threshold with ctrl+r.
type rosterChoice uint8

const (
	rosterAuto rosterChoice = iota
	rosterOn
	rosterOff
)

type rosterRow struct {
	text   string
	isUser bool
}

type rosterItem struct {
	u    protocol.ServerSubscribedFrameUserListItem
	name string
}

// rosterVisible reports whether the side pane is drawn at the current
// terminal width and toggle state.
func (m Model) rosterVisible() bool {
	switch m.roster {
	case rosterOn:
		return m.width >= rosterMinWidth
	case rosterOff:
		return false
	default:
		return m.width >= rosterAutoWidth
	}
}

// transcriptWidth is the columns available to the transcript and the
// completion list: full width when the roster pane is closed, or what is
// left beside the pane and its divider when open.
func (m Model) transcriptWidth() int {
	if m.rosterVisible() {
		return m.width - rosterPaneWidth
	}
	return m.width
}

// middleHeight is the row count of the band between the status bar and
// the composer, shared by the transcript (plus any open completion list)
// and the roster pane.
func (m Model) middleHeight() int {
	return m.viewportHeight() + m.listHeight()
}

// rosterLines formats the channel roster into exactly height lines,
// split into MODS, HERE and AWAY sections. Empty sections are omitted;
// overflow replaces the tail with a "+N more" count without leaving a
// dangling section header above it.
func (m Model) rosterLines(height int) []string {
	if height <= 0 {
		return nil
	}
	out := make([]string, height)
	if len(m.users) == 0 {
		return out
	}

	var mods, here, away []rosterItem
	for _, u := range m.users {
		name := render.Line(u.Username)
		if strings.TrimSpace(name) == "" {
			continue
		}
		item := rosterItem{u: u, name: name}
		switch {
		case u.IsAway:
			away = append(away, item)
		case u.IsAdmin || u.IsChatMod:
			mods = append(mods, item)
		default:
			here = append(here, item)
		}
	}
	totalUsers := len(mods) + len(here) + len(away)
	if totalUsers == 0 {
		return out
	}

	sortRosterItems(mods)
	sortRosterItems(here)
	sortRosterItems(away)

	entries := make([]rosterRow, 0, totalUsers+3)
	appendSection := func(title string, items []rosterItem) {
		if len(items) == 0 {
			return
		}
		head := xansi.Truncate(fmt.Sprintf(" %s · %d", title, len(items)),
			rosterWidth, "…")
		entries = append(entries, rosterRow{text: m.st.help.Render(head)})
		for _, it := range items {
			entries = append(entries, rosterRow{
				text:   m.rosterUserRow(it),
				isUser: true,
			})
		}
	}
	appendSection("MODS", mods)
	appendSection("HERE", here)
	appendSection("AWAY", away)

	if len(entries) <= height {
		for i, e := range entries {
			out[i] = e.text
		}
		return out
	}
	if height == 1 {
		line := fmt.Sprintf(" %d %s", totalUsers, plural(totalUsers, "user", "users"))
		out[0] = m.st.help.Render(xansi.Truncate(line, rosterWidth, "…"))
		return out
	}

	kept := entries[:height-1]
	if len(kept) > 0 && !kept[len(kept)-1].isUser {
		kept = kept[:len(kept)-1]
	}
	shown := 0
	for i, e := range kept {
		out[i] = e.text
		if e.isUser {
			shown++
		}
	}
	more := fmt.Sprintf(" +%d more", totalUsers-shown)
	out[len(kept)] = m.st.help.Render(xansi.Truncate(more, rosterWidth, "…"))
	return out
}

func sortRosterItems(items []rosterItem) {
	sort.Slice(items, func(i, j int) bool {
		li := strings.ToLower(items[i].name)
		lj := strings.ToLower(items[j].name)
		if li != lj {
			return li < lj
		}
		return items[i].u.UserID < items[j].u.UserID
	})
}

// rosterUserRow draws one user line, truncating plain text before styling
// so ANSI resets stay intact and reserving space for a trailing typing
// pencil when the user is composing.
func (m Model) rosterUserRow(it rosterItem) string {
	label := it.name
	if it.u.IsAdmin || it.u.IsChatMod {
		label = "@" + label
	}
	_, typing := m.typing[it.name]
	avail := rosterWidth - 2
	if typing {
		avail -= 2
	}
	if it.u.IsAway {
		if note := rosterAwayNote(it.name, it.u.AwayMessage, m.html); note != "" {
			label += " " + note
		}
		row := "  " + m.st.away.Render(xansi.Truncate(label, max(1, avail), "…"))
		if typing {
			row += m.st.help.Render(" ✎")
		}
		return row
	}

	self := m.selfName()
	st := m.st.rosterUser
	switch {
	case self != "" && strings.EqualFold(it.name, self):
		st = m.st.rosterSelf
	case it.u.IsAdmin || it.u.IsChatMod:
		st = m.st.rosterMod
	}
	row := "  " + st.Render(xansi.Truncate(label, max(1, avail), "…"))
	if typing {
		row += m.st.help.Render(" ✎")
	}
	return row
}

// rosterAwayNote extracts a compact away reason from the server's HTML.
// Subscribed sends the raw away text while live away frames carry a full
// "<name> has stepped away from chat: <reason>" sentence, so that prefix
// is stripped here when present.
func rosterAwayNote(name, awayHTML string, html render.Palette) string {
	note := strings.TrimSpace(render.Line(xansi.Strip(html.Text(awayHTML))))
	if note == "" {
		return ""
	}
	prefix := name + " has stepped away from chat"
	if len(note) >= len(prefix) && strings.EqualFold(note[:len(prefix)], prefix) {
		rest := note[len(prefix):]
		if strings.HasPrefix(rest, ":") {
			return strings.TrimSpace(rest[1:])
		}
		if rest == "." || rest == "" {
			return ""
		}
	}
	return note
}

// joinPane places right beside left across divider, padding each left
// line to leftW display columns so the divider stays aligned.
func joinPane(left string, leftW int, right []string, divider string) string {
	leftLines := strings.Split(left, "\n")
	n := max(len(leftLines), len(right))
	out := make([]string, n)
	for i := range n {
		var l, r string
		if i < len(leftLines) {
			l = leftLines[i]
		}
		if i < len(right) {
			r = right[i]
		}
		w := xansi.StringWidth(l)
		if w > leftW {
			l = xansi.Truncate(l, leftW, "")
			w = xansi.StringWidth(l)
		}
		if w < leftW {
			l += strings.Repeat(" ", leftW-w)
		}
		out[i] = l + divider + r
	}
	return strings.Join(out, "\n")
}
