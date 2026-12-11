package ui

import (
	"strings"

	xansi "github.com/charmbracelet/x/ansi"
)

// Key is one line of the key card: what to press, and what it does.
type Key struct {
	Press, Does string
}

// Keys is the key card. F1, the local /keys and `ngchat -help` all draw
// it from here, so the three cannot drift apart; a key added to
// Model.update's switch belongs here too. The completion list's own
// keys are left out: its header names them while it is open.
var Keys = []Key{
	{"enter", "send"},
	{"tab", "complete @names, /commands, ng emotes, :emoji"},
	{"pgup/pgdn", "scroll a page"},
	{"up/down", "scroll a line (the mouse wheel, where it sends arrows)"},
	{"end", "jump to the newest message"},
	{"home", "jump to the oldest, on an empty line"},
	{"ctrl+p/ctrl+n", "recall earlier messages you sent, and back"},
	{"ctrl+z/ctrl+y", "undo and redo edits to the message you are typing"},
	{"ctrl+s", "reveal or hide spoilers"},
	{"ctrl+t", "show or hide timestamps"},
	{"ctrl+r", "show or hide the roster pane"},
	{"/who", "list who is in the channel"},
	{"f1, /keys", "show this list"},
	{"ctrl+c", "quit; also ctrl+d on an empty line, or /quit"},
}

// cardText is Keys as a transcript Card's "press\tdoes" lines; the
// transcript aligns them itself, so a description that wraps in a
// narrow box hangs under its own column.
func cardText() string {
	lines := make([]string, len(Keys))
	for i, k := range Keys {
		lines[i] = k.Press + "\t" + k.Does
	}
	return strings.Join(lines, "\n")
}

// KeyCard lays Keys out as aligned lines, each prefixed with indent and
// none ending in a newline.
func KeyCard(indent string) string {
	w := 0
	for _, k := range Keys {
		w = max(w, xansi.StringWidth(k.Press))
	}
	lines := make([]string, len(Keys))
	for i, k := range Keys {
		pad := strings.Repeat(" ", w-xansi.StringWidth(k.Press))
		lines[i] = indent + k.Press + pad + "  " + k.Does
	}
	return strings.Join(lines, "\n")
}
