package emote

import (
	"fmt"
	"strings"
	"testing"
)

func TestVisiblePlacements(t *testing.T) {
	s := New()
	s.cellFallback = false
	grid, rows := s.Grid("ngaSmile", 10, 20, 80, 15, 1)
	view, upload := s.Frame(grid)
	if rows != 10 || strings.Count(view, "\U0010eeee") != 20*10 || strings.Count(upload, "a=T,") != 1 {
		t.Fatal("expected one 200x200 placement")
	}
	if _, upload = s.Frame(grid + grid); upload != "" {
		t.Fatal("repeated placement uploaded again")
	}
	var cleanup strings.Builder
	s.Close(&cleanup)
	if !strings.Contains(cleanup.String(), "a=d,d=I") {
		t.Fatal("missing cleanup")
	}
	if _, upload = s.Frame(""); !strings.Contains(upload, "a=d,d=I") {
		t.Fatal("offscreen placement retained")
	}
	if grid, _ := s.Grid("unknown", 10, 20, 80, 15, 1); grid != "" {
		t.Fatal("unknown code acquired a grid")
	}
}

func TestDirectGhosttyProbe(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "")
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
	writePlacement(&out, 1, 20, 10, make([]byte, 7000))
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
