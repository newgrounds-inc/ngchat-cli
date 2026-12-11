package ui

import (
	"fmt"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/newgrounds-inc/ngchat-cli/internal/emote"
	"github.com/newgrounds-inc/ngchat-cli/internal/protocol"
)

func TestDemoEmoteNegotiation(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TERM_PROGRAM", "")
	const span = "<span class='ng-emoticon-ngbSmile ng-emoticon'></span>"
	for _, width := range []int{40, 100} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			s := emote.New()
			m := sized(New(nil, Options{Images: s}), width, 12)
			m.pushMessage(protocol.Message{Username: "alice", Message: span + span + " :ngbSmile:"}, false)
			m.pushMessage(protocol.Message{Username: "alice", Message: span, IsSpoiler: true}, false)
			if strings.Count(m.content(), ":ngbSmile:") != 3 {
				t.Fatal("missing text fallback")
			}
			var reply uv.KittyGraphicsEvent
			if _, err := fmt.Sscanf(s.Probe(), "\x1b_Ga=q,i=%d,", &reply.Options.ID); err != nil {
				t.Fatal(err)
			}
			reply.Payload = []byte("OK")
			update, _ := m.Update(reply)
			m = update.(Model)
			if m.tr.Options().Images != nil {
				t.Fatal("enabled without placeholder support")
			}
			reply.Options.VirtualPlacement = true
			update, _ = m.Update(reply)
			m = update.(Model)
			update, _ = m.Update(imageWritten{})
			m = update.(Model)
			// Each 25-pixel sprite spans three 10px cells and two 20px rows.
			if got := m.content(); strings.Count(got, "\U0010eeee") != 12 || strings.Count(got, ":ngbSmile:") != 1 {
				t.Fatalf("visible, hidden or literal emote rendered incorrectly: %q", got)
			}

			for i := 0; i < 40; i++ {
				say(&m, "alice", fmt.Sprintf("line %d", i))
			}
			m.tr.PageUp()
			anchor := m.tr.View()
			opts := m.tr.Options()
			opts.Images = nil
			m.tr.SetOptions(opts)
			update, _ = m.Update(reply)
			m = update.(Model)
			if m.tr.Following() || m.tr.View() != anchor {
				t.Fatal("late reply moved reader")
			}
		})
	}
}
