package emote

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestVisiblePlacements(t *testing.T) {
	s := &Session{
		codes: map[string]string{"smile": "face"},
		files: fstest.MapFS{"face.png": {Data: []byte("fake pixels")}},
		ids:   make(map[string]int), base: 31,
	}
	for _, tc := range []struct {
		id      int
		virtual bool
		reply   string
		want    bool
	}{{31, true, "OK", true}, {32, true, "OK", false}, {31, false, "OK", false}, {31, true, "EINVAL", false}} {
		if got := s.Accept(tc.id, tc.virtual, []byte(tc.reply)); got != tc.want {
			t.Fatalf("Accept(%+v) = %t", tc, got)
		}
	}
	if s.Marker("missing") != "" {
		t.Fatal("unknown code acquired a placement")
	}
	mark := s.Marker("smile")
	for _, prefix := range []string{"", "abc", "abcd"} {
		wrapped := lipgloss.NewStyle().Width(4).Render(prefix + mark + mark)
		view, upload := s.Frame(wrapped)
		if strings.Contains(view, "ngchat-emote") || strings.Count(view, "\U0010eeee") != 4 {
			t.Fatalf("split placement or leaked marker: %q", view)
		}
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > 4 || strings.Count(line, "\U0010eeee")%2 != 0 {
				t.Fatalf("invalid line %q", line)
			}
		}
		if (prefix == "") != strings.Contains(upload, "a=T,i=32") {
			t.Fatalf("unexpected upload %q", upload)
		}
	}
	var out strings.Builder
	s.Close(&out)
	if got := out.String(); got != "\x1b_Ga=d,d=I,i=32,q=2\x1b\\" {
		t.Fatalf("cleanup %q", got)
	}
}

func TestDirectGhosttyProbe(t *testing.T) {
	for _, tc := range []struct {
		term, tmux, sty string
		legacy          bool
	}{
		{"xterm-ghostty", "", "", true},
		{"xterm-ghostty", "session", "", false},
		{"xterm-ghostty", "", "session", false},
		{"xterm-256color", "", "", false},
	} {
		t.Setenv("TERM", tc.term)
		t.Setenv("TMUX", tc.tmux)
		t.Setenv("STY", tc.sty)
		s := New()
		if got := strings.Contains(s.Probe(), "f=24;AAAA"); got != tc.legacy {
			t.Errorf("%+v: unexpected probe %q", tc, s.Probe())
		}
		if s.Accept(s.base, false, []byte("OK")) != tc.legacy ||
			s.Accept(s.base+1, false, []byte("OK")) ||
			s.Accept(s.base, false, []byte("EINVAL")) {
			t.Errorf("%+v: incorrect graphics reply handling", tc)
		}
	}
}

func TestChunkedTransfer(t *testing.T) {
	var out strings.Builder
	writeImage(&out, 1, make([]byte, 7000))
	chunks := strings.Split(strings.TrimSuffix(out.String(), "\x1b\\"), "\x1b\\")
	for i, chunk := range chunks {
		opts, data, ok := strings.Cut(chunk, ";")
		more := 1
		if i == len(chunks)-1 {
			more = 0
		}
		if !ok || len(data) > 4096 || !strings.HasSuffix(opts, fmt.Sprint("m=", more)) {
			t.Fatal("invalid graphics chunk")
		}
	}
}
